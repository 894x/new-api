package controller

import (
	"maps"
	"slices"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"

	"github.com/gin-gonic/gin"
)

func filterPricingByUsableGroups(pricing []model.Pricing, usableGroup map[string]string) []model.Pricing {
	if len(pricing) == 0 {
		return pricing
	}
	if len(usableGroup) == 0 {
		return []model.Pricing{}
	}

	filtered := make([]model.Pricing, 0, len(pricing))
	for _, item := range pricing {
		if common.StringsContains(item.EnableGroup, "all") {
			filtered = append(filtered, item)
			continue
		}
		for _, group := range item.EnableGroup {
			if _, ok := usableGroup[group]; ok {
				filtered = append(filtered, item)
				break
			}
		}
	}
	return filtered
}

func GetCatalogPricing(c *gin.Context) {
	// The public catalog always quotes the default customer group's policies
	// across published billing groups, regardless of the viewer's identity.
	getPricing(c, "default", true)
}

func GetPricing(c *gin.Context) {
	var group string
	if userID, ok := c.Get("id"); ok {
		user, err := model.GetUserCache(userID.(int))
		if err != nil {
			common.ApiError(c, err)
			return
		}
		group = user.Group
	}
	getPricing(c, group, false)
}

// Both the catalog and signed-in quotes use retail rates only.
func catalogModelPricing(item model.Pricing, publicGroups map[string]string) model.Pricing {
	if slices.Contains(item.EnableGroup, "all") {
		item.EnableGroup = slices.Sorted(maps.Keys(publicGroups))
	} else {
		item.EnableGroup = slices.DeleteFunc(slices.Clone(item.EnableGroup), func(name string) bool {
			_, visible := publicGroups[name]
			return !visible
		})
	}
	item.BillingUsageExamples = nil
	return customerModelPricing(item)
}

func customerModelPricing(item model.Pricing) model.Pricing {
	item.BillingPluginVariants = nil
	if item.BillingExprFromAlias {
		item.BillingMode = ""
		item.BillingExpr = ""
	}
	if item.BillingExpr == "" && item.QuotaType == 0 {
		// GetModelRatio also returns a numeric fallback for unpriced models.
		_, configured, _ := ratio_setting.GetModelRatio(item.ModelName)
		item.ModelPriceUnset = !configured
	}
	if len(item.BillingUsageSchema) > 0 && !item.ModelPriceUnset && !billingexpr.UsedVars(item.BillingExpr)["u"] {
		item.BillingUsageSchema = nil
	}
	return item
}

func getPricing(c *gin.Context, group string, catalog bool) {
	pricing := model.GetPricing()
	groupRatio := ratio_setting.GetGroupRatioCopy()
	groupModelRatio := map[string]map[string]float64{}
	var customerPrices ratio_setting.CustomerGroupPrices
	if group != "" {
		groupModelRatio = ratio_setting.GetUserGroupModelRatios(group)
		customerPrices = ratio_setting.GetCustomerGroupPrices(group)
		for g := range groupRatio {
			ratio, ok := ratio_setting.GetGroupGroupRatio(group, g)
			if ok {
				groupRatio[g] = ratio
			}
		}
	}

	usableGroup := service.GetUserUsableGroups(group)
	if catalog {
		// Account permissions can include private pools and the user's identity group.
		published := setting.GetUserUsableGroupsCopy()
		maps.DeleteFunc(usableGroup, func(name, _ string) bool {
			_, public := published[name]
			_, configured := groupRatio[name]
			return name == "" || name == "auto" || !public || !configured
		})
	}
	pricing = filterPricingByUsableGroups(pricing, usableGroup)
	enabledGroups := make(map[string][]string, len(pricing))
	for i := range pricing {
		if catalog {
			pricing[i] = catalogModelPricing(pricing[i], usableGroup)
		} else {
			pricing[i] = customerModelPricing(pricing[i])
		}
		enabledGroups[pricing[i].ModelName] = pricing[i].EnableGroup
	}
	groupModelPrices := make([]ratio_setting.GroupModelPrice, 0)
	for _, price := range ratio_setting.ListGroupModelPrices() {
		if _, replaced := customerPrices[price.Group][price.Model]; replaced {
			continue
		}
		if _, usable := usableGroup[price.Group]; !usable || (!slices.Contains(enabledGroups[price.Model], price.Group) && !slices.Contains(enabledGroups[price.Model], "all")) {
			continue
		}
		if group != "" {
			ratio, matched := groupModelRatio[price.Group][price.Model]
			if !matched {
				ratio, matched = ratio_setting.GetGroupGroupRatio(group, price.Group)
			}
			if matched {
				price.Price *= ratio
			}
		}
		groupModelPrices = append(groupModelPrices, price)
	}
	for _, billingGroup := range slices.Sorted(maps.Keys(customerPrices)) {
		if _, usable := usableGroup[billingGroup]; !usable {
			continue
		}
		for _, name := range slices.Sorted(maps.Keys(customerPrices[billingGroup])) {
			groups := enabledGroups[name]
			if !slices.Contains(groups, billingGroup) && !slices.Contains(groups, "all") {
				continue
			}
			delete(groupModelRatio[billingGroup], name)
			price := customerPrices[billingGroup][name]
			groupModelPrices = append(groupModelPrices, price.Quote(billingGroup, name))
		}
	}
	for billingGroup, overrides := range groupModelRatio {
		if _, usable := usableGroup[billingGroup]; !usable {
			delete(groupModelRatio, billingGroup)
			continue
		}
		if catalog {
			maps.DeleteFunc(overrides, func(name string, _ float64) bool {
				return !slices.Contains(enabledGroups[name], billingGroup)
			})
		}
	}
	for group := range groupRatio {
		if _, ok := usableGroup[group]; !ok {
			delete(groupRatio, group)
		}
	}
	autoGroups := []string{}
	if !catalog {
		autoGroups = service.GetUserAutoGroup(group)
	} else if _, public := usableGroup[group]; !public {
		group = ""
	}

	c.JSON(200, gin.H{
		"success":            true,
		"data":               pricing,
		"vendors":            model.GetVendors(),
		"group_ratio":        groupRatio,
		"group_model_ratio":  groupModelRatio,
		"group_model_prices": groupModelPrices,
		"usable_group":       usableGroup,
		"supported_endpoint": model.GetSupportedEndpointMap(),
		"auto_groups":        autoGroups,
		"current_group":      group,
		"pricing_version":    "a42d372ccf0b5dd13ecf71203521f9d2",
	})
}

func ResetModelRatio(c *gin.Context) {
	defaultStr := ratio_setting.DefaultModelRatio2JSONString()
	err := model.UpdateOption("ModelRatio", defaultStr)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	err = ratio_setting.UpdateModelRatioByJSONString(defaultStr)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccessT(c, "Model ratios reset", nil)
}
