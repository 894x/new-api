package common

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"golang.org/x/net/http/httpguts"
)

// ResponseOverride is compiled once per channel attempt, including for SSE.
type ResponseOverride struct {
	Headers    map[string]*string
	fields     map[string]any
	operations []ParamOperation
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
		if !dto.CanForwardStreamResponseHeader(name) || name == "*" || strings.EqualFold(name, common.RequestIdKey) {
			return nil, fmt.Errorf("invalid or gateway-managed response header: %q", name)
		}
		if _, duplicate := rules.Headers[name]; duplicate {
			return nil, fmt.Errorf("duplicate response header: %q", name)
		}
		if value == nil {
			rules.Headers[name] = nil
			continue
		}
		text, ok := value.(string)
		if !ok || !httpguts.ValidHeaderFieldValue(text) {
			return nil, fmt.Errorf("response header %q requires a valid string or null", name)
		}
		rules.Headers[name] = &text
	}

	if _, exists := body["operations"]; !exists {
		return rules, nil
	}
	ops, ok := tryParseOperations(body)
	if !ok {
		return nil, fmt.Errorf("invalid response_body_override operations")
	}
	for i, op := range ops {
		if err := validateResponseOperation(op); err != nil {
			return nil, fmt.Errorf("response_body_override operation %d: %w", i+1, err)
		}
	}
	rules.fields = buildLegacyParamOverride(body)
	rules.operations = ops
	return rules, nil
}

func validateResponseOperation(op ParamOperation) error {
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
	_, _, err := expandWildcardOperation([]byte("{}"), "", op)
	return err
}

// ApplyBody uses the same literal keys and ordered operations as request
// overrides, without exposing any request headers or credentials to the rules.
func (r *ResponseOverride) ApplyBody(data []byte) ([]byte, error) {
	result, err := applyOperationsLegacy(data, r.fields, nil)
	if err != nil || len(r.operations) == 0 {
		return result, err
	}
	return applyOperations(result, r.operations, nil)
}
