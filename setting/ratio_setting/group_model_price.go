package ratio_setting

import (
	"fmt"
	"math"
	"strings"
	"sync/atomic"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
)

const (
	GroupModelPricesOptionKey = "group_model_prices"
	GroupModelPricePerRequest = "request"
	GroupModelPricePerSecond  = "second"
)

type GroupModelPrice struct {
	Group      string  `json:"group"`
	Model      string  `json:"model"`
	Resolution string  `json:"resolution,omitempty"`
	Unit       string  `json:"unit"`
	Price      float64 `json:"price"`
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
