package model

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/QuantumNous/new-api/common"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrInvalidChannelSettings = errors.New("invalid channel settings")

// ChannelModelOverride stores sparse routing overrides for one model on one
// channel. A nil field inherits the channel-level default; an all-nil record is
// deleted instead of being persisted.
type ChannelModelOverride struct {
	ChannelId      int      `json:"channel_id" gorm:"primaryKey;autoIncrement:false;index"`
	Model          string   `json:"model" gorm:"type:varchar(255);primaryKey;autoIncrement:false;index"`
	Priority       *int64   `json:"priority_override" gorm:"bigint"`
	Weight         *uint    `json:"weight_override"`
	RPM            *int64   `json:"rpm_override" gorm:"bigint"`
	TPM            *int64   `json:"tpm_override" gorm:"bigint"`
	CostExpression string   `json:"cost_expression_override,omitempty" gorm:"type:text"`
	CostDiscount   *float64 `json:"cost_discount_override"`
	CostUnit       string   `json:"cost_unit_override" gorm:"type:varchar(16)"`
	CostPrice      *float64 `json:"cost_price_override"`
}

type ChannelModelOverridePatch struct {
	ChannelId        int      `json:"channel_id"`
	Model            string   `json:"model"`
	Priority         *int64   `json:"priority_override"`
	Weight           *uint    `json:"weight_override"`
	RPM              *int64   `json:"rpm_override" gorm:"bigint"`
	TPM              *int64   `json:"tpm_override" gorm:"bigint"`
	PreserveRouting  bool     `json:"preserve_routing,omitempty"`
	KeepRPM          bool     `json:"-"`
	KeepTPM          bool     `json:"-"`
	CostDiscount     *float64 `json:"cost_discount_override"`
	CostExpression   string   `json:"cost_expression_override,omitempty"`
	CostUnit         string   `json:"cost_unit_override,omitempty"`
	CostPrice        *float64 `json:"cost_price_override,omitempty"`
	keepUnitPrice    bool
	KeepCostDiscount bool `json:"-"`
}

// Omitted capacity and cost fields preserve their existing overrides for older
// clients; explicit JSON null restores channel inheritance.
func (patch *ChannelModelOverridePatch) UnmarshalJSON(data []byte) error {
	type fields ChannelModelOverridePatch
	var decoded fields
	if err := common.Unmarshal(data, &decoded); err != nil {
		return err
	}
	var present map[string]json.RawMessage
	if err := common.Unmarshal(data, &present); err != nil {
		return err
	}
	*patch = ChannelModelOverridePatch(decoded)
	_, rpmPresent := present["rpm_override"]
	_, tpmPresent := present["tpm_override"]
	_, costDiscountPresent := present["cost_discount_override"]
	patch.KeepRPM, patch.KeepTPM = !rpmPresent, !tpmPresent
	_, unitPresent := present["cost_unit_override"]
	_, pricePresent := present["cost_price_override"]
	_, exprPresent := present["cost_expression_override"]
	// Older editors always send a null discount for rows they cannot price.
	patch.keepUnitPrice = !unitPresent && !pricePresent && !exprPresent && patch.CostDiscount == nil
	patch.KeepCostDiscount = !costDiscountPresent && patch.keepUnitPrice
	return nil
}

type ChannelModelRouting struct {
	ChannelId             int      `json:"channel_id"`
	ChannelName           string   `json:"channel_name"`
	ChannelType           int      `json:"channel_type"`
	ChannelStatus         int      `json:"channel_status"`
	Model                 string   `json:"model"`
	DefaultPriority       int64    `json:"default_priority"`
	DefaultWeight         uint     `json:"default_weight"`
	PriorityOverride      *int64   `json:"priority_override"`
	WeightOverride        *uint    `json:"weight_override"`
	EffectivePriority     int64    `json:"effective_priority"`
	EffectiveWeight       uint     `json:"effective_weight"`
	DefaultRPM            int64    `json:"default_rpm"`
	DefaultTPM            int64    `json:"default_tpm"`
	RPMOverride           *int64   `json:"rpm_override"`
	TPMOverride           *int64   `json:"tpm_override"`
	EffectiveRPM          int64    `json:"effective_rpm"`
	EffectiveTPM          int64    `json:"effective_tpm"`
	DefaultCostDiscount   *float64 `json:"default_cost_discount"`
	CostDiscountOverride  *float64 `json:"cost_discount_override"`
	CostExpression        string   `json:"cost_expression_override,omitempty"`
	CostUnit              string   `json:"cost_unit_override,omitempty"`
	CostPrice             *float64 `json:"cost_price_override,omitempty"`
	EffectiveCostDiscount *float64 `json:"effective_cost_discount"`
	CostDiscountSource    string   `json:"cost_discount_source"`
}

// ValidateChannelCostDiscount validates optional upstream cost metadata, not customer pricing.
// nil means unknown/inherited; explicit zero means a known zero-cost upstream.
func ValidateChannelCostDiscount(discount *float64) error {
	if discount != nil && (math.IsNaN(*discount) || math.IsInf(*discount, 0) || *discount < 0 || *discount > 1) {
		return fmt.Errorf("cost discount must be a finite number between 0 and 1")
	}
	return nil
}

const (
	CostPerSecond  = "per_second"
	CostPerRequest = "per_request"
	CostPerImage   = "per_image"
)

func validateChannelCost(unit string, price, discount *float64) error {
	if unit == "" && price == nil {
		return ValidateChannelCostDiscount(discount)
	}
	if unit != CostPerSecond && unit != CostPerRequest && unit != CostPerImage {
		return errors.New("invalid upstream cost unit")
	}
	if discount != nil || price == nil || *price < 0 || math.IsNaN(*price) || math.IsInf(*price, 0) || *price > math.MaxFloat64/relaycommon.MaxTaskDurationSeconds {
		return errors.New("unit pricing requires a finite non-negative USD price without a discount")
	}
	return nil
}

// A unit price is not comparable to a discount, even when the channel has a default.
func (o ChannelModelOverride) effectiveDiscount(fallback *float64) *float64 {
	if o.CostUnit != "" || o.CostPrice != nil {
		return nil
	}
	if o.CostDiscount != nil {
		return o.CostDiscount
	}
	return fallback
}

func normalizeChannelModels(channel *Channel) []string {
	if channel == nil || channel.Models == "" {
		return nil
	}
	seen := make(map[string]struct{})
	models := make([]string, 0)
	for _, modelName := range strings.Split(channel.Models, ",") {
		modelName = strings.TrimSpace(modelName)
		if modelName == "" {
			continue
		}
		if _, ok := seen[modelName]; ok {
			continue
		}
		seen[modelName] = struct{}{}
		models = append(models, modelName)
	}
	return models
}

func channelDefaultWeight(channel *Channel) uint {
	if channel == nil || channel.Weight == nil {
		return 0
	}
	return *channel.Weight
}

func getChannelModelOverrideMap(tx *gorm.DB, channelId int) (map[string]ChannelModelOverride, error) {
	var overrides []ChannelModelOverride
	if err := tx.Where("channel_id = ?", channelId).Find(&overrides).Error; err != nil {
		return nil, err
	}
	result := make(map[string]ChannelModelOverride, len(overrides))
	for _, override := range overrides {
		result[override.Model] = override
	}
	return result, nil
}

func effectiveChannelModelRouting(channel *Channel, modelName string, override *ChannelModelOverride) ChannelModelRouting {
	defaultPriority := channel.GetPriority()
	defaultWeight := channelDefaultWeight(channel)
	effectivePriority := defaultPriority
	effectiveWeight := defaultWeight
	var priorityOverride *int64
	defaultRPM, defaultTPM := channel.GetRPM(), channel.GetTPM()
	rpm, tpm := defaultRPM, defaultTPM
	var rpmOverride, tpmOverride *int64
	var weightOverride *uint
	costDiscount := channel.CostDiscount
	costDiscountSource := "unknown"
	if costDiscount != nil {
		costDiscountSource = "channel"
	}
	if override == nil {
		override = &ChannelModelOverride{}
	} else {
		costDiscount = override.effectiveDiscount(channel.CostDiscount)
		if override.CostDiscount != nil || override.CostUnit != "" {
			costDiscountSource = "model"
		}
		rpmOverride, tpmOverride = override.RPM, override.TPM
		if override.RPM != nil {
			rpm = *override.RPM
		}
		if override.TPM != nil {
			tpm = *override.TPM
		}
		priorityOverride = override.Priority
		weightOverride = override.Weight
		if override.Priority != nil {
			effectivePriority = *override.Priority
		}
		if override.Weight != nil {
			effectiveWeight = *override.Weight
		}
	}
	return ChannelModelRouting{
		DefaultCostDiscount:   channel.CostDiscount,
		CostDiscountOverride:  override.CostDiscount,
		CostExpression:        override.CostExpression,
		CostUnit:              override.CostUnit,
		CostPrice:             override.CostPrice,
		EffectiveCostDiscount: costDiscount,
		CostDiscountSource:    costDiscountSource,
		DefaultRPM:            defaultRPM, DefaultTPM: defaultTPM,
		RPMOverride: rpmOverride, TPMOverride: tpmOverride,
		EffectiveRPM: rpm, EffectiveTPM: tpm,
		ChannelId:         channel.Id,
		ChannelName:       channel.Name,
		ChannelType:       channel.Type,
		ChannelStatus:     channel.Status,
		Model:             modelName,
		DefaultPriority:   defaultPriority,
		DefaultWeight:     defaultWeight,
		PriorityOverride:  priorityOverride,
		WeightOverride:    weightOverride,
		EffectivePriority: effectivePriority,
		EffectiveWeight:   effectiveWeight,
	}
}

func ListChannelModelRoutings(channelId int) ([]ChannelModelRouting, error) {
	channel, err := GetChannelById(channelId, false)
	if err != nil {
		return nil, err
	}
	overrides, err := getChannelModelOverrideMap(DB, channelId)
	if err != nil {
		return nil, err
	}
	models := normalizeChannelModels(channel)
	routings := make([]ChannelModelRouting, 0, len(models))
	for _, modelName := range models {
		override := overrides[modelName]
		routings = append(routings, effectiveChannelModelRouting(channel, modelName, &override))
	}
	return routings, nil
}

func ListModelChannelRoutings(modelName string) ([]ChannelModelRouting, error) {
	modelName = strings.TrimSpace(modelName)
	if modelName == "" {
		return nil, fmt.Errorf("model cannot be empty")
	}
	var channelIds []int
	if err := DB.Model(&Ability{}).
		Where("model = ?", modelName).
		Distinct("channel_id").
		Pluck("channel_id", &channelIds).Error; err != nil {
		return nil, err
	}
	if len(channelIds) == 0 {
		return []ChannelModelRouting{}, nil
	}
	var channels []*Channel
	if err := DB.Where("id IN ?", channelIds).Find(&channels).Error; err != nil {
		return nil, err
	}
	var overrides []ChannelModelOverride
	if err := DB.Where("channel_id IN ? AND model = ?", channelIds, modelName).Find(&overrides).Error; err != nil {
		return nil, err
	}
	overrideByChannel := make(map[int]ChannelModelOverride, len(overrides))
	for _, override := range overrides {
		overrideByChannel[override.ChannelId] = override
	}
	routings := make([]ChannelModelRouting, 0, len(channels))
	for _, channel := range channels {
		override := overrideByChannel[channel.Id]
		routings = append(routings, effectiveChannelModelRouting(channel, modelName, &override))
	}
	sort.Slice(routings, func(i, j int) bool {
		if routings[i].EffectivePriority != routings[j].EffectivePriority {
			return routings[i].EffectivePriority > routings[j].EffectivePriority
		}
		return routings[i].ChannelId < routings[j].ChannelId
	})
	return routings, nil
}

func validateChannelModelOverridePatch(channel *Channel, patch ChannelModelOverridePatch) (ChannelModelOverride, error) {
	if err := ValidateChannelRoutingLimits(channel); err != nil {
		return ChannelModelOverride{}, err
	}
	patch.Model = strings.TrimSpace(patch.Model)
	if patch.Model == "" {
		return ChannelModelOverride{}, fmt.Errorf("model cannot be empty")
	}
	if len(patch.Model) > 255 {
		return ChannelModelOverride{}, fmt.Errorf("model name exceeds 255 bytes")
	}
	supported := false
	for _, modelName := range normalizeChannelModels(channel) {
		if modelName == patch.Model {
			supported = true
			break
		}
	}
	if !supported {
		return ChannelModelOverride{}, fmt.Errorf("channel %d does not support model %s", channel.Id, patch.Model)
	}
	if patch.Weight != nil && *patch.Weight > MaxChannelWeight {
		return ChannelModelOverride{}, fmt.Errorf("weight override exceeds %d", MaxChannelWeight)
	}
	if err := ValidateChannelModelRateLimit(patch.RPM); err != nil {
		return ChannelModelOverride{}, fmt.Errorf("rpm override: %w", err)
	}
	if err := ValidateChannelModelRateLimit(patch.TPM); err != nil {
		return ChannelModelOverride{}, fmt.Errorf("tpm override: %w", err)
	}
	patch.CostExpression = strings.TrimSpace(patch.CostExpression)
	if patch.CostUnit == CostTaskExpression || patch.CostUnit == CostRelayExpression || patch.CostExpression != "" {
		if patch.CostPrice != nil || patch.CostDiscount != nil || patch.CostExpression == "" {
			return ChannelModelOverride{}, errors.New("provide only the upstream cost expression")
		}
		if !patch.keepUnitPrice && !patch.KeepCostDiscount {
			if err := channel.validateCostExpression(patch); err != nil {
				return ChannelModelOverride{}, err
			}
		}
	} else if err := validateChannelCost(patch.CostUnit, patch.CostPrice, patch.CostDiscount); err != nil {
		return ChannelModelOverride{}, err
	}
	return ChannelModelOverride{
		CostExpression: patch.CostExpression,
		CostDiscount:   patch.CostDiscount,
		CostUnit:       patch.CostUnit,
		CostPrice:      patch.CostPrice,
		RPM:            patch.RPM, TPM: patch.TPM,
		ChannelId: channel.Id,
		Model:     patch.Model,
		Priority:  patch.Priority,
		Weight:    patch.Weight,
	}, nil
}

// PatchChannelModelOverrides atomically applies final sparse override states.
// Pairs not included in patches remain unchanged. A patch with all override
// fields nil clears the pair and restores channel-level inheritance.
func PatchChannelModelOverrides(patches []ChannelModelOverridePatch) error {
	if len(patches) == 0 {
		return nil
	}
	channelIds := make([]int, 0, len(patches))
	seenChannels := make(map[int]struct{})
	seenPairs := make(map[string]struct{}, len(patches))
	for _, patch := range patches {
		if patch.ChannelId <= 0 {
			return fmt.Errorf("channel id must be positive")
		}
		pairKey := fmt.Sprintf("%d\x00%s", patch.ChannelId, strings.TrimSpace(patch.Model))
		if _, ok := seenPairs[pairKey]; ok {
			return fmt.Errorf("duplicate channel-model override: %d/%s", patch.ChannelId, strings.TrimSpace(patch.Model))
		}
		seenPairs[pairKey] = struct{}{}
		if _, ok := seenChannels[patch.ChannelId]; ok {
			continue
		}
		seenChannels[patch.ChannelId] = struct{}{}
		channelIds = append(channelIds, patch.ChannelId)
	}

	sort.Ints(channelIds)
	tx := DB.Begin()
	if tx.Error != nil {
		return tx.Error
	}
	var channels []*Channel
	if err := lockForUpdate(tx).Where("id IN ?", channelIds).Order("id").Find(&channels).Error; err != nil {
		tx.Rollback()
		return err
	}
	if len(channels) != len(channelIds) {
		tx.Rollback()
		return fmt.Errorf("one or more channels do not exist")
	}
	channelById := make(map[int]*Channel, len(channels))
	for _, channel := range channels {
		channelById[channel.Id] = channel
	}
	routingChanges := make(map[int]bool)
	validated := make([]ChannelModelOverride, 0, len(patches))
	for _, patch := range patches {
		if !patch.PreserveRouting {
			routingChanges[patch.ChannelId] = true
		}
		if patch.PreserveRouting || patch.KeepRPM || patch.KeepTPM || patch.KeepCostDiscount || patch.keepUnitPrice {
			var previous ChannelModelOverride
			err := tx.Where("channel_id = ? AND model = ?", patch.ChannelId, strings.TrimSpace(patch.Model)).Take(&previous).Error
			if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
				tx.Rollback()
				return err
			}
			if patch.PreserveRouting {
				patch.Priority, patch.Weight = previous.Priority, previous.Weight
				patch.RPM, patch.TPM = previous.RPM, previous.TPM
			}
			if patch.KeepRPM {
				patch.RPM = previous.RPM
			}
			if patch.KeepTPM {
				patch.TPM = previous.TPM
			}
			if patch.keepUnitPrice || patch.KeepCostDiscount {
				patch.CostUnit, patch.CostPrice = previous.CostUnit, previous.CostPrice
				patch.CostExpression = previous.CostExpression
			}
			if patch.KeepCostDiscount {
				patch.CostDiscount = previous.CostDiscount
			}
		}
		override, err := validateChannelModelOverridePatch(channelById[patch.ChannelId], patch)
		if err != nil {
			tx.Rollback()
			return err
		}
		validated = append(validated, override)
	}

	for _, override := range validated {
		if override.Priority == nil && override.Weight == nil && override.RPM == nil && override.TPM == nil && override.CostDiscount == nil && override.CostPrice == nil && override.CostExpression == "" {
			if err := tx.Where("channel_id = ? AND model = ?", override.ChannelId, override.Model).
				Delete(&ChannelModelOverride{}).Error; err != nil {
				tx.Rollback()
				return err
			}
			continue
		}
		if err := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "channel_id"}, {Name: "model"}},
			DoUpdates: clause.AssignmentColumns([]string{"priority", "weight", "rpm", "tpm", "cost_discount", "cost_unit", "cost_price", "cost_expression"}),
		}).Create(&override).Error; err != nil {
			tx.Rollback()
			return err
		}
	}
	for _, channel := range channels {
		if !routingChanges[channel.Id] {
			continue
		}
		if err := channel.UpdateAbilities(tx); err != nil {
			tx.Rollback()
			return err
		}
	}
	return tx.Commit().Error
}

func pruneChannelModelOverrides(tx *gorm.DB, channel *Channel) error {
	models := normalizeChannelModels(channel)
	query := tx.Where("channel_id = ?", channel.Id)
	if len(models) > 0 {
		query = query.Where("model NOT IN ?", models)
	}
	return query.Delete(&ChannelModelOverride{}).Error
}

func CloneChannelWithModelOverrides(sourceChannelId int, suffix string, resetBalance bool) (*Channel, error) {
	tx := DB.Begin()
	if tx.Error != nil {
		return nil, tx.Error
	}
	var sourceChannel Channel
	if err := lockForUpdate(tx).First(&sourceChannel, sourceChannelId).Error; err != nil {
		tx.Rollback()
		return nil, err
	}
	if err := ValidateChannelRoutingLimits(&sourceChannel); err != nil {
		tx.Rollback()
		return nil, err
	}

	clone := sourceChannel
	clone.Id = 0
	clone.CreatedTime = common.GetTimestamp()
	clone.Name = sourceChannel.Name + suffix
	clone.TestTime = 0
	clone.ResponseTime = 0
	clone.Keys = nil
	if resetBalance {
		clone.Balance = 0
		clone.UsedQuota = 0
	}
	if err := clone.ValidateSettings(); err != nil {
		tx.Rollback()
		return nil, fmt.Errorf("%w: %v", ErrInvalidChannelSettings, err)
	}
	var sourceOverrides []ChannelModelOverride
	if err := tx.Where("channel_id = ?", sourceChannelId).Find(&sourceOverrides).Error; err != nil {
		tx.Rollback()
		return nil, err
	}
	if err := tx.Create(&clone).Error; err != nil {
		tx.Rollback()
		return nil, err
	}
	for i := range sourceOverrides {
		sourceOverrides[i].ChannelId = clone.Id
	}
	if len(sourceOverrides) > 0 {
		if err := tx.Create(&sourceOverrides).Error; err != nil {
			tx.Rollback()
			return nil, err
		}
	}
	if err := clone.AddAbilities(tx); err != nil {
		tx.Rollback()
		return nil, err
	}
	if err := tx.Commit().Error; err != nil {
		return nil, err
	}
	return &clone, nil
}
