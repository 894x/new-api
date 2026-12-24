package model

import (
	"errors"
	"fmt"

	hostdto "github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/relayparam"
	hostreasoning "github.com/QuantumNous/new-api/setting/reasoning"
)

var ErrParameterCapabilityUnsupported = errors.New("request parameters are not supported by any eligible channel")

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
