package service

import (
	"bytes"
	"errors"
	"strings"

	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/relayparam"
	hostreasoning "github.com/QuantumNous/new-api/setting/reasoning"
	"github.com/tidwall/gjson"
)

// Legacy revisions compare video delivery tiers before using affinity.
func RequestHasVideoMedia(body []byte) bool {
	if bytes.Contains(body, []byte(`"video_url"`)) {
		return true
	}
	found := false
	gjson.GetBytes(body, "messages").ForEach(func(_, message gjson.Result) bool {
		content := message.Get("content")
		if !content.IsArray() {
			return true
		}
		content.ForEach(func(_, block gjson.Result) bool {
			found = block.Get("type").String() == "video" || strings.HasPrefix(block.Get("source.media_type").String(), "video/")
			return !found
		})
		return !found
	})
	return found
}

// Media comparisons run outside the model cache lock. Only Inspect may perform
// metadata I/O, once per source per request; no candidate triggers conversion.
func filterVideoMediaChannels(param *RetryParam, group string) (*RetryParam, bool, error) {
	if policy := ParameterPolicy(param.Ctx); policy != nil && policy.Release.SupportOnlyMedia() {
		// Presence is checked by the ordinary channel filter. Do not even
		// inspect a URL or run a conversion plan for an unselected channel.
		return param, false, nil
	}
	if !RequestHasVideoMedia(param.RequestBody) {
		return param, false, nil
	}
	filters, err := param.SelectionFilters(group)
	if err != nil {
		return nil, false, err
	}
	candidates, err := model.ListChannelSelectionCandidates(group, param.ModelName, filters)
	if err != nil {
		return nil, false, err
	}
	processor := requestVideoMedia(param.Ctx)
	tiers := [2]map[int]struct{}{make(map[int]struct{}), make(map[int]struct{})}
	configured, hadEligible := false, false
	var lastViolation error
	for _, candidate := range candidates {
		channel, err := model.CacheGetChannel(candidate.ChannelId)
		if err != nil {
			return nil, false, err
		}
		upstreamModel, _, err := channel.ResolveUpstreamModelName(param.ModelName)
		if err != nil {
			return nil, false, err
		}
		var capabilities *dto.ParameterCapabilityConfig
		if filters.ParameterRelease != nil {
			channelPolicy := filters.ParameterRelease.Channels[candidate.ChannelId]
			upstreamModel = hostreasoning.BaseModelName(upstreamModel)
			capabilities, err = relaycommon.MediaDeliveryConfigV2(channelPolicy.ParameterCapabilities, upstreamModel, channelPolicy.ParamOverride)
			if err != nil {
				return nil, false, ErrParameterPolicyConfiguration
			}
		} else {
			capabilities = model.EffectiveParameterCapabilities(param.ModelName, upstreamModel, channel.GetOtherSettings().ParameterCapabilities, filters.UserCapabilities)
		}
		plans, tier, err := relayparam.PlanMediaDelivery(param.RequestBody, capabilities, upstreamModel, processor, true)
		if err != nil {
			configured = true
			lastViolation = err
			continue
		}
		if len(plans) > 0 {
			configured = true
		}
		hadEligible = true
		if param.HasAttempted(candidate.ChannelId) {
			continue
		}
		if param.Capacity != nil {
			if _, blocked := param.Capacity.blocked[candidate.ChannelId]; blocked {
				continue
			}
		}
		tiers[tier][candidate.ChannelId] = struct{}{}
	}
	if !configured {
		return param, false, nil
	}
	if len(tiers[0]) == 0 && len(tiers[1]) == 0 && !hadEligible && lastViolation != nil {
		return nil, true, errors.Join(model.ErrParameterCapabilityUnsupported, lastViolation)
	}
	copyParam := *param
	if len(filters.UserRoutingOverrides) > 0 {
		// Preserve media feasibility checks, but let the user's priority decide
		// between native delivery and a supported conversion.
		for id := range tiers[1] {
			tiers[0][id] = struct{}{}
		}
	}
	copyParam.AllowedChannelIds = tiers[0]
	if len(tiers[0]) == 0 {
		copyParam.AllowedChannelIds = tiers[1]
	}
	return &copyParam, true, nil
}
