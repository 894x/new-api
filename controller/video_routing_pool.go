package controller

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func videoPoolError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, model.ErrInvalidRoutingPool), errors.Is(err, gorm.ErrRecordNotFound):
		common.ApiErrorStatus(c, http.StatusBadRequest, common.NewMessage("Invalid video routing pool"))
	case errors.Is(err, model.ErrRoutingPoolConflict):
		common.ApiErrorStatus(c, http.StatusConflict, common.NewMessage("The video routing pool changed. Reload before saving."))
	default:
		common.SysError(common.LogText("video routing pool operation failed: %s", err.Error()))
		common.ApiErrorStatus(c, http.StatusInternalServerError, common.NewMessage("Failed to load or save video routing pools"))
	}
}

// User scope is exclusively taken from the permission-checked target route.
// The shared channel endpoints never accept a user ID from a query or body.
func videoPoolScope(c *gin.Context) (model.VideoPoolScope, error) {
	scope := model.VideoPoolScope{RoutingGroup: c.Query("routing_group"), Model: c.Query("model")}
	var err error
	if id := c.Param("id"); id != "" {
		scope.UserID, err = strconv.Atoi(id)
		if err != nil || scope.UserID <= 0 {
			return scope, model.ErrInvalidRoutingPool
		}
	}
	scope.ServiceTypeID, err = strconv.Atoi(c.DefaultQuery("service_type_id", "0"))
	if err != nil || !scope.Valid() || c.Query("user_id") != "" {
		return scope, model.ErrInvalidRoutingPool
	}
	// A stale rule may still be removed after a group or model is retired.
	if c.Request.Method == http.MethodDelete {
		return scope, nil
	}
	_, public := setting.GetUserUsableGroupsCopy()[scope.RoutingGroup]
	if !public || !ratio_setting.ContainsGroupRatio(scope.RoutingGroup) || !model.IsGroupModelAllowed(scope.RoutingGroup, scope.Model) {
		return scope, model.ErrInvalidRoutingPool
	}
	if scope.UserID > 0 {
		user, err := model.GetUserById(scope.UserID, false)
		if err != nil {
			return scope, err
		}
		if _, usable := service.GetUserUsableGroups(user.Group)[scope.RoutingGroup]; !usable {
			return scope, model.ErrInvalidRoutingPool
		}
	}
	if scope.ServiceTypeID > 0 {
		if err := model.DB.Select("id").First(&model.RoutingServiceType{}, scope.ServiceTypeID).Error; err != nil {
			return scope, err
		}
	}
	return scope, nil
}

func GetVideoRoutingPools(c *gin.Context) {
	scope, err := videoPoolScope(c)
	if err != nil {
		videoPoolError(c, err)
		return
	}
	if c.Query("history") == "true" {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
		defer cancel()
		history, err := model.ReadVideoPoolHistory(ctx, scope, c.Query("resolution"), time.Now())
		if err != nil {
			videoPoolError(c, err)
			return
		}
		c.Header("Cache-Control", "no-store")
		common.ApiSuccess(c, history)
		return
	}
	resolution := c.DefaultQuery("resolution", "720p")
	if !model.ValidVideoResolution(resolution) {
		videoPoolError(c, model.ErrInvalidRoutingPool)
		return
	}
	pools, err := model.ListVideoRoutingPools(scope)
	if err != nil {
		videoPoolError(c, err)
		return
	}
	candidates, err := model.ListModelRoutingPoolCandidates(scope.RoutingGroup, scope.Model)
	if err != nil {
		videoPoolError(c, err)
		return
	}
	effective := scope
	var overrides map[int]model.UserChannelRoutingOverride
	if scope.UserID > 0 {
		ctx := c.Copy()
		common.SetContextKey(ctx, constant.ContextKeyUserId, scope.UserID)
		param := &service.RetryParam{Ctx: ctx, ModelName: scope.Model}
		binding, err := param.RoutingServiceType(scope.RoutingGroup)
		if err != nil {
			videoPoolError(c, err)
			return
		}
		if binding != nil {
			effective.ServiceTypeID = binding.ServiceTypeID
		}
		overrides, err = param.UserChannelRoutingForGroup(scope.RoutingGroup)
		if err != nil {
			videoPoolError(c, err)
			return
		}
	}
	route, err := service.ResolveVideoRoute(effective, resolution, overrides)
	if err != nil {
		videoPoolError(c, err)
		return
	}
	// Preview a canonical request. Real dispatch also checks the actual path,
	// payload, material replicas and origin-task pin.
	filters := model.ChannelSelectionFilters{}
	if resolution != "unspecified" {
		filters.RequestBody, err = common.Marshal(map[string]any{"model": scope.Model, "resolution": resolution})
		if err != nil {
			videoPoolError(c, err)
			return
		}
	}
	compatible, err := model.ListChannelSelectionCandidates(scope.RoutingGroup, scope.Model, filters)
	if err != nil && !errors.Is(err, model.ErrParameterCapabilityUnsupported) {
		videoPoolError(c, err)
		return
	}
	supported := make(map[int]bool, len(compatible))
	for _, row := range compatible {
		supported[row.ChannelId] = true
	}
	incompatible := make([]int, 0)
	defaults := make([]model.ModelRoutingPoolChannel, 0, len(candidates))
	for _, candidate := range candidates {
		if candidate.Available && !supported[candidate.ChannelID] {
			incompatible = append(incompatible, candidate.ChannelID)
		}
		entry := model.ModelRoutingPoolChannel{ChannelID: candidate.ChannelID, Priority: candidate.Priority, Weight: candidate.Weight, Enabled: candidate.Available}
		if len(overrides) > 0 {
			override, ok := overrides[entry.ChannelID]
			if !ok {
				continue
			}
			entry.Enabled = !override.Disabled
			entry.RetryTimes = override.RetryTimes
			if override.Priority != nil {
				entry.Priority = *override.Priority
			}
			if override.Weight != nil {
				entry.Weight = *override.Weight
			}
		}
		defaults = append(defaults, entry)
	}
	if len(overrides) == 0 {
		parent, err := model.ResolveModelRoutingPool(scope.RoutingGroup, scope.Model, effective.ServiceTypeID)
		if err != nil {
			videoPoolError(c, err)
			return
		}
		if parent != nil {
			defaults = parent.Channels
		}
	}
	members := defaults
	if route.Pool != nil {
		members = route.Pool.Channels
	}
	eligible := make([]model.Ability, 0, len(members))
	for _, entry := range members {
		if entry.Enabled && supported[entry.ChannelID] {
			eligible = append(eligible, model.Ability{ChannelId: entry.ChannelID, Priority: common.GetPointer(entry.Priority), Weight: entry.Weight})
		}
	}
	view, err := route.Preview(eligible, time.Now().UnixMilli())
	if err != nil {
		videoPoolError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	common.ApiSuccess(c, gin.H{
		"resolutions": model.VideoResolutions(), "pools": pools, "candidates": candidates,
		"incompatible": incompatible, "defaults": defaults, "effective_channels": members,
		"default_pool":   model.DefaultVideoRoutingPool(scope, resolution, defaults),
		"effective_pool": route.Pool, "preview": view,
	})
}

func SaveVideoRoutingPools(c *gin.Context) {
	scope, err := videoPoolScope(c)
	if err != nil {
		videoPoolError(c, err)
		return
	}
	var request struct {
		Pools []model.VideoRoutingPool `json:"pools"`
	}
	if common.DecodeJson(http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20), &request) != nil {
		videoPoolError(c, model.ErrInvalidRoutingPool)
		return
	}
	for i := range request.Pools {
		row := &request.Pools[i]
		if row.Channels == nil || row.VideoPoolScope != (model.VideoPoolScope{}) && row.VideoPoolScope != scope {
			videoPoolError(c, model.ErrInvalidRoutingPool)
			return
		}
		row.VideoPoolScope = scope
	}
	if err := model.SaveVideoRoutingPools(request.Pools); err != nil {
		videoPoolError(c, err)
		return
	}
	if scope.UserID > 0 {
		recordManageAuditFor(c, scope.UserID, "user.video_routing.update", map[string]any{"model": scope.Model, "routing_group": scope.RoutingGroup, "pools": len(request.Pools)})
	}
	common.ApiSuccess(c, request.Pools)
}

func DeleteVideoRoutingPool(c *gin.Context) {
	scope, err := videoPoolScope(c)
	if err != nil {
		videoPoolError(c, err)
		return
	}
	var request struct {
		Resolution string `json:"resolution"`
		Revision   string `json:"revision"`
	}
	if common.DecodeJson(http.MaxBytesReader(c.Writer, c.Request.Body, 4096), &request) != nil {
		videoPoolError(c, model.ErrInvalidRoutingPool)
		return
	}
	if err := model.DeleteVideoRoutingPool(scope, request.Resolution, request.Revision); err != nil {
		videoPoolError(c, err)
		return
	}
	if scope.UserID > 0 {
		recordManageAuditFor(c, scope.UserID, "user.video_routing.reset", map[string]any{"model": scope.Model, "routing_group": scope.RoutingGroup, "resolution": request.Resolution})
	}
	common.ApiSuccess(c, nil)
}
