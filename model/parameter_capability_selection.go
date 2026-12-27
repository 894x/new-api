package model

import (
	"errors"
	"fmt"

	"github.com/QuantumNous/new-api/common"
	hostdto "github.com/QuantumNous/new-api/dto"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/relayparam"
	"github.com/QuantumNous/new-api/setting/model_setting"
	hostreasoning "github.com/QuantumNous/new-api/setting/reasoning"
)

var ErrParameterCapabilityUnsupported = errors.New("request parameters are not supported by any eligible channel")

// Model and user body operations have already run at admission. Keep the
// existing static header precedence, including ownership of dynamic targets.
func (r *ParameterPolicyRelease) RequestOverrides(channel *Channel, defaults, user *ModelRequestPolicy) (map[string]any, map[string]any) {
	var baseHeaders, userHeaders map[string]any
	if defaults != nil {
		baseHeaders = defaults.HeaderOverride
	}
	if user != nil {
		userHeaders = user.HeaderOverride
	}
	return relaycommon.MergeOverrideLayers(
		relaycommon.OverrideLayer{Headers: baseHeaders},
		relaycommon.OverrideLayer{Body: r.Channels[channel.Id].ParamOverride, Headers: channel.GetHeaderOverride()},
		relaycommon.OverrideLayer{Headers: userHeaders},
	)
}

type ChannelSelectionFilters struct {
	UserRoutingOverrides map[int]UserChannelRoutingOverride
	RoutingPoolChannels  map[int]ModelRoutingPoolChannel
	Constraints          []hostdto.ChannelFilter
	RequestPath          string
	RequestBody          []byte
	RequestBodySize      *int64
	ParameterChecker     *relayparam.SelectionCapabilityChecker
	UserCapabilities     map[string]dto.ParameterCapability
	AllowedChannelIds    map[int]struct{}
	ParameterRelease     *ParameterPolicyRelease
	PublicBodyOverride   bool
	LocalExclusions      map[int]bool
	ObserveExclusion     func(channelID int, reason string)
	CompareSelection     func(*Channel, *dto.ParameterCapabilityConfig, bool)
}

type parameterCapabilityUnsupportedError struct {
	model string
	cause error
}

func (e *parameterCapabilityUnsupportedError) Error() string {
	if e == nil || e.cause == nil {
		return ErrParameterCapabilityUnsupported.Error()
	}
	return fmt.Sprintf("model %s has no compatible channel for the request parameters: %v", e.model, e.cause)
}

func (e *parameterCapabilityUnsupportedError) Unwrap() []error {
	if e == nil || e.cause == nil {
		return []error{ErrParameterCapabilityUnsupported}
	}
	return []error{ErrParameterCapabilityUnsupported, e.cause}
}

func (channel *Channel) SupportsSelectionParameters(requestModel string, requestBody []byte) (bool, error) {
	if len(requestBody) == 0 {
		return channel.SupportsSelectionRequest(requestModel, requestBody, nil)
	}
	requestBodySize := int64(len(requestBody))
	return channel.SupportsSelectionRequest(requestModel, requestBody, &requestBodySize)
}

func (channel *Channel) SupportsSelectionRequest(requestModel string, requestBody []byte, requestBodySize *int64) (bool, error) {
	filters := ChannelSelectionFilters{RequestBody: requestBody, RequestBodySize: requestBodySize}
	filters.prepareParameterChecker()
	return channel.SupportsSelectionRequestWithChecker(requestModel, filters.ParameterChecker, nil)
}

// SupportsSelectionRequestWithChecker shares immutable request observations with
// ordinary candidate filtering, including pinned and affinity-selected channels.
func (channel *Channel) SupportsSelectionRequestWithChecker(requestModel string, checker *relayparam.SelectionCapabilityChecker, user map[string]dto.ParameterCapability) (bool, error) {
	if channel == nil {
		return true, nil
	}
	return supportsSelectionParameters(channel, channel.GetOtherSettings().ParameterCapabilities, requestModel, checker, user)
}

func (filters *ChannelSelectionFilters) prepareParameterChecker() {
	size := filters.RequestBodySize
	if size == nil && len(filters.RequestBody) > 0 {
		inferred := int64(len(filters.RequestBody))
		size = &inferred
	}
	if filters.ParameterChecker != nil && filters.ParameterChecker.Matches(filters.RequestBody, size) {
		return
	}
	filters.ParameterChecker = relayparam.NewSelectionCapabilityChecker(filters.RequestBody, size)
}

// SupportsParameters is shared by the cache, database, pinned and affinity paths.
// The pinned revision is the only source of V2 capability and body policies.
func (filters ChannelSelectionFilters) SupportsParameters(channel *Channel, config *dto.ParameterCapabilityConfig, requestModel string) (bool, error) {
	if filters.ParameterRelease == nil {
		return supportsSelectionParameters(channel, config, requestModel, filters.ParameterChecker, filters.UserCapabilities)
	}
	if channel == nil || filters.LocalExclusions[channel.Id] {
		return false, nil
	}
	exclude := func(reason string, err error) (bool, error) {
		if filters.ObserveExclusion != nil {
			filters.ObserveExclusion(channel.Id, reason)
		}
		return false, err
	}
	policy, ok := filters.ParameterRelease.Channels[channel.Id]
	if !ok {
		return exclude("missing", errors.New("channel missing from parameter policy release"))
	}
	if policy.ChannelType != 0 && channel.Type != policy.ChannelType {
		return exclude("mapping", errors.New("channel type changed since parameter policy publication"))
	}
	name, _, err := channel.ResolveUpstreamModelName(requestModel)
	if err != nil {
		return exclude("mapping", err)
	}
	if hostreasoning.BaseModelName(name) != hostreasoning.BaseModelName(policy.UpstreamModel) {
		return exclude("mapping", errors.New("upstream mapping changed since parameter policy publication"))
	}
	if filters.PublicBodyOverride || relaycommon.HasBodyOverrideV2(policy.ParamOverride) {
		// Called under the channel cache read lock. The legacy getters may
		// repair a malformed DB row, so inspect transport options read-only.
		var transport dto.ChannelSettings
		var settings dto.ChannelOtherSettings
		if channel.Setting != nil && *channel.Setting != "" && common.UnmarshalJsonStr(*channel.Setting, &transport) != nil ||
			channel.OtherSettings != "" && common.UnmarshalJsonStr(channel.OtherSettings, &settings) != nil {
			return exclude("passthrough", errors.New("invalid channel transport settings"))
		}
		raw := model_setting.GetGlobalSettings().PassThroughRequestEnabled || transport.PassThroughBodyEnabled
		custom := common.GetAdvancedCustomPreset(channel.Type)
		if custom == nil {
			custom = settings.AdvancedCustom
		}
		if !raw && custom != nil {
			route, matched := custom.MatchPathForModel(filters.RequestPath, requestModel)
			raw = matched && route.PassThroughBodyEnabled
		}
		if raw && !policy.NormalizedPassThrough {
			return exclude("passthrough", errors.New("raw pass-through conflicts with parameter overrides"))
		}
	}
	if filters.ParameterRelease.SupportOnlyMedia() {
		err = filters.ParameterChecker.CheckSupportOnlyV2(policy.ParameterCapabilities, hostreasoning.BaseModelName(name))
	} else {
		err = filters.ParameterChecker.CheckV2(policy.ParameterCapabilities, hostreasoning.BaseModelName(name))
	}
	if filters.CompareSelection != nil {
		filters.CompareSelection(channel, config, err == nil)
	}
	if err != nil {
		return exclude("capability", err)
	}
	return true, nil
}

func supportsSelectionParameters(channel *Channel, config *dto.ParameterCapabilityConfig, requestModel string, checker *relayparam.SelectionCapabilityChecker, user map[string]dto.ParameterCapability) (bool, error) {
	if channel == nil {
		return true, nil
	}
	policy := GetModelRequestPolicy(requestModel)
	if len(user) == 0 && !config.HasSelectionConstraints() && (policy == nil || !policy.ParameterCapabilities.HasSelectionConstraints()) {
		return true, nil
	}
	upstreamModel, _, err := channel.ResolveUpstreamModelName(requestModel)
	if err != nil {
		return false, err
	}
	config = EffectiveParameterCapabilities(requestModel, upstreamModel, config, user)
	if !config.HasSelectionConstraints() {
		return true, nil
	}
	err = checker.Check(config, hostreasoning.BaseModelName(upstreamModel))
	if err == nil {
		return true, nil
	}
	var violation *relayparam.CapabilityViolationError
	if errors.As(err, &violation) {
		return false, violation
	}
	return false, err
}

func newParameterCapabilityUnsupportedError(model string, cause error) error {
	return &parameterCapabilityUnsupportedError{model: model, cause: cause}
}
