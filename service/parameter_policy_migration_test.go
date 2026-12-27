package service

import (
	"crypto/sha256"
	"fmt"
	"slices"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/relayparam"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func migrationFixture(t *testing.T, body string) *model.ParameterPolicySources {
	t.Helper()
	var sources model.ParameterPolicySources
	require.NoError(t, common.UnmarshalJsonStr(body, &sources))
	return &sources
}

func TestParameterPolicyMigrationChannelCorrections(t *testing.T) {
	sources := migrationFixture(t, `{
		"model":{"model":"public"},
		"channels":{"17":{
			"upstream_model":"vendor-v2",
			"param_override":{"operations":[{"mode":"set","path":"temperature","keep_origin":true,"value":1.5}]},
			"parameter_capabilities":{
				"defaults":{"temperature":{"min":0,"max":2,"on_violation":"clamp","participate_in_selection":false},
					"reasoning_effort":{"allowed_values":["low","high"],"on_violation":"drop"},
					"items.*.disabled":{"supported":false,"on_violation":"drop"},
					"top_p":{"max":1,"on_violation":"reject"}},
				"rules":[
					{"selector":{"type":"pattern","value":"vendor-*"},"parameters":{"temperature":{"max":1.25}}},
					{"selector":{"type":"exact","value":"vendor-v2"},"parameters":{"temperature":{"max":1}}},
					{"selector":{"type":"exact","value":"other"},"parameters":{"top_k":{"max":2,"on_violation":"clamp"}}}
				]
			}
		}}
	}`)
	before, err := common.Marshal(sources)
	require.NoError(t, err)
	report, err := AnalyzeParameterPolicyMigration(sources)
	require.NoError(t, err)
	require.Equal(t, "green", report.Risk, report.Findings)
	require.NoError(t, report.Draft.Validate())
	second, err := AnalyzeParameterPolicyMigration(sources)
	require.NoError(t, err)
	assert.Equal(t, report, second)
	after, err := common.Marshal(sources)
	require.NoError(t, err)
	assert.Equal(t, before, after)
	policy := report.Draft.Channels[17]
	assert.Equal(t, 2, policy.PolicyVersion)
	assert.Len(t, policy.ParamOverride["operations"], 4)
	rules := policy.ParameterCapabilities.Resolve("vendor-v2")
	assert.Equal(t, new(false), rules["temperature"].ParticipateInSelection)
	assert.Empty(t, rules["temperature"].OnViolation)
	assert.Equal(t, new(1.0), rules["temperature"].Max)
	assert.Equal(t, "clamp", report.Sources.Channels[17].ParameterCapabilities.Defaults["temperature"].OnViolation)
	for _, tc := range []struct{ in, want string }{
		{`{}`, `{"temperature":1}`},
		{`{"temperature":0,"reasoning_effort":"low","top_k":9}`, `{"temperature":0,"reasoning_effort":"low","top_k":9}`},
		{`{"temperature":-1,"reasoning_effort":"bad","items":[{"disabled":0},{"disabled":false}]}`, `{"temperature":0,"items":[{},{}]}`},
		{`{"temperature":2,"reasoning_effort":"high"}`, `{"temperature":1,"reasoning_effort":"high"}`},
		{`{"temperature":false}`, ""},
		{`{"top_p":2}`, ""},
	} {
		for _, candidate := range []model.ChannelParameterPolicy{sources.Channels[17], policy} {
			info := &relaycommon.RelayInfo{OriginModelName: "public", ChannelMeta: &relaycommon.ChannelMeta{
				UpstreamModelName: candidate.UpstreamModel, ParamOverride: candidate.ParamOverride,
				ChannelOtherSettings: dto.ChannelOtherSettings{PolicyVersion: candidate.PolicyVersion, ParameterCapabilities: candidate.ParameterCapabilities},
			}}
			out, err := relaycommon.ApplyRequestPoliciesWithRelayInfo([]byte(tc.in), info)
			if tc.want == "" {
				assert.Error(t, err, tc.in)
				continue
			}
			require.NoError(t, err, tc.in)
			assert.JSONEq(t, tc.want, string(out))
		}
	}
	selection := sources.Channels[17].ParameterCapabilities.Defaults["temperature"]
	selection.ParticipateInSelection = new(true)
	sources.Channels[17].ParameterCapabilities.Defaults["temperature"] = selection
	updated, err := AnalyzeParameterPolicyMigration(sources)
	require.NoError(t, err)
	checker := relayparam.NewSelectionCapabilityChecker([]byte(`{"temperature":1.5}`), nil)
	assert.NoError(t, checker.CheckV2(policy.ParameterCapabilities, "vendor-v2"))
	assert.Error(t, checker.CheckV2(updated.Draft.Channels[17].ParameterCapabilities, "vendor-v2"))
}

func TestParameterPolicyMigrationPublicCorrectionsAndOwnership(t *testing.T) {
	sources := migrationFixture(t, `{
		"model":{"model":"public","parameter_capabilities":{"defaults":{
			"temperature":{"max":1,"on_violation":"clamp","participate_in_selection":false},
			"effort":{"allowed_values":["low","high"],"on_violation":"drop"}
		}}},
		"channels":{"8":{"upstream_model":"vendor"}}
	}`)
	report, err := AnalyzeParameterPolicyMigration(sources)
	require.NoError(t, err)
	assert.Equal(t, "yellow", report.Risk, report.Findings)
	p := report.Draft.PublicPolicy(7, "beta", "public")
	original := []byte(`{"temperature":1.5,"effort":"medium"}`)
	require.NoError(t, relayparam.CheckCapabilitiesV2(original, nil, p.ParameterCapabilities, "public"))
	out, err := relaycommon.ApplyParamOverrideV2(original, p.ParamOverride, &relaycommon.RelayInfo{OriginModelName: "public"}, false, nil)
	require.NoError(t, err)
	assert.JSONEq(t, `{"temperature":1}`, string(out))
	assert.Nil(t, p.ResolvedCapabilities()["temperature"].Max)
	sources = migrationFixture(t, `{
		"model":{"model":"public","param_override":{"temperature":1}},
		"users":{"7":[{"model":"public","routing_group":"alpha","revision":"previous","param_override":{"temperature":0.8}}]},
		"channels":{"8":{"upstream_model":"vendor","param_override":{"temperature":0.5}}}
	}`)
	report, err = AnalyzeParameterPolicyMigration(sources)
	require.NoError(t, err)
	assert.Equal(t, "yellow", report.Risk, report.Findings)
	assert.Equal(t, "previous", report.Draft.Users[7][0].Revision)
	assert.True(t, slices.ContainsFunc(report.Findings, func(finding ParameterPolicyFinding) bool {
		return finding.Path == "temperature" && finding.Before == 0.8 && finding.After == 0.5
	}), report.Findings)
	report.Draft.Users[7][0].ParamOverride["temperature"] = 0.3
	assert.Equal(t, 0.8, report.Sources.Users[7][0].ParamOverride["temperature"])
	assert.Equal(t, 0.8, sources.Users[7][0].ParamOverride["temperature"])
}

func TestParameterPolicyMigrationMediaIsScopedAndUnverified(t *testing.T) {
	sources := migrationFixture(t, `{
		"model":{"model":"public"},
		"channels":{"17":{"upstream_model":"vendor","parameter_capabilities":{
			"defaults":{"items.*.image_url":{"transform":"image_to_jpeg","accepted_formats":["image/webp"]},
				"items.*.video_url":{"media":{"kind":"video","formats":{"base64":{"supported":true,"max_media_bytes":512}},
					"conversions":{"url_to_base64":true}}}},
			"rules":[{"selector":{"type":"exact","value":"vendor"},"parameters":{
				"items.*.image_url":{"transform":"none"}
			}}]
		}}}
	}`)
	report, err := AnalyzeParameterPolicyMigration(sources)
	require.NoError(t, err)
	assert.Equal(t, "yellow", report.Risk, report.Findings)
	c := report.Draft.Channels[17]
	require.NoError(t, report.Draft.Validate())
	assert.True(t, report.Draft.SupportOnlyMedia())
	require.Len(t, c.ParamOverride["operations"], 1)
	assert.Empty(t, c.ParameterCapabilities.Resolve("vendor"))
	raw, err := common.Marshal(c.ParamOverride)
	require.NoError(t, err)
	assert.JSONEq(t, `{"operations":[{"mode":"convert_media","path":"items.*.video_url","kind":"video","target":"auto",
		"delivery":{"kind":"video","formats":{"base64":{"supported":true,"max_media_bytes":512}},"conversions":{"url_to_base64":true}},
		"conditions":[{"path":"upstream_model","mode":"full","value":"vendor"}]}]}`, string(raw))
	assert.NotNil(t, sources.Channels[17].ParameterCapabilities.Defaults["items.*.video_url"].Media)
}

func TestParameterPolicyMigrationMediaSupportAndScope(t *testing.T) {
	sources := migrationFixture(t, `{
		"model":{"model":"public"},
		"channels":{"17":{"upstream_model":"vendor","parameter_capabilities":{"defaults":{
			"items.*.image_url":{"supported":true,"transform":"image_to_jpeg","accepted_formats":["image/webp"]},
			"items.*.video_url":{"supported":false,"participate_in_selection":false},
			"temperature":{"max":1,"participate_in_selection":false}
		}}}}
	}`)
	report, err := AnalyzeParameterPolicyMigration(sources)
	require.NoError(t, err)
	require.Equal(t, "yellow", report.Risk, report.Findings)
	c := report.Draft.Channels[17]
	rules := c.ParameterCapabilities.Resolve("vendor")
	assert.Equal(t, dto.ParameterCapability{Supported: new(true)}, rules["items.*.image_url"])
	assert.Equal(t, dto.ParameterCapability{Supported: new(false)}, rules["items.*.video_url"])
	assert.Equal(t, dto.ParameterCapability{Max: new(1.0), ParticipateInSelection: new(false)}, rules["temperature"])
	raw, err := common.Marshal(c.ParamOverride)
	require.NoError(t, err)
	assert.JSONEq(t, `{"operations":[{"mode":"convert_media","path":"items.*.image_url","kind":"image","target":"image/jpeg","accepted_formats":["image/webp"]}]}`, string(raw))
	for _, rule := range []string{`{"required":true}`, `{"transform":"image_url_to_base64"}`, `{"supported":false,"on_violation":"drop"}`} {
		unsafe := migrationFixture(t, `{"model":{"model":"public"},"users":{"9":[{"model":"public","routing_group":"vip",
			"parameter_capabilities":{"defaults":{"items.*.image_url":`+rule+`}}}]},"channels":{"17":{"upstream_model":"vendor"}}}`)
		blocked, err := AnalyzeParameterPolicyMigration(unsafe)
		require.NoError(t, err)
		assert.Equal(t, "red", blocked.Risk, rule)
		assert.Empty(t, blocked.Draft.Channels[17].ParamOverride)
	}
}

func TestParameterPolicyMigrationPreservesMediaOwnership(t *testing.T) {
	sources := migrationFixture(t, `{"model":{"model":"public","parameter_capabilities":{"defaults":{"image_url":{"supported":false}}}},
		"users":{"9":[{"model":"public","routing_group":"vip","parameter_capabilities":{
			"defaults":{"image_url":{"transform":"none"},"video_url":{"supported":false}},
			"rules":[{"selector":{"type":"exact","value":"public"},"parameters":{"video_url":{"required":false}}}]
		}}]},"channels":{"17":{"upstream_model":"vendor"}}}`)
	report, err := AnalyzeParameterPolicyMigration(sources)
	require.NoError(t, err)
	require.Equal(t, "yellow", report.Risk, report.Findings)
	user := report.Draft.PublicPolicy(9, "vip", "public").ResolvedCapabilities()
	assert.Equal(t, new(true), user["image_url"].Supported, "a whole-rule reset must still replace the model ban")
	assert.Equal(t, new(false), user["video_url"].Supported, "a selector without a bit still inherits the user default")
	assert.Equal(t, new(false), report.Draft.PublicPolicy(9, "other", "public").ResolvedCapabilities()["image_url"].Supported)
	for _, replacement := range []string{`{"transform":"none"}`, `{"supported":true}`} {
		input := migrationFixture(t, `{"model":{"model":"public"},"users":{"9":[{"model":"public","routing_group":"vip",
			"parameter_capabilities":{"defaults":{"image_url":`+replacement+`}}}]},
			"channels":{"17":{"upstream_model":"vendor","parameter_capabilities":{"defaults":{"image_url":{"transform":"image_to_jpeg"}}}}},
			"groups":{"17":["vip"]}}`)
		report, err = AnalyzeParameterPolicyMigration(input)
		require.NoError(t, err)
		assert.Equal(t, "red", report.Risk, "shared conversion would include a user that previously opted out")
		input.Groups[17] = []string{"other"}
		report, err = AnalyzeParameterPolicyMigration(input)
		require.NoError(t, err)
		assert.Equal(t, "yellow", report.Risk, "the user cannot reach this channel in this group")
	}
}

func TestParameterPolicyMigrationRejectsAmbiguousMedia(t *testing.T) {
	for _, fields := range []string{
		`"messages.*.content.*.source":{"supported":false,"media":{"kind":"video","formats":{"url":{"supported":true}}}}`,
		`"contents.*.parts.*.inlineData":{"supported":false,"transform":"image_to_jpeg"}`,
	} {
		input := migrationFixture(t, `{"model":{"model":"public"},"channels":{"17":{"upstream_model":"vendor","parameter_capabilities":{"defaults":{`+fields+`}}}}}`)
		report, err := AnalyzeParameterPolicyMigration(input)
		require.NoError(t, err)
		assert.Equal(t, "red", report.Risk, "a shared source would change the set of forbidden inputs")
	}
	input := migrationFixture(t, `{"source_digest":"source","model":{"model":"public"},"channels":{"17":{"upstream_model":"vendor",
		"parameter_capabilities":{"defaults":{"items.*.video_url":{"media":{"kind":"video","formats":{"base64":{"supported":true}}}}}}}}}`)
	report, err := AnalyzeParameterPolicyMigration(input)
	require.NoError(t, err)
	require.Equal(t, "yellow", report.Risk, report.Findings)
	input.AffinityRules = []operation_setting.ChannelAffinityRule{{
		ModelRegex: []string{"^public$"}, ParamOverrideTemplate: map[string]any{"operations": []any{
			map[string]any{"mode": "convert_media", "path": "items.*.video_url", "kind": "video", "target": "base64"},
		}},
	}}
	assert.ErrorContains(t, ValidateParameterPolicyDraft(input, &report.Draft), "affinity")
	report, err = AnalyzeParameterPolicyMigration(input)
	require.NoError(t, err)
	assert.Equal(t, "red", report.Risk, "affinity may not introduce a second video conversion on this path")
	input.AffinityRules = nil
	ch := input.Channels[17]
	ch.ChannelType = constant.ChannelTypeTaskPlugin
	input.Channels[17] = ch
	report, err = AnalyzeParameterPolicyMigration(input)
	require.NoError(t, err)
	assert.Equal(t, "red", report.Risk, "SLS requires URL delivery")
	assert.Error(t, input.ValidateRelease(&report.Draft))
}

func TestParameterPolicyMigrationFromActiveMediaV2(t *testing.T) {
	// Seed the previous wire format directly. The current publisher only
	// creates support-only revisions, so it cannot produce this fixture.
	inspectArchive := func(t *testing.T, body string) *ParameterPolicyMigration {
		t.Helper()
		db := setupChannelSelectAutoGroupsTest(t)
		require.NoError(t, db.AutoMigrate(&model.Option{}))
		sources := migrationFixture(t, `{"source_digest":"current","model":{"model":"public","param_override":{"temperature":0.9}},
			"channels":{"17":{"upstream_model":"vendor"}}}`)
		var archived model.ParameterPolicyRelease
		require.NoError(t, common.UnmarshalJsonStr(body, &archived))
		archived.SourceDigest = sources.SourceDigest
		require.NoError(t, archived.Validate())
		raw, err := common.Marshal(archived)
		require.NoError(t, err)
		archived.Revision = fmt.Sprintf("%x", sha256.Sum256(raw))
		data, err := common.Marshal(archived)
		require.NoError(t, err)
		require.NoError(t, db.Create(&model.Option{Key: "ParameterPolicy.Revision." + archived.Revision, Value: string(data)}).Error)
		sources.ActiveRevision = archived.Revision
		report, err := AnalyzeParameterPolicyMigration(sources)
		require.NoError(t, err)
		require.True(t, report.Draft.SupportOnlyMedia())
		require.Equal(t, archived, *report.Active, "the original revision must not share writable rules with its upgrade")
		reopened, err := AnalyzeParameterPolicyMigration(sources)
		require.NoError(t, err)
		assert.Equal(t, report, reopened)
		return report
	}
	t.Run("a public variant retains its own access checks", func(t *testing.T) {
		m := inspectArchive(t, `{"model":{"model":"public","policy_version":2,"parameter_capabilities":{"rules":[
			{"selector":{"type":"exact","value":"public@temperature:0.2"},"parameters":{"image_url":{"required":true}}}
		]}},"channels":{"17":{"upstream_model":"vendor","policy_version":2}}}`)
		assert.Equal(t, "red", m.Risk, "removing the inactive-on-base selector would weaken a reachable variant")
	})
	for _, tc := range []struct {
		name, between, risk string
	}{
		{"adjacent fallback", "", "yellow"},
		{"intervening operation", `{"mode":"set","path":"top_p","value":0.7},`, "red"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := inspectArchive(t, `{"model":{"model":"public","policy_version":2,"param_override":{"temperature":0.35}},
				"channels":{"17":{"policy_version":2,"upstream_model":"vendor","parameter_capabilities":{"defaults":{
					"temperature":{"max":1,"participate_in_selection":true},
					"items.*.video_url":{"supported":true,"media":{"kind":"video","formats":{"url":{"supported":true,"max_media_bytes":6},"base64":{"supported":true,"max_media_bytes":12}}}}
				}},"param_override":{"operations":[{"mode":"clamp","path":"temperature","max":1},
					{"mode":"convert_media","path":"items.*.video_url","kind":"video","target":"url","description":"old upload","conditions":[]},`+tc.between+`
					{"mode":"convert_media","path":"items.*.video_url","kind":"video","target":"base64"}]}}}}`)
			require.Equal(t, tc.risk, m.Risk, m.Findings)
			if tc.risk == "red" {
				return
			}
			require.NoError(t, m.Draft.Validate())
			c := m.Draft.Channels[17]
			assert.Equal(t, 0.35, m.Draft.Model.ParamOverride["temperature"])
			assert.Equal(t, dto.ParameterCapability{Supported: new(true)}, c.ParameterCapabilities.Defaults["items.*.video_url"])
			assert.Equal(t, new(true), c.ParameterCapabilities.Defaults["temperature"].ParticipateInSelection)
			raw, err := common.Marshal(c.ParamOverride)
			require.NoError(t, err)
			assert.JSONEq(t, `{"operations":[{"mode":"clamp","path":"temperature","max":1},
				{"mode":"convert_media","kind":"video","target":"auto","path":"items.*.video_url","description":"old upload","conditions":[],"delivery":{"kind":"video",
				"formats":{"url":{"supported":true,"max_media_bytes":6},"base64":{"supported":true,"max_media_bytes":12}},
				"conversions":{"url_to_base64":true,"base64_to_url":true}}}]}`, string(raw))
		})
	}
}

func TestParameterPolicyMigrationUnsafeSourcesStayPrivate(t *testing.T) {
	sources := migrationFixture(t, `{
		"model":{"model":"public","param_override":{"api_key":"private-value"}},
		"users":{"7":[{"model":"public","routing_group":"alpha","param_override":{"operations":[
			{"mode":"set","path":"messages.0.content","value":"personal-text"}]}}]},
		"channels":{"2":{"upstream_model":"vendor","param_override":{"operations":[
			{"mode":"set_header","path":"Authorization","value":"private-authorization"}]}}}
	}`)
	report, err := AnalyzeParameterPolicyMigration(sources)
	require.NoError(t, err)
	assert.Equal(t, "red", report.Risk)
	data, err := common.Marshal(report)
	require.NoError(t, err)
	assert.NotContains(t, string(data), "private-value")
	assert.NotContains(t, string(data), "personal-text")
	assert.NotContains(t, string(data), "private-authorization")
	assert.Equal(t, "private-value", sources.Model.ParamOverride["api_key"])
	header := migrationFixture(t, `{"model":{"model":"public"},"channels":{"2":{"upstream_model":"vendor","param_override":{"operations":[
		{"mode":"set_header","path":"User-Agent","value":"test-client","conditions":[{"path":"request_headers.accept","mode":"full","value":"application/json"}]}
	]}}}}`)
	proposal, err := AnalyzeParameterPolicyMigration(header)
	require.NoError(t, err)
	require.Equal(t, "yellow", proposal.Risk)
	require.NoError(t, proposal.Draft.Validate())
	for _, fixture := range []string{
		`{"model":{"model":"public","param_override":{"operations":[{"mode":"set","path":"temperature","value":1,"conditions":{"retry_index":1}}]}},"channels":{"2":{"upstream_model":"vendor"}}}`,
		`{"model":{"model":"public"},"channels":{"2":{"upstream_model":"vendor","param_override":{"n":2}}}}`,
		`{"model":{"model":"public"},"channels":{"2":{"upstream_model":"vendor","param_override":{"temperature":1}}},"pass_through":{"2":true}}`,
		`{"model":{"model":"public"},"channels":{"2":{"upstream_model":"vendor","policy_version":7}}}`,
	} {
		report, err := AnalyzeParameterPolicyMigration(migrationFixture(t, fixture))
		require.NoError(t, err)
		assert.Equal(t, "red", report.Risk, fixture)
	}
	clean := migrationFixture(t, `{"model":{"model":"public"},"channels":{"2":{"upstream_model":"vendor"}}}`)
	clean.AffinityRules = []operation_setting.ChannelAffinityRule{{
		ModelRegex: []string{"^public$"},
		ParamOverrideTemplate: map[string]any{"operations": []any{
			map[string]any{"mode": "pass_headers", "value": []any{"User-Agent"}},
		}},
	}}
	report, err = AnalyzeParameterPolicyMigration(clean)
	require.NoError(t, err)
	assert.Equal(t, "yellow", report.Risk)
}

func TestParameterPolicyMigrationDraftValidation(t *testing.T) {
	db := setupChannelSelectAutoGroupsTest(t)
	require.NoError(t, db.AutoMigrate(&model.User{}))
	require.NoError(t, db.Create(&model.User{Id: 42, Username: "draft-owner", Group: "account"}).Error)
	sources := migrationFixture(t, `{
		"source_digest":"source","model":{"model":"public"},
		"channels":{"2":{"upstream_model":"vendor"}},
		"groups":{"2":["vip","not-authorized"]},
		"users":{"42":[{"model":"public","routing_group":"retired","revision":"old"}]}
	}`)
	report, err := AnalyzeParameterPolicyMigration(sources)
	require.NoError(t, err)
	draft := &report.Draft
	require.NoError(t, ValidateParameterPolicyDraft(sources, draft), "an existing retired rule can be cleared")
	draft.Users[42][0].ParamOverride = map[string]any{"temperature": 1}
	assert.Error(t, ValidateParameterPolicyDraft(sources, draft))
	draft.Users[42][0].ParamOverride = nil
	draft.Users[42] = append(draft.Users[42], model.UserRequestPolicy{
		ModelRequestPolicy: model.ModelRequestPolicy{Model: "public", PolicyVersion: 2,
			ParamOverride: map[string]any{"operations": []any{map[string]any{"mode": "append", "path": "messages.0.content", "value": "!"}}},
		}, RoutingGroup: "vip",
	})
	require.NoError(t, ValidateParameterPolicyDraft(sources, draft))
	for _, group := range []string{"default", "not-authorized", "auto"} {
		draft.Users[42][1].RoutingGroup = group
		assert.Error(t, ValidateParameterPolicyDraft(sources, draft), group)
	}
	draft.Users[42][1].RoutingGroup = "vip"
	draft.Users[99] = []model.UserRequestPolicy{draft.Users[42][1]}
	assert.Error(t, ValidateParameterPolicyDraft(sources, draft))
	delete(draft.Users, 99)
	draft.Revision = "stale"
	assert.ErrorIs(t, ValidateParameterPolicyDraft(sources, draft), model.ErrParameterPolicyConflict)
	draft.Revision = ""
	draft.Users[42][1].ParamOverride["operations"].([]any)[0].(map[string]any)["value"] = "Bearer private-authorization"
	assert.ErrorContains(t, ValidateParameterPolicyDraft(sources, draft), "Sensitive")
}

func TestParameterPolicySimulationRespectsUserRouting(t *testing.T) {
	db := setupChannelSelectAutoGroupsTest(t)
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.UserGroupChannelRoutingOverride{}))
	require.NoError(t, db.Create(&model.User{Id: 42, Username: "simulation-owner", Group: "account"}).Error)
	require.NoError(t, setting.UpdateAutoGroupsByJsonString(`["vip","not-authorized","default","vip"]`))
	require.NoError(t, db.Create(&[]model.UserGroupChannelRoutingOverride{
		{RoutingGroup: "vip", UserChannelRoutingOverride: model.UserChannelRoutingOverride{UserId: 42, Model: "public", ChannelId: 3}},
		{RoutingGroup: "vip", UserChannelRoutingOverride: model.UserChannelRoutingOverride{UserId: 42, Model: "public", ChannelId: 2, Disabled: true}},
		{RoutingGroup: "default", UserChannelRoutingOverride: model.UserChannelRoutingOverride{UserId: 42, Model: "public", ChannelId: 2}},
	}).Error)
	sources := migrationFixture(t, `{
		"model":{"model":"public"},
		"users":{"42":[{"model":"public","routing_group":"vip","param_override":{"temperature":0.8}}]},
		"channels":{"2":{"upstream_model":"vendor-a"},"3":{"upstream_model":"vendor-b"},"4":{"upstream_model":"vendor-c"}},
		"groups":{"2":["default","vip","not-authorized"],"3":["vip","default"],"4":["vip","default"]}
	}`)
	report, err := AnalyzeParameterPolicyMigration(sources)
	require.NoError(t, err)
	input := ParameterPolicySimulation{Draft: report.Draft, UserID: 42, Group: "auto", RequestPath: "/v1/chat/completions",
		Body: common.RawMessage(`{"model":"public","temperature":0.4}`)}
	results, err := SimulateParameterPolicy(t.Context(), &input, sources, nil)
	require.NoError(t, err)
	require.Len(t, results, 2)
	for i, group := range []string{"vip", "default"} {
		assert.Equal(t, group, results[i].Group)
		require.Len(t, results[i].Channels, 1)
		assert.Equal(t, []int{3, 2}[i], results[i].Channels[0].ChannelID)
		assert.Equal(t, []float64{0.8, 0.4}[i], results[i].Normalized["temperature"])
	}
	input.Group = "not-authorized"
	_, err = SimulateParameterPolicy(t.Context(), &input, sources, nil)
	assert.Error(t, err)
	input.UserID, input.Group = 0, "auto"
	results, err = SimulateParameterPolicy(t.Context(), &input, sources, nil)
	require.NoError(t, err)
	require.Len(t, results, 3)
	assert.Len(t, results[0].Channels, 3)
}

func TestParameterPolicySimulationUsesOnlyKnownInputs(t *testing.T) {
	sources := migrationFixture(t, `{
		"model":{"model":"public"},
		"channels":{
			"2":{"channel_type":31,"upstream_model":"vendor","param_override":{"operations":[
				{"mode":"set","path":"temperature","value":0.7,"conditions":[{"path":"request_headers.content-type","mode":"full","value":"application/json"}]}
			]}},
			"3":{"channel_type":1,"upstream_model":"other","param_override":{"operations":[
				{"mode":"set","path":"temperature","value":0.8,"conditions":[{"path":"request_headers.user-agent","mode":"full","value":"test"}]}
			]}},
			"4":{"channel_type":1,"upstream_model":"media","parameter_capabilities":{"defaults":{"image_url":{"transform":"image_url_to_base64"}}}}
		},"groups":{"2":["default"],"3":["default"],"4":["default"]}
	}`)
	report, err := AnalyzeParameterPolicyMigration(sources)
	require.NoError(t, err)
	input := ParameterPolicySimulation{Draft: report.Draft, Group: "default", RequestPath: "/v1/chat/completions",
		Body: common.RawMessage(`{"model":"public","temperature":0.4,"stream":false,"channel_type":99,"image_url":"https://invalid.example/file.png"}`)}
	channel := input.Draft.Channels[2]
	channel.ParamOverride["operations"] = append(channel.ParamOverride["operations"].([]any), map[string]any{
		"mode": "set", "path": "top_p", "value": 0.6,
		"conditions": []any{map[string]any{"path": "channel.type", "mode": "full", "value": 31}},
	})
	require.NoError(t, input.Draft.Validate())
	results, err := SimulateParameterPolicy(t.Context(), &input, sources, func(c *gin.Context) error {
		assert.Len(t, c.Request.Header, 1)
		assert.Equal(t, gin.MIMEJSON, c.GetHeader("Content-Type"))
		return nil
	})
	require.NoError(t, err)
	require.Len(t, results, 1)
	channels := results[0].Channels
	require.Len(t, channels, 3)
	assert.True(t, channels[0].Verified)
	assert.Equal(t, 0.7, channels[0].LegacyFinal["temperature"])
	assert.Equal(t, 0.7, channels[0].Final["temperature"])
	assert.Equal(t, 0.6, channels[0].Final["top_p"])
	assert.NotContains(t, channels[0].LegacyFinal, "top_p")
	assert.Equal(t, false, channels[0].Final["stream"])
	for _, candidate := range channels[1:] {
		assert.False(t, candidate.Verified)
		assert.Equal(t, "Unverified", candidate.Error)
		assert.Nil(t, candidate.LegacyEligible)
		assert.Nil(t, candidate.LegacyFinal)
		assert.Nil(t, candidate.Final)
	}
	input.Draft.Model.ParamOverride = map[string]any{"operations": []any{map[string]any{"mode": "copy_from_header", "path": "top_k", "from": "x-request-id"}}}
	results, err = SimulateParameterPolicy(t.Context(), &input, sources, nil)
	require.NoError(t, err)
	assert.Equal(t, "Unverified", results[0].Error)
	assert.Empty(t, results[0].Channels)
}

func TestParameterPolicySimulationNeverReflectsPrivateText(t *testing.T) {
	sources := migrationFixture(t, `{
		"model":{"model":"public","param_override":{"operations":[
			{"mode":"copy","from":"messages.0.content","to":"quality"}
		]}},
		"channels":{"2":{"upstream_model":"vendor"}},"groups":{"2":["default"]}
	}`)
	report, err := AnalyzeParameterPolicyMigration(sources)
	require.NoError(t, err)
	input := ParameterPolicySimulation{Draft: report.Draft, Group: "default", RequestPath: "/v1/chat/completions",
		Body: common.RawMessage(`{"model":"public","messages":[{"content":"private prompt"}],"temperature":"private text","size":"private dimensions","resolution":"720p","stream":false,"seed":0}`)}
	require.NoError(t, input.Draft.Validate())
	results, err := SimulateParameterPolicy(t.Context(), &input, sources, nil)
	require.NoError(t, err)
	require.Len(t, results[0].Channels, 1)
	candidate := results[0].Channels[0]
	require.NotNil(t, candidate.LegacyEligible)
	for _, fields := range []map[string]any{results[0].Normalized, candidate.Final, candidate.LegacyFinal} {
		assert.Equal(t, "720p", fields["resolution"])
		assert.Equal(t, float64(0), fields["seed"])
		assert.Equal(t, false, fields["stream"])
		assert.NotContains(t, fields, "quality")
		assert.NotContains(t, fields, "size")
		assert.NotContains(t, fields, "temperature")
	}
	sources.Model.ParamOverride = map[string]any{"api_key": "private credential", "temperature": 0.8}
	results, err = SimulateParameterPolicy(t.Context(), &input, sources, nil)
	require.NoError(t, err)
	require.Len(t, results[0].Channels, 1)
	assert.Nil(t, results[0].Channels[0].LegacyEligible)
	assert.True(t, results[0].Channels[0].Verified)
	raw, err := common.Marshal(results)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), "legacy_eligible")
	assert.NotContains(t, string(raw), "private")
	assert.Equal(t, "private credential", sources.Model.ParamOverride["api_key"])
}
