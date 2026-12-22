package ratio_setting

import (
	"fmt"
	"maps"
	"math"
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
	When  map[string]string `json:"when"`
	Price *float64          `json:"price"`
}

type CustomerModelPrice struct {
	Unit  string              `json:"unit"`
	Price *float64            `json:"price"`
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
				if !validPriceIdentifier(name) || len(name) > 255 || !validFixedPrice(price.Price) {
					return nil, fmt.Errorf("invalid fixed price for model %q", name)
				}
				switch price.Unit {
				case GroupModelPricePerRequest, GroupModelPricePerSecond, GroupModelPricePerImage:
				default:
					return nil, fmt.Errorf("invalid fixed price unit for model %q", name)
				}
				seen := make(map[string]bool, len(price.Tiers))
				for _, tier := range price.Tiers {
					if len(tier.When) == 0 || !validFixedPrice(tier.Price) {
						return nil, fmt.Errorf("invalid price tier for model %q", name)
					}
					for key, value := range tier.When {
						if !validPriceIdentifier(key) || value == "" {
							return nil, fmt.Errorf("invalid price condition for model %q", name)
						}
					}
					key, err := common.Marshal(tier.When)
					if err != nil || seen[string(key)] {
						return nil, fmt.Errorf("duplicate price tier for model %q", name)
					}
					seen[string(key)] = true
				}
			}
		}
	}
	return prices, nil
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

func (price CustomerModelPrice) Quote(group, name string) GroupModelPrice {
	return GroupModelPrice{Group: group, Model: name, Price: *price.Price, Unit: price.Unit, Tiers: price.Tiers, CustomerFixed: true}
}

type GroupModelPrice struct {
	Group         string              `json:"group"`
	Model         string              `json:"model"`
	Resolution    string              `json:"resolution,omitempty"`
	Unit          string              `json:"unit"`
	Price         float64             `json:"price"`
	Tiers         []CustomerPriceTier `json:"tiers,omitempty"`
	CustomerFixed bool                `json:"customer_fixed,omitempty"`
}

// GroupModelPrices is an immutable snapshot for one public model, keyed by
// billing group then normalized resolution. An empty resolution is the default.
type GroupModelPrices map[string]map[string]GroupModelPrice

type groupModelPriceIndex struct {
	rows   []GroupModelPrice
	models map[string]GroupModelPrices
}

var groupModelPrices atomic.Pointer[groupModelPriceIndex]

func parseGroupModelPrices(raw string) (*groupModelPriceIndex, error) {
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
		if price.CustomerFixed || price.Tiers != nil {
			return nil, fmt.Errorf("customer prices require customer group configuration")
		}
		if price.Group == "" || strings.TrimSpace(price.Group) != price.Group || price.Model == "" || strings.TrimSpace(price.Model) != price.Model || price.Group == "auto" {
			return nil, fmt.Errorf("Group model prices require a billing group and a public model ID")
		}
		if price.Unit != GroupModelPricePerRequest && price.Unit != GroupModelPricePerSecond {
			return nil, fmt.Errorf("Group model prices require a per-request or per-second unit")
		}
		if row.Price == nil || *row.Price < 0 || math.IsInf(*row.Price, 0) || math.IsNaN(*row.Price) {
			return nil, fmt.Errorf("Group model prices require a finite non-negative amount")
		}
		price.Price = *row.Price
		if price.Resolution != "" && (price.Resolution == "unspecified" || !constant.ValidVideoResolution(price.Resolution)) {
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

func CheckGroupModelPrices(raw, groupRatiosJSON string) error {
	index, err := parseGroupModelPrices(raw)
	if err != nil {
		return err
	}
	groups, err := parseGroupRatiosJSON(groupRatiosJSON)
	if err != nil {
		return err
	}
	for _, price := range index.rows {
		if _, exists := groups[price.Group]; !exists {
			return fmt.Errorf("Group model price group %q is not configured in GroupRatio", price.Group)
		}
	}
	return nil
}

func UpdateGroupModelPrices(raw string) error {
	index, err := parseGroupModelPrices(raw)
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
		prices[group] = map[string]GroupModelPrice{"": fixed.Quote(group, model)}
	}
	return prices
}

// UnitPrice matches a complete combination of validated usage facts.
// Missing conditions and unpriced combinations inherit the base price.
func (price GroupModelPrice) UnitPrice(facts map[string]any) float64 {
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
		return *tier.Price
	}
	return price.Price
}
