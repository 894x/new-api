package router

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	projecti18n "github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	pluginruntime "github.com/QuantumNous/new-api/pkg/jsplugin"
	builtinplugins "github.com/QuantumNous/new-api/plugins"
	pluginadaptor "github.com/QuantumNous/new-api/relay/channel/task/jsplugin"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type videoPluginE2EState struct {
	mu        sync.Mutex
	requests  []string
	durations []any
}

type videoPluginE2EFixture struct {
	gateway, upstream *httptest.Server
	state             *videoPluginE2EState
	user              model.User
	adminToken        string
}

func setupVideoPluginE2E(t *testing.T) *videoPluginE2EFixture {
	t.Helper()
	setupRelayRouterTestDB(t)
	require.NoError(t, projecti18n.Init())
	require.NoError(t, model.DB.AutoMigrate(&model.Channel{}, &model.ChannelModelOverride{}, &model.Log{}, &model.Task{}, &model.UserSubscription{}, &model.Option{}, &model.UserSession{}, &model.AuthFlow{}, &model.TwoFA{}, &model.CustomOAuthProvider{}, &model.UserOAuthBinding{}, &model.Setup{}))
	sqlDB, err := model.DB.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	previousCache, previousSetup := common.MemoryCacheEnabled, constant.Setup
	previousFetch := *system_setting.GetFetchSetting()
	previousOptions := common.OptionMap
	common.MemoryCacheEnabled, constant.Setup = true, true
	system_setting.GetFetchSetting().AllowPrivateIp = true
	system_setting.GetFetchSetting().AllowedPorts = []string{"1-65535"}
	t.Cleanup(func() {
		common.MemoryCacheEnabled = previousCache
		constant.Setup = previousSetup
		*system_setting.GetFetchSetting() = previousFetch
		common.OptionMap = previousOptions
	})
	ratio_setting.InitRatioSettings()
	model.InitOptionMap()
	service.InitHttpClient()
	f := &videoPluginE2EFixture{state: &videoPluginE2EState{}}
	f.upstream = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		if r.Method == http.MethodPost {
			if err := common.DecodeJson(r.Body, &payload); err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
		}
		var source string
		if content, ok := payload["content"].([]any); ok {
			for _, item := range content {
				part, _ := item.(map[string]any)
				imageURL, _ := part["image_url"].(map[string]any)
				if value, ok := imageURL["url"].(string); ok {
					source = value
				}
			}
		}
		f.state.mu.Lock()
		f.state.requests = append(f.state.requests, source)
		f.state.durations = append(f.state.durations, payload["duration"])
		n := len(f.state.requests)
		f.state.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"id":"upstream-e2e-%d"}`, n)
	}))
	t.Cleanup(f.upstream.Close)
	password, err := common.Password2Hash("Asset-E2E-Password-2026!")
	require.NoError(t, err)
	f.user = model.User{Username: "asset-e2e-admin", AffCode: "e2eadmin", Password: password, DisplayName: "Asset E2E", Role: common.RoleRootUser, Status: common.UserStatusEnabled, Group: "default", Quota: 10000000, AuthVersion: 1}
	require.NoError(t, model.DB.Create(&f.user).Error)
	require.NoError(t, model.DB.Create(&model.Token{UserId: f.user.Id, Key: "assete2euserkey", Status: common.TokenStatusEnabled, ExpiredTime: -1, UnlimitedQuota: true}).Error)
	other := model.User{Username: "asset-e2e-other", AffCode: "e2eother", Role: common.RoleCommonUser, Status: common.UserStatusEnabled, Group: "default", Quota: 1000000, AuthVersion: 1}
	require.NoError(t, model.DB.Create(&other).Error)
	require.NoError(t, model.DB.Create(&model.Token{UserId: other.Id, Key: "assete2eotherkey", Status: common.TokenStatusEnabled, ExpiredTime: -1, UnlimitedQuota: true}).Error)
	bundle, err := service.CreateLoginSession(f.user.Id, "password", "127.0.0.1", "asset-e2e")
	require.NoError(t, err)
	f.adminToken = bundle.AccessToken
	channel := model.Channel{Type: constant.ChannelTypeDoubaoVideo, Name: "asset-e2e-video", Key: "e2e-upstream-key", Status: common.ChannelStatusEnabled, BaseURL: common.GetPointer(f.upstream.URL), Models: "doubao-seedance-2-0-260128", Group: "default"}
	require.NoError(t, model.DB.Create(&channel).Error)
	require.NoError(t, channel.AddAbilities(nil))
	model.InitChannelCache()
	engine := gin.New()
	engine.Use(gin.Recovery(), middleware.BodyStorageCleanup())
	SetApiRouter(engine)
	SetVideoRouter(engine)
	SetTaskPluginProtocolRouter(engine)
	previousRegistry := pluginruntime.DefaultRegistry
	pluginruntime.DefaultRegistry = pluginruntime.NewRegistry()
	t.Cleanup(func() { pluginruntime.DefaultRegistry = previousRegistry })
	for _, key := range []string{"doubao", "sora"} {
		source, err := builtinplugins.Source(key)
		require.NoError(t, err)
		_, err = pluginruntime.DefaultRegistry.RegisterFactory(source, pluginruntime.Options{Key: key})
		require.NoError(t, err)
	}
	pluginDispatcher := SetPluginRouter(engine)
	engine.NoRoute(pluginDispatcher)
	f.gateway = httptest.NewServer(engine)
	t.Cleanup(f.gateway.Close)
	return f
}

func (f *videoPluginE2EFixture) request(t *testing.T, method, path, token string, payload any) (int, http.Header, []byte) {
	t.Helper()
	var body io.Reader
	if payload != nil {
		data, err := common.Marshal(payload)
		require.NoError(t, err)
		body = bytes.NewReader(data)
	}
	r, err := http.NewRequest(method, f.gateway.URL+path, body)
	require.NoError(t, err)
	r.Header.Set("Content-Type", "application/json")
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	client := &http.Client{Timeout: 30 * time.Second}
	response, err := client.Do(r)
	require.NoError(t, err)
	defer response.Body.Close()
	data, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	return response.StatusCode, response.Header, data
}

func TestLinshuaiOfficialModelRouting(t *testing.T) {
	setupRelayRouterTestDB(t)
	require.NoError(t, projecti18n.Init())
	require.NoError(t, model.DB.AutoMigrate(&model.Channel{}, &model.ChannelModelOverride{}))
	ratio_setting.InitRatioSettings()
	previousCache := common.MemoryCacheEnabled
	common.MemoryCacheEnabled = true
	t.Cleanup(func() { common.MemoryCacheEnabled = previousCache })

	user := model.User{Username: "linshuai-routing", Group: "default", Status: common.UserStatusEnabled}
	require.NoError(t, model.DB.Create(&user).Error)
	require.NoError(t, model.DB.Create(&model.Token{
		UserId: user.Id, Key: "linshuairoutingtest", Status: common.TokenStatusEnabled, ExpiredTime: -1, UnlimitedQuota: true,
	}).Error)
	const (
		pro   = "doubao-seedance-2-5-260628"
		flash = "doubao-seedance-2-5-flash-261115"
		fast  = "doubao-seedance-2-0-fast-260128"
		h3    = "MiniMax-H3"
		wan   = "happywan"
	)
	primaryModels := []string{pro, flash, fast, h3, wan}
	primaryMapping := map[string]string{pro: "sd25-1-pro", flash: "sd25-1-flash", fast: "2.0fast"}
	secondaryModels := []string{pro, fast}
	secondaryMapping := map[string]string{pro: "sd2.5", fast: "sd2.0-fast"}
	for _, fixture := range []struct {
		id       int
		priority int64
		models   []string
		mapping  map[string]string
	}{
		{215, 20, primaryModels, primaryMapping},
		{216, 10, secondaryModels, secondaryMapping},
	} {
		mapping, err := common.Marshal(fixture.mapping)
		require.NoError(t, err)
		channel := model.Channel{
			Id: fixture.id, Name: "Linshuai fixture", Type: constant.ChannelTypeTaskPlugin,
			Group: "default", Key: "test-key", BaseURL: common.GetPointer("https://example.invalid"),
			Status: common.ChannelStatusEnabled, Priority: &fixture.priority,
			Models: strings.Join(fixture.models, ","), ModelMapping: common.GetPointer(string(mapping)),
			Setting: common.GetPointer(`{"task_plugin_key":"linshuai"}`),
		}
		require.NoError(t, model.DB.Create(&channel).Error)
		require.NoError(t, channel.AddAbilities(nil))
	}
	model.InitChannelCache()

	engine := gin.New()
	engine.Use(middleware.BodyStorageCleanup())
	endpoints := []struct{ path, protocol string }{
		{"/v1/videos", "openai_video"},
		{"/v1/video/generations", "video_generations"},
	}
	for _, endpoint := range endpoints {
		handlers, err := taskPluginProtocolHandlers(endpoint.protocol, "create")
		require.NoError(t, err)
		// Build the actual upstream payload without sending it or charging the user.
		handlers[len(handlers)-1] = func(c *gin.Context) {
			pinned := c.MustGet(pluginruntime.ContextKeyPinnedEndpoint).(pluginruntime.PinnedEndpoint)
			info, err := relaycommon.GenRelayInfo(c, types.RelayFormatTask, nil, nil)
			require.NoError(t, err)
			info.InitChannelMeta(c)
			require.NoError(t, helper.ModelMappedHelper(c, info, nil))
			adaptor := pluginadaptor.New(pinned.Plugin)
			adaptor.Init(info)
			require.Nil(t, adaptor.ValidateRequestAndSetAction(c, info))
			require.Nil(t, adaptor.ValidateMappedRequest(c, info))
			body, err := adaptor.BuildRequestBody(c, info)
			require.NoError(t, err)
			var payload map[string]any
			require.NoError(t, common.DecodeJson(body, &payload))
			c.JSON(http.StatusOK, gin.H{
				"channel": common.GetContextKeyInt(c, constant.ContextKeyChannelId),
				"plugin":  pinned.Plugin.Meta.Key, "model": info.OriginModelName, "payload": payload,
			})
		}
		engine.POST(endpoint.path, handlers...)
	}
	checkRoutes := func(channel int, models []string, mapping map[string]string) {
		for _, endpoint := range endpoints {
			for _, name := range models {
				body, err := common.Marshal(gin.H{"model": name, "prompt": "A wave", "resolution": "720p", "seconds": 10})
				require.NoError(t, err)
				request := httptest.NewRequest(http.MethodPost, endpoint.path, bytes.NewReader(body))
				request.Header.Set("Content-Type", "application/json")
				request.Header.Set("Authorization", "Bearer linshuairoutingtest")
				response := httptest.NewRecorder()
				engine.ServeHTTP(response, request)
				require.Equal(t, http.StatusOK, response.Code, "%s %s: %s", endpoint.path, name, response.Body.String())
				upstream := mapping[name]
				if upstream == "" {
					upstream = name
				}
				expected, err := common.Marshal(gin.H{
					"channel": channel, "plugin": "linshuai", "model": name,
					"payload": gin.H{"model": upstream, "prompt": "A wave", "resolution": "720p", "seconds": 10},
				})
				require.NoError(t, err)
				assert.JSONEq(t, string(expected), response.Body.String(), "%s %s", endpoint.path, name)
			}
		}
	}
	checkRoutes(215, primaryModels, primaryMapping)
	require.True(t, model.UpdateChannelStatus(215, "test-key", common.ChannelStatusManuallyDisabled, "local routing test"))
	checkRoutes(216, secondaryModels, secondaryMapping)
}

func TestParameterPolicyV2VideoEntryPoints(t *testing.T) {
	const name = "doubao-seedance-2-0-260128"
	f := setupVideoPluginE2E(t)
	require.NoError(t, model.MigrateGrossProfit(model.DB))
	src, err := model.InspectParameterPolicySources(name, f.user.Id)
	require.NoError(t, err)
	draft := model.ParameterPolicyRelease{SourceDigest: src.SourceDigest, UserID: f.user.Id, Channels: src.Channels,
		Model: model.ModelRequestPolicy{PolicyVersion: 2, Model: name,
			ParameterCapabilities: &dto.ParameterCapabilityConfig{Defaults: map[string]dto.ParameterCapability{
				"duration":       {Max: new(5.0), Required: new(true)},
				"content.*.text": {NonEmpty: new(true)},
			}},
			ParamOverride: map[string]any{"duration": 6.0},
		},
	}
	for id, ch := range draft.Channels {
		ch.PolicyVersion = 2
		ch.ParameterCapabilities = &dto.ParameterCapabilityConfig{Defaults: map[string]dto.ParameterCapability{"duration": {AllowedValues: []string{"6"}, Required: new(true), ParticipateInSelection: new(true)}}}
		draft.Channels[id] = ch
	}
	active, err := model.PublishParameterPolicy(draft, "")
	require.NoError(t, err)
	t.Cleanup(func() {
		_, err := model.RollbackParameterPolicy(name, f.user.Id, active.Revision)
		require.NoError(t, err)
	})
	for _, path := range []string{"/doubao/api/v3/contents/generations/tasks", "/api/v3/contents/generations/tasks", "/v1/videos"} {
		t.Run(path, func(t *testing.T) {
			payload := map[string]any{"model": name, "duration": 4, "resolution": "480p", "content": []any{map[string]any{"type": "text", "text": "Animate image"}}}
			status, _, body := f.request(t, http.MethodPost, path, "assete2euserkey", payload)
			require.Equal(t, http.StatusOK, status, string(body))
			payload["duration"] = 8
			status, _, body = f.request(t, http.MethodPost, path, "assete2euserkey", payload)
			require.Equal(t, http.StatusBadRequest, status, string(body))
		})
	}
	f.state.mu.Lock()
	defer f.state.mu.Unlock()
	assert.Equal(t, []any{6.0, 6.0, 6.0}, f.state.durations)
}

func TestDoubaoPluginForwardsDirectMedia(t *testing.T) {
	for _, path := range []string{"/doubao/api/v3/contents/generations/tasks", "/v1/videos"} {
		t.Run(path, func(t *testing.T) {
			f := setupVideoPluginE2E(t)
			payload := map[string]any{
				"model": "doubao-seedance-2-0-260128", "duration": 4, "resolution": "480p",
				"content": []any{
					map[string]any{"type": "image_url", "image_url": map[string]any{"url": "https://example.com/input.png"}},
					map[string]any{"type": "text", "text": "Animate image"},
				},
			}
			status, headers, body := f.request(t, "POST", path, "assete2euserkey", payload)
			require.Equal(t, http.StatusOK, status, string(body))
			require.Contains(t, headers.Get("Content-Type"), "application/json")
			assert.Empty(t, headers.Get("X-New-Api-Asset-Ids"))
			var response struct {
				ID string `json:"id"`
			}
			require.NoError(t, common.Unmarshal(body, &response))
			var task model.Task
			require.NoError(t, model.DB.Where("task_id = ?", response.ID).First(&task).Error)
			assert.Equal(t, constant.TaskPlatform("doubao"), task.Platform)
			assert.Nil(t, task.PrivateData.AssetReferences)
			f.state.mu.Lock()
			assert.Equal(t, []string{"https://example.com/input.png"}, f.state.requests)
			f.state.mu.Unlock()
		})
	}
}

func TestRetiredAssetLibraryEndpointsAreUnavailable(t *testing.T) {
	engine := gin.New()
	SetApiRouter(engine)
	for _, route := range engine.Routes() {
		assert.NotContains(t, route.Path, "/asset-library", route.Method)
	}
}
