package controller

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/dynamic_routing_setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRelayChannelCapacitySharesUpstreamLimitsAndSpillsBeforeDispatch(t *testing.T) {
	for _, dynamic := range []bool{false, true} {
		t.Run(fmt.Sprintf("dynamic=%t", dynamic), func(t *testing.T) {
			testRelayChannelCapacitySpillover(t, dynamic)
		})
	}
}

func testRelayChannelCapacitySpillover(t *testing.T, dynamic bool) {
	previous := dynamic_routing_setting.GetSetting()
	configured := previous
	configured.Enabled = dynamic
	require.NoError(t, dynamic_routing_setting.ReplaceAndSync(configured))
	t.Cleanup(func() { require.NoError(t, dynamic_routing_setting.ReplaceAndSync(previous)) })
	db := setupModelListControllerTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.UserSubscription{}, &model.UserChannelRoutingOverride{}, &model.UserGroupChannelRoutingOverride{}, &model.UserRoutingStrategy{}))
	oldCache, oldRetry, oldRatio, oldCount := common.MemoryCacheEnabled, common.RetryTimes, ratio_setting.ModelRatio2JSONString(), constant.CountToken
	server := miniredis.RunT(t)
	oldRedis, oldRDB := common.RedisEnabled, common.RDB
	common.RDB = redis.NewClient(&redis.Options{Addr: server.Addr()})
	common.RedisEnabled = true
	t.Cleanup(func() { require.NoError(t, common.RDB.Close()); common.RDB = oldRDB; common.RedisEnabled = oldRedis })
	common.MemoryCacheEnabled = true
	common.RetryTimes = 0
	constant.CountToken = false
	t.Cleanup(func() {
		common.MemoryCacheEnabled = oldCache
		common.RetryTimes = oldRetry
		constant.CountToken = oldCount
		require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(oldRatio))
	})
	const publicModel = "capacity-http-regression"
	require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(`{"capacity-http-regression":0}`))
	var firstHits, secondHits atomic.Int32
	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		firstHits.Add(1)
		assert.Equal(t, "organization-first", r.Header.Get("OpenAI-Organization"))
		if dynamic {
			w.Header().Set("Content-Type", "text/event-stream")
			_, err := w.Write([]byte("data: {\"id\":\"upstream-stream\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"ok\"}}]}\n\ndata: [DONE]\n\n"))
			assert.NoError(t, err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, err := w.Write([]byte(`{"id":"upstream-1","object":"chat.completion","model":"mapped-model","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`))
		assert.NoError(t, err)
	}))
	defer first.Close()
	second := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		secondHits.Add(1)
		assert.Empty(t, r.Header.Get("OpenAI-Organization"))
		if dynamic {
			w.Header().Set("Content-Type", "text/event-stream")
			_, err := w.Write([]byte("data: {\"id\":\"upstream-stream\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"ok\"}}]}\n\ndata: [DONE]\n\n"))
			assert.NoError(t, err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, err := w.Write([]byte(`{"id":"upstream-2","object":"chat.completion","model":"mapped-model","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`))
		assert.NoError(t, err)
	}))
	defer second.Close()
	var channels []*model.Channel
	for i, url := range []string{first.URL, second.URL} {
		channel := &model.Channel{Id: 8801 + i, Type: constant.ChannelTypeOpenAI, Key: "local-test-key", Status: common.ChannelStatusEnabled, Name: fmt.Sprint(i), Models: publicModel, Group: "default", BaseURL: &url, Priority: common.GetPointer(int64(100 - i)), RPM: common.GetPointer(int64(1)), ModelMapping: common.GetPointer(`{"capacity-http-regression":"mapped-model"}`)}
		channel.TPM = common.GetPointer(int64(100000))
		if i == 0 {
			channel.OpenAIOrganization = common.GetPointer("organization-first")
		}
		require.NoError(t, channel.Insert())
		channels = append(channels, channel)
	}
	for i := range 3 {
		require.NoError(t, db.Create(&model.User{Id: 8801 + i, Username: fmt.Sprintf("capacity-user-%d", i), AffCode: fmt.Sprintf("cp%d", i), Group: "default", Quota: 1000000}).Error)
	}
	model.InitChannelCache()
	affinity := operation_setting.GetChannelAffinitySetting()
	original := *affinity
	t.Cleanup(func() { *affinity = original })
	affinity.Enabled = true
	affinity.Rules = []operation_setting.ChannelAffinityRule{{
		Name: t.Name(), ModelRegex: []string{"^capacity-http-regression$"}, SessionMode: "strict",
		KeySources: []operation_setting.ChannelAffinityKeySource{{Type: "request_header", Key: "X-Session"}},
	}}
	for _, tc := range []struct {
		userOffset int
		strict     bool
	}{{0, false}, {0, true}, {1, false}, {2, false}} {
		i := tc.userOffset
		recorder := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(recorder)
		c.Request = httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(fmt.Sprintf(`{"model":"capacity-http-regression","messages":[{"role":"user","content":"hi"}],"max_tokens":1,"stream":%t}`, dynamic)))
		c.Request.Header.Set("Content-Type", "application/json")
		common.SetContextKey(c, constant.ContextKeyDynamicRoutingEligible, dynamic)
		common.SetContextKey(c, constant.ContextKeyUserId, 8801+i)
		common.SetContextKey(c, constant.ContextKeyUserGroup, "default")
		common.SetContextKey(c, constant.ContextKeyUsingGroup, "default")
		common.SetContextKey(c, constant.ContextKeyTokenGroup, "default")
		common.SetContextKey(c, constant.ContextKeyTokenId, 9901+i)
		if tc.strict {
			// The process-wide affinity cache outlives this subtest's Redis
			// client. Keep bindings local and use Redis for capacity only.
			common.RedisEnabled = false
			c.Request.Header.Set("X-Session", t.Name())
			service.GetPreferredChannelByAffinity(c, publicModel, "default")
			service.RecordChannelAffinity(c, channels[0].Id)
			t.Cleanup(func() {
				common.RedisEnabled = false
				service.ClearCurrentChannelAffinityCache(c)
			})
			selected, _, selectErr := service.SelectChannelForRequest(c, publicModel, &service.RetryParam{
				Ctx: c, TokenGroup: "default", ModelName: publicModel, DynamicRoutingEligible: dynamic,
			})
			common.RedisEnabled = true
			require.Nil(t, selectErr)
			require.NotNil(t, selected)
			require.Equal(t, channels[0].Id, selected.Id)
			require.True(t, service.ShouldSkipRetryAfterChannelAffinityFailure(c))
		}
		require.Nil(t, middleware.SetupContextForSelectedChannel(c, channels[0], publicModel))
		Relay(c, types.RelayFormatOpenAI)
		if tc.strict {
			assert.Equal(t, http.StatusTooManyRequests, recorder.Code, recorder.Body.String())
			assert.NotEmpty(t, recorder.Header().Get("Retry-After"))
			assert.Zero(t, secondHits.Load(), "a bound session must not spill onto the free channel")
			continue
		}
		skipped := make([]int, 0, 2)
		for _, event := range service.RequestPolicy(c).Events() {
			if event.Decision.Action == "skip" {
				assert.Equal(t, "capacity_rpm", event.Decision.Reason)
				assert.Equal(t, "local", event.Decision.Source)
				assert.Equal(t, 8800+event.Attempt, event.ChannelID)
				skipped = append(skipped, event.ChannelID)
			}
		}
		assert.Equal(t, []int{8801, 8802}[:i], skipped)
		assert.Zero(t, common.GetContextKeyInt(c, constant.ContextKeyPromptTokens), "capacity-only estimation must not write billing prompt metadata")
		if i < 2 {
			assert.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
		} else {
			assert.Equal(t, http.StatusTooManyRequests, recorder.Code, recorder.Body.String())
			assert.Contains(t, recorder.Body.String(), "channel_model_capacity_exhausted")
			assert.NotEmpty(t, recorder.Header().Get("Retry-After"))
		}
	}
	assert.Equal(t, int32(1), firstHits.Load())
	assert.Equal(t, int32(1), secondHits.Load())
}

func TestRelayMultiKeyReservesBeforeSendingAndChargesOnlySelectedWallet(t *testing.T) {
	db := setupModelListControllerTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.MultiKeyWallet{}, &model.MultiKeyLease{}, &model.MultiKeyLedgerEntry{}, &model.UserSubscription{}, &model.UserChannelRoutingOverride{}, &model.UserGroupChannelRoutingOverride{}, &model.UserRoutingStrategy{}))
	oldCache, oldRetry, oldRatio, oldLog := common.MemoryCacheEnabled, common.RetryTimes, ratio_setting.ModelRatio2JSONString(), common.LogConsumeEnabled
	t.Cleanup(func() {
		common.MemoryCacheEnabled, common.RetryTimes, common.LogConsumeEnabled = oldCache, oldRetry, oldLog
		require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(oldRatio))
	})
	common.MemoryCacheEnabled, common.RetryTimes, common.LogConsumeEnabled = true, 0, false
	const publicModel = "wallet-http-regression"
	require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(`{"wallet-http-regression":0}`))
	require.NoError(t, db.Create(&model.User{Id: 8831, Username: "wallet-customer", AffCode: "wallet", Group: "default", Quota: 1000000}).Error)
	var managedHits, fallbackHits atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Header.Get("Authorization") {
		case "Bearer funded":
			managedHits.Add(1)
		case "Bearer fallback":
			fallbackHits.Add(1)
		default:
			t.Error("request reached an underfunded key")
		}
		w.Header().Set("Content-Type", "application/json")
		_, err := w.Write([]byte(`{"id":"upstream","object":"chat.completion","model":"wallet-http-regression","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`))
		assert.NoError(t, err)
	}))
	defer upstream.Close()
	channel := &model.Channel{
		Id: 8831, Type: constant.ChannelTypeOpenAI, Key: "underfunded\nfunded", Status: common.ChannelStatusEnabled,
		Name: "wallet", Models: publicModel, Group: "default", BaseURL: &upstream.URL, Priority: common.GetPointer(int64(100)),
		ChannelInfo: model.ChannelInfo{IsMultiKey: true, MultiKeySize: 2, MultiKeyMode: constant.MultiKeyModePolling},
	}
	require.NoError(t, channel.Insert())
	require.NoError(t, db.Create(&model.ChannelModelOverride{ChannelId: channel.Id, Model: publicModel, CostUnit: model.CostPerRequest, CostPrice: common.GetPointer(1.0)}).Error)
	fallback := &model.Channel{Id: 8832, Type: constant.ChannelTypeOpenAI, Key: "fallback", Status: common.ChannelStatusEnabled, Name: "fallback", Models: publicModel, Group: "default", BaseURL: &upstream.URL, Priority: common.GetPointer(int64(50))}
	require.NoError(t, fallback.Insert())
	wallets, err := model.ListMultiKeyWallets(db, channel)
	require.NoError(t, err)
	require.Len(t, wallets, 2)
	for i, amount := range []int64{10_000_000, 800_000_000} {
		require.NoError(t, db.Model(&wallets[i]).Updates(map[string]any{"balance_enabled": true, "balance_nano": amount, "discount_bps": 8000, "max_concurrency": 1}).Error)
	}
	model.InitChannelCache()
	// Simulate the first activation on another node: the in-process channel
	// still has its former flag, even though the database enforces a wallet.
	channel.ChannelInfo.MultiKeyManaged = true
	require.NoError(t, db.Model(channel).Update("channel_info", channel.ChannelInfo).Error)
	engine := gin.New()
	engine.POST("/v1/chat/completions", func(c *gin.Context) {
		common.SetContextKey(c, constant.ContextKeyUserId, 8831)
		common.SetContextKey(c, constant.ContextKeyUserGroup, "default")
		common.SetContextKey(c, constant.ContextKeyUsingGroup, "default")
		common.SetContextKey(c, constant.ContextKeyTokenGroup, "default")
		common.SetContextKey(c, constant.ContextKeyTokenId, 9911)
	}, middleware.Distribute(), func(c *gin.Context) { Relay(c, types.RelayFormatOpenAI) })
	for i := range 2 {
		req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"wallet-http-regression","messages":[{"role":"user","content":"test"}]}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		engine.ServeHTTP(rec, req)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		require.Equal(t, int32(1), managedHits.Load())
		require.Equal(t, int32(i), fallbackHits.Load())
		current, err := model.ListMultiKeyWallets(db, channel)
		require.NoError(t, err)
		assert.Equal(t, int64(10_000_000), current[0].BalanceNano)
		assert.Zero(t, current[1].BalanceNano)
		assert.Equal(t, int64(800_000_000), current[1].UsedNano)
		var count int64
		require.NoError(t, db.Model(&model.MultiKeyLease{}).Count(&count).Error)
		assert.Zero(t, count)
	}
}
