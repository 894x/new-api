package controller

import (
	"errors"
	"net/http"
	"slices"
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/model_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	hostreasoning "github.com/QuantumNous/new-api/setting/reasoning"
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

func readUserRequestPolicy(c *gin.Context, allowReset bool) (int, *model.UserRequestPolicy) {
	userID, err := strconv.Atoi(c.Param("id"))
	var policy model.UserRequestPolicy
	if err != nil || userID <= 0 || common.DecodeJson(http.MaxBytesReader(c.Writer, c.Request.Body, 256<<10), &policy) != nil {
		common.ApiErrorStatus(c, http.StatusBadRequest, common.NewMessage("Invalid parameters"))
		return 0, nil
	}
	if err := policy.Validate(); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
		return 0, nil
	}
	// Retired groups and models remain removable, but cannot acquire new rules.
	if !allowReset || !policy.Empty() {
		pairs, err := model.GetAllowedGroupModelPairs()
		if err != nil {
			common.ApiError(c, err)
			return 0, nil
		}
		usable := service.GetUserUsableGroups(c.GetString("group_config_target_group"))
		if _, allowed := usable[policy.RoutingGroup]; !allowed || !pairs[policy.RoutingGroup][ratio_setting.RoutingMatchModelName(policy.Model)] {
			common.ApiErrorStatus(c, http.StatusBadRequest, common.NewMessage("Invalid parameters"))
			return 0, nil
		}
	}
	return userID, &policy
}

func SaveUserRequestPolicy(c *gin.Context) {
	userID, policy := readUserRequestPolicy(c, true)
	if policy == nil {
		return
	}
	if err := model.SaveUserRequestPolicy(userID, *policy); err != nil {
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

// PreviewUserParameterCapabilities resolves an unsaved draft against the
// target's routing pool. Never include channel secrets or override payloads.
func PreviewUserParameterCapabilities(c *gin.Context) {
	userID, policy := readUserRequestPolicy(c, false)
	if policy == nil {
		return
	}
	target := c.Copy()
	common.SetContextKey(target, constant.ContextKeyUserId, userID)
	common.SetContextKey(target, constant.ContextKeyUserGroup, c.GetString("group_config_target_group"))
	common.SetContextKey(target, constant.ContextKeyUsingGroup, policy.RoutingGroup)
	param := service.RetryParam{Ctx: target, TokenGroup: policy.RoutingGroup, ModelName: policy.Model}
	filters, err := param.SelectionFilters(policy.RoutingGroup)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	// The editor needs the candidates before filtering by the saved policy.
	filters.UserCapabilities = nil
	candidates, err := model.ListChannelSelectionCandidates(policy.RoutingGroup, policy.Model, filters)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	ids := make([]int, 0, len(candidates))
	for _, entry := range candidates {
		ids = append(ids, entry.ChannelId)
	}
	var channels []model.Channel
	if len(ids) > 0 {
		if err := model.DB.Select("id", "name", "model_mapping", "setting", "settings").Where("id IN ? AND status = ?", ids, common.ChannelStatusEnabled).Order("id").Find(&channels).Error; err != nil {
			common.ApiError(c, err)
			return
		}
	}
	user := policy.ResolvedCapabilities()
	release := model.GetParameterPolicyRelease(policy.Model, userID)
	reply := gin.H{"model": model.GetModelRequestPolicy(policy.Model).ResolvedCapabilities(), "user": user}
	if release != nil {
		reply["policy_version"] = 2
		if release.SupportOnlyMedia() {
			reply["media_mode"] = release.MediaMode
		}
		reply["model"] = release.Model.ParameterCapabilities.Resolve(policy.Model)
		reply["user"] = release.UserPolicy(userID, policy.RoutingGroup, policy.Model).ResolvedCapabilities()
		reply["public_parameter_capabilities"] = release.PublicPolicy(userID, policy.RoutingGroup, policy.Model).ResolvedCapabilities()
	}
	previews := make([]gin.H, 0, len(channels))
	for i := range channels {
		channel := &channels[i]
		item := gin.H{"channel_id": channel.Id, "channel_name": channel.Name}
		previews = append(previews, item)
		upstream, _, err := channel.ResolveUpstreamModelName(policy.Model)
		var settings dto.ChannelOtherSettings
		var transport dto.ChannelSettings
		if err != nil || channel.OtherSettings != "" && common.UnmarshalJsonStr(channel.OtherSettings, &settings) != nil ||
			channel.Setting != nil && *channel.Setting != "" && common.UnmarshalJsonStr(*channel.Setting, &transport) != nil {
			item["invalid"] = true
			continue
		}
		item["pass_through"] = model_setting.GetGlobalSettings().PassThroughRequestEnabled || transport.PassThroughBodyEnabled
		upstream = hostreasoning.BaseModelName(upstream)
		if release != nil {
			p, ok := release.Channels[channel.Id]
			if !ok || hostreasoning.BaseModelName(p.UpstreamModel) != upstream {
				item["invalid"] = true
				continue
			}
			item["channel"] = p.ParameterCapabilities.Resolve(upstream)
			item["pass_through"] = p.NormalizedPassThrough || transport.PassThroughBodyEnabled || model_setting.GetGlobalSettings().PassThroughRequestEnabled
			continue
		}
		item["channel"] = settings.ParameterCapabilities.Resolve(upstream)
		effective := model.EffectiveParameterCapabilities(policy.Model, upstream, settings.ParameterCapabilities, user)
		item["effective"] = effective.Resolve(upstream)
	}
	reply["channels"] = previews
	common.ApiSuccess(c, reply)
}
