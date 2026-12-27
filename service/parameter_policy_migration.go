package service

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	hostreasoning "github.com/QuantumNous/new-api/setting/reasoning"
)

type ParameterPolicyMigration struct {
	Sources  *model.ParameterPolicySources `json:"sources"`
	Active   *model.ParameterPolicyRelease `json:"active,omitempty"`
	Draft    model.ParameterPolicyRelease  `json:"draft"`
	Risk     string                        `json:"risk"`
	Findings []ParameterPolicyFinding      `json:"findings"`
}

type ParameterPolicyFinding struct {
	Risk   string `json:"risk"`
	Scope  string `json:"scope"`
	Path   string `json:"path,omitempty"`
	Reason string `json:"reason"`
	Before any    `json:"before,omitempty"`
	After  any    `json:"after,omitempty"`
}

func (m *ParameterPolicyMigration) finding(risk, scope, path, reason string) {
	if risk == "red" || risk == "yellow" && m.Risk == "green" {
		m.Risk = risk
	}
	m.Findings = append(m.Findings, ParameterPolicyFinding{Risk: risk, Scope: scope, Path: path, Reason: reason})
}

// ValidateParameterPolicyDraft is shared by simulation and publication.
// It reads target account groups directly, without loading credentials or
// initializing caches. An obsolete tuple may be retained as an explicit reset
// with its source revision, but cannot receive new rules.
func ValidateParameterPolicyDraft(sources *model.ParameterPolicySources, draft *model.ParameterPolicyRelease) error {
	if !draft.SupportOnlyMedia() {
		return errors.New("Invalid parameters")
	}
	if err := sources.ValidateRelease(draft); err != nil {
		return err
	}
	if draft.Revision != "" && draft.Revision != sources.ActiveRevision {
		return model.ErrParameterPolicyConflict
	}
	if err := draft.Validate(); err != nil {
		return err
	}
	for _, rule := range sources.AffinityRules {
		if len(rule.ParamOverrideTemplate) > 0 && matchAnyRegexCached(rule.ModelRegex, sources.Model.Model) &&
			!compatibleMediaTemplate(sources, draft, rule.ParamOverrideTemplate) {
			return errors.New("Review matching affinity templates.")
		}
	}
	data, err := common.Marshal(draft)
	if err != nil {
		return err
	}
	var review ParameterPolicyMigration
	var copy model.ParameterPolicyRelease
	if err := common.Unmarshal(data, &copy); err != nil {
		return err
	}
	review.sanitize(&copy, "")
	if review.Risk == "red" {
		return errors.New("Sensitive policy values were omitted.")
	}
	if len(draft.Users) == 0 {
		return nil
	}
	groups := make(map[string]bool)
	for _, names := range sources.Groups {
		for _, group := range names {
			groups[group] = true
		}
	}
	ids := make([]int, 0, len(draft.Users))
	for id, rules := range draft.Users {
		for _, rule := range rules {
			if rule.Revision != "" && rule.Empty() {
				continue
			}
			if !groups[rule.RoutingGroup] {
				return errors.New("Invalid parameters")
			}
			ids = append(ids, id)
			break
		}
	}
	if len(ids) == 0 {
		return nil
	}
	var users []model.User
	if err := model.DB.Select("id", "group").Where("id IN ?", ids).Find(&users).Error; err != nil {
		return err
	}
	if len(users) != len(ids) {
		return errors.New("Invalid parameters")
	}
	for _, user := range users {
		usable := GetUserUsableGroups(user.Group)
		for _, rule := range draft.Users[user.Id] {
			if rule.Revision != "" && rule.Empty() {
				continue
			}
			if _, allowed := usable[rule.RoutingGroup]; !allowed || !groups[rule.RoutingGroup] {
				return errors.New("Invalid parameters")
			}
		}
	}
	return nil
}

// AnalyzeParameterPolicyMigration works on a fresh copy every time. Preserve
// edits made in an existing release while its reviewed inputs are current.
// If those inputs changed, rebuild from V1 and require a new review.
func AnalyzeParameterPolicyMigration(sources *model.ParameterPolicySources) (*ParameterPolicyMigration, error) {
	if sources == nil {
		return nil, errors.New("missing parameter policy sources")
	}
	m := &ParameterPolicyMigration{Risk: "green", Findings: []ParameterPolicyFinding{}, Sources: &model.ParameterPolicySources{}}
	raw, err := common.Marshal(sources)
	if err != nil {
		return nil, err
	}
	if err := common.Unmarshal(raw, m.Sources); err != nil {
		return nil, err
	}
	original := model.ParameterPolicyRelease{Model: m.Sources.Model, Users: m.Sources.Users, Channels: m.Sources.Channels}
	m.sanitize(&original, "")
	m.Sources.Model = original.Model
	original.SourceDigest, original.UserID = sources.SourceDigest, sources.UserID
	if sources.ActiveRevision != "" {
		m.Active, err = model.GetParameterPolicyRevision(sources.ActiveRevision)
		if err != nil {
			return nil, err
		}
		if m.Active.UserID != sources.UserID || m.Active.Model.Model != sources.Model.Model {
			return nil, model.ErrParameterPolicyConflict
		}
		m.sanitize(m.Active, "active/")
		if m.Active.SourceDigest == sources.SourceDigest {
			original = *m.Active
		}
		if !m.Active.SupportOnlyMedia() {
			m.finding("yellow", "release", "", "Review the migration of the active V2 media policy.")
		}
	}
	// Report, editable draft and live configuration must never share maps.
	// Clone only the sanitized configuration, even if publication is blocked.
	raw, err = common.Marshal(original)
	if err != nil {
		return nil, err
	}
	if err := common.Unmarshal(raw, &m.Draft); err != nil {
		return nil, err
	}
	m.Draft.MediaMode = model.ParameterMediaSupportOnly
	if len(sources.Channels) == 0 {
		m.finding("red", "model", "", "No reachable channels were found.")
	}
	if original.Revision != "" {
		if !original.SupportOnlyMedia() {
			m.upgradeV2Media()
		}
		m.checkProposal(sources)
		return m, nil
	}
	m.convertPublic("model", &m.Draft.Model)
	for _, id := range slices.Sorted(maps.Keys(m.Draft.Users)) {
		for i := range m.Draft.Users[id] {
			policy := &m.Draft.Users[id][i]
			m.convertPublic(migrationUserScope(id, *policy), &policy.ModelRequestPolicy)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(m.Draft.Channels)) {
		scope := fmt.Sprintf("channel:%d", id)
		channel := m.Draft.Channels[id]
		if channel.PolicyVersion != 0 && channel.PolicyVersion != 1 {
			m.finding("red", scope, "", "This policy version cannot be migrated.")
		}
		channel.PolicyVersion = 2
		name := hostreasoning.BaseModelName(channel.UpstreamModel)
		channel.ParamOverride = m.convertRules(scope, name, true, channel.ParameterCapabilities, channel.ParamOverride)
		m.Draft.Channels[id] = channel
		m.compareChannel(id, scope, name, channel)
	}
	m.checkProposal(sources)
	return m, nil
}

// The live affinity template prepends operations. A template and a channel
// can each be valid on their own while jointly converting the same input.
func compatibleMediaTemplate(sources *model.ParameterPolicySources, draft *model.ParameterPolicyRelease, template map[string]any) bool {
	templateMedia := relaycommon.HasMediaOverrideV2(template)
	for id, ch := range draft.Channels {
		if !templateMedia && !relaycommon.HasMediaOverrideV2(ch.ParamOverride) {
			continue
		}
		if sources.PassThrough[id] || sources.FixedBody[id] || ch.NormalizedPassThrough {
			return false
		}
		merged := mergeChannelOverride(ch.ParamOverride, template)
		if relaycommon.ValidateSupportOnlyOverrideV2(merged, true) != nil {
			return false
		}
		if sources.Channels[id].ChannelType == constant.ChannelTypeTaskPlugin &&
			relaycommon.ValidateDeferredMediaOverridesV2(merged, hostreasoning.BaseModelName(ch.UpstreamModel)) != nil {
			return false
		}
	}
	return true
}

func (m *ParameterPolicyMigration) checkProposal(sources *model.ParameterPolicySources) {
	for i, rule := range sources.AffinityRules {
		template := rule.ParamOverrideTemplate
		if len(template) == 0 || !matchAnyRegexCached(rule.ModelRegex, sources.Model.Model) {
			continue
		}
		risk := "yellow"
		if migrationSensitiveValue(template) ||
			relaycommon.HasBodyOverrideV2(template) && relaycommon.ValidateSupportOnlyOverrideV2(template, true) != nil ||
			!compatibleMediaTemplate(sources, &m.Draft, template) {
			risk = "red"
		}
		m.finding(risk, fmt.Sprintf("affinity:%d", i+1), "", "Review matching affinity templates.")
	}
	for _, id := range slices.Sorted(maps.Keys(m.Draft.Channels)) {
		ch := m.Draft.Channels[id]
		if m.Sources.Channels[id].ChannelType == constant.ChannelTypeTaskPlugin && !m.Sources.FixedBody[id] &&
			relaycommon.ValidateDeferredMediaOverridesV2(ch.ParamOverride, hostreasoning.BaseModelName(ch.UpstreamModel)) != nil {
			m.finding("red", fmt.Sprintf("channel:%d", id), "", "This media rule cannot be migrated without changing its scope.")
		}
	}
	if err := m.Draft.Validate(); err != nil && m.Risk != "red" {
		m.finding("red", "release", "", "This draft cannot be published safely.")
	}
}

func migrationUserScope(id int, p model.UserRequestPolicy) string {
	return fmt.Sprintf("user:%d/%s/%s", id, p.RoutingGroup, p.Model)
}

func (m *ParameterPolicyMigration) convertPublic(scope string, p *model.ModelRequestPolicy) {
	if p.PolicyVersion != 0 && p.PolicyVersion != 1 {
		m.finding("red", scope, "", "This policy version cannot be migrated.")
	}
	p.PolicyVersion = 2
	if len(p.ParamOverride) > 0 {
		m.finding("yellow", scope, "", "Public rewrites now run before routing and pricing.")
	}
	p.ParamOverride = m.convertRules(scope, p.Model, false, p.ParameterCapabilities, p.ParamOverride)
}

// Resolve the V1 selector chain once for this specific release. An exact
// transform:none can cancel a wildcard action, and an inherited bound may
// have been replaced by a more specific declaration. Do not translate each
// layer into a separate, unconditionally executed operation.
func (m *ParameterPolicyMigration) convertRules(scope, name string, channel bool, config *dto.ParameterCapabilityConfig, override map[string]any) map[string]any {
	m.reviewOverrides(scope, override, channel)
	if config == nil {
		return override
	}
	resolved := config.Resolve(name)
	var delivery, media, corrections []any
	for _, path := range slices.Sorted(maps.Keys(resolved)) {
		rule := resolved[path]
		if !channel {
			m.finding("yellow", scope, path, "Review admission checks on the original request.")
		}
		if migrationBillingPath(path) {
			m.finding("yellow", scope, path, "Review billing quantities and pricing conditions.")
		}
		if channel && (dto.IsParameterMediaPath(path) || rule.Media != nil) {
			m.reviewMediaSupport(scope, path, rule, channel)
		}
		if rule.HasMediaTransform() && (rule.Supported == nil || *rule.Supported) &&
			(channel || rule.Transform == dto.ParameterTransformAudio && rule.Media == nil) {
			m.finding("yellow", scope, path, "Media conversion requires independent verification.")
			if rule.Media != nil {
				if rule.Transform != "" && rule.Transform != dto.ParameterTransformNone {
					m.finding("red", scope, path, "This media rule cannot be migrated without changing its scope.")
				}
				delivery = append(delivery, m.videoDelivery(scope, path, rule.Media))
			} else {
				op := map[string]any{"mode": "convert_media", "path": path, "target": "base64"}
				if format := rule.ImageTargetMIME(); format != "" {
					op["kind"], op["target"] = "image", format
					if len(rule.AcceptedFormats) > 0 {
						op["accepted_formats"] = rule.AcceptedFormats
					}
				} else {
					op["kind"] = strings.TrimSuffix(rule.Transform, "_url_to_base64")
				}
				media = append(media, op)
			}
		}
		if rule.OnViolation != dto.ParameterCapabilityActionClamp && rule.OnViolation != dto.ParameterCapabilityActionDrop {
			continue
		}
		op := map[string]any{"path": path}
		if rule.Min != nil {
			op["min"] = *rule.Min
		}
		if rule.Max != nil {
			op["max"] = *rule.Max
		}
		switch rule.OnViolation {
		case dto.ParameterCapabilityActionClamp:
			op["mode"] = "clamp"
			if len(rule.AllowedValues) > 0 || rule.Supported != nil && !*rule.Supported {
				m.finding("yellow", scope, path, "Review the admission range before enabling this rewrite.")
			}
			if channel {
				m.finding("green", scope, path, "Numeric bounds will be applied after channel overrides.")
			}
		case dto.ParameterCapabilityActionDrop:
			op["mode"] = "drop_invalid"
			if rule.Supported != nil && !*rule.Supported {
				op["supported"] = false
			}
			if len(rule.AllowedValues) > 0 {
				op["allowed_values"] = rule.AllowedValues
			}
			if len(op) == 2 {
				continue // No input can violate this optional declaration.
			}
			m.finding("green", scope, path, "Only invalid values will be removed.")
		}
		if !channel {
			m.finding("yellow", scope, path, "Review the admission range before enabling this rewrite.")
		} else if rule.ParticipateInSelection != nil && *rule.ParticipateInSelection {
			m.finding("green", scope, path, "Channel selection still runs before this rewrite.")
		}
		corrections = append(corrections, op)
	}
	m.stripLegacyActions(scope, config, resolved, channel)
	generated := slices.Concat(delivery, media, corrections)
	if len(generated) == 0 {
		return override
	}
	if override == nil {
		override = make(map[string]any)
	}
	operations, _ := override["operations"].([]any)
	for _, item := range generated {
		op := item.(map[string]any)
		if channel && len(config.Rules) > 0 {
			op["conditions"] = []any{map[string]any{"path": "upstream_model", "mode": "full", "value": name}}
		}
		operations = append(operations, op)
	}
	override["operations"] = operations
	return override
}

// A public revision can also serve model variants. Check every selector
// before stripping its old media fields, even if the base name missed it.
// A user declaration replaces the model's complete rule. An explicit reset
// with no support bit must still take ownership of that path.
func (m *ParameterPolicyMigration) stripLegacyActions(scope string, config *dto.ParameterCapabilityConfig, resolved map[string]dto.ParameterCapability, channel bool) {
	if !channel {
		patternBans := make(map[string]bool)
		layers := make([]dto.ModelParameterCapabilityRule, 1, len(config.Rules)+1)
		layers[0].Parameters = config.Defaults
		for i, layer := range append(layers, config.Rules...) {
			rules, selector := layer.Parameters, layer.Selector
			var exact map[string]dto.ParameterCapability
			for _, path := range slices.Sorted(maps.Keys(rules)) {
				rule := rules[path]
				if !dto.IsParameterMediaPath(path) && rule.Media == nil && !rule.HasMediaTransform() {
					continue
				}
				if rule.Media != nil || rule.HasMediaTransform() && rule.Transform != dto.ParameterTransformAudio {
					m.finding("red", scope, path, "This media rule cannot be migrated without changing its scope.")
				}
				if !dto.IsParameterMediaPath(path) && rule.Media == nil {
					continue
				}
				m.reviewMediaSupport(scope, path, rule, false)
				if rule.Supported != nil {
					if !*rule.Supported && selector.Type == dto.ParameterCapabilitySelectorPattern {
						patternBans[path] = true
					}
					continue
				}
				if _, hasDefault := config.Defaults[path]; scope == "model" || i > 0 && hasDefault {
					continue
				}
				if selector.Type == dto.ParameterCapabilitySelectorExact {
					if exact == nil {
						exact = config.Resolve(strings.TrimSpace(selector.Value))
					}
					if exact[path].Supported != nil {
						continue
					}
				}
				if selector.Type == dto.ParameterCapabilitySelectorPattern && patternBans[path] {
					// Introducing true could undo an earlier matching false.
					m.finding("red", scope, path, "This media rule cannot be migrated without changing its scope.")
					continue
				}
				rule.Supported = new(true)
				rules[path] = rule
			}
		}
	}
	stripLegacyLayer(config.Defaults, resolved, channel)
	for i := range config.Rules {
		stripLegacyLayer(config.Rules[i].Parameters, resolved, channel)
	}
}

func stripLegacyLayer(rules, resolved map[string]dto.ParameterCapability, channel bool) {
	for path, rule := range rules {
		if dto.IsParameterMediaPath(path) || rule.Media != nil {
			// Do not widen a path-specific declaration to the whole modality.
			// An action without a support bit must not undo an inherited ban.
			if rule.Supported == nil {
				delete(rules, path)
			} else {
				rules[path] = dto.ParameterCapability{Supported: rule.Supported}
			}
			continue
		}
		rule.OnViolation, rule.Transform, rule.AcceptedFormats = "", "", nil
		if !channel {
			rule.ParticipateInSelection = nil
			// The old correction target is not an admission bound. Do not
			// invent a wider range or reject values before they are corrected.
			switch resolved[path].OnViolation {
			case dto.ParameterCapabilityActionClamp:
				rule.Min, rule.Max = nil, nil
			case dto.ParameterCapabilityActionDrop:
				rule.Supported, rule.Min, rule.Max, rule.AllowedValues = nil, nil, nil, nil
			}
		}
		rules[path] = rule
	}
}

func (m *ParameterPolicyMigration) reviewMediaSupport(scope, path string, rule dto.ParameterCapability, channel bool) {
	// A legacy video constraint on Messages source only saw video blocks.
	// A bare boolean there could forbid images as well (and vice versa).
	shared := strings.HasSuffix(path, ".source") || strings.HasSuffix(path, ".inlineData") ||
		strings.HasSuffix(path, ".inline_data") || strings.HasSuffix(path, ".fileData") || strings.HasSuffix(path, ".file_data")
	if rule.Min != nil || rule.Max != nil || len(rule.AllowedValues) != 0 ||
		shared && rule.Supported != nil && !*rule.Supported ||
		rule.Required != nil && *rule.Required || rule.NonEmpty != nil && *rule.NonEmpty ||
		rule.SelectionPath != "" && rule.SelectionPath != path ||
		rule.OnViolation == dto.ParameterCapabilityActionClamp || rule.OnViolation == dto.ParameterCapabilityActionDrop {
		m.finding("red", scope, path, "This media rule cannot be migrated without changing its scope.")
	}
	if channel && rule.Supported != nil && !*rule.Supported && (rule.ParticipateInSelection == nil || !*rule.ParticipateInSelection) {
		m.finding("yellow", scope, path, "Image and video support is checked before channel selection.")
	}
}

func (m *ParameterPolicyMigration) videoDelivery(scope, path string, media *dto.MediaCapability) map[string]any {
	m.finding("yellow", scope, path, "Media delivery limits move to the selected channel’s overrides.")
	// Legacy forms often saved both toggles even with only one allowed
	// format. The old planner never converted to a disabled target.
	delivery := dto.MergeMediaCapability(nil, media)
	if allowed := delivery.Formats["url"].Supported; allowed == nil || !*allowed {
		delivery.Conversions.Base64ToURL = nil
	}
	if allowed := delivery.Formats["base64"].Supported; allowed == nil || !*allowed {
		delivery.Conversions.URLToBase64 = nil
	}
	// Operations are untyped JSON. Use the same map representation as a
	// submitted draft so the revision digest survives archive round trips.
	var fields map[string]any
	data, err := common.Marshal(delivery)
	if err != nil || common.Unmarshal(data, &fields) != nil {
		m.finding("red", scope, path, "This draft cannot be published safely.")
	}
	return map[string]any{"mode": "convert_media", "kind": "video", "target": "auto", "path": path, "delivery": fields}
}

// Old V2 releases already contain ordered ordinary overrides and separate
// admission limits. Re-running the V1 converter would change those rules.
func (m *ParameterPolicyMigration) upgradeV2Media() {
	p := &m.Draft.Model
	m.upgradeMediaRules("model", p.Model, false, p.ParameterCapabilities, p.ParamOverride)
	for _, id := range slices.Sorted(maps.Keys(m.Draft.Users)) {
		for _, user := range m.Draft.Users[id] {
			m.upgradeMediaRules(migrationUserScope(id, user), user.Model, false, user.ParameterCapabilities, user.ParamOverride)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(m.Draft.Channels)) {
		scope := fmt.Sprintf("channel:%d", id)
		ch := m.Draft.Channels[id]
		name := hostreasoning.BaseModelName(ch.UpstreamModel)
		ch.ParamOverride = m.upgradeMediaRules(scope, name, true, ch.ParameterCapabilities, ch.ParamOverride)
		m.Draft.Channels[id] = ch
		if (m.Sources.FixedBody[id] || m.Sources.PassThrough[id] || ch.NormalizedPassThrough) && relaycommon.HasBodyOverrideV2(ch.ParamOverride) {
			m.finding("red", scope, "", "This media rule cannot be migrated without changing its scope.")
		}
	}
}

func (m *ParameterPolicyMigration) upgradeMediaRules(scope, name string, channel bool, config *dto.ParameterCapabilityConfig, override map[string]any) map[string]any {
	if !channel && relaycommon.ValidateSupportOnlyOverrideV2(override, false) != nil {
		m.finding("red", scope, "", "This media rule cannot be migrated without changing its scope.")
	}
	if config == nil {
		return override
	}
	resolved := config.Resolve(name)
	if !channel {
		m.stripLegacyActions(scope, config, resolved, false)
		return override
	}
	var paths []string
	for _, path := range slices.Sorted(maps.Keys(resolved)) {
		rule := resolved[path]
		if !dto.IsParameterMediaPath(path) && rule.Media == nil {
			continue
		}
		m.reviewMediaSupport(scope, path, rule, channel)
		if rule.Media == nil || rule.Supported != nil && !*rule.Supported {
			continue
		}
		paths = append(paths, path)
	}
	if len(paths) > 0 {
		// Only this revision's pinned upstream model is reachable. Use the old
		// compiler to resolve its conditions. Never simulate a client request.
		projected, err := relaycommon.MediaDeliveryConfigV2(config, name, override)
		matches, matchErr := relaycommon.MatchVideoOverrideV2(override, name)
		if err != nil || matchErr != nil {
			m.finding("red", scope, "", "This media rule cannot be migrated without changing its scope.")
			return override
		}
		rules := projected.Resolve(name)
		ops, _ := override["operations"].([]any)
		converted := make([]any, 0, len(ops)+len(paths))
		previous := make(map[string]int)
		for i, raw := range ops {
			op, _ := raw.(map[string]any)
			path, _ := op["path"].(string)
			matched, video := matches[i]
			if !video || !slices.Contains(paths, path) {
				converted = append(converted, raw)
				continue
			}
			if !matched {
				// These conditions only depend on the immutable upstream
				// model. Retain the original operation in its old archive.
				continue
			}
			if j, exists := previous[path]; exists {
				// Only adjacent unconditional operations formed one fallback
				// in the old runtime. Never collapse an intervening write.
				prior := ops[j].(map[string]any)
				if i != j+1 || migrationConditional(prior) || migrationConditional(op) {
					m.finding("red", scope, path, "This media rule cannot be migrated without changing its scope.")
				}
			} else {
				operation := m.videoDelivery(scope, path, rules[path].Media)
				for _, key := range []string{"conditions", "logic", "description"} {
					if value, ok := op[key]; ok {
						operation[key] = value
					}
				}
				converted = append(converted, operation)
			}
			previous[path] = i
		}
		for _, path := range paths {
			if _, exists := previous[path]; exists {
				continue
			}
			// No explicit conversion existed. Preserve native format/size
			// validation without enabling a new conversion direction.
			op := m.videoDelivery(scope, path, rules[path].Media)
			if len(config.Rules) > 0 {
				op["conditions"] = []any{map[string]any{"path": "upstream_model", "mode": "full", "value": name}}
			}
			converted = append(converted, op)
		}
		if override == nil {
			override = make(map[string]any)
		}
		override["operations"] = converted
	}
	m.stripLegacyActions(scope, config, resolved, channel)
	return override
}

func migrationConditional(op map[string]any) bool {
	if conditions, ok := op["conditions"].([]any); ok {
		return len(conditions) != 0
	}
	return op["conditions"] != nil
}

// A nil value means the resulting value depends on the original request or
// a condition. Report only unconditional, non-sensitive scalar assignments.
func migrationWrites(override map[string]any) map[string]any {
	writes := make(map[string]any)
	for key, value := range override {
		if key != "operations" {
			writes[key] = value
		}
	}
	ops, _ := override["operations"].([]any)
	for _, raw := range ops {
		op, _ := raw.(map[string]any)
		mode, _ := op["mode"].(string)
		path, _ := op["path"].(string)
		from, _ := op["from"].(string)
		to, _ := op["to"].(string)
		switch mode {
		case "return_error", "set_header", "delete_header", "move_header", "copy_header", "pass_headers":
			continue
		case "copy":
			writes[to] = nil
		case "move", "sync_fields":
			writes[strings.TrimPrefix(from, "body:")] = nil
			writes[strings.TrimPrefix(to, "body:")] = nil
		default:
			writes[path] = nil
			if mode == "set" && op["keep_origin"] != true && op["conditions"] == nil {
				writes[path] = op["value"]
			}
		}
	}
	return writes
}

func (m *ParameterPolicyMigration) reviewOverrides(scope string, override map[string]any, channel bool) {
	if len(override) == 0 {
		return
	}
	writes := migrationWrites(override)
	for _, path := range slices.Sorted(maps.Keys(writes)) {
		if migrationBillingPath(path) {
			m.finding("red", scope, path, "Review billing quantities and pricing conditions.")
		}
	}
	ops, _ := override["operations"].([]any)
	for _, raw := range ops {
		op, _ := raw.(map[string]any)
		mode, _ := op["mode"].(string)
		path, _ := op["path"].(string)
		if strings.Contains(mode, "header") || mode == "sync_fields" {
			// A supported operation stays atomic. Scope-invalid or unsafe
			// dependencies are rejected by the compiler below.
			m.finding("yellow", scope, path, "Review request header dependencies.")
		}
		if op["conditions"] != nil || mode == "move" || mode == "copy" || mode == "prune_objects" {
			m.finding("yellow", scope, path, "Review conditional or multi-target operations.")
		}
		if mode == "clamp" || mode == "drop_invalid" || mode == "convert_media" {
			m.finding("red", scope, path, "This policy version cannot be migrated.")
		}
	}
	if err := relaycommon.ValidateParamOverrideV2(override, channel); err != nil {
		reason := "This draft cannot be published safely."
		if strings.Contains(err.Error(), "unavailable at this stage") {
			reason = "This operation depends on the channel or a retry."
		}
		m.finding("red", scope, "", reason)
	}
}

func (m *ParameterPolicyMigration) compareChannel(id int, scope, name string, channel model.ChannelParameterPolicy) {
	writes := migrationWrites(channel.ParamOverride)
	original := m.Sources.Channels[id].ParameterCapabilities.Resolve(name)
	defaults := migrationWrites(m.Draft.Model.ParamOverride)
	chanRules := channel.ParameterCapabilities.Resolve(name)
	modelRules := m.Draft.Model.ResolvedCapabilities()
	for _, path := range slices.Sorted(maps.Keys(chanRules)) {
		if _, ok := modelRules[path]; ok {
			m.finding("yellow", scope, path, "Channel and public constraints now apply independently.")
		}
	}
	for _, path := range slices.Sorted(maps.Keys(writes)) {
		if _, ok := defaults[path]; ok {
			m.finding("yellow", scope, path, "Public rewrites now run before routing and pricing.")
		}
	}
	hasPublicRewrite := relaycommon.HasBodyOverrideV2(m.Draft.Model.ParamOverride)
	for _, uid := range slices.Sorted(maps.Keys(m.Draft.Users)) {
		for index, user := range m.Draft.Users[uid] {
			if groups := m.Sources.Groups[id]; len(groups) != 0 && !slices.Contains(groups, user.RoutingGroup) {
				continue
			}
			target := scope + "/" + migrationUserScope(uid, user)
			// V1 user rules replaced the complete channel rule, including
			// any transform. Moving that transform onto the shared channel
			// would silently enable it for users who opted out.
			previous := m.Sources.Users[uid][index].ResolvedCapabilities()
			for _, path := range slices.Sorted(maps.Keys(previous)) {
				before, oldUser := original[path], previous[path]
				if before.HasMediaTransform() && before.Transform != dto.ParameterTransformAudio &&
					(before.Supported == nil || *before.Supported) && (oldUser.Supported == nil || *oldUser.Supported) {
					m.finding("red", target, path, "This media rule cannot be migrated without changing its scope.")
				}
			}
			userRules := user.ResolvedCapabilities()
			for _, path := range slices.Sorted(maps.Keys(userRules)) {
				if _, ok := chanRules[path]; ok {
					m.finding("yellow", target, path, "Channel and public constraints now apply independently.")
				}
			}
			hasPublicRewrite = hasPublicRewrite || relaycommon.HasBodyOverrideV2(user.ParamOverride)
			userWrites := migrationWrites(user.ParamOverride)
			for _, path := range slices.Sorted(maps.Keys(userWrites)) {
				after, conflict := writes[path]
				if !conflict {
					continue
				}
				m.finding("yellow", target, path, "Channel rewrites now run after user rewrites.")
				finding := &m.Findings[len(m.Findings)-1]
				if userWrites[path] != nil && after != nil {
					finding.Before, finding.After = migrationDisplayValue(path, userWrites[path]), migrationDisplayValue(path, after)
				}
			}
		}
	}
	if m.Sources.CrossProtocol[id] {
		m.finding("yellow", scope, "", "Review field names after protocol conversion.")
	}
	if m.Sources.FixedBody[id] {
		risk := "yellow"
		if relaycommon.HasBodyOverrideV2(channel.ParamOverride) {
			risk = "red"
		}
		m.finding(risk, scope, "", "This plugin requires a fixed request body.")
	}
	if m.Sources.PassThrough[id] {
		if hasPublicRewrite || relaycommon.HasBodyOverrideV2(channel.ParamOverride) {
			m.finding("red", scope, "", "Raw pass-through conflicts with body rewrites.")
		} else {
			m.finding("yellow", scope, "", "Review final validation on pass-through requests.")
		}
	}
}

func migrationDisplayValue(path string, value any) any {
	switch path {
	case "temperature", "top_p", "top_k", "min_p", "seed", "presence_penalty", "frequency_penalty",
		"reasoning_effort", "reasoning.effort", "service_tier", "verbosity", "stream":
		switch value.(type) {
		case string, bool, float64:
			return value
		}
	}
	return nil
}

var migrationKeySeparators = strings.NewReplacer("_", "", "-", "")

func migrationBillingPath(path string) bool {
	for part := range strings.SplitSeq(path, ".") {
		switch migrationKeySeparators.Replace(strings.ToLower(part)) {
		case "n", "maxtokens", "maxcompletiontokens", "maxoutputtokens", "maxtokenstosample",
			"seconds", "duration", "durationseconds", "resolution", "quality", "size", "servicetier",
			"batchsize", "batchcount", "imagecount", "numimages", "samplecount":
			return true
		}
	}
	return false
}

// A report is an editable configuration export. Remove a sensitive object as
// a whole and block publication, rather than ever treating a redacted string
// as a deployable credential or a replacement for private request content.
func (m *ParameterPolicyMigration) sanitize(p *model.ParameterPolicyRelease, prefix string) {
	p.Model.HeaderOverride, p.Model.ResponseHeaderOverride, p.Model.ResponseBodyOverride = nil, nil, nil
	m.sanitizeBody(prefix+"model", &p.Model.ParameterCapabilities, &p.Model.ParamOverride)
	for _, id := range slices.Sorted(maps.Keys(p.Users)) {
		for i := range p.Users[id] {
			user := &p.Users[id][i]
			user.HeaderOverride, user.ResponseHeaderOverride, user.ResponseBodyOverride = nil, nil, nil
			m.sanitizeBody(prefix+migrationUserScope(id, *user), &user.ParameterCapabilities, &user.ParamOverride)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(p.Channels)) {
		channel := p.Channels[id]
		m.sanitizeBody(prefix+fmt.Sprintf("channel:%d", id), &channel.ParameterCapabilities, &channel.ParamOverride)
		p.Channels[id] = channel
	}
}

func (m *ParameterPolicyMigration) sanitizeBody(scope string, cfg **dto.ParameterCapabilityConfig, override *map[string]any) {
	if migrationSensitiveValue(*override) {
		*override = nil
		m.finding("red", scope, "", "Sensitive policy values were omitted.")
	}
	if *cfg == nil {
		return
	}
	layers := []map[string]dto.ParameterCapability{(*cfg).Defaults}
	for _, rule := range (*cfg).Rules {
		if migrationSensitiveValue(rule.Name) || migrationSensitiveValue(rule.Selector.Value) {
			*cfg = nil
			m.finding("red", scope, "", "Sensitive policy values were omitted.")
			return
		}
		layers = append(layers, rule.Parameters)
	}
	for _, layer := range layers {
		for path, rule := range layer {
			for _, value := range rule.AllowedValues {
				if migrationPrivatePath(path) || migrationSensitiveValue(value) {
					*cfg = nil
					m.finding("red", scope, "", "Sensitive policy values were omitted.")
					return
				}
			}
		}
	}
}

func migrationPrivatePath(path string) bool {
	if name, ok := strings.CutPrefix(path, "request_headers."); ok && relaycommon.PolicyReadableHeaderV2(name) {
		return false
	}
	for part := range strings.SplitSeq(path, ".") {
		key := migrationKeySeparators.Replace(strings.ToLower(strings.TrimSpace(part)))
		switch key {
		case "authorization", "proxyauthorization", "bearer", "xapikey", "apikey", "key", "accesstoken",
			"token", "tokenkey", "refreshtoken", "password", "privatekey", "secret", "cookie", "setcookie",
			"clientsecret", "credentials", "messages", "contents", "input", "prompt", "instructions", "system",
			"imageurl", "videourl", "audiourl", "inputaudio", "inlinedata", "b64json", "requestheaders":
			return true
		}
	}
	return false
}

func migrationSensitiveValue(value any) bool {
	switch v := value.(type) {
	case string:
		s := strings.ToLower(strings.TrimSpace(v))
		return len(s) > 512 || strings.Contains(s, "://") || strings.Contains(s, "base64,") ||
			strings.Contains(s, "bearer ") || strings.Contains(s, "-----begin ") || strings.Contains(s, "{api_key}") ||
			strings.Contains(s, "{client_header:") || strings.HasPrefix(s, "sk-") || strings.HasPrefix(s, "eyj") && strings.Count(s, ".") == 2
	case map[string]any:
		mode, _ := v["mode"].(string)
		path, _ := v["path"].(string)
		// A fixed affix is administrator configuration, not a captured
		// request. Its contents still undergo the ordinary secret scan.
		_, text := v["value"].(string)
		affix := text && (mode == "append" || mode == "prepend" || mode == "ensure_prefix" || mode == "ensure_suffix")
		if mode == "set_header" && (!text || !relaycommon.PolicyReadableHeaderV2(path)) || migrationPrivatePath(path) && !affix && (v["value"] != nil || mode == "replace" || mode == "regex_replace") {
			return true
		}
		for key, item := range v {
			if migrationPrivatePath(key) || migrationSensitiveValue(item) {
				return true
			}
		}
	case []any:
		return slices.ContainsFunc(v, migrationSensitiveValue)
	}
	return false
}
