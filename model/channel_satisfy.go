package model

import (
	"slices"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
)

// IsModelMissingForGroups checks configured abilities before availability,
// capacity and request filters. An uninitialized cache cannot prove absence.
func IsModelMissingForGroups(groups []string, modelName string) (bool, error) {
	if len(groups) == 0 || modelName == "" {
		return false, nil
	}
	names := []string{modelName}
	if normalized := ratio_setting.RoutingMatchModelName(modelName); normalized != "" && normalized != modelName {
		names = append(names, normalized)
	}
	if !common.MemoryCacheEnabled {
		var ability Ability
		result := DB.Select("channel_id").Where(map[string]any{"group": groups, "model": names}).Limit(1).Find(&ability)
		return result.Error == nil && result.RowsAffected == 0, result.Error
	}

	channelSyncLock.RLock()
	defer channelSyncLock.RUnlock()
	if group2model2channels == nil {
		return false, nil
	}
	for _, group := range groups {
		for _, name := range names {
			if _, exists := group2model2channels[group][name]; exists {
				return false, nil
			}
		}
	}
	return true, nil
}

func IsChannelEnabledForGroupModel(group string, modelName string, channelID int) bool {
	if group == "" || modelName == "" || channelID <= 0 || !IsGroupModelAllowed(group, modelName) {
		return false
	}
	if !common.MemoryCacheEnabled {
		return isChannelEnabledForGroupModelDB(group, modelName, channelID)
	}

	channelSyncLock.RLock()
	defer channelSyncLock.RUnlock()

	if group2model2channels == nil {
		return false
	}

	if isChannelIDInList(group2model2channels[group][modelName], channelID) {
		return true
	}
	normalized := ratio_setting.RoutingMatchModelName(modelName)
	if normalized != "" && normalized != modelName {
		return isChannelIDInList(group2model2channels[group][normalized], channelID)
	}
	return false
}

func IsChannelEnabledForAnyGroupModel(groups []string, modelName string, channelID int) bool {
	if len(groups) == 0 {
		return false
	}
	for _, g := range groups {
		if IsChannelEnabledForGroupModel(g, modelName, channelID) {
			return true
		}
	}
	return false
}

func isChannelEnabledForGroupModelDB(group string, modelName string, channelID int) bool {
	var count int64
	err := DB.Model(&Ability{}).
		Where(map[string]any{"group": group, "model": modelName, "channel_id": channelID, "enabled": true}).
		Count(&count).Error
	if err == nil && count > 0 {
		return true
	}
	normalized := ratio_setting.RoutingMatchModelName(modelName)
	if normalized == "" || normalized == modelName {
		return false
	}
	count = 0
	err = DB.Model(&Ability{}).
		Where(map[string]any{"group": group, "model": normalized, "channel_id": channelID, "enabled": true}).
		Count(&count).Error
	return err == nil && count > 0
}

func isChannelIDInList(list []cachedChannelRouting, channelID int) bool {
	return slices.ContainsFunc(list, func(routing cachedChannelRouting) bool { return routing.ChannelId == channelID })
}
