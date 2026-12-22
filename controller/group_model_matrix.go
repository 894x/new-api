package controller

import (
	"errors"
	"maps"
	"net/http"
	"slices"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
)

func GetGroupModelMatrix(c *gin.Context) {
	config, revision, err := model.GetGroupModelAccess()
	if err != nil {
		common.ApiError(c, err)
		return
	}
	groupModels := make(map[string]map[string]bool)
	for group := range setting.GetUserUsableGroupsCopy() {
		if group != "" && group != "auto" && ratio_setting.ContainsGroupRatio(group) {
			groupModels[group] = make(map[string]bool)
		}
	}
	var abilities []struct {
		Group     string
		Model     string
		ChannelID int
	}
	if err := model.DB.Model(&model.Ability{}).Select("group", "model", "channel_id").Find(&abilities).Error; err != nil {
		common.ApiError(c, err)
		return
	}
	// Use the same public abilities and canonical names for both the matrix and its filters.
	type channelScope struct {
		groups map[string]bool
		models map[string]bool
	}
	scopes := make(map[int]channelScope)
	models := make(map[string]bool)
	for _, ability := range abilities {
		names, public := groupModels[ability.Group]
		if !public {
			continue
		}
		name := ratio_setting.RoutingMatchModelName(ability.Model)
		models[name] = true
		names[name] = true
		scope, ok := scopes[ability.ChannelID]
		if !ok {
			scope = channelScope{groups: make(map[string]bool), models: make(map[string]bool)}
			scopes[ability.ChannelID] = scope
		}
		scope.groups[ability.Group] = true
		scope.models[name] = true
	}
	available := make(map[string][]string)
	for group, names := range groupModels {
		if len(names) > 0 {
			available[group] = slices.Sorted(maps.Keys(names))
		}
	}
	var channelNames []struct {
		ID   int
		Name string
	}
	if len(scopes) > 0 {
		if err := model.DB.Model(&model.Channel{}).Select("id", "name").Order("name, id").Find(&channelNames).Error; err != nil {
			common.ApiError(c, err)
			return
		}
	}
	channels := make([]gin.H, 0, len(scopes))
	for _, channel := range channelNames {
		if scope, ok := scopes[channel.ID]; ok {
			channels = append(channels, gin.H{
				"id": channel.ID, "name": channel.Name,
				"groups": slices.Sorted(maps.Keys(scope.groups)),
				"models": slices.Sorted(maps.Keys(scope.models)),
			})
		}
	}
	// Keep the empty matrix axes as JSON arrays.
	groupNames := slices.AppendSeq([]string{}, maps.Keys(groupModels))
	modelNames := slices.AppendSeq([]string{}, maps.Keys(models))
	slices.Sort(groupNames)
	slices.Sort(modelNames)
	common.ApiSuccess(c, gin.H{
		"groups": groupNames, "models": modelNames, "channels": channels,
		"available": available, "config": config, "revision": revision,
	})
}

func SaveGroupModelMatrix(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4<<20)
	var request struct {
		Config   model.GroupModelAccess `json:"config" binding:"required"`
		Revision string                 `json:"revision" binding:"required,len=64"`
	}
	if err := c.ShouldBindJSON(&request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "invalid group-model matrix"})
		return
	}
	_, err := model.SaveGroupModelAccess(request.Config, request.Revision)
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, model.ErrInvalidGroupModelAccess) {
			status = http.StatusBadRequest
		}
		if errors.Is(err, model.ErrGroupModelAccessConflict) {
			status = http.StatusConflict
		}
		c.JSON(status, gin.H{"success": false, "message": err.Error()})
		return
	}
	// Return the canonical model names stored by the policy.
	config, revision, err := model.GetGroupModelAccess()
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{"config": config, "revision": revision})
}
