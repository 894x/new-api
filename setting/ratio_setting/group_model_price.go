package ratio_setting

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
)

const (
	GroupModelPricesOptionKey = "group_model_prices"
	GroupModelPricePerRequest = "request"
	GroupModelPricePerSecond  = "second"
	GroupModelPricePerImage   = "image"
	CustomerPricesOptionKey   = "customer_model_prices"
)

type CustomerPriceTier struct {
	// Only account quotes may have a tier in a different unit from the base.
	Unit  string            `json:"unit,omitempty"`
	When  map[string]string `json:"when"`
	Price *float64          `json:"price"`
}

type CustomerModelPrice struct {
	Unit  string              `json:"unit"`
	Price *float64            `json:"price,omitempty"`
	Tiers []CustomerPriceTier `json:"tiers,omitempty"`
}

// CustomerModelPrices is scoped by customer group, billing group and public
// model. A fixed price is final and replaces any applicable multipliers.
type CustomerGroupPrices map[string]map[string]CustomerModelPrice
type CustomerModelPrices map[string]CustomerGroupPrices

var customerPrices atomic.Pointer[CustomerModelPrices]

func ParseCustomerModelPrices(raw string) (CustomerModelPrices, error) {
	var prices CustomerModelPrices
	if err := common.UnmarshalJsonStr(raw, &prices); err != nil || prices == nil {
		return nil, fmt.Errorf("invalid customer model prices")
	}
	for customer, groups := range prices {
		if !validPriceIdentifier(customer) || groups == nil {
			return nil, fmt.Errorf("invalid customer group in fixed prices")
		}
		for group, models := range groups {
			if !validPriceIdentifier(group) || group == "auto" || models == nil {
				return nil, fmt.Errorf("invalid billing group in fixed prices")
			}
			for name, price := range models {
				missingPrice := price.Price == nil && len(price.Tiers) == 0
				if !validPriceIdentifier(name) || len(name) > 255 || missingPrice || (price.Price != nil && !validFixedPrice(price.Price)) {
					return nil, fmt.Errorf("invalid fixed price for model %q", name)
				}
				switch price.Unit {
				case GroupModelPricePerRequest, GroupModelPricePerSecond, GroupModelPricePerImage:
				default:
					return nil, fmt.Errorf("invalid fixed price unit for model %q", name)
				}
				if err := checkFixedPriceTiers(name, price.Tiers); err != nil {
					return nil, err
				}
			}
		}
	}
	return prices, nil
}

// Validate the stored shape independently of the currently loaded plugins.
// Model and customer prices share the same condition and explicit-zero rules.
func checkFixedPriceTiers(name string, tiers []CustomerPriceTier) error {
	seen := make(map[string]bool, len(tiers))
	for _, tier := range tiers {
		if tier.Unit != "" || len(tier.When) == 0 || !validFixedPrice(tier.Price) {
			return fmt.Errorf("invalid price tier for model %q", name)
		}
		for key, value := range tier.When {
			if !validPriceIdentifier(key) || value == "" {
				return fmt.Errorf("invalid price condition for model %q", name)
			}
		}
		key, err := common.Marshal(tier.When)
		if err != nil || seen[string(key)] {
			return fmt.Errorf("duplicate price tier for model %q", name)
		}
		seen[string(key)] = true
	}
	return nil
}

func validPriceIdentifier(s string) bool {
	return s != "" && strings.TrimSpace(s) == s && s != "__proto__"
}

func validFixedPrice(price *float64) bool {
	return price != nil && *price >= 0 && !math.IsNaN(*price) && !math.IsInf(*price, 0)
}

func UpdateCustomerModelPrices(raw string) error {
	prices, err := ParseCustomerModelPrices(raw)
	if err == nil {
		customerPrices.Store(&prices)
	}
	return err
}

// The published policies are immutable. Writers replace complete customer rows.
func CustomerModelPricesCopy() CustomerModelPrices {
	if prices := customerPrices.Load(); prices != nil {
		return maps.Clone(*prices)
	}
	return CustomerModelPrices{}
}

func GetCustomerGroupPrices(customer string) CustomerGroupPrices {
	if prices := customerPrices.Load(); prices != nil {
		return (*prices)[customer]
	}
	return nil
}

type GroupModelPrice struct {
	Group         string              `json:"group"`
	Model         string              `json:"model"`
	Resolution    string              `json:"resolution,omitempty"`
	Unit          string              `json:"unit"`
	Price         float64             `json:"price"`
	Tiers         []CustomerPriceTier `json:"tiers,omitempty"`
	CustomerFixed bool                `json:"customer_fixed,omitempty"`
	PriceUnset    bool                `json:"price_unset,omitempty"`
}

// GroupModelPrices is an immutable snapshot for one public model, keyed by
// billing group then normalized resolution. An empty resolution is the default.
type GroupModelPrices map[string]map[string]GroupModelPrice

type groupModelPriceIndex struct {
	rows   []GroupModelPrice
	models map[string]GroupModelPrices
}

var groupModelPrices atomic.Pointer[groupModelPriceIndex]

func buildGroupModelPriceIndex(raw string) (*groupModelPriceIndex, error) {
	var rows []struct {
		GroupModelPrice
		Price *float64 `json:"price"`
	}
	if err := common.UnmarshalJsonStr(raw, &rows); err != nil || rows == nil {
		return nil, fmt.Errorf("Group model prices must be a JSON array")
	}
	index := &groupModelPriceIndex{rows: make([]GroupModelPrice, 0, len(rows)), models: make(map[string]GroupModelPrices)}
	for _, row := range rows {
		price := row.GroupModelPrice
		if price.CustomerFixed || price.PriceUnset {
			return nil, fmt.Errorf("customer prices require customer group configuration")
		}
		if err := checkFixedPriceTiers(price.Model, price.Tiers); err != nil {
			return nil, err
		}
		if price.Group == "" || strings.TrimSpace(price.Group) != price.Group || price.Model == "" || strings.TrimSpace(price.Model) != price.Model || price.Group == "auto" {
			return nil, fmt.Errorf("Group model prices require a billing group and a public model ID")
		}
		if price.Unit != GroupModelPricePerRequest && price.Unit != GroupModelPricePerSecond && price.Unit != GroupModelPricePerImage {
			return nil, fmt.Errorf("Group model prices require a per-request, per-second or per-image unit")
		}
		if !validFixedPrice(row.Price) {
			return nil, fmt.Errorf("Group model prices require a finite non-negative amount")
		}
		price.Price = *row.Price
		if price.Resolution != "" && (price.Unit == GroupModelPricePerImage || price.Resolution == "unspecified" || !constant.ValidVideoResolution(price.Resolution)) {
			return nil, fmt.Errorf("Invalid video resolution %q", price.Resolution)
		}
		if index.models[price.Model] == nil {
			index.models[price.Model] = make(GroupModelPrices)
		}
		prices := index.models[price.Model]
		if prices[price.Group] == nil {
			prices[price.Group] = make(map[string]GroupModelPrice)
		}
		if _, exists := prices[price.Group][price.Resolution]; exists {
			return nil, fmt.Errorf("Duplicate group model price for %s / %s / %s", price.Group, price.Model, price.Resolution)
		}
		prices[price.Group][price.Resolution] = price
		index.rows = append(index.rows, price)
	}
	return index, nil
}

func ParseGroupModelPrices(raw, groupRatiosJSON string) ([]GroupModelPrice, error) {
	index, err := buildGroupModelPriceIndex(raw)
	if err != nil {
		return nil, err
	}
	groups, err := parseGroupRatiosJSON(groupRatiosJSON)
	if err != nil {
		return nil, err
	}
	for _, price := range index.rows {
		if _, exists := groups[price.Group]; !exists {
			return nil, fmt.Errorf("Group model price group %q is not configured in GroupRatio", price.Group)
		}
	}
	return index.rows, nil
}

func CheckGroupModelPrices(raw, groupRatiosJSON string) error {
	_, err := ParseGroupModelPrices(raw, groupRatiosJSON)
	return err
}

func UpdateGroupModelPrices(raw string) error {
	index, err := buildGroupModelPriceIndex(raw)
	if err == nil {
		groupModelPrices.Store(index)
	}
	return err
}

func CaptureGroupModelPrices(model string) GroupModelPrices {
	if index := groupModelPrices.Load(); index != nil {
		return index.models[model]
	}
	return nil
}

func ListGroupModelPrices() []GroupModelPrice {
	if index := groupModelPrices.Load(); index != nil {
		return index.rows
	}
	return nil
}

func (prices GroupModelPrices) Resolve(group, resolution string) (GroupModelPrice, bool) {
	if price, ok := prices[group][resolution]; ok {
		return price, true
	}
	price, ok := prices[group][""]
	return price, ok
}

// CaptureCustomerModelPrices overlays only the selected customer's contracts,
// leaving the shared price index untouched across group retries.
func CaptureCustomerModelPrices(customer, model string) GroupModelPrices {
	prices := CaptureGroupModelPrices(model)
	detached := false
	for group, models := range GetCustomerGroupPrices(customer) {
		fixed, ok := models[model]
		if !ok {
			continue
		}
		if !detached {
			next := make(GroupModelPrices, len(prices)+1)
			maps.Copy(next, prices)
			prices, detached = next, true
		}
		prices[group] = fixed.Overlay(customer, group, model, prices[group])
	}
	return prices
}

// ForCustomer applies the same special ratio as the relay to model rates.
// Direct Key group prices already include their ordinary group multiplier.
func (price GroupModelPrice) ForCustomer(customer string) GroupModelPrice {
	ratio, found := GetGroupGroupModelRatio(customer, price.Group, price.Model)
	if !found {
		ratio, found = GetGroupGroupRatio(customer, price.Group)
	}
	if !found || ratio == 1 {
		return price
	}
	price.Price *= ratio
	price.Tiers = slices.Clone(price.Tiers)
	for i, tier := range price.Tiers {
		price.Tiers[i].Price = common.GetPointer(*tier.Price * ratio)
	}
	return price
}

// Overlay builds the final price list for exactly one customer and Key group.
// Match a customer tier, a model tier, the customer base, then the model base.
// A legacy resolution row is a model tier, never a general base price.
func (fixed CustomerModelPrice) Overlay(customer, group, name string, rows map[string]GroupModelPrice) map[string]GroupModelPrice {
	result := make(map[string]GroupModelPrice, len(rows)+1)
	for res, row := range rows {
		result[res] = row.ForCustomer(customer)
	}
	if _, ok := result[""]; !ok {
		result[""] = GroupModelPrice{Group: group, Model: name, Unit: fixed.Unit, PriceUnset: true}
	}

	for resolution, row := range result {
		modelTiers, modelUnit := row.Tiers, row.Unit
		row.Tiers = nil
		row.CustomerFixed = true
		if resolution == "" && fixed.Price != nil {
			row.Price, row.Unit, row.PriceUnset = *fixed.Price, fixed.Unit, false
		}
		for _, tier := range fixed.Tiers {
			res := strings.ToLower(tier.When["resolution"])
			if res != "" {
				_, exact := rows[res]
				if (exact && res != resolution) || (!exact && resolution != "") {
					continue
				}
				if exact && len(tier.When) == 1 {
					row.Price, row.Unit = *tier.Price, fixed.Unit
					modelTiers = nil
					break
				}
			}
			if fixed.Unit != row.Unit {
				tier.Unit = fixed.Unit
			}
			row.Tiers = append(row.Tiers, tier)
		}
		customerTiers := row.Tiers
		for _, tier := range modelTiers {
			if res := strings.ToLower(tier.When["resolution"]); res != "" {
				if _, exact := rows[res]; exact && res != resolution {
					continue
				}
			}
			if slices.ContainsFunc(customerTiers, func(override CustomerPriceTier) bool {
				return samePriceConditions(override.When, tier.When)
			}) {
				continue
			}
			if modelUnit != row.Unit {
				tier.Unit = modelUnit
			}
			row.Tiers = append(row.Tiers, tier)
		}
		if row.PriceUnset && len(row.Tiers) == 0 {
			delete(result, resolution)
			continue
		}
		result[resolution] = row
	}
	return result
}

func samePriceConditions(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for key, value := range a {
		if value != b[key] && !(key == "resolution" && strings.EqualFold(value, b[key])) {
			return false
		}
	}
	return true
}

// ResolveTier selects the amount and its unit together before validating the
// billable quantity. An omitted base must never turn into a free request.
func (price GroupModelPrice) ResolveTier(facts map[string]any) (GroupModelPrice, bool) {
tiers:
	for _, tier := range price.Tiers {
		for key, expected := range tier.When {
			var value string
			switch v := facts[key].(type) {
			case bool:
				value = strconv.FormatBool(v)
			case string:
				value = v
			default:
				continue tiers
			}
			if value != expected && !(key == "resolution" && strings.EqualFold(value, expected)) {
				continue tiers
			}
		}
		price.Price, price.PriceUnset = *tier.Price, false
		if tier.Unit != "" {
			price.Unit = tier.Unit
		}
		break
	}
	price.Tiers = nil
	return price, !price.PriceUnset
}
