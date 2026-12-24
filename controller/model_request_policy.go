package controller

import (
	"errors"
	"net/http"
	"slices"
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
)

func GetModelRequestPolicy(c *gin.Context) {
	name := c.Query("model")
	if name == "" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Model name is required"})
		return
	}
	policy := model.GetModelRequestPolicy(name)
	if policy == nil {
		policy = &model.ModelRequestPolicy{Model: name}
	}
	common.ApiSuccess(c, policy)
}

func SaveModelRequestPolicy(c *gin.Context) {
	var policy model.ModelRequestPolicy
	if err := common.DecodeJson(c.Request.Body, &policy); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
		return
	}
	if err := policy.Validate(); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
		return
	}
	if err := model.SaveModelRequestPolicy(policy); err != nil {
		common.ApiError(c, err)
		return
	}
	recordManageAudit(c, "model.request_policy.update", map[string]any{"model": policy.Model})
	common.ApiSuccess(c, policy)
}

func GetUserRequestPolicies(c *gin.Context) {
	userID, err := strconv.Atoi(c.Param("id"))
	if err != nil || userID <= 0 {
		common.ApiErrorStatus(c, http.StatusBadRequest, common.NewMessage("Invalid parameters"))
		return
	}
	rules, err := model.ListUserRequestPolicies(userID)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	pairs, err := model.GetAllowedGroupModelPairs()
	if err != nil {
		common.ApiError(c, err)
		return
	}
	groups := make(map[string][]string)
	for group := range service.GetUserUsableGroups(c.GetString("group_config_target_group")) {
		for name := range pairs[group] {
			groups[group] = append(groups[group], name)
		}
		slices.Sort(groups[group])
	}
	common.ApiSuccess(c, gin.H{"policies": rules, "groups": groups})
}

func SaveUserRequestPolicy(c *gin.Context) {
	userID, err := strconv.Atoi(c.Param("id"))
	var policy model.UserRequestPolicy
	if err != nil || userID <= 0 || common.DecodeJson(http.MaxBytesReader(c.Writer, c.Request.Body, 256<<10), &policy) != nil {
		common.ApiErrorStatus(c, http.StatusBadRequest, common.NewMessage("Invalid parameters"))
		return
	}
	if err := policy.Validate(); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
		return
	}
	// Retired groups and models remain removable, but cannot acquire new rules.
	if !policy.Empty() {
		pairs, err := model.GetAllowedGroupModelPairs()
		if err != nil {
			common.ApiError(c, err)
			return
		}
		usable := service.GetUserUsableGroups(c.GetString("group_config_target_group"))
		if _, allowed := usable[policy.RoutingGroup]; !allowed || !pairs[policy.RoutingGroup][ratio_setting.RoutingMatchModelName(policy.Model)] {
			common.ApiErrorStatus(c, http.StatusBadRequest, common.NewMessage("Invalid parameters"))
			return
		}
	}
	if err := model.SaveUserRequestPolicy(userID, policy); err != nil {
		if errors.Is(err, model.ErrUserRequestPolicyConflict) {
			common.ApiErrorStatus(c, http.StatusConflict, common.NewMessage("User overrides changed. Reload and try again."))
			return
		}
		common.ApiError(c, err)
		return
	}
	recordManageAuditFor(c, userID, "user.request_policy.update", map[string]any{
		"model": policy.Model, "routing_group": policy.RoutingGroup, "reset": policy.Empty(),
	})
	common.ApiSuccess(c, nil)
}
