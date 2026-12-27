package relayparam

import (
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/MoeForge/moego/ojson"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

type CapabilityViolationError struct {
	Retryable bool
	Model     string
	Parameter string
	Value     string
	Reason    string
}

func (e *CapabilityViolationError) Error() string {
	if e == nil {
		return "parameter capability violation"
	}
	return fmt.Sprintf("parameter %s is incompatible with the selected model: %s", e.Parameter, e.Reason)
}

type CapabilityChange struct {
	Parameter string `json:"parameter"`
	Action    string `json:"action"`
	From      string `json:"from,omitempty"`
	To        string `json:"to,omitempty"`
}

// Shared multimodal paths can also contain documents, video, and audio.
// Filter them consistently during selection, conversion and final validation.
func (r *JSONPathResolver) matchesMediaField(path string, capability dto.ParameterCapability) bool {
	if capability.Media != nil && strings.HasSuffix(path, ".source") {
		return r.isMessagesVideoSource(path)
	}
	if capability.ImageTargetMIME() == "" {
		return true
	}
	if block, ok := strings.CutSuffix(path, ".source"); ok {
		return r.get(block+".type").String() == "image" || strings.HasPrefix(r.get(path+".media_type").String(), "image/")
	}
	if strings.HasSuffix(path, ".inlineData") || strings.HasSuffix(path, ".inline_data") {
		return strings.HasPrefix(r.get(path+".mimeType").String(), "image/") || strings.HasPrefix(r.get(path+".mime_type").String(), "image/")
	}
	return true
}

// CheckSelectionCapabilities checks only constraints explicitly enabled for
// channel selection. It never applies drop or clamp actions and therefore does
// not mutate the client request used by later routing candidates.
func CheckSelectionCapabilities(data []byte, config *dto.ParameterCapabilityConfig, model string) error {
	bodySize := int64(len(data))
	return CheckSelectionCapabilitiesWithBodySize(data, &bodySize, config, model)
}

// CheckSelectionCapabilitiesWithBodySize checks selection-only constraints
// using the exact original client body size. data remains the JSON payload used
// by ordinary parameter paths and may be empty for non-JSON requests.
func CheckSelectionCapabilitiesWithBodySize(data []byte, bodySize *int64, config *dto.ParameterCapabilityConfig, model string) error {
	checker := NewSelectionCapabilityChecker(data, bodySize)
	return checker.Check(config, model)
}

// SelectionCapabilityChecker reuses observations of an immutable client body
// across channels and retries. It never caches policy decisions: each Check
// resolves the supplied model/configuration again. The caller must not mutate
// data while the checker is in use; retain it only for the current request.
type SelectionCapabilityChecker struct {
	mu          sync.Mutex
	resolver    JSONPathResolver
	bodySize    *int64
	media       *mediaInputs
	mediaFields map[string]bool
}

func NewSelectionCapabilityChecker(data []byte, bodySize *int64) *SelectionCapabilityChecker {
	if bodySize != nil {
		size := *bodySize
		bodySize = &size
	}
	return &SelectionCapabilityChecker{resolver: NewJSONPathResolver(data), bodySize: bodySize}
}

// Matches identifies the same immutable backing slice and exact size metadata
// without hashing or rescanning a potentially large request body.
func (checker *SelectionCapabilityChecker) Matches(data []byte, bodySize *int64) bool {
	original := checker.resolver.data
	return len(original) == len(data) && (len(data) == 0 || &original[0] == &data[0]) &&
		((checker.bodySize == nil && bodySize == nil) ||
			(checker.bodySize != nil && bodySize != nil && *checker.bodySize == *bodySize))
}

func (checker *SelectionCapabilityChecker) Check(config *dto.ParameterCapabilityConfig, model string) error {
	return checker.check(config, model, selectionV1, nil)
}

// CheckV2 retains the selection semantics of previously released V2 policies.
func (checker *SelectionCapabilityChecker) CheckV2(config *dto.ParameterCapabilityConfig, model string) error {
	return checker.check(config, model, selectionV2, nil)
}

// CheckSupportOnlyV2 automatically filters explicitly unsupported image and
// video inputs. Ordinary fields still opt in to selection independently.
func (checker *SelectionCapabilityChecker) CheckSupportOnlyV2(config *dto.ParameterCapabilityConfig, model string) error {
	return checker.check(config, model, selectionSupportOnlyV2, nil)
}

// CheckSupportOnlyCapabilitiesV2 checks admission or outbound parameters for
// newly published policies. It never inspects remote media or applies overrides.
func CheckSupportOnlyCapabilitiesV2(data []byte, originalSize *int64, config *dto.ParameterCapabilityConfig, model string) error {
	if config == nil {
		return nil
	}
	return NewSelectionCapabilityChecker(data, originalSize).check(config, model, validationSupportOnlyV2, nil)
}

// CheckCapabilitiesV2 validates all ordinary fields without mutating the body.
// Admission supplies the measured original size. Outbound checks pass nil,
// since a converted JSON body cannot stand in for the client's wire size.
func CheckCapabilitiesV2(data []byte, originalSize *int64, config *dto.ParameterCapabilityConfig, model string) error {
	return CheckCapabilitiesV2WithMedia(data, originalSize, config, model, nil)
}

// CheckCapabilitiesV2WithMedia uses only media inspection, never conversion.
// Without a host processor, URL size cannot be verified and a size limit
// must fail closed. Base64 input can always be checked locally.
func CheckCapabilitiesV2WithMedia(data []byte, originalSize *int64, config *dto.ParameterCapabilityConfig, model string, processor MediaProcessor) error {
	if config == nil {
		return nil
	}
	return NewSelectionCapabilityChecker(data, originalSize).check(config, model, validationV2, processor)
}

type capabilityCheckStage uint8

const (
	selectionV1 capabilityCheckStage = iota
	selectionV2
	validationV2
	selectionSupportOnlyV2
	validationSupportOnlyV2
)

func (checker *SelectionCapabilityChecker) check(config *dto.ParameterCapabilityConfig, model string, stage capabilityCheckStage, processor MediaProcessor) error {
	checker.mu.Lock()
	defer checker.mu.Unlock()
	data, bodySize := checker.resolver.data, checker.bodySize
	if (stage == selectionV1 || stage == selectionV2) && !config.HasSelectionConstraints() {
		return nil
	}
	capabilities := config.Resolve(model)
	if len(capabilities) == 0 {
		return nil
	}

	paths := make([]string, 0, len(capabilities))
	validation := stage == validationV2 || stage == validationSupportOnlyV2
	supportOnly := stage == selectionSupportOnlyV2 || stage == validationSupportOnlyV2
	hasMedia := false
	for path, capability := range capabilities {
		if stage != selectionV1 && (path == dto.ParameterCapabilityImageInput || path == dto.ParameterCapabilityVideoInput ||
			(supportOnly && dto.IsParameterMediaPath(path))) {
			if capability.Supported != nil && !*capability.Supported {
				paths = append(paths, path)
			}
			continue
		}
		if validation || (capability.ParticipateInSelection != nil && *capability.ParticipateInSelection) {
			paths = append(paths, path)
			hasMedia = hasMedia || capability.Media != nil
		}
	}
	slices.Sort(paths)

	for _, path := range paths {
		capability := capabilities[path]
		if path == dto.ParameterCapabilityRequestBodySizeBytes {
			if bodySize == nil {
				if stage == selectionV2 || stage == selectionSupportOnlyV2 {
					return newCapabilityViolation(model, path, "", "original request body size is unavailable")
				}
				continue
			}
			value := float64(*bodySize)
			rawValue := strconv.FormatInt(*bodySize, 10)
			if capability.Min != nil && value < *capability.Min {
				return newCapabilityViolation(model, path, rawValue, fmt.Sprintf("request body size must be greater than or equal to %v bytes", *capability.Min))
			}
			if capability.Max != nil && value > *capability.Max {
				return newCapabilityViolation(model, path, rawValue, fmt.Sprintf("request body size must be less than or equal to %v bytes", *capability.Max))
			}
			continue
		}
		if stage == selectionV1 && len(data) == 0 {
			continue
		}
		mediaField := supportOnly && dto.IsParameterMediaPath(path)
		if (stage == selectionV2 || stage == selectionSupportOnlyV2) && capability.SelectionPath != "" {
			path = capability.SelectionPath
		}
		if stage != selectionV1 && !checker.resolver.validJSON() {
			return newCapabilityViolation(model, path, "", "request parameters are unavailable for validation")
		}
		if path == dto.ParameterCapabilityImageInput || path == dto.ParameterCapabilityVideoInput {
			if checker.hasMediaInput(path) {
				return newCapabilityViolation(model, path, "", "parameter is not supported")
			}
			continue
		}
		resolvedPaths, err := checker.resolver.Resolve(path, capability.Required != nil && *capability.Required)
		if err != nil {
			return err
		}
		for _, resolvedPath := range resolvedPaths {
			if !checker.resolver.matchesMediaField(resolvedPath, capability) {
				continue
			}
			value := checker.resolver.get(resolvedPath)
			if mediaField && !checker.isMediaInput(resolvedPath, value) {
				continue
			}
			if reason := parameterPresenceViolation(value, capability); reason != "" {
				return newCapabilityViolation(model, resolvedPath, "", reason)
			}
			if !value.Exists() {
				continue
			}
			if reason := capabilityValueViolation(value, capability); reason != "" {
				// Keep V1's diagnostic value. V2 must not retain prompts or media.
				raw := ""
				if stage == selectionV1 {
					raw = value.Raw
				}
				return newCapabilityViolation(model, resolvedPath, raw, reason)
			}
		}
	}
	if stage == validationV2 && hasMedia {
		return checkMediaDeliveryV2(data, config, model, processor)
	}
	return nil
}

// CheckCapabilityValueV2 tests an individual field against a scalar rule.
// The caller owns wildcard expansion, virtual fields and media inspection.
func CheckCapabilityValueV2(input gjson.Result, rule dto.ParameterCapability) bool {
	// Preserve the gjson API for callers compiled against earlier relaykit versions.
	value := ojson.Result{Type: ojson.Type(input.Type), Raw: input.Raw, Str: input.Str, Num: input.Num}
	return parameterPresenceViolation(value, rule) == "" && (!value.Exists() || capabilityValueViolation(value, rule) == "")
}

func capabilityValueViolation(value ojson.Result, rule dto.ParameterCapability) string {
	if rule.Supported != nil && !*rule.Supported {
		return "parameter is not supported"
	}
	if rule.Min != nil || rule.Max != nil {
		if value.Type != ojson.Number {
			return "value must be a number"
		}
		number := value.Float()
		if rule.Min != nil && number < *rule.Min {
			return fmt.Sprintf("value must be greater than or equal to %v", *rule.Min)
		}
		if rule.Max != nil && number > *rule.Max {
			return fmt.Sprintf("value must be less than or equal to %v", *rule.Max)
		}
	}
	if len(rule.AllowedValues) > 0 && !containsAllowedValue(rule.AllowedValues, value.String()) {
		return fmt.Sprintf("value must be one of: %s", strings.Join(rule.AllowedValues, ", "))
	}
	return ""
}

func newCapabilityViolation(model string, parameter string, value string, reason string) *CapabilityViolationError {
	return &CapabilityViolationError{Model: model, Parameter: parameter, Value: value, Reason: reason}
}

// ApplyCapabilities validates and normalizes a converted upstream request.
// Optional missing parameters are left untouched so omission remains distinct from an
// explicitly supplied zero, false, or empty value.
func ApplyCapabilities(data []byte, config *dto.ParameterCapabilityConfig, model string) ([]byte, []CapabilityChange, error) {
	capabilities := config.Resolve(model)
	if len(capabilities) == 0 {
		return data, nil, nil
	}

	paths := make([]string, 0, len(capabilities))
	for path := range capabilities {
		paths = append(paths, path)
	}
	sort.Strings(paths)

	result := data
	resolver := NewJSONPathResolver(result)
	changes := make([]CapabilityChange, 0)
	for _, path := range paths {
		if path == dto.ParameterCapabilityRequestBodySizeBytes {
			continue
		}
		capability := capabilities[path]
		action := capability.OnViolation
		if action == "" {
			action = dto.ParameterCapabilityActionReject
		}
		resolvedPaths, err := resolver.Resolve(path, capability.Required != nil && *capability.Required)
		if err != nil {
			return nil, changes, err
		}
		if action == dto.ParameterCapabilityActionDrop {
			resolvedPaths = slices.Clone(resolvedPaths)
			slices.Reverse(resolvedPaths)
		}
		for _, resolvedPath := range resolvedPaths {
			if !resolver.matchesMediaField(resolvedPath, capability) {
				continue
			}
			value := resolver.get(resolvedPath)
			if reason := parameterPresenceViolation(value, capability); reason != "" {
				return nil, changes, newCapabilityViolation(model, resolvedPath, "", reason)
			}
			if !value.Exists() {
				continue
			}

			if capability.Supported != nil && !*capability.Supported {
				var err error
				result, changes, err = handleViolation(result, changes, model, resolvedPath, value.Raw, "parameter is not supported", action, nil)
				if err != nil {
					return nil, changes, err
				}
				resolver = NewJSONPathResolver(result)
				continue
			}

			if capability.Min != nil || capability.Max != nil {
				if value.Type != ojson.Number {
					var err error
					result, changes, err = handleViolation(result, changes, model, resolvedPath, value.Raw, "value must be a number", action, nil)
					if err != nil {
						return nil, changes, err
					}
					resolver = NewJSONPathResolver(result)
					continue
				}
				number := value.Float()
				clamped := number
				reason := ""
				if capability.Min != nil && number < *capability.Min {
					clamped = *capability.Min
					reason = fmt.Sprintf("value must be greater than or equal to %v", *capability.Min)
				}
				if capability.Max != nil && number > *capability.Max {
					clamped = *capability.Max
					reason = fmt.Sprintf("value must be less than or equal to %v", *capability.Max)
				}
				if reason != "" {
					var err error
					result, changes, err = handleViolation(result, changes, model, resolvedPath, value.Raw, reason, action, &clamped)
					if err != nil {
						return nil, changes, err
					}
					resolver = NewJSONPathResolver(result)
					continue
				}
			}

			if len(capability.AllowedValues) > 0 && !containsAllowedValue(capability.AllowedValues, value.String()) {
				reason := fmt.Sprintf("value must be one of: %s", strings.Join(capability.AllowedValues, ", "))
				var err error
				result, changes, err = handleViolation(result, changes, model, resolvedPath, value.Raw, reason, action, nil)
				if err != nil {
					return nil, changes, err
				}
				resolver = NewJSONPathResolver(result)
			}
		}
	}
	return result, changes, nil
}

func handleViolation(
	data []byte,
	changes []CapabilityChange,
	model string,
	parameter string,
	from string,
	reason string,
	action string,
	clampedValue *float64,
) ([]byte, []CapabilityChange, error) {
	switch action {
	case dto.ParameterCapabilityActionDrop:
		updated, err := sjson.DeleteBytes(data, parameter)
		if err != nil {
			return nil, changes, err
		}
		return updated, append(changes, CapabilityChange{Parameter: parameter, Action: action}), nil
	case dto.ParameterCapabilityActionClamp:
		if clampedValue != nil {
			updated, err := sjson.SetBytes(data, parameter, *clampedValue)
			if err != nil {
				return nil, changes, err
			}
			return updated, append(changes, CapabilityChange{
				Parameter: parameter,
				Action:    action,
				From:      from,
				To:        fmt.Sprintf("%v", *clampedValue),
			}), nil
		}
		fallthrough
	default:
		return nil, changes, &CapabilityViolationError{
			Model: model, Parameter: parameter, Value: from, Reason: reason,
		}
	}
}

func parameterPresenceViolation(value ojson.Result, capability dto.ParameterCapability) string {
	if !value.Exists() {
		if capability.Required != nil && *capability.Required {
			return "parameter is required"
		}
		return ""
	}
	if capability.NonEmpty == nil || !*capability.NonEmpty {
		return ""
	}
	empty := value.Type == ojson.Null
	if value.Type == ojson.String {
		empty = strings.TrimSpace(value.String()) == ""
	} else if value.IsObject() || value.IsArray() {
		empty = true
		value.ForEach(func(_, _ ojson.Result) bool {
			empty = false
			return false
		})
	}
	if empty {
		return "value must not be empty"
	}
	return ""
}

func containsAllowedValue(allowed []string, value string) bool {
	for _, candidate := range allowed {
		if candidate == value {
			return true
		}
	}
	return false
}
