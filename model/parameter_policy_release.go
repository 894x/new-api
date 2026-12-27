package model

import (
	"errors"
	"fmt"
	"maps"
	"slices"

	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	hostreasoning "github.com/QuantumNous/new-api/setting/reasoning"
)

const ParameterMediaSupportOnly = "support_only"

// ParameterPolicyRelease is one immutable V2 body-policy revision. A zero
// UserID represents the whole model, otherwise it is a user-specific canary.
// The live V1 settings and static header/response policies remain independent.
type ParameterPolicyRelease struct {
	Revision string `json:"revision,omitempty"`
	// Empty only on historical V2 revisions. Omission preserves their exact
	// serialized representation and revision digest for rollback and retries.
	MediaMode    string                         `json:"media_mode,omitempty"`
	SourceDigest string                         `json:"source_digest"`
	UserID       int                            `json:"user_id"`
	Model        ModelRequestPolicy             `json:"model"`
	Users        map[int][]UserRequestPolicy    `json:"users"`
	Channels     map[int]ChannelParameterPolicy `json:"channels"`
}

func (r *ParameterPolicyRelease) SupportOnlyMedia() bool {
	return r != nil && r.MediaMode == ParameterMediaSupportOnly
}

type ChannelParameterPolicy struct {
	PolicyVersion         int                            `json:"policy_version,omitempty"`
	ChannelType           int                            `json:"channel_type,omitempty"`
	UpstreamModel         string                         `json:"upstream_model"`
	ParameterCapabilities *dto.ParameterCapabilityConfig `json:"parameter_capabilities,omitempty"`
	ParamOverride         map[string]any                 `json:"param_override,omitempty"`
	NormalizedPassThrough bool                           `json:"normalized_pass_through,omitempty"`
}

// ParameterPolicySources contains just the body configuration needed to
// analyze a migration. Never include whole channels, authorization headers,
// API credentials, proxy URLs or response policies in releases or reports.
type ParameterPolicySources struct {
	SourceDigest   string                         `json:"source_digest"`
	ActiveRevision string                         `json:"active_revision"`
	UserID         int                            `json:"user_id"`
	Model          ModelRequestPolicy             `json:"model"`
	Users          map[int][]UserRequestPolicy    `json:"users"`
	Channels       map[int]ChannelParameterPolicy `json:"channels"`
	PassThrough    map[int]bool                   `json:"pass_through"`
	Groups         map[int][]string               `json:"groups"`
	CrossProtocol  map[int]bool                   `json:"cross_protocol,omitempty"`
	FixedBody      map[int]bool                   `json:"fixed_body,omitempty"`
	// Affinity templates can contain headers. The migration analyzer inspects
	// the rules in memory without returning their raw contents to the editor.
	AffinityRules []operation_setting.ChannelAffinityRule `json:"-"`
}

var ErrParameterPolicyConflict = errors.New("parameter policy sources or active revision changed")

// ValidateV2 preserves the standalone V2 API for existing policy documents.
// New drafts are always validated through their complete, versioned release.
func (p *ModelRequestPolicy) ValidateV2() error {
	return (&ParameterPolicyRelease{}).validatePublicPolicy(p)
}

func (p *UserRequestPolicy) ValidateV2() error {
	return (&ParameterPolicyRelease{}).validateUserPolicy(p)
}

func (r *ParameterPolicyRelease) validateBody(config *dto.ParameterCapabilityConfig, override map[string]any, channel bool, models ...string) error {
	if r.SupportOnlyMedia() {
		if err := config.ValidateSupportOnlyV2(channel, models...); err != nil {
			return err
		}
		return relaycommon.ValidateSupportOnlyOverrideV2(override, channel)
	}
	if err := config.ValidateV2(channel, models...); err != nil {
		return err
	}
	return relaycommon.ValidateParamOverrideV2(override, channel)
}

func (r *ParameterPolicyRelease) validatePublicPolicy(p *ModelRequestPolicy) error {
	if p.PolicyVersion != 2 || !validPolicyModelName(p.Model) {
		return errors.New("invalid V2 public model policy")
	}
	if len(p.HeaderOverride)+len(p.ResponseHeaderOverride)+len(p.ResponseBodyOverride) != 0 {
		return errors.New("header and response policies cannot be published as body policies")
	}
	return r.validateBody(p.ParameterCapabilities, p.ParamOverride, false, p.Model)
}

func (r *ParameterPolicyRelease) validateUserPolicy(p *UserRequestPolicy) error {
	if !validPolicyRoutingGroup(p.RoutingGroup) {
		return errors.New("invalid policy routing group")
	}
	return r.validatePublicPolicy(&p.ModelRequestPolicy)
}

func (r *ParameterPolicyRelease) Validate() error {
	if r == nil || r.UserID < 0 || len(r.Channels) == 0 {
		return errors.New("a release requires a user scope and reachable channels")
	}
	if r.MediaMode != "" && !r.SupportOnlyMedia() {
		return errors.New("unsupported parameter policy media mode")
	}
	if err := r.validatePublicPolicy(&r.Model); err != nil {
		return err
	}
	base := hostreasoning.BaseModelName(r.Model.Model)
	family := ratio_setting.FormatMatchingModelName(base)
	for userID, policies := range r.Users {
		if userID <= 0 || (r.UserID != 0 && r.UserID != userID) {
			return errors.New("user policy outside release scope")
		}
		seen := make(map[userPolicyScope]bool, len(policies))
		for i := range policies {
			p := &policies[i]
			if err := r.validateUserPolicy(p); err != nil {
				return err
			}
			if p.Model != family && hostreasoning.BaseModelName(p.Model) != base {
				return errors.New("user model outside release scope")
			}
			scope := userPolicyScope{p.RoutingGroup, p.Model}
			if seen[scope] {
				return errors.New("duplicate user policy scope")
			}
			seen[scope] = true
		}
	}
	for id, p := range r.Channels {
		if id <= 0 || p.PolicyVersion != 2 || !validPolicyModelName(p.UpstreamModel) {
			return errors.New("invalid V2 channel policy")
		}
		if err := r.validateBody(p.ParameterCapabilities, p.ParamOverride, true, p.UpstreamModel, hostreasoning.BaseModelName(p.UpstreamModel)); err != nil {
			return fmt.Errorf("channel %d: %w", id, err)
		}
		if p.NormalizedPassThrough && relaycommon.HasBodyOverrideV2(p.ParamOverride) {
			return fmt.Errorf("channel %d: normalized pass-through cannot apply channel rewrites", id)
		}
	}
	return nil
}

// UserPolicy never treats "auto" as a group. As with V1, choose by exact
// public name, then the modifier-free name, then the canonical family.
func (r *ParameterPolicyRelease) UserPolicy(userID int, group, publicModel string) *ModelRequestPolicy {
	if r == nil || userID <= 0 || !validPolicyRoutingGroup(group) || len(r.Users[userID]) == 0 {
		return nil
	}
	base := hostreasoning.BaseModelName(publicModel)
	names := []string{publicModel, base, ratio_setting.FormatMatchingModelName(base)}
	policies := r.Users[userID]
	for _, name := range slices.Compact(names) {
		for i := range policies {
			if policies[i].RoutingGroup == group && policies[i].Model == name {
				return &policies[i].ModelRequestPolicy
			}
		}
	}
	return nil
}

// PublicPolicy resolves both declarations in the public namespace. Replace
// complete rules per path, and select override owners before conditions. No
// vendor declarations or operations participate in this stage.
func (r *ParameterPolicyRelease) PublicPolicy(userID int, group, publicModel string) *ModelRequestPolicy {
	p := &ModelRequestPolicy{PolicyVersion: 2, Model: publicModel, ParamOverride: r.Model.ParamOverride}
	rules := r.Model.ParameterCapabilities.Resolve(publicModel)
	if user := r.UserPolicy(userID, group, publicModel); user != nil {
		if rules == nil {
			rules = make(map[string]dto.ParameterCapability)
		}
		maps.Copy(rules, user.ParameterCapabilities.Resolve(publicModel))
		p.ParamOverride = MergeOverrideLayers(p.ParamOverride, user.ParamOverride)
	}
	if len(rules) != 0 {
		p.ParameterCapabilities = &dto.ParameterCapabilityConfig{Defaults: rules}
	}
	return p
}
