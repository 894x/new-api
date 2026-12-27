package dto

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
)

const (
	ParameterCapabilitySelectorPattern = "pattern"
	ParameterCapabilitySelectorExact   = "exact"

	ParameterCapabilityActionReject = "reject"
	ParameterCapabilityActionDrop   = "drop"
	ParameterCapabilityActionClamp  = "clamp"

	ParameterTransformNone  = "none"
	ParameterTransformImage = "image_url_to_base64"
	ParameterTransformAudio = "audio_url_to_base64"
	ParameterTransformVideo = "video_url_to_base64"

	// ParameterCapabilityRequestBodySizeBytes is a virtual parameter populated
	// from the original client request body. It is used for V2 admission
	// and channel selection, never as a JSON field or outbound body size.
	ParameterCapabilityRequestBodySizeBytes = "$request.body_size_bytes"

	// These V2 parameters describe the presence of input media across protocols.
	// They are computed from the request, never read as client-supplied fields.
	ParameterCapabilityImageInput = "$request.image_input"
	ParameterCapabilityVideoInput = "$request.video_input"

	maxParameterCapabilityRules      = 256
	maxParameterCapabilitiesPerScope = 128
)

var parameterCapabilityPathPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]*(?:\.(?:[A-Za-z_][A-Za-z0-9_-]*|\*))*$`)

var billingSensitiveParameterPaths = map[string]struct{}{
	"max_tokens":                          {},
	"max_completion_tokens":               {},
	"max_output_tokens":                   {},
	"maxTokens":                           {},
	"maxCompletionTokens":                 {},
	"maxOutputTokens":                     {},
	"max_tokens_to_sample":                {},
	"maxTokensToSample":                   {},
	"generation_config.max_output_tokens": {},
	"generationConfig.maxOutputTokens":    {},
	"inferenceConfig.maxTokens":           {},
	"n":                                   {},
	"seconds":                             {},
	"duration":                            {},
}

// ParameterCapabilityConfig describes the request parameters accepted by a
// channel and its upstream models. Defaults apply to every model, while Rules
// add model-pattern and exact-model overrides.
type ParameterCapabilityConfig struct {
	Defaults map[string]ParameterCapability `json:"defaults,omitempty"`
	Rules    []ModelParameterCapabilityRule `json:"rules,omitempty"`
}

type ModelParameterCapabilityRule struct {
	Name       string                         `json:"name,omitempty"`
	Selector   ParameterCapabilitySelector    `json:"selector"`
	Parameters map[string]ParameterCapability `json:"parameters,omitempty"`
}

type ParameterCapabilitySelector struct {
	Type  string `json:"type"`
	Value string `json:"value"`
}

type ParameterCapability struct {
	Media                  *MediaCapability `json:"media,omitempty"`
	Transform              string           `json:"transform,omitempty"`
	AcceptedFormats        []string         `json:"accepted_formats,omitempty"`
	Supported              *bool            `json:"supported,omitempty"`
	Min                    *float64         `json:"min,omitempty"`
	Max                    *float64         `json:"max,omitempty"`
	AllowedValues          []string         `json:"allowed_values,omitempty"`
	OnViolation            string           `json:"on_violation,omitempty"`
	ParticipateInSelection *bool            `json:"participate_in_selection,omitempty"`
	SelectionPath          string           `json:"selection_path,omitempty"`
	// Required checks missing leaves within existing wildcard parents.
	Required *bool `json:"required,omitempty"`
	// NonEmpty rejects null, blank strings, and empty collections, preserving zero and false.
	NonEmpty *bool `json:"non_empty,omitempty"`
}

func (c *ParameterCapabilityConfig) Validate() error {
	return c.validate(false)
}

func (c *ParameterCapabilityConfig) validate(v2 bool) error {
	if c == nil {
		return nil
	}
	if err := validateParameterCapabilityMap(c.Defaults, v2); err != nil {
		return fmt.Errorf("invalid parameter capability defaults: %w", err)
	}
	if len(c.Rules) > maxParameterCapabilityRules {
		return fmt.Errorf("too many parameter capability rules: %d", len(c.Rules))
	}
	for i, rule := range c.Rules {
		if err := rule.Selector.Validate(); err != nil {
			return fmt.Errorf("invalid parameter capability rule %d: %w", i+1, err)
		}
		if err := validateParameterCapabilityMap(rule.Parameters, v2); err != nil {
			return fmt.Errorf("invalid parameter capability rule %d: %w", i+1, err)
		}
	}
	return nil
}

// ValidateV2 checks declarations in their own scope. Pass the concrete model
// names served by the policy so overlapping pattern rules are checked together.
// Exact selectors can always be checked, even without a model catalog.
func (c *ParameterCapabilityConfig) ValidateV2(channel bool, models ...string) error {
	return c.validateV2(channel, false, models...)
}

// ValidateSupportOnlyV2 checks newly published policies. ValidateV2 remains
// available for loading earlier V2 releases with native media constraints.
func (c *ParameterCapabilityConfig) ValidateSupportOnlyV2(channel bool, models ...string) error {
	return c.validateV2(channel, true, models...)
}

func (c *ParameterCapabilityConfig) validateV2(channel, supportOnly bool, models ...string) error {
	if c == nil {
		return nil
	}
	if err := c.validate(true); err != nil {
		return err
	}
	if err := validateReadOnlyCapabilities(c.Defaults, channel, supportOnly); err != nil {
		return fmt.Errorf("invalid parameter capability defaults: %w", err)
	}
	if len(c.Rules) == 0 {
		return nil
	}
	names := make(map[string]struct{}, len(models)+len(c.Rules))
	for _, model := range models {
		names[model] = struct{}{}
	}
	for i, rule := range c.Rules {
		if err := validateReadOnlyCapabilities(rule.Parameters, channel, supportOnly); err != nil {
			return fmt.Errorf("invalid parameter capability rule %d: %w", i+1, err)
		}
		if rule.Selector.Type == ParameterCapabilitySelectorExact {
			names[strings.TrimSpace(rule.Selector.Value)] = struct{}{}
		}
	}
	for model := range names {
		if err := validateReadOnlyCapabilities(c.Resolve(model), channel, supportOnly); err != nil {
			return fmt.Errorf("invalid resolved capabilities for model %q: %w", model, err)
		}
	}
	return nil
}

func validateReadOnlyCapabilities(parameters map[string]ParameterCapability, channel, supportOnly bool) error {
	for path, capability := range parameters {
		if supportOnly && capability.Media != nil {
			return fmt.Errorf("parameter %s: media delivery belongs to parameter overrides", path)
		}
		if path == ParameterCapabilityImageInput || path == ParameterCapabilityVideoInput || (supportOnly && IsParameterMediaPath(path)) {
			if capability.Supported == nil || capability.Media != nil || capability.Transform != "" || capability.AcceptedFormats != nil ||
				capability.Min != nil || capability.Max != nil || capability.AllowedValues != nil || capability.OnViolation != "" ||
				capability.ParticipateInSelection != nil || capability.SelectionPath != "" || capability.Required != nil || capability.NonEmpty != nil {
				return fmt.Errorf("parameter %s: image and video inputs only accept an explicit supported boolean", path)
			}
			continue
		}
		if capability.OnViolation != "" || capability.Transform != "" {
			return fmt.Errorf("parameter %s: V2 capabilities cannot specify on_violation or transform", path)
		}
		if media := capability.Media; media != nil && (media.Conversions.URLToBase64 != nil || media.Conversions.Base64ToURL != nil) {
			return fmt.Errorf("parameter %s: V2 media conversions belong to parameter overrides", path)
		}
		if !channel && (capability.ParticipateInSelection != nil || capability.SelectionPath != "") {
			return fmt.Errorf("parameter %s: only channel policies can specify selection rules", path)
		}
		if capability.SelectionPath != "" && (path == ParameterCapabilityRequestBodySizeBytes || !parameterCapabilityPathPattern.MatchString(capability.SelectionPath) || capability.Media != nil) {
			return fmt.Errorf("parameter %s: invalid selection_path", path)
		}
		if capability.Required != nil && *capability.Required && capability.Supported != nil && !*capability.Supported {
			return fmt.Errorf("parameter %s cannot be both required and unsupported", path)
		}
		if capability.Min != nil && capability.Max != nil && *capability.Min > *capability.Max {
			return fmt.Errorf("parameter %s minimum cannot exceed maximum", path)
		}
	}
	return nil
}

func (s ParameterCapabilitySelector) Validate() error {
	value := strings.TrimSpace(s.Value)
	if value == "" {
		return fmt.Errorf("model selector value is required")
	}
	switch s.Type {
	case ParameterCapabilitySelectorExact:
		return nil
	case ParameterCapabilitySelectorPattern:
		return nil
	default:
		return fmt.Errorf("unsupported model selector type %q", s.Type)
	}
}

func (s ParameterCapabilitySelector) Matches(model string) bool {
	value := strings.TrimSpace(s.Value)
	switch s.Type {
	case ParameterCapabilitySelectorExact:
		return model == value
	case ParameterCapabilitySelectorPattern:
		return matchModelCapabilityPattern(model, value)
	default:
		return false
	}
}

// Resolve returns the effective parameter constraints for an upstream model.
// Pattern rules are applied in declaration order, followed by exact rules.
func (c *ParameterCapabilityConfig) Resolve(model string) map[string]ParameterCapability {
	if c == nil {
		return nil
	}
	result := make(map[string]ParameterCapability, len(c.Defaults))
	mergeParameterCapabilityMap(result, c.Defaults)
	for _, rule := range c.Rules {
		if rule.Selector.Type == ParameterCapabilitySelectorPattern && rule.Selector.Matches(model) {
			mergeParameterCapabilityMap(result, rule.Parameters)
		}
	}
	for _, rule := range c.Rules {
		if rule.Selector.Type == ParameterCapabilitySelectorExact && rule.Selector.Matches(model) {
			mergeParameterCapabilityMap(result, rule.Parameters)
		}
	}
	return result
}

// ParameterMediaInputField maps unambiguous field names to their media kind.
// Protocol-specific containers such as source and inlineData need the type
// of the actual content block and are handled separately.
func ParameterMediaInputField(name string) string {
	switch name {
	case "image", "images", "image_url", "image_urls", "imageUrl", "imageUrls", "input_image", "input_images",
		"image_base64", "image_refs", "image_tail", "reference_image", "reference_images",
		"start_frame", "end_frame", "first_frame_image", "last_frame_image",
		"first_frame_url", "last_frame_url", "img_url", "input_reference":
		return ParameterCapabilityImageInput
	case "video", "videos", "video_url", "video_urls", "videoUrl", "videoUrls", "input_video", "input_videos",
		"reference_video", "reference_videos", "video_refs", "video_reference":
		return ParameterCapabilityVideoInput
	}
	return ""
}

// IsParameterMediaPath identifies support-only declarations. A concrete path
// still applies only to that field, even when its last segment is recognized.
func IsParameterMediaPath(path string) bool {
	if path == ParameterCapabilityImageInput || path == ParameterCapabilityVideoInput {
		return true
	}
	field, _ := strings.CutSuffix(path, ".url")
	if ParameterMediaInputField(field[strings.LastIndexByte(field, '.')+1:]) != "" {
		return true
	}
	for _, suffix := range []string{"content.*.source", "parts.*.inlineData", "parts.*.inline_data", "parts.*.fileData", "parts.*.file_data"} {
		if path == suffix || strings.HasSuffix(path, "."+suffix) {
			return true
		}
	}
	return false
}

func (c *ParameterCapabilityConfig) HasSelectionConstraints() bool {
	if c == nil {
		return false
	}
	for path, capability := range c.Defaults {
		if path == ParameterCapabilityImageInput || path == ParameterCapabilityVideoInput ||
			(capability.ParticipateInSelection != nil && *capability.ParticipateInSelection) {
			return true
		}
	}
	for _, rule := range c.Rules {
		for path, capability := range rule.Parameters {
			if path == ParameterCapabilityImageInput || path == ParameterCapabilityVideoInput ||
				(capability.ParticipateInSelection != nil && *capability.ParticipateInSelection) {
				return true
			}
		}
	}
	return false
}

func validateParameterCapabilityMap(parameters map[string]ParameterCapability, v2 bool) error {
	if len(parameters) > maxParameterCapabilitiesPerScope {
		return fmt.Errorf("too many parameters in one scope: %d", len(parameters))
	}
	for path, capability := range parameters {
		if v2 && (path == ParameterCapabilityImageInput || path == ParameterCapabilityVideoInput) {
			continue
		}
		if len(capability.AcceptedFormats) > 0 {
			if capability.ImageTargetMIME() == "" {
				return fmt.Errorf("parameter %s requires an image conversion for accepted_formats", path)
			}
			for i, format := range capability.AcceptedFormats {
				name, ok := strings.CutPrefix(format, "image/")
				if !ok || !isImageFormat(name) || slices.Contains(capability.AcceptedFormats[:i], format) {
					return fmt.Errorf("parameter %s has an invalid or duplicate accepted image format", path)
				}
			}
		}
		if path == ParameterCapabilityRequestBodySizeBytes {
			if capability.Media != nil || capability.Transform != "" || capability.Supported != nil || capability.Required != nil || capability.NonEmpty != nil || len(capability.AllowedValues) > 0 {
				return fmt.Errorf("parameter %s only supports min, max, reject, and channel selection", path)
			}
			if capability.OnViolation != "" && capability.OnViolation != ParameterCapabilityActionReject {
				return fmt.Errorf("parameter %s only supports reject on violation", path)
			}
			if capability.Min != nil {
				minValue := *capability.Min
				if math.IsNaN(minValue) || math.IsInf(minValue, 0) || minValue < 0 ||
					minValue > float64(1<<53-1) || math.Trunc(minValue) != minValue {
					return fmt.Errorf("parameter %s minimum must be a non-negative integer byte count", path)
				}
			}
			if capability.Max != nil {
				maxValue := *capability.Max
				if math.IsNaN(maxValue) || math.IsInf(maxValue, 0) || maxValue < 0 ||
					maxValue > float64(1<<53-1) || math.Trunc(maxValue) != maxValue {
					return fmt.Errorf("parameter %s maximum must be a non-negative integer byte count", path)
				}
			}
			if capability.Min != nil && capability.Max != nil && *capability.Min > *capability.Max {
				return fmt.Errorf("parameter %s minimum cannot exceed maximum", path)
			}
			continue
		}
		if ((capability.Required != nil && *capability.Required) || (capability.NonEmpty != nil && *capability.NonEmpty)) &&
			capability.OnViolation != "" && capability.OnViolation != ParameterCapabilityActionReject {
			return fmt.Errorf("parameter %s: presence checks must reject incompatible values", path)
		}
		if capability.Media != nil {
			if err := capability.Media.Validate(); err != nil {
				return fmt.Errorf("parameter %s: %w", path, err)
			}
			if !strings.HasSuffix(path, ".video_url") && !strings.HasSuffix(path, ".video_url.url") && !strings.HasSuffix(path, ".source") {
				return fmt.Errorf("parameter %s: video media capabilities require a video_url or Messages source field", path)
			}
			if capability.OnViolation != "" && capability.OnViolation != ParameterCapabilityActionReject {
				return fmt.Errorf("parameter %s: media capabilities must reject incompatible values", path)
			}
		}
		switch capability.Transform {
		case "", ParameterTransformNone, ParameterTransformImage, ParameterTransformAudio, ParameterTransformVideo:
		default:
			if capability.ImageTargetMIME() == "" {
				return fmt.Errorf("parameter %s has unsupported input transform %q", path, capability.Transform)
			}
			if capability.Media != nil {
				return fmt.Errorf("parameter %s cannot combine image conversion with video delivery", path)
			}
		}
		if capability.HasMediaTransform() {
			if _, sensitive := billingSensitiveParameterPaths[path]; sensitive {
				return fmt.Errorf("billing-sensitive parameter %s cannot use a media transform", path)
			}
			if capability.Min != nil || capability.Max != nil || len(capability.AllowedValues) > 0 {
				return fmt.Errorf("parameter %s cannot combine media conversion with numeric or allowed-value constraints", path)
			}
		}
		if !parameterCapabilityPathPattern.MatchString(path) {
			return fmt.Errorf("invalid parameter path %q", path)
		}
		if capability.Min != nil && capability.Max != nil && *capability.Min > *capability.Max {
			return fmt.Errorf("parameter %s minimum cannot exceed maximum", path)
		}
		switch capability.OnViolation {
		case "", ParameterCapabilityActionReject, ParameterCapabilityActionDrop, ParameterCapabilityActionClamp:
		default:
			return fmt.Errorf("parameter %s has unsupported violation action %q", path, capability.OnViolation)
		}
		if capability.OnViolation == ParameterCapabilityActionClamp && capability.Min == nil && capability.Max == nil {
			return fmt.Errorf("parameter %s uses clamp without a numeric boundary", path)
		}
		if _, billingSensitive := billingSensitiveParameterPaths[path]; billingSensitive &&
			capability.OnViolation != "" && capability.OnViolation != ParameterCapabilityActionReject {
			return fmt.Errorf("billing-sensitive parameter %s must reject incompatible values", path)
		}
	}
	return nil
}

func mergeParameterCapabilityMap(target map[string]ParameterCapability, source map[string]ParameterCapability) {
	for path, override := range source {
		base := target[path]
		base.Media = MergeMediaCapability(base.Media, override.Media)
		if override.Transform != "" {
			base.Transform = override.Transform
			// Keep the format list with its fallback. An explicit new transform
			// replaces both, including when an exact model disables conversion.
			base.AcceptedFormats = slices.Clone(override.AcceptedFormats)
		}
		if override.Supported != nil {
			base.Supported = override.Supported
		}
		if override.Required != nil {
			base.Required = override.Required
		}
		if override.NonEmpty != nil {
			base.NonEmpty = override.NonEmpty
		}
		if override.Min != nil {
			base.Min = override.Min
		}
		if override.Max != nil {
			base.Max = override.Max
		}
		if len(override.AllowedValues) > 0 {
			base.AllowedValues = append([]string(nil), override.AllowedValues...)
		}
		if override.OnViolation != "" {
			base.OnViolation = override.OnViolation
		}
		if override.ParticipateInSelection != nil {
			base.ParticipateInSelection = override.ParticipateInSelection
		}
		if override.SelectionPath != "" {
			base.SelectionPath = override.SelectionPath
		}
		target[path] = base
	}
}

// ImageTargetMIME is empty for URL embedding, which preserves the source bytes.
func (c ParameterCapability) ImageTargetMIME() string {
	if format, ok := strings.CutPrefix(c.Transform, "image_to_"); ok && isImageFormat(format) {
		return "image/" + format
	}
	return ""
}

func isImageFormat(format string) bool {
	switch format {
	case "jpeg", "png", "gif", "webp", "bmp", "heic", "heif":
		return true
	}
	return false
}

func (c ParameterCapability) HasMediaTransform() bool {
	return c.Media != nil || (c.Transform != "" && c.Transform != ParameterTransformNone)
}

func (c *ParameterCapabilityConfig) HasMediaTransforms(model string) bool {
	for _, capability := range c.Resolve(model) {
		if capability.HasMediaTransform() && (capability.Supported == nil || *capability.Supported) {
			return true
		}
	}
	return false
}

func matchModelCapabilityPattern(model string, pattern string) bool {
	modelRunes := []rune(model)
	patternRunes := []rune(pattern)
	modelIndex, patternIndex := 0, 0
	starIndex, starMatchIndex := -1, 0

	for modelIndex < len(modelRunes) {
		if patternIndex < len(patternRunes) &&
			(patternRunes[patternIndex] == '?' || patternRunes[patternIndex] == modelRunes[modelIndex]) {
			modelIndex++
			patternIndex++
			continue
		}
		if patternIndex < len(patternRunes) && patternRunes[patternIndex] == '*' {
			starIndex = patternIndex
			starMatchIndex = modelIndex
			patternIndex++
			continue
		}
		if starIndex == -1 {
			return false
		}
		patternIndex = starIndex + 1
		starMatchIndex++
		modelIndex = starMatchIndex
	}

	for patternIndex < len(patternRunes) && patternRunes[patternIndex] == '*' {
		patternIndex++
	}
	return patternIndex == len(patternRunes)
}
