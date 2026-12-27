package router

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	projecti18n "github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/model_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

// Real HTTP gateway + authentication + database + local media storage + provider adaptor.
// Only external providers are simulators. No routing/conversion functions are mocked.
func TestVideoMediaDeliveryE2E(t *testing.T) {
	require.NoError(t, projecti18n.Init())
	type channelSpec struct{ urlLimit, base64Limit int64 }
	for _, memoryCache := range []bool{false, true} {
		for _, tc := range []struct {
			name, input, output                            string
			channels                                       []channelSpec // descending priority
			wantChannel, status, heads, gets, files        int
			retry, rangeProbe, unknownSize, inaccurateSize bool
			messages, messagesToChat                       bool
			responses, messagesToResponses                 bool
			requireVideoURL                                bool
			supportOnly, denyFirst, denyPublic             bool
		}{
			{name: "support only prioritizes selected conversion over native delivery", supportOnly: true, input: "url", output: "base64", channels: []channelSpec{{0, 64}, {64, 0}}, status: 200, heads: 1, gets: 1},
			{name: "support only never inspects an unselected URL", supportOnly: true, input: "url", output: "url", channels: []channelSpec{{}, {0, 64}}, status: 200},
			{name: "support only excludes unsupported before a download", supportOnly: true, denyFirst: true, input: "url", output: "url", channels: []channelSpec{{0, 64}, {}}, wantChannel: 1, status: 200},
			{name: "support only blocks at public admission without fetching", supportOnly: true, denyPublic: true, input: "url", channels: []channelSpec{{0, 64}}, status: 400},
			{name: "support only shares converted downloads after retry", supportOnly: true, input: "url", output: "base64", channels: []channelSpec{{0, 64}, {0, 64}}, wantChannel: 1, status: 200, heads: 1, gets: 1, retry: true},
			{name: "support only preserves upload size fallback", supportOnly: true, input: "base64", output: "url", channels: []channelSpec{{64, 8}}, status: 200, files: 1},
			{name: "support only reselects before sending an oversized video", supportOnly: true, input: "url", output: "url", channels: []channelSpec{{0, 8}, {}}, wantChannel: 1, status: 200, heads: 1},
			{name: "support only verifies a size-limited URL before dispatch", supportOnly: true, input: "url", output: "url", channels: []channelSpec{{64, 0}, {}}, wantChannel: 1, status: 200, heads: 1, gets: 1, unknownSize: true},
			{name: "support only preserves Messages to Responses media", supportOnly: true, messages: true, messagesToResponses: true, input: "url", output: "base64", channels: []channelSpec{{0, 64}}, status: 200, heads: 1, gets: 1},
			{name: "URL direct beats higher priority conversion", input: "url", output: "url", channels: []channelSpec{{0, 64}, {64, 0}}, wantChannel: 1, status: 200, heads: 1},
			{name: "Base64 direct beats higher priority upload", input: "base64", output: "base64", channels: []channelSpec{{64, 0}, {0, 64}}, wantChannel: 1, status: 200},
			{name: "URL to Base64 downloads identical videos once", input: "url", output: "base64", channels: []channelSpec{{0, 64}}, status: 200, heads: 1, gets: 1},
			{name: "Base64 to URL uploads identical videos once", input: "base64", output: "url", channels: []channelSpec{{64, 0}}, status: 200, files: 1},
			{name: "Base64 limit switches to larger URL allowance", input: "base64", output: "url", channels: []channelSpec{{64, 8}}, status: 200, files: 1},
			{name: "URL limit switches to larger Base64 allowance", input: "url", output: "base64", channels: []channelSpec{{8, 64}}, status: 200, heads: 1, gets: 1},
			{name: "Both limits reject before upstream", input: "url", channels: []channelSpec{{8, 8}, {8, 0}}, status: 400, heads: 1},
			{name: "Malformed Base64 rejected", input: "invalid", channels: []channelSpec{{64, 64}}, status: 400},
			{name: "Required video URL reports empty objects as a parameter error", input: "empty_object", channels: []channelSpec{{64, 64}}, status: 400, requireVideoURL: true},
			{name: "Range probe is shared across channels", input: "url", output: "url", channels: []channelSpec{{0, 64}, {64, 0}}, wantChannel: 1, status: 200, heads: 1, gets: 1, rangeProbe: true},
			{name: "Unknown URL size can pass through", input: "url", output: "url", channels: []channelSpec{{64, 0}}, status: 200, heads: 1, gets: 1, unknownSize: true},
			{name: "Converted download reused after upstream retry", input: "url", output: "base64", channels: []channelSpec{{0, 64}, {0, 64}}, wantChannel: 1, status: 200, heads: 1, gets: 1, retry: true},
			{name: "Temporary upload reused after upstream retry", input: "base64", output: "url", channels: []channelSpec{{64, 0}, {64, 0}}, wantChannel: 1, status: 200, files: 1, retry: true},
			{name: "Actual size reroutes without repeated download", input: "url", output: "base64", channels: []channelSpec{{0, 8}, {0, 64}}, wantChannel: 1, status: 200, heads: 1, gets: 1, inaccurateSize: true},
			{name: "Messages Base64 at decoded byte limit", messages: true, input: "base64", output: "base64", channels: []channelSpec{{0, 24}}, status: 200},
			{name: "Messages Base64 over limit rejects before upstream", messages: true, input: "base64", channels: []channelSpec{{0, 8}}, status: 400},
			{name: "Messages URL download preserves native source", messages: true, input: "url", output: "base64", channels: []channelSpec{{0, 64}}, status: 200, heads: 1, gets: 1},
			{name: "Messages unknown URL size is checked by download", messages: true, input: "url", output: "base64", channels: []channelSpec{{0, 64}}, status: 200, heads: 1, gets: 2, unknownSize: true},
			{name: "Messages actual size reroutes using the cached download", messages: true, input: "url", output: "base64", channels: []channelSpec{{0, 8}, {0, 64}}, wantChannel: 1, status: 200, heads: 1, gets: 1, inaccurateSize: true},
			{name: "Messages converted to Chat still downloads and limits videos", messages: true, messagesToChat: true, input: "url", output: "base64", channels: []channelSpec{{0, 64}}, status: 200, heads: 1, gets: 1},
			{name: "Messages converted to Responses preserves video and downloads once", messages: true, messagesToResponses: true, input: "url", output: "base64", channels: []channelSpec{{0, 64}}, status: 200, heads: 1, gets: 1},
			{name: "Messages unknown URL over actual limit never reaches upstream", messages: true, input: "url", channels: []channelSpec{{0, 8}}, status: 400, heads: 1, gets: 2, unknownSize: true},
			{name: "Responses URL downloads before forwarding", responses: true, input: "url", output: "base64", channels: []channelSpec{{0, 64}}, status: 200, heads: 1, gets: 1},
			{name: "Responses Base64 over limit rejects before upstream", responses: true, input: "base64", channels: []channelSpec{{0, 8}}, status: 400},
		} {
			t.Run(fmt.Sprintf("cache=%v/%s", memoryCache, tc.name), func(t *testing.T) {
				setupRelayRouterTestDB(t)
				require.NoError(t, model.DB.AutoMigrate(&model.Channel{}, &model.ChannelModelOverride{}, &model.Log{}, &model.UserSubscription{}))
				ratio_setting.InitRatioSettings()
				previousRatio := ratio_setting.ModelRatio2JSONString()
				require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(`{"kimi-k3":1}`))
				fetch := system_setting.GetFetchSetting()
				settings := model_setting.GetGlobalSettings()
				previousResponsesPolicy := settings.ChatCompletionsToResponsesPolicy
				previousFetch, previousMemory, previousPass, previousRetry, previousLimit := *fetch, common.MemoryCacheEnabled, settings.PassThroughRequestEnabled, common.RetryTimes, constant.MaxFileDownloadMB
				t.Cleanup(func() {
					*fetch = previousFetch
					common.MemoryCacheEnabled = previousMemory
					settings.PassThroughRequestEnabled = previousPass
					settings.ChatCompletionsToResponsesPolicy = previousResponsesPolicy
					common.RetryTimes = previousRetry
					constant.MaxFileDownloadMB = previousLimit
					require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(previousRatio))
				})
				fetch.EnableSSRFProtection = false
				settings.PassThroughRequestEnabled = false
				settings.ChatCompletionsToResponsesPolicy = model_setting.ChatCompletionsToResponsesPolicy{Enabled: tc.messagesToResponses, AllChannels: true, ModelPatterns: []string{"^kimi-k3$"}}
				common.MemoryCacheEnabled = memoryCache
				common.RetryTimes = 2
				constant.MaxFileDownloadMB = 64
				service.InitHttpClient()
				directory := t.TempDir()
				t.Setenv("SEEDANCE_VIDEO_DIR", directory)
				previousAddress := system_setting.TaskPublicAddress
				system_setting.TaskPublicAddress = "https://media.example"
				t.Cleanup(func() { system_setting.TaskPublicAddress = previousAddress })
				mediaRouter := gin.New()
				SetVideoRouter(mediaRouter)
				mediaServer := httptest.NewServer(mediaRouter)
				t.Cleanup(mediaServer.Close)
				video := []byte{0, 0, 0, 24, 'f', 't', 'y', 'p', 'm', 'p', '4', '2', 0, 0, 0, 0, 'm', 'p', '4', '2', 'i', 's', 'o', 'm'}
				encoded := "data:video/mp4;base64," + base64.StdEncoding.EncodeToString(video)
				var heads, gets atomic.Int32
				source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					assert.Empty(t, r.Header.Get("Authorization"))
					if r.Method == http.MethodHead {
						heads.Add(1)
						if tc.rangeProbe || tc.unknownSize {
							w.WriteHeader(405)
							return
						}
						size := len(video)
						if tc.inaccurateSize {
							size = 4
						}
						w.Header().Set("Content-Length", strconv.Itoa(size))
						return
					}
					gets.Add(1)
					if tc.rangeProbe && r.Header.Get("Range") != "" {
						w.Header().Set("Content-Range", "bytes 0-0/24")
						w.WriteHeader(206)
						_, _ = w.Write(video[:1])
						return
					}
					if tc.unknownSize {
						w.(http.Flusher).Flush()
					}
					_, _ = w.Write(video)
				}))
				t.Cleanup(source.Close)
				user := model.User{Username: "video-media-e2e", Status: common.UserStatusEnabled, Group: "default", Quota: 1_000_000}
				if tc.requireVideoURL {
					user.Role = common.RoleAdminUser
				}
				require.NoError(t, model.DB.Create(&user).Error)
				require.NoError(t, model.DB.Create(&model.Token{UserId: user.Id, Key: "parametercapabilitye2ekey", Status: common.TokenStatusEnabled, ExpiredTime: -1, UnlimitedQuota: true}).Error)
				hits := make(chan int, 4)
				var firstID int
				for index, spec := range tc.channels {
					upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						hits <- index
						if tc.retry && index == 0 {
							w.WriteHeader(500)
							_, _ = w.Write([]byte(`{"error":{"message":"retry","type":"server_error"}}`))
							return
						}
						body, err := io.ReadAll(r.Body)
						assert.NoError(t, err)
						contentPath := "messages.0.content"
						if tc.responses || tc.messagesToResponses {
							contentPath = "input.0.content"
						}
						items := gjson.GetBytes(body, contentPath).Array()
						assert.Len(t, items, 2, "protocol conversion must preserve both video blocks")
						for _, item := range items {
							value := item.Get("video_url.url").String()
							if tc.responses || tc.messagesToResponses {
								assert.Equal(t, "input_video", item.Get("type").String())
								value = item.Get("video_url").String()
							} else if tc.messages && !tc.messagesToChat {
								assert.Equal(t, "video", item.Get("type").String())
								assert.Equal(t, "base64", item.Get("source.type").String())
								assert.Equal(t, "video/mp4", item.Get("source.media_type").String())
								assert.False(t, item.Get("source.url").Exists())
								value = "data:video/mp4;base64," + item.Get("source.data").String()
							} else if !tc.messagesToChat {
								assert.Equal(t, 2.0, item.Get("video_url.fps").Float())
							}
							if tc.output == "base64" {
								assert.Equal(t, encoded, value)
							} else if tc.input == "url" {
								assert.Equal(t, source.URL, value)
							} else {
								assert.Regexp(t, "^https://media[.]example/v1/seedance-media/relay-[0-9a-f]{32}[.]mp4$", value)
								response, err := http.Get(mediaServer.URL + strings.TrimPrefix(value, "https://media.example"))
								if assert.NoError(t, err) {
									assert.Equal(t, http.StatusOK, response.StatusCode)
									assert.Equal(t, "video/mp4", response.Header.Get("Content-Type"))
									assert.Contains(t, response.Header.Get("Cache-Control"), "no-store")
									data, err := io.ReadAll(response.Body)
									response.Body.Close()
									assert.NoError(t, err)
									assert.Equal(t, video, data)
								}
							}
						}
						if tc.responses || tc.messagesToResponses {
							w.Header().Set("Content-Type", "application/json")
							_, _ = w.Write([]byte(`{"id":"resp_media_e2e","object":"response","status":"completed","model":"kimi-k3","output":[{"type":"message","id":"msg_media_e2e","role":"assistant","content":[{"type":"output_text","text":"media-e2e"}]}],"usage":{"input_tokens":10,"output_tokens":2,"total_tokens":12}}`))
						} else if tc.messages && !tc.messagesToChat {
							w.Header().Set("Content-Type", "application/json")
							_, _ = w.Write([]byte(`{"id":"msg_media_e2e","type":"message","role":"assistant","model":"kimi-k3","content":[{"type":"text","text":"media-e2e"}],"stop_reason":"end_turn","usage":{"input_tokens":10,"output_tokens":2}}`))
						} else {
							writeKimiK3ChatE2EResponse(w, "media-e2e")
						}
					}))
					t.Cleanup(upstream.Close)
					formats := map[string]dto.MediaFormatCapability{}
					for name, limit := range map[string]int64{"url": spec.urlLimit, "base64": spec.base64Limit} {
						formats[name] = dto.MediaFormatCapability{Supported: common.GetPointer(limit > 0)}
						if limit > 0 {
							formats[name] = dto.MediaFormatCapability{Supported: common.GetPointer(true), MaxMediaBytes: common.GetPointer(limit)}
						}
					}
					channel := &model.Channel{Type: constant.ChannelTypeOpenAI, Name: fmt.Sprintf("video-%d", index), Key: "upstream-test-key", Status: common.ChannelStatusEnabled, BaseURL: common.GetPointer(upstream.URL), Models: "kimi-k3", Group: "default", Priority: common.GetPointer(int64(100 - index*10))}
					if tc.messages && !tc.messagesToChat && !tc.messagesToResponses {
						channel.Type = constant.ChannelTypeAnthropic
					}
					mediaCapability := dto.ParameterCapability{ParticipateInSelection: common.GetPointer(true), Media: &dto.MediaCapability{Kind: "video", Formats: formats, Conversions: dto.MediaConversions{URLToBase64: common.GetPointer(true), Base64ToURL: common.GetPointer(true)}}}
					capabilities := map[string]dto.ParameterCapability{
						"messages.*.content.*.video_url": mediaCapability,
						"input.*.content.*.video_url":    mediaCapability,
						"messages.*.content.*.source":    mediaCapability,
					}
					if tc.requireVideoURL {
						capabilities["messages.*.content.*.video_url.url"] = dto.ParameterCapability{Required: common.GetPointer(true), NonEmpty: common.GetPointer(true), ParticipateInSelection: common.GetPointer(true)}
					}
					if spec.urlLimit > 0 || spec.base64Limit > 0 {
						channel.SetOtherSettings(dto.ChannelOtherSettings{ParameterCapabilities: &dto.ParameterCapabilityConfig{Defaults: capabilities}})
					}
					require.NoError(t, model.DB.Create(channel).Error)
					require.NoError(t, channel.AddAbilities(nil))
					if index == 0 {
						firstID = channel.Id
					}
				}
				if tc.supportOnly {
					require.NoError(t, model.DB.AutoMigrate(&model.Option{}))
					require.NoError(t, model.MigrateGrossProfit(model.DB))
					sources, err := model.InspectParameterPolicySources("kimi-k3", user.Id)
					require.NoError(t, err)
					report, err := service.AnalyzeParameterPolicyMigration(sources)
					require.NoError(t, err)
					require.Equal(t, "yellow", report.Risk, report.Findings)
					require.True(t, report.Draft.SupportOnlyMedia())
					noVideo := &dto.ParameterCapabilityConfig{Defaults: map[string]dto.ParameterCapability{
						dto.ParameterCapabilityVideoInput: {Supported: new(false)},
					}}
					if tc.denyPublic {
						report.Draft.Model.ParameterCapabilities = noVideo
					}
					if tc.denyFirst {
						ch := report.Draft.Channels[firstID]
						ch.ParameterCapabilities = noVideo
						report.Draft.Channels[firstID] = ch
					}
					require.NoError(t, service.ValidateParameterPolicyDraft(sources, &report.Draft))
					release, err := model.PublishParameterPolicy(report.Draft, "")
					require.NoError(t, err)
					t.Cleanup(func() {
						_, err := model.RollbackParameterPolicy("kimi-k3", user.Id, release.Revision)
						require.NoError(t, err)
					})
				}
				model.InitChannelCache()
				engine := gin.New()
				SetRelayRouter(engine)
				SetTaskPluginProtocolRouter(engine)
				gateway := httptest.NewServer(engine)
				t.Cleanup(gateway.Close)
				input := source.URL
				if tc.input == "base64" {
					input = encoded
				}
				if tc.input == "invalid" {
					input = "data:video/mp4;base64,A!=="
				}
				body := []byte(`{"model":"kimi-k3","messages":[{"role":"user","content":[{"type":"video_url","video_url":{"url":"` + input + `","fps":2}},{"type":"video_url","video_url":{"url":"` + input + `","fps":2}}]}]}`)
				if tc.input == "empty_object" {
					body = []byte(`{"model":"kimi-k3","max_tokens":16,"messages":[{"role":"user","content":[{"type":"video_url","video_url":{}}]}]}`)
				}
				var response *http.Response
				if tc.messages {
					sourceJSON := `{"type":"url","url":"` + input + `"}`
					if tc.input == "base64" {
						sourceJSON = `{"type":"base64","media_type":"video/mp4","data":"` + strings.TrimPrefix(encoded, "data:video/mp4;base64,") + `"}`
					}
					body = []byte(`{"model":"kimi-k3","max_tokens":32,"messages":[{"role":"user","content":[{"type":"video","source":` + sourceJSON + `},{"type":"video","source":` + sourceJSON + `}]}]}`)
					request, err := http.NewRequest(http.MethodPost, gateway.URL+"/v1/messages", bytes.NewReader(body))
					require.NoError(t, err)
					request.Header.Set("Authorization", "Bearer parametercapabilitye2ekey")
					request.Header.Set("Content-Type", "application/json")
					response, err = http.DefaultClient.Do(request)
					require.NoError(t, err)
				} else if tc.responses {
					body = []byte(`{"model":"kimi-k3","input":[{"role":"user","content":[{"type":"input_video","video_url":"` + input + `"},{"type":"input_video","video_url":"` + input + `"}]}]}`)
					request, err := http.NewRequest(http.MethodPost, gateway.URL+"/v1/responses", bytes.NewReader(body))
					require.NoError(t, err)
					request.Header.Set("Authorization", "Bearer parametercapabilitye2ekey")
					request.Header.Set("Content-Type", "application/json")
					response, err = http.DefaultClient.Do(request)
					require.NoError(t, err)
				} else {
					response = postParameterCapabilityE2ERequest(t, gateway.URL, body)
				}
				result, err := io.ReadAll(response.Body)
				response.Body.Close()
				require.NoError(t, err)
				require.Equal(t, tc.status, response.StatusCode, string(result))
				if tc.requireVideoURL {
					assert.Contains(t, string(result), "messages.0.content.0.video_url.url")
					assert.Contains(t, string(result), "parameter is required")
				}
				if tc.status >= 400 {
					var updatedUser model.User
					require.NoError(t, model.DB.First(&updatedUser, user.Id).Error)
					assert.Equal(t, 1_000_000, updatedUser.Quota, "rejected video must not consume quota")
				}
				assert.Equal(t, int32(tc.heads), heads.Load())
				assert.Equal(t, int32(tc.gets), gets.Load())
				if tc.status == 200 {
					if tc.retry {
						assert.Equal(t, 0, <-hits)
					}
					select {
					case got := <-hits:
						assert.Equal(t, tc.wantChannel, got)
					default:
						t.Error("upstream not called")
					}
				}
				assert.Empty(t, hits)
				entries, err := os.ReadDir(directory)
				require.NoError(t, err)
				require.Len(t, entries, tc.files)
				if tc.files > 0 {
					name := entries[0].Name()
					path := filepath.Join(directory, name)
					require.NoError(t, service.DeleteExpiredRelayMedia(t.Context()))
					require.FileExists(t, path)
					expired := time.Now().Add(-25 * time.Hour)
					require.NoError(t, os.Chtimes(path, expired, expired))
					response, err := http.Head(mediaServer.URL + "/v1/seedance-media/" + name)
					require.NoError(t, err)
					response.Body.Close()
					assert.Equal(t, http.StatusNotFound, response.StatusCode)
					require.NoError(t, service.DeleteExpiredRelayMedia(t.Context()))
					assert.NoFileExists(t, path)
				}
				assert.False(t, bytes.Contains(result, []byte(encoded)), "response must not echo Base64")
			})
		}
	}
}
