package controller

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type hookRequest struct {
	Name    string            `json:"name"`
	URL     string            `json:"url"`
	Enabled bool              `json:"enabled"`
	Errors  bool              `json:"errors"`
	TopUps  bool              `json:"topups"`
	Version int64             `json:"version"`
	Filters model.HookFilters `json:"filters"`
}

func (r hookRequest) valid() bool {
	return r.Name != "" && len(r.Name) <= 128 && (r.Errors || r.TopUps) && r.Filters.Valid()
}

func hookError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, service.ErrHookKey):
		common.ApiErrorT(c, "Check the persistent CRYPTO_SECRET or SESSION_SECRET (at least 32 bytes)")
	case errors.Is(err, gorm.ErrRecordNotFound), errors.Is(err, model.ErrHookChanged):
		common.ApiErrorT(c, "Hook changed or unavailable. Refresh and try again.")
	default:
		common.ApiErrorT(c, "Event hook operation failed")
	}
}

func ListEventHooks(c *gin.Context) {
	var endpoints []model.HookEndpoint
	if err := model.DB.Order("updated_at DESC, id").Find(&endpoints).Error; err != nil {
		hookError(c, err)
		return
	}
	type entry struct {
		model.HookEndpoint
		Rules          model.HookFilters   `json:"filters"`
		InvalidFilters bool                `json:"invalid_filters,omitempty"`
		Last           *model.HookDelivery `json:"last,omitempty"`
	}
	latestIDs := model.DB.Model(&model.HookDelivery{}).Where("type = ?", model.HookTopUp).Select("MAX(id)").Group("endpoint_id")
	var last []model.HookDelivery
	if err := model.DB.Where("id IN (?)", latestIDs).Find(&last).Error; err != nil {
		hookError(c, err)
		return
	}
	byEndpoint := make(map[string]*model.HookDelivery, len(last))
	for i := range last {
		byEndpoint[last[i].EndpointID] = &last[i]
	}
	result := make([]entry, 0, len(endpoints))
	for _, ep := range endpoints {
		row := entry{HookEndpoint: ep}
		rules, valid := ep.ParseFilters()
		row.Rules, row.InvalidFilters = rules, !valid
		row.Last = byEndpoint[ep.ID]
		result = append(result, row)
	}
	common.ApiSuccess(c, result)
}

func SaveEventHook(c *gin.Context) {
	var input hookRequest
	if err := common.DecodeJson(http.MaxBytesReader(c.Writer, c.Request.Body, 65536), &input); err != nil {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	input.Name = strings.TrimSpace(input.Name)
	input.URL = strings.TrimSpace(input.URL)
	id := c.Param("id")
	if !input.valid() || id == "" && input.URL == "" {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	var ep model.HookEndpoint
	var credentials service.HookCredentials
	if id == "" {
		ep = model.HookEndpoint{ID: common.GetUUID(), CreatedBy: c.GetInt("id"), Revision: 1}
	} else {
		if err := model.DB.Where("id = ?", id).First(&ep).Error; err != nil {
			hookError(c, err)
			return
		}
		if ep.Version != input.Version {
			hookError(c, model.ErrHookChanged)
			return
		}
	}
	filters, err := common.Marshal(input.Filters)
	if err != nil {
		hookError(c, err)
		return
	}
	var secret string
	addressChanged := false
	if id == "" || input.URL != "" {
		if id != "" {
			credentials, err = service.OpenHookCredentials(ep)
			if err != nil {
				hookError(c, err)
				return
			}
		}
		ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
		defer cancel()
		host, _, err := service.ResolveHookURL(ctx, input.URL)
		if err != nil {
			common.ApiErrorT(c, "Enter a reachable public HTTPS URL")
			return
		}
		ep.Host = host
		addressChanged = credentials.URL != input.URL
		credentials.URL = input.URL
		secret, err = service.SealHookCredentials(&ep, credentials, id == "")
		if err != nil {
			hookError(c, err)
			return
		}
	}
	old, valid := ep.ParseFilters()
	// Repairing invalid JSON at the same destination must retain eligible receipts.
	invalidOld := id != "" && !valid
	slices.Sort(old.Providers)
	slices.Sort(input.Filters.Providers)
	topUpChanged := addressChanged || ep.TopUps != input.TopUps || (!invalidOld && !slices.Equal(slices.Compact(old.Providers), slices.Compact(input.Filters.Providers)))
	if id != "" && topUpChanged {
		ep.Revision++
	}
	if addressChanged || invalidOld || ep.Errors != input.Errors || !slices.Equal(old.Channels, input.Filters.Channels) ||
		!slices.Equal(old.Models, input.Filters.Models) || !slices.Equal(old.StatusCodes, input.Filters.StatusCodes) {
		ep.ErrorRevision++
	}
	if err = ep.SetTopUpSubscription(input.Enabled, input.TopUps, topUpChanged, time.Now().UnixNano()); err != nil {
		hookError(c, err)
		return
	}
	ep.Version++
	ep.UpdatedBy = c.GetInt("id")
	ep.Name, ep.Filters, ep.Errors = input.Name, string(filters), input.Errors
	err = model.DB.Transaction(func(tx *gorm.DB) error {
		if id == "" {
			return tx.Create(&ep).Error
		}
		result := tx.Model(&model.HookEndpoint{}).Where("id = ? AND version = ?", id, input.Version).Select("*").Updates(&ep)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return model.ErrHookChanged
		}
		if topUpChanged {
			return cancelHookDeliveries(tx, id)
		}
		return nil
	})
	if err != nil {
		hookError(c, err)
		return
	}
	service.NotifyHookChange()
	common.ApiSuccess(c, gin.H{"id": ep.ID, "secret": secret})
}

func cancelHookDeliveries(tx *gorm.DB, id string) error {
	return tx.Model(&model.HookDelivery{}).Where("endpoint_id = ? AND status IN ?", id, []string{"pending", "sending"}).Updates(map[string]any{"status": "cancelled", "lease": "", "next_attempt_at": 0}).Error
}

func DeleteEventHook(c *gin.Context) {
	id := c.Param("id")
	err := model.DB.Transaction(func(tx *gorm.DB) error {
		result := tx.Where("id = ?", id).Delete(&model.HookEndpoint{})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return model.ErrHookChanged
		}
		return cancelHookDeliveries(tx, id)
	})
	if err != nil {
		hookError(c, err)
		return
	}
	service.NotifyHookChange()
	common.ApiSuccess(c, nil)
}

func RotateEventHook(c *gin.Context) {
	var ep model.HookEndpoint
	if err := model.DB.Where("id = ?", c.Param("id")).First(&ep).Error; err != nil {
		hookError(c, err)
		return
	}
	credentials, err := service.OpenHookCredentials(ep)
	if err != nil {
		hookError(c, err)
		return
	}
	secret, err := service.SealHookCredentials(&ep, credentials, true)
	if err != nil {
		hookError(c, err)
		return
	}
	result := model.DB.Model(&model.HookEndpoint{}).Where("id = ? AND version = ?", ep.ID, ep.Version).
		Updates(map[string]any{"credentials": ep.Credentials, "version": ep.Version + 1, "updated_by": c.GetInt("id")})
	if result.Error != nil {
		hookError(c, result.Error)
		return
	}
	if result.RowsAffected == 0 {
		hookError(c, model.ErrHookChanged)
		return
	}
	service.NotifyHookChange()
	common.ApiSuccess(c, gin.H{"secret": secret})
}

func TestEventHook(c *gin.Context) {
	var ep model.HookEndpoint
	if err := model.DB.Where("id = ?", c.Param("id")).First(&ep).Error; err != nil {
		hookError(c, err)
		return
	}
	kind := c.Query("type")
	var data map[string]any
	switch {
	case kind == model.HookRequestError && ep.Errors:
		data = map[string]any{"request_id": "test_request", "model": "example", "status_code": 429, "error_code": "rate_limit_exceeded", "failure_stage": "relay_attempt", "attempt": 1}
	case kind == model.HookTopUp && ep.TopUps:
		data = map[string]any{"order_id": 0, "trade_no": "test_order", "user_id": 0, "credited_quota": 0, "payment_provider": "test"}
	default:
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	event, err := model.NewHook(kind, "", common.GetTimestamp(), data, true)
	if err != nil {
		hookError(c, err)
		return
	}
	code, failure := service.SendHook(c.Request.Context(), ep, event)
	if failure != "" {
		common.ApiErrorT(c, "Webhook test failed")
		return
	}
	common.ApiSuccess(c, gin.H{"status": code})
}

func ListHookDeliveries(c *gin.Context) {
	query := model.DB.Model(&model.HookDelivery{}).Where("type = ?", model.HookTopUp)
	for _, key := range []string{"endpoint_id", "status", "type", "event_id"} {
		if value := c.Query(key); value != "" {
			query = query.Where(key+" = ?", value)
		}
	}
	if before, _ := strconv.ParseInt(c.Query("before"), 10, 64); before > 0 {
		query = query.Where("id < ?", before)
	}
	var jobs []model.HookDelivery
	if err := query.Order("id desc").Limit(51).Find(&jobs).Error; err != nil {
		hookError(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{"items": jobs[:min(len(jobs), 50)], "more": len(jobs) > 50})
}

func ReplayHookDelivery(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id < 1 {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	if err = model.ReplayHook(id, c.GetInt("id")); err != nil {
		hookError(c, err)
		return
	}
	common.ApiSuccess(c, nil)
}
