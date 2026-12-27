package service

import (
	"errors"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/relayparam"
	"github.com/gin-gonic/gin"
)

var ErrGroupModelChannelDenied = errors.New("the user's group does not allow this channel for the requested model")

// SelectionFilters intersects user policy with channel constraints without
// mutating either source. Each retry resolves the current policy again.
func (p *RetryParam) SelectionFilters(group string) (model.ChannelSelectionFilters, error) {
	filters, err := p.parameterFilters(group)
	if err != nil {
		return model.ChannelSelectionFilters{}, err
	}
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
	filters.UserRoutingOverrides, filters.RoutingPoolChannels = userRouting, poolChannels
	filters.Constraints, filters.AllowedChannelIds = GetChannelConstraints(p.Ctx).Filters, allowed
	return filters, nil
}

func (p *RetryParam) parameterFilters(group string) (model.ChannelSelectionFilters, error) {
	filters := model.ChannelSelectionFilters{RequestPath: p.RequestPath, RequestBody: p.RequestBody, RequestBodySize: p.RequestBodySize}
	if policy := ParameterPolicy(p.Ctx); policy != nil {
		s, err := policy.Group(p.Ctx, group)
		if err != nil {
			return filters, err
		}
		filters.ParameterRelease, filters.PublicBodyOverride = policy.Release, s.rewritesBody
		filters.RequestBody, filters.RequestBodySize = s.SelectionBody, &policy.OriginalSize
		filters.LocalExclusions = policy.excluded[group]
		filters.ObserveExclusion = observeParameterPolicyExclusion(p.Ctx, group)
		filters.CompareSelection = compareParameterPolicySelection(p.Ctx, group)
		probe := *p
		probe.RequestBody, probe.RequestBodySize = filters.RequestBody, filters.RequestBodySize
		filters.ParameterChecker = probe.parameterCapabilityChecker()
		return filters, nil
	}
	user := model.GetUserRequestPolicy(common.GetContextKeyInt(p.Ctx, constant.ContextKeyUserId), group, p.ModelName)
	filters.UserCapabilities, filters.ParameterChecker = user.ResolvedCapabilities(), p.parameterCapabilityChecker()
	return filters, nil
}

func (p *RetryParam) checkChannelParameters(group string, channel *model.Channel) error {
	filters, err := p.parameterFilters(group)
	if err != nil {
		return err
	}
	var other dto.ChannelOtherSettings
	if filters.ParameterRelease != nil {
		if channel.OtherSettings != "" && common.UnmarshalJsonStr(channel.OtherSettings, &other) != nil {
			return ErrParameterPolicyConfiguration
		}
	} else {
		other = channel.GetOtherSettings()
	}
	ok, err := filters.SupportsParameters(channel, other.ParameterCapabilities, p.ModelName)
	if err != nil {
		return err
	}
	if !ok {
		return model.ErrParameterCapabilityUnsupported
	}
	return nil
}

const selectionParameterCheckerKey = "selection_parameter_checker"

// CleanupSelectionBody releases borrowed request data before Gin pools the
// context. Individual channels must retain these views until retries finish.
func CleanupSelectionBody(c *gin.Context) {
	relaycommon.ClearChatMedia(c)
	for _, key := range []string{string(constant.ContextKeySelectionRequestBody), selectionParameterCheckerKey} {
		if _, ok := c.Get(key); ok {
			c.Set(key, nil)
		}
	}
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
		if checker, ok := common.GetContextKeyType[*relayparam.SelectionCapabilityChecker](p.Ctx, selectionParameterCheckerKey); ok && checker.Matches(p.RequestBody, size) {
			return checker
		}
	}
	checker := relayparam.NewSelectionCapabilityChecker(p.RequestBody, size)
	if p.Ctx != nil {
		p.Ctx.Set(selectionParameterCheckerKey, checker)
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
		if !model.IsChannelEnabledForGroupModel(group, modelName, channelID) {
			return "", ErrGroupModelChannelDenied
		}
		permitted, poolErr := param.ModelRoutingPoolAllows(group, channelID)
		if poolErr != nil {
			return "", poolErr
		}
		if permitted {
			return group, nil
		}
		return "", ErrGroupModelChannelDenied
	}
	for _, candidate := range GetRequestAutoGroups(c, userGroup) {
		if selectedGroup != "" && candidate != selectedGroup || !model.IsChannelEnabledForGroupModel(candidate, modelName, channelID) {
			continue
		}
		permitted, err := param.ModelRoutingPoolAllows(candidate, channelID)
		if err != nil {
			return "", err
		}
		if permitted {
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
