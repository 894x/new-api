package model

import (
	"fmt"
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/channelcapacity"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"slices"
	"strings"
)

// Keep counters exactly representable by both Go integers and Redis Lua numbers.
const MaxChannelModelRateLimit int64 = channelcapacity.MaxLimit

// ListChannelSelectionCandidates applies the same eligibility rules as normal
// routing, before priority/weight selection. Capacity spillover uses this set.
func ListChannelSelectionCandidates(group, model string, filters ChannelSelectionFilters) ([]Ability, error) {
	if !common.MemoryCacheEnabled {
		return listDBChannelCandidates(group, model, filters)
	}
	channelSyncLock.RLock()
	defer channelSyncLock.RUnlock()
	routings, err := listCachedChannelCandidates(group, model, filters)
	if err != nil {
		return nil, err
	}
	result := make([]Ability, 0, len(routings))
	for _, route := range routings {
		if _, ok := channelsIDM[route.ChannelId]; !ok {
			return nil, fmt.Errorf("channel %d is missing", route.ChannelId)
		}
		result = append(result, Ability{ChannelId: route.ChannelId, Model: route.Model, Priority: common.GetPointer(route.Priority), Weight: route.Weight, RPM: route.RPM, TPM: route.TPM})
	}
	return result, nil
}

// ResolveChannelSelectionDiscounts uses the actual matched ability model, including
// normalized-model fallback. Bulk reads avoid a query for every candidate and
// observe discount edits without waiting for a process-local channel cache sync.
func ResolveChannelSelectionDiscounts(candidates []Ability) (map[int]*float64, error) {
	result := make(map[int]*float64, len(candidates))
	if len(candidates) == 0 {
		return result, nil
	}
	ids := make([]int, 0, len(candidates))
	models := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		ids = append(ids, candidate.ChannelId)
		if !slices.Contains(models, candidate.Model) {
			models = append(models, candidate.Model)
		}
	}
	var channels []Channel
	if err := DB.Select("id", "cost_discount").Where("id IN ?", ids).Find(&channels).Error; err != nil {
		return nil, err
	}
	for _, channel := range channels {
		result[channel.Id] = channel.CostDiscount
	}
	var overrides []ChannelModelOverride
	if err := DB.Select("channel_id", "model", "cost_discount", "cost_unit", "cost_price").Where("channel_id IN ? AND model IN ?", ids, models).Find(&overrides).Error; err != nil {
		return nil, err
	}
	byModel := make(map[string]map[int]*float64)
	for _, override := range overrides {
		if byModel[override.Model] == nil {
			byModel[override.Model] = make(map[int]*float64)
		}
		byModel[override.Model][override.ChannelId] = override.effectiveDiscount(result[override.ChannelId])
	}
	for _, candidate := range candidates {
		if discount, ok := byModel[candidate.Model][candidate.ChannelId]; ok {
			result[candidate.ChannelId] = discount
		}
	}
	return result, nil
}

// ResolveChannelModelRateLimits returns the selected ability's identity with
// its limits so aliases cannot create independent windows for the same rule.
func ResolveChannelModelRateLimits(channel *Channel, publicModel string) (string, int64, int64, error) {
	models := []string{publicModel}
	if normalized := ratio_setting.RoutingMatchModelName(publicModel); normalized != "" && normalized != publicModel {
		models = append(models, normalized)
	}
	if common.MemoryCacheEnabled {
		channelSyncLock.RLock()
		defer channelSyncLock.RUnlock()
		for _, name := range models {
			for _, group := range group2model2channels {
				for _, route := range group[name] {
					if route.ChannelId == channel.Id {
						return name, route.RPM, route.TPM, nil
					}
				}
			}
		}
	} else {
		var overrides []ChannelModelOverride
		if err := DB.Where("channel_id = ? AND model IN ?", channel.Id, models).Find(&overrides).Error; err != nil {
			return "", 0, 0, err
		}
		for _, name := range models {
			for _, override := range overrides {
				if override.Model == name {
					routing := effectiveChannelModelRouting(channel, name, &override)
					return name, routing.EffectiveRPM, routing.EffectiveTPM, nil
				}
			}
			if slices.Contains(strings.Split(channel.Models, ","), name) {
				return name, channel.GetRPM(), channel.GetTPM(), nil
			}
		}
	}
	identity := models[len(models)-1]
	if slices.Contains(strings.Split(channel.Models, ","), publicModel) {
		identity = publicModel
	}
	return identity, channel.GetRPM(), channel.GetTPM(), nil
}

func ValidateChannelModelRateLimit(limit *int64) error {
	if limit != nil && (*limit < 0 || *limit > MaxChannelModelRateLimit) {
		return fmt.Errorf("must be an integer between 0 and %d", MaxChannelModelRateLimit)
	}
	return nil
}

func ValidateChannelRoutingLimits(channel *Channel) error {
	if err := ValidateChannelGroups(channel.GetGroups()); err != nil {
		return err
	}
	if err := ValidateChannelCostDiscount(channel.CostDiscount); err != nil {
		return err
	}
	if err := ValidateChannelInvoiceVATRate(channel.InvoiceVATRate); err != nil {
		return err
	}
	if err := ValidateChannelWeight(channel.Weight); err != nil {
		return err
	}
	if err := ValidateChannelModelRateLimit(channel.RPM); err != nil {
		return fmt.Errorf("channel rpm: %w", err)
	}
	if err := ValidateChannelModelRateLimit(channel.TPM); err != nil {
		return fmt.Errorf("channel tpm: %w", err)
	}
	return nil
}

func (channel *Channel) GetRPM() int64 {
	if channel.RPM == nil {
		return 0
	}
	return *channel.RPM
}

func (channel *Channel) GetTPM() int64 {
	if channel.TPM == nil {
		return 0
	}
	return *channel.TPM
}
