package model

import (
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/relayparam"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
)

type cachedChannelRouting struct {
	ChannelId int
	Model     string
	Priority  int64
	RPM       int64
	TPM       int64
	Weight    uint
}

// A model key with no enabled routes still represents a configured model.
var group2model2channels map[string]map[string][]cachedChannelRouting
var channelsIDM map[int]*Channel // all channels include disabled
// channel2advancedCustomConfig caches parsed Advanced Custom (type 58) configs so
// path-aware selection avoids re-parsing JSON per request. Refreshed on full sync.
var channel2advancedCustomConfig map[int]*dto.AdvancedCustomConfig
var channel2parameterCapabilityConfig map[int]*dto.ParameterCapabilityConfig
var channelSyncLock sync.RWMutex

func InitChannelCache() {
	if !common.MemoryCacheEnabled {
		InvalidatePricingCache()
		rebuildTaskAliasView()
		return
	}
	newChannelId2channel := make(map[int]*Channel)
	newChannel2advancedCustomConfig := make(map[int]*dto.AdvancedCustomConfig)
	newChannel2parameterCapabilityConfig := make(map[int]*dto.ParameterCapabilityConfig)
	var channels []*Channel
	if err := DB.Find(&channels).Error; err != nil {
		common.SysLog(fmt.Sprintf("failed to sync channels from database: %v", err))
		return
	}
	for _, channel := range channels {
		newChannelId2channel[channel.Id] = channel
		if channel.Type == constant.ChannelTypeAdvancedCustom {
			if config := channel.GetOtherSettings().AdvancedCustom; config != nil {
				newChannel2advancedCustomConfig[channel.Id] = config
			}
		}
		if config := channel.GetOtherSettings().ParameterCapabilities; config != nil {
			newChannel2parameterCapabilityConfig[channel.Id] = config
		}
	}
	var abilities []*Ability
	if err := DB.Find(&abilities).Error; err != nil {
		common.SysLog(fmt.Sprintf("failed to sync channel abilities from database: %v", err))
		return
	}
	newGroup2model2channels := make(map[string]map[string][]cachedChannelRouting)
	for _, ability := range abilities {
		if _, ok := newChannelId2channel[ability.ChannelId]; !ok {
			continue
		}
		if _, ok := newGroup2model2channels[ability.Group]; !ok {
			newGroup2model2channels[ability.Group] = make(map[string][]cachedChannelRouting)
		}
		models := newGroup2model2channels[ability.Group]
		if !ability.Enabled {
			if _, exists := models[ability.Model]; !exists {
				models[ability.Model] = nil
			}
			continue
		}
		models[ability.Model] = append(
			models[ability.Model],
			cachedChannelRouting{
				ChannelId: ability.ChannelId,
				Model:     ability.Model,
				Priority:  effectiveAbilityPriority(ability),
				Weight:    ability.Weight,
				RPM:       ability.RPM, TPM: ability.TPM,
			},
		)
	}

	// sort by priority
	for group, model2channels := range newGroup2model2channels {
		for model, routings := range model2channels {
			sort.Slice(routings, func(i, j int) bool {
				return routings[i].Priority > routings[j].Priority
			})
			newGroup2model2channels[group][model] = routings
		}
	}

	channelSyncLock.Lock()
	group2model2channels = newGroup2model2channels
	//channelsIDM = newChannelId2channel
	for i, channel := range newChannelId2channel {
		if channel.ChannelInfo.IsMultiKey {
			channel.Keys = channel.GetKeys()
			if channel.ChannelInfo.MultiKeyMode == constant.MultiKeyModePolling {
				if oldChannel, ok := channelsIDM[i]; ok {
					// 存在旧的渠道，如果是多key且轮询，保留轮询索引信息
					if oldChannel.ChannelInfo.IsMultiKey && oldChannel.ChannelInfo.MultiKeyMode == constant.MultiKeyModePolling {
						channel.ChannelInfo.MultiKeyPollingIndex = oldChannel.ChannelInfo.MultiKeyPollingIndex
					}
				}
			}
		}
	}
	channelsIDM = newChannelId2channel
	channel2advancedCustomConfig = newChannel2advancedCustomConfig
	channel2parameterCapabilityConfig = newChannel2parameterCapabilityConfig
	channelSyncLock.Unlock()
	// Lock ordering: InvalidatePricingCache acquires updatePricingLock, and
	// GetPricing (holding updatePricingLock) nests channelSyncLock.RLock via
	// loadPricingAdvancedCustomConfigs. channelSyncLock MUST be released before
	// invalidating the pricing cache, otherwise the reversed order deadlocks.
	InvalidatePricingCache()
	rebuildTaskAliasView()
	common.SysLog(common.LogText("channels synced from database"))
}

func SyncChannelCache(frequency int) {
	for {
		time.Sleep(time.Duration(frequency) * time.Second)
		common.SysLog(common.LogText("syncing channels from database"))
		InitChannelCache()
	}
}

func GetRandomSatisfiedChannel(group string, model string, retry int, requestPath string) (*Channel, error) {
	return GetRandomSatisfiedChannelWithSelectionFilters(group, model, retry, ChannelSelectionFilters{RequestPath: requestPath})
}

// GetRandomSatisfiedChannelWithFilter selects a channel from the supplied
// allowed set. A nil set preserves the ordinary unconstrained selection path.
func GetRandomSatisfiedChannelWithFilter(group string, model string, retry int, requestPath string, allowedChannelIds map[int]struct{}) (*Channel, error) {
	return GetRandomSatisfiedChannelWithSelectionFilters(group, model, retry, ChannelSelectionFilters{
		RequestPath:       requestPath,
		AllowedChannelIds: allowedChannelIds,
	})
}

func GetRandomSatisfiedChannelWithSelectionFilters(group string, model string, retry int, filters ChannelSelectionFilters) (*Channel, error) {
	// if memory cache is disabled, get channel directly from database
	if !common.MemoryCacheEnabled {
		return GetChannelWithSelectionFilters(group, model, retry, filters)
	}

	channelSyncLock.RLock()
	defer channelSyncLock.RUnlock()

	routings, err := listCachedChannelCandidates(group, model, filters)
	if err != nil || len(routings) == 0 {
		return nil, err
	}

	if len(routings) == 1 {
		if channel, ok := channelsIDM[routings[0].ChannelId]; ok {
			return channel, nil
		}
		return nil, fmt.Errorf("database consistency error: channel #%d does not exist, please contact the administrator", routings[0].ChannelId)
	}

	uniquePriorities := make(map[int64]bool)
	for _, routing := range routings {
		if _, ok := channelsIDM[routing.ChannelId]; !ok {
			return nil, fmt.Errorf("database consistency error: channel #%d does not exist, please contact the administrator", routing.ChannelId)
		}
		uniquePriorities[routing.Priority] = true
	}
	var sortedUniquePriorities []int64
	for priority := range uniquePriorities {
		sortedUniquePriorities = append(sortedUniquePriorities, priority)
	}
	sort.Slice(sortedUniquePriorities, func(i, j int) bool { return sortedUniquePriorities[i] > sortedUniquePriorities[j] })

	if retry < 0 {
		retry = 0
	}
	if retry >= len(uniquePriorities) {
		retry = len(uniquePriorities) - 1
	}
	targetPriority := sortedUniquePriorities[retry]

	// get the priority for the given retry number
	var targetRoutings []cachedChannelRouting
	for _, routing := range routings {
		if routing.Priority == targetPriority {
			targetRoutings = append(targetRoutings, routing)
		}
	}

	if len(targetRoutings) == 0 {
		return nil, fmt.Errorf("no channel found, group: %s, model: %s, priority: %d", group, model, targetPriority)
	}

	abilities := make([]Ability, 0, len(targetRoutings))
	for _, routing := range targetRoutings {
		abilities = append(abilities, Ability{ChannelId: routing.ChannelId, Weight: routing.Weight})
	}
	channelId := chooseChannelIdByWeight(abilities, common.GetRandomInt)
	if channel, ok := channelsIDM[channelId]; ok {
		return channel, nil
	}
	return nil, fmt.Errorf("数据库一致性错误，渠道# %d 不存在，请联系管理员修复", channelId)
}

// Caller holds channelSyncLock. The returned slice must not be mutated.
func listCachedChannelCandidates(group, model string, filters ChannelSelectionFilters) ([]cachedChannelRouting, error) {
	filters.prepareParameterChecker()
	if !IsGroupModelAllowed(group, model) {
		return nil, nil
	}
	// First, try the exact model abilities. If all exact candidates fail request
	// constraints, normalized-model abilities remain eligible as a fallback.
	routings, parameterCandidateCount, firstParameterViolation, selectionErr := filterCachedChannelSelectionCandidates(
		group2model2channels[group][model], filters, model,
	)
	if len(routings) == 0 {
		normalizedModel := ratio_setting.RoutingMatchModelName(model)
		if normalizedModel != "" && normalizedModel != model {
			var normalizedParameterCandidateCount int
			var normalizedViolation error
			var normalizedErr error
			routings, normalizedParameterCandidateCount, normalizedViolation, normalizedErr = filterCachedChannelSelectionCandidates(
				group2model2channels[group][normalizedModel], filters, model,
			)
			if selectionErr == nil {
				selectionErr = normalizedErr
			}
			parameterCandidateCount += normalizedParameterCandidateCount
			if firstParameterViolation == nil {
				firstParameterViolation = normalizedViolation
			}
		}
	}
	if len(routings) == 0 && selectionErr != nil {
		return nil, selectionErr
	}
	if len(routings) == 0 && firstParameterViolation != nil && parameterCandidateCount > 0 {
		return nil, newParameterCapabilityUnsupportedError(model, firstParameterViolation)
	}

	if len(routings) == 0 {
		return nil, nil
	}

	return routings, nil
}

func filterCachedChannelSelectionCandidates(routings []cachedChannelRouting, filters ChannelSelectionFilters, requestModel string) ([]cachedChannelRouting, int, error, error) {
	if filters.RoutingPoolChannels != nil {
		pooled := make([]cachedChannelRouting, 0, len(routings))
		for _, routing := range routings {
			entry, exists := filters.RoutingPoolChannels[routing.ChannelId]
			if !exists || !entry.Enabled {
				continue
			}
			routing.Priority, routing.Weight = entry.Priority, entry.Weight
			pooled = append(pooled, routing)
		}
		routings = pooled
	}
	if len(filters.UserRoutingOverrides) > 0 {
		// Always copy: the source slice belongs to the shared channel cache.
		personalized := make([]cachedChannelRouting, 0, len(routings))
		for _, routing := range routings {
			override, member := filters.UserRoutingOverrides[routing.ChannelId]
			if !member || override.Disabled {
				continue
			}
			if override.Priority != nil {
				routing.Priority = *override.Priority
			}
			if override.Weight != nil {
				routing.Weight = *override.Weight
			}
			personalized = append(personalized, routing)
		}
		routings = personalized
	}
	routings = filterChannelsByRequestPathAndModel(routings, filters.RequestPath, requestModel)
	routings = filterChannelRoutingsByAllowedIds(routings, filters.AllowedChannelIds)
	if len(filters.Constraints) > 0 {
		eligible := make([]cachedChannelRouting, 0, len(routings))
		for _, routing := range routings {
			if ok, _ := ChannelSatisfiesFilters(channelsIDM[routing.ChannelId], requestModel, filters.Constraints); ok {
				eligible = append(eligible, routing)
			}
		}
		routings = eligible
	}
	parameterCandidateCount := len(routings)
	filtered, firstViolation, err := filterChannelRoutingsBySelectionParameters(routings, channel2parameterCapabilityConfig, channelsIDM, requestModel, filters)
	return filtered, parameterCandidateCount, firstViolation, err
}

func filterChannelRoutingsBySelectionParameters(routings []cachedChannelRouting, configs map[int]*dto.ParameterCapabilityConfig, channels map[int]*Channel, requestModel string, filters ChannelSelectionFilters) ([]cachedChannelRouting, error, error) {
	if len(routings) == 0 {
		return routings, nil, nil
	}
	filtered := make([]cachedChannelRouting, 0, len(routings))
	var firstViolation error
	var firstConfigurationError error
	for _, routing := range routings {
		channel := channels[routing.ChannelId]
		if channel == nil {
			filtered = append(filtered, routing)
			continue
		}
		supported, err := supportsSelectionParameters(channel, configs[routing.ChannelId], requestModel, filters.ParameterChecker, filters.UserCapabilities)
		if err != nil {
			var violation *relayparam.CapabilityViolationError
			if !errors.As(err, &violation) {
				if firstConfigurationError == nil {
					firstConfigurationError = err
				}
				continue
			}
			if firstViolation == nil {
				firstViolation = violation
			}
			continue
		}
		if supported {
			filtered = append(filtered, routing)
		}
	}
	return filtered, firstViolation, firstConfigurationError
}

func filterChannelRoutingsByAllowedIds(routings []cachedChannelRouting, allowedChannelIds map[int]struct{}) []cachedChannelRouting {
	if allowedChannelIds == nil {
		return routings
	}
	filtered := make([]cachedChannelRouting, 0, len(routings))
	for _, routing := range routings {
		if _, ok := allowedChannelIds[routing.ChannelId]; ok {
			filtered = append(filtered, routing)
		}
	}
	return filtered
}

// filterChannelsByRequestPathAndModel restricts candidates by request path and
// model. Only Advanced Custom (type 58) channels are path-checked: they are kept
// only when one of their configured routes matches requestPath and model. All
// other channel types always pass. When requestPath is empty, filtering is skipped.
// Caller must hold channelSyncLock (read lock). The cached slice is never mutated.
func filterChannelsByRequestPathAndModel(routings []cachedChannelRouting, requestPath string, model string) []cachedChannelRouting {
	if requestPath == "" || len(routings) == 0 {
		return routings
	}
	filtered := make([]cachedChannelRouting, 0, len(routings))
	for _, routing := range routings {
		channel, ok := channelsIDM[routing.ChannelId]
		if !ok {
			// keep it so the downstream consistency error is raised as before
			filtered = append(filtered, routing)
			continue
		}
		if channel.Type != constant.ChannelTypeAdvancedCustom {
			filtered = append(filtered, routing)
			continue
		}
		if config := channel2advancedCustomConfig[routing.ChannelId]; config != nil && config.SupportsPathForModel(requestPath, model) {
			filtered = append(filtered, routing)
		}
	}
	return filtered
}

// ListEligibleChannels resolves the channel bindings for the same candidate
// set used by selection, before priority and weight choose a winner.
func ListEligibleChannels(group, name string, filters ChannelSelectionFilters) ([]*Channel, error) {
	if !common.MemoryCacheEnabled {
		abilities, err := listDBChannelCandidates(group, name, filters)
		if err != nil || len(abilities) == 0 {
			return nil, err
		}
		ids := make([]int, 0, len(abilities))
		for _, ability := range abilities {
			ids = append(ids, ability.ChannelId)
		}
		return GetChannelsByIds(ids)
	}
	channelSyncLock.RLock()
	defer channelSyncLock.RUnlock()
	routes, err := listCachedChannelCandidates(group, name, filters)
	if err != nil {
		return nil, err
	}
	channels := make([]*Channel, 0, len(routes))
	for _, route := range routes {
		if ch := channelsIDM[route.ChannelId]; ch != nil {
			channels = append(channels, ch)
		}
	}
	return channels, nil
}

func CacheGetChannel(id int) (*Channel, error) {
	if !common.MemoryCacheEnabled {
		return GetChannelById(id, true)
	}
	channelSyncLock.RLock()
	defer channelSyncLock.RUnlock()

	c, ok := channelsIDM[id]
	if !ok {
		return nil, fmt.Errorf("channel #%d no longer exists", id)
	}
	return c, nil
}

func CacheGetChannelInfo(id int) (*ChannelInfo, error) {
	if !common.MemoryCacheEnabled {
		channel, err := GetChannelById(id, true)
		if err != nil {
			return nil, err
		}
		return &channel.ChannelInfo, nil
	}
	channelSyncLock.RLock()
	defer channelSyncLock.RUnlock()

	c, ok := channelsIDM[id]
	if !ok {
		return nil, fmt.Errorf("channel #%d no longer exists", id)
	}
	return &c.ChannelInfo, nil
}

func CacheUpdateChannelStatus(id int, status int) {
	if !common.MemoryCacheEnabled {
		return
	}
	channelSyncLock.Lock()
	defer channelSyncLock.Unlock()
	if channel, ok := channelsIDM[id]; ok {
		channel.Status = status
	}
	if status != common.ChannelStatusEnabled {
		// delete the channel from group2model2channels
		for group, model2channels := range group2model2channels {
			for model, routings := range model2channels {
				for i, routing := range routings {
					if routing.ChannelId == id {
						// remove the channel from the slice
						group2model2channels[group][model] = append(routings[:i], routings[i+1:]...)
						break
					}
				}
			}
		}
	}
}

func CacheUpdateChannel(channel *Channel) {
	if !common.MemoryCacheEnabled {
		return
	}
	channelSyncLock.Lock()
	if channel == nil {
		channelSyncLock.Unlock()
		return
	}

	if channelsIDM == nil {
		channelsIDM = make(map[int]*Channel)
	}
	if oldChannel, ok := channelsIDM[channel.Id]; ok {
		logger.LogDebug(nil, "CacheUpdateChannel before: id=%d, name=%s, status=%d, polling_index=%d", channel.Id, channel.Name, channel.Status, oldChannel.ChannelInfo.MultiKeyPollingIndex)
	}
	channelsIDM[channel.Id] = channel
	if channel2advancedCustomConfig == nil {
		channel2advancedCustomConfig = make(map[int]*dto.AdvancedCustomConfig)
	}
	if channel2parameterCapabilityConfig == nil {
		channel2parameterCapabilityConfig = make(map[int]*dto.ParameterCapabilityConfig)
	}
	delete(channel2advancedCustomConfig, channel.Id)
	if channel.Type == constant.ChannelTypeAdvancedCustom {
		if config := channel.GetOtherSettings().AdvancedCustom; config != nil {
			channel2advancedCustomConfig[channel.Id] = config
		}
	}
	delete(channel2parameterCapabilityConfig, channel.Id)
	if config := channel.GetOtherSettings().ParameterCapabilities; config != nil {
		channel2parameterCapabilityConfig[channel.Id] = config
	}
	logger.LogDebug(nil, "CacheUpdateChannel after: id=%d, name=%s, status=%d, polling_index=%d", channel.Id, channel.Name, channel.Status, channel.ChannelInfo.MultiKeyPollingIndex)
	// Lock ordering: do NOT hold channelSyncLock while calling
	// InvalidatePricingCache. GetPricing acquires updatePricingLock first and then
	// channelSyncLock.RLock (via loadPricingAdvancedCustomConfigs); acquiring
	// updatePricingLock while holding channelSyncLock would be an AB-BA deadlock.
	channelSyncLock.Unlock()
	InvalidatePricingCache()
}
