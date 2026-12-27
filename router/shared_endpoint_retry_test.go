package router

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/relay"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/config"
	"github.com/QuantumNous/new-api/setting/dynamic_routing_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestSharedEndpointRetry(t *testing.T) {
	require.NoError(t, i18n.Init())
	previousRegistry, previousFactory := jsplugin.DefaultRegistry, service.GetTaskAdaptorFunc
	t.Cleanup(func() {
		jsplugin.DefaultRegistry, service.GetTaskAdaptorFunc = previousRegistry, previousFactory
		model.InvalidatePricingCache()
	})
	jsplugin.DefaultRegistry = jsplugin.NewRegistry()
	const imagePlugin = `
export const meta={apiVersion:1,key:"mixed-image",name:"Mixed image",version:"1.0.0",author:{name:"Test"},models:["gpt-image-1"],fetchMode:"per_task",protocols:["openai_image"],capabilities:["image"],usageSchema:{image_count:{type:"number",unit:"count",description:{en:"Image generation unit price",zh:"图片生成单价"}}}};
export const protocols={openai_image:{decodeRequest(ctx){
  if(ctx.body.kind==="multipart")return {kind:"submit",model:ctx.model,action:"image_edit",requestBody:{fromPlugin:ctx.body.fields.prompt[0],file:ctx.body.files[0].ref,n:1}};
  const b=ctx.body.value;if(b.prompt==="reject")throw new Error("unsupported");return {kind:"submit",model:ctx.model,action:"image_generation",requestBody:{fromPlugin:b.prompt,n:b.n}};
},render(ctx,task){return {data:task.data.data};}}};
export function buildSubmitRequest(ctx){
  const url=ctx.baseUrl+"/plugin",body=ctx.requestBody;
  if(body.file)return {url,method:"POST",bodyType:"multipart",parts:[{name:"prompt",value:body.fromPlugin},{name:"image",fileRef:body.file}]};
  return {url,method:"POST",body};
}
export function extractUsage(ctx){return {image_count:ctx.requestBody.n};}
export function parseSubmitResponse(ctx,r){
  if(r.body.failed)return {taskId:"rejected",immediate:{status:"FAILURE",reason:"generation failed"}};
  if(!r.body.data)throw new Error("unknown submission");
  return {taskId:"provider-id",taskData:r.body,immediate:{status:"SUCCESS",progress:"100%"}};
}
export function extractUsageOnSubmit(ctx,body){return {image_count:body.data[0].b64_json?1:ctx.requestBody.n};}
export function buildQueryRequest(ctx){throw new Error("not pending");}
export function parseTaskResult(){throw new Error("not pending");}
`
	_, err := jsplugin.DefaultRegistry.RegisterFactory(imagePlugin, jsplugin.Options{})
	require.NoError(t, err)
	// An ordinary-to-plugin retry must not reopen the registry to plugins
	// that have no channel in this pool.
	outside := strings.Replace(imagePlugin, "mixed-image", "outside-image", 1)
	outside = strings.Replace(outside, "decodeRequest(ctx){", `decodeRequest(ctx){console.log("outside");`, 1)
	_, err = jsplugin.DefaultRegistry.RegisterFactory(outside, jsplugin.Options{Log: func(string) { t.Error("out-of-pool image decoder executed") }})
	require.NoError(t, err)
	service.GetTaskAdaptorFunc = func(p constant.TaskPlatform) service.TaskPollingAdaptor { return relay.GetTaskAdaptor(p) }
	service.InitHttpClient()
	for _, tc := range []struct {
		name, channels, prompt                      string
		retries, firstStatus, wantCalls, wantStatus int
	}{
		{"ordinary to plugin", "OP", "tree", 2, 502, 2, 200},
		{"V2 ordinary to plugin", "OP", "tree", 1, 502, 2, 200},
		{"V2 plugin to ordinary", "PO", "tree", 1, 502, 2, 200},
		{"V2 multipart plugin to ordinary and back", "POP", "edit", 2, 502, 3, 200},
		{"V2 local fixed descriptor rejection", "O", "tree", 0, 502, 1, 200},
		{"V2 ambiguous transport", "PO", "tree", 2, 500, 1, 500},
		{"multipart ordinary to plugin", "OP", "edit", 1, 502, 2, 200},
		{"multipart ordinary to passthrough", "OT", "edit", 1, 502, 2, 200},
		{"multipart plugin to passthrough", "PT", "edit", 1, 502, 2, 200},
		{"multipart plugin to ordinary and back", "POP", "edit", 2, 502, 3, 200},
		{"plugin to ordinary", "PO", "tree", 2, 502, 2, 200},
		{"alternating", "OPO", "tree", 2, 502, 3, 200},
		{"plugin to ordinary and back", "POP", "tree", 2, 502, 3, 200},
		{"parameter selection", "OP", "large", 1, 502, 2, 200},
		{"trusted wallet", "OP", "trusted", 1, 502, 2, 200},
		{"two reserved one delivered by plugin", "OP", "partial", 1, 502, 2, 200},
		{"two reserved one delivered by ordinary", "PO", "partial", 1, 502, 2, 200},
		{"explicit generation failure", "PO", "failed", 1, 200, 2, 200},
		{"insufficient retry budget", "OP", "tree", 0, 502, 1, 502},
		{"ordinary response unreadable", "OP", "malformed", 1, 200, 1, 500},
		{"budget shared", "POP", "tree", 1, 502, 2, 502},
		{"pool exhausted", "OP", "tree", 3, 502, 2, 502},
		{"status excluded", "PO", "tree", 2, 429, 1, 429},
		{"decoder rejected", "OP", "reject", 2, 502, 1, 400},
		{"ambiguous acceptance", "PO", "tree", 2, 200, 1, 502},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wait := setupModelSpecialRatioE2E(t)
			if tc.prompt == "trusted" {
				require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{"quota_setting.trust_quota_usd": "0.1"}))
			}
			require.NoError(t, model.DB.AutoMigrate(&model.Model{}, &model.Vendor{}, &model.Task{}))
			require.NoError(t, model.MigrateGrossProfit(model.DB))
			require.NoError(t, model.DB.Create(&model.Model{ModelName: "gpt-image-1", ModelCategory: "image"}).Error)
			require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{"gpt-image-1":0.05}`))
			user := model.User{Username: "mixed", AffCode: "mixed", Group: "pool-a", Status: common.UserStatusEnabled, Quota: 1000}
			require.NoError(t, model.DB.Create(&user).Error)
			token := model.Token{UserId: user.Id, Key: "mixedimage", Group: "pool-a", Status: common.TokenStatusEnabled, ExpiredTime: -1, RemainQuota: 1000}
			require.NoError(t, model.DB.Create(&token).Error)
			count := 1
			if tc.prompt == "partial" {
				count = 2
			}
			v2 := strings.HasPrefix(tc.name, "V2 ")
			wantPrompt := tc.prompt
			if v2 {
				wantPrompt += "!"
			}
			var calls atomic.Int32
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				i := int(calls.Add(1)) - 1
				if !assert.Less(t, i, len(tc.channels)) {
					w.WriteHeader(500)
					return
				}
				if tc.prompt == "edit" {
					path := "/v1/images/edits"
					if tc.channels[i] == 'P' {
						path = "/plugin"
					}
					assert.Equal(t, path, r.URL.Path)
					file, header, err := r.FormFile("image")
					if !assert.NoError(t, err) {
						w.WriteHeader(http.StatusBadRequest)
						return
					}
					defer file.Close()
					assert.Equal(t, wantPrompt, r.PostFormValue("prompt"))
					assert.Equal(t, "input.png", header.Filename)
					data, err := io.ReadAll(file)
					assert.NoError(t, err)
					assert.Equal(t, "reference image", string(data))
				} else {
					var body map[string]any
					assert.NoError(t, common.DecodeJson(r.Body, &body))
					if tc.channels[i] == 'P' {
						assert.Equal(t, "/plugin", r.URL.Path)
						assert.Equal(t, wantPrompt, body["fromPlugin"])
					} else {
						assert.Equal(t, "/v1/images/generations", r.URL.Path)
						assert.Equal(t, wantPrompt, body["prompt"])
						assert.NotContains(t, body, "fromPlugin")
					}
				}
				var wallet model.User
				var key model.Token
				assert.NoError(t, model.DB.First(&wallet, user.Id).Error)
				assert.NoError(t, model.DB.First(&key, token.Id).Error)
				assert.Equal(t, 1000-100*count, wallet.Quota)
				assert.Equal(t, 1000-100*count, key.RemainQuota)
				if tc.name == "V2 ambiguous transport" {
					conn, _, err := w.(http.Hijacker).Hijack()
					if assert.NoError(t, err) {
						_ = conn.Close()
					}
					return
				}
				w.Header().Set("Content-Type", gin.MIMEJSON)
				if tc.prompt == "failed" && i == 0 {
					_, _ = w.Write([]byte(`{"failed":true}`))
					return
				}
				if tc.prompt == "malformed" && i == 0 {
					_, _ = w.Write([]byte("{"))
					return
				}
				if i+1 < len(tc.channels) || tc.name == "pool exhausted" {
					w.WriteHeader(tc.firstStatus)
					_, _ = w.Write([]byte(`{"error":{"message":"unavailable","type":"upstream_error"}}`))
					return
				}
				_, _ = w.Write([]byte(`{"created":1,"data":[{"b64_json":"YQ=="}]}`))
			}))
			t.Cleanup(upstream.Close)
			pool := model.ModelRoutingPool{Model: "gpt-image-1", RoutingGroup: "pool-a", Mode: model.RoutingModePriority, Tuning: &dynamic_routing_setting.Overrides{MediaRetry: &dynamic_routing_setting.MediaRetry{MaxRetries: &tc.retries, StatusCodes: "500,502", OnFailure: common.GetPointer(true)}}}
			for i, kind := range tc.channels {
				ch := model.Channel{Type: constant.ChannelTypeOpenAI, Name: fmt.Sprintf("mixed-%d", i), Key: "fixture", BaseURL: &upstream.URL, Models: pool.Model, Group: pool.RoutingGroup, Status: common.ChannelStatusEnabled, AutoBan: common.GetPointer(0)}
				if kind == 'P' {
					ch.Type = constant.ChannelTypeTaskPlugin
					ch.Setting = common.GetPointer(`{"task_plugin_key":"mixed-image"}`)
				} else if kind == 'T' {
					ch.Setting = common.GetPointer(`{"pass_through_body_enabled":true}`)
				}
				require.NoError(t, model.DB.Create(&ch).Error)
				require.NoError(t, ch.AddAbilities(nil))
				pool.Channels = append(pool.Channels, model.ModelRoutingPoolChannel{ChannelID: ch.Id, Enabled: true, Priority: int64(10 - i)})
			}
			if tc.prompt == "large" || tc.name == "V2 local fixed descriptor rejection" {
				// Higher priority than both valid channels. It must be filtered on
				// initial selection and on failover, without consuming a retry.
				incompatible := model.Channel{Type: constant.ChannelTypeTaskPlugin, Name: "small-only", Key: "fixture", BaseURL: &upstream.URL, Models: pool.Model, Group: pool.RoutingGroup, Status: common.ChannelStatusEnabled,
					Setting:       common.GetPointer(`{"task_plugin_key":"mixed-image"}`),
					OtherSettings: `{"parameter_capabilities":{"defaults":{"size":{"allowed_values":["512x512"],"participate_in_selection":true}}}}`}
				require.NoError(t, model.DB.Create(&incompatible).Error)
				require.NoError(t, incompatible.AddAbilities(nil))
				pool.Channels = append(pool.Channels, model.ModelRoutingPoolChannel{ChannelID: incompatible.Id, Enabled: true, Priority: 15})
			}
			require.NoError(t, model.SaveModelRoutingPool(&pool, ""))
			if v2 {
				sources, err := model.InspectParameterPolicySources(pool.Model, user.Id)
				require.NoError(t, err)
				draft := model.ParameterPolicyRelease{
					SourceDigest: sources.SourceDigest, UserID: user.Id,
					Model: model.ModelRequestPolicy{PolicyVersion: 2, Model: pool.Model,
						ParamOverride: map[string]any{"operations": []any{map[string]any{"mode": "append", "path": "prompt", "value": "!"}}},
					},
					Channels: sources.Channels,
				}
				for id, channel := range draft.Channels {
					channel.PolicyVersion = 2
					if channel.ParameterCapabilities != nil {
						channel.ParameterCapabilities = &dto.ParameterCapabilityConfig{Defaults: map[string]dto.ParameterCapability{
							"fromPlugin": {Supported: new(false)},
						}}
					}
					draft.Channels[id] = channel
				}
				release, err := model.PublishParameterPolicy(draft, "")
				require.NoError(t, err)
				t.Cleanup(func() {
					_, err := model.RollbackParameterPolicy(pool.Model, user.Id, release.Revision)
					require.NoError(t, err)
				})
			}
			model.InitChannelCache()
			model.RefreshPricing()
			engine := gin.New()
			engine.Use(func(c *gin.Context) { c.Set(common.RequestIdKey, "mixed-retry"); c.Next() })
			SetRelayRouter(engine)
			SetTaskPluginProtocolRouter(engine)
			var req *http.Request
			if tc.prompt == "edit" {
				var body bytes.Buffer
				writer := multipart.NewWriter(&body)
				require.NoError(t, writer.WriteField("model", pool.Model))
				require.NoError(t, writer.WriteField("prompt", tc.prompt))
				part, err := writer.CreateFormFile("image", "input.png")
				require.NoError(t, err)
				_, err = io.WriteString(part, "reference image")
				require.NoError(t, err)
				require.NoError(t, writer.Close())
				req = httptest.NewRequest(http.MethodPost, "/v1/images/edits", &body)
				req.Header.Set("Content-Type", writer.FormDataContentType())
			} else {
				req = httptest.NewRequest(http.MethodPost, "/v1/images/generations", strings.NewReader(fmt.Sprintf(`{"model":"gpt-image-1","prompt":%q,"n":%d,"size":"1024x1024"}`, tc.prompt, count)))
				req.Header.Set("Content-Type", gin.MIMEJSON)
			}
			req.Header.Set("Authorization", "Bearer "+token.Key)
			rec := httptest.NewRecorder()
			engine.ServeHTTP(rec, req)
			wait(t)
			assert.Equal(t, tc.wantStatus, rec.Code, rec.Body.String())
			assert.EqualValues(t, tc.wantCalls, calls.Load())
			var logs []model.Log
			require.NoError(t, model.LOG_DB.Where("token_id = ? AND type = ?", token.Id, model.LogTypeConsume).Find(&logs).Error)
			var tasks []model.Task
			require.NoError(t, model.DB.Find(&tasks).Error)
			wantBalance := 1000
			if tc.wantStatus == 200 {
				assert.Contains(t, rec.Body.String(), "YQ==")
				require.Len(t, logs, 1)
				assert.Equal(t, 100, logs[0].Quota)
				assert.Equal(t, "mixed-retry", logs[0].RequestId)
				var attempts struct {
					Admin struct {
						Used       []string `json:"use_channel"`
						RetryCount int      `json:"upstream_retry_count"`
					} `json:"admin_info"`
				}
				require.NoError(t, common.UnmarshalJsonStr(logs[0].Other, &attempts))
				require.Len(t, attempts.Admin.Used, tc.wantCalls)
				assert.Equal(t, tc.wantCalls-1, attempts.Admin.RetryCount)
				for i, id := range attempts.Admin.Used {
					assert.Equal(t, fmt.Sprint(pool.Channels[i].ChannelID), id)
				}
				assert.Equal(t, pool.Channels[tc.wantCalls-1].ChannelID, logs[0].ChannelId)
				wantBalance -= 100
			} else {
				assert.Empty(t, logs)
			}
			if tc.wantStatus == 200 && tc.channels[tc.wantCalls-1] == 'P' {
				require.Len(t, tasks, 1)
				assert.Equal(t, 100, tasks[0].Quota)
			} else {
				assert.Empty(t, tasks)
			}
			require.NoError(t, model.DB.First(&user, user.Id).Error)
			require.NoError(t, model.DB.First(&token, token.Id).Error)
			assert.Equal(t, wantBalance, user.Quota)
			assert.Equal(t, wantBalance, token.RemainQuota)
			var sessions int64
			require.NoError(t, model.DB.Model(&model.BillingAdmissionReserveOperation{}).Distinct("session_id").Count(&sessions).Error)
			assert.EqualValues(t, 1, sessions)
		})
	}
}

func TestVideoPoolPluginRouting(t *testing.T) {
	require.NoError(t, i18n.Init())
	oldRegistry, oldFactory, oldLog := jsplugin.DefaultRegistry, service.GetTaskAdaptorFunc, constant.ErrorLogEnabled
	t.Cleanup(func() {
		jsplugin.DefaultRegistry, service.GetTaskAdaptorFunc, constant.ErrorLogEnabled = oldRegistry, oldFactory, oldLog
		model.InvalidatePricingCache()
	})
	constant.ErrorLogEnabled = false
	jsplugin.DefaultRegistry = jsplugin.NewRegistry()
	service.GetTaskAdaptorFunc = func(p constant.TaskPlatform) service.TaskPollingAdaptor { return relay.GetTaskAdaptor(p) }
	service.InitHttpClient()
	keys := []string{"outside", "clip", "backup"}
	var decoded []string
	for _, key := range keys {
		_, err := jsplugin.DefaultRegistry.RegisterFactory(fmt.Sprintf(`
export const meta = {apiVersion:1,key:%q,name:"Clip",version:"1.0.0",author:{name:"Test"},models:["pool-video"],fetchMode:"per_task",protocols:["openai_video"],usageSchema:{video_count:{type:"number",unit:"count",description:{en:"Video generation unit price",zh:"视频生成单价"}},resolution:{enum:["480p"]}}};
export const protocols = {openai_video:{render(ctx,task){return {id:task.task_id,status:task.status};},decodeRequest(ctx){
 console.log("decode");
 const body = ctx.body.value;
 if(body.prompt.startsWith("reject") || (body.prompt==="partial" && meta.key==="backup")) throw new Error(meta.key+" rejects watermark");
 return {kind:"submit",model:ctx.model,action:"text_to_video",requestBody:body};
}}};
export function listArtifacts(){return [];}
export function buildContentRequest(){throw new Error("no content");}
export function buildSubmitRequest(ctx){return {url:ctx.baseUrl+"/"+meta.key,method:"POST",body:ctx.requestBody};}
export function extractUsage(){return {video_count:1,resolution:"480p"};}
export function parseSubmitResponse(ctx,r){return {taskId:"clip-id",taskData:r.body,immediate:r.body.pending?undefined:{status:"SUCCESS",progress:"100%%"}};}
export function buildQueryRequest(ctx){return {url:ctx.baseUrl+"/query",method:"GET"};}
export function parseTaskResult(){return {taskId:"clip-id",status:"FAILURE",progress:"100%%",reason:"generation failed"};}
`, key), jsplugin.Options{Log: func(string) { decoded = append(decoded, key) }})
		require.NoError(t, err)
	}
	for _, tc := range []struct {
		prompt string
		status int
		paths  []string
	}{
		{"reject", 400, nil},
		{"reject both", 400, nil},
		{"empty pool", 503, nil},
		{"partial", 200, []string{"/clip"}},
		{"retry", 200, []string{"/clip", "/backup"}},
		{"poll failure", 200, []string{"/clip", "/backup"}},
		{"V2 poll failure", 200, []string{"/clip", "/backup"}},
		{"per clip", 200, []string{"/clip"}},
		{"inherited pool", 200, []string{"/clip"}},
		{"missing paid usage", 400, nil},
	} {
		t.Run(tc.prompt, func(t *testing.T) {
			decoded = nil
			user, token, wait := setupRetailAccount(t, "pool-video", "video")
			if tc.prompt == "inherited pool" {
				common.MemoryCacheEnabled = false
			}
			// The shared model charges per clip at 480p. The selected plugin
			// reports video_count and resolution, but no reference count.
			expr := `u("resolution") == "480p" ? tier("480p", u("reference_video_count") * 0 + u("seconds") * 0 + u("video_count") * 1.095890410959) : tier("720p", 0.0 * u("reference_video_count") + u("seconds") * 0.205479452055 + u("video_count") * 1.095890410959)`
			if tc.prompt == "missing paid usage" {
				expr = strings.Replace(expr, "0.0 *", "0.1 *", 1)
			}
			common.QuotaPerUnit = 100
			require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
				"billing_setting.billing_mode": `{"pool-video":"tiered_expr"}`,
				"billing_setting.billing_expr": fmt.Sprintf(`{"pool-video":%q}`, expr),
			}))
			var paths []string
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", gin.MIMEJSON)
				if r.Method == http.MethodGet {
					_, _ = w.Write([]byte(`{"status":"FAILURE"}`))
					return
				}
				paths = append(paths, r.URL.Path)
				if tc.prompt == "V2 poll failure" {
					var body map[string]any
					assert.NoError(t, common.DecodeJson(r.Body, &body))
					assert.Equal(t, "V2 poll failure!", body["prompt"])
				}
				if strings.HasSuffix(tc.prompt, "poll failure") && r.URL.Path == "/clip" {
					_, _ = w.Write([]byte(`{"pending":true}`))
					return
				}
				if tc.prompt == "retry" && r.URL.Path == "/clip" {
					w.WriteHeader(http.StatusBadGateway)
					_, _ = w.Write([]byte(`{"error":"unavailable"}`))
					return
				}
				_, _ = w.Write([]byte(`{"id":"clip-id","seconds":4}`))
			}))
			t.Cleanup(upstream.Close)
			pool := model.VideoRoutingPool{MediaRetry: &dynamic_routing_setting.MediaRetry{MaxRetries: common.GetPointer(2), StatusCodes: "502", OnFailure: common.GetPointer(true)}, VideoPoolScope: model.VideoPoolScope{Model: "pool-video", RoutingGroup: "pool-a"}, Resolution: "480p", Mode: model.RoutingModePriority, WindowMinutes: 30, MinSamples: 1}
			var outsideID int
			for i, key := range keys {
				ch := model.Channel{Type: constant.ChannelTypeTaskPlugin, Name: key, Key: "fixture", BaseURL: &upstream.URL, Models: pool.Model, Group: pool.RoutingGroup, Status: common.ChannelStatusEnabled, AutoBan: common.GetPointer(0), Priority: common.GetPointer(int64(100 - i)), Setting: common.GetPointer(fmt.Sprintf(`{"task_plugin_key":%q}`, key))}
				if key == "outside" && tc.prompt == "inherited pool" {
					ch.OtherSettings = `{"parameter_capabilities":{"defaults":{"resolution":{"allowed_values":["720p"],"participate_in_selection":true}}}}`
				}
				require.NoError(t, model.DB.Create(&ch).Error)
				require.NoError(t, ch.AddAbilities(nil))
				if key == "outside" {
					outsideID = ch.Id
				}
				if key == "clip" && tc.prompt != "empty pool" || key == "backup" && (len(tc.paths) > 1 || tc.prompt == "partial" || tc.prompt == "reject both") {
					pool.Channels = append(pool.Channels, model.ModelRoutingPoolChannel{ChannelID: ch.Id, Enabled: true, Priority: int64(10 - i)})
				}
			}
			if tc.prompt == "inherited pool" {
				// With no resolution override, the default pool and the original
				// request capabilities together decide which decoders are eligible.
				pool.Channels = append(pool.Channels, model.ModelRoutingPoolChannel{ChannelID: outsideID, Enabled: true, Priority: 20})
				require.NoError(t, model.SaveModelRoutingPool(&model.ModelRoutingPool{Model: pool.Model, RoutingGroup: pool.RoutingGroup, Mode: pool.Mode, Channels: pool.Channels}, ""))
			} else {
				require.NoError(t, model.SaveVideoRoutingPools([]model.VideoRoutingPool{pool}))
			}
			var release *model.ParameterPolicyRelease
			if tc.prompt == "V2 poll failure" {
				sources, err := model.InspectParameterPolicySources(pool.Model, user.Id)
				require.NoError(t, err)
				for id, channel := range sources.Channels {
					channel.PolicyVersion = 2
					sources.Channels[id] = channel
				}
				release, err = model.PublishParameterPolicy(model.ParameterPolicyRelease{
					SourceDigest: sources.SourceDigest, UserID: user.Id, Channels: sources.Channels,
					Model: model.ModelRequestPolicy{PolicyVersion: 2, Model: pool.Model,
						ParameterCapabilities: &dto.ParameterCapabilityConfig{Defaults: map[string]dto.ParameterCapability{
							"prompt": {AllowedValues: []string{tc.prompt}},
						}},
						ParamOverride: map[string]any{"operations": []any{map[string]any{"mode": "append", "path": "prompt", "value": "!"}}},
					},
				}, "")
				require.NoError(t, err)
			}
			model.InitChannelCache()
			model.RefreshPricing()
			engine := gin.New()
			engine.Use(func(c *gin.Context) { c.Set(common.RequestIdKey, "video-pool"); c.Next() })
			SetVideoRouter(engine)
			SetTaskPluginProtocolRouter(engine)
			req := httptest.NewRequest(http.MethodPost, "/v1/videos", strings.NewReader(fmt.Sprintf(`{"model":"pool-video","prompt":%q,"seconds":4,"resolution":"480p"}`, tc.prompt)))
			req.Header.Set("Authorization", "Bearer "+token.Key)
			req.Header.Set("Content-Type", gin.MIMEJSON)
			rec := httptest.NewRecorder()
			engine.ServeHTTP(rec, req)
			wait(t)
			assert.Equal(t, tc.status, rec.Code, rec.Body.String())
			if strings.HasSuffix(tc.prompt, "poll failure") {
				var pending model.Task
				require.NoError(t, model.DB.First(&pending).Error)
				require.NotNil(t, pending.PrivateData.MediaRetry)
				if release != nil {
					assert.Equal(t, release.Revision, pending.PrivateData.MediaRetry.PolicyRevision)
					_, err := model.RollbackParameterPolicy(pool.Model, user.Id, release.Revision)
					require.NoError(t, err)
				}
				decoded = nil
				upstreamID := pending.GetUpstreamTaskID()
				require.NoError(t, service.UpdateVideoTasks(context.Background(), pending.Platform, map[int][]string{pending.ChannelId: {upstreamID}}, map[string]*model.Task{upstreamID: &pending}))
				assert.NotContains(t, decoded, "clip", "the already attempted channel must not be revalidated")
			}
			assert.Equal(t, tc.paths, paths)
			if tc.prompt == "reject" {
				assert.Equal(t, []string{"clip"}, decoded)
			} else {
				assert.NotContains(t, decoded, "outside")
			}
			if tc.status != http.StatusOK {
				var rows []model.Log
				require.NoError(t, model.LOG_DB.Where("request_id = ?", "video-pool").Find(&rows).Error)
				require.Len(t, rows, 1)
				log := rows[0]
				assert.Equal(t, model.LogTypeError, log.Type)
				assert.Equal(t, 0, log.Quota)
				counts, err := model.GetChannelErrorCounts(0)
				require.NoError(t, err)
				assert.Empty(t, counts, "local validation must not trigger channel health alerts")
				assert.Equal(t, "pool-video", log.ModelName)
				assert.Equal(t, token.Id, log.TokenId)
				assert.Equal(t, token.Group, log.Group)
				stage := gjson.Get(log.Other, "admin_info.failure_stage").String()
				if tc.prompt == "empty pool" {
					assert.Empty(t, decoded)
					assert.Zero(t, log.ChannelId)
					assert.Equal(t, "select_channel", stage)
				} else {
					assert.Equal(t, pool.Channels[0].ChannelID, log.ChannelId)
					if strings.HasPrefix(tc.prompt, "reject") {
						assert.Contains(t, log.Content, "clip rejects watermark")
						assert.NotContains(t, log.Content, "outside")
						assert.Equal(t, "plugin_validation", stage)
					} else {
						assert.Contains(t, log.Content, "unavailable usage fields")
						assert.Equal(t, "model_price_error", gjson.Get(log.Other, "error_code").String())
						assert.Equal(t, "billing_preparation", stage)
					}
				}
			}
			if tc.prompt == "partial" || strings.HasPrefix(tc.prompt, "reject") {
				filter := model.LogFilter{RequestId: "video-pool"}
				rows, _, err := model.GetAllLogs(filter, 0, 10)
				require.NoError(t, err)
				require.Len(t, rows, 1)
				model.FormatAdminLogs(rows)
				rejections := gjson.Get(rows[0].Other, "admin_info.channel_rejections").Array()
				expected := map[string]int{"clip": pool.Channels[0].ChannelID}
				if len(pool.Channels) > 1 {
					expected["backup"] = pool.Channels[1].ChannelID
				}
				if tc.prompt == "partial" {
					delete(expected, "clip")
				}
				require.Len(t, rejections, len(expected))
				for _, entry := range rejections {
					key := entry.Get("plugin").String()
					require.Contains(t, expected, key)
					assert.EqualValues(t, expected[key], entry.Get("channel_id").Int())
					assert.Equal(t, key, entry.Get("channel_name").String())
					assert.Equal(t, key+" rejects watermark", entry.Get("reason").String())
					delete(expected, key)
				}
				self, _, err := model.GetUserLogs(user.Id, filter, 0, 10)
				require.NoError(t, err)
				require.Len(t, self, 1)
				assert.NotContains(t, self[0].Other, "channel_rejections")
			}
			require.NoError(t, model.DB.First(&user, user.Id).Error)
			require.NoError(t, model.DB.First(&token, token.Id).Error)
			want := 1000
			if tc.status == 200 {
				want -= 219
				var logs []model.Log
				require.NoError(t, model.LOG_DB.Where("token_id = ? AND type = ?", token.Id, model.LogTypeConsume).Find(&logs).Error)
				require.Len(t, logs, 1)
				assert.Equal(t, 219, logs[0].Quota)
				assert.Equal(t, "480p", gjson.Get(logs[0].Other, "matched_tier").String())
				assert.EqualValues(t, 1, gjson.Get(logs[0].Other, "usage_facts.video_count").Int())
				assert.Equal(t, pool.Channels[len(tc.paths)-1].ChannelID, logs[0].ChannelId)
				var task model.Task
				require.NoError(t, model.DB.First(&task).Error)
				assert.EqualValues(t, model.TaskStatusSuccess, task.Status)
				assert.Equal(t, 219, task.Quota)
			}
			assert.Equal(t, want, user.Quota)
			assert.Equal(t, want, token.RemainQuota)
		})
	}
}
