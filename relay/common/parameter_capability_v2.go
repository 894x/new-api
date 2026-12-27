package common

import (
	"bytes"
	"errors"
	"maps"
	"reflect"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/pkg/billingexpr"
	"github.com/QuantumNous/new-api/relaykit/relayparam"
	"github.com/QuantumNous/new-api/setting/model_setting"
)

const ParameterPolicyObserverKey = "parameter_policy_observer"

// ParameterPolicyObserver is request-local. Simulations never install one.
type ParameterPolicyObserver interface {
	ObserveChannelPolicy(channelID int, group, stage, action, path string, operations []string)
}

// Local policy failures and explicit rejections both release the current
// admission without reporting a failure against the upstream provider.
func (info *RelayInfo) HasLocalParameterPolicyError() bool {
	return info.UsesParameterPolicyV2() && !info.UpstreamRequestStarted &&
		(info.ParameterPolicyFailure || info.ParameterPolicyGuard != nil)
}

// ChannelParameterPolicyFailure classifies a local failure without disclosing
// provider details. A channel guard is terminal even if V1's skip_retry flag was
// false. Other failures are local to this candidate. Never propagate an
// operation's raw inputs, media errors, credentials or expanded wildcard keys.
func (info *RelayInfo) ChannelParameterPolicyFailure(stage string, err error) error {
	info.ParameterPolicyStage = stage
	if guard, ok := AsParamOverrideReturnError(err); ok {
		guard.SkipRetry = true
		info.ParameterPolicyGuard = guard
		if info.parameterPolicyObserver != nil {
			info.parameterPolicyObserver.ObserveChannelPolicy(info.ChannelId, info.UsingGroup, stage, "stop", "", nil)
		}
		return guard
	}
	info.ParameterPolicyFailure = true
	violation, incompatible := AsParameterCapabilityViolation(err)
	if info.parameterPolicyObserver != nil {
		var path string
		if incompatible {
			path = violation.Parameter
		}
		info.parameterPolicyObserver.ObserveChannelPolicy(info.ChannelId, info.UsingGroup, stage, "reject", path, nil)
	}
	if incompatible && stage == "channel_validation" {
		return &relayparam.CapabilityViolationError{
			Parameter: "parameter_capabilities", Reason: "request parameters are not supported",
		}
	}
	return errors.New("channel parameter policy could not be applied")
}

// applyChannelPolicyV2 receives the converted upstream representation. Fixed
// bodies expose observations only: guards and header operations may read them,
// but no operation may rewrite the signed or replayed bytes.
func (info *RelayInfo) applyChannelPolicyV2(data []byte, fixed bool, transformer relayparam.MediaTransformer) ([]byte, error) {
	info.ParamOverrideAudit = nil
	info.ParameterCapabilityAudit = nil
	writesBody := HasBodyOverrideV2(info.ParamOverride)
	if fixed && writesBody {
		return nil, info.ChannelParameterPolicyFailure("channel_fixed", errors.New("fixed body requires an override"))
	}
	var originalFields map[string][]byte
	var err error
	if writesBody {
		originalFields, err = relayparam.InspectPolicyJSON(data, protectedBillingFieldV2)
	} else if !fixed || len(info.ParamOverride) > 0 || len(data) > 0 && info.ChannelOtherSettings.ParameterCapabilities != nil {
		err = relayparam.ValidatePolicyJSON(data)
	}
	if err != nil {
		return nil, info.ChannelParameterPolicyFailure("channel_validation", err)
	}
	originalHeaders, hadHeaders := info.RuntimeHeadersOverride, info.UseRuntimeHeadersOverride
	result, err := ApplyParamOverrideV2(data, info.ParamOverride, info, true, transformer)
	if err != nil {
		return nil, info.ChannelParameterPolicyFailure("channel_override", err)
	}
	if info.parameterPolicyObserver != nil && len(info.ParamOverrideAudit) > 0 {
		info.parameterPolicyObserver.ObserveChannelPolicy(info.ChannelId, info.UsingGroup, "channel_override", "apply", "", info.ParamOverrideAudit)
	}
	if err = info.checkChannelPolicyResultV2(data, result, originalFields); err != nil {
		info.RuntimeHeadersOverride, info.UseRuntimeHeadersOverride = originalHeaders, hadHeaders
		return nil, err
	}
	return result, nil
}

// CheckChannelPolicyResultV2 also verifies a reconstructed form's actual wire
// fields. Re-encoding can affect types and repeated fields. Never replay
// operations when checking that representation.
func (info *RelayInfo) CheckChannelPolicyResultV2(before, after []byte) error {
	return info.checkChannelPolicyResultV2(before, after, nil)
}

// CheckRebuiltRequestV2 is for transports that re-encode JSON after the shared
// handler returns. A channel promising passthrough must preserve its snapshot.
func (info *RelayInfo) CheckRebuiltRequestV2(body []byte) error {
	if !info.UsesParameterPolicyV2() {
		return nil
	}
	if (model_setting.GetGlobalSettings().PassThroughRequestEnabled || info.ChannelSetting.PassThroughBodyEnabled) &&
		!bytes.Equal(info.parameterPolicyBody, body) {
		return info.ChannelParameterPolicyFailure("channel_fixed", errors.New("passthrough bytes changed"))
	}
	_, err := ApplyFinalRequestCapabilities(body, info)
	return err
}

func (info *RelayInfo) checkChannelPolicyResultV2(before, after []byte, originalFields map[string][]byte) error {
	if !bytes.Equal(before, after) {
		fields, err := relayparam.InspectPolicyJSON(after, protectedBillingFieldV2)
		if err != nil {
			return info.ChannelParameterPolicyFailure("channel_override", err)
		}
		if originalFields == nil {
			originalFields, err = relayparam.InspectPolicyJSON(before, protectedBillingFieldV2)
			if err != nil {
				return info.ChannelParameterPolicyFailure("channel_validation", err)
			}
		}
		if !maps.EqualFunc(originalFields, fields, bytes.Equal) {
			return info.ChannelParameterPolicyFailure("channel_billing", errors.New("channel override changes a billing quantity"))
		}
	}
	if err := info.checkBillingProbesV2(before, after); err != nil {
		return info.ChannelParameterPolicyFailure("channel_billing", err)
	}
	if info.DeferParameterValidation {
		return nil
	}
	_, err := ApplyFinalRequestCapabilities(after, info)
	return err
}

// A parent replacement or wildcard can alter quantities even when the
// operation path itself contains no billing field. Form fields may also
// encode whole objects as strings; treat those values as opaque.
func protectedBillingFieldV2(name string, first byte) bool {
	key := policyKeySeparators.Replace(strings.ToLower(name))
	switch key {
	case "parameters", "metadata", "generationconfig", "inferenceconfig":
		return first == '"'
	case "mintokens":
		return true
	}
	return policyBillingField(key)
}

// Use the billing engine's own probe discovery, including probes in unvisited
// branches. Dynamic lookups retain the full source and therefore conservatively
// reject changes for which semantic equivalence cannot be established.
func (info *RelayInfo) checkBillingProbesV2(before, after []byte) error {
	snapshot := info.TieredBillingSnapshot
	if snapshot == nil || snapshot.ExprString == "" {
		return nil
	}
	headers := GetEffectiveHeaderOverride(info)
	if len(headers) == 0 && len(info.HeadersOverride) == 0 && bytes.Equal(before, after) {
		return nil
	}
	original := make(map[string]string, len(info.RequestHeaders))
	for name, value := range info.RequestHeaders {
		original[HeaderOverrideKey(name)] = value
	}
	effective := maps.Clone(original)
	for name := range info.HeadersOverride {
		delete(effective, HeaderOverrideKey(name))
	}
	for name, value := range headers {
		if !isHeaderPassthroughRuleKeyForOverride(name) {
			effective[name], _ = value.(string)
		}
	}
	// Freeze the clock for both dry reads. Do not evaluate or rerate.
	at := time.Unix(1, 0)
	base, err := billingexpr.SnapshotRequestInput(snapshot.ExprString, billingexpr.RequestInput{Body: before, Headers: original}, at)
	if err != nil {
		return err
	}
	result, err := billingexpr.SnapshotRequestInput(snapshot.ExprString, billingexpr.RequestInput{Body: after, Headers: effective}, at)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(base, result) {
		return errors.New("channel override changes a billing condition")
	}
	return nil
}
