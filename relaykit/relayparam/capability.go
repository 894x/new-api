package relayparam

import (
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"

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
func (r *jsonPathResolver) matchesMediaField(path string, capability dto.ParameterCapability) bool {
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
	mu       sync.Mutex
	resolver jsonPathResolver
	bodySize *int64
}

func NewSelectionCapabilityChecker(data []byte, bodySize *int64) *SelectionCapabilityChecker {
	if bodySize != nil {
		size := *bodySize
		bodySize = &size
	}
	return &SelectionCapabilityChecker{resolver: newJSONPathResolver(data), bodySize: bodySize}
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
	checker.mu.Lock()
	defer checker.mu.Unlock()
	data, bodySize := checker.resolver.data, checker.bodySize
	if !config.HasSelectionConstraints() {
		return nil
	}
	capabilities := config.Resolve(model)
	if len(capabilities) == 0 {
		return nil
	}

	paths := make([]string, 0, len(capabilities))
	for path, capability := range capabilities {
		if capability.ParticipateInSelection != nil && *capability.ParticipateInSelection {
			paths = append(paths, path)
		}
	}
	sort.Strings(paths)

	for _, path := range paths {
		capability := capabilities[path]
		if path == dto.ParameterCapabilityRequestBodySizeBytes {
			if bodySize == nil {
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
		if len(data) == 0 {
			continue
		}
		resolvedPaths, err := checker.resolver.resolve(path, capability.Required != nil && *capability.Required)
		if err != nil {
			return err
		}
		for _, resolvedPath := range resolvedPaths {
			if !checker.resolver.matchesMediaField(resolvedPath, capability) {
				continue
			}
			value := checker.resolver.get(resolvedPath)
			if reason := parameterPresenceViolation(value, capability); reason != "" {
				return newCapabilityViolation(model, resolvedPath, "", reason)
			}
			if !value.Exists() {
				continue
			}
			if capability.Supported != nil && !*capability.Supported {
				return newCapabilityViolation(model, resolvedPath, value.Raw, "parameter is not supported")
			}
			if capability.Min != nil || capability.Max != nil {
				if value.Type != gjson.Number {
					return newCapabilityViolation(model, resolvedPath, value.Raw, "value must be a number")
				}
				number := value.Float()
				if capability.Min != nil && number < *capability.Min {
					return newCapabilityViolation(model, resolvedPath, value.Raw, fmt.Sprintf("value must be greater than or equal to %v", *capability.Min))
				}
				if capability.Max != nil && number > *capability.Max {
					return newCapabilityViolation(model, resolvedPath, value.Raw, fmt.Sprintf("value must be less than or equal to %v", *capability.Max))
				}
			}
			if len(capability.AllowedValues) > 0 && !containsAllowedValue(capability.AllowedValues, value.String()) {
				return newCapabilityViolation(model, resolvedPath, value.Raw, fmt.Sprintf("value must be one of: %s", strings.Join(capability.AllowedValues, ", ")))
			}
		}
	}
	return nil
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
	resolver := newJSONPathResolver(result)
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
		resolvedPaths, err := resolver.resolve(path, capability.Required != nil && *capability.Required)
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
				resolver = newJSONPathResolver(result)
				continue
			}

			if capability.Min != nil || capability.Max != nil {
				if value.Type != gjson.Number {
					var err error
					result, changes, err = handleViolation(result, changes, model, resolvedPath, value.Raw, "value must be a number", action, nil)
					if err != nil {
						return nil, changes, err
					}
					resolver = newJSONPathResolver(result)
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
					resolver = newJSONPathResolver(result)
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
				resolver = newJSONPathResolver(result)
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

func parameterPresenceViolation(value gjson.Result, capability dto.ParameterCapability) string {
	if !value.Exists() {
		if capability.Required != nil && *capability.Required {
			return "parameter is required"
		}
		return ""
	}
	if capability.NonEmpty == nil || !*capability.NonEmpty {
		return ""
	}
	empty := value.Type == gjson.Null
	if value.Type == gjson.String {
		empty = strings.TrimSpace(value.String()) == ""
	} else if value.IsObject() || value.IsArray() {
		empty = true
		value.ForEach(func(_, _ gjson.Result) bool {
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
