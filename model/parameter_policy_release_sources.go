package model

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/setting/model_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	hostreasoning "github.com/QuantumNous/new-api/setting/reasoning"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// InspectParameterPolicySources reads the authoritative database rather than
// a possibly lagging local cache. No getter which repairs malformed settings,
// initializes options or alters channel state may be used by this preview.
func InspectParameterPolicySources(publicModel string, userID int) (*ParameterPolicySources, error) {
	var sources *ParameterPolicySources
	err := DB.Transaction(func(tx *gorm.DB) error {
		var err error
		sources, err = readParameterPolicySources(tx, publicModel, userID, false)
		if err != nil {
			return err
		}
		var row Option
		if err := tx.Where(&Option{Key: parameterPolicyActiveKey(publicModel, userID)}).Limit(1).Find(&row).Error; err != nil {
			return err
		}
		manifest, err := decodeParameterPolicyManifest(row)
		if err != nil {
			return err
		}
		sources.ActiveRevision = manifest.revision()
		return nil
	})
	if err != nil {
		return nil, err
	}
	return sources, nil
}

func readParameterPolicySources(tx *gorm.DB, publicModel string, userID int, forUpdate bool) (*ParameterPolicySources, error) {
	if !validPolicyModelName(publicModel) || userID < 0 {
		return nil, errors.New("invalid parameter policy scope")
	}
	if forUpdate {
		// Retain the lock clause on each independent query in this session.
		tx = lockForUpdate(tx).Session(&gorm.Session{})
	}
	if userID > 0 {
		var user User
		if err := tx.Select("id").First(&user, userID).Error; err != nil {
			return nil, err
		}
	}
	base := hostreasoning.BaseModelName(publicModel)
	family := ratio_setting.FormatMatchingModelName(base)
	keys := []string{
		modelRequestPolicyKey(publicModel), modelRequestPolicyKey(base), GroupModelAccessOptionKey,
		"channel_affinity_setting.enabled", "channel_affinity_setting.rules",
		"global.pass_through_request_enabled", "global.chat_completions_to_responses_policy",
	}
	if userID > 0 {
		keys = append(keys, UserRequestPolicyOptionPrefix+strconv.Itoa(userID))
	}
	query := tx.Where(map[string]any{"key": keys})
	if userID == 0 {
		query = query.Or(clause.Like{Column: clause.Column{Name: "key"}, Value: UserRequestPolicyOptionPrefix + "%"})
	}
	var options []Option
	if err := query.Find(&options).Error; err != nil {
		return nil, err
	}
	sources := &ParameterPolicySources{
		UserID: userID, Model: ModelRequestPolicy{Model: publicModel},
		Users: make(map[int][]UserRequestPolicy), Channels: make(map[int]ChannelParameterPolicy),
		PassThrough: make(map[int]bool), Groups: make(map[int][]string),
		CrossProtocol: make(map[int]bool), FixedBody: make(map[int]bool),
	}
	// Include the original option bytes for the model and dependency settings
	// in the fingerprint, without returning their contents to the UI.
	dependencies := map[string]string{
		"channel_affinity_setting.enabled": requestPolicyDefaults["channel_affinity_setting.enabled"],
		"channel_affinity_setting.rules":   requestPolicyDefaults["channel_affinity_setting.rules"],
	}
	for _, row := range options {
		suffix, user := strings.CutPrefix(row.Key, UserRequestPolicyOptionPrefix)
		if !user {
			dependencies[row.Key] = row.Value
			continue
		}
		id, err := strconv.Atoi(suffix)
		if err != nil || id <= 0 {
			return nil, errors.New("invalid user policy owner")
		}
		if row.Value == "" {
			continue
		}
		var policies []UserRequestPolicy
		if err := common.UnmarshalJsonStr(row.Value, &policies); err != nil {
			return nil, fmt.Errorf("invalid user policy for %d", id)
		}
		for _, policy := range policies {
			if policy.Model != family && hostreasoning.BaseModelName(policy.Model) != base {
				continue
			}
			if err := policy.Validate(); err != nil {
				return nil, err
			}
			policy.HeaderOverride, policy.ResponseHeaderOverride, policy.ResponseBodyOverride = nil, nil, nil
			sources.Users[id] = append(sources.Users[id], policy)
		}
	}
	for _, name := range []string{publicModel, base} {
		value := dependencies[modelRequestPolicyKey(name)]
		if value == "" {
			continue
		}
		model, err := ParseModelRequestPolicy(value)
		if err != nil || model.Model != name {
			return nil, errors.New("invalid model request policy")
		}
		sources.Model.PolicyVersion = model.PolicyVersion
		sources.Model.ParameterCapabilities = model.ParameterCapabilities
		sources.Model.ParamOverride = model.ParamOverride
		break
	}
	if dependencies["channel_affinity_setting.enabled"] == "true" {
		if err := common.UnmarshalJsonStr(dependencies["channel_affinity_setting.rules"], &sources.AffinityRules); err != nil {
			return nil, errors.New("invalid channel affinity rules")
		}
	}
	var responses model_setting.ChatCompletionsToResponsesPolicy
	if raw := dependencies["global.chat_completions_to_responses_policy"]; raw != "" {
		if err := common.UnmarshalJsonStr(raw, &responses); err != nil {
			return nil, errors.New("invalid chat conversion policy")
		}
	}
	var access GroupModelAccess
	if raw := dependencies[GroupModelAccessOptionKey]; raw != "" {
		var err error
		access, err = ParseGroupModelAccess(raw)
		if err != nil {
			return nil, err
		}
	}
	// Include the union across real groups: an auto retry or pin can visit
	// any authorized group. Normalized fallback candidates must be present
	// even when exact candidates also exist.
	var abilities []Ability
	if err := tx.Select("channel_id", "group", "model").
		Where(map[string]any{"model": []string{publicModel, family}, "enabled": true}).
		Find(&abilities).Error; err != nil {
		return nil, err
	}
	for _, a := range abilities {
		if !validPolicyRoutingGroup(a.Group) || (a.Model != publicModel && a.Model != family) {
			continue
		}
		if allowed, restricted := access[a.Group]; restricted && !slices.Contains(allowed, family) {
			continue
		}
		sources.Groups[a.ChannelId] = append(sources.Groups[a.ChannelId], a.Group)
	}
	channelIDs := slices.Sorted(maps.Keys(sources.Groups))
	var channels []Channel
	if len(channelIDs) > 0 {
		if err := tx.Select("id", "type", "model_mapping", "setting", "settings", "param_override").
			Where(map[string]any{"id": channelIDs, "status": common.ChannelStatusEnabled}).
			Find(&channels).Error; err != nil {
			return nil, err
		}
	}
	for i := range channels {
		channel := &channels[i]
		upstream, _, err := channel.ResolveUpstreamModelName(publicModel)
		if err != nil {
			return nil, err
		}
		var settings dto.ChannelOtherSettings
		var transport dto.ChannelSettings
		if channel.OtherSettings != "" && common.UnmarshalJsonStr(channel.OtherSettings, &settings) != nil ||
			channel.Setting != nil && *channel.Setting != "" && common.UnmarshalJsonStr(*channel.Setting, &transport) != nil ||
			!isLegacyParameterPolicy(settings.PolicyVersion) {
			return nil, fmt.Errorf("invalid settings for channel %d", channel.Id)
		}
		if err := settings.ParameterCapabilities.Validate(); err != nil {
			return nil, err
		}
		var override map[string]any
		if channel.ParamOverride != nil && strings.TrimSpace(*channel.ParamOverride) != "" {
			if err := common.UnmarshalJsonStr(*channel.ParamOverride, &override); err != nil {
				return nil, fmt.Errorf("invalid override for channel %d", channel.Id)
			}
		}
		sources.PassThrough[channel.Id] = transport.PassThroughBodyEnabled || dependencies["global.pass_through_request_enabled"] == "true"
		// A 105 channel is bound to exactly one driver. A shared New API
		// channel can also serve ordinary HTTP endpoints, so its descriptor
		// restrictions must be determined by the actual selected adapter.
		if channel.Type == constant.ChannelTypeTaskPlugin && transport.TaskPluginKey != "seedance-sls" {
			sources.FixedBody[channel.Id] = true
		}
		// Detect a concurrent provider/binding/route edit even when the
		// selected parameter declarations happen to remain identical.
		configuration, err := common.Marshal([]any{channel.Type, channel.Setting, channel.OtherSettings, channel.ModelMapping, channel.ParamOverride})
		if err != nil {
			return nil, err
		}
		dependencies["channel."+strconv.Itoa(channel.Id)] = fmt.Sprintf("%x", sha256.Sum256(configuration))
		if responses.IsChannelEnabled(channel.Id, channel.Type) {
			sources.CrossProtocol[channel.Id] = true
		}
		if preset := common.GetAdvancedCustomPreset(channel.Type); preset != nil {
			settings.AdvancedCustom = preset
		}
		if custom := settings.AdvancedCustom; custom != nil {
			for _, route := range custom.Routes {
				matched, ok := custom.MatchPathForModel(route.IncomingPath, publicModel)
				if !ok {
					continue
				}
				if matched.Converter != "" && matched.Converter != "none" {
					sources.CrossProtocol[channel.Id] = true
				}
				if matched.PassThroughBodyEnabled {
					sources.PassThrough[channel.Id] = true
				}
			}
		}
		sources.Channels[channel.Id] = ChannelParameterPolicy{
			PolicyVersion: settings.PolicyVersion, UpstreamModel: upstream, ChannelType: channel.Type,
			ParameterCapabilities: settings.ParameterCapabilities, ParamOverride: override,
		}
	}
	for id, groups := range sources.Groups {
		if _, exists := sources.Channels[id]; !exists {
			delete(sources.Groups, id)
			continue
		}
		slices.Sort(groups)
		sources.Groups[id] = slices.Compact(groups)
	}
	data, err := common.Marshal(struct {
		Sources      *ParameterPolicySources
		Dependencies map[string]string
	}{sources, dependencies})
	if err != nil {
		return nil, err
	}
	sources.SourceDigest = fmt.Sprintf("%x", sha256.Sum256(data))
	return sources, nil
}

// ValidateRelease checks the complete release scope against the inspected V1
// source. The publisher repeats this check under locks against current rows.
func (s *ParameterPolicySources) ValidateRelease(p *ParameterPolicyRelease) error {
	if s == nil || p == nil || s.Model.Model != p.Model.Model || s.UserID != p.UserID ||
		s.SourceDigest == "" || p.SourceDigest != s.SourceDigest || len(p.Channels) != len(s.Channels) {
		return ErrParameterPolicyConflict
	}
	publicWrites := relaycommon.HasBodyOverrideV2(p.Model.ParamOverride)
	userWrites := make(map[string]bool)
	for _, rules := range p.Users {
		for _, rule := range rules {
			if relaycommon.HasBodyOverrideV2(rule.ParamOverride) {
				userWrites[rule.RoutingGroup] = true
			}
		}
	}
	for id, channel := range s.Channels {
		candidate, ok := p.Channels[id]
		if !ok || channel.UpstreamModel != candidate.UpstreamModel || candidate.ChannelType != 0 && candidate.ChannelType != channel.ChannelType {
			return ErrParameterPolicyConflict
		}
		if s.FixedBody[id] && (s.PassThrough[id] || candidate.NormalizedPassThrough || relaycommon.HasBodyOverrideV2(candidate.ParamOverride)) {
			return fmt.Errorf("channel %d: fixed task descriptors cannot apply body rewrites or pass-through", id)
		}
		// Seedance SLS is the only task-plugin binding with a mutable
		// deferred body. The worker normalizes its media to URLs.
		if p.SupportOnlyMedia() && channel.ChannelType == constant.ChannelTypeTaskPlugin && !s.FixedBody[id] {
			if err := relaycommon.ValidateDeferredMediaOverridesV2(candidate.ParamOverride, hostreasoning.BaseModelName(channel.UpstreamModel)); err != nil {
				return fmt.Errorf("channel %d: %w", id, err)
			}
		}
		if s.PassThrough[id] && !candidate.NormalizedPassThrough {
			if publicWrites || relaycommon.HasBodyOverrideV2(candidate.ParamOverride) ||
				slices.ContainsFunc(s.Groups[id], func(group string) bool { return userWrites[group] }) {
				return fmt.Errorf("channel %d: raw pass-through conflicts with body rewrites", id)
			}
		}
	}
	// The digest detects changes since inspection. Verify tuple revisions too:
	// a draft edited against a different user snapshot must not discard rules.
	for id, original := range s.Users {
		revisions := make(map[userPolicyScope]string, len(original))
		for _, old := range original {
			revisions[userPolicyScope{old.RoutingGroup, old.Model}] = old.Revision
		}
		for _, proposed := range p.Users[id] {
			scope := userPolicyScope{proposed.RoutingGroup, proposed.Model}
			if revisions[scope] != proposed.Revision {
				return ErrParameterPolicyConflict
			}
			delete(revisions, scope)
		}
		if len(revisions) != 0 {
			return ErrParameterPolicyConflict
		}
	}
	for id, proposed := range p.Users {
		if len(s.Users[id]) != 0 {
			continue
		}
		for _, rule := range proposed {
			if rule.Revision != "" {
				return ErrParameterPolicyConflict
			}
		}
	}
	return nil
}
