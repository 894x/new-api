package controller

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

func GetModelPricingConfig(c *gin.Context) {
	if c.Query("scope") == "cost_models" {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	snapshot, err := model.GetModelPricingSnapshot(c.QueryArray("model"))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, snapshot)
}

func GetModelPricingIssues(c *gin.Context) {
	issues, err := model.GetModelPricingIssues("")
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, issues)
}

func PreviewModelPricingConversion(c *gin.Context) {
	var request struct {
		ModelName string              `json:"model_name"`
		Pricing   model.PricingValues `json:"pricing"`
	}
	if err := common.DecodeJson(c.Request.Body, &request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
		return
	}
	preview, err := model.PreviewModelPricingConversion(request.ModelName, request.Pricing)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, preview)
}

func PreviewModelPricing(c *gin.Context) {
	var request struct {
		ModelName string              `json:"model_name"`
		Pricing   model.PricingValues `json:"pricing"`
	}
	if err := common.DecodeJson(c.Request.Body, &request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
		return
	}
	preview, err := model.PreviewModelPricing(request.ModelName, request.Pricing)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, model.ModelPricingDescription{
		Effective:      preview,
		CacheWriteMode: model.ResolveCacheWriteMode(request.ModelName, request.Pricing),
		BillingDetails: model.ResolveLegacyBillingDetails(request.ModelName, preview, request.Pricing),
	})
}

func UpdateModelPricingConfig(c *gin.Context) {
	var request struct {
		Changes       []model.ModelPricingChange `json:"changes"`
		ObsoleteCosts json.RawMessage            `json:"plugin_costs"`
	}
	if err := common.DecodeJson(c.Request.Body, &request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
		return
	}
	if len(request.ObsoleteCosts) != 0 {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	if err := model.UpdateModelPricing(request.Changes); err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, model.ErrModelPricingConflict) {
			status = http.StatusConflict
		}
		c.JSON(status, gin.H{"success": false, "message": err.Error()})
		return
	}
	names := make([]string, 0, len(request.Changes))
	for _, change := range request.Changes {
		names = append(names, change.ModelName)
	}
	recordManageAudit(c, "model.pricing.update", map[string]any{"models": names})
	common.ApiSuccess(c, gin.H{"updated_models": names})
}

func GetModelGroupPrices(c *gin.Context) {
	name := strings.TrimSpace(c.Query("model"))
	if name == "" {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	common.ApiSuccess(c, model.GetModelGroupPrices(name))
}

func UpdateModelGroupPrices(c *gin.Context) {
	var request struct {
		Model           string            `json:"model"`
		ExpectedVersion string            `json:"expected_version"`
		Prices          []json.RawMessage `json:"prices"`
	}
	if err := common.DecodeJson(c.Request.Body, &request); err != nil || request.Model == "" || request.Prices == nil {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	if err := model.UpdateModelGroupPrices(request.Model, request.ExpectedVersion, request.Prices); err != nil {
		if errors.Is(err, model.ErrModelPricingConflict) {
			common.ApiErrorStatus(c, http.StatusConflict, common.NewMessage("Model prices have changed. Reload before saving."))
			return
		}
		if errors.Is(err, model.ErrInvalidModelGroupPrices) {
			common.ApiErrorT(c, "Enter valid group model prices without duplicate rows")
			return
		}
		common.ApiError(c, err)
		return
	}
	recordManageAudit(c, "model.group_prices.update", map[string]any{"model": request.Model, "count": len(request.Prices)})
	common.ApiSuccess(c, model.GetModelGroupPrices(request.Model))
}
