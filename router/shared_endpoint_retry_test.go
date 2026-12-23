package router

import (
	"fmt"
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
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/config"
	"github.com/QuantumNous/new-api/setting/dynamic_routing_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSharedEndpointRetry(t *testing.T) {
	require.NoError(t, i18n.Init())
	previousRegistry, previousFactory := jsplugin.DefaultRegistry, service.GetTaskAdaptorFunc
	t.Cleanup(func() {
		jsplugin.DefaultRegistry, service.GetTaskAdaptorFunc = previousRegistry, previousFactory
		model.InvalidatePricingCache()
	})
	jsplugin.DefaultRegistry = jsplugin.NewRegistry()
	_, err := jsplugin.DefaultRegistry.RegisterFactory(`
export const meta={apiVersion:1,key:"mixed-image",name:"Mixed image",version:"1.0.0",author:{name:"Test"},models:["gpt-image-1"],fetchMode:"per_task",protocols:["openai_image"],capabilities:["image"],usageSchema:{image_count:{type:"number",unit:"count",description:{en:"Image generation unit price",zh:"图片生成单价"}}}};
export const protocols={openai_image:{decodeRequest(ctx){const b=ctx.body.value;if(b.prompt==="reject")throw new Error("unsupported");return {kind:"submit",model:ctx.model,action:"image_generation",requestBody:{fromPlugin:b.prompt,n:b.n}};},render(ctx,task){return {data:task.data.data};}}};
export function buildSubmitRequest(ctx){return {url:ctx.baseUrl+"/plugin",method:"POST",body:ctx.requestBody};}
export function extractUsage(ctx){return {image_count:ctx.requestBody.n};}
export function parseSubmitResponse(ctx,r){
  if(r.body.failed)return {taskId:"rejected",immediate:{status:"FAILURE",reason:"generation failed"}};
  if(!r.body.data)throw new Error("unknown submission");
  return {taskId:"provider-id",taskData:r.body,immediate:{status:"SUCCESS",progress:"100%"}};
}
export function extractUsageOnSubmit(ctx,body){return {image_count:body.data[0].b64_json?1:ctx.requestBody.n};}
export function buildQueryRequest(ctx){throw new Error("not pending");}
export function parseTaskResult(){throw new Error("not pending");}
`, jsplugin.Options{})
	require.NoError(t, err)
	service.GetTaskAdaptorFunc = func(p constant.TaskPlatform) service.TaskPollingAdaptor { return relay.GetTaskAdaptor(p) }
	service.InitHttpClient()
	t.Setenv("ASSET_STORAGE_ENABLED", "false")
	for _, tc := range []struct {
		name, channels, prompt                      string
		retries, firstStatus, wantCalls, wantStatus int
	}{
		{"ordinary to plugin", "OP", "tree", 2, 502, 2, 200},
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
			var calls atomic.Int32
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				i := int(calls.Add(1)) - 1
				if !assert.Less(t, i, len(tc.channels)) {
					w.WriteHeader(500)
					return
				}
				var body map[string]any
				assert.NoError(t, common.DecodeJson(r.Body, &body))
				if tc.channels[i] == 'P' {
					assert.Equal(t, "/plugin", r.URL.Path)
					assert.Equal(t, tc.prompt, body["fromPlugin"])
				} else {
					assert.Equal(t, "/v1/images/generations", r.URL.Path)
					assert.Equal(t, tc.prompt, body["prompt"])
					assert.NotContains(t, body, "fromPlugin")
				}
				var wallet model.User
				var key model.Token
				assert.NoError(t, model.DB.First(&wallet, user.Id).Error)
				assert.NoError(t, model.DB.First(&key, token.Id).Error)
				assert.Equal(t, 1000-100*count, wallet.Quota)
				assert.Equal(t, 1000-100*count, key.RemainQuota)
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
				}
				require.NoError(t, model.DB.Create(&ch).Error)
				require.NoError(t, ch.AddAbilities(nil))
				pool.Channels = append(pool.Channels, model.ModelRoutingPoolChannel{ChannelID: ch.Id, Enabled: true, Priority: int64(10 - i)})
			}
			if tc.prompt == "large" {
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
			model.InitChannelCache()
			model.RefreshPricing()
			engine := gin.New()
			engine.Use(func(c *gin.Context) { c.Set(common.RequestIdKey, "mixed-retry"); c.Next() })
			SetRelayRouter(engine)
			SetTaskPluginProtocolRouter(engine)
			req := httptest.NewRequest(http.MethodPost, "/v1/images/generations", strings.NewReader(fmt.Sprintf(`{"model":"gpt-image-1","prompt":%q,"n":%d,"size":"1024x1024"}`, tc.prompt, count)))
			req.Header.Set("Authorization", "Bearer "+token.Key)
			req.Header.Set("Content-Type", gin.MIMEJSON)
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
