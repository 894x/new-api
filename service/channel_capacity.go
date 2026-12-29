package service

import (
	"errors"
	"fmt"
	"io"
	"math"
	"sort"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/channelcapacity"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/gin-gonic/gin"
)

const channelCapacityContextKey = "__channel_model_capacity"

var channelCapacityMemoryLimiter = channelcapacity.NewMemoryLimiter()
var channelCapacityNow = time.Now

func ChannelCapacityLimiter() *channelcapacity.Limiter {
	if common.RedisEnabled {
		return channelcapacity.NewRedisLimiter(common.RDB)
	}
	return channelCapacityMemoryLimiter
}

type ChannelModelCapacityError struct {
	ChannelID  int
	Model      string
	RetryAfter time.Duration
}

func (e *ChannelModelCapacityError) Error() string {
	return fmt.Sprintf("available channel capacity for model %s is exhausted", e.Model)
}

type ChannelCapacityState struct {
	reservation   *channelcapacity.Reservation
	blocked       map[int]struct{}
	eligible      map[int]struct{}
	retryAfter    time.Duration
	selectedGroup string
	PromptTokens  int64
}

// ConfigureChannelModelCapacity is called after validation, before token counting.
// The state is request-local; counters are shared by public model and channel ID.
func ConfigureChannelModelCapacity(param *RetryParam, info *relaycommon.RelayInfo) (bool, error) {
	if info.RelayFormat == types.RelayFormatOpenAIRealtime {
		return false, nil
	}
	var candidates []model.Ability
	_, pinned, _ := GetChannelConstraints(param.Ctx).ResolvedPin()
	if _, forced := param.Ctx.Get("specific_channel_id"); forced || pinned {
		channel, err := model.CacheGetChannel(common.GetContextKeyInt(param.Ctx, constant.ContextKeyChannelId))
		if err != nil {
			return false, err
		}
		_, rpm, tpm, err := model.ResolveChannelModelRateLimits(channel, param.ModelName)
		if err != nil {
			return false, err
		}
		candidates = []model.Ability{{ChannelId: channel.Id, RPM: rpm, TPM: tpm}}
	} else {
		groups := []string{param.TokenGroup}
		if param.TokenGroup == "auto" {
			groups = GetRequestAutoGroups(param.Ctx, common.GetContextKeyString(param.Ctx, constant.ContextKeyUserGroup))
		}
		for _, group := range groups {
			if policy := ParameterPolicy(param.Ctx); policy != nil && policy.selected != nil && group != policy.selected.Group {
				continue
			}
			filters, err := param.SelectionFilters(group)
			if err != nil {
				return false, err
			}
			groupCandidates, err := model.ListChannelSelectionCandidates(group, param.ModelName, filters)
			if err != nil {
				if param.TokenGroup == "auto" && errors.Is(err, model.ErrParameterCapabilityUnsupported) {
					continue
				}
				return false, err
			}
			candidates = append(candidates, groupCandidates...)
		}
	}
	enabled, tokens := false, false
	for _, candidate := range candidates {
		enabled = enabled || candidate.RPM > 0 || candidate.TPM > 0
		tokens = tokens || candidate.TPM > 0
	}
	if enabled {
		if param.Capacity == nil {
			param.Capacity = &ChannelCapacityState{blocked: make(map[int]struct{}), eligible: make(map[int]struct{})}
		}
		param.Ctx.Set(channelCapacityContextKey, param)
	}
	return tokens, nil
}

func (p *RetryParam) RecordCapacitySelection(group string, retry int) {
	p.selectedRetry = retry
	if p.Capacity == nil {
		return
	}
	// Local validation can fail before the next admission. Its cleanup must
	// never release the previous dispatched attempt.
	p.Capacity.reservation = nil
	p.Capacity.selectedGroup = group
}

// A local denial restores the selected group's cursor, including when normal
// upstream retry bookkeeping has already advanced it to the following group.
func (p *RetryParam) RetryAfterCapacityDenial() bool {
	state := p.Capacity
	if state == nil || p.Ctx == nil {
		return false
	}
	// Only an actual strict affinity hit binds this request. A new session
	// can still choose another channel before its first dispatch.
	_, pinned, _ := GetChannelConstraints(p.Ctx).ResolvedPin()
	if _, forced := p.Ctx.Get("specific_channel_id"); forced || pinned || p.Ctx.GetBool(ginKeyChannelAffinitySkipRetry) {
		return false
	}
	// Capacity denials are local skips, not another upstream failure.
	if !p.retryAfterLocalDenial(state.selectedGroup) {
		return false
	}
	p.Ctx.Set(ginKeyChannelAffinitySkipRetry, false)
	p.Ctx.Set(ginKeyChannelAffinityLogInfo, nil)
	return true
}

// Local denials consume no dispatch. If this was a retry reserved for
// the same channel, the preceding dispatch still owes a fallback step,
// just as when that channel becomes unavailable before selection.
func (p *RetryParam) retryAfterLocalDenial(selectedGroup string) bool {
	if p.channelRetry.used > 0 && ParameterPolicy(p.Ctx) != nil {
		p.advanceRoute()
		if !p.WithinRetryLimit() {
			return false
		}
		p.ResetRetryNextTry()
		return true
	}
	// A new candidate was never sent. Restore its current cursor even
	// when auto routing already queued a group switch.
	p.channelRetry = channelRetry{}
	p.SetRetry(p.selectedRetry)
	p.ResetRetryNextTry()
	if p.TokenGroup == "auto" {
		groups := GetRequestAutoGroups(p.Ctx, common.GetContextKeyString(p.Ctx, constant.ContextKeyUserGroup))
		for i, group := range groups {
			if group == selectedGroup {
				common.SetContextKey(p.Ctx, constant.ContextKeyAutoGroupIndex, i)
				common.SetContextKey(p.Ctx, constant.ContextKeyAutoGroup, group)
				break
			}
		}
	}
	return true
}

func (p *RetryParam) CapacityError() error {
	if p.Capacity == nil || len(p.Capacity.blocked) == 0 {
		return nil
	}
	for id := range p.Capacity.eligible {
		if _, blocked := p.Capacity.blocked[id]; !blocked {
			return nil
		}
	}
	return &ChannelModelCapacityError{Model: p.ModelName, RetryAfter: p.Capacity.retryAfter}
}

func selectChannelWithCapacity(param *RetryParam, group string, retry int) (*model.Channel, error) {
	filters, err := param.SelectionFilters(group)
	if err != nil {
		return nil, err
	}
	if param.Capacity == nil && (!param.chatPrefixRoutingEnabled(group) || param.chatPrefixRequest() == nil) {
		return model.GetRandomSatisfiedChannelWithSelectionFilters(group, param.ModelName, retry, filters)
	}
	candidates, err := model.ListChannelSelectionCandidates(group, param.ModelName, filters)
	if err != nil || len(candidates) == 0 {
		return nil, err
	}
	matches := param.ChatPrefixMatches(group, candidates)
	var blocked map[int]struct{}
	if param.Capacity != nil {
		blocked = param.Capacity.blocked
	}
	priorities := make([]int64, 0)
	seen := make(map[int64]bool)
	for _, candidate := range candidates {
		if param.Capacity != nil {
			param.Capacity.eligible[candidate.ChannelId] = struct{}{}
		}
		priority := int64(0)
		if candidate.Priority != nil {
			priority = *candidate.Priority
		}
		if !seen[priority] {
			seen[priority] = true
			priorities = append(priorities, priority)
		}
	}
	sort.Slice(priorities, func(i, j int) bool { return priorities[i] > priorities[j] })
	for _, priority := range priorities[min(max(retry, 0), len(priorities)-1):] {
		var tier []model.Ability
		bestPrefixBytes := 0
		for _, candidate := range candidates {
			value := int64(0)
			if candidate.Priority != nil {
				value = *candidate.Priority
			}
			if _, denied := blocked[candidate.ChannelId]; denied || value != priority {
				continue
			}
			matchedBytes := matches[candidate.ChannelId].MatchedBytes
			if matchedBytes > bestPrefixBytes {
				bestPrefixBytes = matchedBytes
				tier = tier[:0]
			}
			if matchedBytes < bestPrefixBytes {
				continue
			}
			tier = append(tier, candidate)
		}
		if len(tier) == 0 {
			continue
		}
		weightSum := int64(0)
		for _, candidate := range tier {
			effectiveWeight := int64(candidate.Weight) + 10
			if effectiveWeight <= 0 || weightSum > int64(math.MaxInt)-effectiveWeight {
				param.recordChatPrefixSelection(group, tier[0].ChannelId, matches)
				return model.CacheGetChannel(tier[0].ChannelId)
			}
			weightSum += effectiveWeight
		}
		choice := common.GetRandomInt(int(weightSum))
		for _, candidate := range tier {
			choice -= int(candidate.Weight) + 10
			if choice < 0 {
				param.recordChatPrefixSelection(group, candidate.ChannelId, matches)
				return model.CacheGetChannel(candidate.ChannelId)
			}
		}
	}
	return nil, nil
}

// AdmitFinalChannelModelCapacity checks the actual outbound payload after
// provider conversion and request policies, immediately before dispatch.
func AdmitFinalChannelModelCapacity(c *gin.Context, info *relaycommon.RelayInfo, body io.Reader) error {
	if info != nil && info.TaskRelayInfo == nil {
		if err := ReserveRelayMultiKey(c, info); err != nil {
			return err
		}
	}
	value, exists := c.Get(channelCapacityContextKey)
	if !exists {
		return nil
	}
	param, ok := value.(*RetryParam)
	if !ok || param.Capacity == nil {
		return errors.New("invalid channel capacity state")
	}
	param.Capacity.reservation = nil
	channel, err := model.CacheGetChannel(info.ChannelId)
	if err != nil {
		return err
	}
	capacityModel, rpm, tpm, err := model.ResolveChannelModelRateLimits(channel, param.ModelName)
	if err != nil {
		return err
	}
	if rpm == 0 && tpm == 0 {
		return nil
	}
	tokens := int64(0)
	if tpm > 0 {
		tokens = finalChannelModelCapacityReservation(info, param.Capacity.PromptTokens, nil, 1)
		if replayable, ok := body.(common.ReplayableBody); ok {
			tokens, err = EstimateFinalChannelModelCapacityTokens(c, info, replayable, tokens)
			if err != nil {
				return err
			}
		}
	}
	limiter := ChannelCapacityLimiter()
	decision, err := limiter.Acquire(c.Request.Context(), channelcapacity.Key{ChannelID: channel.Id, Model: capacityModel}, channelcapacity.Limits{RPM: rpm, TPM: tpm}, tokens, channelCapacityNow())
	if err != nil {
		return err
	}
	if decision.Allowed {
		param.Capacity.reservation = decision.Reservation
		return nil
	}
	var reason string
	switch {
	case decision.RPMLimited && decision.TPMLimited:
		reason = "capacity_rpm_tpm"
	case decision.RPMLimited:
		reason = "capacity_rpm"
	case decision.TPMLimited:
		reason = "capacity_tpm"
	}
	RequestPolicy(c).AddEvent(PolicyEvent{
		ChannelID: channel.Id,
		Decision:  PolicyDecision{Action: "skip", Reason: reason, Source: "local"},
	})
	state := param.Capacity
	state.eligible[channel.Id] = struct{}{}
	state.blocked[channel.Id] = struct{}{}
	if state.retryAfter == 0 || decision.RetryAfter < state.retryAfter {
		state.retryAfter = decision.RetryAfter
	}
	return &ChannelModelCapacityError{ChannelID: channel.Id, Model: param.ModelName, RetryAfter: decision.RetryAfter}
}
