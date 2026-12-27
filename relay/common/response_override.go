package common

import (
	"fmt"
	"github.com/MoeForge/moego/ojson"
	"net/http"
	"regexp"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"golang.org/x/net/http/httpguts"
)

// ResponseOverride is compiled once per channel attempt, including for SSE.
type ResponseOverride struct {
	Headers         map[string]*string
	HeadersFromBody map[string]string
	BodyHeaderNames []string
	fields          map[string]any
	operations      []ParamOperation
}

func validResponseOverrideHeaderName(name string) bool {
	return dto.CanForwardStreamResponseHeader(name) && name != "*" && !strings.EqualFold(name, common.RequestIdKey)
}

func CompileResponseOverride(setting dto.ChannelSettings) (*ResponseOverride, error) {
	headers, body := setting.ResponseHeaderOverride, setting.ResponseBodyOverride
	if len(headers) == 0 && len(body) == 0 {
		return nil, nil
	}
	if len(headers) > dto.MaxStreamResponseHeaders {
		return nil, fmt.Errorf("response_header_override exceeds %d headers", dto.MaxStreamResponseHeaders)
	}
	rules := &ResponseOverride{Headers: make(map[string]*string, len(headers)), fields: body}
	for name, value := range headers {
		name = http.CanonicalHeaderKey(name)
		if !validResponseOverrideHeaderName(name) {
			return nil, fmt.Errorf("invalid or gateway-managed response header: %q", name)
		}
		if _, duplicate := rules.Headers[name]; duplicate {
			return nil, fmt.Errorf("duplicate response header: %q", name)
		}
		if _, duplicate := rules.HeadersFromBody[name]; duplicate {
			return nil, fmt.Errorf("duplicate response header: %q", name)
		}
		if value == nil {
			rules.Headers[name] = nil
			continue
		}
		switch v := value.(type) {
		case string:
			if !httpguts.ValidHeaderFieldValue(v) {
				return nil, fmt.Errorf("invalid value for response header %q", name)
			}
			rules.Headers[name] = &v
		case map[string]any:
			path, ok := v["from_body"].(string)
			if !ok || len(v) != 1 || strings.TrimSpace(path) == "" {
				return nil, fmt.Errorf("response header %q requires a non-empty from_body path", name)
			}
			if rules.HeadersFromBody == nil {
				rules.HeadersFromBody = make(map[string]string)
			}
			rules.HeadersFromBody[name] = strings.TrimSpace(path)
		default:
			return nil, fmt.Errorf("response header %q requires a string, null, or from_body reference", name)
		}
	}

	if _, exists := body["operations"]; !exists {
		return rules, nil
	}
	ops, ok := tryParseOperations(body)
	if !ok {
		return nil, fmt.Errorf("invalid response_body_override operations")
	}
	for i := range ops {
		op := &ops[i]
		if op.Mode == "copy_from_header" {
			op.From = http.CanonicalHeaderKey(strings.TrimSpace(op.From))
			if !validResponseOverrideHeaderName(op.From) {
				return nil, fmt.Errorf("response_body_override operation %d: invalid or gateway-managed source header %q", i+1, op.From)
			}
			rules.BodyHeaderNames = append(rules.BodyHeaderNames, op.From)
		}
		if err := validateResponseOperation(*op); err != nil {
			return nil, fmt.Errorf("response_body_override operation %d: %w", i+1, err)
		}
	}
	rules.fields = buildLegacyParamOverride(body)
	rules.operations = ops
	return rules, nil
}

func validateResponseOperation(op ParamOperation) error {
	if op.Mode == "copy_from_header" {
		op.Mode = "set"
	}
	switch op.Mode {
	case "move", "copy":
		if strings.TrimSpace(op.From) == "" || strings.TrimSpace(op.To) == "" {
			return fmt.Errorf("from and to are required")
		}
	case "prune_objects":
		if _, err := parsePruneObjectsOptions(op.Value); err != nil {
			return err
		}
	default:
		if !isPathBasedOperation(op.Mode) {
			return fmt.Errorf("unsupported response body operation %q", op.Mode)
		}
		if strings.TrimSpace(op.Path) == "" {
			return fmt.Errorf("path is required")
		}
		if (op.Mode == "replace" || op.Mode == "regex_replace") && op.From == "" {
			return fmt.Errorf("from is required")
		}
		if op.Mode == "regex_replace" {
			if _, err := regexp.Compile(op.From); err != nil {
				return err
			}
		}
	}
	for _, condition := range op.Conditions {
		switch strings.ToLower(condition.Mode) {
		case "full", "prefix", "suffix", "contains", "gt", "gte", "lt", "lte", "in", "subset":
		default:
			return fmt.Errorf("unsupported condition %q", condition.Mode)
		}
	}
	snapshot := overrideJSONSnapshot{data: []byte("{}")}
	_, _, err := snapshot.expandWildcardOperation("", op)
	return err
}

// ApplyBody applies literal fields and ordered operations using the original
// response header values captured before the response was committed.
func (r *ResponseOverride) ApplyBody(data []byte, headers map[string]string) ([]byte, error) {
	doc := ojson.NewDoc(data)
	if err := applyOperationsLegacy(doc, r.fields, nil); err != nil {
		return nil, err
	}
	if len(r.operations) == 0 {
		return doc.Bytes(), nil
	}
	operations := r.operations
	if len(r.BodyHeaderNames) > 0 {
		operations = make([]ParamOperation, 0, len(r.operations))
		for _, op := range r.operations {
			if op.Mode == "copy_from_header" {
				value, exists := headers[op.From]
				if !exists {
					continue
				}
				op.Mode, op.Value = "set", value
			}
			operations = append(operations, op)
		}
	}
	return applyOperations(doc, operations, nil)
}
