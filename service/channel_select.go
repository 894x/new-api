package service

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/gin-gonic/gin"
)

// TokenMayAccessTask narrows account-level authorization for shared test keys.
func TokenMayAccessTask(c *gin.Context, task *model.Task) bool {
	if task == nil {
		return false
	}
	channelID := common.GetContextKeyInt(c, constant.ContextKeyTokenBoundChannelId)
	if channelID == 0 {
		return true
	}
	return task.ChannelId == channelID && task.PrivateData.TokenId > 0 &&
		task.PrivateData.TokenId == c.GetInt("token_id") && task.UserId == c.GetInt("id")
}

func GetChannelConstraints(c *gin.Context) *dto.ChannelConstraints {
	if c == nil {
		return &dto.ChannelConstraints{}
	}
	if existing, ok := common.GetContextKeyType[*dto.ChannelConstraints](c, constant.ContextKeyChannelConstraints); ok && existing != nil {
		return existing
	}
	constraints := &dto.ChannelConstraints{}
	common.SetContextKey(c, constant.ContextKeyChannelConstraints, constraints)
	return constraints
}

func AppendTaskPluginIdentityFilter(c *gin.Context, pluginKey string) {
	if c == nil {
		return
	}
	channelTypes, pluginKeys := pinnedTaskPluginIdentities(c, pluginKey)
	GetChannelConstraints(c).AddFilter(dto.ChannelFilter{
		Kind:                   dto.FilterTaskPluginIdentity,
		TaskPluginKey:          pluginKey,
		TaskPluginChannelTypes: channelTypes,
		TaskPluginKeys:         pluginKeys,
	})
}

type RetryParam struct {
	MediaRetry             *model.MediaRetryPolicy
	userRoutingLoaded      bool
	userGroupRouting       []model.UserGroupChannelRoutingOverride
	serviceTypesLoaded     bool
	serviceTypeBindings    []model.UserRoutingServiceType
	routingPools           map[string]*model.ModelRoutingPool
	routingStrategies      map[string]*model.UserRoutingStrategy
	channelRetry           channelRetry
	Ctx                    *gin.Context
	TokenGroup             string
	ModelName              string
	RequestPath            string
	RequestBody            []byte
	RequestBodySize        *int64
	Capacity               *ChannelCapacityState
	DynamicRoutingEligible bool

	// AllowedChannelIds is nil for ordinary requests. A non-nil map restricts
	// selection to the current set of eligible channels.
	AllowedChannelIds    map[int]struct{}
	AttemptedChannelIds  map[int]struct{}
	MultiKeyRetryChannel int  // redispatch an unsent request with another eligible credential
	Retry                *int // fallback cursor within the routing group
	AttemptIndex         int  // includes retries on the same channel
	selectedRetry        int  // cursor before a prospective auto-group switch
	resetNextTry         bool
}

// MarkAttempted reports whether this is a new entry. A local denial can
// undo this attempt but must retain any earlier dispatch to the same channel.
func (p *RetryParam) MarkAttempted(channelID int) bool {
	if p.HasAttempted(channelID) {
		return false
	}
	if p.AttemptedChannelIds == nil {
		p.AttemptedChannelIds = make(map[int]struct{})
	}
	p.AttemptedChannelIds[channelID] = struct{}{}
	return true
}

func (p *RetryParam) HasAttempted(channelID int) bool {
	_, ok := p.AttemptedChannelIds[channelID]
	return ok
}

func (p *RetryParam) GetRetry() int {
	if p.Retry == nil {
		return 0
	}
	return *p.Retry
}

func (p *RetryParam) SetRetry(retry int) {
	p.Retry = &retry
}

func (p *RetryParam) IncreaseRetry() {
	if p.MultiKeyRetryChannel != 0 {
		return
	}
	if p.channelRetry.id != 0 {
		p.AttemptIndex++
	}
	if p.channelRetry.limit != nil && p.channelRetry.used < *p.channelRetry.limit {
		p.channelRetry.used++
		return
	}
	p.advanceRoute()
}

func (p *RetryParam) advanceRoute() {
	p.channelRetry = channelRetry{}
	if p.resetNextTry {
		p.resetNextTry = false
		return
	}
	if p.Retry == nil {
		p.Retry = new(int)
	}
	*p.Retry++
}

func (p *RetryParam) ResetRetryNextTry() {
	p.resetNextTry = true
}

// CacheGetRandomSatisfiedChannel tries to get a random channel that satisfies the requirements.
// 尝试获取一个满足要求的随机渠道。
//
// For "auto" tokenGroup with cross-group Retry enabled:
// 对于启用了跨分组重试的 "auto" tokenGroup：
//
//   - Each group will exhaust all its priorities before moving to the next group.
//     每个分组会用完所有优先级后才会切换到下一个分组。
//
//   - Uses ContextKeyAutoGroupIndex to track current group index.
//     使用 ContextKeyAutoGroupIndex 跟踪当前分组索引。
//
//   - Uses ContextKeyAutoGroupRetryIndex to track the global Retry count when current group started.
//     使用 ContextKeyAutoGroupRetryIndex 跟踪当前分组开始时的全局重试次数。
//
//   - priorityRetry = Retry - startRetryIndex, represents the priority level within current group.
//     priorityRetry = Retry - startRetryIndex，表示当前分组内的优先级级别。
//
//   - When GetRandomSatisfiedChannel returns nil (priorities exhausted), moves to next group.
//     当 GetRandomSatisfiedChannel 返回 nil（优先级用完）时，切换到下一个分组。
//
// Example flow (2 groups, each with 2 priorities, RetryTimes=3):
// 示例流程（2个分组，每个有2个优先级，RetryTimes=3）：
//
//	Retry=0: GroupA, priority0 (startRetryIndex=0, priorityRetry=0)
//	         分组A, 优先级0
//
//	Retry=1: GroupA, priority1 (startRetryIndex=0, priorityRetry=1)
//	         分组A, 优先级1
//
//	Retry=2: GroupA exhausted → GroupB, priority0 (startRetryIndex=2, priorityRetry=0)
//	         分组A用完 → 分组B, 优先级0
//
//	Retry=3: GroupB, priority1 (startRetryIndex=2, priorityRetry=1)
//	         分组B, 优先级1
func CacheGetRandomSatisfiedChannel(param *RetryParam) (*model.Channel, string, error) {
	var channel *model.Channel
	var err error
	selectGroup := param.TokenGroup
	userGroup := common.GetContextKeyString(param.Ctx, constant.ContextKeyUserGroup)
	affinityRetryOffset := param.Ctx.GetInt(ginKeyChannelAffinityRetryOffset)

	if current := param.channelRetry; current.used > 0 {
		// Rerun eligibility and admission for the same channel. Only this
		// selection may ignore the previous attempt, never a later fallback.
		if _, allowed := param.AllowedChannelIds[current.id]; param.AllowedChannelIds == nil || allowed {
			same := *param
			same.AllowedChannelIds = map[int]struct{}{current.id: {}}
			same.AttemptedChannelIds = nil
			channel, _, err = getSatisfiedChannelForRoute(&same, current.group, 0)
			if err != nil {
				return nil, current.group, err
			}
			if channel != nil {
				param.RecordCapacitySelection(current.group, param.GetRetry())
				return channel, current.group, nil
			}
		}
		// Disabled, isolated or otherwise unavailable since the last attempt.
		param.advanceRoute()
		if param.GetRetry() > common.RetryTimes {
			return nil, current.group, nil
		}
	}

	if param.TokenGroup == "auto" {
		var lastSelectionErr error
		autoGroups := GetRequestAutoGroups(param.Ctx, userGroup)
		if len(autoGroups) == 0 {
			return nil, selectGroup, errors.New("auto groups is not enabled")
		}

		// startGroupIndex: the group index to start searching from
		// startGroupIndex: 开始搜索的分组索引
		startGroupIndex := 0
		crossGroupRetry := common.GetContextKeyBool(param.Ctx, constant.ContextKeyTokenCrossGroupRetry)

		if lastGroupIndex, exists := common.GetContextKey(param.Ctx, constant.ContextKeyAutoGroupIndex); exists {
			if idx, ok := lastGroupIndex.(int); ok {
				startGroupIndex = idx
			}
		}

		for i := startGroupIndex; i < len(autoGroups); i++ {
			autoGroup := autoGroups[i]
			if policy := ParameterPolicy(param.Ctx); policy != nil && param.AttemptIndex > 0 && !crossGroupRetry && policy.selected != nil && autoGroup != policy.selected.Group {
				break
			}
			// Calculate priorityRetry for current group
			// 计算当前分组的 priorityRetry
			groupRetry := param.GetRetry()
			// A new group starts from its highest priority without the affinity offset.
			if i > startGroupIndex {
				groupRetry = 0
			}
			priorityRetry := max(groupRetry-affinityRetryOffset, 0)
			logger.LogDebug(param.Ctx, "Auto selecting group: %s, priorityRetry: %d", autoGroup, priorityRetry)

			var allAttempted bool
			channel, allAttempted, err = getSatisfiedChannelForRoute(param, autoGroup, priorityRetry)
			switch {
			case errors.Is(err, ErrGroupModelChannelDenied):
				if lastSelectionErr == nil {
					lastSelectionErr = err
				}
			case errors.Is(err, model.ErrParameterCapabilityUnsupported):
				lastSelectionErr = err
			case err != nil:
				return nil, autoGroup, err
			}
			if channel == nil {
				if allAttempted && !crossGroupRetry {
					return nil, autoGroup, nil
				}
				// Current group has no available channel for this model, try next group
				// 当前分组没有该模型的可用渠道，尝试下一个分组
				logger.LogDebug(param.Ctx, "No available channel in group %s for model %s at priorityRetry %d, trying next group", autoGroup, param.ModelName, priorityRetry)
				// 重置状态以尝试下一个分组
				common.SetContextKey(param.Ctx, constant.ContextKeyAutoGroupIndex, i+1)
				common.SetContextKey(param.Ctx, constant.ContextKeyAutoGroupRetryIndex, 0)
				// Reset retry counter so outer loop can continue for next group
				// 重置重试计数器，以便外层循环可以为下一个分组继续
				param.SetRetry(0)
				affinityRetryOffset = 0
				param.Ctx.Set(ginKeyChannelAffinityRetryOffset, 0)
				continue
			}
			common.SetContextKey(param.Ctx, constant.ContextKeyAutoGroup, autoGroup)
			selectGroup = autoGroup
			logger.LogDebug(param.Ctx, "Auto selected group: %s", autoGroup)

			param.RecordCapacitySelection(autoGroup, priorityRetry)
			if err := param.ApplyChannelRetryPolicy(autoGroup, channel.Id); err != nil {
				return nil, autoGroup, err
			}

			// Prepare state for next retry
			// 为下一次重试准备状态
			if crossGroupRetry && i+1 < len(autoGroups) && groupRetry >= common.RetryTimes {
				// Current group has exhausted all retries, prepare to switch to next group
				// This request still uses current group, but next retry will use next group
				// 当前分组已用完所有重试次数，准备切换到下一个分组
				// 本次请求仍使用当前分组，但下次重试将使用下一个分组
				logger.LogDebug(param.Ctx, "Current group %s retries exhausted (groupRetry=%d >= RetryTimes=%d), preparing switch to next group for next retry", autoGroup, groupRetry, common.RetryTimes)
				common.SetContextKey(param.Ctx, constant.ContextKeyAutoGroupIndex, i+1)
				// Reset retry counter so outer loop can continue for next group
				// 重置重试计数器，以便外层循环可以为下一个分组继续
				param.SetRetry(0)
				param.ResetRetryNextTry()
				param.Ctx.Set(ginKeyChannelAffinityRetryOffset, 0)
			} else {
				// Stay in current group, save current state
				// 保持在当前分组，保存当前状态
				common.SetContextKey(param.Ctx, constant.ContextKeyAutoGroupIndex, i)
			}
			break
		}
		if channel == nil {
			if capacityErr := param.CapacityError(); capacityErr != nil {
				return nil, selectGroup, capacityErr
			}
		}
		if channel == nil && lastSelectionErr != nil {
			return nil, selectGroup, lastSelectionErr
		}
	} else {
		channel, _, err = getSatisfiedChannelForRoute(param, param.TokenGroup, max(param.GetRetry()-affinityRetryOffset, 0))
		if err != nil {
			return nil, param.TokenGroup, err
		}
	}
	if channel == nil {
		if err := param.CapacityError(); err != nil {
			return nil, selectGroup, err
		}
	}
	if param.TokenGroup != "auto" {
		param.RecordCapacitySelection(param.TokenGroup, param.GetRetry())
		if channel != nil {
			if err := param.ApplyChannelRetryPolicy(param.TokenGroup, channel.Id); err != nil {
				return nil, selectGroup, err
			}
		}
	}
	return channel, selectGroup, nil
}

func pinnedTaskPluginIdentities(c *gin.Context, expected string) ([]int, []string) {
	if c == nil || expected == "" {
		return nil, nil
	}
	// A shared host endpoint and a native route several plugins declare both
	// admit a channel of any candidate.
	var generation *jsplugin.RoutingGeneration
	var candidates []*jsplugin.LoadedPlugin
	if value, exists := c.Get(jsplugin.ContextKeyPinnedEndpoint); exists {
		if pinned, ok := value.(jsplugin.PinnedEndpoint); ok && len(pinned.Candidates) > 1 {
			generation = pinned.Generation
			for _, candidate := range pinned.Candidates {
				candidates = append(candidates, candidate.Plugin)
			}
		}
	} else if value, exists := c.Get(jsplugin.ContextKeyPinnedRoute); exists {
		if pinned, ok := value.(jsplugin.PinnedRoute); ok && len(pinned.Candidates) > 1 {
			generation = pinned.Generation
			for _, candidate := range pinned.Candidates {
				candidates = append(candidates, candidate.Plugin)
			}
		}
	}
	if generation != nil {
		expectedFound := false
		channelTypes := make([]int, 0, len(candidates))
		pluginKeys := make([]string, 0, len(candidates))
		seen := make(map[int]struct{}, len(candidates))
		for _, candidate := range candidates {
			if candidate == nil {
				continue
			}
			if candidate.Meta.Key == expected {
				expectedFound = true
			}
			pluginKeys = append(pluginKeys, candidate.Meta.Key)
			for _, channelType := range candidate.Meta.ChannelTypes {
				if channelType == 0 || channelType == constant.ChannelTypeTaskPlugin {
					continue
				}
				if _, duplicate := seen[channelType]; duplicate {
					continue
				}
				if plugin, indexed := generation.GetByChannelType(channelType); indexed && plugin == candidate {
					seen[channelType] = struct{}{}
					channelTypes = append(channelTypes, channelType)
				}
			}
		}
		if expectedFound {
			return channelTypes, pluginKeys
		}
	}
	value, exists := c.Get(jsplugin.ContextKeyPinnedPlugin)
	pinned, ok := value.(jsplugin.PinnedPlugin)
	if !exists || !ok || pinned.Generation == nil || pinned.Plugin == nil || pinned.Plugin.Meta.Key != expected {
		return nil, nil
	}
	channelTypes := make([]int, 0, len(pinned.Plugin.Meta.ChannelTypes))
	for _, channelType := range pinned.Plugin.Meta.ChannelTypes {
		if channelType == 0 || channelType == constant.ChannelTypeTaskPlugin {
			continue
		}
		channelTypes = append(channelTypes, channelType)
	}
	return channelTypes, []string{expected}
}

// ChannelSelectError explains why SelectChannelForRequest found no channel.
// Callers render it for their transport: the HTTP distributor localizes
// MessageID with its own helpers and the Responses WebSocket relay wraps it in
// a NewAPIError. Message is set instead of MessageID when the text is a fixed
// error code that clients match on.
type ChannelSelectError struct {
	StatusCode int
	Code       types.ErrorCode
	MessageID  string
	Params     map[string]any
	Message    string
	// FilterKind and Channel identify a candidate rejected by request filters.
	FilterKind dto.ChannelFilterKind
	Channel    *model.Channel
	// NoAvailableChannel marks the "no channel for this group and model"
	// outcome so the distributor can name the claiming task plugin.
	NoAvailableChannel bool
}

// Routing may consult a video pool before it enumerates candidates. Preserve
// the policy failure category regardless of which lookup triggered admission.
func parameterSelectionError(err error) *ChannelSelectError {
	if errors.Is(err, ErrGroupModelChannelDenied) {
		return &ChannelSelectError{StatusCode: http.StatusForbidden, Message: "channel_excluded_by_routing_policy"}
	}
	if guard, ok := relaycommon.AsParamOverrideReturnError(err); ok {
		apiErr := relaycommon.NewAPIErrorFromParamOverride(guard)
		return &ChannelSelectError{StatusCode: apiErr.StatusCode, Code: apiErr.GetErrorCode(), Message: guard.Error()}
	}
	if errors.Is(err, ErrParameterPolicyConfiguration) {
		return &ChannelSelectError{StatusCode: http.StatusInternalServerError, Message: ErrParameterPolicyConfiguration.Error()}
	}
	if errors.Is(err, model.ErrParameterCapabilityUnsupported) {
		return &ChannelSelectError{StatusCode: http.StatusBadRequest, MessageID: i18n.MsgDistributorInvalidRequest, Params: map[string]any{"Error": model.ErrParameterCapabilityUnsupported.Error()}}
	}
	return nil
}

// SelectChannelForRequest resolves the channel for one attempt with the rules
// shared by the HTTP distributor and the Responses WebSocket relay: a pinned
// channel wins, then session affinity (first attempt only), then a random
// eligible channel; every candidate must satisfy the request's channel
// filters. The group the channel was chosen from is returned for auto-group
// callers. The caller still applies SetupContextForSelectedChannel.
func SelectChannelForRequest(c *gin.Context, modelName string, retry *RetryParam) (*model.Channel, string, *ChannelSelectError) {
	constraints := GetChannelConstraints(c)
	pin, found, overridden := constraints.ResolvedPin()
	boundID := common.GetContextKeyInt(c, constant.ContextKeyTokenBoundChannelId)
	var userRouting map[int]model.UserChannelRoutingOverride
	if policy := ParameterPolicy(c); policy != nil && !found && retry.TokenGroup != "auto" {
		s, err := policy.Group(c, retry.TokenGroup)
		if err != nil {
			return nil, "", parameterSelectionError(err)
		}
		retry.RequestBody, retry.RequestBodySize = s.SelectionBody, &policy.OriginalSize
		retry.DynamicRoutingEligible = s.DynamicRoutingEligible
	}
	if boundID > 0 {
		if !found || pin.ChannelId != boundID || len(overridden) > 0 {
			return nil, "", &ChannelSelectError{StatusCode: http.StatusForbidden, Message: "channel_binding_conflict"}
		}
	} else {
		var err error
		userRouting, err = retry.UserChannelRoutingForGroup(retry.TokenGroup)
		if err != nil {
			if failure := parameterSelectionError(err); failure != nil {
				return nil, "", failure
			}
			return nil, "", &ChannelSelectError{StatusCode: http.StatusServiceUnavailable, Message: "user_channel_routing_unavailable"}
		}
	}
	if found {
		override, member := userRouting[pin.ChannelId]
		if len(userRouting) > 0 && !member || override.Disabled {
			return nil, "", &ChannelSelectError{StatusCode: http.StatusForbidden, Message: "user_channel_disabled"}
		}
		for _, lost := range overridden {
			logger.LogWarn(c, common.LogText(
				"channel pin overridden: winning_source=%s winning_channel_id=%d overridden_source=%s overridden_channel_id=%d",
				pin.Source, pin.ChannelId, lost.Source, lost.ChannelId,
			))
		}
		channel, err := model.CacheGetChannel(pin.ChannelId)
		if err != nil {
			return nil, "", pinnedChannelUnavailable(pin, http.StatusBadRequest, i18n.MsgDistributorInvalidChannelId)
		}
		if channel.Status != common.ChannelStatusEnabled {
			return nil, "", pinnedChannelUnavailable(pin, http.StatusForbidden, i18n.MsgDistributorChannelDisabled)
		}
		if ok, kind := model.ChannelSatisfiesFilters(channel, modelName, constraints.Filters); !ok {
			return nil, "", &ChannelSelectError{
				StatusCode: http.StatusBadRequest, Code: types.ErrorCode(kind), MessageID: i18n.MsgDistributorNoAvailableChannel,
				Params:     map[string]any{"Group": common.GetContextKeyString(c, constant.ContextKeyUsingGroup), "Model": modelName},
				FilterKind: kind, Channel: channel,
			}
		}
		selectedGroup, err := ResolveSelectedChannelGroup(c, channel.Id, modelName)
		if err != nil {
			if failure := parameterSelectionError(err); failure != nil {
				return nil, "", failure
			}
			return nil, "", &ChannelSelectError{StatusCode: http.StatusForbidden, Message: "channel_excluded_by_routing_policy"}
		}
		if capabilityErr := retry.checkChannelParameters(selectedGroup, channel); capabilityErr != nil {
			if failure := parameterSelectionError(capabilityErr); failure != nil {
				return nil, "", failure
			}
			if ParameterPolicy(c) != nil {
				return nil, "", &ChannelSelectError{StatusCode: http.StatusBadRequest, Message: model.ErrParameterCapabilityUnsupported.Error()}
			}
			return nil, "", &ChannelSelectError{StatusCode: http.StatusBadRequest, MessageID: i18n.MsgDistributorInvalidRequest, Params: map[string]any{"Error": capabilityErr.Error()}}
		}
		if retry.AllowedChannelIds != nil {
			if _, allowed := retry.AllowedChannelIds[channel.Id]; !allowed {
				return nil, "", &ChannelSelectError{StatusCode: http.StatusServiceUnavailable, Message: "The specified channel has no replica for every referenced asset"}
			}
		}
		if boundID > 0 {
			return channel, selectedGroup, nil
		}
		if recovering, err := retry.channelRecovering(selectedGroup, channel.Id); err != nil || recovering {
			return nil, "", &ChannelSelectError{StatusCode: http.StatusServiceUnavailable, Message: "channel_recovering"}
		}
		if retry.TokenGroup == "auto" {
			common.SetContextKey(c, constant.ContextKeyAutoGroup, selectedGroup)
		}
		if err := retry.ApplyChannelRetryPolicy(selectedGroup, channel.Id); err != nil {
			return nil, "", &ChannelSelectError{StatusCode: http.StatusServiceUnavailable, Message: "user_channel_routing_unavailable"}
		}
		return channel, selectedGroup, nil
	}

	usingGroup := retry.TokenGroup
	var channel *model.Channel
	var selectGroup string
	hasUserRouting := len(userRouting) > 0
	if retry.TokenGroup == "auto" {
		for _, group := range GetRequestAutoGroups(c, common.GetContextKeyString(c, constant.ContextKeyUserGroup)) {
			for _, row := range retry.userGroupRouting {
				if row.RoutingGroup == group {
					hasUserRouting = true
				}
			}
		}
	}
	if retry.AttemptIndex == 0 && retry.GetRetry() == 0 && !hasUserRouting {
		if id, hit := GetPreferredChannelByAffinity(c, modelName, usingGroup); hit {
			var affinityErr *ChannelSelectError
			channel, selectGroup, affinityErr = retry.selectAffinityChannel(id, modelName)
			if affinityErr != nil {
				return nil, "", affinityErr
			}
		}
	}

	if channel == nil {
		var err error
		channel, selectGroup, err = CacheGetRandomSatisfiedChannel(retry)
		if err != nil {
			if ParameterPolicy(c) != nil {
				if failure := parameterSelectionError(err); failure != nil {
					return nil, selectGroup, failure
				}
			}
			if errors.Is(err, model.ErrParameterCapabilityUnsupported) {
				return nil, selectGroup, &ChannelSelectError{StatusCode: http.StatusBadRequest, MessageID: i18n.MsgDistributorInvalidRequest, Params: map[string]any{"Error": err.Error()}}
			}
			showGroup := usingGroup
			if usingGroup == "auto" {
				showGroup = fmt.Sprintf("auto(%s)", selectGroup)
			}
			return nil, selectGroup, &ChannelSelectError{
				StatusCode: http.StatusServiceUnavailable, Code: types.ErrorCodeModelNotFound, MessageID: i18n.MsgDistributorGetChannelFailed,
				Params: map[string]any{"Group": showGroup, "Model": modelName, "Error": err.Error()},
			}
		}
		if channel == nil {
			return nil, selectGroup, &ChannelSelectError{
				StatusCode: http.StatusServiceUnavailable, Code: types.ErrorCodeModelNotFound, MessageID: i18n.MsgDistributorNoAvailableChannel,
				Params: map[string]any{"Group": usingGroup, "Model": modelName}, NoAvailableChannel: true,
			}
		}
	}
	if ok, kind := model.ChannelSatisfiesFilters(channel, modelName, constraints.Filters); !ok {
		return nil, selectGroup, &ChannelSelectError{
			StatusCode: http.StatusServiceUnavailable, Code: types.ErrorCodeModelNotFound, MessageID: i18n.MsgDistributorNoAvailableChannel,
			Params:     map[string]any{"Group": common.GetContextKeyString(c, constant.ContextKeyUsingGroup), "Model": modelName},
			FilterKind: kind, Channel: channel, NoAvailableChannel: true,
		}
	}
	if err := retry.ApplyChannelRetryPolicy(selectGroup, channel.Id); err != nil {
		return nil, selectGroup, &ChannelSelectError{StatusCode: http.StatusServiceUnavailable, Message: "user_channel_routing_unavailable"}
	}
	return channel, selectGroup, nil
}

// selectAffinityChannel checks only the actual affinity hit. Probing every
// auto group would execute public guards for unrelated groups and, on
// historical revisions, could trigger unnecessary downloads.
func (p *RetryParam) selectAffinityChannel(id int, modelName string) (*model.Channel, string, *ChannelSelectError) {
	c := p.Ctx
	if p.Capacity != nil {
		if _, blocked := p.Capacity.blocked[id]; blocked {
			return nil, "", nil
		}
	}
	strict := RequestPolicy(c).SessionMode == "strict"
	preferred, err := model.CacheGetChannel(id)
	eligible := err == nil && preferred != nil && preferred.Status == common.ChannelStatusEnabled
	if eligible {
		eligible, _ = model.ChannelSatisfiesFilters(preferred, modelName, GetChannelConstraints(c).Filters)
	}
	if eligible && p.AllowedChannelIds != nil {
		_, eligible = p.AllowedChannelIds[id]
	}
	var group string
	if eligible {
		group, err = ResolveSelectedChannelGroup(c, id, modelName)
		eligible = err == nil
	}
	if eligible {
		err = p.checkChannelParameters(group, preferred)
		eligible = err == nil
	}
	if err != nil && !errors.Is(err, model.ErrParameterCapabilityUnsupported) && !errors.Is(err, ErrGroupModelChannelDenied) {
		// An explicit public guard or a broken public configuration cannot
		// be worked around by trying a different provider.
		if failure := parameterSelectionError(err); failure != nil {
			return nil, "", failure
		}
	}
	if eligible && !strict {
		usePool, err := p.routingOverridesAffinity(group)
		if err != nil {
			if failure := parameterSelectionError(err); failure != nil {
				return nil, "", failure
			}
			return nil, "", &ChannelSelectError{StatusCode: http.StatusServiceUnavailable, Message: "model_routing_pool_unavailable"}
		}
		if usePool {
			// The affinity entry is valid. Leave it in place for future calls.
			return nil, "", nil
		}
	}
	if eligible {
		recovering, err := p.channelRecovering(group, id)
		eligible = err == nil && !recovering
	}
	if !eligible {
		if !ShouldKeepChannelAffinityOnChannelDisabled() {
			ClearCurrentChannelAffinityCache(c)
		}
		if strict {
			return nil, "", &ChannelSelectError{StatusCode: http.StatusServiceUnavailable, Message: "strict_session_binding_unavailable"}
		}
		return nil, "", nil
	}
	if p.TokenGroup == "auto" {
		common.SetContextKey(c, constant.ContextKeyAutoGroup, group)
	}
	MarkChannelAffinityUsed(c, group, id)
	return preferred, group, nil
}

// Best-effort affinity yields to smart routing and legacy video delivery ranking.
// V1 checks all token groups. V2 uses the preferred channel's authorized
// group and its normalized request, just like ordinary candidate selection.
func (p *RetryParam) routingOverridesAffinity(group string) (bool, error) {
	groups := []string{group}
	body, dynamicEligible := p.RequestBody, p.DynamicRoutingEligible
	policy := ParameterPolicy(p.Ctx)
	if policy != nil {
		snapshot, err := policy.Group(p.Ctx, group)
		if err != nil {
			return false, err
		}
		body, dynamicEligible = snapshot.SelectionBody, snapshot.DynamicRoutingEligible
	} else if p.TokenGroup == "auto" {
		groups = GetRequestAutoGroups(p.Ctx, common.GetContextKeyString(p.Ctx, constant.ContextKeyUserGroup))
	}
	if (policy == nil || !policy.Release.SupportOnlyMedia()) && RequestHasVideoMedia(body) {
		return true, nil
	}
	for _, candidate := range groups {
		strategy, err := p.RoutingStrategy(candidate)
		if err != nil {
			return false, err
		}
		route, err := p.videoRoute(candidate)
		if err != nil {
			return false, err
		}
		if route != nil && route.Pool != nil || p.isImageRequest() && strategy != nil && strategy.Mode == model.RoutingModeSmart {
			return true, nil
		}
		if dynamicEligible && (strategy.UsesDynamicRouting() || strategy == nil && DynamicRoutingEnabled()) {
			return true, nil
		}
	}
	return false, nil
}

// Origin-task pins report a fixed code so task polling can tell a retired
// channel from a malformed request.
func pinnedChannelUnavailable(pin dto.ChannelPin, statusCode int, messageID string) *ChannelSelectError {
	if pin.Source == dto.PinSourceOriginTask {
		return &ChannelSelectError{StatusCode: http.StatusBadRequest, Code: "origin_task_channel_disabled", Message: "origin_task_channel_disabled"}
	}
	return &ChannelSelectError{StatusCode: statusCode, MessageID: messageID}
}

// AppendUsedChannel records an attempted channel in the request's channel
// trail, which the retry log and the consume log's admin_info both read.
func AppendUsedChannel(c *gin.Context, channelID int) {
	c.Set("use_channel", append(c.GetStringSlice("use_channel"), fmt.Sprintf("%d", channelID)))
}
