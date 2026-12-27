package common

import (
	"bytes"
	"fmt"
	"math"
	"strings"

	"github.com/MoeForge/moego/ojson"
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/relayparam"
	"github.com/tidwall/gjson"
)

// Only the V2 compiler attaches actions. The V1 and response parsers continue
// to reject these modes, even though the wildcard and condition engine is shared.
type policyAction struct {
	rule        dto.ParameterCapability
	videoTarget string
	model       string
	transform   relayparam.MediaTransformer
	processor   relayparam.MediaProcessor
}

func isPolicyPathOperation(mode string) bool {
	switch mode {
	case "clamp", "drop_invalid", "convert_media", "copy_from_header":
		return true
	}
	return false
}

// HasBodyOverrideV2 distinguishes guards and header-only policies from ones
// that require a writable body. Unknown/malformed operations fail closed.
func HasBodyOverrideV2(override map[string]any) bool {
	if len(override) == 0 {
		return false
	}
	raw, ok := override["operations"]
	if !ok || len(override) != 1 {
		return true
	}
	ops, ok := overrideOperationMaps(raw)
	if !ok {
		return true
	}
	for _, op := range ops {
		switch op["mode"] {
		case "set_header", "delete_header", "copy_header", "move_header", "pass_headers", "return_error":
		default:
			return true
		}
	}
	return false
}

func HasMediaOverrideV2(override map[string]any) bool {
	ops, _ := overrideOperationMaps(override["operations"])
	for _, op := range ops {
		if op["mode"] == "convert_media" {
			return true
		}
	}
	return false
}

// ValidateParamOverrideV2 uses the same parser and scope checks as execution.
// channel=false is the public model/user phase, before a channel is known.
func ValidateParamOverrideV2(override map[string]any, channel bool) error {
	ops, err := compilePolicyOperations(override, channel)
	if err != nil {
		return err
	}
	return validateMediaMode(ops, channel, false)
}

func compilePolicyOperations(override map[string]any, channel bool) ([]ParamOperation, error) {
	for key := range override {
		if key != "operations" {
			if err := validatePolicyWritePath(escapeSjsonLiteralKey(key), channel); err != nil {
				return nil, err
			}
		}
	}
	raw, ok := override["operations"]
	if !ok {
		return nil, nil
	}
	opMaps, ok := overrideOperationMaps(raw)
	if !ok {
		return nil, fmt.Errorf("parameter override operations must be an array of objects")
	}
	ops, ok := parseParamOperations(opMaps)
	if !ok {
		return nil, fmt.Errorf("invalid parameter override operation or condition")
	}
	for i := range ops {
		if err := compilePolicyOperation(&ops[i], opMaps[i], channel); err != nil {
			return nil, fmt.Errorf("parameter override operation %d: %w", i+1, err)
		}
	}
	return ops, nil
}

func compilePolicyOperation(op *ParamOperation, fields map[string]any, channel bool) error {
	for key, value := range fields {
		switch key {
		case "mode", "description", "logic", "from", "to", "path":
			if _, ok := value.(string); !ok {
				return fmt.Errorf("%s must be a string", key)
			}
		case "keep_origin":
			if _, ok := value.(bool); !ok {
				return fmt.Errorf("keep_origin must be a boolean")
			}
		case "conditions", "value":
		case "min", "max":
			if op.Mode != "clamp" && op.Mode != "drop_invalid" {
				return fmt.Errorf("unexpected numeric boundary")
			}
		case "supported", "non_empty", "allowed_values":
			if op.Mode != "drop_invalid" {
				return fmt.Errorf("unexpected parameter constraint")
			}
		case "target", "kind", "accepted_formats", "delivery":
			if op.Mode != "convert_media" {
				return fmt.Errorf("unexpected media option")
			}
		default:
			return fmt.Errorf("unsupported operation field %q", key)
		}
	}
	if err := validatePolicyConditions(op.Conditions, op.Logic, channel); err != nil {
		return err
	}
	if isPathBasedOperation(op.Mode) || isPolicyPathOperation(op.Mode) {
		if err := validatePolicyWritePath(op.Path, channel); err != nil {
			return err
		}
	}
	_, hasValue := fields["value"]
	switch op.Mode {
	case "copy", "move":
		if strings.TrimSpace(op.From) == "" {
			return fmt.Errorf("source path is required")
		}
		if op.Mode == "move" {
			if err := validatePolicyWritePath(op.From, channel); err != nil {
				return err
			}
		}
		if err := validatePolicyWritePath(op.To, channel); err != nil {
			return err
		}
	case "set", "prepend", "append", "ensure_prefix", "ensure_suffix", "trim_prefix", "trim_suffix":
		if !hasValue || op.Mode != "set" && op.Value == nil {
			return fmt.Errorf("value is required")
		}
	case "replace", "regex_replace":
		if op.From == "" {
			return fmt.Errorf("from is required")
		}
		if op.Mode == "regex_replace" {
			if _, err := getParamOverrideRegex(op.From); err != nil {
				return err
			}
		}
	case "prune_objects":
		options, err := parsePruneObjectsOptions(op.Value)
		if err != nil {
			return err
		}
		if err := validatePolicyConditions(options.conditions, options.logic, channel); err != nil {
			return err
		}
		for _, cond := range options.conditions {
			if policyContextPath(cond.ValuePath) || relayparam.HasJSONPathWildcard(cond.Path) || relayparam.HasJSONPathWildcard(cond.ValuePath) {
				return fmt.Errorf("prune_objects requires local conditions and a request body value_path")
			}
		}
		op.Value = options
	case "return_error":
		if _, err := parseParamOverrideReturnError(op.Value); err != nil {
			return err
		}
	case "clamp", "drop_invalid":
		rule, err := policyConstraint(fields)
		if err != nil {
			return err
		}
		op.action = &policyAction{rule: rule}
	case "convert_media":
		action, err := compileMediaAction(*op, fields)
		if err != nil {
			return err
		}
		op.action = action
	case "copy_from_header":
		if !PolicyReadableHeaderV2(op.From) {
			return fmt.Errorf("source header is not permitted")
		}
		op.action = &policyAction{}
	case "set_header", "delete_header", "move_header", "copy_header", "pass_headers", "sync_fields":
		if !channel {
			return fmt.Errorf("header changes and sync_fields are not available in public overrides")
		}
		if err := validateChannelHeaderOperation(*op); err != nil {
			return err
		}
	case "delete", "trim_space", "to_lower", "to_upper":
	default:
		return fmt.Errorf("unsupported operation %q", op.Mode)
	}
	// Check unbound condition wildcards and transfer arity before any request.
	snapshot := overrideJSONSnapshot{data: []byte("{}")}
	_, _, err := snapshot.expandWildcardOperation("", *op)
	return err
}

func policyConstraint(fields map[string]any) (dto.ParameterCapability, error) {
	var rule dto.ParameterCapability
	encoded, err := common.Marshal(fields)
	if err != nil {
		return rule, err
	}
	if err = common.Unmarshal(encoded, &rule); err != nil {
		return rule, fmt.Errorf("invalid parameter constraint: %w", err)
	}
	for _, key := range []string{"min", "max", "allowed_values", "supported", "non_empty"} {
		if value, exists := fields[key]; exists && value == nil {
			return rule, fmt.Errorf("%s cannot be null", key)
		}
	}
	if rule.Min != nil && rule.Max != nil && *rule.Min > *rule.Max {
		return rule, fmt.Errorf("minimum cannot exceed maximum")
	}
	if rule.Min == nil && rule.Max == nil && len(rule.AllowedValues) == 0 &&
		(rule.Supported == nil || *rule.Supported) && (rule.NonEmpty == nil || !*rule.NonEmpty) {
		return rule, fmt.Errorf("a numeric boundary or an effective constraint is required")
	}
	return rule, nil
}

func (action *policyAction) apply(doc *ojson.Doc, op ParamOperation, path string, context map[string]any, recorder *paramOverrideAuditRecorder) (*ojson.Doc, error) {
	var err error
	switch op.Mode {
	case "clamp":
		value := doc.Get(path)
		if !value.Exists() {
			return doc, nil
		}
		if value.Type != ojson.Number || math.IsInf(value.Num, 0) || math.IsNaN(value.Num) {
			return nil, fmt.Errorf("clamp requires a finite number")
		}
		number := value.Num
		if action.rule.Min != nil {
			number = max(number, *action.rule.Min)
		}
		if action.rule.Max != nil {
			number = min(number, *action.rule.Max)
		}
		if number == value.Num {
			return doc, nil
		}
		err = doc.Set(path, number)
	case "drop_invalid":
		value := doc.Get(path)
		if !value.Exists() || relayparam.CheckCapabilityValueV2(gjson.Parse(value.Raw), action.rule) {
			return doc, nil
		}
		err = deleteValue(doc, path)
	case "copy_from_header":
		headers, _ := context[paramOverrideContextRequestHeaders].(map[string]any)
		value, exists := headers[normalizeHeaderContextKey(op.From)]
		if !exists || op.KeepOrigin && doc.Get(path).Exists() {
			return doc, nil
		}
		err = doc.Set(path, value)
	case "convert_media":
		data := doc.Bytes()
		var next []byte
		config := &dto.ParameterCapabilityConfig{Defaults: map[string]dto.ParameterCapability{op.Path: action.rule}}
		var changes []relayparam.CapabilityChange
		if action.videoTarget == "auto" && action.processor == nil {
			// A read-only caller can still verify an already-native source.
			// The local inspector rejects required conversion or unknown limits.
			return doc, relayparam.CheckCapabilitiesV2WithMedia(data, nil, config, action.model, nil)
		}
		if action.rule.Media != nil {
			next, changes, err = relayparam.ApplyMediaDelivery(data, config, action.model, action.processor)
		} else {
			next, changes, err = relayparam.ApplyMediaTransforms(data, config, action.model, action.transform)
		}
		if len(changes) == 0 || err != nil {
			return doc, err
		}
		doc = ojson.NewDoc(next)
	default:
		return nil, fmt.Errorf("unsupported policy action")
	}
	if err == nil {
		recorder.recordOperation(op.Mode, path, "", "", nil)
	}
	return doc, err
}

// ApplyParamOverrideV2 commits header changes only after every operation
// succeeds. The input is read-only, including on failure. An unchanged result
// may alias it.
func ApplyParamOverrideV2(data []byte, override map[string]any, info *RelayInfo, channel bool, transformer relayparam.MediaTransformer) ([]byte, error) {
	if info != nil {
		info.ParamOverrideAudit = nil
	}
	if len(override) == 0 {
		return data, nil
	}
	ops, err := compilePolicyOperations(override, channel)
	if err != nil {
		return nil, err
	}
	supportOnly := info.HasChannelMeta() && info.ParameterMediaSupportOnly
	if err = validateMediaMode(ops, channel, supportOnly); err != nil {
		return nil, err
	}
	if HasBodyOverrideV2(override) {
		trimmed := bytes.TrimSpace(data)
		if len(trimmed) == 0 || trimmed[0] != '{' || !gjson.ValidBytes(data) {
			return nil, fmt.Errorf("parameter overrides require a JSON object")
		}
	}
	context := policyContext(info, channel)
	model, _ := context["model"].(string)
	var rules map[string]dto.ParameterCapability
	bound := ops[:0]
	for _, op := range ops {
		if op.Mode != "convert_media" {
			bound = append(bound, op)
			continue
		}
		action := op.action
		action.model, action.transform = model, transformer
		if info != nil {
			action.processor = info.MediaProcessor
		}
		if !supportOnly && action.videoTarget != "" && info.HasChannelMeta() && channel {
			if rules == nil {
				rules = info.ChannelOtherSettings.ParameterCapabilities.Resolve(model)
			}
			action.rule = action.videoRule(rules[op.Path])
			// A V1 bidirectional delivery rule migrates to two consecutive
			// explicit directions. Plan them together so an oversized input in
			// the second direction isn't rejected by the first operation.
			if rules[op.Path].Media != nil && len(op.Conditions) == 0 && len(bound) > 0 {
				previous := bound[len(bound)-1]
				if previous.Mode == "convert_media" && previous.Path == op.Path &&
					previous.action.videoTarget != "" && len(previous.Conditions) == 0 {
					previous.action.rule = action.videoRule(previous.action.rule)
					continue
				}
			}
		}
		bound = append(bound, op)
	}
	recorder := &paramOverrideAuditRecorder{redact: true}
	context[paramOverrideContextAuditRecorder] = recorder
	literal := override
	if _, hasOperations := override["operations"]; hasOperations {
		literal = buildLegacyParamOverride(override)
	}
	doc := ojson.NewDoc(data)
	if err := applyOperationsLegacy(doc, literal, recorder); err != nil {
		return nil, err
	}
	var out []byte
	if len(bound) > 0 {
		out, err = applyOperations(doc, bound, context)
		if err != nil {
			return nil, err
		}
	} else {
		out = doc.Bytes()
	}
	if info != nil {
		if channel {
			headers, _ := context[paramOverrideContextHeaderOverride].(map[string]any)
			original := GetEffectiveHeaderOverride(info)
			for name, value := range headers {
				if value != original[name] {
					raw, ok := value.(string)
					if !ok || !validPolicyHeaderValue(raw) {
						return nil, fmt.Errorf("invalid dynamic header value")
					}
				}
			}
			syncRuntimeHeaderOverrideFromContext(info, context)
		}
		info.ParamOverrideAudit = recorder.lines
	}
	return out, nil
}
