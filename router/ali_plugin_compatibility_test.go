package router

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	pluginruntime "github.com/QuantumNous/new-api/pkg/jsplugin"
	builtinplugins "github.com/QuantumNous/new-api/plugins"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAlibabaPluginForwardsDirectMedia(t *testing.T) {
	for _, path := range []string{"/api/v1/services/aigc/video-generation/video-synthesis", "/ali/api/v1/services/aigc/video-generation/video-synthesis", "/v1/videos"} {
		t.Run(path, func(t *testing.T) {
			f := setupVideoPluginE2E(t)
			source, err := builtinplugins.Source("alibaba")
			require.NoError(t, err)
			_, err = pluginruntime.DefaultRegistry.RegisterFactory(source, pluginruntime.Options{Key: "alibaba"})
			require.NoError(t, err)
			provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, "/api/v1/services/aigc/video-generation/video-synthesis", r.URL.Path)
				var payload struct {
					Model string `json:"model"`
					Input struct {
						Media []struct{ Type, URL string } `json:"media"`
					} `json:"input"`
				}
				if err := common.DecodeJson(r.Body, &payload); err != nil || len(payload.Input.Media) != 1 {
					http.Error(w, "invalid media payload", http.StatusBadRequest)
					return
				}
				assert.Equal(t, "wan3.0-video", payload.Model)
				assert.Equal(t, "first_frame", payload.Input.Media[0].Type)
				assert.Equal(t, "https://example.com/input.png", payload.Input.Media[0].URL)
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"output":{"task_id":"wan-1","task_status":"PENDING"}}`)
			}))
			t.Cleanup(provider.Close)
			channel := model.Channel{Type: constant.ChannelTypeAli, Name: "wan-asset-e2e", Key: "wan-key", Status: common.ChannelStatusEnabled, BaseURL: common.GetPointer(provider.URL), Models: "wan3.0-video", Group: "default"}
			require.NoError(t, model.DB.Create(&channel).Error)
			require.NoError(t, channel.AddAbilities(nil))
			model.InitChannelCache()
			media := map[string]any{"type": "first_frame", "url": "https://example.com/input.png"}
			input := map[string]any{"prompt": "animate image", "media": []any{media}}
			parameters := map[string]any{"duration": 5, "resolution": "480P"}
			payload := map[string]any{"model": "wan3.0-video", "input": input, "parameters": parameters}
			if path == "/v1/videos" {
				payload = map[string]any{"model": "wan3.0-video", "prompt": "animate image", "metadata": map[string]any{"input": input, "parameters": parameters}}
			}
			status, headers, body := f.request(t, http.MethodPost, path, "assete2euserkey", payload)
			require.Equal(t, http.StatusOK, status, string(body))
			require.Contains(t, headers.Get("Content-Type"), "application/json")
			assert.Empty(t, headers.Get("X-New-Api-Asset-Ids"))
			var task model.Task
			require.NoError(t, model.DB.Where("channel_id = ?", channel.Id).First(&task).Error)
			assert.Equal(t, constant.TaskPlatform("alibaba"), task.Platform)
			assert.Nil(t, task.PrivateData.AssetReferences)
			media["url"] = "asset://asset-na-0123456789abcdef0123456789abcdef"
			status, _, body = f.request(t, http.MethodPost, path, "assete2euserkey", payload)
			assert.Equal(t, http.StatusBadRequest, status, string(body))
		})
	}
}
