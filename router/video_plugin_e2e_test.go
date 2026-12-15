package router

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"hash/crc64"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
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
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type videoPluginE2EObject struct {
	data                []byte
	digest, contentType string
}
type videoPluginE2EState struct {
	mu       sync.Mutex
	objects  map[string]videoPluginE2EObject
	puts     int
	requests []string
}

type videoPluginE2ETransport struct {
	base   http.RoundTripper
	cosURL *url.URL
}

func (s videoPluginE2ETransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Hostname() == "asset-e2e-123456.cos.ap-guangzhou.myqcloud.com" {
		copy := r.Clone(r.Context())
		copy.URL.Scheme, copy.URL.Host = s.cosURL.Scheme, s.cosURL.Host
		copy.Host = r.URL.Host
		return s.base.RoundTrip(copy)
	}
	if r.URL.Hostname() != "127.0.0.1" && r.URL.Hostname() != "localhost" {
		return nil, fmt.Errorf("E2E prohibits external network: %s", r.URL.Hostname())
	}
	return s.base.RoundTrip(r)
}

func (s *videoPluginE2EState) serveCOS(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !strings.Contains(r.Header.Get("Authorization"), "q-signature=") && r.URL.Query().Get("q-signature") == "" {
		http.Error(w, "signature required", 403)
		return
	}
	if r.Method == http.MethodPut {
		data, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		digest := sha256.Sum256(data)
		if hex.EncodeToString(digest[:]) != r.Header.Get("x-cos-meta-sha256") {
			http.Error(w, "content digest mismatch", 400)
			return
		}
		s.objects[r.URL.Path] = videoPluginE2EObject{data: data, digest: hex.EncodeToString(digest[:]), contentType: r.Header.Get("Content-Type")}
		s.puts++
		w.Header().Set("x-cos-hash-crc64ecma", strconv.FormatUint(crc64.Checksum(data, crc64.MakeTable(crc64.ECMA)), 10))
		return
	}
	if r.Method == http.MethodDelete {
		delete(s.objects, r.URL.Path)
		w.WriteHeader(204)
		return
	}
	object, exists := s.objects[r.URL.Path]
	if !exists {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", object.contentType)
	w.Header().Set("x-cos-meta-sha256", object.digest)
	http.ServeContent(w, r, "original", time.Time{}, bytes.NewReader(object.data))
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
	t.Setenv("ASSET_STORAGE_ENABLED", "true")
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
