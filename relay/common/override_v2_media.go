package common

import (
	"fmt"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/relayparam"
)

func compileMediaAction(op ParamOperation, fields map[string]any) (*policyAction, error) {
	target, _ := fields["target"].(string)
	kind, _ := fields["kind"].(string)
	if _, exists := fields["kind"]; exists && kind == "" {
		return nil, fmt.Errorf("invalid media kind")
	}
	delivery, hasDelivery := fields["delivery"]
	if hasDelivery || target == "auto" {
		if !hasDelivery || kind != "video" || target != "auto" {
			return nil, fmt.Errorf("delivery requires an explicit video kind and auto target")
		}
		for _, key := range []string{"accepted_formats", "value", "keep_origin", "from", "to"} {
			if _, exists := fields[key]; exists {
				return nil, fmt.Errorf("unexpected %s in video delivery", key)
			}
		}
	}
	for part := range strings.SplitSeq(op.Path, ".") {
		if policyBillingField(policyKeySeparators.Replace(strings.ToLower(part))) {
			return nil, fmt.Errorf("media conversion cannot target a billing parameter")
		}
	}
	if kind == "" {
		path := "." + op.Path
		switch {
		case strings.HasSuffix(path, ".video_url"), strings.HasSuffix(path, ".video_url.url"):
			kind = "video"
		case strings.HasSuffix(path, ".input_audio"), strings.HasSuffix(path, ".input_audio.data"),
			strings.HasSuffix(path, ".audio_url"), strings.HasSuffix(path, ".audio_url.url"):
			kind = "audio"
		case strings.HasSuffix(op.Path, ".source") && (target == "base64" || target == "url"):
			kind = "video"
		case strings.HasPrefix(target, "image/"), strings.HasSuffix(path, ".image_url"), strings.HasSuffix(path, ".image_url.url"):
			kind = "image"
		}
	}
	action := &policyAction{}
	if formats, exists := fields["accepted_formats"]; exists {
		encoded, err := common.Marshal(formats)
		if err != nil || common.Unmarshal(encoded, &action.rule.AcceptedFormats) != nil || len(action.rule.AcceptedFormats) == 0 {
			return nil, fmt.Errorf("accepted_formats requires a non-empty array of image formats")
		}
	}
	switch {
	case kind == "video" && target == "base64" && !strings.HasSuffix(op.Path, ".video_url") &&
		!strings.HasSuffix(op.Path, ".video_url.url") && !strings.HasSuffix(op.Path, ".source"):
		// V1 URL embedding was also available on custom vendor paths. Such
		// fields have no video delivery schema and use the original transformer.
		action.rule.Transform = dto.ParameterTransformVideo
	case kind == "video" && (target == "url" || target == "base64" || target == "auto"):
		// The same model selector must apply during conversion and the final
		// wire check, even after other operations have changed the body.
		for _, cond := range op.Conditions {
			if (cond.Path != "model" && cond.Path != "upstream_model") || cond.ValuePath != "" {
				return nil, fmt.Errorf("video conversion conditions must depend on the model alone")
			}
		}
		action.videoTarget = target
		if hasDelivery {
			media, err := compileVideoDelivery(delivery)
			if err != nil {
				return nil, err
			}
			action.rule.Media = media
		} else {
			action.rule = action.videoRule(dto.ParameterCapability{})
		}
	case kind == "image" && target == "base64":
		action.rule.Transform = dto.ParameterTransformImage
	case kind == "image" && strings.HasPrefix(target, "image/"):
		action.rule.Transform = "image_to_" + strings.TrimPrefix(target, "image/")
	case kind == "audio" && target == "base64":
		action.rule.Transform = dto.ParameterTransformAudio
	default:
		return nil, fmt.Errorf("unsupported media kind or target")
	}
	config := &dto.ParameterCapabilityConfig{Defaults: map[string]dto.ParameterCapability{op.Path: action.rule}}
	if err := config.Validate(); err != nil {
		return nil, err
	}
	return action, nil
}

// A migrated policy carries the resolved format constraints and BOTH allowed
// directions in one operation. Decoding must not silently drop a misspelled
// limit, a null flag or a conversion to an unsupported format.
func compileVideoDelivery(raw any) (*dto.MediaCapability, error) {
	var media dto.MediaCapability
	data, err := common.Marshal(raw)
	if err != nil || relayparam.ValidatePolicyConfigJSON(data, &media) != nil || common.Unmarshal(data, &media) != nil {
		return nil, fmt.Errorf("invalid video delivery")
	}
	nulls, err := relayparam.InspectPolicyJSON(data, func(_ string, first byte) bool { return first == 'n' })
	if err != nil || len(nulls) != 0 {
		return nil, fmt.Errorf("video delivery fields cannot be null")
	}
	url := media.Formats["url"].Supported
	base64 := media.Formats["base64"].Supported
	allowsURL := url != nil && *url
	allowsBase64 := base64 != nil && *base64
	if !allowsURL && !allowsBase64 {
		return nil, fmt.Errorf("video delivery requires a supported format")
	}
	if !allowsURL && media.Conversions.Base64ToURL != nil && *media.Conversions.Base64ToURL ||
		!allowsBase64 && media.Conversions.URLToBase64 != nil && *media.Conversions.URLToBase64 {
		return nil, fmt.Errorf("video conversion requires a supported target format")
	}
	return &media, nil
}

// ValidateSupportOnlyOverrideV2 uses the V2 compiler so that the inferred media
// kind and model selector are identical at publication and execution.
func ValidateSupportOnlyOverrideV2(override map[string]any, channel bool) error {
	ops, err := compilePolicyOperations(override, channel)
	if err != nil {
		return err
	}
	return validateMediaMode(ops, channel, true)
}

func validateMediaMode(ops []ParamOperation, channel, supportOnly bool) error {
	for i, op := range ops {
		if op.Mode != "convert_media" {
			continue
		}
		if !supportOnly {
			if op.action.videoTarget == "auto" {
				return fmt.Errorf("video delivery requires a support-only media policy")
			}
			continue
		}
		if !channel && (op.action.rule.Transform != dto.ParameterTransformAudio || dto.IsParameterMediaPath(op.Path)) {
			return fmt.Errorf("parameter override operation %d: image and video conversion require a channel", i+1)
		}
		if op.action.videoTarget != "auto" {
			continue
		}
		// Earlier ordinary operations supply the input. A second conversion
		// or a later rewrite can undo a limit, change a source discriminator
		// or cause two opposite conversions of the same input.
		model := exactOverrideModel(op)
		for j, other := range ops {
			if j == i || j < i && other.Mode != "convert_media" {
				continue
			}
			if otherModel := exactOverrideModel(other); model != "" && otherModel != "" && model != otherModel {
				continue
			}
			var paths []string
			switch other.Mode {
			case "move":
				paths = []string{other.From, other.To}
			case "copy":
				paths = []string{other.To}
			case "sync_fields":
				from, _ := parseSyncTarget(other.From)
				to, _ := parseSyncTarget(other.To)
				paths = []string{from.key, to.key}
			default:
				if isPathBasedOperation(other.Mode) || isPolicyPathOperation(other.Mode) {
					paths = []string{other.Path}
				}
			}
			for _, path := range paths {
				if deliveryPathsOverlap(op.Path, path) {
					return fmt.Errorf("video delivery operation %d conflicts with override operation %d", i+1, j+1)
				}
			}
		}
	}
	return nil
}

func exactOverrideModel(op ParamOperation) string {
	if len(op.Conditions) != 1 {
		return ""
	}
	cond := op.Conditions[0]
	if cond.Path != "model" && cond.Path != "upstream_model" || !strings.EqualFold(cond.Mode, "full") ||
		cond.Invert || cond.PassMissingKey || cond.ValuePath != "" {
		return ""
	}
	model, _ := cond.Value.(string)
	return model
}

func deliveryPathsOverlap(delivery, write string) bool {
	target, other := relayparam.JSONPathSegments(delivery), relayparam.JSONPathSegments(write)
	for i := range min(len(target), len(other)) {
		if target[i] == "*" || other[i] == "*" || target[i] == other[i] {
			continue
		}
		// Messages identifies a video by the block type or source MIME type.
		return i == len(target)-1 && target[i] == "source" && other[i] == "type"
	}
	return true
}

// CheckMediaDeliveryOverridesV2 validates the actual wire representation.
// A model-scoped delivery may have run before a protocol rebuilt the payload.
// Never replay a conversion, and never trust a previous conversion's result.
func (info *RelayInfo) CheckMediaDeliveryOverridesV2(data []byte) error {
	if !info.HasChannelMeta() {
		return nil
	}
	raw, exists := info.ParamOverride["operations"]
	if !exists {
		return nil
	}
	entries, ok := overrideOperationMaps(raw)
	if !ok {
		return fmt.Errorf("invalid parameter override operations")
	}
	var deliveries []map[string]any
	for _, entry := range entries {
		if _, exists := entry["delivery"]; exists {
			deliveries = append(deliveries, entry)
		}
	}
	if len(deliveries) == 0 {
		return nil
	}
	ops, err := compilePolicyOperations(map[string]any{"operations": deliveries}, true)
	if err != nil {
		return err
	}
	context, err := marshalContextJSON(policyContext(info, true))
	if err != nil {
		return err
	}
	rules := make(map[string]dto.ParameterCapability, len(ops))
	for _, op := range ops {
		matched, err := checkConditions(nil, context, op.Conditions, op.Logic)
		if err != nil {
			return err
		}
		if !matched {
			continue
		}
		if _, exists := rules[op.Path]; exists {
			return fmt.Errorf("overlapping video deliveries")
		}
		rules[op.Path] = op.action.rule
	}
	if len(rules) == 0 {
		return nil
	}
	return relayparam.CheckCapabilitiesV2WithMedia(data, nil, &dto.ParameterCapabilityConfig{Defaults: rules}, info.ParameterPolicyModelName(), info.MediaProcessor)
}

// Adding a direction to this resolved, private copy does not relax format or
// size limits. If both input forms are allowed, normal native delivery wins.
func (action *policyAction) videoRule(rule dto.ParameterCapability) dto.ParameterCapability {
	if rule.Media == nil {
		rule.Media = &dto.MediaCapability{Kind: "video", Formats: map[string]dto.MediaFormatCapability{
			action.videoTarget: {Supported: new(true)},
		}}
	} else {
		rule.Media = dto.MergeMediaCapability(nil, rule.Media)
	}
	if action.videoTarget == "base64" {
		rule.Media.Conversions.URLToBase64 = new(true)
	} else {
		rule.Media.Conversions.Base64ToURL = new(true)
	}
	return rule
}

// MatchVideoOverrideV2 lets migration use the same model selector as historical
// V2 routing. Keys are zero-based operation indexes. A missing key denotes an
// operation that never participated in structured video delivery.
func MatchVideoOverrideV2(override map[string]any, model string) (map[int]bool, error) {
	_, matched, err := matchLegacyVideoOverrides(override, model)
	return matched, err
}

func matchLegacyVideoOverrides(override map[string]any, model string) ([]ParamOperation, map[int]bool, error) {
	ops, err := compilePolicyOperations(override, true)
	if err != nil {
		return nil, nil, err
	}
	context, err := marshalContextJSON(map[string]any{"model": model, "upstream_model": model})
	if err != nil {
		return nil, nil, err
	}
	matches := make(map[int]bool)
	for i, op := range ops {
		if op.action == nil || op.action.videoTarget == "" || op.action.videoTarget == "auto" {
			continue
		}
		matched, err := checkConditions(nil, context, op.Conditions, op.Logic)
		if err != nil {
			return nil, nil, err
		}
		matches[i] = matched
	}
	return ops, matches, nil
}

// MediaDeliveryConfigV2 projects explicit video operations for the selected
// upstream model into a temporary plan. Callers can compare delivery tiers
// with PlanMediaDelivery without executing a conversion or editing the policy.
func MediaDeliveryConfigV2(config *dto.ParameterCapabilityConfig, model string, override map[string]any) (*dto.ParameterCapabilityConfig, error) {
	if !HasMediaOverrideV2(override) {
		return config, nil
	}
	ops, matches, err := matchLegacyVideoOverrides(override, model)
	if err != nil {
		return nil, err
	}
	rules := config.Resolve(model)
	if rules == nil {
		rules = make(map[string]dto.ParameterCapability)
	}
	for i, op := range ops {
		if matches[i] {
			rules[op.Path] = op.action.videoRule(rules[op.Path])
		}
	}
	return &dto.ParameterCapabilityConfig{Defaults: rules}, nil
}
