package model

import (
	"errors"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/billing_setting"
	"gorm.io/gorm"
)

const channelCostsMigratedKey = "migration.channel_model_costs_v1"

// Keep the original option for recovery. Neither it nor the completion
// marker is an editable setting, and neither participates in pricing.
func IsRetiredPricingOption(key string) bool {
	return key == billing_setting.PluginBillingExprOption || key == channelCostsMigratedKey
}

// MigrateLegacyPluginCosts runs once on upgrade, before requests are served.
// The marker and the new costs commit together so clearing an override or
// adding a new channel later never reactivates a retired price.
func MigrateLegacyPluginCosts(loadPlugins func() error) error {
	var options []Option
	if err := DB.Where(commonKeyCol+" IN ?", []string{billing_setting.PluginBillingExprOption, channelCostsMigratedKey}).Find(&options).Error; err != nil {
		return err
	}
	for _, option := range options {
		if option.Key == channelCostsMigratedKey {
			return nil
		}
	}
	if len(options) == 0 {
		return nil
	}
	if len(options) > 1 {
		return errors.New("multiple legacy plugin cost options")
	}
	var legacy map[string]string
	if err := common.UnmarshalJsonStr(options[0].Value, &legacy); err != nil {
		return err
	}
	if len(legacy) == 0 {
		return nil
	}
	// Database plugins must be registered before resolving aliases and
	// channel bindings. Never wait for a registry refresh under a DB lock.
	if err := loadPlugins(); err != nil {
		return err
	}
	models := make(map[string]bool)
	for key := range legacy {
		if _, model, ok := strings.Cut(key, "::"); ok {
			models[model] = true
		}
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		var original Option
		if err := lockForUpdate(tx).Where(commonKeyCol+" = ?", billing_setting.PluginBillingExprOption).Take(&original).Error; err != nil {
			return err
		}
		if original.Value != options[0].Value {
			return errors.New("legacy plugin costs changed during upgrade")
		}
		var marker Option
		if err := lockForUpdate(tx).Where(commonKeyCol+" = ?", channelCostsMigratedKey).Limit(1).Find(&marker).Error; err != nil || marker.Key != "" {
			return err
		}
		var channels []Channel
		err := tx.Select("id", "models", "model_mapping").Where("cost_discount IS NULL").
			FindInBatches(&channels, 100, func(_ *gorm.DB, _ int) error {
				for i := range channels {
					for _, name := range normalizeChannelModels(&channels[i]) {
						upstream, _, err := channels[i].ResolveUpstreamModelName(name)
						if err != nil || !models[name] && !models[upstream] {
							continue
						}
						if err := migrateChannelModelCost(tx, channels[i].Id, name, legacy); err != nil {
							return err
						}
					}
				}
				return nil
			}).Error
		if err != nil {
			return err
		}
		return tx.Create(&Option{Key: channelCostsMigratedKey, Value: "true"}).Error
	})
}

func migrateChannelModelCost(tx *gorm.DB, channelID int, name string, legacy map[string]string) error {
	// Use the same lock order as PatchChannelModelOverrides. Recheck the
	// channel after taking the lock, including its explicit zero discount.
	var channel Channel
	err := lockForUpdate(tx).Select("id", "type", "models", "setting", "model_mapping", "cost_discount").
		Where("id = ?", channelID).Limit(1).Find(&channel).Error
	if err != nil || channel.Id == 0 || channel.CostDiscount != nil {
		return err
	}
	var current ChannelModelOverride
	err = lockForUpdate(tx).Where("channel_id = ? AND model = ?", channelID, name).Limit(1).Find(&current).Error
	if err != nil || current.CostDiscount != nil || current.CostUnit != "" || current.CostPrice != nil || current.CostExpression != "" {
		return err
	}
	upstream, plugins, err := channel.costPlugins(name)
	if err != nil {
		common.SysError(common.LogText("cannot resolve legacy cost for channel %d model %s", channelID, name))
		return nil
	}
	// A gateway may choose different plugins per protocol. Only copy a
	// price when every possible provider previously used the same rule.
	var expression string
	for i, plugin := range plugins {
		key := plugin.Meta.Key + "::"
		candidate := strings.TrimSpace(legacy[key+name])
		if candidate == "" {
			candidate = strings.TrimSpace(legacy[key+upstream])
		}
		if i > 0 && candidate != expression {
			common.SysError(common.LogText("ambiguous legacy cost for channel %d model %s, configure the channel price", channelID, name))
			return nil
		}
		expression = candidate
	}
	if expression == "" {
		return nil
	}
	patch := ChannelModelOverridePatch{ChannelId: channelID, Model: name, CostUnit: CostTaskExpression, CostExpression: expression}
	if _, err := validateChannelModelOverridePatch(&channel, patch); err != nil {
		common.SysError(common.LogText("invalid legacy cost for channel %d model %s, configure the channel price", channelID, name))
		return nil
	}
	if current.ChannelId == 0 {
		return tx.Create(&ChannelModelOverride{ChannelId: channelID, Model: name, CostUnit: CostTaskExpression, CostExpression: expression}).Error
	}
	return tx.Model(&current).Updates(map[string]any{"cost_unit": CostTaskExpression, "cost_expression": expression}).Error
}
