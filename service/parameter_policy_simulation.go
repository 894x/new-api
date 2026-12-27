package service

import (
	"bytes"
	"context"
	"errors"
	"maps"
	"math"
	"net/http"
	"slices"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/relayparam"
	hostreasoning "github.com/QuantumNous/new-api/setting/reasoning"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

type ParameterPolicySimulation struct {
	Draft       model.ParameterPolicyRelease `json:"draft"`
	UserID      int                          `json:"user_id"`
	Group       string                       `json:"group"`
	RequestPath string                       `json:"request_path"`
	Body        common.RawMessage            `json:"body"`
}

type ParameterPolicyGroupResult struct {
	Group      string                     `json:"group"`
	Admitted   bool                       `json:"admitted"`
	Normalized map[string]any             `json:"normalized,omitempty"`
	Error      string                     `json:"error,omitempty"`
	Channels   []ParameterPolicyCandidate `json:"channels"`
}

type ParameterPolicyCandidate struct {
	ChannelID      int            `json:"channel_id"`
	Eligible       bool           `json:"eligible"`
	Verified       bool           `json:"verified"`
	Final          map[string]any `json:"final,omitempty"`
	Error          string         `json:"error,omitempty"`
	LegacyEligible *bool          `json:"legacy_eligible,omitempty"`
	LegacyFinal    map[string]any `json:"legacy_final,omitempty"`
}

// SimulateParameterPolicy uses a synthetic JSON request with no management
// headers, credentials, capacity reservations or media processor. Eligibility
// describes policy checks, not live capacity, load or affinity.
func SimulateParameterPolicy(ctx context.Context, input *ParameterPolicySimulation, sources *model.ParameterPolicySources, validate func(*gin.Context) error) ([]ParameterPolicyGroupResult, error) {
	if input == nil || sources == nil || input.UserID < 0 || input.Draft.UserID != 0 && input.Draft.UserID != input.UserID ||
		!strings.HasPrefix(input.RequestPath, "/") || strings.HasPrefix(input.RequestPath, "//") || strings.ContainsAny(input.RequestPath, "?#\r\n") ||
		relayparam.ValidatePolicyJSON(input.Body) != nil {
		return nil, ErrParameterPolicyConfiguration
	}
	name := input.Draft.Model.Model
	if bodyModel := gjson.GetBytes(input.Body, "model"); bodyModel.Exists() && (bodyModel.Type != gjson.String || bodyModel.Str != name) {
		return nil, ErrParameterPolicyConfiguration
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, input.RequestPath, bytes.NewReader(input.Body))
	if err != nil || req.URL.Path != input.RequestPath {
		return nil, ErrParameterPolicyConfiguration
	}
	var user model.User
	if input.UserID > 0 {
		if err := model.DB.WithContext(ctx).Select("id", "group").First(&user, input.UserID).Error; err != nil {
			return nil, err
		}
	}
	groups := input.simulationGroups(sources, user.Group)
	if len(groups) == 0 {
		return nil, errors.New("no matching groups")
	}

	req.Header.Set("Content-Type", gin.MIMEJSON)
	c := &gin.Context{Request: req}
	common.SetContextKey(c, constant.ContextKeyUserId, input.UserID)
	common.SetContextKey(c, constant.ContextKeyUserGroup, user.Group)
	common.SetContextKey(c, constant.ContextKeyTokenGroup, input.Group)
	common.SetContextKey(c, constant.ContextKeyOriginalModel, name)
	defer common.CleanupBodyStorage(c)
	switch strings.ToLower(input.RequestPath) {
	case "/v1/videos", "/v1/video/generations", "/api/v1/services/aigc/video-generation/video-synthesis":
		if err := PrepareVideoRouting(c, name, input.Body); err != nil {
			return nil, ErrParameterPolicyConfiguration
		}
	}
	policy, err := startParameterPolicy(c, &input.Draft, name, input.Body, validate, true)
	if err != nil {
		return nil, err
	}
	defer policy.Close(c)
	run := policySimulationRun{
		policy: policy, sources: sources,
		retry: RetryParam{Ctx: c, ModelName: name, TokenGroup: input.Group, RequestPath: input.RequestPath},
		ids:   slices.Sorted(maps.Keys(input.Draft.Channels)),
	}
	// The V1 comparison is independent of V2 edits. Drop the comparison if
	// redaction would remove rules, since that would simulate a different V1.
	original := model.ParameterPolicyRelease{Model: sources.Model, Channels: sources.Channels,
		Users: map[int][]model.UserRequestPolicy{input.UserID: sources.Users[input.UserID]}}
	raw, err := common.Marshal(original)
	if err != nil {
		return nil, err
	}
	var legacy model.ParameterPolicyRelease
	if err := common.Unmarshal(raw, &legacy); err != nil {
		return nil, err
	}
	var review ParameterPolicyMigration
	review.sanitize(&legacy, "")
	if review.Risk != "red" {
		run.legacy = &legacy
	}
	results := make([]ParameterPolicyGroupResult, 0, len(groups))
	for _, group := range groups {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		result, err := run.simulateGroup(group)
		if err != nil {
			return nil, err
		}
		results = append(results, result)
	}
	return results, nil
}

func (input *ParameterPolicySimulation) simulationGroups(sources *model.ParameterPolicySources, userGroup string) []string {
	available := make(map[string]bool)
	for _, names := range sources.Groups {
		for _, name := range names {
			available[name] = true
		}
	}
	if input.Group != "auto" {
		if !available[input.Group] || input.UserID > 0 && !IsUserSelectableGroup(userGroup, input.Group) {
			return nil
		}
		return []string{input.Group}
	}
	if input.UserID == 0 {
		return slices.Sorted(maps.Keys(available))
	}
	return slices.DeleteFunc(GetUserAutoGroup(userGroup), func(group string) bool { return !available[group] })
}

type policySimulationRun struct {
	policy  *ParameterPolicyRequest
	sources *model.ParameterPolicySources
	legacy  *model.ParameterPolicyRelease
	retry   RetryParam
	ids     []int
}

func (r *policySimulationRun) simulateGroup(group string) (ParameterPolicyGroupResult, error) {
	result := ParameterPolicyGroupResult{Group: group, Channels: []ParameterPolicyCandidate{}}
	p := r.policy
	public := p.Release.PublicPolicy(p.UserID, group, p.PublicModel)
	if public.ParameterCapabilities.HasMediaTransforms(p.PublicModel) || simulationNeedsExternalState(public.ParamOverride) {
		result.Error = "Unverified"
		return result, nil
	}
	snapshot, err := p.Group(r.retry.Ctx, group)
	if err != nil {
		result.Error = "Parameter is not supported"
		if !errors.Is(err, model.ErrParameterCapabilityUnsupported) {
			result.Error = "Operation failed"
		}
		return result, nil
	}
	result.Admitted = true
	result.Normalized = simulationParameters(snapshot.SelectionBody, p.PublicModel)
	checker := relayparam.NewSelectionCapabilityChecker(snapshot.SelectionBody, &p.OriginalSize)
	for _, id := range r.ids {
		if !slices.Contains(r.sources.Groups[id], group) {
			continue
		}
		if p.UserID > 0 {
			allowed, err := r.retry.ModelRoutingPoolAllows(group, id)
			if err != nil {
				return result, err
			}
			if !allowed {
				continue
			}
		}
		candidate := ParameterPolicyCandidate{ChannelID: id}
		if r.legacy != nil {
			r.simulateLegacy(&candidate, group)
		}
		r.simulateChannel(&candidate, snapshot, checker)
		result.Channels = append(result.Channels, candidate)
	}
	return result, nil
}

// Every attempt owns its header map and override state. A legacy header edit,
// a failed validation or a previous candidate must not affect the next one.
func (r *policySimulationRun) relayInfo(group string, id int, ch model.ChannelParameterPolicy) *relaycommon.RelayInfo {
	p := r.policy
	return &relaycommon.RelayInfo{
		UserId: p.UserID, UserGroup: p.userGroup, TokenGroup: p.tokenGroup, UsingGroup: group,
		OriginModelName: p.PublicModel, PublicModelName: p.PublicModel, RequestURLPath: p.path,
		RequestHeaders: map[string]string{"Content-Type": gin.MIMEJSON},
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelId: id, ChannelType: r.sources.Channels[id].ChannelType,
			ParameterMediaSupportOnly: ch.PolicyVersion == 2 && p.Release.SupportOnlyMedia(),
			UpstreamModelName:         hostreasoning.BaseModelName(ch.UpstreamModel),
			ParamOverride:             ch.ParamOverride,
			ChannelOtherSettings:      dto.ChannelOtherSettings{PolicyVersion: ch.PolicyVersion, ParameterCapabilities: ch.ParameterCapabilities},
		},
	}
}

func (r *policySimulationRun) simulateLegacy(candidate *ParameterPolicyCandidate, group string) {
	id := candidate.ChannelID
	old, ok := r.legacy.Channels[id]
	if !ok || r.sources.FixedBody[id] || r.sources.CrossProtocol[id] || r.sources.Channels[id].ChannelType == constant.ChannelTypeTaskPlugin {
		return
	}
	p := r.policy
	user := r.legacy.UserPolicy(p.UserID, group, p.PublicModel)
	rules := r.legacy.Model.ParameterCapabilities.Resolve(p.PublicModel)
	if rules == nil {
		rules = make(map[string]dto.ParameterCapability)
	}
	upstream := hostreasoning.BaseModelName(old.UpstreamModel)
	maps.Copy(rules, old.ParameterCapabilities.Resolve(upstream))
	userRules := user.ResolvedCapabilities()
	maps.Copy(rules, userRules)
	old.ParameterCapabilities = &dto.ParameterCapabilityConfig{Defaults: rules}
	var userOps map[string]any
	if user != nil {
		userOps = user.ParamOverride
	}
	old.ParamOverride = model.MergeOverrideLayers(r.legacy.Model.ParamOverride, old.ParamOverride, userOps)
	if old.ParameterCapabilities.HasMediaTransforms(upstream) || simulationNeedsExternalState(old.ParamOverride) {
		return
	}
	original := p.originalFields
	eligible := relayparam.CheckSelectionCapabilitiesWithBodySize(original, &p.OriginalSize, old.ParameterCapabilities, upstream) == nil
	candidate.LegacyEligible = &eligible
	if !eligible {
		return
	}
	info := r.relayInfo(group, id, old)
	info.HasUserParameterCapabilities = len(userRules) != 0
	if r.sources.PassThrough[id] {
		if info.CheckFixedRequestBody(original, gin.MIMEJSON) == nil {
			candidate.LegacyFinal = simulationParameters(original, p.PublicModel)
		}
		return
	}
	if gjson.GetBytes(original, "model").Exists() {
		var err error
		original, err = sjson.SetBytes(original, "model", upstream)
		if err != nil {
			candidate.LegacyEligible = nil
			return
		}
	}
	if out, err := relaycommon.ApplyRequestPoliciesWithRelayInfo(original, info); err == nil {
		candidate.LegacyFinal = simulationParameters(out, upstream)
	}
}

func (r *policySimulationRun) simulateChannel(candidate *ParameterPolicyCandidate, snapshot *GroupRequestSnapshot, checker *relayparam.SelectionCapabilityChecker) {
	id := candidate.ChannelID
	ch := r.policy.Release.Channels[id]
	upstream := hostreasoning.BaseModelName(ch.UpstreamModel)
	if r.policy.Release.SupportOnlyMedia() {
		candidate.Eligible = checker.CheckSupportOnlyV2(ch.ParameterCapabilities, upstream) == nil
	} else {
		candidate.Eligible = checker.CheckV2(ch.ParameterCapabilities, upstream) == nil
	}
	fixed := ch.NormalizedPassThrough || r.sources.PassThrough[id]
	switch {
	case !candidate.Eligible:
		candidate.Error = "Parameter is not supported"
		candidate.Verified = true
		return
	case fixed && (relaycommon.HasBodyOverrideV2(ch.ParamOverride) || !ch.NormalizedPassThrough && snapshot.rewritesBody):
		candidate.Eligible = false
		candidate.Error = "Invalid parameters"
		candidate.Verified = true
		return
	case r.sources.FixedBody[id] || r.sources.Channels[id].ChannelType == constant.ChannelTypeTaskPlugin ||
		!fixed && r.sources.CrossProtocol[id] || ch.ParameterCapabilities.HasMediaTransforms(upstream) || simulationNeedsExternalState(ch.ParamOverride):
		candidate.Error = "Unverified"
		return
	}
	outbound := snapshot.SelectionBody
	displayModel := r.policy.PublicModel
	if !fixed && gjson.GetBytes(outbound, "model").Exists() {
		var err error
		outbound, err = sjson.SetBytes(outbound, "model", upstream)
		if err != nil {
			candidate.Error = "Operation failed"
			return
		}
		displayModel = upstream
	}
	info := r.relayInfo(snapshot.Group, id, ch)
	final, err := relaycommon.ApplyParamOverrideV2(outbound, ch.ParamOverride, info, true, nil)
	if err == nil {
		err = info.CheckChannelPolicyResultV2(outbound, final)
	}
	candidate.Verified = true
	if err != nil {
		candidate.Error = "Parameter is not supported"
		return
	}
	candidate.Final = simulationParameters(final, displayModel)
}

// A first-attempt JSON example has no client headers beyond Content-Type,
// retry history or downloaded media. Never resolve these from the admin call.
func simulationNeedsExternalState(override map[string]any) bool {
	raw, ok := override["operations"]
	if !ok {
		return false
	}
	var ops []relaycommon.ParamOperation
	data, err := common.Marshal(raw)
	if err != nil || common.Unmarshal(data, &ops) != nil {
		return true
	}
	for _, op := range ops {
		switch op.Mode {
		case "convert_media", "pass_headers", "move_header", "copy_header":
			return true
		case "copy_from_header":
			if !strings.EqualFold(op.From, "content-type") {
				return true
			}
		case "sync_fields":
			if strings.HasPrefix(op.From, "header:") || strings.HasPrefix(op.To, "header:") {
				return true
			}
		}
		for _, condition := range op.Conditions {
			for _, path := range []string{condition.Path, condition.ValuePath} {
				root, _, _ := strings.Cut(path, ".")
				switch root {
				case "request_headers":
					if path != "request_headers.content-type" {
						return true
					}
				case "retry", "retry_index", "is_retry", "header_override", "channel_name":
					return true
				default:
					if strings.HasPrefix(root, "last_error") {
						return true
					}
				}
			}
		}
	}
	return false
}

// Even a named scalar can contain arbitrary text copied from a prompt. Only
// display actual numbers/booleans and known values for each string field.
func simulationParameters(data []byte, expectedModel string) map[string]any {
	fields := make(map[string]any)
	for _, path := range []string{"temperature", "top_p", "top_k", "max_tokens", "max_completion_tokens", "max_output_tokens", "n", "seed", "seconds", "duration", "generationConfig.temperature"} {
		if v := gjson.GetBytes(data, path); v.Type == gjson.Number && !math.IsInf(v.Num, 0) {
			fields[path] = v.Num
		}
	}
	if v := gjson.GetBytes(data, "stream"); v.Type == gjson.True || v.Type == gjson.False {
		fields["stream"] = v.Bool()
	}
	if v := gjson.GetBytes(data, "model"); v.Type == gjson.String && v.Str == expectedModel && !migrationSensitiveValue(v.Str) {
		fields["model"] = v.Str
	}
	for path, allowed := range simulationStringValues {
		if v := gjson.GetBytes(data, path); v.Type == gjson.String && slices.Contains(allowed, v.Str) {
			fields[path] = v.Str
		}
	}
	return fields
}

var simulationStringValues = map[string][]string{
	"quality":          {"auto", "low", "medium", "high", "standard", "hd"},
	"size":             {"auto", "256x256", "512x512", "1024x1024", "1024x1536", "1536x1024", "1024x1792", "1792x1024"},
	"resolution":       {"360p", "480p", "540p", "720p", "768p", "1080p", "1440p", "2160p", "2k", "2K", "4k", "4K", "8k", "8K"},
	"reasoning_effort": {"none", "minimal", "low", "medium", "high", "xhigh"},
	"reasoning.effort": {"none", "minimal", "low", "medium", "high", "xhigh"},
	"service_tier":     {"auto", "default", "flex", "priority", "scale"},
}
