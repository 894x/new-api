package service

import (
	"slices"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/setting/dynamic_routing_setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
)

const mediaRetryKey = "media_retry_policy"

// Determine the output, never the input modality. A vision chat request is
// still chat, even when the same deployment also exposes an image endpoint.
func (p *RetryParam) ConfigureMediaRetry() error {
	c := p.Ctx
	kind := model.ModelCategoryFor(p.ModelName)
	if kind == "" || kind == "auto" {
		action := strings.ToLower(c.GetString("task_action"))
		switch {
		case p.isImageRequest(), strings.HasSuffix(action, "_to_image"), action == "image_generation", action == "image_edit":
			kind = "image"
		case HasVideoRouting(c), p.RequestPath == "/v1/videos", p.RequestPath == "/v1/video/generations", strings.HasSuffix(action, "_to_video"), action == "video_generation":
			kind = "video"
		default:
			if pin, ok := common.GetContextKeyType[jsplugin.PinnedPlugin](c, jsplugin.ContextKeyPinnedPlugin); ok && pin.Plugin != nil && len(pin.Plugin.Meta.Capabilities) == 1 {
				kind = pin.Plugin.Meta.Capabilities[0]
			} else if common.IsImageGenerationModel(p.ModelName) {
				kind = "image"
			}
		}
	}
	if kind != "image" && kind != "video" {
		return nil
	}
	policy := model.CurrentRequestPolicy()
	prefix := "Image"
	if kind == "video" {
		prefix = "Video"
	}
	onFailure, _ := strconv.ParseBool(policy.Options[prefix+"RetryOnFailure"])
	rule := &model.MediaRetryPolicy{Kind: kind, MaxRetries: common.RetryTimes, OnFailure: onFailure, StatusCodes: policy.Options[prefix+"RetryStatusCodes"]}
	group := p.TokenGroup
	if group == "auto" {
		group = common.GetContextKeyString(c, constant.ContextKeyAutoGroup)
	}
	pool, err := p.ModelRoutingPool(group)
	if err != nil {
		return err
	}
	var override *dynamic_routing_setting.MediaRetry
	if pool != nil && pool.Tuning != nil {
		override = pool.Tuning.MediaRetry
	}
	route, err := p.videoRoute(group)
	if err != nil {
		return err
	}
	if route == nil || route.Pool == nil {
		members, err := p.UserChannelRoutingForGroup(group)
		if err != nil {
			return err
		}
		if len(members) > 0 {
			override = nil
		}
		names := []string{p.ModelName}
		if normalized := ratio_setting.RoutingMatchModelName(p.ModelName); normalized != "" && normalized != p.ModelName {
			names = append(names, normalized)
		}
		for _, name := range names {
			rows, err := model.ListUserRoutingStrategies(common.GetContextKeyInt(c, constant.ContextKeyUserId), name)
			if err != nil {
				return err
			}
			if i := slices.IndexFunc(rows, func(row model.UserRoutingStrategy) bool { return row.RoutingGroup == group && row.MediaRetry != nil }); i >= 0 {
				override = rows[i].MediaRetry
				break
			}
		}
	}
	if override != nil {
		if override.MaxRetries != nil {
			rule.MaxRetries = *override.MaxRetries
		}
		if strings.TrimSpace(override.StatusCodes) != "" {
			rule.StatusCodes = override.StatusCodes
		}
		if override.OnFailure != nil {
			rule.OnFailure = *override.OnFailure
		}
	}
	if strings.TrimSpace(rule.StatusCodes) == "" {
		rule.StatusCodes = operation_setting.AutomaticRetryStatusCodesToString()
		rule.Inherited = true
	}
	_, forced := c.Get("specific_channel_id")
	if _, pinned, err := GetChannelConstraints(c).ResolvedPin(); pinned || err != nil || forced || ShouldSkipRetryAfterChannelAffinityFailure(c) || common.GetContextKeyInt(c, constant.ContextKeyTokenBoundChannelId) > 0 {
		rule.MaxRetries = 0
	}
	// Keep the selected group and one budget across the whole generation.
	if group != "" {
		p.TokenGroup = group
	}
	p.SetMediaRetry(rule)
	return nil
}

func (p *RetryParam) SetMediaRetry(rule *model.MediaRetryPolicy) {
	p.MediaRetry = rule
	p.Ctx.Set(mediaRetryKey, rule)
	p.Ctx.Set(channelRetryPolicyContextKey, (*int)(nil))
}

func MediaRetryPolicy(c *gin.Context) *model.MediaRetryPolicy {
	if c == nil {
		return nil
	}
	rule, _ := common.GetContextKeyType[*model.MediaRetryPolicy](c, mediaRetryKey)
	return rule
}

func MediaRetryDecision(rule *model.MediaRetryPolicy, code, remaining int) PolicyDecision {
	stop := PolicyDecision{Action: "stop", Source: "media", Reason: "status_not_retryable"}
	if remaining <= 0 {
		stop.Reason = "attempt_budget_exhausted"
		return stop
	}
	if code/100 == 2 || (rule.Inherited && operation_setting.IsAlwaysSkipRetryStatusCode(code)) {
		return stop
	}
	ranges, err := operation_setting.ParseHTTPStatusCodeRanges(rule.StatusCodes)
	if err == nil && slices.ContainsFunc(ranges, func(r operation_setting.StatusCodeRange) bool { return code >= r.Start && code <= r.End }) {
		return PolicyDecision{Action: "retry", Source: "media", Reason: "retry_status_matched"}
	}
	return stop
}

func (p *RetryParam) WithinRetryLimit() bool {
	if p.MediaRetry != nil {
		return p.AttemptIndex <= p.MediaRetry.MaxRetries
	}
	return p.GetRetry() <= common.RetryTimes
}
