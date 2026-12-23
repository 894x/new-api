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
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	pluginruntime "github.com/QuantumNous/new-api/pkg/jsplugin"
	builtinplugins "github.com/QuantumNous/new-api/plugins"
	"github.com/QuantumNous/new-api/relay"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/config"
	"github.com/QuantumNous/new-api/setting/dynamic_routing_setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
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
		group   string
		account string
		quota   int
	}{
		{"pool-a", "pool-a", 420}, // Two delivered images, overriding the group rate and reserved n=3.
		{"pool-b", "pool-b", 80},
		{"pool-b", "image-rate", 160}, // Direct per-image price also settles on the two delivered images.
	} {
		t.Run(scenario.account, func(t *testing.T) {
			if scenario.account == "image-rate" {
				require.NoError(t, ratio_setting.UpdateGroupModelPrices(`[{"group":"pool-b","model":"gpt-image-1","unit":"image","price":0.08}]`))
			}
			user := model.User{Username: scenario.account, AffCode: scenario.account, Group: scenario.group, Status: common.UserStatusEnabled, Quota: 1000}
			require.NoError(t, model.DB.Create(&user).Error)
			token := model.Token{UserId: user.Id, Key: "image" + strings.ReplaceAll(scenario.account, "-", ""), Group: scenario.group, Status: common.TokenStatusEnabled, ExpiredTime: -1, RemainQuota: 1000}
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

func setupRetailPlugins(t *testing.T, builtins ...string) {
	t.Helper()
	require.NoError(t, i18n.Init())
	hidden := operation_setting.ShouldHideErrorDetails()
	operation_setting.UpdateHideErrorDetails(false)
	t.Cleanup(func() { operation_setting.UpdateHideErrorDetails(hidden) })
	registry, factory := pluginruntime.DefaultRegistry, service.GetTaskAdaptorFunc
	previousPrices, err := common.Marshal(ratio_setting.CustomerModelPricesCopy())
	require.NoError(t, err)
	previousRows := ratio_setting.ListGroupModelPrices()
	if previousRows == nil {
		previousRows = []ratio_setting.GroupModelPrice{}
	}
	previousGroupPrices, err := common.Marshal(previousRows)
	require.NoError(t, err)
	t.Cleanup(func() {
		pluginruntime.DefaultRegistry, service.GetTaskAdaptorFunc = registry, factory
		require.NoError(t, ratio_setting.UpdateCustomerModelPrices(string(previousPrices)))
		require.NoError(t, ratio_setting.UpdateGroupModelPrices(string(previousGroupPrices)))
		model.InvalidatePricingCache()
	})
	pluginruntime.DefaultRegistry = pluginruntime.NewRegistry()
	service.GetTaskAdaptorFunc = func(p constant.TaskPlatform) service.TaskPollingAdaptor { return relay.GetTaskAdaptor(p) }
	service.InitHttpClient()
	t.Setenv("ASSET_STORAGE_ENABLED", "false")
	for _, key := range builtins {
		source, err := builtinplugins.Source(key)
		require.NoError(t, err)
		_, err = pluginruntime.DefaultRegistry.RegisterFactory(source, pluginruntime.Options{Key: key})
		require.NoError(t, err)
	}
}

func setupRetailAccount(t *testing.T, name, category string) (model.User, model.Token, func(*testing.T)) {
	t.Helper()
	wait := setupModelSpecialRatioE2E(t)
	require.NoError(t, model.DB.AutoMigrate(&model.Model{}, &model.Vendor{}, &model.Task{}))
	require.NoError(t, model.MigrateGrossProfit(model.DB))
	require.NoError(t, model.DB.Create(&model.Model{ModelName: name, ModelCategory: category}).Error)
	user := model.User{Username: "retail", AffCode: "retail", Group: "default", Status: common.UserStatusEnabled, Quota: 1000}
	require.NoError(t, model.DB.Create(&user).Error)
	token := model.Token{UserId: user.Id, Key: "retailparity", Group: "pool-a", Status: common.TokenStatusEnabled, ExpiredTime: -1, RemainQuota: 1000}
	require.NoError(t, model.DB.Create(&token).Error)
	require.NoError(t, ratio_setting.UpdateGroupModelPrices("[]"))
	require.NoError(t, ratio_setting.UpdateCustomerModelPrices("{}"))
	return user, token, wait
}

type retailCatalogQuote struct {
	Models      []model.Pricing                 `json:"data"`
	Prices      []ratio_setting.GroupModelPrice `json:"group_model_prices"`
	Ratios      map[string]map[string]float64   `json:"group_model_ratio"`
	GroupRatios map[string]float64              `json:"group_ratio"`
}

func retailTestRouter(t *testing.T, upstream *httptest.Server, userID int, publicModel, selected string, channels ...string) (*gin.Engine, int, retailCatalogQuote) {
	t.Helper()
	var selectedID int
	for _, name := range channels {
		ch := model.Channel{Type: constant.ChannelTypeOpenAI, Name: name, Key: "provider", BaseURL: &upstream.URL, Models: publicModel, Group: "pool-a", Status: common.ChannelStatusEnabled}
		if name != "openai" {
			ch.Type = constant.ChannelTypeTaskPlugin
			ch.Setting = common.GetPointer(fmt.Sprintf(`{"task_plugin_key":%q}`, name))
		}
		if name == selected {
			ch.Priority = common.GetPointer(int64(10))
		}
		require.NoError(t, model.DB.Create(&ch).Error)
		require.NoError(t, ch.AddAbilities(nil))
		if name == selected {
			selectedID = ch.Id
		}
	}
	model.InitChannelCache()
	model.RefreshPricing()
	engine := gin.New()
	// The native Wan handler normally dispatches by channel type. Pin the
	// plugin identity here to compare both meters without changing routing.
	if publicModel == "wan3.0-video" {
		generation := pluginruntime.DefaultRegistry.Generation()
		plugin, ok := generation.Get(selected)
		require.True(t, ok)
		engine.Use(func(c *gin.Context) {
			c.Set(pluginruntime.ContextKeyPinnedPlugin, pluginruntime.PinnedPlugin{Generation: generation, Plugin: plugin})
			c.Set("expected_task_plugin_key", selected)
			c.Next()
		})
	}
	engine.Use(func(c *gin.Context) { c.Set(common.RequestIdKey, "retail-parity"); c.Next() })
	SetRelayRouter(engine)
	SetVideoRouter(engine)
	SetTaskPluginProtocolRouter(engine)
	engine.GET("/api/pricing", controller.GetCatalogPricing)
	catalog := httptest.NewRecorder()
	engine.ServeHTTP(catalog, httptest.NewRequest(http.MethodGet, "/api/pricing", nil))
	require.Equal(t, http.StatusOK, catalog.Code)
	var quote retailCatalogQuote
	require.NoError(t, common.Unmarshal(catalog.Body.Bytes(), &quote))
	require.Len(t, quote.Models, 1)
	assert.NotContains(t, catalog.Body.String(), "procurement")
	assert.NotContains(t, catalog.Body.String(), "billing_plugin_variants")
	assert.ElementsMatch(t, ratio_setting.ListGroupModelPrices(), quote.Prices, "the public list must only contain the model's rates")
	assert.Empty(t, quote.Ratios)
	engine.GET("/api/user/self/pricing", func(c *gin.Context) {
		c.Set("id", userID)
		controller.GetPricing(c)
	})
	self := httptest.NewRecorder()
	engine.ServeHTTP(self, httptest.NewRequest(http.MethodGet, "/api/user/self/pricing", nil))
	require.Equal(t, http.StatusOK, self.Code)
	var account retailCatalogQuote
	require.NoError(t, common.Unmarshal(self.Body.Bytes(), &account))
	require.Len(t, account.Models, 1)
	return engine, selectedID, account
}

// Exercise the public catalog, the ordinary Images relay and two distinct
// plugin meters with the same customer, API key group and delivered images.
func TestCatalogImageRetailParity(t *testing.T) {
	setupRetailPlugins(t)
	for _, key := range []string{"image-alpha", "image-beta"} {
		_, err := pluginruntime.DefaultRegistry.RegisterFactory(fmt.Sprintf(`
export const meta={apiVersion:1,key:"%[1]s",name:"%[1]s",version:"1.0.0",author:{name:"Test"},models:["gpt-image-1"],fetchMode:"per_task",protocols:["openai_image"],capabilities:["image"],usageSchema:{image_count:{type:"number",unit:"count",description:{en:"Image generation unit price",zh:"图片生成单价"}},quality:{enum:["standard","high"]}}};
export const protocols={openai_image:{decodeRequest(ctx){return {kind:"submit",model:ctx.model,action:"image_generation",requestBody:{n:ctx.body.value.n}};},render(ctx,task){return {data:task.data.data};}}};
export function buildSubmitRequest(ctx){return {url:ctx.baseUrl+"/%[1]s",method:"POST",body:ctx.requestBody};}
export function extractUsage(ctx){
  const facts={image_count:ctx.requestBody.n};
  if (ctx.usagePurpose==="facts" && meta.key==="image-beta") facts.quality="standard";
  return facts;
}
export function parseSubmitResponse(ctx,r){return {taskId:ctx.publicTaskId,taskData:r.body,immediate:{status:"SUCCESS",progress:"100%%"}};}
export function extractUsageOnComplete(task,result,body){return {image_count:body.data.filter(x=>x.b64_json).length};}
export function extractUsageOnSubmit(ctx,body){return {image_count:body.data.filter(x=>x.b64_json).length};}
export function buildQueryRequest(){throw new Error("not pending");}
export function parseTaskResult(){throw new Error("not pending");}
`, key), pluginruntime.Options{})
		require.NoError(t, err)
	}
	const direct = `[{"group":"pool-a","model":"gpt-image-1","unit":"image","price":0.08}]`
	const tiers = `[{"group":"pool-a","model":"gpt-image-1","unit":"image","price":0.08,"tiers":[{"when":{"size":"1024x1024","quality":"high"},"price":0.12},{"when":{"size":"auto","quality":"low"},"price":0}]}]`
	const contract = `{"default":{"pool-a":{"gpt-image-1":{"unit":"image","price":0.15,"tiers":[{"when":{"size":"1024x1024","quality":"high"},"price":0.21}]}}}}`
	const expr = `tier("images", fixed(0.04)) * image_count`
	for _, tc := range []struct {
		name, groups, customers, expression string
		quoted                              float64
		reserve, settled                    int
	}{
		{"default tier", tiers, contract, expr, 0.21, 630, 420},
		{"discounted group tier", tiers, `{}`, expr, 0.06, 180, 120},
		{"free group tier", `[{"group":"pool-a","model":"gpt-image-1","unit":"image","price":0.08,"tiers":[{"when":{"size":"1024x1024","quality":"high"},"price":0}]}]`, `{}`, expr, 0, 0, 0},
		{"group tier fallback", `[{"group":"pool-a","model":"gpt-image-1","unit":"image","price":0.08,"tiers":[{"when":{"size":"auto","quality":"low"},"price":0.12}]}]`, `{}`, expr, 0.04, 120, 80},
		{"discounted model tier before customer base", tiers, `{"default":{"pool-a":{"gpt-image-1":{"unit":"image","price":0.1,"tiers":[{"when":{"size":"auto","quality":"low"},"price":0.15}]}}}}`, expr, 0.06, 180, 120},
		{"model image tier keeps its unit", tiers, `{"default":{"pool-a":{"gpt-image-1":{"unit":"request","price":0.25}}}}`, expr, 0.06, 180, 120},
		{"customer request tier keeps its unit", tiers, `{"default":{"pool-a":{"gpt-image-1":{"unit":"request","tiers":[{"when":{"size":"1024x1024","quality":"high"},"price":0.25}]}}}}`, expr, 0.25, 250, 250},
		{"discounted group", direct, `{}`, expr, 0.04, 120, 80},
		{"group without base", direct, `{}`, "", 0.04, 120, 80},
		{"free override", direct, `{"default":{"pool-a":{"gpt-image-1":{"unit":"image","price":0}}}}`, expr, 0, 0, 0},
		{"base image", `[]`, `{}`, expr, 0.02, 60, 40},
		{"base request", `[]`, `{}`, `tier("request", fixed(0.16))`, 0.08, 80, 80},
		{"legacy image", `[]`, `{}`, "", 0.02, 60, 40},
		{"legacy fractional image", `[]`, `{}`, "", 0.00575, 17, 12},
	} {
		for _, selected := range []string{"openai", "image-alpha", "image-beta"} {
			t.Run(tc.name+"/"+selected, func(t *testing.T) {
				user, token, wait := setupRetailAccount(t, "gpt-image-1", "image")
				require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{}`))
				require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(`{}`))
				if tc.expression == "" && tc.groups == `[]` {
					require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(fmt.Sprintf(`{"gpt-image-1":%g}`, tc.quoted*2)))
				}
				options := map[string]string{
					ratio_setting.GroupGroupModelRatioOptionKey: `{"default":{"pool-a":{"gpt-image-1":0.5}}}`,
				}
				if tc.expression != "" {
					options["billing_setting.billing_mode"] = `{"gpt-image-1":"tiered_expr"}`
					exprs, err := common.Marshal(map[string]string{"gpt-image-1": tc.expression})
					require.NoError(t, err)
					options["billing_setting.billing_expr"] = string(exprs)
				}
				require.NoError(t, config.GlobalConfig.LoadFromDB(options))
				require.NoError(t, ratio_setting.UpdateGroupModelPrices(tc.groups))
				require.NoError(t, ratio_setting.UpdateCustomerModelPrices(tc.customers))
				upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					path := "/" + selected
					if selected == "openai" {
						path = "/v1/images/generations"
					}
					assert.Equal(t, path, r.URL.Path)
					var wallet model.User
					var key model.Token
					assert.NoError(t, model.DB.First(&wallet, user.Id).Error)
					assert.NoError(t, model.DB.First(&key, token.Id).Error)
					assert.Equal(t, 1000-tc.reserve, wallet.Quota)
					assert.Equal(t, 1000-tc.reserve, key.RemainQuota)
					w.Header().Set("Content-Type", gin.MIMEJSON)
					_, _ = w.Write([]byte(`{"created":1,"data":[{"b64_json":"YQ=="},{"b64_json":"Yg=="}]}`))
				}))
				t.Cleanup(upstream.Close)
				engine, selectedID, quote := retailTestRouter(t, upstream, user.Id, "gpt-image-1", selected, "openai", "image-alpha", "image-beta")
				cost := map[string]string{
					"image-alpha": `tier("procurement", u("image_count") * 0.7)`,
					"image-beta":  `tier("procurement", 9)`,
				}[selected]
				if cost != "" {
					require.NoError(t, model.DB.Create(&model.ChannelModelOverride{ChannelId: selectedID, Model: "gpt-image-1", CostUnit: model.CostTaskExpression, CostExpression: cost}).Error)
				}
				if tc.groups != `[]` {
					require.Len(t, quote.Prices, 1)
					price := quote.Prices[0]
					resolved, found := price.ResolveTier(map[string]any{"size": "1024x1024", "quality": "high"})
					require.True(t, found)
					if tc.name == "customer request tier keeps its unit" {
						assert.Equal(t, "request", resolved.Unit)
					} else {
						assert.Equal(t, "image", resolved.Unit)
					}
					if price.CustomerFixed {
						assert.NoError(t, model.ValidateCustomerPriceTiers(ratio_setting.GetCustomerGroupPrices("default"), nil))
					}
					assert.Equal(t, tc.quoted, resolved.Price)
					if tc.groups == tiers && tc.customers == `{}` {
						base, ok := price.ResolveTier(map[string]any{"quality": "medium", "size": "auto"})
						require.True(t, ok)
						assert.Equal(t, 0.04, base.Price)
						free, ok := price.ResolveTier(map[string]any{"quality": "low", "size": "auto"})
						require.True(t, ok)
						assert.Zero(t, free.Price)
						assert.Equal(t, 0.12, *ratio_setting.CaptureGroupModelPrices("gpt-image-1")[token.Group][""].Tiers[0].Price)
					}
				} else {
					assert.Empty(t, quote.Prices)
					assert.Equal(t, 0.5, quote.Ratios[token.Group]["gpt-image-1"])
					delivered := 2
					amount, _, err := billingexpr.RunExprWithRequest(quote.Models[0].BillingExpr, billingexpr.TokenParams{}, billingexpr.RequestInput{ImageCount: &delivered})
					require.NoError(t, err)
					assert.Equal(t, tc.settled, common.QuotaRound(amount/1_000_000*common.QuotaPerUnit*quote.Ratios[token.Group]["gpt-image-1"]))
					if tc.expression != "" {
						assert.Equal(t, tc.expression, quote.Models[0].BillingExpr)
					} else {
						assert.Equal(t, tc.quoted, quote.Models[0].ModelPrice*0.5)
					}
				}
				req := httptest.NewRequest(http.MethodPost, "/v1/images/generations", strings.NewReader(`{"model":"gpt-image-1","prompt":"A tree","size":"1024x1024","quality":"high","n":3}`))
				req.Header.Set("Authorization", "Bearer "+token.Key)
				req.Header.Set("Content-Type", gin.MIMEJSON)
				rec := httptest.NewRecorder()
				engine.ServeHTTP(rec, req)
				wait(t)
				require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
				require.NoError(t, model.DB.First(&user, user.Id).Error)
				require.NoError(t, model.DB.First(&token, token.Id).Error)
				assert.Equal(t, 1000-tc.settled, user.Quota)
				assert.Equal(t, 1000-tc.settled, token.RemainQuota)
				var logs []model.Log
				require.NoError(t, model.LOG_DB.Where("token_id = ? AND type = ?", token.Id, model.LogTypeConsume).Find(&logs).Error)
				require.Len(t, logs, 1)
				assert.Equal(t, tc.settled, logs[0].Quota)
				assert.Equal(t, selectedID, logs[0].ChannelId)
				if selected != "openai" {
					var task model.Task
					require.NoError(t, model.DB.First(&task).Error)
					assert.Equal(t, tc.settled, task.Quota)
					require.NotNil(t, task.PrivateData.GrossProfit)
					assert.Equal(t, cost, task.PrivateData.GrossProfit.Expression)
				}
			})
		}
	}
}

func TestCatalogWanVideoRetailParity(t *testing.T) {
	setupRetailPlugins(t, "alibaba", "moyu-wan3")
	const name = "wan3.0-video"
	const modelTiers = `[{"group":"pool-a","model":"wan3.0-video","unit":"second","price":0.03,"tiers":[{"when":{"resolution":"720P"},"price":0.06},{"when":{"resolution":"1080P"},"price":0.09}]}]`
	const path = "/api/v1/services/aigc/video-generation/video-synthesis"
	const body = `{"model":"wan3.0-video","input":{"prompt":"animate","media":[{"type":"reference_video","url":"https://example.com/reference.mp4"}]},"parameters":{"resolution":"720P","duration":5}}`
	const expr = `u("resolution") == "720P" ? tier("720P", u("seconds") * 0.02) : tier("other", u("seconds") * 0.03)`
	for _, tc := range []struct {
		meter             string
		reserved, charged int
	}{
		{"group", 250, 300},
		{"group tier", 300, 360},
		{"default group override", 200, 240},
		{"default group model tier", 450, 540},
		{"independent group", 300, 360},
		{"specific customer", 200, 240},
		{"specific model", 450, 540},
		{"customer base", 100, 120},
		{"model base", 150, 180},
		{"free customer tier", 0, 0},
		{"legacy resolution", 450, 540},
		{"legacy override", 200, 240},
		{"mixed units", 450, 540},
		{"closed gap", 0, 0},
		{"default duration", 250, 300},
		{"automatic duration", 600, 120},
		{"expression", 200, 240},
		{"request", 120, 120},
		{"legacy ratio", 200, 240},
	} {
		for _, key := range []string{"alibaba", "moyu-wan3"} {
			t.Run(tc.meter+"/"+key, func(t *testing.T) {
				user, token, wait := setupRetailAccount(t, name, "video")
				require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{}`))
				require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(`{"wan3.0-video":0.02}`))
				requestBody := body
				switch tc.meter {
				case "default group override", "default group model tier", "independent group":
					// Hold the Key group, model and configured prices constant. Only
					// members of the default customer group get its 720P rate.
					require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(`{}`))
					require.NoError(t, ratio_setting.UpdateGroupModelPrices(modelTiers))
					require.NoError(t, ratio_setting.UpdateCustomerModelPrices(`{"default":{"pool-a":{"wan3.0-video":{"unit":"second","price":0.02,"tiers":[{"when":{"resolution":"720P"},"price":0.04}]}}}}`))
					if tc.meter == "independent group" {
						user.Group = "independent"
						require.NoError(t, model.DB.Model(&user).Select("Group").Updates(&model.User{Group: user.Group}).Error)
					} else if tc.meter == "default group model tier" {
						requestBody = strings.Replace(body, "720P", "1080P", 1)
					}
				case "specific customer", "specific model", "customer base", "model base", "free customer tier", "legacy resolution", "legacy override", "mixed units", "closed gap":
					user.Group = "企业客户-retail"
					require.NoError(t, model.DB.Model(&user).Select("Group").Updates(&model.User{Group: user.Group}).Error)
					require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(`{}`))
					modelPrices := modelTiers
					customer := `{"unit":"second","price":0.02,"tiers":[{"when":{"resolution":"720P"},"price":0.04}]}`
					switch tc.meter {
					case "specific model", "mixed units", "legacy resolution", "closed gap":
						requestBody = strings.Replace(body, "720P", "1080P", 1)
					case "customer base", "model base":
						requestBody = strings.Replace(body, "720P", "480P", 1)
					}
					switch tc.meter {
					case "model base", "closed gap":
						customer = `{"unit":"second","tiers":[{"when":{"resolution":"720P"},"price":0.04}]}`
						if tc.meter == "closed gap" {
							modelPrices = "[]"
						}
					case "mixed units":
						customer = `{"unit":"request","price":0.02}`
					case "free customer tier":
						customer = `{"unit":"second","price":0.02,"tiers":[{"when":{"resolution":"720p"},"price":0}]}`
					case "legacy resolution", "legacy override":
						modelPrices = `[{"group":"pool-a","model":"wan3.0-video","resolution":"720p","unit":"second","price":0.06},{"group":"pool-a","model":"wan3.0-video","resolution":"1080p","unit":"second","price":0.09}]`
					}
					require.NoError(t, ratio_setting.UpdateGroupModelPrices(modelPrices))
					require.NoError(t, ratio_setting.UpdateCustomerModelPrices(fmt.Sprintf(`{"default":{"pool-a":{"wan3.0-video":{"unit":"second","price":0.11}}},"企业客户-retail":{"pool-a":{"wan3.0-video":%s}}}`, customer)))
				case "group tier":
					require.NoError(t, ratio_setting.UpdateGroupModelPrices(`[{"group":"pool-a","model":"wan3.0-video","unit":"second","price":0.03,"tiers":[{"when":{"resolution":"720P"},"price":0.06}]}]`))
				case "group", "default duration", "automatic duration":
					price := 0.05
					switch tc.meter {
					case "default duration":
						requestBody = strings.Replace(body, `,"duration":5`, "", 1)
					case "automatic duration":
						requestBody = strings.Replace(body, `"duration":5`, `"duration":-1`, 1)
						price = 0.02
					}
					require.NoError(t, ratio_setting.UpdateGroupModelPrices(fmt.Sprintf(`[{"group":"pool-a","model":"wan3.0-video","resolution":"720p","unit":"second","price":%g}]`, price)))
				case "expression":
					data, err := common.Marshal(map[string]string{name: expr})
					require.NoError(t, err)
					require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
						"billing_setting.billing_mode": `{"wan3.0-video":"tiered_expr"}`,
						"billing_setting.billing_expr": string(data),
					}))
				case "request":
					require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{"wan3.0-video":0.06}`))
				}
				upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", gin.MIMEJSON)
					if tc.meter == "closed gap" {
						t.Error("an unpriced resolution reached an upstream")
					}
					switch r.URL.Path {
					case path:
						assert.Equal(t, "alibaba", key)
						_, _ = w.Write([]byte(`{"output":{"task_id":"ali-id","task_status":"PENDING"}}`))
					case "/api/v1/tasks/ali-id":
						_, _ = w.Write([]byte(`{"output":{"task_id":"ali-id","task_status":"SUCCEEDED","video_url":"https://example.com/result.mp4"},"usage":{"input_video_duration":7.5,"output_video_duration":6}}`))
					case "/v1/video/generations":
						assert.Equal(t, "moyu-wan3", key)
						_, _ = w.Write([]byte(`{"task_id":"moyu-id"}`))
					case "/v1/video/generations/moyu-id":
						_, _ = w.Write([]byte(`{"task_id":"moyu-id","status":"SUCCESS","video_url":"https://example.com/result.mp4","usage":{"output_duration":6}}`))
					default:
						t.Errorf("unexpected path %s", r.URL.Path)
						http.NotFound(w, r)
					}
				}))
				t.Cleanup(upstream.Close)
				engine, selectedID, quote := retailTestRouter(t, upstream, user.Id, name, key, "alibaba", "moyu-wan3")
				assert.Equal(t, 2.0, quote.GroupRatios[token.Group])
				switch tc.meter {
				case "default group override", "default group model tier", "independent group",
					"specific customer", "specific model", "customer base", "model base", "free customer tier", "legacy resolution", "legacy override", "mixed units":
					resolution := "720P"
					if strings.Contains(requestBody, "1080P") {
						resolution = "1080P"
					}
					if strings.Contains(requestBody, "480P") {
						resolution = "480P"
					}
					rows := ratio_setting.GroupModelPrices{token.Group: {}}
					for _, price := range quote.Prices {
						rows[token.Group][price.Resolution] = price
					}
					row, found := rows.Resolve(token.Group, strings.ToLower(resolution))
					require.True(t, found)
					rate, priced := row.ResolveTier(map[string]any{"resolution": resolution})
					require.True(t, priced)
					assert.Equal(t, "second", rate.Unit)
					assert.InDelta(t, float64(tc.charged)/6000, rate.Price, 1e-8)
				case "group tier":
					require.Len(t, quote.Prices, 1)
					tier, found := quote.Prices[0].ResolveTier(map[string]any{"resolution": "720p"})
					require.True(t, found)
					assert.Equal(t, 0.06, tier.Price)
					base, found := quote.Prices[0].ResolveTier(map[string]any{"resolution": "1080P"})
					require.True(t, found)
					assert.Equal(t, 0.03, base.Price)
				case "group":
					require.Len(t, quote.Prices, 1)
					assert.Equal(t, 0.05, quote.Prices[0].Price)
					assert.Equal(t, "720p", quote.Prices[0].Resolution)
				case "default duration", "automatic duration":
					require.Len(t, quote.Prices, 1)
					assert.Equal(t, tc.charged, common.QuotaRound(quote.Prices[0].Price*6*common.QuotaPerUnit))
				case "expression":
					assert.Equal(t, expr, quote.Models[0].BillingExpr)
				case "request":
					assert.Equal(t, 0.06, quote.Models[0].ModelPrice)
				case "legacy ratio":
					for tier, unitPrice := range map[string]float64{"480P": 0.01, "720P": 0.02, "1080P": 0.04} {
						cost, _, err := billingexpr.RunExprWithRequest(quote.Models[0].BillingExpr, billingexpr.TokenParams{}, billingexpr.RequestInput{Usage: map[string]any{"resolution": tier, "seconds": 6.0}})
						require.NoError(t, err)
						assert.InDelta(t, unitPrice*6, cost, 1e-10)
						if tier == "720P" {
							assert.Equal(t, tc.charged, common.QuotaRound(cost*common.QuotaPerUnit*quote.GroupRatios[token.Group]))
						}
					}
				}
				req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(requestBody))
				req.Header.Set("Content-Type", gin.MIMEJSON)
				req.Header.Set("Authorization", "Bearer "+token.Key)
				rec := httptest.NewRecorder()
				engine.ServeHTTP(rec, req)
				if tc.meter == "closed gap" {
					require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
					var count int64
					require.NoError(t, model.DB.Model(&model.Task{}).Count(&count).Error)
					assert.Zero(t, count)
					require.NoError(t, model.DB.First(&user, user.Id).Error)
					require.NoError(t, model.DB.First(&token, token.Id).Error)
					assert.Equal(t, 1000, user.Quota)
					assert.Equal(t, 1000, token.RemainQuota)
					return
				}
				require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
				var task model.Task
				require.NoError(t, model.DB.First(&task).Error)
				assert.Equal(t, selectedID, task.ChannelId)
				assert.Equal(t, tc.reserved, task.Quota)
				id := task.GetUpstreamTaskID()
				require.NoError(t, service.UpdateVideoTasks(context.Background(), task.Platform, map[int][]string{selectedID: {id}}, map[string]*model.Task{id: &task}))
				wait(t)
				var final model.Task
				require.NoError(t, model.DB.First(&final, task.ID).Error)
				require.Equal(t, model.TaskStatus(model.TaskStatusSuccess), final.Status)
				assert.Equal(t, tc.charged, final.Quota)
				var logs []model.Log
				require.NoError(t, model.LOG_DB.Where("token_id = ? AND type IN ?", token.Id, []int{model.LogTypeConsume, model.LogTypeRefund}).Order("id").Find(&logs).Error)
				require.NotEmpty(t, logs)
				net := 0
				for _, row := range logs {
					assert.Equal(t, selectedID, row.ChannelId)
					assert.Equal(t, name, row.ModelName)
					if row.Type == model.LogTypeRefund {
						net -= row.Quota
					} else {
						net += row.Quota
					}
				}
				assert.Equal(t, tc.charged, net)
				if tc.meter == "group" {
					var details struct {
						Facts map[string]any `json:"usage_facts"`
					}
					require.NoError(t, common.UnmarshalJsonStr(logs[0].Other, &details))
					assert.Equal(t, 5.0, details.Facts["seconds"], "display only the public reservation duration")
					require.NoError(t, common.UnmarshalJsonStr(logs[len(logs)-1].Other, &details))
					assert.Equal(t, 6.0, details.Facts["seconds"], "the final charge must use delivered seconds")
				}
				assertWan3E2EBalances(t, user.Id, token.Id, 1000-tc.charged, tc.charged, 1)
			})
		}
	}
}

func TestWanDurationAdmissionBeforePricing(t *testing.T) {
	setupRetailPlugins(t, "alibaba", "moyu-wan3")
	const native = "/api/v1/services/aigc/video-generation/video-synthesis"
	const omitted = `{"model":"wan3.0-video","input":{"prompt":"animate"},"parameters":{"resolution":"720P"}}`
	for _, tc := range []struct {
		name, path, body         string
		required                 string
		status, forward, reserve int
	}{
		{"native omitted", native, omitted, "", 200, 5, 100},
		{"channel requires duration", native, omitted, "channel", 400, 0, 0},
		{"model requires duration", native, omitted, "model", 400, 0, 0},
		{"native zero", native, `{"model":"wan3.0-video","input":{"prompt":"animate"},"parameters":{"resolution":"720P","duration":0}}`, "", 400, 0, 0},
		{"OpenAI omitted", "/v1/videos", `{"model":"wan3.0-video","prompt":"animate","resolution":"720P"}`, "", 200, 5, 100},
		{"OpenAI automatic", "/v1/videos", `{"model":"wan3.0-video","prompt":"animate","resolution":"720P","auto_duration":true}`, "", 200, -1, 600},
	} {
		t.Run(tc.name, func(t *testing.T) {
			user, token, wait := setupRetailAccount(t, "wan3.0-video", "video")
			require.NoError(t, ratio_setting.UpdateGroupModelPrices(`[{"group":"pool-a","model":"wan3.0-video","unit":"second","price":0.02}]`))
			var calls atomic.Int32
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				var payload struct {
					Parameters struct {
						Duration int `json:"duration"`
					} `json:"parameters"`
				}
				assert.NoError(t, common.DecodeJson(r.Body, &payload))
				assert.Equal(t, tc.forward, payload.Parameters.Duration)
				w.Header().Set("Content-Type", gin.MIMEJSON)
				_, _ = w.Write([]byte(`{"output":{"task_id":"native-id","task_status":"PENDING"}}`))
			}))
			t.Cleanup(upstream.Close)
			ch := model.Channel{Type: constant.ChannelTypeAli, Name: "wan-duration", Key: "test-key", BaseURL: &upstream.URL, Models: "wan3.0-video", Group: token.Group, Status: common.ChannelStatusEnabled}
			required := &dto.ParameterCapabilityConfig{
				Defaults: map[string]dto.ParameterCapability{"duration": {Required: common.GetPointer(true), ParticipateInSelection: common.GetPointer(true)}},
			}
			switch tc.required {
			case "channel":
				ch.SetOtherSettings(dto.ChannelOtherSettings{ParameterCapabilities: required})
			case "model":
				common.OptionMapRWMutex.Lock()
				saved := common.OptionMap
				common.OptionMap = make(map[string]string)
				common.OptionMapRWMutex.Unlock()
				t.Cleanup(func() {
					common.OptionMapRWMutex.Lock()
					common.OptionMap = saved
					common.OptionMapRWMutex.Unlock()
				})
				require.NoError(t, model.SaveModelRequestPolicy(model.ModelRequestPolicy{Model: ch.Models, ParameterCapabilities: required}))
			}
			require.NoError(t, model.DB.Create(&ch).Error)
			require.NoError(t, ch.AddAbilities(nil))
			model.InitChannelCache()
			model.RefreshPricing()
			engine := gin.New()
			SetVideoRouter(engine)
			SetTaskPluginProtocolRouter(engine)
			req := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.body))
			req.Header.Set("Authorization", "Bearer "+token.Key)
			req.Header.Set("Content-Type", gin.MIMEJSON)
			rec := httptest.NewRecorder()
			engine.ServeHTTP(rec, req)
			wait(t)
			assert.Equal(t, tc.status, rec.Code, rec.Body.String())
			if tc.reserve == 0 {
				assert.Zero(t, calls.Load())
			} else {
				assert.EqualValues(t, 1, calls.Load())
			}
			require.NoError(t, model.DB.First(&user, user.Id).Error)
			require.NoError(t, model.DB.First(&token, token.Id).Error)
			assert.Equal(t, 1000-tc.reserve, user.Quota)
			assert.Equal(t, 1000-tc.reserve, token.RemainQuota)
		})
	}
}

func TestCatalogSeedreamImagePrice(t *testing.T) {
	setupRetailPlugins(t, "doubao")
	const name = "doubao-seedream-5-0-lite-260128"
	user, token, wait := setupRetailAccount(t, name, "image")
	require.NoError(t, ratio_setting.UpdateGroupModelPrices(`[{"group":"pool-a","model":"doubao-seedream-5-0-lite-260128","unit":"image","price":0.08}]`))
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/api/v3/images/generations", r.URL.Path)
		var key model.Token
		assert.NoError(t, model.DB.First(&key, token.Id).Error)
		assert.Equal(t, 680, key.RemainQuota)
		w.Header().Set("Content-Type", gin.MIMEJSON)
		_, _ = w.Write([]byte(`{"data":[{"url":"https://example.com/a.png","size":"1024x1024"},{"url":"https://example.com/b.png","size":"2048x2048"}],"usage":{"generated_images":2}}`))
	}))
	t.Cleanup(upstream.Close)
	engine, _, quote := retailTestRouter(t, upstream, user.Id, name, "doubao", "doubao")
	require.Len(t, quote.Prices, 1)
	assert.Equal(t, 0.08, quote.Prices[0].Price)
	req := httptest.NewRequest(http.MethodPost, "/v1/images/generations", strings.NewReader(`{"model":"doubao-seedream-5-0-lite-260128","prompt":"a tree","size":"2K","sequential_image_generation":"auto","sequential_image_generation_options":{"max_images":4}}`))
	req.Header.Set("Content-Type", gin.MIMEJSON)
	req.Header.Set("Authorization", "Bearer "+token.Key)
	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, req)
	wait(t)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assertWan3E2EBalances(t, user.Id, token.Id, 840, 160, 1)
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
			if tc.mapped {
				require.NoError(t, model.DB.Create(&model.ChannelModelOverride{
					ChannelId: ch.Id, Model: "billing-fixture", CostUnit: model.CostTaskExpression,
					CostExpression: `tier("cost", u("seconds") * 5)`,
				}).Error)
			}
			var retryChannel model.Channel
			if tc.retryChange != "" {
				retryChannel = ch
				retryChannel.Id, retryChannel.Name, retryChannel.Priority = 0, "billing-fixture-retry", common.GetPointer(int64(1))
				require.NoError(t, model.DB.Create(&retryChannel).Error)
				require.NoError(t, retryChannel.AddAbilities(nil))
				if tc.mapped && !tc.monthly {
					require.NoError(t, model.DB.Create(&model.ChannelModelOverride{
						ChannelId: retryChannel.Id, Model: "billing-fixture", CostUnit: model.CostTaskExpression,
						CostExpression: `tier("retry", u("seconds") * 7)`,
					}).Error)
				}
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
				cost := task.PrivateData.GrossProfit
				switch {
				case tc.retryChange == "":
					assert.Equal(t, model.CostTaskExpression, cost.CostUnit)
					assert.Equal(t, `tier("cost", u("seconds") * 5)`, cost.Expression)
				case tc.monthly:
					// An unpriced retry inherits neither the first attempt's cost nor any plugin price.
					assert.Empty(t, cost.CostUnit)
					assert.Empty(t, cost.Expression)
					assert.Equal(t, "discount_unconfigured", cost.Reason)
				default:
					assert.Equal(t, model.CostTaskExpression, cost.CostUnit)
					assert.Equal(t, `tier("retry", u("seconds") * 7)`, cost.Expression)
				}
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
