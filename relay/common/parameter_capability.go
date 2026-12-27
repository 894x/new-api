package common

import (
	"bytes"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/relayparam"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/setting/model_setting"
	"github.com/tidwall/gjson"
)

// FormCapabilityParameters observes wire fields without rewriting the form.
// Keep repeated values instead of silently accepting only the first one.
func FormCapabilityParameters(fields map[string][]string) ([]byte, error) {
	values := make(map[string]any, len(fields))
	for key, entries := range fields {
		if len(entries) != 1 {
			values[key] = entries
			continue
		}
		value := entries[0]
		if number := gjson.Parse(value); number.Type == gjson.Number && gjson.Valid(value) {
			values[key] = number.Num
		} else {
			values[key] = value
		}
	}
	return common.Marshal(values)
}

// MultipartCapabilityParameters reads the already bounded upload or outbound
// buffer. Observe file presence without loading file contents into JSON.
func MultipartCapabilityParameters(body io.Reader, contentType string) ([]byte, error) {
	_, params, err := mime.ParseMediaType(contentType)
	if err != nil {
		return nil, err
	}
	reader := multipart.NewReader(body, params["boundary"])
	fields := make(map[string][]string)
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			return FormCapabilityParameters(fields)
		}
		if err != nil {
			return nil, err
		}
		name := part.FormName()
		if part.FileName() != "" {
			fields[name] = append(fields[name], "[file]")
			continue
		}
		value, err := io.ReadAll(part)
		if err != nil {
			return nil, err
		}
		fields[name] = append(fields[name], string(value))
	}
}

// CheckFixedRequestBody validates signed or multipart payloads that cannot be
// edited without rebuilding boundaries or changing a plugin's signature.
func (info *RelayInfo) CheckFixedRequestBody(body []byte, contentType string) error {
	if info.UsesParameterPolicyV2() {
		var err error
		mediaType, _, _ := mime.ParseMediaType(contentType)
		switch mediaType {
		case "multipart/form-data":
			body, err = MultipartCapabilityParameters(bytes.NewReader(body), contentType)
		case "application/x-www-form-urlencoded":
			var fields url.Values
			fields, err = url.ParseQuery(string(body))
			if err == nil {
				body, err = FormCapabilityParameters(fields)
			}
		}
		if err != nil {
			return info.ChannelParameterPolicyFailure("channel_fixed", errors.New("invalid fixed form body"))
		}
		_, err = info.applyChannelPolicyV2(body, true, nil)
		return err
	}
	if !info.HasChannelMeta() || !info.HasUserParameterCapabilities {
		return nil
	}
	if mediaType, _, _ := mime.ParseMediaType(contentType); mediaType == "multipart/form-data" {
		var err error
		body, err = MultipartCapabilityParameters(bytes.NewReader(body), contentType)
		if err != nil {
			return &relayparam.CapabilityViolationError{Model: info.UpstreamModelName, Parameter: "parameter_capabilities", Reason: "invalid multipart request"}
		}
	}
	if violation := info.checkUnmodifiedParameters(body); violation != nil {
		return violation
	}
	if info.HasMediaTransforms() {
		config := info.ChannelOtherSettings.ParameterCapabilities
		model := info.UpstreamModelName
		_, tier, err := relayparam.PlanMediaDelivery(body, config, model, info.MediaProcessor, false)
		if err != nil {
			return err
		}
		if tier != 0 {
			return &relayparam.CapabilityViolationError{Model: model, Parameter: "parameter_capabilities", Reason: "a fixed request body cannot be converted"}
		}
		// A nil transformer rejects media that would require a rewrite.
		_, _, err = relayparam.ApplyMediaTransforms(body, config, model, nil)
		return err
	}
	return nil
}

func ApplyParameterCapabilitiesWithRelayInfo(jsonData []byte, info *RelayInfo) ([]byte, error) {
	if info == nil {
		return jsonData, nil
	}
	info.ParameterCapabilityAudit = nil
	if info.ChannelMeta == nil {
		return jsonData, nil
	}
	config := info.ChannelOtherSettings.ParameterCapabilities
	if config == nil && !info.ParameterMediaSupportOnly {
		return jsonData, nil
	}
	if info.UsesParameterPolicyV2() {
		var err error
		if info.ParameterMediaSupportOnly {
			err = relayparam.CheckSupportOnlyCapabilitiesV2(jsonData, nil, config, info.ParameterPolicyModelName())
			if err == nil {
				err = info.CheckMediaDeliveryOverridesV2(jsonData)
			}
		} else {
			err = relayparam.CheckCapabilitiesV2WithMedia(jsonData, nil, config, info.ParameterPolicyModelName(), info.MediaProcessor)
		}
		if err != nil {
			return nil, info.ChannelParameterPolicyFailure("channel_validation", err)
		}
		if info.parameterPolicyObserver != nil && info.ParameterPolicyStage != "channel_validation" {
			info.ParameterPolicyStage = "channel_validation"
			info.parameterPolicyObserver.ObserveChannelPolicy(info.ChannelId, info.UsingGroup, "channel_validation", "pass", "", nil)
		}
		return jsonData, nil
	}
	model := info.UpstreamModelName
	if model == "" {
		model = info.OriginModelName
	}
	result, changes, err := relayparam.ApplyCapabilities(
		jsonData,
		info.ChannelOtherSettings.ParameterCapabilities,
		model,
	)
	info.ParameterCapabilityAudit = changes
	if err == nil && len(changes) > 0 && info.HasUserParameterCapabilities {
		// A clamp may land outside the permitted enum, and dropping a parent
		// can invalidate a required child. Check the actual outgoing result.
		if violation := info.checkUnmodifiedParameters(result); violation != nil {
			return nil, violation
		}
	}
	return result, err
}

func (info *RelayInfo) checkUnmodifiedParameters(data []byte) *relayparam.CapabilityViolationError {
	model := info.UpstreamModelName
	if model == "" {
		model = info.OriginModelName
	}
	rules := info.ChannelOtherSettings.ParameterCapabilities.Resolve(model)
	delete(rules, dto.ParameterCapabilityRequestBodySizeBytes)
	if len(rules) == 0 {
		return nil
	}
	if !gjson.ValidBytes(data) {
		return &relayparam.CapabilityViolationError{Model: model, Parameter: "parameter_capabilities", Reason: "request parameters are unavailable for validation"}
	}
	for key, rule := range rules {
		rule.OnViolation = dto.ParameterCapabilityActionReject
		rules[key] = rule
	}
	if _, _, err := relayparam.ApplyCapabilities(data, &dto.ParameterCapabilityConfig{Defaults: rules}, model); err != nil {
		if violation, ok := AsParameterCapabilityViolation(err); ok {
			return violation
		}
		return &relayparam.CapabilityViolationError{Model: model, Parameter: "parameter_capabilities", Reason: err.Error()}
	}
	return nil
}

// ApplyRequestPoliciesWithRelayInfo applies administrator request rewrites
// first, then validates the final upstream body against model capabilities.
func ApplyRequestPoliciesWithRelayInfo(jsonData []byte, info *RelayInfo, transformers ...relayparam.MediaTransformer) ([]byte, error) {
	if info.UsesParameterPolicyV2() {
		var transformer relayparam.MediaTransformer
		if len(transformers) > 0 {
			transformer = transformers[0]
		}
		// Some protocol-specific handlers always convert before arriving
		// here. A fixed-body request must never silently send that conversion.
		if model_setting.GetGlobalSettings().PassThroughRequestEnabled || info.ChannelSetting.PassThroughBodyEnabled {
			if len(info.parameterPolicyBody) == 0 {
				return nil, info.ChannelParameterPolicyFailure("channel_fixed", errors.New("passthrough body is unavailable"))
			}
			return info.applyChannelPolicyV2(info.parameterPolicyBody, true, nil)
		}
		return info.applyChannelPolicyV2(jsonData, false, transformer)
	}
	if info != nil {
		info.ParameterCapabilityAudit = nil
	}
	if err := CheckMediaTransformPassThrough(info); err != nil {
		return nil, err
	}
	if info != nil && len(info.ParamOverride) == 0 {
		info.ParamOverrideAudit = nil
	}
	result, err := ApplyParamOverrideWithRelayInfo(jsonData, info)
	if err != nil {
		return nil, err
	}
	return ApplyFinalRequestCapabilities(result, info, transformers...)
}

// ApplyFinalRequestCapabilities also handles protocols where the original
// request is rewritten before conversion. Never replay override operations.
func ApplyFinalRequestCapabilities(result []byte, info *RelayInfo, transformers ...relayparam.MediaTransformer) ([]byte, error) {
	if info.UsesParameterPolicyV2() {
		return ApplyParameterCapabilitiesWithRelayInfo(result, info)
	}
	var err error
	var changes []relayparam.CapabilityChange
	if info != nil && info.ChannelMeta != nil {
		model := info.UpstreamModelName
		if model == "" {
			model = info.OriginModelName
		}
		var transform relayparam.MediaTransformer
		if len(transformers) > 0 {
			transform = transformers[0]
		}
		result, changes, err = relayparam.ApplyMediaDelivery(result, info.ChannelOtherSettings.ParameterCapabilities, model, info.MediaProcessor)
		if err != nil {
			info.ParameterCapabilityAudit = changes
			return nil, err
		}
		var legacyChanges []relayparam.CapabilityChange
		result, legacyChanges, err = relayparam.ApplyMediaTransforms(result, info.ChannelOtherSettings.ParameterCapabilities, model, transform)
		changes = append(changes, legacyChanges...)
		if err != nil {
			info.ParameterCapabilityAudit = changes
			return nil, err
		}
	}
	result, err = ApplyParameterCapabilitiesWithRelayInfo(result, info)
	if info != nil {
		info.ParameterCapabilityAudit = append(changes, info.ParameterCapabilityAudit...)
	}
	return result, err
}

// CheckMediaTransformPassThrough prevents a configured conversion from silently
// disappearing when the original body is replayed instead of applying policies.
func CheckMediaTransformPassThrough(info *RelayInfo) error {
	if info == nil || info.ChannelMeta == nil {
		return nil
	}
	if !model_setting.GetGlobalSettings().PassThroughRequestEnabled && !info.ChannelSetting.PassThroughBodyEnabled {
		return nil
	}
	if info.UsesParameterPolicyV2() {
		_, err := info.applyChannelPolicyV2(info.parameterPolicyBody, true, nil)
		return err
	}
	if info.passThroughViolation != nil {
		return info.passThroughViolation
	}
	model := info.UpstreamModelName
	if model == "" {
		model = info.OriginModelName
	}
	if info.ChannelOtherSettings.ParameterCapabilities.HasMediaTransforms(model) {
		return &relayparam.CapabilityViolationError{Model: model, Parameter: "parameter_capabilities", Reason: "media transforms require request body pass-through to be disabled"}
	}
	return nil
}

// HasMediaTransforms also controls body logging: never dump downloaded media.
func (info *RelayInfo) HasMediaTransforms() bool {
	if info == nil || info.ChannelMeta == nil {
		return false
	}
	if info.UsesParameterPolicyV2() {
		return HasMediaOverrideV2(info.ParamOverride)
	}
	model := info.UpstreamModelName
	if model == "" {
		model = info.OriginModelName
	}
	return info.ChannelOtherSettings.ParameterCapabilities.HasMediaTransforms(model)
}

// V2 permits public rewrites before channel selection. The local channel
// alone cannot tell whether the outgoing body contains private input.
func (info *RelayInfo) ShouldLogRequestBody() bool {
	return common.DebugEnabled && !info.UsesParameterPolicyV2() && !info.HasMediaTransforms()
}

func AsParameterCapabilityViolation(err error) (*relayparam.CapabilityViolationError, bool) {
	if err == nil {
		return nil, false
	}
	var target *relayparam.CapabilityViolationError
	ok := errors.As(err, &target)
	return target, ok
}

func NewAPIErrorFromParameterCapability(err *relayparam.CapabilityViolationError) *types.NewAPIError {
	if err == nil {
		return types.NewError(errors.New("parameter capability violation is nil"), types.ErrorCodeInvalidRequest, types.ErrOptionWithSkipRetry())
	}
	if err.Retryable {
		return types.WithOpenAIError(types.OpenAIError{Message: err.Error(), Type: "invalid_request_error", Param: err.Parameter, Code: types.ErrorCodeInvalidRequest}, http.StatusServiceUnavailable)
	}
	return types.WithOpenAIError(types.OpenAIError{
		Message: err.Error(),
		Type:    "invalid_request_error",
		Param:   err.Parameter,
		Code:    types.ErrorCodeInvalidRequest,
	}, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
}
