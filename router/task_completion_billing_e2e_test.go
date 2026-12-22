package router

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	pluginruntime "github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/relay"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/config"
	"github.com/QuantumNous/new-api/setting/dynamic_routing_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGroupModelImageRequestPrice(t *testing.T) {
	require.NoError(t, i18n.Init())
	setupModelSpecialRatioE2E(t)
	require.NoError(t, ratio_setting.UpdateGroupModelPrices(`[
		{"group":"pool-a","model":"gpt-image-1","unit":"request","price":0.12},
		{"group":"pool-b","model":"gpt-image-1","unit":"request","price":0.08}
	]`))
	t.Cleanup(func() { require.NoError(t, ratio_setting.UpdateGroupModelPrices(`[]`)) })
	previous, err := common.Marshal(ratio_setting.CustomerModelPricesCopy())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, ratio_setting.UpdateCustomerModelPrices(string(previous))) })
	require.NoError(t, ratio_setting.UpdateCustomerModelPrices(`{"pool-a":{"pool-a":{"gpt-image-1":{"unit":"image","price":0.15,"tiers":[{"when":{"size":"1024x1024","quality":"high"},"price":0.21}]}}}}`))
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/v1/images/generations", r.URL.Path)
		w.Header().Set("Content-Type", gin.MIMEJSON)
		_, _ = w.Write([]byte(`{"created":1,"data":[{"b64_json":"YQ=="},{"b64_json":"Yg=="}]}`))
	}))
	t.Cleanup(upstream.Close)
	ch := model.Channel{Type: constant.ChannelTypeOpenAI, Name: "direct-image-price", Key: "provider", BaseURL: &upstream.URL, Models: "gpt-image-1", Group: "pool-a,pool-b", Status: common.ChannelStatusEnabled}
	require.NoError(t, model.DB.Create(&ch).Error)
	require.NoError(t, ch.AddAbilities(nil))
	model.InitChannelCache()
	engine := gin.New()
	SetRelayRouter(engine)
	SetTaskPluginProtocolRouter(engine)
	for _, scenario := range []struct {
		group string
		quota int
	}{
		{"pool-a", 420}, // Two delivered images, overriding the group rate and reserved n=3.
		{"pool-b", 80},
	} {
		t.Run(scenario.group, func(t *testing.T) {
			user := model.User{Username: scenario.group, AffCode: scenario.group, Group: scenario.group, Status: common.UserStatusEnabled, Quota: 1000}
			require.NoError(t, model.DB.Create(&user).Error)
			token := model.Token{UserId: user.Id, Key: "image" + strings.ReplaceAll(scenario.group, "-", ""), Group: scenario.group, Status: common.TokenStatusEnabled, ExpiredTime: -1, RemainQuota: 1000}
			require.NoError(t, model.DB.Create(&token).Error)
			request := httptest.NewRequest(http.MethodPost, "/v1/images/generations", strings.NewReader(`{"model":"gpt-image-1","prompt":"A tree","size":"1024x1024","quality":"high","n":3}`))
			request.Header.Set("Authorization", "Bearer "+token.Key)
			request.Header.Set("Content-Type", gin.MIMEJSON)
			response := httptest.NewRecorder()
			engine.ServeHTTP(response, request)
			require.Equal(t, http.StatusOK, response.Code, response.Body.String())
			require.NoError(t, model.DB.First(&user, user.Id).Error)
			require.NoError(t, model.DB.First(&token, token.Id).Error)
			assert.Equal(t, 1000-scenario.quota, user.Quota)
			assert.Equal(t, 1000-scenario.quota, token.RemainQuota)
		})
	}
}

func TestPluginTerminalBillingEndToEnd(t *testing.T) {
	require.NoError(t, i18n.Init())
	for _, tc := range []struct {
		name                                    string
		immediate, expression, monthly, failure bool
		retryChange                             string
		mapped                                  bool
		modelDiscount                           *float64
		groupPriceUnit                          string
	}{
		{"media failover shared protocol", false, true, false, false, "mediaProtocol", false, nil, ""},
		{"media failover after polling", false, true, false, false, "media", false, nil, ""},
		{"media failover monthly exhausted", false, true, true, true, "media", false, nil, ""},
		{"media failover monthly", false, true, true, false, "media", false, nil, ""},
		{"media failover exhausted", false, true, false, true, "media", false, nil, ""},
		{"media failover immediate", true, true, false, false, "media", false, nil, ""},
		{"media failover shared budget", false, true, false, true, "media504", false, nil, ""},
		{"media failover custom status", false, true, false, false, "media504", false, nil, ""},
		{"immediate expression", true, true, false, false, "", false, nil, ""},
		{"immediate expression failure", true, true, false, true, "", false, nil, ""},
		{"immediate monthly expression", true, true, true, false, "", false, nil, ""},
		{"immediate monthly expression failure", true, true, true, true, "", false, nil, ""},
		{"polled monthly expression", false, true, true, false, "", false, nil, ""},
		{"polled monthly expression failure", false, true, true, true, "", false, nil, ""},
		{"immediate ratio", true, false, false, false, "", false, nil, ""},
		{"immediate ratio failure", true, false, false, true, "", false, nil, ""},
		{"immediate monthly ratio", true, false, true, false, "", false, nil, ""},
		{"polled monthly ratio failure with usage", false, false, true, true, "", false, nil, ""},
		{"retry retains expression and quota unit", true, true, false, false, "expression", false, nil, ""},
		{"retry retains expression mode", false, true, false, false, "mode", false, nil, ""},
		{"retry retains deleted expression through monthly polling", false, true, true, false, "deleted", false, nil, ""},
		{"mapped target cannot override the public model price", true, true, false, false, "", true, nil, ""},
		{"retry freezes mapped expression and quota unit", true, true, false, false, "expression", true, nil, ""},
		{"retry retains mapped expression mode", false, true, false, false, "mode", true, nil, ""},
		{"retry retains deleted mapped expression through monthly polling", false, true, true, false, "deleted", true, nil, ""},
		{"immediate public model contract expression", true, true, true, false, "", true, common.GetPointer(0.6), ""},
		{"immediate public model contract expression failure", true, true, true, true, "", true, common.GetPointer(0.6), ""},
		{"polled public model contract freezes expression discount", false, true, true, false, "", true, common.GetPointer(0.6), ""},
		{"polled public model contract expression failure", false, true, true, true, "", true, common.GetPointer(0.6), ""},
		{"immediate model contract ratio", true, false, true, false, "", false, common.GetPointer(0.6), ""},
		{"polled model contract freezes ratio discount", false, false, true, false, "", false, common.GetPointer(0.6), ""},
		{"polled model contract ratio failure", false, false, true, true, "", false, common.GetPointer(0.6), ""},
		{"polled zero model contract", false, true, true, false, "", true, common.GetPointer(0.0), ""},
		{"customer tier replaces discounts and stays frozen for measured seconds", false, true, false, false, "", false, common.GetPointer(0.6), "customer"},
		{"customer per-request price ignores duration", true, true, false, false, "", false, nil, "flat"},
		{"group price per request with customer discount", true, false, false, false, "", false, common.GetPointer(0.6), "request"},
		{"group price per second at selected resolution is frozen through polling", false, false, false, false, "", false, nil, "second"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setupRelayRouterTestDB(t)
			require.NoError(t, model.DB.AutoMigrate(&model.Channel{}, &model.ChannelModelOverride{}, &model.Task{}, &model.Log{}, &model.Option{}, &model.UserSubscription{}, &model.UserGroupModelMonthlyUsage{}, &model.GroupModelDiscountSettlement{}, &model.GroupModelDiscountAdjustment{}))
			require.NoError(t, model.MigrateGrossProfit(model.DB))
			saved := map[string]string{}
			require.NoError(t, config.GlobalConfig.SaveToDB(func(k, v string) error { saved[k] = v; return nil }))
			prices, ratios := ratio_setting.ModelPrice2JSONString(), ratio_setting.ModelRatio2JSONString()
			oldQuota, oldLog, oldBatch, oldCache := common.QuotaPerUnit, common.LogConsumeEnabled, common.BatchUpdateEnabled, common.MemoryCacheEnabled
			oldRegistry, oldFactory := pluginruntime.DefaultRegistry, service.GetTaskAdaptorFunc
			oldRetries := common.RetryTimes
			t.Cleanup(func() {
				require.NoError(t, config.GlobalConfig.LoadFromDB(saved))
				require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(prices))
				require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(ratios))
				common.QuotaPerUnit, common.LogConsumeEnabled, common.BatchUpdateEnabled, common.MemoryCacheEnabled = oldQuota, oldLog, oldBatch, oldCache
				pluginruntime.DefaultRegistry, service.GetTaskAdaptorFunc = oldRegistry, oldFactory
				common.RetryTimes = oldRetries
			})
			common.RetryTimes = 1
			common.QuotaPerUnit, common.LogConsumeEnabled, common.BatchUpdateEnabled, common.MemoryCacheEnabled = 1000, true, false, true
			require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{}`))
			require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(`{"billing-fixture":2}`))
			settings := map[string]string{"billing_setting.billing_mode": `{}`, "group_ratio_setting.group_ratio": `{"default":0.25,"task-pool":0.4}`, "group_ratio_setting.model_tiered_ratios": `{}`, "group_ratio_setting.group_group_ratio": `{}`, "group_ratio_setting.group_group_model_ratio": `{}`}
			usingGroup := "default"
			if tc.modelDiscount != nil {
				usingGroup = "task-pool"
				settings["group_ratio_setting.group_special_usable_group"] = `{"default":{"task-pool":"Task pool"}}`
				settings["group_ratio_setting.group_group_ratio"] = `{"default":{"task-pool":0.8}}`
				settings["group_ratio_setting.group_group_model_ratio"] = fmt.Sprintf(`{"default":{"task-pool":{"billing-fixture":%g,"billing-target":9}}}`, *tc.modelDiscount)
			}
			const expressionModel = "billing-fixture"
			if tc.mapped {
				settings["billing_setting.plugin_billing_expr"] = `{"billing-fixture::billing-target":"tier(\"cost\", u(\"seconds\") * 5)"}`
				require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{"billing-fixture":0.003}`))
			}
			if tc.expression {
				settings["billing_setting.billing_mode"] = fmt.Sprintf(`{%q:"tiered_expr"}`, expressionModel)
				settings["billing_setting.billing_expr"] = fmt.Sprintf(`{%q:%q}`, expressionModel, `tier("base", u("seconds") * (param("quality") == "high" ? 2 : 1))`)
				if tc.mapped {
					settings["billing_setting.billing_mode"] = `{"billing-fixture":"tiered_expr","billing-target":"tiered_expr"}`
					settings["billing_setting.billing_expr"] = `{"billing-fixture":"tier(\"base\", u(\"seconds\") * (param(\"quality\") == \"high\" ? 2 : 1))","billing-target":"u(\"seconds\") * 9"}`
				}
			}
			if tc.monthly {
				settings["group_ratio_setting.model_tiered_ratios"] = fmt.Sprintf(`{%q:{"billing-fixture":{"enabled":true,"effective_from":0,"effective_until":null,"timezone":"UTC","tiers":[{"min_monthly_original_quota":0,"ratio":1},{"min_monthly_original_quota":10000,"ratio":0.5}]}}}`, usingGroup)
			}
			require.NoError(t, config.GlobalConfig.LoadFromDB(settings))
			customerPrice := tc.groupPriceUnit == "customer" || tc.groupPriceUnit == "flat"
			if customerPrice {
				oldPrices, err := common.Marshal(ratio_setting.CustomerModelPricesCopy())
				require.NoError(t, err)
				t.Cleanup(func() { require.NoError(t, ratio_setting.UpdateCustomerModelPrices(string(oldPrices))) })
				raw := fmt.Sprintf(`{"default":{%q:{"billing-fixture":{"unit":"second","price":0.2,"tiers":[{"when":{"resolution":"1080p","audio":"true"},"price":0.6}]}}}}`, usingGroup)
				if tc.groupPriceUnit == "flat" {
					raw = `{"default":{"default":{"billing-fixture":{"unit":"request","price":4.3}}}}`
				}
				require.NoError(t, ratio_setting.UpdateCustomerModelPrices(raw))
			} else if tc.groupPriceUnit != "" {
				common.OptionMapRWMutex.Lock()
				previousOptionMap := common.OptionMap
				common.OptionMap = map[string]string{}
				common.OptionMapRWMutex.Unlock()
				t.Cleanup(func() {
					common.OptionMapRWMutex.Lock()
					common.OptionMap = previousOptionMap
					common.OptionMapRWMutex.Unlock()
				})
				oldGroupPrices, err := common.Marshal(ratio_setting.ListGroupModelPrices())
				require.NoError(t, err)
				t.Cleanup(func() {
					if string(oldGroupPrices) == "null" {
						oldGroupPrices = []byte("[]")
					}
					require.NoError(t, ratio_setting.UpdateGroupModelPrices(string(oldGroupPrices)))
				})
				groupPrices := fmt.Sprintf(`[{"group":%q,"model":"billing-fixture","resolution":"720p","unit":%q,"price":0.1},{"group":%q,"model":"billing-fixture","resolution":"1080p","unit":%q,"price":0.35}]`, usingGroup, tc.groupPriceUnit, usingGroup, tc.groupPriceUnit)
				require.NoError(t, model.UpdateOption(ratio_setting.GroupModelPricesOptionKey, groupPrices))
				var persisted model.Option
				require.NoError(t, model.DB.Where(&model.Option{Key: ratio_setting.GroupModelPricesOptionKey}).First(&persisted).Error)
				assert.JSONEq(t, groupPrices, persisted.Value)
			}
			pluginruntime.DefaultRegistry = pluginruntime.NewRegistry()
			_, err := pluginruntime.DefaultRegistry.RegisterFactory(`
export const meta = {apiVersion:1,key:"billing-fixture",name:"Billing fixture",version:"1.0.0",author:{name:"Test"},models:["billing-fixture","billing-target"],fetchMode:"per_task",protocols:["openai_video"],usageSchema:{seconds:{type:"number",unit:"second",description:{en:"Video generation unit price",zh:"视频生成单价"}},resolution:{enum:["720p","1080p"]},audio:{type:"boolean"}},routes:[{method:"POST",path:"/billing-fixture/jobs",type:"submit",decode:"decode",render:"created"}]};
export function listArtifacts(){return [];}
export function buildContentRequest(){throw new Error("no content");}
export const protocols = {openai_video:{render(ctx,task){return {id:task.task_id,status:task.status};},decodeRequest(ctx){return {kind:"submit",model:ctx.body.value.model,action:"text_to_video",requestBody:ctx.body.value};}}};
export const native = {decode(ctx){return {kind:"submit",model:ctx.body.value.model,action:"text_to_video",requestBody:ctx.body.value};},created(ctx,task){return {id:task.task_id,status:task.status};}};
export function buildSubmitRequest(ctx){return {url:ctx.baseUrl+"/submit",method:"POST",body:ctx.requestBody};}
export function extractUsage(ctx){return {seconds:ctx.requestBody.seconds,resolution:ctx.requestBody.resolution,audio:true};}
export function parseSubmitResponse(ctx,response){const b=response.body;return {taskId:"provider-job",taskData:b,immediate:b.immediate?{taskId:"provider-job",status:b.status,progress:"100%",reason:"provider failure",totalTokens:b.tokens}:undefined};}
export function buildQueryRequest(ctx){return {url:ctx.baseUrl+"/query",method:"GET"};}
export function parseTaskResult(ctx,b){return {taskId:"provider-job",status:b.status,progress:"100%",reason:"provider failure",totalTokens:b.tokens};}
export function extractUsageOnComplete(task,result,b){return {seconds:b.seconds};}
`, pluginruntime.Options{})
			require.NoError(t, err)
			service.GetTaskAdaptorFunc = func(p constant.TaskPlatform) service.TaskPollingAdaptor { return relay.GetTaskAdaptor(p) }
			service.InitHttpClient()
			t.Setenv("ASSET_STORAGE_ENABLED", "false")
			media := strings.HasPrefix(tc.retryChange, "media")
			status := "SUCCESS"
			if tc.failure {
				status = "FAILURE"
			}
			var submits, polls atomic.Int32
			var retryBalance atomic.Int64
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodPost {
					if submits.Add(1) == 1 && tc.retryChange == "media504" {
						w.WriteHeader(http.StatusGatewayTimeout)
						_, _ = w.Write([]byte(`{"error":"timeout"}`))
						return
					}
					if submits.Load() == 1 && tc.retryChange != "" && !media {
						changed := map[string]string{}
						switch tc.retryChange {
						case "expression":
							changed["billing_setting.billing_expr"] = fmt.Sprintf(`{%q:%q}`, expressionModel, `u("seconds") * 99`)
						case "mode":
							changed["billing_setting.billing_mode"] = `{}`
						case "deleted":
							changed["billing_setting.billing_expr"] = `{}`
						}
						assert.NoError(t, config.GlobalConfig.LoadFromDB(changed))
						common.QuotaPerUnit = 2000
						w.Header().Set("Content-Type", "application/json")
						w.WriteHeader(http.StatusServiceUnavailable)
						_, _ = w.Write([]byte(`{"error":{"message":"retry another channel"}}`))
						return
					}
					if tc.retryChange != "" {
						var admitted model.User
						if assert.NoError(t, model.DB.First(&admitted).Error) {
							retryBalance.Store(int64(admitted.Quota))
						}
					}
				} else {
					polls.Add(1)
				}
				w.Header().Set("Content-Type", "application/json")
				outcome := status
				if media && submits.Load() == 1 {
					outcome = "FAILURE"
				}
				_, _ = fmt.Fprintf(w, `{"immediate":%t,"status":%q,"seconds":8,"tokens":800}`, tc.immediate, outcome)
			}))
			t.Cleanup(upstream.Close)
			user := model.User{Username: "terminal-billing", Group: "default", Status: common.UserStatusEnabled, Quota: 100000}
			require.NoError(t, model.DB.Create(&user).Error)
			token := model.Token{UserId: user.Id, Key: "terminalbilling", Group: usingGroup, Status: common.TokenStatusEnabled, ExpiredTime: -1, RemainQuota: 100000}
			require.NoError(t, model.DB.Create(&token).Error)
			channelSettings := `{"task_plugin_key":"billing-fixture"}`
			ch := model.Channel{Type: constant.ChannelTypeTaskPlugin, Name: "billing-fixture", Key: "provider-key", Models: "billing-fixture", Group: usingGroup, Status: common.ChannelStatusEnabled, BaseURL: &upstream.URL, Setting: &channelSettings, AutoBan: common.GetPointer(0), Priority: common.GetPointer(int64(10))}
			if tc.mapped {
				ch.ModelMapping = common.GetPointer(`{"billing-fixture":"billing-target"}`)
			}
			require.NoError(t, model.DB.Create(&ch).Error)
			require.NoError(t, ch.AddAbilities(nil))
			var retryChannel model.Channel
			if tc.retryChange != "" {
				retryChannel = ch
				retryChannel.Id, retryChannel.Name, retryChannel.Priority = 0, "billing-fixture-retry", common.GetPointer(int64(1))
				require.NoError(t, model.DB.Create(&retryChannel).Error)
				require.NoError(t, retryChannel.AddAbilities(nil))
			}
			if media {
				common.RetryTimes = 0
				rule := &dynamic_routing_setting.MediaRetry{MaxRetries: common.GetPointer(1), StatusCodes: "400,408,504,524", OnFailure: common.GetPointer(true)}
				pool := model.ModelRoutingPool{Model: ch.Models, RoutingGroup: usingGroup, Mode: model.RoutingModePriority, Tuning: &dynamic_routing_setting.Overrides{MediaRetry: rule},
					Channels: []model.ModelRoutingPoolChannel{{ChannelID: ch.Id, Enabled: true, Priority: 10, RetryTimes: common.GetPointer(4)}, {ChannelID: retryChannel.Id, Enabled: true, Priority: 1}}}
				if tc.failure && tc.retryChange == "media504" {
					// A third channel is still eligible when the accepted second
					// attempt fails. The earlier 504 already spent the retry.
					spare := ch
					spare.Id, spare.Name, spare.Priority = 0, "spare", common.GetPointer(int64(0))
					require.NoError(t, model.DB.Create(&spare).Error)
					require.NoError(t, spare.AddAbilities(nil))
					pool.Channels = append(pool.Channels, model.ModelRoutingPoolChannel{ChannelID: spare.Id, Enabled: true})
				} else if tc.failure {
					// No channel can be revisited, even with spare budget.
					rule.MaxRetries = common.GetPointer(3)
				}
				require.NoError(t, model.SaveModelRoutingPool(&pool, ""))
			}
			model.InitChannelCache()
			engine := gin.New()
			engine.Use(func(c *gin.Context) { c.Set(common.RequestIdKey, "media-request"); c.Next() })
			engine.NoRoute(SetPluginRouter(engine))
			if tc.retryChange == "mediaProtocol" {
				SetVideoRouter(engine)
				SetTaskPluginProtocolRouter(engine)
			}
			if tc.mapped || tc.groupPriceUnit != "" {
				model.InvalidatePricingCache()
				engine.GET("/catalog-prices", func(c *gin.Context) {
					c.Set("id", user.Id)
					controller.GetPricing(c)
				})
				catalog := httptest.NewRecorder()
				engine.ServeHTTP(catalog, httptest.NewRequest(http.MethodGet, "/catalog-prices", nil))
				require.Equal(t, http.StatusOK, catalog.Code, catalog.Body.String())
				var response struct {
					Prices []ratio_setting.GroupModelPrice `json:"group_model_prices"`
				}
				require.NoError(t, common.Unmarshal(catalog.Body.Bytes(), &response))
				assert.NotContains(t, catalog.Body.String(), "billing_plugin_variants")
				assert.NotContains(t, catalog.Body.String(), `\"cost\"`)
				if customerPrice {
					require.Len(t, response.Prices, 1)
					assert.True(t, response.Prices[0].CustomerFixed)
					if tc.groupPriceUnit == "customer" {
						assert.Equal(t, 0.2, response.Prices[0].Price)
						require.Len(t, response.Prices[0].Tiers, 1)
						assert.Equal(t, 0.6, *response.Prices[0].Tiers[0].Price)
					} else {
						assert.Equal(t, 4.3, response.Prices[0].Price)
					}
				} else if tc.groupPriceUnit != "" {
					require.Len(t, response.Prices, 2)
					assert.Equal(t, "1080p", response.Prices[1].Resolution)
					assert.Equal(t, tc.groupPriceUnit, response.Prices[1].Unit)
					wantPrice := 0.35
					if tc.modelDiscount != nil {
						wantPrice *= *tc.modelDiscount
					}
					assert.InDelta(t, wantPrice, response.Prices[1].Price, 1e-10)
				}
			}
			path := "/billing-fixture/jobs"
			if tc.retryChange == "mediaProtocol" {
				path = "/v1/videos"
			}
			req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"model":"billing-fixture","prompt":"test","seconds":5,"quality":"high","resolution":"1080p"}`))
			req.Header.Set("Content-Type", gin.MIMEJSON)
			req.Header.Set("Authorization", "Bearer terminalbilling")
			recorder := httptest.NewRecorder()
			engine.ServeHTTP(recorder, req)
			require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
			var task model.Task
			require.NoError(t, model.DB.First(&task).Error)
			if tc.mapped {
				assert.Equal(t, "billing-fixture", task.Properties.OriginModelName)
				assert.Equal(t, "billing-target", task.Properties.UpstreamModelName)
				require.NotNil(t, task.PrivateData.GrossProfit)
				assert.Equal(t, model.CostTaskExpression, task.PrivateData.GrossProfit.CostUnit)
				assert.Equal(t, `tier("cost", u("seconds") * 5)`, task.PrivateData.GrossProfit.Expression)
				require.NotNil(t, task.PrivateData.BillingContext)
				require.NotNil(t, task.PrivateData.BillingContext.TieredSnapshot)
				assert.Equal(t, "billing-fixture", task.PrivateData.BillingContext.TieredSnapshot.ModelName)
			}
			firstChannel := ch.Id
			if media && (tc.immediate || tc.retryChange == "media504") {
				ch = retryChannel
			}
			if tc.retryChange != "" && !media {
				wantReserve := 2500
				if tc.monthly {
					wantReserve = 10000
				}
				assert.EqualValues(t, 100000-wantReserve, retryBalance.Load(), "the retry must reserve the frozen expression estimate before dispatch")
				assert.Equal(t, retryChannel.Id, task.ChannelId)
				require.NoError(t, model.DB.First(&ch, ch.Id).Error)
				assert.Zero(t, ch.UsedQuota, "failed attempt must not consume channel quota")
				ch = retryChannel
				require.NotNil(t, task.PrivateData.BillingContext)
				snapshot := task.PrivateData.BillingContext.TieredSnapshot
				require.NotNil(t, snapshot)
				assert.Equal(t, `tier("base", u("seconds") * (param("quality") == "high" ? 2 : 1))`, snapshot.ExprString)
				assert.Equal(t, 1000.0, snapshot.QuotaPerUnit)
				if !tc.immediate {
					assert.Equal(t, wantReserve, task.Quota, "initial settlement must use the same expression as completion")
				}
			}
			if !tc.immediate {
				if customerPrice {
					assert.Equal(t, 3000, task.Quota)
					require.NoError(t, ratio_setting.UpdateCustomerModelPrices("{}"))
				} else if tc.groupPriceUnit != "" {
					assert.Equal(t, 1750, task.Quota, "reserve five seconds at the published 1080p rate")
					require.NoError(t, ratio_setting.UpdateGroupModelPrices(`[]`))
				}
				if tc.modelDiscount != nil {
					require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{"group_ratio_setting.group_group_model_ratio": `{"default":{"task-pool":{"billing-fixture":0.9,"billing-target":9}}}`}))
				}
				if tc.retryChange == "media" || tc.retryChange == "mediaProtocol" {
					require.NotNil(t, task.PrivateData.MediaRetry)
					stale := task
					originalID := task.TaskID
					before := task.Quota
					require.NoError(t, service.UpdateVideoTasks(context.Background(), task.Platform, map[int][]string{ch.Id: {task.GetUpstreamTaskID()}}, map[string]*model.Task{task.GetUpstreamTaskID(): &task}))
					require.NoError(t, model.DB.First(&task, task.ID).Error)
					require.Equal(t, retryChannel.Id, task.ChannelId)
					assert.Equal(t, originalID, task.TaskID)
					assert.Equal(t, before, task.Quota)
					assert.EqualValues(t, 100000-before, retryBalance.Load())
					won, err := stale.ClaimMediaRetry(stale.Status)
					require.NoError(t, err)
					assert.False(t, won)
					ch = retryChannel
				}
				require.NoError(t, service.UpdateVideoTasks(context.Background(), task.Platform, map[int][]string{ch.Id: {task.GetUpstreamTaskID()}}, map[string]*model.Task{task.GetUpstreamTaskID(): &task}))
				require.NoError(t, model.DB.First(&task, task.ID).Error)
				if tc.modelDiscount != nil {
					// A repeated terminal observation must neither charge nor
					// refund the same task again.
					require.NoError(t, service.UpdateVideoTasks(context.Background(), task.Platform, map[int][]string{ch.Id: {task.GetUpstreamTaskID()}}, map[string]*model.Task{task.GetUpstreamTaskID(): &task}))
					require.NoError(t, model.DB.First(&task, task.ID).Error)
				}
			}
			wantOriginal, wantCharge := 8000, 2000
			if tc.expression {
				wantOriginal, wantCharge = 16000, 4000
			}
			if tc.modelDiscount != nil {
				wantCharge = int(float64(wantOriginal) * *tc.modelDiscount)
			} else if tc.monthly {
				wantCharge = wantOriginal
				if wantOriginal > 10000 {
					wantCharge = 10000 + (wantOriginal-10000)/2
				}
			}
			if tc.failure {
				wantOriginal, wantCharge = 0, 0
			}
			switch tc.groupPriceUnit {
			case "customer":
				wantCharge = 4800
			case "flat":
				wantCharge = 4300
			case "request":
				wantCharge = 210
			case "second":
				wantCharge = 2800
			}
			assert.Equal(t, model.TaskStatus(status), task.Status)
			assert.Equal(t, wantCharge, task.Quota)
			require.NoError(t, model.DB.First(&user, user.Id).Error)
			require.NoError(t, model.DB.First(&token, token.Id).Error)
			require.NoError(t, model.DB.First(&ch, ch.Id).Error)
			assert.Equal(t, 100000-wantCharge, user.Quota)
			assert.Equal(t, 100000-wantCharge, token.RemainQuota)
			assert.Equal(t, wantCharge, token.UsedQuota)
			assert.Equal(t, wantCharge, user.UsedQuota)
			assert.Equal(t, int64(wantCharge), ch.UsedQuota)
			assert.Equal(t, 1, user.RequestCount)
			var logs []model.Log
			require.NoError(t, model.LOG_DB.Where("token_id = ? AND type IN ?", token.Id, []int{model.LogTypeConsume, model.LogTypeRefund}).Find(&logs).Error)
			if media {
				var attempts []model.Log
				require.NoError(t, model.LOG_DB.Where("token_id = ? AND type IN ?", token.Id, []int{model.LogTypeError, model.LogTypeConsume, model.LogTypeRefund}).Order("id").Find(&attempts).Error)
				require.Len(t, attempts, 2)
				var finalTask model.Task
				require.NoError(t, model.DB.First(&finalTask, task.ID).Error)
				if finalTask.PrivateData.MediaRetry != nil {
					assert.Empty(t, finalTask.PrivateData.MediaRetry.Body)
					assert.Equal(t, []int{firstChannel, retryChannel.Id}, finalTask.PrivateData.MediaRetry.Channels)
				}
				assert.Equal(t, firstChannel, attempts[0].ChannelId)
				assert.Equal(t, model.LogTypeError, attempts[0].Type)
				assert.Zero(t, attempts[0].Quota)
				assert.Equal(t, retryChannel.Id, attempts[1].ChannelId)
				assert.Equal(t, wantCharge, attempts[1].Quota)
				for _, row := range attempts {
					assert.Equal(t, "media-request", row.RequestId)
				}
				if tc.failure {
					assert.Equal(t, model.LogTypeError, attempts[1].Type)
				}
			} else {
				require.NotEmpty(t, logs)
			}
			loggedCharge := 0
			for _, log := range logs {
				assert.Equal(t, "billing-fixture", log.ModelName)
				assert.Equal(t, usingGroup, log.Group)
				assert.Equal(t, ch.Id, log.ChannelId)
				if log.Type == model.LogTypeRefund {
					loggedCharge -= log.Quota
				} else {
					loggedCharge += log.Quota
				}
			}
			assert.Equal(t, wantCharge, loggedCharge, "consume minus refund logs must equal the final wallet and token charge")
			if tc.modelDiscount != nil {
				var monthlyUsage, monthlySettlements int64
				require.NoError(t, model.DB.Model(&model.UserGroupModelMonthlyUsage{}).Count(&monthlyUsage).Error)
				require.NoError(t, model.DB.Model(&model.GroupModelDiscountSettlement{}).Count(&monthlySettlements).Error)
				assert.Zero(t, monthlyUsage, "model contracts must not advance monthly discount accounting")
				assert.Zero(t, monthlySettlements)
			} else if tc.monthly {
				var usage model.UserGroupModelMonthlyUsage
				query := model.DB.Find(&usage)
				require.NoError(t, query.Error)
				if tc.immediate && tc.failure {
					assert.Zero(t, query.RowsAffected, "an already failed task must not advance monthly consumption")
				} else {
					require.EqualValues(t, 1, query.RowsAffected)
				}
				assert.EqualValues(t, wantOriginal, usage.OriginalQuota)
				assert.EqualValues(t, wantCharge, usage.ChargedQuota)
			}
			wantSubmits := int32(1)
			if tc.retryChange != "" {
				wantSubmits = 2
			}
			assert.Equal(t, wantSubmits, submits.Load())
			if tc.immediate {
				assert.Zero(t, polls.Load())
			} else {
				wantPolls := int32(1)
				if tc.modelDiscount != nil || tc.retryChange == "media" || tc.retryChange == "mediaProtocol" {
					wantPolls = 2
				}
				assert.Equal(t, wantPolls, polls.Load())
			}
		})
	}
}

func TestMediaRetryImagePolicy(t *testing.T) {
	require.NoError(t, i18n.Init())
	wait := setupModelSpecialRatioE2E(t)
	require.NoError(t, model.DB.AutoMigrate(&model.Model{}, &model.Vendor{}))
	require.NoError(t, model.MigrateGrossProfit(model.DB))
	common.RetryTimes = 1
	require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{"gpt-image-1":0.05}`))
	require.NoError(t, model.DB.Create(&model.Model{ModelName: "gpt-image-1", ModelCategory: "auto"}).Error)
	savedMap := common.OptionMap
	common.OptionMap = make(map[string]string)
	t.Cleanup(func() { common.OptionMap = savedMap })
	oldOptions := model.CurrentRequestPolicy().Options
	t.Cleanup(func() {
		require.NoError(t, model.UpdateRequestPolicyOptions(map[string]string{"ImageRetryStatusCodes": oldOptions["ImageRetryStatusCodes"]}))
		model.InvalidatePricingCache()
	})
	require.NoError(t, model.UpdateRequestPolicyOptions(map[string]string{"ImageRetryStatusCodes": "400,408,504,524"}))
	var attempts atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", gin.MIMEJSON)
		if attempts.Add(1) == 1 {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"unsupported by this channel","type":"invalid_request_error"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"created":1,"data":[{"b64_json":"YQ=="}]}`))
	}))
	t.Cleanup(upstream.Close)
	for _, name := range []string{"image-a", "image-b"} {
		ch := model.Channel{Type: constant.ChannelTypeOpenAI, Name: name, Key: "provider", BaseURL: &upstream.URL, Models: "gpt-image-1", Group: "pool-a", Status: common.ChannelStatusEnabled}
		require.NoError(t, model.DB.Create(&ch).Error)
		require.NoError(t, ch.AddAbilities(nil))
	}
	model.InitChannelCache()
	model.RefreshPricing()
	engine := gin.New()
	engine.Use(func(c *gin.Context) { c.Set(common.RequestIdKey, "image-attempt"); c.Next() })
	SetRelayRouter(engine)
	SetTaskPluginProtocolRouter(engine)
	for _, category := range []string{"auto", "text", "image", "other"} {
		t.Run(category, func(t *testing.T) {
			attempts.Store(0)
			require.NoError(t, model.DB.Model(&model.Model{}).Where("model_name = ?", "gpt-image-1").Update("model_category", category).Error)
			model.RefreshPricing()
			user := model.User{Username: "image-" + category, AffCode: category, Group: "pool-a", Status: common.UserStatusEnabled, Quota: 1000}
			require.NoError(t, model.DB.Create(&user).Error)
			token := model.Token{UserId: user.Id, Key: "image" + category, Group: "pool-a", Status: common.TokenStatusEnabled, ExpiredTime: -1, RemainQuota: 1000}
			require.NoError(t, model.DB.Create(&token).Error)
			req := httptest.NewRequest(http.MethodPost, "/v1/images/generations", strings.NewReader(`{"model":"gpt-image-1","prompt":"tree","n":1}`))
			req.Header.Set("Authorization", "Bearer "+token.Key)
			req.Header.Set("Content-Type", gin.MIMEJSON)
			recorder := httptest.NewRecorder()
			engine.ServeHTTP(recorder, req)
			if category == "text" || category == "other" {
				assert.Equal(t, http.StatusBadRequest, recorder.Code)
				assert.EqualValues(t, 1, attempts.Load())
				wait(t)
				return
			}
			require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
			assert.EqualValues(t, 2, attempts.Load())
			var logs []model.Log
			require.NoError(t, model.LOG_DB.Where("token_id = ?", token.Id).Order("id").Find(&logs).Error)
			require.Len(t, logs, 2)
			assert.NotEqual(t, logs[0].ChannelId, logs[1].ChannelId)
			assert.Equal(t, model.LogTypeError, logs[0].Type)
			assert.Zero(t, logs[0].Quota)
			assert.Equal(t, model.LogTypeConsume, logs[1].Type)
			assert.Equal(t, logs[0].RequestId, logs[1].RequestId)
			require.NoError(t, model.DB.First(&user, user.Id).Error)
			require.NoError(t, model.DB.First(&token, token.Id).Error)
			assert.Equal(t, 1000-logs[1].Quota, user.Quota)
			assert.Equal(t, user.Quota, token.RemainQuota)
		})
	}
}
