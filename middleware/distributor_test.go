package middleware

import (
	"bytes"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/model_setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

func TestChannelResponseOverride(t *testing.T) {
	originalBlocks := operation_setting.GetErrorSetting().BlockedResponseHeaders
	require.NoError(t, operation_setting.UpdateBlockedResponseHeaders([]string{"X-Blocked"}))
	t.Cleanup(func() {
		require.NoError(t, operation_setting.UpdateBlockedResponseHeaders(originalBlocks))
	})
	channel := &model.Channel{Id: 1}
	channel.SetSetting(dto.ChannelSettings{
		ResponseHeaderOverride: map[string]any{"X-Public": "new", "x-private": nil, "X-Blocked": "hidden"},
		ResponseBodyOverride: map[string]any{
			"model": "alias",
			"operations": []any{
				map[string]any{"mode": "delete", "path": "choices.*.internal"},
				map[string]any{"mode": "set", "path": "usage.total_tokens", "value": 0, "conditions": map[string]any{"model": "alias"}},
			},
		},
	})
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	bindResponseOverride(c, channel.GetSetting())
	original := `{"model":"provider","choices":[{"internal":true,"index":0}],"usage":{"total_tokens":42}}`
	data := []byte(original)
	upstream := &http.Response{StatusCode: http.StatusOK, Header: http.Header{
		"Content-Type": {"application/json; charset=utf-8"}, "X-Public": {"old"},
		"X-Private": {"private"}, "Etag": {"stale"},
	}}
	service.IOCopyBytesGracefully(c, upstream, data)
	result := recorder.Result()
	assert.JSONEq(t, `{"model":"alias","choices":[{"index":0}],"usage":{"total_tokens":0}}`, recorder.Body.String())
	assert.Equal(t, int64(recorder.Body.Len()), result.ContentLength)
	assert.Equal(t, "new", result.Header.Get("X-Public"))
	assert.Empty(t, result.Header.Get("X-Private"))
	assert.Empty(t, result.Header.Get("X-Blocked"))
	assert.Empty(t, result.Header.Get("ETag"))
	assert.Equal(t, original, string(data))
	assert.Equal(t, "old", upstream.Header.Get("X-Public"))
}

func TestChannelResponseOverrideKeepsOriginalEventOnRuleFailure(t *testing.T) {
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	bindResponseOverride(c, dto.ChannelSettings{ResponseBodyOverride: map[string]any{
		"operations": []any{
			map[string]any{"mode": "delete", "path": "debug"},
			map[string]any{"mode": "move", "from": "text", "to": "output"},
		},
	}})
	require.NoError(t, helper.StringData(c, `{"debug":true}`))
	require.NoError(t, helper.StringData(c, `{"debug":true,"text":"hello"}`))
	assert.Equal(t, "data: {\"debug\":true}\n\ndata: {\"output\":\"hello\"}\n\n", recorder.Body.String())
}

func TestChannelResponseOverrideSSEAfterRetry(t *testing.T) {
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	channel := &model.Channel{Id: 1}
	channel.SetSetting(dto.ChannelSettings{
		ResponseHeaderOverride: map[string]any{"X-First": "wrong"},
		ResponseBodyOverride:   map[string]any{"first": true},
	})
	bindResponseOverride(c, channel.GetSetting())
	second := &model.Channel{Id: 2}
	second.SetSetting(dto.ChannelSettings{
		ResponseHeaderOverride: map[string]any{"X-Second": "yes"},
		ResponseBodyOverride: map[string]any{"operations": []any{
			map[string]any{"mode": "replace", "path": "delta", "from": "hello", "to": "welcome", "conditions": map[string]any{"type": "response.output_text.delta"}},
		}},
	})
	bindResponseOverride(c, second.GetSetting())
	helper.SetEventStreamHeaders(c)
	require.NoError(t, helper.PingData(c))
	require.NoError(t, helper.ResponseChunkData(c, dto.ResponsesStreamResponse{Type: "response.output_text.delta"}, `{"type":"response.output_text.delta","delta":"hello"}`))
	assert.Equal(t, ": PING\n\nevent: response.output_text.delta\ndata: {\"type\":\"response.output_text.delta\",\"delta\":\"welcome\"}\n\n", recorder.Body.String())
	require.NoError(t, helper.Done(c))
	assert.True(t, strings.HasSuffix(recorder.Body.String(), "data: [DONE]\n\n"))
	assert.Empty(t, recorder.Result().Header.Get("X-First"))
	assert.Equal(t, "yes", recorder.Result().Header.Get("X-Second"))
}

func TestChannelResponseOverrideReferencesJSON(t *testing.T) {
	originalBlocks := operation_setting.GetErrorSetting().BlockedResponseHeaders
	require.NoError(t, operation_setting.UpdateBlockedResponseHeaders([]string{"X-Blocked"}))
	t.Cleanup(func() {
		require.NoError(t, operation_setting.UpdateBlockedResponseHeaders(originalBlocks))
	})

	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	bindResponseOverride(c, dto.ChannelSettings{
		ResponseHeaderOverride: map[string]any{
			"X-Region":  map[string]any{"from_body": "id"},
			"X-Count":   map[string]any{"from_body": "count"},
			"X-Enabled": map[string]any{"from_body": "enabled"},
			"X-Invalid": map[string]any{"from_body": "invalid"},
			"X-Missing": map[string]any{"from_body": "missing"},
			"X-Object":  map[string]any{"from_body": "object"},
			"X-Blocked": map[string]any{"from_body": "id"},
		},
		ResponseBodyOverride: map[string]any{"operations": []any{
			map[string]any{"mode": "copy_from_header", "from": "x-region", "path": "id"},
			map[string]any{"mode": "copy_from_header", "from": "X-Blocked", "path": "blocked"},
			map[string]any{"mode": "copy_from_header", "from": "X-Absent", "path": "id"},
		}},
	})
	upstream := &http.Response{StatusCode: http.StatusOK, Header: http.Header{
		"Content-Type": {"application/json"}, "X-Region": {"west"}, "X-Blocked": {"private"},
		"X-Invalid": {"keep"}, "X-Missing": {"keep"}, "X-Object": {"keep"},
	}}
	service.IOCopyBytesGracefully(c, upstream, []byte(`{"id":"source-id","count":0,"enabled":false,"invalid":"a\nb","object":{"nested":true}}`))

	result := recorder.Result()
	assert.JSONEq(t, `{"id":"west","count":0,"enabled":false,"invalid":"a\nb","object":{"nested":true}}`, recorder.Body.String())
	assert.Equal(t, "source-id", result.Header.Get("X-Region"))
	assert.Equal(t, "0", result.Header.Get("X-Count"))
	assert.Equal(t, "false", result.Header.Get("X-Enabled"))
	assert.Equal(t, "keep", result.Header.Get("X-Invalid"))
	assert.Equal(t, "keep", result.Header.Get("X-Missing"))
	assert.Equal(t, "keep", result.Header.Get("X-Object"))
	assert.Empty(t, result.Header.Get("X-Blocked"))
	assert.Equal(t, int64(recorder.Body.Len()), result.ContentLength)
}

func TestChannelResponseOverrideReferencesSSE(t *testing.T) {
	for _, pingFirst := range []bool{false, true} {
		t.Run(fmt.Sprintf("ping before first event: %t", pingFirst), func(t *testing.T) {
			recorder := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(recorder)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
			bindResponseOverride(c, dto.ChannelSettings{
				ResponseHeaderOverride: map[string]any{
					"X-Event-Id": map[string]any{"from_body": "id"},
					"X-Region":   "overridden",
				},
				ResponseBodyOverride: map[string]any{"operations": []any{
					map[string]any{"mode": "copy_from_header", "from": "X-Region", "path": "region"},
				}},
			})
			c.Header("X-Region", "west")
			helper.SetEventStreamHeaders(c)
			var prefix string
			if pingFirst {
				require.NoError(t, helper.PingData(c))
				require.True(t, recorder.Flushed)
				prefix = ": PING\n\n"
			}
			require.NoError(t, helper.StringData(c, `{"id":"first"}`))
			assert.Equal(t, prefix+"data: {\"id\":\"first\",\"region\":\"west\"}\n\n", recorder.Body.String())
			require.NoError(t, helper.StringData(c, `{"id":"next"}`))
			require.NoError(t, helper.Done(c))
			assert.True(t, strings.HasSuffix(recorder.Body.String(), "data: {\"id\":\"next\",\"region\":\"west\"}\n\ndata: [DONE]\n\n"))
			assert.Empty(t, recorder.Result().Header.Get("X-Event-Id"))
			assert.Equal(t, "overridden", recorder.Result().Header.Get("X-Region"))
		})
	}
}

func TestChannelResponseOverrideBypass(t *testing.T) {
	for _, tc := range []struct {
		name, media, body string
		status            int
		retry             bool
	}{
		{"binary", "audio/mpeg", `{"id":1}`, 200, false},
		{"public error", "application/json", `{"error":"failed"}`, 400, false},
		{"retry without rules", "application/json", `{"id":1}`, 200, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(recorder)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/completions", nil)
			channel := &model.Channel{Id: 1}
			channel.SetSetting(dto.ChannelSettings{ResponseBodyOverride: map[string]any{"extra": true}})
			bindResponseOverride(c, channel.GetSetting())
			if tc.retry {
				bindResponseOverride(c, dto.ChannelSettings{})
			}
			c.Data(tc.status, tc.media, []byte(tc.body))
			assert.Equal(t, tc.body, recorder.Body.String())
		})
	}
}

func TestChannelResponseOverrideValidation(t *testing.T) {
	for _, raw := range []string{
		`{"response_header_override":{"X-Test":"one\r\ntwo"}}`,
		`{"response_header_override":{"Content-Length":"10"}}`,
		`{"response_header_override":{"Set-Cookie":"bad"}}`,
		`{"response_header_override":{"X-Oneapi-Request-Id":null}}`,
		`{"response_header_override":{"X-Test":false}}`,
		`{"response_header_override":{"X-Test":{"from_body":""}}}`,
		`{"response_header_override":{"X-Test":{"from_body":"id","extra":true}}}`,
		`{"response_header_override":{"X-Test":{"from_body":"id"},"x-test":"static"}}`,
		`{"response_header_override":{"X-Test":"one","x-test":"two"}}`,
		`{"response_body_override":{"operations":"invalid"}}`,
		`{"response_body_override":{"operations":[{"mode":"set_header","path":"X-Test"}]}}`,
		`{"response_body_override":{"operations":[{"mode":"copy_from_header","from":"Set-Cookie","path":"cookie"}]}}`,
		`{"response_body_override":{"operations":[{"mode":"copy_from_header","from":"X-Test"}]}}`,
		`{"response_body_override":{"operations":[{"mode":"set"}]}}`,
		`{"response_body_override":{"operations":[{"mode":"regex_replace","path":"model","from":"["}]}}`,
	} {
		var setting dto.ChannelSettings
		require.NoError(t, common.UnmarshalJsonStr(raw, &setting))
		_, err := relaycommon.CompileResponseOverride(setting)
		assert.Error(t, err, raw)
	}
}

func TestChannelProbeRequiresActiveAdministrator(t *testing.T) {
	for _, tc := range []struct {
		name             string
		id, role, status int
		allowed          bool
	}{
		{"anonymous", 0, common.RoleGuestUser, common.UserStatusEnabled, false},
		{"ordinary user", 1, common.RoleCommonUser, common.UserStatusEnabled, false},
		{"disabled administrator", 1, common.RoleAdminUser, common.UserStatusDisabled, false},
		{"active administrator", 1, common.RoleAdminUser, common.UserStatusEnabled, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
			ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
			ctx.Set("id", tc.id)
			ctx.Set("role", tc.role)
			common.SetContextKey(ctx, constant.ContextKeyUserStatus, tc.status)
			err := SetupContextForChannelProbe(ctx, &model.Channel{Id: 1, Type: constant.ChannelTypeOpenAI, Key: "fixture", Status: common.ChannelStatusEnabled}, "model-a")
			if tc.allowed {
				assert.Nil(t, err)
			} else {
				assert.NotNil(t, err)
			}
		})
	}
}

func TestChannelMatchesExpectedTaskPluginUsesGenericChannelSetting(t *testing.T) {
	channel := &model.Channel{Type: constant.ChannelTypeTaskPlugin}
	channel.SetSetting(dto.ChannelSettings{TaskPluginKey: "generic-alpha"})

	assert.True(t, channelMatchesExpectedTaskPlugin(nil, channel, "generic-alpha"))
	assert.False(t, channelMatchesExpectedTaskPlugin(nil, channel, "generic-beta"))
	assert.False(t, channelMatchesExpectedTaskPlugin(nil, channel, ""))
}

func TestChannelMatchesExpectedTaskPluginUsesPinnedLegacyIndex(t *testing.T) {
	registry := jsplugin.NewRegistry()
	alpha, err := registry.Register(distributorTaskPluginSource("legacy-alpha", constant.ChannelTypeKling), jsplugin.Options{})
	require.NoError(t, err)
	pinnedGeneration := registry.Generation()

	require.NoError(t, registry.Unregister("legacy-alpha"))
	_, err = registry.Register(distributorTaskPluginSource("legacy-beta", constant.ChannelTypeKling), jsplugin.Options{})
	require.NoError(t, err)

	c, _ := gin.CreateTestContext(nil)
	c.Set(jsplugin.ContextKeyPinnedPlugin, jsplugin.PinnedPlugin{
		Generation: pinnedGeneration,
		Plugin:     alpha,
	})
	channel := &model.Channel{Type: constant.ChannelTypeKling}

	assert.True(t, channelMatchesExpectedTaskPlugin(c, channel, "legacy-alpha"))
	assert.False(t, channelMatchesExpectedTaskPlugin(c, channel, "legacy-beta"))
	assert.False(t, channelMatchesExpectedTaskPlugin(c, &model.Channel{Type: constant.ChannelTypeJimeng}, "legacy-alpha"))
}

func setupRoutablePluginChannel(t *testing.T, channelID int) {
	t.Helper()
	setupTaskPluginRouteDB(t)
	previousCache := common.MemoryCacheEnabled
	common.MemoryCacheEnabled = false
	conn, err := model.DB.DB()
	require.NoError(t, err)
	t.Cleanup(func() {
		common.MemoryCacheEnabled = previousCache
		require.NoError(t, conn.Close())
	})
	require.NoError(t, model.DB.AutoMigrate(&model.Ability{}, &model.ModelRoutingPool{}, &model.ChannelModelOverride{}))
	require.NoError(t, model.DB.Create(&model.Ability{Group: "default", Model: "task-model", ChannelId: channelID, Enabled: true}).Error)
}

func TestChannelMatchesExpectedTaskPluginRejectsUnindexedLegacyChannel(t *testing.T) {
	setupRoutablePluginChannel(t, 1)
	registry := jsplugin.NewRegistry()
	plugin, err := registry.Register(distributorTaskPluginSource("legacy-alpha", constant.ChannelTypeKling), jsplugin.Options{})
	require.NoError(t, err)

	c, _ := gin.CreateTestContext(nil)
	common.SetContextKey(c, constant.ContextKeyUsingGroup, "default")
	c.Set(jsplugin.ContextKeyPinnedPlugin, jsplugin.PinnedPlugin{
		Generation: registry.Generation(),
		Plugin:     plugin,
	})

	assert.False(t, channelMatchesExpectedTaskPlugin(c, &model.Channel{Type: constant.ChannelTypeJimeng}, "legacy-alpha"))
	assert.False(t, channelMatchesExpectedTaskPlugin(c, &model.Channel{Type: 0}, "legacy-alpha"))
	assert.True(t, channelMatchesExpectedTaskPlugin(c, &model.Channel{Type: constant.ChannelTypeJimeng}, ""))
	assert.False(t, channelMatchesExpectedTaskPlugin(nil, &model.Channel{Type: constant.ChannelTypeKling}, "legacy-alpha"))

	c.Set("expected_task_plugin_key", "legacy-alpha")
	setupErr := SetupContextForSelectedChannel(c, &model.Channel{Id: 1, Type: constant.ChannelTypeJimeng}, "task-model")
	require.NotNil(t, setupErr)
	assert.Contains(t, setupErr.Error(), "does not match")
}

func TestSharedEndpointRebindsToSelectedLegacyProvider(t *testing.T) {
	setupRoutablePluginChannel(t, 2)
	registry := jsplugin.NewRegistry()
	_, err := registry.Register(distributorEndpointPluginSource("gemini-shared", constant.ChannelTypeGemini), jsplugin.Options{})
	require.NoError(t, err)
	_, err = registry.Register(distributorEndpointPluginSource("vertex-shared", constant.ChannelTypeVertexAi), jsplugin.Options{})
	require.NoError(t, err)
	candidates := registry.Generation().LookupEndpointCandidates("POST", "/v1/responses", "task-model")
	require.Len(t, candidates, 2)

	c, _ := gin.CreateTestContext(nil)
	common.SetContextKey(c, constant.ContextKeyUsingGroup, "default")
	c.Set(jsplugin.ContextKeyPinnedPlugin, jsplugin.PinnedPlugin{Generation: registry.Generation(), Plugin: candidates[0].Plugin})
	c.Set(jsplugin.ContextKeyPinnedEndpoint, jsplugin.PinnedEndpoint{
		Generation: registry.Generation(),
		Plugin:     candidates[0].Plugin,
		Protocol:   candidates[0].Protocol,
		Operation:  candidates[0].Operation,
		Model:      "task-model",
		Candidates: candidates,
	})
	c.Set("expected_task_plugin_key", candidates[0].Plugin.Meta.Key)

	geminiChannel := &model.Channel{Id: 1, Type: constant.ChannelTypeGemini}
	vertexChannel := &model.Channel{Id: 2, Type: constant.ChannelTypeVertexAi}
	assert.True(t, channelMatchesExpectedTaskPlugin(c, geminiChannel, candidates[0].Plugin.Meta.Key))
	assert.True(t, channelMatchesExpectedTaskPlugin(c, vertexChannel, candidates[0].Plugin.Meta.Key))
	assert.False(t, channelMatchesExpectedTaskPlugin(c, &model.Channel{Type: constant.ChannelTypeKling}, candidates[0].Plugin.Meta.Key))

	require.Nil(t, SetupContextForSelectedChannel(c, vertexChannel, "task-model"))
	pinnedValue, exists := c.Get(jsplugin.ContextKeyPinnedEndpoint)
	require.True(t, exists)
	pinned, ok := pinnedValue.(jsplugin.PinnedEndpoint)
	require.True(t, ok)
	assert.Equal(t, "vertex-shared", pinned.Plugin.Meta.Key)
	assert.Equal(t, "vertex-shared", c.GetString("expected_task_plugin_key"))
	assert.Equal(t, "vertex-shared", c.GetString("task_plugin_key"))
	assert.True(t, channelMatchesExpectedTaskPlugin(c, geminiChannel, "vertex-shared"), "a retry may select another declared provider")
}

func distributorTaskPluginSource(key string, channelType int) string {
	return fmt.Sprintf(`
export const meta = {
  apiVersion: 1,
  key: %q,
  name: %q,
  version: "1.0.0",
  author: {name: "Test"},
  channelTypes: [%d],
  models: ["task-model"],
  fetchMode: "per_task",
};
export function buildSubmitRequest() { return {}; }
export function parseSubmitResponse() { return {taskId: "task"}; }
export function buildQueryRequest() { return {}; }
export function parseTaskResult() { return {status: "SUCCESS"}; }
`, key, key, channelType)
}

func distributorEndpointPluginSource(key string, channelType int) string {
	return fmt.Sprintf(`
export const meta = {
  apiVersion: 1,
  key: %q,
  name: %q,
  version: "1.0.0",
  author: {name: "Test"},
  channelTypes: [%d],
  models: ["task-model"],
  fetchMode: "per_task",
  protocols: [{name: "openai_responses", supports: ["stream", "sync", "background"]}],
};
export function buildSubmitRequest() { return {}; }
export function parseSubmitResponse() { return {taskId: "task"}; }
export function buildQueryRequest() { return {}; }
export function parseTaskResult() { return {status: "SUCCESS"}; }
export const protocols = {openai_responses: {
  decodeRequest: function(ctx) { return {kind: "submit", model: "task-model", requestBody: ctx.body.value}; },
  renderEvents: function() { return {events: [], state: null, done: false}; },
  renderFinal: function() { return {output: []}; },
}};
`, key, key, channelType)
}

func TestTokenModelLimitAllowsLegacyAliasAndModifierVariant(t *testing.T) {
	aliasOnly := map[string]bool{"claude-3-7-sonnet-thinking": true}
	assert.True(t, TokenModelLimitAllows(aliasOnly, "claude-3-7-sonnet-thinking"))
	assert.False(t, TokenModelLimitAllows(aliasOnly, "claude-3-7-sonnet"))

	baseOnly := map[string]bool{"claude-3-7-sonnet": true}
	assert.True(t, TokenModelLimitAllows(baseOnly, "claude-3-7-sonnet@thinking:on"))
	assert.True(t, TokenModelLimitAllows(baseOnly, "claude-3-7-sonnet-thinking"))

	wildcard := map[string]bool{"gemini-2.5-flash-thinking-*": true}
	assert.True(t, TokenModelLimitAllows(wildcard, "gemini-2.5-flash-thinking-8192"))
}

// /v1/tools/search and /v1/tools/fetch always route and bill by the DeepSeek
// routing names. A model named in the body is ignored: a chat model there
// would price the call at zero tokens.
func TestGetModelRequestPreservesMultipartWireSizeForUserCapabilities(t *testing.T) {
	old := common.OptionMap
	common.OptionMap = map[string]string{
		model.UserRequestPolicyOptionPrefix + "1201": `[{"routing_group":"default","model":"edit","parameter_capabilities":{"defaults":{"n":{"max":2,"participate_in_selection":true}}}}]`,
	}
	t.Cleanup(func() { common.OptionMap = old })
	var form bytes.Buffer
	writer := multipart.NewWriter(&form)
	require.NoError(t, writer.WriteField("model", "edit"))
	require.NoError(t, writer.WriteField("n", "3"))
	file, err := writer.CreateFormFile("image", "test.png")
	require.NoError(t, err)
	_, err = file.Write([]byte("image-content"))
	require.NoError(t, err)
	require.NoError(t, writer.Close())
	for _, uid := range []int{1201, 1202} {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/images/edits", bytes.NewReader(form.Bytes()))
		c.Request.Header.Set("Content-Type", writer.FormDataContentType())
		common.SetContextKey(c, constant.ContextKeyUserId, uid)
		common.SetContextKey(c, constant.ContextKeyUsingGroup, "default")
		t.Cleanup(func() { common.CleanupBodyStorage(c) })
		request, shouldSelect, err := getModelRequest(c)
		require.NoError(t, err)
		require.True(t, shouldSelect)
		require.Equal(t, "edit", request.Model)
		require.NotNil(t, request.RequestBodySize)
		assert.EqualValues(t, form.Len(), *request.RequestBodySize)
		if uid == 1201 {
			var observations map[string]any
			require.NoError(t, common.Unmarshal(request.RequestBody, &observations))
			assert.Equal(t, 3.0, observations["n"])
			assert.NotContains(t, string(request.RequestBody), "image-content")
		} else {
			assert.Empty(t, request.RequestBody)
		}
		replayed, err := io.ReadAll(c.Request.Body)
		require.NoError(t, err)
		assert.Equal(t, form.Bytes(), replayed)
	}
}

func TestGetModelRequestAssignsDeepSeekToolRoutingNames(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct{ path, body, want string }{
		{"/v1/tools/search", `{"query":"deepseek","count":3}`, constant.DeepSeekSearchModel},
		{"/v1/tools/fetch", `{"url":"https://example.com/"}`, constant.DeepSeekFetchModel},
		{"/v1/tools/search", `{"query":"deepseek","model":"deepseek-flash"}`, constant.DeepSeekSearchModel},
		{"/v1/tools/fetch", `{"url":"https://example.com/","model":"deepseek-v4-pro"}`, constant.DeepSeekFetchModel},
	} {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.body))
		c.Request.Header.Set("Content-Type", "application/json")
		modelRequest, shouldSelectChannel, err := getModelRequest(c)
		require.NoError(t, err, tc.body)
		assert.True(t, shouldSelectChannel, tc.body)
		assert.Equal(t, tc.want, modelRequest.Model, tc.body)
	}
}

func TestTokenModelLimitAllowsExemptAtNameByFullName(t *testing.T) {
	settings := model_setting.GetGlobalSettings()
	original := append([]string(nil), settings.ThinkingModelBlacklist...)
	t.Cleanup(func() { settings.ThinkingModelBlacklist = original })
	settings.ThinkingModelBlacklist = append(original, "re:.*@sha256:.*")

	fullOnly := map[string]bool{"opaque@sha256:deadbeef": true}
	assert.True(t, TokenModelLimitAllows(fullOnly, "opaque@sha256:deadbeef"))

	baseOnly := map[string]bool{"opaque": true}
	assert.False(t, TokenModelLimitAllows(baseOnly, "opaque@sha256:deadbeef"))
}

func TestDistributeModelNotFoundByProtocol(t *testing.T) {
	require.NoError(t, i18n.Init())
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			var driver gorm.Dialector
			if dialect == "sqlite" {
				driver = sqlite.Open(":memory:")
			} else {
				dsn := os.Getenv("TEST_" + strings.ToUpper(dialect) + "_DSN")
				if dsn == "" {
					t.Skip("database test DSN not configured")
				}
				if dialect == "mysql" {
					driver = mysql.Open(dsn)
				} else {
					driver = postgres.Open(dsn)
				}
			}
			db, err := gorm.Open(driver, &gorm.Config{NamingStrategy: schema.NamingStrategy{TablePrefix: "dist_" + common.GetUUID()[:12] + "_"}})
			require.NoError(t, err)
			sqlDB, err := db.DB()
			require.NoError(t, err)
			sqlDB.SetMaxOpenConns(1)
			previousDB, previousType := model.DB, common.MainDatabaseType()
			model.DB = db
			common.SetMainDatabaseType(common.DatabaseType(dialect))
			tables := []any{&model.Channel{}, &model.Ability{}, &model.ModelRoutingPool{}, &model.ChannelModelOverride{}}
			t.Cleanup(func() {
				model.DB = previousDB
				common.SetMainDatabaseType(previousType)
				if previousDB != nil && common.MemoryCacheEnabled {
					model.InitChannelCache()
				}
				assert.NoError(t, db.Migrator().DropTable(tables...))
				assert.NoError(t, sqlDB.Close())
			})
			require.NoError(t, db.AutoMigrate(tables...))
			testModelDistributionErrors(t)
		})
	}
}

func testModelDistributionErrors(t *testing.T) {
	t.Helper()
	previousCache, previousHide := common.MemoryCacheEnabled, operation_setting.ShouldHideErrorDetails()
	t.Cleanup(func() {
		common.MemoryCacheEnabled = previousCache
		operation_setting.UpdateHideErrorDetails(previousHide)
	})
	for _, channel := range []model.Channel{
		{Id: 1, Type: constant.ChannelTypeOpenAI, Group: "default", Models: "available", Status: common.ChannelStatusEnabled, Key: "test-key"},
		{Id: 2, Type: constant.ChannelTypeOpenAI, Group: "default", Models: "qwen3-max,available", Status: common.ChannelStatusAutoDisabled},
	} {
		require.NoError(t, model.DB.Create(&channel).Error)
		require.NoError(t, channel.AddAbilities(nil))
	}

	router := gin.New()
	router.Use(RequestId(), func(c *gin.Context) {
		common.SetContextKey(c, constant.ContextKeyUsingGroup, c.Query("group"))
		common.SetContextKey(c, constant.ContextKeyUserGroup, "default")
		common.SetContextKey(c, constant.ContextKeyTokenAutoGroups, []string{"default"})
	}, Distribute())
	router.POST("/v1/*endpoint", func(c *gin.Context) {
		assert.Equal(t, 1, c.GetInt("channel_id"))
		c.Status(http.StatusNoContent)
	})
	for _, cached := range []bool{false, true} {
		common.MemoryCacheEnabled = cached
		if cached {
			model.InitChannelCache()
		}
		for _, tc := range []struct {
			path, group, name string
			status            int
			want              string
			hide              bool
		}{
			{"chat/completions", "default", "missing", 404, `{"error":{"type":"resource_not_found_error","message":%q}}`, false},
			{"responses", "default", "missing", 400, `{"error":{"type":"invalid_request_error","code":"model_not_found","message":%q}}`, false},
			{"messages", "default", "missing", 404, `{"type":"error","error":{"type":"resource_not_found_error","message":%q}}`, false},
			{"responses", "auto", "missing", 400, `{"error":{"type":"invalid_request_error","code":"model_not_found","message":%q}}`, true},
			{"chat/completions", "default", "qwen3-max", 503, "", false},
			{"responses", "auto", "qwen3-max", 503, "", false},
			{"messages", "default", "qwen3-max@thinking:on", 503, "", false},
			{"chat/completions", "default", "available", 204, "", false},
			{"chat/completions", "other", "available", 404, `{"error":{"type":"resource_not_found_error","message":%q}}`, false},
			{"embeddings", "default", "missing", 503, "", false},
		} {
			t.Run(fmt.Sprintf("cached=%t/%s/%s/%s", cached, tc.path, tc.group, tc.name), func(t *testing.T) {
				operation_setting.UpdateHideErrorDetails(tc.hide)
				request := httptest.NewRequest(http.MethodPost, "/v1/"+tc.path+"?group="+tc.group, strings.NewReader(fmt.Sprintf(`{"model":%q}`, tc.name)))
				request.Header.Set("Content-Type", "application/json")
				request.Header.Set("Accept-Language", "en")
				recorder := httptest.NewRecorder()
				router.ServeHTTP(recorder, request)
				require.Equal(t, tc.status, recorder.Code, recorder.Body.String())
				if tc.want == "" {
					return
				}
				id := recorder.Header().Get(common.RequestIdKey)
				require.NotEmpty(t, id)
				message := common.MessageWithRequestId("Model "+tc.name+" was not found", id)
				if tc.hide {
					message = service.PublicErrorMessage(id)
				}
				assert.JSONEq(t, fmt.Sprintf(tc.want, message), recorder.Body.String())
			})
		}
	}
}

func TestDistributeHidesTaskPluginDetailsButLogsDiagnostics(t *testing.T) {
	setupTaskPluginRouteDB(t)
	require.NoError(t, model.DB.AutoMigrate(&model.ModelRoutingPool{}, &model.ChannelModelOverride{}))
	require.NoError(t, i18n.Init())
	previousHideDetails := operation_setting.ShouldHideErrorDetails()
	operation_setting.UpdateHideErrorDetails(false)
	t.Cleanup(func() { operation_setting.UpdateHideErrorDetails(previousHideDetails) })
	previousCacheEnabled := common.MemoryCacheEnabled
	common.MemoryCacheEnabled = true
	t.Cleanup(func() { common.MemoryCacheEnabled = previousCacheEnabled })

	const group = "private-plugin-error-test-group"
	for _, locale := range []struct{ language, message string }{
		{"en", "No available channel for model task-model under group " + group + ": the model is claimed by a task plugin, which has no enabled channel serving it (distributor)"},
		{"zh-CN", "分组 " + group + " 下模型 task-model 无可用渠道：该模型由任务插件认领，但当前没有启用的渠道可服务此模型（distributor）"},
		{"zh-TW", "分組 " + group + " 下模型 task-model 無可用管道：該模型由任務插件認領，但目前沒有啟用的管道可服務此模型（distributor）"},
	} {
		for _, providerCount := range []int{1, 2} {
			t.Run(fmt.Sprintf("%s/%d_providers", locale.language, providerCount), func(t *testing.T) {
				registry := jsplugin.NewRegistry()
				keys := []string{"private-provider-alpha", "private-provider-beta"}[:providerCount]
				for index, key := range keys {
					_, err := registry.Register(distributorEndpointPluginSource(key, constant.ChannelTypeKling+index), jsplugin.Options{})
					require.NoError(t, err)
				}
				generation := registry.Generation()
				candidates := generation.LookupEndpointCandidates("POST", "/v1/responses", "task-model")
				require.Len(t, candidates, providerCount)

				var logs bytes.Buffer
				common.LogWriterMu.Lock()
				previousWriter := gin.DefaultErrorWriter
				gin.DefaultErrorWriter = &logs
				common.LogWriterMu.Unlock()
				t.Cleanup(func() {
					common.LogWriterMu.Lock()
					gin.DefaultErrorWriter = previousWriter
					common.LogWriterMu.Unlock()
				})

				router := gin.New()
				router.POST("/v1/responses", RequestId(), func(c *gin.Context) {
					c.Set("role", common.RoleCommonUser)
					common.SetContextKey(c, constant.ContextKeyUsingGroup, group)
					c.Set("resolved_task_model", "task-model")
					c.Set("expected_task_plugin_key", keys[0])
					c.Set(jsplugin.ContextKeyPinnedPlugin, jsplugin.PinnedPlugin{Generation: generation, Plugin: candidates[0].Plugin})
					if providerCount > 1 {
						c.Set(jsplugin.ContextKeyPinnedEndpoint, jsplugin.PinnedEndpoint{
							Generation: generation, Plugin: candidates[0].Plugin,
							Protocol: candidates[0].Protocol, Operation: candidates[0].Operation,
							Model: "task-model", Candidates: candidates,
						})
					}
				}, Distribute(), func(c *gin.Context) {
					t.Error("unavailable requests must stop before the relay handler")
					c.Status(http.StatusNoContent)
				})
				request := httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
				request.Header.Set("Accept-Language", locale.language)
				recorder := httptest.NewRecorder()
				router.ServeHTTP(recorder, request)

				require.Equal(t, http.StatusServiceUnavailable, recorder.Code)
				requestID := recorder.Header().Get(common.RequestIdKey)
				require.NotEmpty(t, requestID)
				assert.JSONEq(t, fmt.Sprintf(`{"error":{"message":%q,"type":"new_api_error","code":"model_not_found"}}`,
					locale.message+" (request id: "+requestID+")"), recorder.Body.String())
				assert.NotContains(t, recorder.Body.String(), "disable or override")
				for _, key := range keys {
					assert.NotContains(t, recorder.Body.String(), key)
					assert.Contains(t, logs.String(), key)
				}
				assert.Contains(t, logs.String(), requestID)
				assert.Contains(t, logs.String(), `group="`+group+`"`)
				assert.Contains(t, logs.String(), `model="task-model"`)
				assert.Contains(t, logs.String(), "reason=no_eligible_channel")
			})
		}
	}
}

func TestNoAvailableChannelMessageWithoutPlugin(t *testing.T) {
	require.NoError(t, i18n.Init())
	plain, _ := gin.CreateTestContext(nil)
	plain.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	plain.Request.Header.Set("Accept-Language", "en")
	generic := noAvailableChannelMessage(plain, "default", "gpt-4o")
	assert.NotContains(t, generic, "task plugin")
	assert.Contains(t, generic, "gpt-4o")
}

func TestSharedEndpointRebindsToSelectedType61Plugin(t *testing.T) {
	setupRoutablePluginChannel(t, 2)
	registry := jsplugin.NewRegistry()
	for _, key := range []string{"alpha", "beta"} {
		source := strings.Replace(distributorEndpointPluginSource(key, 0), "channelTypes: [0],", "", 1)
		_, err := registry.Register(source, jsplugin.Options{})
		require.NoError(t, err)
	}
	generation := registry.Generation()
	candidates := generation.LookupEndpointCandidates("POST", "/v1/responses", "task-model")
	require.Len(t, candidates, 2)
	c, _ := gin.CreateTestContext(nil)
	common.SetContextKey(c, constant.ContextKeyUsingGroup, "default")
	c.Set(jsplugin.ContextKeyPinnedPlugin, jsplugin.PinnedPlugin{Generation: generation, Plugin: candidates[0].Plugin})
	c.Set(jsplugin.ContextKeyPinnedEndpoint, jsplugin.PinnedEndpoint{Generation: generation, Plugin: candidates[0].Plugin, Protocol: candidates[0].Protocol, Operation: candidates[0].Operation, Model: "task-model", Candidates: candidates})
	c.Set("expected_task_plugin_key", "alpha")
	channel := &model.Channel{Id: 2, Type: constant.ChannelTypeTaskPlugin}
	channel.SetSetting(dto.ChannelSettings{TaskPluginKey: "unrelated"})
	assert.False(t, channelMatchesExpectedTaskPlugin(c, channel, "alpha"))
	channel.SetSetting(dto.ChannelSettings{TaskPluginKey: "beta"})
	require.Nil(t, SetupContextForSelectedChannel(c, channel, "task-model"))
	assert.Equal(t, "beta", c.GetString("task_plugin_key"))
	assert.Equal(t, "beta", c.GetString("expected_task_plugin_key"))
	assert.Equal(t, "beta", c.MustGet(jsplugin.ContextKeyPinnedEndpoint).(jsplugin.PinnedEndpoint).Plugin.Meta.Key)
}

// On a native path two plugins declare, the selected channel names the
// executing plugin, which takes over the route and the task identity.
func TestSharedNativeRouteRebindsToSelectedPlugin(t *testing.T) {
	setupRoutablePluginChannel(t, 3)
	registry := jsplugin.NewRegistry()
	for _, key := range []string{"route-alpha", "route-beta"} {
		_, err := registry.Register(fmt.Sprintf(`
export const meta = {apiVersion: 1, key: %q, name: %q, version: "1.0.0", author: {name: "Test"}, models: ["task-model"], fetchMode: "per_task",
	routes: [{method: "POST", path: "/probe/v1/jobs", type: "submit", decode: "decode", render: "render"}]};
export const native = {decode() { return {}; }, render() { return {}; }};
export function buildSubmitRequest() { return {}; }
export function parseSubmitResponse() { return {}; }
export function buildQueryRequest() { return {}; }
export function parseTaskResult() { return {}; }
`, key, key), jsplugin.Options{})
		require.NoError(t, err)
	}
	generation := registry.Generation()
	candidates := generation.LookupDeclaredRoutes("POST", "/probe/v1/jobs")
	require.Len(t, candidates, 2)
	c, _ := gin.CreateTestContext(nil)
	common.SetContextKey(c, constant.ContextKeyUsingGroup, "default")
	c.Set(jsplugin.ContextKeyPinnedPlugin, jsplugin.PinnedPlugin{Generation: generation, Plugin: candidates[0].Plugin})
	c.Set(jsplugin.ContextKeyPinnedRoute, jsplugin.PinnedRoute{Generation: generation, Plugin: candidates[0].Plugin, Route: candidates[0].Route, Candidates: candidates})
	c.Set("expected_task_plugin_key", "route-alpha")
	channel := &model.Channel{Id: 3, Type: constant.ChannelTypeTaskPlugin}
	channel.SetSetting(dto.ChannelSettings{TaskPluginKey: "unrelated"})
	assert.False(t, channelMatchesExpectedTaskPlugin(c, channel, "route-alpha"))
	channel.SetSetting(dto.ChannelSettings{TaskPluginKey: "route-beta"})

	require.Nil(t, SetupContextForSelectedChannel(c, channel, "task-model"))
	pinned := c.MustGet(jsplugin.ContextKeyPinnedRoute).(jsplugin.PinnedRoute)
	assert.Same(t, candidates[1].Plugin, pinned.Plugin)
	assert.Equal(t, candidates[1].Route, pinned.Route)
	assert.Same(t, candidates[1].Plugin, c.MustGet(jsplugin.ContextKeyPinnedPlugin).(jsplugin.PinnedPlugin).Plugin)
	for _, key := range []string{"expected_task_plugin_key", "task_plugin_key", "platform"} {
		assert.Equal(t, "route-beta", c.GetString(key), key)
	}
}

func TestChannelMatchesExpectedTaskPluginUsesNewAPIExtensions(t *testing.T) {
	channel := &model.Channel{Type: constant.ChannelTypeNewAPI}
	channel.SetSetting(dto.ChannelSettings{TaskPluginKey: "single", TaskExtendPluginKeys: []string{"ext-alpha", "ext-beta"}})

	assert.True(t, channelMatchesExpectedTaskPlugin(nil, channel, "ext-alpha"))
	assert.True(t, channelMatchesExpectedTaskPlugin(nil, channel, "single"), "the single key stays valid on a New API channel")
	assert.False(t, channelMatchesExpectedTaskPlugin(nil, channel, "ext-gamma"))
	assert.True(t, channelMatchesExpectedTaskPlugin(nil, channel, ""), "requests without a pinned plugin still use the gateway")
	assert.False(t, channelMatchesExpectedTaskPlugin(nil, &model.Channel{Type: constant.ChannelTypeNewAPI}, "ext-alpha"))
}

func TestSharedEndpointRebindsToBoundNewAPIExtension(t *testing.T) {
	setupRoutablePluginChannel(t, 3)
	registry := jsplugin.NewRegistry()
	for _, key := range []string{"alpha", "beta"} {
		source := strings.Replace(distributorEndpointPluginSource(key, 0), "channelTypes: [0],", "", 1)
		_, err := registry.Register(source, jsplugin.Options{})
		require.NoError(t, err)
	}
	generation := registry.Generation()
	candidates := generation.LookupEndpointCandidates("POST", "/v1/responses", "task-model")
	require.Len(t, candidates, 2)
	pin := func(expected string) *gin.Context {
		pinned := candidates[0]
		if candidates[1].Plugin.Meta.Key == expected {
			pinned = candidates[1]
		}
		c, _ := gin.CreateTestContext(nil)
		common.SetContextKey(c, constant.ContextKeyUsingGroup, "default")
		c.Set(jsplugin.ContextKeyPinnedPlugin, jsplugin.PinnedPlugin{Generation: generation, Plugin: pinned.Plugin})
		c.Set(jsplugin.ContextKeyPinnedEndpoint, jsplugin.PinnedEndpoint{Generation: generation, Plugin: pinned.Plugin, Protocol: pinned.Protocol, Operation: pinned.Operation, Model: "task-model", Candidates: candidates})
		c.Set("expected_task_plugin_key", expected)
		return c
	}

	channel := &model.Channel{Id: 3, Type: constant.ChannelTypeNewAPI}
	channel.SetSetting(dto.ChannelSettings{TaskExtendPluginKeys: []string{"unrelated"}})
	assert.False(t, channelMatchesExpectedTaskPlugin(pin("alpha"), channel, "alpha"))

	channel.SetSetting(dto.ChannelSettings{TaskExtendPluginKeys: []string{"beta"}})
	c := pin("alpha")
	require.Nil(t, SetupContextForSelectedChannel(c, channel, "task-model"))
	assert.Equal(t, "beta", c.GetString("task_plugin_key"), "the only bound candidate executes")
	assert.Equal(t, "beta", c.GetString("expected_task_plugin_key"))
	assert.Equal(t, "beta", c.MustGet(jsplugin.ContextKeyPinnedEndpoint).(jsplugin.PinnedEndpoint).Plugin.Meta.Key)

	channel.SetSetting(dto.ChannelSettings{TaskExtendPluginKeys: []string{"alpha", "beta"}})
	c = pin("beta")
	require.Nil(t, SetupContextForSelectedChannel(c, channel, "task-model"))
	assert.Equal(t, "alpha", c.GetString("task_plugin_key"), "the first bound candidate executes regardless of the earlier pin")
	assert.Equal(t, "alpha", c.MustGet(jsplugin.ContextKeyPinnedEndpoint).(jsplugin.PinnedEndpoint).Plugin.Meta.Key)
}
