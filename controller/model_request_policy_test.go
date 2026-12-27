package controller

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	hostdto "github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	relaychannel "github.com/QuantumNous/new-api/relay/channel"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParameterPolicyManagementDatabaseMatrix(t *testing.T) {
	for _, dialect := range []struct{ kind, env string }{{"sqlite", ""}, {"mysql", "TEST_MYSQL_DSN"}, {"postgres", "TEST_POSTGRES_DSN"}} {
		t.Run(dialect.kind, func(t *testing.T) {
			if dialect.env != "" && os.Getenv(dialect.env) == "" {
				t.Skip("set " + dialect.env + " to run this database")
			}
			db := modelManagementDB(t, dialect.kind, os.Getenv(dialect.env))
			const name = "public-simulation"
			channel := &model.Channel{Name: "test", Models: name, Group: "default", Key: "never-export", Type: constant.ChannelTypeOpenAI, Status: common.ChannelStatusEnabled}
			channel.SetOtherSettings(dto.ChannelOtherSettings{ParameterCapabilities: &dto.ParameterCapabilityConfig{Defaults: map[string]dto.ParameterCapability{
				"temperature": {Max: new(1.0), OnViolation: "clamp"},
			}}})
			require.NoError(t, db.Create(channel).Error)
			require.NoError(t, channel.AddAbilities(nil))
			// A safe automatic proposal does not authorize an arbitrary
			// hand-written replacement, even via the API without the UI.
			source, err := model.InspectParameterPolicySources(name, 0)
			require.NoError(t, err)
			automatic, err := service.AnalyzeParameterPolicyMigration(source)
			require.NoError(t, err)
			require.Equal(t, "green", automatic.Risk)
			edited := automatic.Draft
			edited.Model.ParamOverride = map[string]any{"temperature": 0.3}
			unreviewed := gin.H{"draft": edited, "expected_revision": "", "backup_verified": true, "nodes_ready": true}
			attempt := modelManagementRequest(t, PublishParameterPolicy, http.MethodPost, "/", unreviewed, nil)
			assert.Equal(t, 400, attempt.Code)
			require.Nil(t, model.GetParameterPolicyRelease(name, 0))
			require.NoError(t, model.SaveModelRequestPolicy(model.ModelRequestPolicy{Model: name, ParamOverride: map[string]any{"temperature": 1.5}}))
			var report struct {
				Data service.ParameterPolicyMigration
			}
			rec := modelManagementRequest(t, InspectParameterPolicy, http.MethodGet, "/api/models/parameter-policy/migration?model="+name, nil, &report)
			require.Equal(t, 200, rec.Code, rec.Body.String())
			assert.NotContains(t, rec.Body.String(), "never-export")
			require.Equal(t, "yellow", report.Data.Risk)
			require.Nil(t, model.GetParameterPolicyRelease(name, 0))
			input := service.ParameterPolicySimulation{Draft: report.Data.Draft, RequestPath: "/v1/chat/completions", Group: "auto", Body: common.RawMessage(`{"model":"public-simulation","temperature":0.5,"messages":[{"role":"user","content":"private input"}]}`)}
			var preview struct {
				Data struct {
					Groups []service.ParameterPolicyGroupResult
				}
			}
			rec = modelManagementRequest(t, SimulateParameterPolicy, http.MethodPost, "/", input, &preview)
			require.Equal(t, 200, rec.Code, rec.Body.String())
			assert.NotContains(t, rec.Body.String(), "private input")
			require.Len(t, preview.Data.Groups, 1)
			group := preview.Data.Groups[0]
			require.True(t, group.Admitted)
			assert.Equal(t, 1.5, group.Normalized["temperature"])
			require.Len(t, group.Channels, 1)
			assert.True(t, group.Channels[0].Eligible)
			assert.Equal(t, 1.0, group.Channels[0].Final["temperature"])
			assert.Equal(t, 1.0, group.Channels[0].LegacyFinal["temperature"])
			var count int64
			require.NoError(t, db.Model(&model.Option{}).Count(&count).Error)
			assert.EqualValues(t, 1, count, "preview must not create any release")
			publish := gin.H{"draft": input.Draft, "expected_revision": ""}
			rec = modelManagementRequest(t, PublishParameterPolicy, http.MethodPost, "/", publish, nil)
			assert.Equal(t, 400, rec.Code)
			publish["backup_verified"], publish["nodes_ready"] = true, true
			rec = modelManagementRequest(t, PublishParameterPolicy, http.MethodPost, "/", publish, nil)
			assert.Equal(t, 400, rec.Code)
			require.Nil(t, model.GetParameterPolicyRelease(name, 0))
			publish["reviewed"] = true
			require.True(t, input.Draft.SupportOnlyMedia())
			for _, mode := range []string{"", "future"} {
				stale := input.Draft
				stale.MediaMode = mode
				publish["draft"] = stale
				rec = modelManagementRequest(t, PublishParameterPolicy, http.MethodPost, "/", publish, nil)
				assert.Equal(t, 400, rec.Code, "a client cannot republish an old media schema")
			}
			invalid := input.Draft
			invalid.Model.ParameterCapabilities = &dto.ParameterCapabilityConfig{Defaults: map[string]dto.ParameterCapability{
				dto.ParameterCapabilityImageInput: {Supported: new(true), ParticipateInSelection: new(false)},
			}}
			publish["draft"] = invalid
			rec = modelManagementRequest(t, PublishParameterPolicy, http.MethodPost, "/", publish, nil)
			require.Equal(t, 400, rec.Code, rec.Body.String())
			require.Nil(t, model.GetParameterPolicyRelease(name, 0))

			ch := input.Draft.Channels[channel.Id]
			ch.ParameterCapabilities.Defaults[dto.ParameterCapabilityVideoInput] = dto.ParameterCapability{Supported: new(false)}
			ch.ParamOverride["operations"] = append(ch.ParamOverride["operations"].([]any),
				map[string]any{"mode": "convert_media", "kind": "image", "path": "messages.*.content.*.image_url", "target": "image/jpeg"})
			input.Draft.Channels[channel.Id] = ch
			publish["draft"] = input.Draft
			rec = modelManagementRequest(t, PublishParameterPolicy, http.MethodPost, "/", publish, nil)
			require.Equal(t, 200, rec.Code, rec.Body.String())
			active := model.GetParameterPolicyRelease(name, 0)
			require.NotNil(t, active)
			matrix, err := model.ListModelChannelCapabilities(name)
			require.NoError(t, err)
			require.Equal(t, 2, matrix.PolicyVersion)
			assert.Equal(t, model.ParameterMediaSupportOnly, matrix.MediaMode)
			require.Len(t, matrix.Channels, 1)
			require.Len(t, matrix.Channels[0].ParameterOverrideOperations, 2)
			assert.Equal(t, "clamp", matrix.Channels[0].ParameterOverrideOperations[0].Mode)
			assert.Equal(t, "image", matrix.Channels[0].ParameterOverrideOperations[1].Kind)
			assert.Equal(t, "image/jpeg", matrix.Channels[0].ParameterOverrideOperations[1].Target)
			assert.Equal(t, new(false), matrix.Channels[0].ParameterCapabilities[dto.ParameterCapabilityVideoInput].Supported)
			current, err := model.InspectParameterPolicySources(name, 0)
			require.NoError(t, err)
			reopened, err := service.AnalyzeParameterPolicyMigration(current)
			require.NoError(t, err)
			assert.Equal(t, *active, reopened.Draft, "reopening must preserve hand-edited overrides and support flags")
			rec = modelManagementRequest(t, RollbackParameterPolicy, http.MethodPost, "/", gin.H{"model": name, "expected_revision": "stale"}, nil)
			assert.Equal(t, 409, rec.Code)
			rec = modelManagementRequest(t, RollbackParameterPolicy, http.MethodPost, "/", gin.H{"model": name, "expected_revision": active.Revision}, nil)
			require.Equal(t, 200, rec.Code, rec.Body.String())
			assert.Nil(t, model.GetParameterPolicyRelease(name, 0))
			assert.Equal(t, 1.5, model.GetModelRequestPolicy(name).ParamOverride["temperature"])
		})
	}
}

func TestModelRequestPolicyDatabaseMatrix(t *testing.T) {
	for _, dialect := range []struct{ kind, env string }{{"sqlite", ""}, {"mysql", "TEST_MYSQL_DSN"}, {"postgres", "TEST_POSTGRES_DSN"}} {
		t.Run(dialect.kind, func(t *testing.T) {
			if dialect.env != "" && os.Getenv(dialect.env) == "" {
				t.Skip("set " + dialect.env + " to run this database")
			}
			db := modelManagementDB(t, dialect.kind, os.Getenv(dialect.env))
			var response struct {
				Success bool                     `json:"success"`
				Data    model.ModelRequestPolicy `json:"data"`
			}
			policy := model.ModelRequestPolicy{
				Model: "public-policy-model",
				ParameterCapabilities: &dto.ParameterCapabilityConfig{Defaults: map[string]dto.ParameterCapability{
					"temperature": {Max: common.GetPointer(1.0), OnViolation: "clamp"},
					"top_p":       {Supported: common.GetPointer(false), ParticipateInSelection: common.GetPointer(true)},
				}},
				ParamOverride: map[string]any{
					"temperature": 0.7, "literal.key": false,
					"operations": []any{map[string]any{"mode": "set", "path": "temperature", "value": 0.6}},
				},
			}
			recorder := modelManagementRequest(t, SaveModelRequestPolicy, http.MethodPut, "/api/models/request-policy", policy, &response)
			require.Equal(t, http.StatusOK, recorder.Code)
			require.True(t, response.Success, recorder.Body.String())
			var persisted []model.Option
			require.NoError(t, db.Find(&persisted).Error)
			require.Len(t, persisted, 1)
			stored, err := model.ParseModelRequestPolicy(persisted[0].Value)
			require.NoError(t, err)
			assert.Equal(t, policy.Model, stored.Model)
			// Rebuild options as another node/startup does, without copying policy
			// into channel rows or depending on a metadata record.
			model.InitOptionMap()
			recorder = modelManagementRequest(t, GetModelRequestPolicy, http.MethodGet, "/api/models/request-policy?model=public-policy-model", nil, &response)
			require.True(t, response.Success, recorder.Body.String())
			assert.Equal(t, 0.7, response.Data.ParamOverride["temperature"])
			modified := model.GetModelRequestPolicy(policy.Model + "@temperature:0.2")
			require.NotNil(t, modified)
			assert.Equal(t, policy.Model, modified.Model)
			assert.Error(t, model.UpdateOption(persisted[0].Key, `{"model":"different-model"}`))

			mapping := `{"public-policy-model":"provider-policy-model"}`
			channelOverride := `{"temperature":0.4,"operations":[{"mode":"set","path":"temperature","value":0.2}]}`
			channel := &model.Channel{Name: "policy-channel", Key: "test-key", Models: policy.Model, ModelMapping: &mapping, Group: "default", Status: 1, Type: constant.ChannelTypeOpenAI, ParamOverride: &channelOverride}
			require.NoError(t, db.Create(channel).Error)
			require.NoError(t, channel.AddAbilities(nil))
			supported, err := channel.SupportsSelectionParameters(policy.Model, []byte(`{"top_p":0.5}`))
			require.Error(t, err)
			assert.False(t, supported)
			channel.SetOtherSettings(dto.ChannelOtherSettings{ParameterCapabilities: &dto.ParameterCapabilityConfig{Rules: []dto.ModelParameterCapabilityRule{{
				Selector:   dto.ParameterCapabilitySelector{Type: "exact", Value: "provider-policy-model"},
				Parameters: map[string]dto.ParameterCapability{"top_p": {Supported: common.GetPointer(true)}},
			}}}})
			supported, err = channel.SupportsSelectionParameters(policy.Model, []byte(`{"top_p":0.5}`))
			require.NoError(t, err)
			assert.True(t, supported)
			require.NoError(t, db.Model(channel).Update("settings", channel.OtherSettings).Error)

			context, _ := gin.CreateTestContext(httptest.NewRecorder())
			context.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
			context.Set("id", 1)
			context.Set("role", common.RoleAdminUser)
			common.SetContextKey(context, constant.ContextKeyUserStatus, common.UserStatusEnabled)
			common.SetContextKey(context, constant.ContextKeyOriginalModel, policy.Model)
			require.Nil(t, middleware.SetupContextForChannelProbe(context, channel, policy.Model))
			info := &relaycommon.RelayInfo{OriginModelName: policy.Model}
			info.InitChannelMeta(context)
			info.UpstreamModelName = "provider-policy-model"
			out, err := relaycommon.ApplyRequestPoliciesWithRelayInfo([]byte(`{"temperature":1.8,"top_p":0.5}`), info)
			require.NoError(t, err)
			var body map[string]any
			require.NoError(t, common.Unmarshal(out, &body))
			assert.Equal(t, 0.2, body["temperature"], "only the channel's literal and subsequent operation apply to this path")
			assert.Equal(t, false, body["literal.key"], "legacy keys remain literal and explicit false survives")
			assert.NotContains(t, body, "literal")
			// Re-selecting a channel starts from its own config, not a merged
			// previous attempt; cached channel settings remain sparse.
			require.Nil(t, middleware.SetupContextForChannelProbe(context, channel, policy.Model))
			info.InitChannelMeta(context)
			assert.Len(t, info.ParamOverride["operations"], 3)
			assert.Nil(t, channel.GetOtherSettings().ParameterCapabilities.Defaults)

			capabilities, err := model.ListModelChannelCapabilities(policy.Model)
			require.NoError(t, err)
			require.Len(t, capabilities.Channels, 1)
			assert.Equal(t, 1.0, *capabilities.Channels[0].ParameterCapabilities["temperature"].Max)
			assert.Nil(t, capabilities.Channels[0].ParameterCapabilities["top_p"].ParticipateInSelection, "a channel rule replaces the full model rule")
			assert.Len(t, capabilities.Channels[0].ParameterOverrideOperations, 3)
			// Updated defaults reach a newly selected attempt immediately, and
			// capability validation sees the final body after both override layers.
			policy.ParameterCapabilities.Defaults["temperature"] = dto.ParameterCapability{Max: common.GetPointer(0.1), OnViolation: "clamp"}
			require.NoError(t, model.SaveModelRequestPolicy(policy))
			require.Nil(t, middleware.SetupContextForChannelProbe(context, channel, policy.Model))
			info.InitChannelMeta(context)
			info.UpstreamModelName = "provider-policy-model"
			out, err = relaycommon.ApplyRequestPoliciesWithRelayInfo([]byte(`{"temperature":1.8}`), info)
			require.NoError(t, err)
			require.NoError(t, common.Unmarshal(out, &body))
			assert.Equal(t, 0.1, body["temperature"])
			assert.NotEmpty(t, info.ParameterCapabilityAudit)

			invalid := map[string]any{"model": policy.Model, "parameter_capabilities": map[string]any{"defaults": map[string]any{"n": map[string]any{"max": 10, "on_violation": "clamp"}}}}
			recorder = modelManagementRequest(t, SaveModelRequestPolicy, http.MethodPut, "/api/models/request-policy", invalid, nil)
			assert.Equal(t, http.StatusBadRequest, recorder.Code)
			assert.NotEmpty(t, model.GetModelRequestPolicy(policy.Model).ParamOverride)

			// A second model has an independent option; clearing one is immediate
			// and does not modify channel exceptions or the other model.
			require.NoError(t, model.SaveModelRequestPolicy(model.ModelRequestPolicy{Model: "other-policy-model", ParamOverride: map[string]any{"temperature": 0}}))
			require.NoError(t, model.SaveModelRequestPolicy(model.ModelRequestPolicy{Model: policy.Model}))
			assert.Nil(t, model.GetModelRequestPolicy(policy.Model).ParameterCapabilities)
			assert.Equal(t, float64(0), model.GetModelRequestPolicy("other-policy-model").ParamOverride["temperature"])
			assert.Equal(t, channel.GetParamOverride(), model.EffectiveModelParamOverride(policy.Model, channel.GetParamOverride()))

			for _, tc := range []struct {
				name, modelOverride, channelOverride, input, want string
				operationCount                                    int
			}{
				{
					name:            "copied append executes once despite different descriptions and explicit defaults",
					modelOverride:   `{"operations":[{"description":"shared","mode":"append","path":"tags","value":"x"}]}`,
					channelOverride: `{"operations":[{"description":"channel copy","mode":"append","path":"tags","value":"x","keep_origin":false,"conditions":[],"logic":"OR","from":"","to":""}]}`,
					input:           `{"tags":[]}`, want: `{"tags":["x"]}`, operationCount: 1,
				},
				{
					name:            "channel append replaces model append on the same path",
					modelOverride:   `{"operations":[{"mode":"append","path":"tags","value":"x"}]}`,
					channelOverride: `{"operations":[{"mode":"append","path":"tags","value":"y"}]}`,
					input:           `{"tags":["original"]}`, want: `{"tags":["original","y"]}`, operationCount: 1,
				},
				{
					name:            "an unmatched channel condition does not fall back to the model rule",
					modelOverride:   `{"operations":[{"mode":"append","path":"tags","value":"x","conditions":[{"path":"kind","mode":"full","value":"alpha"}]}]}`,
					channelOverride: `{"operations":[{"mode":"append","path":"tags","value":"x","conditions":[{"path":"kind","mode":"full","value":"beta"}]}]}`,
					input:           `{"tags":[],"kind":"alpha"}`, want: `{"tags":[],"kind":"alpha"}`, operationCount: 1,
				},
				{
					name:            "legacy and operation objects merge regardless of object key order",
					modelOverride:   `{"settings":{"b":false,"a":0}}`,
					channelOverride: `{"operations":[{"mode":"set","path":"settings","value":{"a":0,"b":false},"keep_origin":false}]}`,
					input:           `{}`, want: `{"settings":{"a":0,"b":false}}`, operationCount: 1,
				},
				{
					name:            "channel duplicate retains its final precedence",
					modelOverride:   `{"operations":[{"mode":"set","path":"temperature","value":0.7},{"mode":"set","path":"temperature","value":0.6}]}`,
					channelOverride: `{"temperature":0.7}`,
					input:           `{}`, want: `{"temperature":0.7}`, operationCount: 1,
				},
				{
					name:            "intentional repeats within the winning layer are preserved",
					modelOverride:   `{"operations":[{"mode":"append","path":"tags","value":"x"},{"mode":"append","path":"tags","value":"x"}]}`,
					channelOverride: `{"operations":[{"mode":"append","path":"tags","value":"y"},{"mode":"append","path":"tags","value":"y"}]}`,
					input:           `{"tags":[]}`, want: `{"tags":["y","y"]}`, operationCount: 2,
				},
			} {
				t.Run(tc.name, func(t *testing.T) {
					var shared, local map[string]any
					require.NoError(t, common.UnmarshalJsonStr(tc.modelOverride, &shared))
					require.NoError(t, common.UnmarshalJsonStr(tc.channelOverride, &local))
					require.NoError(t, model.SaveModelRequestPolicy(model.ModelRequestPolicy{Model: policy.Model, ParamOverride: shared}))
					effective := model.EffectiveModelParamOverride(policy.Model, local)
					out, err := relaycommon.ApplyParamOverride([]byte(tc.input), effective, nil)
					require.NoError(t, err)
					assert.JSONEq(t, tc.want, string(out))
					channel.ParamOverride = &tc.channelOverride
					require.NoError(t, db.Model(channel).Update("param_override", tc.channelOverride).Error)
					view, err := model.ListModelChannelCapabilities(policy.Model)
					require.NoError(t, err)
					require.Len(t, view.Channels, 1)
					assert.Len(t, view.Channels[0].ParameterOverrideOperations, tc.operationCount)
					// The saved model/channel configs remain editable as entered.
					encoded, err := common.Marshal(model.GetModelRequestPolicy(policy.Model).ParamOverride)
					require.NoError(t, err)
					assert.JSONEq(t, tc.modelOverride, string(encoded))
					encoded, err = common.Marshal(local)
					require.NoError(t, err)
					assert.JSONEq(t, tc.channelOverride, string(encoded))
				})
			}
		})
	}
}

func TestUserRequestPolicyDatabaseMatrix(t *testing.T) {
	for _, dialect := range []struct{ kind, env string }{{"sqlite", ""}, {"mysql", "TEST_MYSQL_DSN"}, {"postgres", "TEST_POSTGRES_DSN"}} {
		t.Run(dialect.kind, func(t *testing.T) {
			if dialect.env != "" && os.Getenv(dialect.env) == "" {
				t.Skip("set " + dialect.env + " to run this database")
			}
			db := modelManagementDB(t, dialect.kind, os.Getenv(dialect.env))
			require.NoError(t, db.AutoMigrate(&model.UserGroupChannelRoutingOverride{}, &model.UserRoutingServiceType{}, &model.UserRoutingStrategy{}))
			groups, ratios := setting.UserUsableGroups2JSONString(), ratio_setting.GroupRatio2JSONString()
			t.Cleanup(func() {
				require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(groups))
				require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(ratios))
			})
			require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(`{"alpha":"A","beta":"B"}`))
			require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"alpha":1,"beta":1}`))
			customer := model.User{Id: 42, Username: "policy-user", Group: "account", Role: common.RoleCommonUser, Status: common.UserStatusEnabled}
			require.NoError(t, db.Create(&customer).Error)
			require.NoError(t, db.Create(&model.User{Id: 43, Username: "other", AffCode: "other", Group: "account", Role: common.RoleCommonUser, Status: common.UserStatusEnabled}).Error)
			channel := &model.Channel{Type: constant.ChannelTypeOpenAI, Key: "fixture", Name: "override", Models: "public,other", Group: "alpha,beta", Status: common.ChannelStatusEnabled}
			channel.HeaderOverride = common.GetPointer(`{"x-layer":"channel","X-Channel":"kept","X-Model-Op":"channel"}`)
			channel.ParamOverride = common.GetPointer(`{"temperature":0.5,"channel":true,"operations":[
				{"mode":"append","path":"tags","value":"shared"},
				{"mode":"append","path":"tags","value":"channel"},
				{"mode":"set_header","path":"X-Channel-Op","value":"channel"}
			]}`)
			channel.SetSetting(dto.ChannelSettings{
				ResponseHeaderOverride: map[string]any{"X-Layer": "channel", "X-Channel": "kept", "X-Remove": "channel"},
				ResponseBodyOverride:   map[string]any{"winner": "channel", "channel": true},
			})
			require.NoError(t, db.Create(channel).Error)
			require.NoError(t, channel.AddAbilities(nil))
			defaults := model.ModelRequestPolicy{
				Model: "public",
				ParamOverride: map[string]any{"temperature": 0.9, "model_only": true, "operations": []any{
					map[string]any{"mode": "append", "path": "tags", "value": "shared"},
					map[string]any{"mode": "set_header", "path": "x-model-op", "value": "model"},
				}},
				HeaderOverride:         map[string]any{"X-Layer": "model", "X-Model": "{client_header:X-Trace}", "Authorization": "Bearer {api_key}", "regex:^X-Pass-\\D+$": true},
				ResponseHeaderOverride: map[string]any{"X-Layer": "model", "X-Model": map[string]any{"from_body": "winner"}},
				ResponseBodyOverride:   map[string]any{"winner": "model", "model_only": true, "operations": []any{map[string]any{"mode": "append", "path": "tags", "value": "shared"}}},
			}
			rec := modelManagementRequest(t, SaveModelRequestPolicy, http.MethodPut, "/api/models/request-policy", defaults, nil)
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			rec = modelManagementRequest(t, SaveModelRequestPolicy, http.MethodPut, "/api/models/request-policy", map[string]any{"model": "public", "header_override": map[string]any{"re:[": true}}, nil)
			assert.Equal(t, http.StatusBadRequest, rec.Code)
			rec = modelManagementRequest(t, SaveModelRequestPolicy, http.MethodPut, "/api/models/request-policy", map[string]any{"model": "public", "response_header_override": map[string]any{"Content-Length": "100"}}, nil)
			assert.Equal(t, http.StatusBadRequest, rec.Code)

			api := gin.New()
			api.Use(func(c *gin.Context) { c.Set("role", common.RoleRootUser); c.Set("id", 1) }, AuthorizeUserGroupConfigTarget)
			api.GET("/api/user/:id/request-policy", GetUserRequestPolicies)
			api.PUT("/api/user/:id/request-policy", SaveUserRequestPolicy)
			api.POST("/api/user/:id/request-policy/preview", PreviewUserParameterCapabilities)
			request := func(method, body string, status int) []byte {
				t.Helper()
				w := httptest.NewRecorder()
				path := "/api/user/42/request-policy"
				if method == http.MethodPost {
					path += "/preview"
				}
				api.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
				require.Equal(t, status, w.Code, w.Body.String())
				if status == http.StatusOK {
					require.Contains(t, w.Body.String(), `"success":true`)
				}
				return w.Body.Bytes()
			}
			const rule = `{
				"routing_group":"alpha","model":"public",
				"param_override":{"temperature":0,"operations":[{"mode":"append","path":"tags","value":"shared"}]},
				"header_override":{"X-LAYER":"user","X-User":"selected","x-channel-op":"user"},
				"response_header_override":{"x-layer":"user","X-Remove":null},
				"response_body_override":{"winner":"user","literal.key":false,"operations":[
					{"mode":"append","path":"tags","value":"shared"},
					{"mode":"copy_from_header","from":"X-Layer","path":"original"}
				]}
			}`
			request(http.MethodPut, rule, http.StatusOK)
			request(http.MethodPut, rule, http.StatusConflict)
			request(http.MethodPut, `{"routing_group":"beta","model":"other","header_override":{"X-Other":"only"}}`, http.StatusOK)
			for _, body := range []string{
				`{"routing_group":"auto","model":"public","param_override":{"a":1}}`,
				`{"routing_group":"account","model":"public","param_override":{"a":1}}`,
				`{"routing_group":"alpha","model":"missing","param_override":{"a":1}}`,
				`{"routing_group":"alpha","model":"public","response_body_override":{"operations":[{"mode":"set_header","path":"X-Invalid"}]}}`,
				`{"routing_group":"alpha","model":"public","response_header_override":{"Set-Cookie":"invalid"}}`,
				`{"routing_group":"alpha","model":"public","header_override":{"X-A":"a","x-a":"b"}}`,
				`{"routing_group":"alpha","model":"public","header_override":{"X-Invalid":"a\r\nInjected: b"}}`,
				`{"routing_group":"alpha","model":"public","header_override":{"X-Invalid":"{client_header:}"}}`,
				`{"routing_group":"alpha","model":"public","header_override":{"Invalid Name":"x"}}`,
				`{"routing_group":"alpha","model":"public","header_override":{"X-Test":null}}`,
			} {
				request(http.MethodPut, body, http.StatusBadRequest)
			}
			var config struct {
				Data struct {
					Policies []model.UserRequestPolicy `json:"policies"`
					Groups   map[string][]string       `json:"groups"`
				} `json:"data"`
			}
			require.NoError(t, common.Unmarshal(request(http.MethodGet, "", http.StatusOK), &config))
			require.Len(t, config.Data.Policies, 2)
			assert.Equal(t, "user", config.Data.Policies[0].HeaderOverride["X-LAYER"])
			assert.ElementsMatch(t, []string{"public", "other"}, config.Data.Groups["alpha"])
			assert.Error(t, model.UpdateOption(model.UserRequestPolicyOptionPrefix+"42", "[]"))
			model.InitOptionMap()
			require.NotNil(t, model.GetUserRequestPolicy(42, "alpha", "public@temperature:0.2"))
			assert.Nil(t, model.GetUserRequestPolicy(42, "alpha", "other"))
			assert.Nil(t, model.GetUserRequestPolicy(42, "beta", "public"))
			assert.Nil(t, model.GetUserRequestPolicy(43, "alpha", "public"))

			for _, tc := range []struct {
				name                             string
				user                             int
				retry                            bool
				wantRequest, wantResponse, layer string
			}{
				{"auto resolves the user rule", 42, false, `{"tags":["shared"],"temperature":0,"channel":true,"model_only":true}`, `{"winner":"user","tags":["shared"],"model_only":true,"channel":true,"literal.key":false,"original":"upstream"}`, "user"},
				{"shared account does not inherit", 43, false, `{"tags":["shared","channel"],"temperature":0.5,"channel":true,"model_only":true}`, `{"winner":"channel","tags":["shared"],"model_only":true,"channel":true}`, "channel"},
				{"retry changes API group", 42, true, `{"tags":["shared","channel"],"temperature":0.5,"channel":true,"model_only":true}`, `{"winner":"channel","tags":["shared"],"model_only":true,"channel":true}`, "channel"},
			} {
				t.Run(tc.name, func(t *testing.T) {
					w := httptest.NewRecorder()
					c, _ := gin.CreateTestContext(w)
					c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
					common.SetContextKey(c, constant.ContextKeyUserId, tc.user)
					common.SetContextKey(c, constant.ContextKeyUserGroup, "account")
					common.SetContextKey(c, constant.ContextKeyUsingGroup, "auto")
					common.SetContextKey(c, constant.ContextKeyTokenAutoGroups, []string{"alpha", "beta"})
					c.Request.Header.Set("X-Trace", "trace-{api_key}")
					c.Request.Header.Set("X-Pass-Name", "pass")
					c.Request.Header.Set("X-Pass-123", "ignore")
					c.Request.Header.Set("Authorization", "client")
					c.Request.Header.Set("Cookie", "private")
					require.Nil(t, middleware.SetupContextForSelectedChannel(c, channel, "public"))
					info := &relaycommon.RelayInfo{OriginModelName: "public"}
					info.InitChannelMeta(c)
					if tc.retry {
						_, err := relaycommon.ApplyRequestPoliciesWithRelayInfo([]byte(`{"tags":[]}`), info)
						require.NoError(t, err)
						require.Equal(t, "selected", relaycommon.GetEffectiveHeaderOverride(info)["x-user"])
						common.SetContextKey(c, constant.ContextKeyAutoGroup, "beta")
						require.Nil(t, middleware.SetupContextForSelectedChannel(c, channel, "public"))
						info.InitChannelMeta(c)
					}
					// Paths with raw body passthrough still get static overrides.
					resolved, err := relaychannel.ResolveHeaderOverride(info, c)
					require.NoError(t, err)
					assert.Equal(t, tc.layer, resolved["x-layer"])
					body, err := relaycommon.ApplyRequestPoliciesWithRelayInfo([]byte(`{"tags":[]}`), info)
					require.NoError(t, err)
					assert.JSONEq(t, tc.wantRequest, string(body))
					upstream := httptest.NewRequest(http.MethodPost, "/upstream", nil)
					require.NoError(t, relaychannel.ApplyHeaderOverride(info, c, upstream))
					assert.Equal(t, []string{tc.layer}, upstream.Header.Values("X-Layer"))
					assert.Equal(t, tc.layer, upstream.Header.Get("X-Channel-Op"))
					assert.Equal(t, "channel", upstream.Header.Get("X-Model-Op"))
					assert.Equal(t, "kept", upstream.Header.Get("X-Channel"))
					assert.Equal(t, "trace-{api_key}", upstream.Header.Get("X-Model"))
					assert.Equal(t, "Bearer fixture", upstream.Header.Get("Authorization"))
					assert.Equal(t, "pass", upstream.Header.Get("X-Pass-Name"))
					assert.Empty(t, upstream.Header.Get("X-Pass-123"))
					assert.Empty(t, upstream.Header.Get("Cookie"))
					assert.Equal(t, tc.layer == "user", upstream.Header.Get("X-User") == "selected")
					c.Header("X-Layer", "upstream")
					c.Header("Content-Type", "application/json")
					_, err = c.Writer.WriteString(`{"winner":"provider","tags":[]}`)
					require.NoError(t, err)
					assert.JSONEq(t, tc.wantResponse, w.Body.String())
					assert.Equal(t, tc.layer, w.Header().Get("X-Layer"))
					assert.Equal(t, "provider", w.Header().Get("X-Model"))
					assert.Equal(t, "kept", w.Header().Get("X-Channel"))
					if tc.layer == "user" {
						assert.Empty(t, w.Header().Get("X-Remove"))
					} else {
						assert.Equal(t, "channel", w.Header().Get("X-Remove"))
					}
				})
			}
			old := config.Data.Policies[0]
			require.NotEmpty(t, old.Revision)
			update := `{"model":"public","routing_group":"alpha","revision":"` + old.Revision + `","response_body_override":{"winner":"stream"}}`
			request(http.MethodPut, update, http.StatusOK)
			request(http.MethodPut, update, http.StatusConflict)
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
			common.SetContextKey(c, constant.ContextKeyUserId, customer.Id)
			common.SetContextKey(c, constant.ContextKeyUsingGroup, "alpha")
			common.SetContextKey(c, constant.ContextKeyIsStream, true)
			require.Nil(t, middleware.SetupContextForSelectedChannel(c, channel, "public"))
			c.Header("Content-Type", "text/event-stream")
			_, err := c.Writer.WriteString("data: {\"winner\":\"provider\",\"tags\":[]}\n\n")
			require.NoError(t, err)
			_, err = c.Writer.WriteString("data: [DONE]\n\n")
			require.NoError(t, err)
			event, done, ok := strings.Cut(w.Body.String(), "\n\n")
			require.True(t, ok)
			assert.Equal(t, "data: [DONE]\n\n", done)
			assert.JSONEq(t, `{"tags":["shared"],"model_only":true,"channel":true,"winner":"stream"}`, strings.TrimPrefix(event, "data: "))
			assert.Empty(t, w.Header().Get("X-Model"), "SSE cannot source a header from an event")
			assert.Equal(t, "channel", w.Header().Get("X-Layer"))
			require.NoError(t, common.Unmarshal(request(http.MethodGet, "", http.StatusOK), &config))
			revision := config.Data.Policies[0].Revision
			require.NotEqual(t, old.Revision, revision)
			request(http.MethodPut, `{"model":"public","routing_group":"alpha","revision":"`+revision+`"}`, http.StatusOK)
			assert.Nil(t, model.GetUserRequestPolicy(42, "alpha", "public"))
			other := model.GetUserRequestPolicy(42, "beta", "other")
			require.NotNil(t, other)
			assert.Equal(t, "only", other.HeaderOverride["X-Other"])
			testUserCapabilitySelection(t, request)
		})
	}
}

func testUserCapabilitySelection(t *testing.T, request func(string, string, int) []byte) {
	t.Helper()
	const name = "capability-public"
	require.NoError(t, model.SaveModelRequestPolicy(model.ModelRequestPolicy{
		Model: name, ParameterCapabilities: &dto.ParameterCapabilityConfig{Defaults: map[string]dto.ParameterCapability{
			"seconds": {Max: new(30.0)}, "resolution": {AllowedValues: []string{"720p", "1080p", "4K"}},
			"tools": {Supported: new(false)}, "prompt": {Required: new(true)},
		}},
	}))
	var candidates []*model.Channel
	for _, maxSeconds := range []float64{15, 30} {
		codec := "h264"
		if maxSeconds == 30 {
			codec = "vp9"
		}
		ch := &model.Channel{Type: constant.ChannelTypeOpenAI, Key: "private-channel-key", Name: "candidate", Models: name, Group: "alpha,beta", Status: common.ChannelStatusEnabled, ModelMapping: common.GetPointer(`{"capability-public":"vendor"}`)}
		if maxSeconds == 30 {
			ch.SetSetting(dto.ChannelSettings{PassThroughBodyEnabled: true, ResponseHeaderOverride: map[string]any{"X-Private": "private-header-value"}})
		}
		ch.SetOtherSettings(dto.ChannelOtherSettings{ParameterCapabilities: &dto.ParameterCapabilityConfig{Rules: []dto.ModelParameterCapabilityRule{{
			Selector: dto.ParameterCapabilitySelector{Type: "exact", Value: "vendor"},
			Parameters: map[string]dto.ParameterCapability{
				"seconds": {Max: &maxSeconds}, "resolution": {AllowedValues: []string{"720p", "1080p"}},
				"stream": {Supported: new(false), ParticipateInSelection: new(true)},
				"codec":  {AllowedValues: []string{codec}, ParticipateInSelection: new(true)},
			},
		}}}})
		require.NoError(t, model.DB.Create(ch).Error)
		require.NoError(t, ch.AddAbilities(nil))
		candidates = append(candidates, ch)
	}
	const draft = `{"routing_group":"alpha","model":"capability-public","parameter_capabilities":{"defaults":{
		"seconds":{"max":20,"participate_in_selection":true},
		"resolution":{"allowed_values":["1080p","4K"]},
		"tools":{"supported":true},"prompt":{"required":false},
		"stream":{"participate_in_selection":false},
		"temperature":{"max":0.4,"on_violation":"clamp"},
		"debug":{"supported":false,"on_violation":"drop"}
	}}}`
	for _, body := range []string{
		`{"model":"capability-public","routing_group":"alpha","parameter_capabilities":{"defaults":{"seconds":{"max":1,"on_violation":"clamp"}}}}`,
		`{"model":"capability-public","routing_group":"alpha","parameter_capabilities":{"defaults":{"parameters.resolution":{"on_violation":"drop"}}}}`,
		`{"model":"capability-public","routing_group":"alpha","parameter_capabilities":{"defaults":{"temperature":{"min":1,"max":0}}}}`,
	} {
		request(http.MethodPut, body, http.StatusBadRequest)
	}
	request(http.MethodPost, `{"model":"capability-public","routing_group":"account"}`, http.StatusBadRequest)
	request(http.MethodPost, `{"model":"not-in-group","routing_group":"alpha"}`, http.StatusBadRequest)
	preview := request(http.MethodPost, draft, http.StatusOK)
	assert.NotContains(t, string(preview), "private-channel-key")
	assert.NotContains(t, string(preview), "private-header-value")
	assert.Nil(t, model.GetUserRequestPolicy(42, "alpha", name))
	var result struct {
		Data struct {
			Model    map[string]dto.ParameterCapability `json:"model"`
			User     map[string]dto.ParameterCapability `json:"user"`
			Channels []struct {
				PassThrough bool                               `json:"pass_through"`
				Channel     map[string]dto.ParameterCapability `json:"channel"`
				Effective   map[string]dto.ParameterCapability `json:"effective"`
			} `json:"channels"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(preview, &result))
	require.Len(t, result.Data.Channels, 2)
	assert.True(t, result.Data.Channels[1].PassThrough)
	assert.Equal(t, new(30.0), result.Data.Model["seconds"].Max)
	assert.Equal(t, new(20.0), result.Data.User["seconds"].Max)
	assert.Equal(t, new(15.0), result.Data.Channels[0].Channel["seconds"].Max)
	first := result.Data.Channels[0].Effective
	assert.Equal(t, new(20.0), first["seconds"].Max)
	assert.Equal(t, new(20.0), result.Data.Channels[1].Effective["seconds"].Max)
	assert.Equal(t, []string{"1080p", "4K"}, first["resolution"].AllowedValues)
	assert.Equal(t, new(true), first["tools"].Supported)
	assert.Equal(t, new(false), first["prompt"].Required)
	assert.Equal(t, new(false), first["stream"].ParticipateInSelection)
	assert.Nil(t, first["stream"].Supported)
	assert.Equal(t, []string{"h264"}, first["codec"].AllowedValues)
	request(http.MethodPut, draft, http.StatusOK)
	require.NotNil(t, model.GetUserRequestPolicy(42, "alpha", name))
	previousCache := common.MemoryCacheEnabled
	t.Cleanup(func() {
		require.NoError(t, model.DB.Where("channel_id IN ?", []int{candidates[0].Id, candidates[1].Id}).Delete(&model.Ability{}).Error)
		require.NoError(t, model.DB.Where("id IN ?", []int{candidates[0].Id, candidates[1].Id}).Delete(&model.Channel{}).Error)
		model.InitChannelCache()
		common.MemoryCacheEnabled = previousCache
	})
	for _, cached := range []bool{false, true} {
		common.MemoryCacheEnabled = cached
		if cached {
			model.InitChannelCache()
		}
		for _, tc := range []struct {
			uid         int
			group, body string
			want        int
		}{
			{42, "alpha", `{"seconds":18}`, 2}, {42, "alpha", `{"seconds":21}`, 0},
			{42, "alpha", `{"seconds":10,"stream":true}`, 2},
			{42, "alpha", `{"seconds":18,"codec":"vp9"}`, 1},
			{43, "alpha", `{"seconds":21}`, 2}, {42, "beta", `{"seconds":21}`, 2},
		} {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
			c.Set("id", tc.uid)
			p := service.RetryParam{Ctx: c, TokenGroup: tc.group, ModelName: name, RequestBody: []byte(tc.body)}
			filters, err := p.SelectionFilters(tc.group)
			require.NoError(t, err)
			rows, err := model.ListChannelSelectionCandidates(tc.group, name, filters)
			if tc.want == 0 {
				require.ErrorIs(t, err, model.ErrParameterCapabilityUnsupported)
			} else {
				require.NoError(t, err)
			}
			require.Len(t, rows, tc.want)
			if tc.want == 1 {
				assert.Equal(t, candidates[1].Id, rows[0].ChannelId)
			}
		}
		// The same channel belongs to both API groups. A pin must respect
		// the selected group, while ordinary routing can try the next group.
		for _, pinned := range []bool{false, true} {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
			common.SetContextKey(c, constant.ContextKeyUserId, 42)
			common.SetContextKey(c, constant.ContextKeyUserGroup, "account")
			common.SetContextKey(c, constant.ContextKeyUsingGroup, "auto")
			common.SetContextKey(c, constant.ContextKeyTokenAutoGroups, []string{"alpha", "beta"})
			if pinned {
				service.GetChannelConstraints(c).AddPin(hostdto.ChannelPin{ChannelId: candidates[1].Id, Source: hostdto.PinSourceOriginTask})
			}
			p := service.RetryParam{Ctx: c, TokenGroup: "auto", ModelName: name, RequestBody: []byte(`{"seconds":21}`), Retry: new(int)}
			selected, group, selectionErr := service.SelectChannelForRequest(c, name, &p)
			if pinned {
				require.NotNil(t, selectionErr)
				assert.Equal(t, http.StatusBadRequest, selectionErr.StatusCode)
				assert.Nil(t, selected)
				continue
			}
			require.Nil(t, selectionErr)
			require.NotNil(t, selected)
			assert.Equal(t, "beta", group)
			require.Nil(t, middleware.SetupContextForSelectedChannel(c, selected, name))
			assert.False(t, common.GetContextKeyBool(c, constant.ContextKeyUserParameterCapabilities))
		}
	}
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	c.Set("id", 42)
	common.SetContextKey(c, constant.ContextKeyUsingGroup, "alpha")
	candidates[0].ParamOverride = common.GetPointer(`{"temperature":0.9}`)
	require.Nil(t, middleware.SetupContextForSelectedChannel(c, candidates[0], name))
	info := &relaycommon.RelayInfo{OriginModelName: name}
	info.InitChannelMeta(c)
	info.UpstreamModelName = "vendor"
	assert.Equal(t, first, info.ChannelOtherSettings.ParameterCapabilities.Resolve("vendor"))
	out, err := relaycommon.ApplyRequestPoliciesWithRelayInfo([]byte(`{"prompt":"ok","debug":true,"temperature":0.1,"seconds":10}`), info)
	require.NoError(t, err)
	assert.JSONEq(t, `{"prompt":"ok","temperature":0.4,"seconds":10}`, string(out))
	out, err = relaycommon.ApplyRequestPoliciesWithRelayInfo([]byte(`{"seconds":18,"resolution":"4K","tools":[]}`), info)
	require.NoError(t, err)
	assert.JSONEq(t, `{"seconds":18,"resolution":"4K","tools":[],"temperature":0.4}`, string(out))
	for _, body := range []string{`{"seconds":21}`, `{"resolution":"720p"}`, `{"codec":"vp9"}`} {
		_, err = relaycommon.ApplyRequestPoliciesWithRelayInfo([]byte(body), info)
		require.Error(t, err, body)
	}
	common.SetContextKey(c, constant.ContextKeySelectionRequestBody, []byte(`{"prompt":"ok","temperature":0.8}`))
	candidates[0].SetSetting(dto.ChannelSettings{PassThroughBodyEnabled: true})
	require.Nil(t, middleware.SetupContextForSelectedChannel(c, candidates[0], name))
	info.InitChannelMeta(c)
	require.Error(t, relaycommon.CheckMediaTransformPassThrough(info))

	// Removing only this policy restores the channel's limit immediately,
	// including on a context reused for another attempt.
	policies, err := model.ListUserRequestPolicies(42)
	require.NoError(t, err)
	var revision string
	for _, policy := range policies {
		if policy.Model == name && policy.RoutingGroup == "alpha" {
			revision = policy.Revision
		}
	}
	require.NotEmpty(t, revision)
	request(http.MethodPut, `{"routing_group":"alpha","model":"capability-public","parameter_capabilities":{},"revision":"`+revision+`"}`, http.StatusOK)
	assert.Nil(t, model.GetUserRequestPolicy(42, "alpha", name))
	require.Nil(t, middleware.SetupContextForSelectedChannel(c, candidates[0], name))
	info.InitChannelMeta(c)
	assert.False(t, info.HasUserParameterCapabilities)
	assert.Equal(t, new(15.0), info.ChannelOtherSettings.ParameterCapabilities.Resolve("vendor")["seconds"].Max)
	assert.NoError(t, relaycommon.CheckMediaTransformPassThrough(info))
}
