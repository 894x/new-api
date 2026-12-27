package model

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/setting/billing_setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// PricingValues is one model's configuration, keyed by the existing option
// names. A missing key inherits the engine's default; an explicit zero is free.
type PricingValues map[string]any

type ModelPricingChange struct {
	ModelName       string        `json:"model_name"`
	ExpectedVersion string        `json:"expected_version"`
	Pricing         PricingValues `json:"pricing"`
	Reset           bool          `json:"reset,omitempty"`
}

type ModelPricingEntry struct {
	ModelPricingDescription
	UsageExamples []jsplugin.UsageExample              `json:"usage_examples,omitempty"`
	ModelName     string                               `json:"model_name"`
	Version       string                               `json:"version"`
	Configured    PricingValues                        `json:"configured"`
	UsageSchema   map[string]jsplugin.UsageFieldSchema `json:"usage_schema,omitempty"`
}

type ModelPricingSnapshot struct {
	Entries      []ModelPricingEntry `json:"entries"`
	Options      map[string]string   `json:"options"`
	EmptyVersion string              `json:"empty_version"`
}

var ErrModelPricingConflict = errors.New("model pricing changed; reload before saving")

// Lock order is stable across instances. Creating missing option rows inside
// the transaction also serializes the first write to an unconfigured database.
var modelPricingOptionKeys = []string{
	"AudioCompletionRatio", "AudioRatio", "CacheRatio", "CompletionRatio",
	"CreateCacheRatio", "ImageRatio", "ModelPrice", "ModelRatio",
	"billing_setting.billing_expr", "billing_setting.billing_mode",
}

var modelPricingMutationMu sync.Mutex

func IsModelPricingOption(key string) bool {
	return slices.Contains(modelPricingOptionKeys, key)
}

func ModelPricingVersion(values PricingValues) string {
	encoded, _ := common.Marshal(values)
	return fmt.Sprintf("%x", sha256.Sum256(encoded))
}

func defaultPricingMaps() map[string]map[string]any {
	result := make(map[string]map[string]any, len(modelPricingOptionKeys))
	for _, key := range modelPricingOptionKeys {
		result[key] = make(map[string]any)
	}
	for key, values := range ratio_setting.GetDefaultPricingMaps() {
		for name, value := range values {
			result[key][name] = value
		}
	}
	return result
}

func readModelPricingMaps(db *gorm.DB) (map[string]map[string]any, map[string]bool, []string, error) {
	var rows []Option
	if err := db.Where(commonKeyCol+" IN ?", modelPricingOptionKeys).Find(&rows).Error; err != nil {
		return nil, nil, nil, err
	}
	values := defaultPricingMaps()
	existing := make(map[string]bool)
	counts := make(map[string]int)
	for _, row := range rows {
		var entries map[string]any
		if err := common.UnmarshalJsonStr(row.Value, &entries); err != nil {
			return nil, nil, nil, fmt.Errorf("%s: %w", row.Key, err)
		}
		if entries == nil {
			return nil, nil, nil, fmt.Errorf("%s must be a JSON object", row.Key)
		}
		values[row.Key] = entries
		existing[row.Key] = true
		counts[row.Key]++
	}
	var duplicated []string
	for _, key := range modelPricingOptionKeys {
		if counts[key] > 1 {
			duplicated = append(duplicated, key)
		}
	}
	return values, existing, duplicated, nil
}

func modelPricingValues(values map[string]map[string]any, name string) PricingValues {
	result := make(PricingValues)
	for _, key := range modelPricingOptionKeys {
		if value, exists := values[key][name]; exists {
			result[key] = value
		}
	}
	return result
}

// replaceModelPricing writes one complete model draft into the option maps.
func replaceModelPricing(values map[string]map[string]any, name string, draft PricingValues) {
	for _, key := range modelPricingOptionKeys {
		delete(values[key], name)
		if value, exists := draft[key]; exists {
			values[key][name] = value
		}
	}
}

func effectiveModelPricing(values map[string]map[string]any, name string) PricingValues {
	result := modelPricingValues(values, name)
	// Legacy wildcard aliases are resolved by the same normalization as relay.
	alias := ratio_setting.FormatMatchingModelName(name)
	for _, key := range []string{"ModelPrice", "ModelRatio", "CompletionRatio", "AudioRatio", "AudioCompletionRatio"} {
		delete(result, key)
		if value, exists := values[key][alias]; exists {
			result[key] = value
		}
	}
	mode, _ := result["billing_setting.billing_mode"].(string)
	if mode == "" {
		_, hasPrice := result["ModelPrice"]
		_, hasRatio := result["ModelRatio"]
		if _, builtin := billing_setting.GetBuiltinBillingExpr(name); builtin && !hasPrice && !hasRatio {
			mode = "tiered_expr"
		}
	}
	if mode == "tiered_expr" {
		result["billing_setting.billing_mode"] = mode
		if _, exists := result["billing_setting.billing_expr"]; !exists {
			if expression, ok := billing_setting.GetBuiltinBillingExpr(name); ok {
				result["billing_setting.billing_expr"] = expression
			}
		}
		return result
	}
	if _, exists := result["ModelPrice"]; exists {
		return result
	}
	if _, exists := result["ModelRatio"]; !exists && operation_setting.SelfUseModeEnabled {
		result["ModelRatio"] = float64(37.5)
	}
	// Completion ratios include engine-enforced model defaults. Expose their
	// effective value without persisting them into the editable configuration.
	var configuredCompletion *float64
	if ratio, exists := result["CompletionRatio"].(float64); exists {
		configuredCompletion = &ratio
	}
	result["CompletionRatio"] = ratio_setting.ResolveCompletionRatio(name, configuredCompletion).Ratio
	for key, fallback := range map[string]float64{
		"CacheRatio":       ratio_setting.DefaultCacheRatio,
		"CreateCacheRatio": ratio_setting.DefaultCreateCacheRatio,
		"ImageRatio":       ratio_setting.DefaultImageRatio,
	} {
		if _, exists := result[key]; !exists {
			result[key] = fallback
		}
	}
	return result
}

// PreviewModelPricing resolves a complete editable draft using the same defaults
// as the saved-price display and conversion. It has no write side effects.
func PreviewModelPricing(name string, draft PricingValues) (PricingValues, error) {
	if draft == nil {
		return nil, errors.New("pricing draft is required")
	}
	values, _, _, err := readModelPricingMaps(DB)
	if err != nil {
		return nil, err
	}
	if err := validateModelPricing(name, draft, modelPricingValues(values, name)); err != nil {
		return nil, err
	}
	replaceModelPricing(values, name, draft)
	return effectiveModelPricing(values, name), nil
}

// ModelRetailUsage returns the usage metadata for the public expression.
// It is independent of all procurement rates.
// An alias can borrow usage metadata, never the mapped model's price.
func ModelRetailUsage(generation *jsplugin.RoutingGeneration, name, expression string) (map[string]jsplugin.UsageFieldSchema, []jsplugin.UsageExample) {
	plugins := generation.PluginsByModel(name)
	if len(plugins) == 0 {
		target, ok := ResolveTaskModelAlias(generation, name)
		if !ok {
			return nil, nil
		}
		plugin, ok := generation.Get(target.PluginKey)
		if !ok {
			return nil, nil
		}
		return plugin.Meta.UsageForModel(target.Declared)
	}
	for _, plugin := range plugins {
		schema, examples := plugin.Meta.UsageForModel(name)
		if expression == "" || billing_setting.TaskExprCompatible(expression, schema) {
			return schema, examples
		}
	}
	return plugins[0].Meta.UsageForModel(name)
}

// CustomerPriceSchema uses the public model's categories. Only categorical fields
// participate in tier selection. Numeric fields describe measured quantities.
func CustomerPriceSchema(name string) map[string]jsplugin.UsageFieldSchema {
	// Built-in public image tiers stay editable when a task plugin serving
	// the same model exposes a different procurement schema.
	fields := make(map[string]jsplugin.UsageFieldSchema)
	switch name {
	case "dall-e-2":
		fields["size"] = jsplugin.UsageFieldSchema{Enum: []string{"256x256", "512x512", "1024x1024"}}
	case "dall-e-3":
		fields["size"] = jsplugin.UsageFieldSchema{Enum: []string{"1024x1024", "1024x1792", "1792x1024"}}
		fields["quality"] = jsplugin.UsageFieldSchema{Enum: []string{"standard", "hd"}}
	case "gpt-image-1", "gpt-image-1-mini", "gpt-image-1.5":
		fields["size"] = jsplugin.UsageFieldSchema{Enum: []string{"auto", "1024x1024", "1024x1536", "1536x1024"}}
		fields["quality"] = jsplugin.UsageFieldSchema{Enum: []string{"auto", "low", "medium", "high"}}
	}
	if len(fields) != 0 {
		return fields
	}
	expression, _ := billing_setting.GetBillingExpr(name)
	schema, _ := ModelRetailUsage(jsplugin.DefaultRegistry.Generation(), name, expression)
	for key, field := range schema {
		if field.Type == "boolean" {
			field.Enum = []string{"false", "true"}
		}
		if len(field.Enum) > 0 {
			fields[key] = field
		}
	}
	return fields
}

// Keep stored tiers editable when a plugin has been disabled. New combinations
// must match every public categorical field so they cannot overlap.
func needsPriceTierValidation(tiers, previous []ratio_setting.CustomerPriceTier) bool {
	return len(tiers) != 0 && !slices.EqualFunc(tiers, previous, func(a, b ratio_setting.CustomerPriceTier) bool {
		return maps.Equal(a.When, b.When) && a.Price != nil && b.Price != nil && *a.Price == *b.Price
	})
}

func validatePriceConditions(tiers []ratio_setting.CustomerPriceTier, schema map[string]jsplugin.UsageFieldSchema, resolution string) error {
	for _, tier := range tiers {
		if len(tier.When) != len(schema) {
			return errors.New("Invalid pricing conditions for the selected model")
		}
		for key, value := range tier.When {
			if !slices.Contains(schema[key].Enum, value) || (key == "resolution" && resolution != "" && !strings.EqualFold(resolution, value)) {
				return errors.New("Invalid pricing conditions for the selected model")
			}
		}
	}
	return nil
}

func ValidateCustomerPriceTiers(prices, previous ratio_setting.CustomerGroupPrices) error {
	for group, models := range prices {
		for name, price := range models {
			if !needsPriceTierValidation(price.Tiers, previous[group][name].Tiers) {
				continue
			}
			if err := validatePriceConditions(price.Tiers, CustomerPriceSchema(name), ""); err != nil {
				return err
			}
		}
	}
	return nil
}

func GetModelPricingSnapshot(names []string) (*ModelPricingSnapshot, error) {
	values, _, _, err := readModelPricingMaps(DB)
	if err != nil {
		return nil, err
	}
	if len(names) == 0 {
		nameSet := make(map[string]bool)
		for _, entries := range values {
			for name := range entries {
				nameSet[name] = true
			}
		}
		for name := range billing_setting.GetBuiltinBillingExprCopy() {
			nameSet[name] = true
		}
		for name := range nameSet {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	result := &ModelPricingSnapshot{Entries: make([]ModelPricingEntry, 0, len(names)), Options: make(map[string]string), EmptyVersion: ModelPricingVersion(PricingValues{})}
	generation := jsplugin.DefaultRegistry.Generation()
	for _, name := range names {
		configured := modelPricingValues(values, name)
		entry := ModelPricingEntry{ModelName: name, Version: ModelPricingVersion(configured), Configured: configured,
			ModelPricingDescription: ModelPricingDescription{Effective: effectiveModelPricing(values, name)}}
		entry.CacheWriteMode = ResolveCacheWriteMode(name, configured)
		entry.BillingDetails = ResolveLegacyBillingDetails(name, entry.Effective, configured)
		expression, _ := entry.Effective["billing_setting.billing_expr"].(string)
		entry.UsageSchema, entry.UsageExamples = ModelRetailUsage(generation, name, expression)
		result.Entries = append(result.Entries, entry)
	}
	// Preserve the existing settings editor's full-map interface. Built-in
	// expressions are display defaults only; per-model writes do not persist them.
	for name, expression := range billing_setting.GetBuiltinBillingExprCopy() {
		effective := effectiveModelPricing(values, name)
		if effective["billing_setting.billing_mode"] != "tiered_expr" {
			continue
		}
		if _, ok := values["billing_setting.billing_mode"][name]; !ok {
			values["billing_setting.billing_mode"][name] = "tiered_expr"
		}
		if _, ok := values["billing_setting.billing_expr"][name]; !ok {
			values["billing_setting.billing_expr"][name] = expression
		}
	}
	for key, entries := range values {
		encoded, err := common.Marshal(entries)
		if err != nil {
			return nil, err
		}
		result.Options[key] = string(encoded)
	}
	return result, nil
}

// Reasons a plugin provider cannot charge a task model with the saved prices.
const (
	ModelPricingIssueUnconfigured = "unconfigured"
	ModelPricingIssueIncompatible = "incompatible"
	ModelPricingIssueStale        = "stale"
)

type ModelPricingIssue struct {
	ModelName  string `json:"model_name"`
	PluginKey  string `json:"plugin_key"`
	PluginName string `json:"plugin_name"`
	Reason     string `json:"reason"`
}

// GetModelPricingIssues checks the public model price against each serving
// plugin. A channel cost is never a substitute for a customer price.
func GetModelPricingIssues(pluginKey string) ([]ModelPricingIssue, error) {
	generation := jsplugin.DefaultRegistry.Generation()
	names := make(map[string]bool)
	for _, plugin := range generation.Plugins() {
		if pluginKey == "" || plugin.Meta.Key == pluginKey {
			for _, name := range plugin.Meta.Models {
				names[name] = true
			}
		}
	}
	issues := make([]ModelPricingIssue, 0)
	if len(names) > 0 {
		snapshot, err := GetModelPricingSnapshot(slices.Sorted(maps.Keys(names)))
		if err != nil {
			return nil, err
		}
		for _, entry := range snapshot.Entries {
			tiered := entry.Effective["billing_setting.billing_mode"] == billing_setting.BillingModeTieredExpr
			_, perCall := entry.Effective["ModelPrice"]
			_, ratio := entry.Effective["ModelRatio"]
			if !tiered && (perCall || ratio) {
				continue
			}
			var expression string
			if tiered {
				expression, _ = entry.Effective["billing_setting.billing_expr"].(string)
			}
			retail, supported := billing_setting.TaskRetailExpression(expression)
			for _, plugin := range generation.PluginsByModel(entry.ModelName) {
				if pluginKey != "" && plugin.Meta.Key != pluginKey {
					continue
				}
				reason := ModelPricingIssueUnconfigured
				if expression != "" {
					schema, _ := plugin.Meta.UsageForModel(entry.ModelName)
					if generation.SharedModel(entry.ModelName) && slices.Contains(plugin.Meta.Capabilities, "video") {
						// Shared video routes can obtain these meters from the
						// validated request, independently of vendor usage.
						fields := make(map[string]jsplugin.UsageFieldSchema, len(schema)+2)
						maps.Copy(fields, schema)
						fields["seconds"] = jsplugin.UsageFieldSchema{Type: "number", Unit: "second"}
						fields["resolution"] = jsplugin.UsageFieldSchema{}
						for key := range billingexpr.ZeroPricedUsageKeys(retail) {
							fields[key] = jsplugin.UsageFieldSchema{Type: "number"}
						}
						schema = fields
					}
					if supported && billing_setting.TaskExprCompatible(retail, schema) {
						continue
					}
					reason = ModelPricingIssueIncompatible
				}
				issues = append(issues, ModelPricingIssue{ModelName: entry.ModelName, PluginKey: plugin.Meta.Key, PluginName: plugin.Meta.Name, Reason: reason})
			}
		}
	}
	// Before cost migration, flag orphaned provider settings. Once migrated,
	// the archived option is for recovery only and must not trigger warnings.
	var options []Option
	if err := DB.Where(commonKeyCol+" IN ?", []string{billing_setting.PluginBillingExprOption, channelCostsMigratedKey}).Find(&options).Error; err != nil {
		return nil, err
	}
	if len(options) != 1 || options[0].Key != billing_setting.PluginBillingExprOption {
		return issues, nil
	}
	var legacy map[string]string
	if err := common.UnmarshalJsonStr(options[0].Value, &legacy); err != nil {
		return nil, err
	}
	stopped := make(map[string][]string)
	for key := range legacy {
		plugin, name, ok := strings.Cut(key, "::")
		if !ok || plugin == "" || name == "" || (pluginKey != "" && plugin != pluginKey) {
			continue
		}
		display := plugin
		if live, ok := generation.Get(plugin); ok {
			if slices.Contains(live.Meta.Models, name) {
				continue
			}
			display = live.Meta.Name
		} else {
			if _, read := stopped[plugin]; !read {
				models, err := installedTaskPluginModels(plugin)
				if err != nil {
					return nil, err
				}
				stopped[plugin] = models
			}
			if slices.Contains(stopped[plugin], name) {
				continue
			}
		}
		issues = append(issues, ModelPricingIssue{ModelName: name, PluginKey: plugin, PluginName: display, Reason: ModelPricingIssueStale})
	}
	slices.SortFunc(issues, func(a, b ModelPricingIssue) int {
		if a.ModelName != b.ModelName {
			return strings.Compare(a.ModelName, b.ModelName)
		}
		return strings.Compare(a.PluginKey, b.PluginKey)
	})
	return issues, nil
}

// installedTaskPluginModels returns the models declared by the installed version
// of a plugin: its active override row, or else its built-in. A plugin that is
// not installed declares none, and neither does a stored source that no longer
// compiles.
func installedTaskPluginModels(key string) ([]string, error) {
	row, err := GetTaskPluginVersion(key, "")
	if err == nil {
		loaded, compileErr := jsplugin.CompilePlugin(string(row.Source), jsplugin.Options{Key: row.Key, Version: row.Version})
		if compileErr != nil {
			return nil, nil
		}
		return loaded.Meta.Models, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	for _, meta := range jsplugin.DefaultRegistry.Snapshot().Factory {
		if meta.Key == key {
			return meta.Models, nil
		}
	}
	return nil, nil
}

func ValidateModelPricing(name string, values PricingValues) error {
	previous := PricingValues{}
	if expression, ok := billing_setting.GetBillingExpr(name); ok {
		previous["billing_setting.billing_expr"] = expression
	}
	return validateModelPricing(name, values, previous)
}

// Writes pass the locked database snapshot here, so allowing an unchanged stale
// override cannot bypass validation through an out-of-date process-local cache.
func validateModelPricing(name string, values, previous PricingValues) error {
	if strings.TrimSpace(name) == "" {
		return errors.New("model name is required")
	}
	generation := jsplugin.DefaultRegistry.Generation()
	for key, value := range values {
		if !IsModelPricingOption(key) {
			return fmt.Errorf("unsupported pricing field: %s", key)
		}
		if key == "billing_setting.billing_mode" {
			if value != "ratio" && value != "tiered_expr" {
				return errors.New("invalid billing mode")
			}
			continue
		}
		if key == "billing_setting.billing_expr" {
			expression, ok := value.(string)
			if !ok || strings.TrimSpace(expression) == "" {
				return errors.New("billing expression is required")
			}
			if _, err := billingexpr.CompileFromCache(expression); err != nil {
				return fmt.Errorf("model %s: %w", name, err)
			}
			// Keep existing expressions after a plugin narrows its usage profile.
			var err error
			if previous[key] != expression || len(billingexpr.UsedUsageKeys(expression)) == 0 {
				schema, _ := ModelRetailUsage(generation, name, expression)
				if schema != nil && !billingexpr.UsesFixedPricing(expression) && !billing_setting.UsesTokenMeter(expression) {
					err = billing_setting.SmokeTestTaskExpr(expression, schema)
				} else {
					err = billing_setting.SmokeTestExpr(expression)
				}
			}
			if err != nil {
				return fmt.Errorf("model %s: %w", name, err)
			}
			continue
		}
		number, ok := value.(float64)
		if !ok || math.IsNaN(number) || math.IsInf(number, 0) || number < 0 {
			return fmt.Errorf("%s must be a finite, non-negative number", key)
		}
	}
	if values["billing_setting.billing_mode"] == "tiered_expr" {
		if _, exists := values["billing_setting.billing_expr"]; !exists {
			if _, builtin := billing_setting.GetBuiltinBillingExpr(name); !builtin {
				return errors.New("billing expression is required")
			}
		}
	}
	return nil
}

func UpdateModelPricing(changes []ModelPricingChange) error {
	if len(changes) == 0 {
		return errors.New("select model pricing changes before saving")
	}
	seen := make(map[string]bool)
	for _, change := range changes {
		if seen[change.ModelName] {
			return errors.New("duplicate model pricing change")
		}
		seen[change.ModelName] = true
		if change.ExpectedVersion == "" {
			return ErrModelPricingConflict
		}
	}
	return mutateModelPricingOptions(func(_ *gorm.DB, values map[string]map[string]any) error {
		defaults := defaultPricingMaps()
		for _, change := range changes {
			previous := modelPricingValues(values, change.ModelName)
			if ModelPricingVersion(previous) != change.ExpectedVersion {
				return fmt.Errorf("%w: %s", ErrModelPricingConflict, change.ModelName)
			}
			pricing := change.Pricing
			if change.Reset {
				pricing = modelPricingValues(defaults, change.ModelName)
			}
			if err := validateModelPricing(change.ModelName, pricing, previous); err != nil {
				return err
			}
			replaceModelPricing(values, change.ModelName, pricing)
		}
		return nil
	})
}

// UpdateModelPricingOptions keeps legacy single-option callers on the same
// locking, validation and transaction path as the model-level API.
func UpdateModelPricingOptions(updates map[string]string) error {
	return mutateModelPricingOptions(func(_ *gorm.DB, values map[string]map[string]any) error {
		previous := maps.Clone(values)
		names := make(map[string]bool)
		for key, raw := range updates {
			if !IsModelPricingOption(key) {
				return fmt.Errorf("unsupported pricing field: %s", key)
			}
			var entries map[string]any
			if err := common.UnmarshalJsonStr(raw, &entries); err != nil {
				return err
			}
			if entries == nil {
				return fmt.Errorf("%s must be a JSON object", key)
			}
			for _, entriesForKey := range []map[string]any{values[key], entries} {
				for name := range entriesForKey {
					names[name] = true
				}
			}
			values[key] = entries
		}
		for name := range names {
			if err := validateModelPricing(name, modelPricingValues(values, name), modelPricingValues(previous, name)); err != nil {
				return err
			}
		}
		return nil
	})
}

func mutateModelPricingOptions(mutate func(*gorm.DB, map[string]map[string]any) error) error {
	keys := modelPricingOptionKeys
	modelPricingMutationMu.Lock()
	defer modelPricingMutationMu.Unlock()
	var committed map[string]map[string]any
	err := DB.Transaction(func(tx *gorm.DB) error {
		values, existing, duplicated, err := readModelPricingMaps(lockForUpdate(tx))
		if err != nil {
			return err
		}
		if len(duplicated) > 0 {
			common.SysError(common.LogText("options table has duplicate pricing keys [%s]; the table is missing a primary key", strings.Join(duplicated, ", ")))
		}
		defaults := defaultPricingMaps()
		for _, key := range keys {
			if existing[key] {
				continue
			}
			encoded, err := common.Marshal(defaults[key])
			if err != nil {
				return err
			}
			row := Option{Key: key, Value: string(encoded)}
			if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error; err != nil {
				return err
			}
		}
		if err := mutate(tx, values); err != nil {
			return err
		}
		for _, key := range keys {
			encoded, err := common.Marshal(values[key])
			if err != nil {
				return err
			}
			if err := tx.Model(&Option{}).Where(commonKeyCol+" = ?", key).Update("value", string(encoded)).Error; err != nil {
				return err
			}
		}
		committed = values
		return nil
	})
	if err != nil {
		return err
	}
	for _, key := range keys {
		encoded, _ := common.Marshal(committed[key])
		if err := updateOptionMap(key, string(encoded)); err != nil {
			return err
		}
	}
	RefreshPricing()
	ratio_setting.InvalidateExposedDataCache()
	return nil
}

var ErrInvalidModelGroupPrices = errors.New("invalid model group prices")

type ModelGroupPrices struct {
	Prices  []ratio_setting.GroupModelPrice      `json:"prices"`
	Groups  []string                             `json:"groups"`
	Version string                               `json:"version"`
	Schema  map[string]jsplugin.UsageFieldSchema `json:"schema"`
}

func GetModelGroupPrices(name string) ModelGroupPrices {
	groups := ratio_setting.GetGroupRatioCopy()
	delete(groups, "auto")
	prices := make([]ratio_setting.GroupModelPrice, 0)
	for _, row := range ratio_setting.ListGroupModelPrices() {
		if row.Model == name {
			prices = append(prices, row)
		}
	}
	return ModelGroupPrices{
		Prices:  prices,
		Groups:  slices.Sorted(maps.Keys(groups)),
		Version: ModelPricingVersion(PricingValues{name: prices}),
		Schema:  CustomerPriceSchema(name),
	}
}

// UpdateModelGroupPrices replaces just this public model's rows in the existing option. Lock the persisted
// value so edits to other models, including from another node, are retained.
func UpdateModelGroupPrices(name, version string, prices []json.RawMessage) error {
	if name == "" || name != strings.TrimSpace(name) || prices == nil {
		return ErrInvalidModelGroupPrices
	}
	// Alias discovery can read channel metadata. Keep it outside the write transaction.
	schema := CustomerPriceSchema(name)
	groupPricingOptionMutex.Lock()
	defer groupPricingOptionMutex.Unlock()
	ratios, _ := currentGroupPricingOptionValues()
	key := ratio_setting.GroupModelPricesOptionKey
	var committed string
	err := DB.Transaction(func(tx *gorm.DB) error {
		row := Option{Key: key, Value: "[]"}
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error; err != nil {
			return err
		}
		if err := lockForUpdate(tx).Where(commonKeyCol+" = ?", key).Take(&row).Error; err != nil {
			return err
		}
		var stored []json.RawMessage
		if err := common.UnmarshalJsonStr(row.Value, &stored); err != nil || stored == nil {
			return errors.New("invalid stored group model prices")
		}
		previous := make([]ratio_setting.GroupModelPrice, 0)
		previousTiers := make(map[[2]string][]ratio_setting.CustomerPriceTier)
		next := make([]json.RawMessage, 0, len(stored)+len(prices))
		for _, raw := range stored {
			var price ratio_setting.GroupModelPrice
			if err := common.Unmarshal(raw, &price); err != nil {
				return err
			}
			if price.Model == name {
				previous = append(previous, price)
				previousTiers[[2]string{price.Group, price.Resolution}] = price.Tiers
			} else {
				next = append(next, raw)
			}
		}
		if ModelPricingVersion(PricingValues{name: previous}) != version {
			return ErrModelPricingConflict
		}
		for _, raw := range prices {
			var price ratio_setting.GroupModelPrice
			if err := common.Unmarshal(raw, &price); err != nil || price.Model != name {
				return ErrInvalidModelGroupPrices
			}
			if needsPriceTierValidation(price.Tiers, previousTiers[[2]string{price.Group, price.Resolution}]) {
				if err := validatePriceConditions(price.Tiers, schema, price.Resolution); err != nil {
					return err
				}
			}
		}
		encoded, err := common.Marshal(append(next, prices...))
		if err != nil {
			return err
		}
		committed = string(encoded)
		if err := ratio_setting.CheckGroupModelPrices(committed, ratios); err != nil {
			return ErrInvalidModelGroupPrices
		}
		return tx.Model(&row).Update("value", committed).Error
	})
	if err != nil {
		return err
	}
	return updateOptionMap(key, committed)
}
