package service

import (
	"errors"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relaykit/relayparam"
	"github.com/gin-gonic/gin"
)

var ErrGroupModelChannelDenied = errors.New("the user's group does not allow this channel for the requested model")

// SelectionFilters intersects user policy with channel constraints without
// mutating either source. Each retry resolves the current policy again.
func (p *RetryParam) SelectionFilters(group string) (model.ChannelSelectionFilters, error) {
	userRouting, err := p.UserChannelRoutingForGroup(group)
	if err != nil {
		return model.ChannelSelectionFilters{}, err
	}
	allowed := p.AllowedChannelIds
	pool, err := p.ModelRoutingPool(group)
	if err != nil {
		return model.ChannelSelectionFilters{}, err
	}
	var poolChannels map[int]model.ModelRoutingPoolChannel
	if pool != nil && len(userRouting) == 0 {
		strategy, err := p.RoutingStrategy(group)
		if err != nil {
			return model.ChannelSelectionFilters{}, err
		}
		poolChannels = make(map[int]model.ModelRoutingPoolChannel, len(pool.Channels))
		for _, entry := range pool.Channels {
			if p.HasAttempted(entry.ChannelID) && !(p.DynamicRoutingEligible && strategy.UsesDynamicRouting()) {
				continue
			}
			poolChannels[entry.ChannelID] = entry
		}
	}
	user := model.GetUserRequestPolicy(common.GetContextKeyInt(p.Ctx, constant.ContextKeyUserId), group, p.ModelName)
	return model.ChannelSelectionFilters{
		UserRoutingOverrides: userRouting, RoutingPoolChannels: poolChannels,
		Constraints: GetChannelConstraints(p.Ctx).Filters, RequestPath: p.RequestPath,
		RequestBody: p.RequestBody, RequestBodySize: p.RequestBodySize,
		ParameterChecker: p.parameterCapabilityChecker(), UserCapabilities: user.ResolvedCapabilities(),
		AllowedChannelIds: allowed,
	}, nil
}

// Each middleware/controller RetryParam for this request shares the original
// immutable selection body. Replacing that body or size creates a fresh checker.
func (p *RetryParam) parameterCapabilityChecker() *relayparam.SelectionCapabilityChecker {
	size := p.RequestBodySize
	if size == nil && len(p.RequestBody) > 0 {
		inferred := int64(len(p.RequestBody))
		size = &inferred
	}
	if p.Ctx != nil {
		if checker, ok := common.GetContextKeyType[*relayparam.SelectionCapabilityChecker](p.Ctx, constant.ContextKeySelectionParameterChecker); ok && checker.Matches(p.RequestBody, size) {
			return checker
		}
	}
	checker := relayparam.NewSelectionCapabilityChecker(p.RequestBody, size)
	if p.Ctx != nil {
		common.SetContextKey(p.Ctx, constant.ContextKeySelectionParameterChecker, checker)
	}
	return checker
}

// ValidateSelectedChannelGroupPolicy protects affinity hits, pinned channels
// and task retries. Token-group membership is checked independently so policy
// never grants access outside the token's own candidate groups.
func ValidateSelectedChannelGroupPolicy(c *gin.Context, channelID int, modelName string) error {
	_, err := ResolveSelectedChannelGroup(c, channelID, modelName)
	return err
}

// ResolveSelectedChannelGroup returns the authorized group for this attempt,
// including pins where no prior auto selection has been committed.
func ResolveSelectedChannelGroup(c *gin.Context, channelID int, modelName string) (string, error) {
	group := common.GetContextKeyString(c, constant.ContextKeyUsingGroup)
	// A persisted binding replaces pool membership, never group/model authorization.
	if boundID := common.GetContextKeyInt(c, constant.ContextKeyTokenBoundChannelId); boundID != 0 {
		if boundID != channelID || group == "auto" || !model.IsChannelEnabledForGroupModel(group, modelName, channelID) {
			return "", ErrGroupModelChannelDenied
		}
		return group, nil
	}
	userGroup := common.GetContextKeyString(c, constant.ContextKeyUserGroup)
	selectedGroup := common.GetContextKeyString(c, constant.ContextKeyAutoGroup)
	param := &RetryParam{Ctx: c, ModelName: modelName}
	if group != "auto" {
		permitted, poolErr := param.ModelRoutingPoolAllows(group, channelID)
		if poolErr != nil {
			return "", poolErr
		}
		if permitted && model.IsChannelEnabledForGroupModel(group, modelName, channelID) {
			return group, nil
		}
		return "", ErrGroupModelChannelDenied
	}
	for _, candidate := range GetRequestAutoGroups(c, userGroup) {
		if selectedGroup != "" && candidate != selectedGroup {
			continue
		}
		permitted, err := param.ModelRoutingPoolAllows(candidate, channelID)
		if err != nil {
			return "", err
		}
		if permitted && model.IsChannelEnabledForGroupModel(candidate, modelName, channelID) {
			return candidate, nil
		}
	}
	return "", ErrGroupModelChannelDenied
}

// GetUserGroupsEnabledModels exposes models with an enabled channel in the
// requested public groups. Routing pools control channel membership separately.
func GetUserGroupsEnabledModels(_ string, groups []string) ([]string, error) {
	seen := make(map[string]bool)
	models := make([]string, 0)
	for _, group := range groups {
		for _, modelName := range model.GetGroupEnabledModels(group) {
			if seen[modelName] {
				continue
			}
			seen[modelName] = true
			models = append(models, modelName)
		}
	}
	return models, nil
}
