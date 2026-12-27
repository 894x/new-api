package model

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	hostdto "github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/relayparam"
	"github.com/QuantumNous/new-api/setting/ratio_setting"

	"github.com/samber/lo"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type Ability struct {
	Group     string  `json:"group" gorm:"type:varchar(64);primaryKey;autoIncrement:false"`
	Model     string  `json:"model" gorm:"type:varchar(255);primaryKey;autoIncrement:false"`
	ChannelId int     `json:"channel_id" gorm:"primaryKey;autoIncrement:false;index"`
	Enabled   bool    `json:"enabled"`
	Priority  *int64  `json:"priority" gorm:"bigint;default:0;index"`
	Weight    uint    `json:"weight" gorm:"default:0;index"`
	RPM       int64   `json:"rpm" gorm:"bigint"`
	TPM       int64   `json:"tpm" gorm:"bigint"`
	Tag       *string `json:"tag" gorm:"index"`
}

type AbilityWithChannel struct {
	Ability
	ChannelType int `json:"channel_type"`
}

func effectiveAbilityPriority(ability *Ability) int64 {
	if ability == nil || ability.Priority == nil {
		return 0
	}
	return *ability.Priority
}

func chooseChannelIdByWeight(abilities []Ability, randomInt func(int) int) int {
	if len(abilities) == 0 {
		return 0
	}
	weightSum := 0
	for _, ability := range abilities {
		effectiveWeight := int(ability.Weight) + 10
		if effectiveWeight <= 0 || weightSum > math.MaxInt-effectiveWeight {
			return abilities[0].ChannelId
		}
		weightSum += effectiveWeight
	}
	randomWeight := randomInt(weightSum)
	for _, ability := range abilities {
		randomWeight -= int(ability.Weight) + 10
		if randomWeight < 0 {
			return ability.ChannelId
		}
	}
	return abilities[len(abilities)-1].ChannelId
}

func GetAllEnableAbilityWithChannels() ([]AbilityWithChannel, error) {
	var abilities []AbilityWithChannel
	err := DB.Table("abilities").
		Select("abilities.*, channels.type as channel_type").
		Joins("left join channels on abilities.channel_id = channels.id").
		Where("abilities.enabled = ?", true).
		Scan(&abilities).Error
	abilities = slices.DeleteFunc(abilities, func(ability AbilityWithChannel) bool {
		return !IsGroupModelAllowed(ability.Group, ability.Model)
	})
	return abilities, err
}

func GetGroupEnabledModels(group string) []string {
	var models []string
	// Find distinct models
	DB.Model(&Ability{}).Where(map[string]any{"group": group, "enabled": true}).Distinct("model").Pluck("model", &models)
	return slices.DeleteFunc(models, func(name string) bool { return !IsGroupModelAllowed(group, name) })
}

func GetEnabledModels() []string {
	var models []string
	// Find distinct models
	DB.Table("abilities").Where("enabled = ?", true).Distinct("model").Pluck("model", &models)
	return models
}

func GetAllEnableAbilities() []Ability {
	var abilities []Ability
	DB.Find(&abilities, "enabled = ?", true)
	return abilities
}

func GetChannel(group string, model string, retry int, filters []hostdto.ChannelFilter) (*Channel, error) {
	return GetChannelWithSelectionFilters(group, model, retry, ChannelSelectionFilters{Constraints: filters})
}

// GetChannelWithFilter selects a DB-backed channel from the supplied allowed
// set. A nil set preserves the ordinary unconstrained selection behavior.
func GetChannelWithFilter(group string, model string, retry int, requestPath string, allowedChannelIds map[int]struct{}) (*Channel, error) {
	return GetChannelWithSelectionFilters(group, model, retry, ChannelSelectionFilters{
		RequestPath:       requestPath,
		AllowedChannelIds: allowedChannelIds,
	})
}

func GetChannelWithSelectionFilters(group string, model string, retry int, filters ChannelSelectionFilters) (*Channel, error) {
	abilities, err := listDBChannelCandidates(group, model, filters)
	if err != nil || len(abilities) == 0 {
		return nil, err
	}

	priorities := make([]int64, 0)
	seenPriorities := make(map[int64]struct{})
	for _, ability := range abilities {
		priority := effectiveAbilityPriority(&ability)
		if _, ok := seenPriorities[priority]; ok {
			continue
		}
		seenPriorities[priority] = struct{}{}
		priorities = append(priorities, priority)
	}
	sort.Slice(priorities, func(i, j int) bool { return priorities[i] > priorities[j] })
	if retry < 0 {
		retry = 0
	}
	if retry >= len(priorities) {
		retry = len(priorities) - 1
	}
	targetPriority := priorities[retry]
	targetAbilities := make([]Ability, 0, len(abilities))
	for _, ability := range abilities {
		if effectiveAbilityPriority(&ability) == targetPriority {
			targetAbilities = append(targetAbilities, ability)
		}
	}
	channel := Channel{Id: chooseChannelIdByWeight(targetAbilities, common.GetRandomInt)}
	err = DB.First(&channel, "id = ?", channel.Id).Error
	return &channel, err
}

func listDBChannelCandidates(group, model string, filters ChannelSelectionFilters) ([]Ability, error) {
	filters.prepareParameterChecker()
	if !IsGroupModelAllowed(group, model) {
		return nil, nil
	}
	var abilities []Ability
	allowedChannelIdSlice := make([]int, 0, len(filters.AllowedChannelIds))
	if filters.AllowedChannelIds != nil {
		if len(filters.AllowedChannelIds) == 0 {
			return nil, nil
		}
		for channelId := range filters.AllowedChannelIds {
			allowedChannelIdSlice = append(allowedChannelIdSlice, channelId)
		}
	}

	query := DB.Where(map[string]any{"group": group, "model": model, "enabled": true})
	if filters.AllowedChannelIds != nil {
		query = query.Where("channel_id IN ?", allowedChannelIdSlice)
	}
	err := query.Order("weight DESC").Find(&abilities).Error
	if err != nil {
		return nil, err
	}
	abilities, pathEligibleCount, parameterCandidateCount, firstParameterViolation, selectionErr := filterAbilitiesBySelectionFilters(abilities, filters, model)
	if len(abilities) == 0 {
		normalizedModel := ratio_setting.RoutingMatchModelName(model)
		if normalizedModel != "" && normalizedModel != model {
			query = DB.Where(map[string]any{"group": group, "model": normalizedModel, "enabled": true})
			if filters.AllowedChannelIds != nil {
				query = query.Where("channel_id IN ?", allowedChannelIdSlice)
			}
			err = query.Order("weight DESC").Find(&abilities).Error
			if err != nil {
				return nil, err
			}
			var normalizedPathEligibleCount int
			var normalizedParameterCandidateCount int
			var normalizedParameterViolation error
			var normalizedSelectionErr error
			abilities, normalizedPathEligibleCount, normalizedParameterCandidateCount, normalizedParameterViolation, normalizedSelectionErr = filterAbilitiesBySelectionFilters(abilities, filters, model)
			if selectionErr == nil {
				selectionErr = normalizedSelectionErr
			}
			pathEligibleCount += normalizedPathEligibleCount
			parameterCandidateCount += normalizedParameterCandidateCount
			if firstParameterViolation == nil {
				firstParameterViolation = normalizedParameterViolation
			}
		}
	}
	if len(abilities) == 0 && selectionErr != nil {
		return nil, selectionErr
	}
	if firstParameterViolation != nil && parameterCandidateCount > 0 && len(abilities) == 0 {
		return nil, newParameterCapabilityUnsupportedError(model, firstParameterViolation)
	}
	if len(abilities) == 0 {
		return nil, nil
	}

	return abilities, nil
}

// filterAbilitiesBySelectionFilters loads each candidate channel once, then
// applies request path and parameter constraints before
// priority and weight selection.
func filterAbilitiesBySelectionFilters(abilities []Ability, filters ChannelSelectionFilters, model string) ([]Ability, int, int, error, error) {
	filters.prepareParameterChecker()
	if filters.RoutingPoolChannels != nil {
		pooled := make([]Ability, 0, len(abilities))
		for _, ability := range abilities {
			entry, exists := filters.RoutingPoolChannels[ability.ChannelId]
			if !exists || !entry.Enabled {
				continue
			}
			ability.Priority, ability.Weight = common.GetPointer(entry.Priority), entry.Weight
			pooled = append(pooled, ability)
		}
		abilities = pooled
	}
	if len(filters.UserRoutingOverrides) > 0 {
		personalized := make([]Ability, 0, len(abilities))
		for _, ability := range abilities {
			override, member := filters.UserRoutingOverrides[ability.ChannelId]
			if !member || override.Disabled {
				continue
			}
			if override.Priority != nil {
				ability.Priority = common.GetPointer(*override.Priority)
			}
			if override.Weight != nil {
				ability.Weight = *override.Weight
			}
			personalized = append(personalized, ability)
		}
		abilities = personalized
	}
	if (filters.ParameterRelease == nil && len(filters.Constraints) == 0 && filters.RequestPath == "" && len(filters.RequestBody) == 0 && filters.RequestBodySize == nil) || len(abilities) == 0 {
		return abilities, len(abilities), len(abilities), nil, nil
	}

	channelIds := make([]int, 0, len(abilities))
	seen := make(map[int]struct{}, len(abilities))
	for _, ability := range abilities {
		if _, ok := seen[ability.ChannelId]; ok {
			continue
		}
		seen[ability.ChannelId] = struct{}{}
		channelIds = append(channelIds, ability.ChannelId)
	}
	var channels []*Channel
	if err := DB.Where("id IN ?", channelIds).Find(&channels).Error; err != nil {
		return nil, 0, 0, nil, fmt.Errorf("load channels for capability filtering: %w", err)
	}
	channelsByID := make(map[int]*Channel, len(channels))
	advancedConfigs := make(map[int]*dto.AdvancedCustomConfig)
	parameterConfigs := make(map[int]*dto.ParameterCapabilityConfig)
	for _, channel := range channels {
		channelsByID[channel.Id] = channel
		settings := channel.GetOtherSettings()
		if channel.Type == constant.ChannelTypeAdvancedCustom {
			advancedConfigs[channel.Id] = settings.AdvancedCustom
		}
		if settings.ParameterCapabilities != nil {
			parameterConfigs[channel.Id] = settings.ParameterCapabilities
		}
	}

	filtered := make([]Ability, 0, len(abilities))
	pathEligibleCount := 0
	parameterCandidateCount := 0
	var firstViolation error
	var firstConfigurationError error
	for _, ability := range abilities {
		advancedConfig, isAdvancedCustom := advancedConfigs[ability.ChannelId]
		if filters.RequestPath != "" && isAdvancedCustom && (advancedConfig == nil || !advancedConfig.SupportsPathForModel(filters.RequestPath, model)) {
			continue
		}
		if len(filters.Constraints) > 0 {
			if ok, _ := ChannelSatisfiesFilters(channelsByID[ability.ChannelId], model, filters.Constraints); !ok {
				continue
			}
		}
		pathEligibleCount++
		parameterCandidateCount++
		channel := channelsByID[ability.ChannelId]
		if channel == nil && filters.ParameterRelease == nil {
			filtered = append(filtered, ability)
			continue
		}
		supported, checkErr := filters.SupportsParameters(channel, parameterConfigs[ability.ChannelId], model)
		if checkErr != nil {
			var violation *relayparam.CapabilityViolationError
			if !errors.As(checkErr, &violation) {
				if firstConfigurationError == nil {
					firstConfigurationError = checkErr
				}
				continue
			}
			if firstViolation == nil {
				firstViolation = violation
			}
			continue
		}
		if supported {
			filtered = append(filtered, ability)
		}
	}
	return filtered, pathEligibleCount, parameterCandidateCount, firstViolation, firstConfigurationError
}

func (channel *Channel) AddAbilities(tx *gorm.DB) error {
	if err := ValidateChannelRoutingLimits(channel); err != nil {
		return err
	}
	useDB := DB
	if tx != nil {
		useDB = tx
	}
	overrides, err := getChannelModelOverrideMap(useDB, channel.Id)
	if err != nil {
		return err
	}
	models_ := normalizeChannelModels(channel)
	groups_ := strings.Split(channel.Group, ",")
	abilitySet := make(map[string]struct{})
	abilities := make([]Ability, 0, len(models_))
	for _, model := range models_ {
		routing := effectiveChannelModelRouting(channel, model, nil)
		if override, ok := overrides[model]; ok {
			routing = effectiveChannelModelRouting(channel, model, &override)
		}
		for _, group := range groups_ {
			key := group + "|" + model
			if _, exists := abilitySet[key]; exists {
				continue
			}
			abilitySet[key] = struct{}{}
			ability := Ability{
				Group:     group,
				Model:     model,
				ChannelId: channel.Id,
				Enabled:   channel.Status == common.ChannelStatusEnabled,
				Priority:  common.GetPointer(routing.EffectivePriority),
				Weight:    routing.EffectiveWeight,
				RPM:       routing.EffectiveRPM, TPM: routing.EffectiveTPM,
				Tag: channel.Tag,
			}
			abilities = append(abilities, ability)
		}
	}
	if len(abilities) == 0 {
		return nil
	}
	for _, chunk := range lo.Chunk(abilities, 50) {
		err := useDB.Clauses(clause.OnConflict{DoNothing: true}).Create(&chunk).Error
		if err != nil {
			return err
		}
	}
	return nil
}

func (channel *Channel) DeleteAbilities() error {
	return DB.Where("channel_id = ?", channel.Id).Delete(&Ability{}).Error
}

// UpdateAbilities updates abilities of this channel.
// Make sure the channel is completed before calling this function.
func (channel *Channel) UpdateAbilities(tx *gorm.DB) error {
	if err := ValidateChannelRoutingLimits(channel); err != nil {
		return err
	}
	isNewTx := false
	// 如果没有传入事务，创建新的事务
	if tx == nil {
		tx = DB.Begin()
		if tx.Error != nil {
			return tx.Error
		}
		isNewTx = true
		defer func() {
			if r := recover(); r != nil {
				tx.Rollback()
			}
		}()
	}

	// First delete all abilities of this channel
	err := tx.Where("channel_id = ?", channel.Id).Delete(&Ability{}).Error
	if err != nil {
		if isNewTx {
			tx.Rollback()
		}
		return err
	}
	if err := pruneChannelModelOverrides(tx, channel); err != nil {
		if isNewTx {
			tx.Rollback()
		}
		return err
	}

	// Then add new abilities
	overrides, err := getChannelModelOverrideMap(tx, channel.Id)
	if err != nil {
		if isNewTx {
			tx.Rollback()
		}
		return err
	}
	models_ := normalizeChannelModels(channel)
	groups_ := strings.Split(channel.Group, ",")
	abilitySet := make(map[string]struct{})
	abilities := make([]Ability, 0, len(models_))
	for _, model := range models_ {
		routing := effectiveChannelModelRouting(channel, model, nil)
		if override, ok := overrides[model]; ok {
			routing = effectiveChannelModelRouting(channel, model, &override)
		}
		for _, group := range groups_ {
			key := group + "|" + model
			if _, exists := abilitySet[key]; exists {
				continue
			}
			abilitySet[key] = struct{}{}
			ability := Ability{
				Group:     group,
				Model:     model,
				ChannelId: channel.Id,
				Enabled:   channel.Status == common.ChannelStatusEnabled,
				Priority:  common.GetPointer(routing.EffectivePriority),
				Weight:    routing.EffectiveWeight,
				RPM:       routing.EffectiveRPM, TPM: routing.EffectiveTPM,
				Tag: channel.Tag,
			}
			abilities = append(abilities, ability)
		}
	}

	if len(abilities) > 0 {
		for _, chunk := range lo.Chunk(abilities, 50) {
			err = tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&chunk).Error
			if err != nil {
				if isNewTx {
					tx.Rollback()
				}
				return err
			}
		}
	}

	// 如果是新创建的事务，需要提交
	if isNewTx {
		return tx.Commit().Error
	}

	return nil
}

func UpdateAbilityStatus(channelId int, status bool) error {
	return DB.Model(&Ability{}).Where("channel_id = ?", channelId).Select("enabled").Update("enabled", status).Error
}

var fixLock = sync.Mutex{}

func FixAbility() (int, int, error) {
	lock := fixLock.TryLock()
	if !lock {
		return 0, 0, common.NewMessage("A repair task is already running. Please try again later")
	}
	defer fixLock.Unlock()

	// truncate abilities table
	if common.UsingMainDatabase(common.DatabaseTypeSQLite) {
		err := DB.Exec("DELETE FROM abilities").Error
		if err != nil {
			common.SysLog(common.LogText("Delete abilities failed: %s", err.Error()))
			return 0, 0, err
		}
	} else {
		err := DB.Exec("TRUNCATE TABLE abilities").Error
		if err != nil {
			common.SysLog(common.LogText("Truncate abilities failed: %s", err.Error()))
			return 0, 0, err
		}
	}
	var channels []*Channel
	// Find all channels
	err := DB.Model(&Channel{}).Find(&channels).Error
	if err != nil {
		return 0, 0, err
	}
	if len(channels) == 0 {
		return 0, 0, nil
	}
	successCount := 0
	failCount := 0
	for _, chunk := range lo.Chunk(channels, 50) {
		ids := lo.Map(chunk, func(c *Channel, _ int) int { return c.Id })
		// Delete all abilities of this channel
		err = DB.Where("channel_id IN ?", ids).Delete(&Ability{}).Error
		if err != nil {
			common.SysLog(common.LogText("Delete abilities failed: %s", err.Error()))
			failCount += len(chunk)
			continue
		}
		// Then add new abilities
		for _, channel := range chunk {
			err = channel.AddAbilities(nil)
			if err != nil {
				common.SysLog(common.LogText("Add abilities for channel %d failed: %s", channel.Id, err.Error()))
				failCount++
			} else {
				successCount++
			}
		}
	}
	InitChannelCache()
	return successCount, failCount, nil
}
