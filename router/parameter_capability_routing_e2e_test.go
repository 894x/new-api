package router

import (
	"bytes"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/setting/config"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestParameterPolicyV2ReleaseE2E(t *testing.T) {
	require.NoError(t, i18n.Init())
	setupRelayRouterTestDB(t)
	require.NoError(t, model.DB.AutoMigrate(&model.Channel{}, &model.ChannelModelOverride{}, &model.Log{}, &model.UserSubscription{}, &model.Option{}))
	require.NoError(t, model.MigrateGrossProfit(model.DB))
	ratio_setting.InitRatioSettings()
	originalCache, originalRetry := common.MemoryCacheEnabled, common.RetryTimes
	common.MemoryCacheEnabled, common.RetryTimes = true, 0
	t.Cleanup(func() { common.MemoryCacheEnabled, common.RetryTimes = originalCache, originalRetry })
	const name = "gpt-4o-mini"
	user := model.User{Username: "release-e2e", Group: "default", Status: common.UserStatusEnabled, Quota: 1_000_000}
	require.NoError(t, model.DB.Create(&user).Error)
	require.NoError(t, model.DB.Create(&model.Token{UserId: user.Id, Key: "parametercapabilitye2ekey", Status: common.TokenStatusEnabled, ExpiredTime: -1, UnlimitedQuota: true}).Error)
	var failFirst atomic.Bool
	var calls [3]atomic.Int32
	var received [3]atomic.Value
	ids := make([]int, len(calls))
	for i := range calls {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			data, _ := io.ReadAll(r.Body)
			received[i].Store(string(data))
			calls[i].Add(1)
			if i == 0 && failFirst.Load() {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = io.WriteString(w, `{"error":{"message":"busy","type":"upstream_error"}}`)
				return
			}
			writeOpenAIChatE2EResponse(w)
		}))
		t.Cleanup(server.Close)
		ch := &model.Channel{Type: constant.ChannelTypeOpenAI, Name: fmt.Sprintf("release-%d", i), Models: name, Group: "default", Key: "local", Status: common.ChannelStatusEnabled, BaseURL: common.GetPointer(server.URL), Priority: common.GetPointer(int64(100 - i*50)), ParamOverride: common.GetPointer(`{"temperature":0.4}`)}
		require.NoError(t, model.DB.Create(ch).Error)
		require.NoError(t, ch.AddAbilities(nil))
		ids[i] = ch.Id
	}
	model.InitChannelCache()
	engine := gin.New()
	SetRelayRouter(engine)
	body := []byte(`{"model":"gpt-4o-mini","temperature":0.7,"messages":[{"role":"user","content":"hi"}]}`)
	before := serveParameterCapabilityE2ERequest(engine, body)
	require.Equal(t, 200, before.Code, before.Body.String())
	require.Equal(t, 0.4, gjson.Get(received[0].Load().(string), "temperature").Float())
	src, err := model.InspectParameterPolicySources(name, user.Id)
	require.NoError(t, err)
	candidate := model.ParameterPolicyRelease{UserID: user.Id, SourceDigest: src.SourceDigest, Model: model.ModelRequestPolicy{
		PolicyVersion: 2, Model: name,
		ParameterCapabilities: &dto.ParameterCapabilityConfig{Defaults: map[string]dto.ParameterCapability{
			"temperature": {Max: new(1.5)}, "tools": {Supported: new(false)},
		}},
		ParamOverride: map[string]any{"temperature": 1.0, "operations": []any{map[string]any{"mode": "append", "path": "messages.0.content", "value": "!"}}},
	}, Channels: map[int]model.ChannelParameterPolicy{
		ids[0]: {PolicyVersion: 2, UpstreamModel: name, ParameterCapabilities: &dto.ParameterCapabilityConfig{Defaults: map[string]dto.ParameterCapability{
			"temperature": {AllowedValues: []string{"1"}, ParticipateInSelection: new(true)},
		}}},
		ids[1]: {PolicyVersion: 2, UpstreamModel: name},
		ids[2]: {PolicyVersion: 2, UpstreamModel: name},
	}}
	active, err := model.PublishParameterPolicy(candidate, "")
	require.NoError(t, err)
	t.Cleanup(func() {
		for current := model.GetParameterPolicyRelease(name, user.Id); current != nil; current = model.GetParameterPolicyRelease(name, user.Id) {
			_, err := model.RollbackParameterPolicy(name, user.Id, current.Revision)
			require.NoError(t, err)
		}
	})
	for _, invalid := range []string{`"temperature":1.8`, `"Temperature":1.8`, `"tools":[]`, `"temperature":0,"temperature":2`, `"max_tokens":4294967295`} {
		response := serveParameterCapabilityE2ERequest(engine, bytes.Replace(body, []byte(`"temperature":0.7`), []byte(invalid), 1))
		require.Equal(t, 400, response.Code, response.Body.String())
	}
	require.Equal(t, int32(1), calls[0].Load())
	require.Zero(t, calls[1].Load())
	for _, cache := range []bool{true, false} {
		common.MemoryCacheEnabled = cache
		response := serveParameterCapabilityE2ERequest(engine, body)
		require.Equal(t, 200, response.Code, response.Body.String())
		last := received[0].Load().(string)
		require.Equal(t, 1.0, gjson.Get(last, "temperature").Float())
		require.Equal(t, "hi!", gjson.Get(last, "messages.0.content").String())
	}
	common.MemoryCacheEnabled = true
	require.Equal(t, int32(3), calls[0].Load())
	require.Zero(t, calls[1].Load())
	// A policy cannot send an incompatible body. A local exclusion does
	// not consume the upstream retry budget (which is zero in this test).
	compatible := candidate.Channels[ids[0]]
	incompatible := compatible
	incompatible.ParamOverride = map[string]any{"temperature": 0.5, "operations": []any{map[string]any{"mode": "delete", "path": "messages.0.content"}}}
	candidate.Channels[ids[0]] = incompatible
	second, err := model.PublishParameterPolicy(candidate, active.Revision)
	require.NoError(t, err)
	response := serveParameterCapabilityE2ERequest(engine, body)
	require.Equal(t, 200, response.Code, response.Body.String())
	assert.Equal(t, int32(3), calls[0].Load())
	require.Equal(t, int32(1), calls[1].Load())
	assert.Equal(t, "hi!", gjson.Get(received[1].Load().(string), "messages.0.content").String())
	previous, err := model.RollbackParameterPolicy(name, user.Id, second.Revision)
	require.NoError(t, err)
	require.Equal(t, active.Revision, previous)
	// After a real 503 the next channel fails its final check locally.
	// Reselect from the same priority cursor, without refilling the retry
	// budget or sending the original request to the first channel again.
	oldCodes := operation_setting.AutomaticRetryStatusCodesToString()
	t.Cleanup(func() { require.NoError(t, operation_setting.AutomaticRetryStatusCodesFromString(oldCodes)) })
	require.NoError(t, operation_setting.AutomaticRetryStatusCodesFromString("503"))
	common.RetryTimes = 1
	candidate.Channels[ids[0]] = compatible
	candidate.Channels[ids[1]] = incompatible
	third, err := model.PublishParameterPolicy(candidate, active.Revision)
	require.NoError(t, err)
	failFirst.Store(true)
	response = serveParameterCapabilityE2ERequest(engine, body)
	require.Equal(t, 200, response.Code, response.Body.String())
	assert.Equal(t, int32(4), calls[0].Load())
	assert.Equal(t, int32(1), calls[1].Load())
	assert.Equal(t, int32(1), calls[2].Load())
	assert.Equal(t, "hi!", gjson.Get(received[2].Load().(string), "messages.0.content").String())
	failFirst.Store(false)
	previous, err = model.RollbackParameterPolicy(name, user.Id, third.Revision)
	require.NoError(t, err)
	require.Equal(t, active.Revision, previous)
	previous, err = model.RollbackParameterPolicy(name, user.Id, active.Revision)
	require.NoError(t, err)
	require.Empty(t, previous)
	response = serveParameterCapabilityE2ERequest(engine, body)
	require.Equal(t, 200, response.Code, response.Body.String())
	assert.Equal(t, 0.4, gjson.Get(received[0].Load().(string), "temperature").Float())

	// A configured rejection remains final even if its custom code would
	// ordinarily classify an upstream response as a channel failure.
	guarded := compatible
	guarded.ParamOverride = map[string]any{"operations": []any{map[string]any{
		"mode": "return_error", "value": map[string]any{"message": "blocked by rule", "code": "channel:blocked", "status_code": 422, "skip_retry": false},
	}}}
	candidate.Channels[ids[0]] = guarded
	candidate.Channels[ids[1]] = compatible
	guardRevision, err := model.PublishParameterPolicy(candidate, "")
	require.NoError(t, err)
	response = serveParameterCapabilityE2ERequest(engine, body)
	require.Equal(t, 422, response.Code, response.Body.String())
	assert.NotContains(t, response.Body.String(), "channel:blocked", "internal channel codes remain private")
	assert.Equal(t, int32(5), calls[0].Load())
	assert.Equal(t, int32(1), calls[1].Load())
	assert.Equal(t, int32(1), calls[2].Load())

	// A retry specifically granted on A must not turn into a grant to
	// dispatch to B when A rejects its own retry before transmission.
	require.NoError(t, model.DB.Create(&[]model.UserGroupChannelRoutingOverride{
		{RoutingGroup: "default", UserChannelRoutingOverride: model.UserChannelRoutingOverride{UserId: user.Id, Model: name, ChannelId: ids[0], Priority: new(int64(100)), RetryTimes: new(1)}},
		{RoutingGroup: "default", UserChannelRoutingOverride: model.UserChannelRoutingOverride{UserId: user.Id, Model: name, ChannelId: ids[1], Priority: new(int64(50))}},
	}).Error)
	retryOnly := compatible
	retryOnly.ParamOverride = map[string]any{"operations": []any{map[string]any{
		"mode": "set", "path": "temperature", "value": 0.5,
		"conditions": []any{map[string]any{"path": "is_retry", "mode": "full", "value": true}},
	}}}
	candidate.Channels[ids[0]] = retryOnly
	_, err = model.PublishParameterPolicy(candidate, guardRevision.Revision)
	require.NoError(t, err)
	failFirst.Store(true)
	common.RetryTimes = 0
	response = serveParameterCapabilityE2ERequest(engine, body)
	assert.Equal(t, 503, response.Code, response.Body.String())
	assert.Equal(t, int32(6), calls[0].Load())
	assert.Equal(t, int32(1), calls[1].Load())
	common.RetryTimes = 1
	response = serveParameterCapabilityE2ERequest(engine, body)
	assert.Equal(t, 200, response.Code, response.Body.String())
	assert.Equal(t, int32(7), calls[0].Load())
	assert.Equal(t, int32(2), calls[1].Load())
}

func TestSharedChatMediaRetriesIsolateChannelsAndSettleOnce(t *testing.T) {
	wait := setupModelSpecialRatioE2E(t)
	require.NoError(t, i18n.Init())
	require.NoError(t, model.MigrateGrossProfit(model.DB))
	require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{"kimi-k3":0.1}`))
	require.NoError(t, operation_setting.AutomaticRetryStatusCodesFromString("503"))
	common.RetryTimes = 1
	const name = "kimi-k3"
	const quota = 1_000_000
	user := model.User{Username: "media-retry", Group: "pool-a", Status: common.UserStatusEnabled, Quota: quota}
	require.NoError(t, model.DB.Create(&user).Error)
	token := model.Token{UserId: user.Id, Key: "parametercapabilitye2ekey", Name: "media", Group: user.Group, Status: common.TokenStatusEnabled, ExpiredTime: -1, RemainQuota: quota}
	require.NoError(t, model.DB.Create(&token).Error)
	var failBoth atomic.Bool
	var attempts [2]atomic.Int32
	var received [2]atomic.Value
	policies := map[int]model.ChannelParameterPolicy{}
	marker := func(label string) map[string]any {
		return map[string]any{"mode": "append", "path": "messages.0.content.0.text", "value": label}
	}
	const from = "messages.*.content.*.image_url"
	for i, letter := range []string{"A", "B"} {
		upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			data, err := io.ReadAll(r.Body)
			assert.NoError(t, err)
			assert.EqualValues(t, len(data), r.ContentLength)
			received[i].Store(string(data))
			attempts[i].Add(1)
			if i == 0 || failBoth.Load() {
				w.Header().Set("Content-Type", gin.MIMEJSON)
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = io.WriteString(w, `{"error":{"message":"busy","type":"upstream_error"}}`)
				return
			}
			writeKimiK3ChatE2EResponse(w, "chat-ok")
		}))
		t.Cleanup(upstream.Close)
		policy := map[string]any{"operations": []any{
			marker(letter),
			map[string]any{"mode": "move", "from": from, "to": from + ".url", "conditions": []any{map[string]any{"path": from, "mode": "prefix", "value": "data:"}}},
		}}
		encoded, err := common.Marshal(policy)
		require.NoError(t, err)
		channel := model.Channel{Name: "media-" + letter, Key: "local", Type: constant.ChannelTypeOpenAI, Status: common.ChannelStatusEnabled, Group: user.Group, Models: name, BaseURL: new(upstream.URL), Priority: new(int64(100 - i*50)), ParamOverride: new(string(encoded))}
		require.NoError(t, model.DB.Create(&channel).Error)
		require.NoError(t, channel.AddAbilities(nil))
		policies[channel.Id] = model.ChannelParameterPolicy{PolicyVersion: 2, UpstreamModel: name, ParamOverride: policy}
	}
	model.InitChannelCache()
	engine := gin.New()
	SetRelayRouter(engine)
	image := "data:image/png;base64," + strings.Repeat("QUJD", 20<<10)
	raw := `{"model":"kimi-k3","stream":false,"temperature":0,"service_tier":"auto","messages":[{"role":"user","content":[{"type":"text","text":"prompt"},{"type":"image_url","image_url":"` + image + `"}]}]}`
	for i, public := range []string{"", "P", "P"} {
		if i == 1 {
			src, err := model.InspectParameterPolicySources(name, user.Id)
			require.NoError(t, err)
			release := model.ParameterPolicyRelease{UserID: user.Id, SourceDigest: src.SourceDigest, Model: model.ModelRequestPolicy{
				PolicyVersion: 2, Model: name, ParamOverride: map[string]any{"operations": []any{marker(public)}},
			}, Channels: policies}
			active, err := model.PublishParameterPolicy(release, "")
			require.NoError(t, err)
			t.Cleanup(func() {
				_, err := model.RollbackParameterPolicy(name, user.Id, active.Revision)
				require.NoError(t, err)
			})
			invalid := strings.Replace(raw, `"temperature":0`, `"temperature":0,"max_tokens":4294967296`, 1)
			rejected := serveParameterCapabilityE2ERequest(engine, []byte(invalid))
			require.Equal(t, http.StatusBadRequest, rejected.Code)
		}
		failBoth.Store(i == 2)
		request := []byte(raw)
		response := serveParameterCapabilityE2ERequest(engine, request)
		want := http.StatusOK
		if i == 2 {
			want = http.StatusServiceUnavailable
		}
		require.Equal(t, want, response.Code, response.Body.String())
		assert.Equal(t, raw, string(request))
		for j, letter := range []string{"A", "B"} {
			require.Equal(t, int32(i+1), attempts[j].Load())
			wire := received[j].Load().(string)
			assert.Equal(t, "prompt"+public+letter, gjson.Get(wire, "messages.0.content.0.text").String())
			assert.Equal(t, image, gjson.Get(wire, "messages.0.content.1.image_url.url").String())
			assert.Equal(t, "0", gjson.Get(wire, "temperature").Raw)
			assert.Equal(t, "false", gjson.Get(wire, "stream").Raw)
			assert.False(t, gjson.Get(wire, "service_tier").Exists())
		}
		wait(t)
		require.NoError(t, model.DB.First(&user, user.Id).Error)
		require.NoError(t, model.DB.First(&token, token.Id).Error)
		var logs []model.Log
		require.NoError(t, model.DB.Where("type = ?", model.LogTypeConsume).Find(&logs).Error)
		successes := min(i+1, 2)
		require.Len(t, logs, successes)
		assert.Equal(t, quota-200*successes, user.Quota)
		assert.Equal(t, quota-200*successes, token.RemainQuota)
		for _, entry := range logs {
			assert.Equal(t, 200, entry.Quota)
		}
	}
}

func TestParameterPolicyV2AutoGroupRepricesNormalizedInput(t *testing.T) {
	require.NoError(t, i18n.Init())
	waitForRefunds := setupModelSpecialRatioE2E(t)
	require.NoError(t, model.DB.AutoMigrate(&model.BillingRefundOperation{}, &model.BillingAdmissionReserveOperation{}))
	require.NoError(t, model.MigrateGrossProfit(model.DB))
	common.RetryTimes = 1
	require.NoError(t, operation_setting.AutomaticRetryStatusCodesFromString("503"))
	const name = "public-policy-e2e"
	require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
		"group_ratio_setting.group_ratio": `{"pool-a":1,"pool-b":1}`,
		"billing_setting.billing_mode":    `{"public-policy-e2e":"tiered_expr"}`,
		"billing_setting.billing_expr":    `{"public-policy-e2e":"param(\"temperature\") == 1 ? tier(\"high\", fixed(0.04)) : tier(\"low\", fixed(0.01))"}`,
	}))
	user := model.User{Username: "policy-cross-group", Group: "pool-a", Status: common.UserStatusEnabled, Quota: 1000}
	require.NoError(t, model.DB.Create(&user).Error)
	token := model.Token{UserId: user.Id, Key: "parametercapabilitye2ekey", Status: common.TokenStatusEnabled, ExpiredTime: -1, Group: "auto", CrossGroupRetry: true, RemainQuota: 1000}
	require.NoError(t, token.SetAutoGroups([]string{"pool-a", "pool-b"}))
	require.NoError(t, model.DB.Create(&token).Error)
	var calls [2]atomic.Int32
	draft := model.ParameterPolicyRelease{UserID: user.Id, Model: model.ModelRequestPolicy{PolicyVersion: 2, Model: name}, Users: map[int][]model.UserRequestPolicy{}, Channels: map[int]model.ChannelParameterPolicy{}}
	for i, group := range []string{"pool-a", "pool-b"} {
		temp := 0.5 + float64(i)*0.5
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls[i].Add(1)
			data, _ := io.ReadAll(r.Body)
			assert.Equal(t, "hi-"+group, gjson.GetBytes(data, "messages.0.content").String())
			assert.Equal(t, temp, gjson.GetBytes(data, "temperature").Float())
			if i == 0 {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(503)
				_, _ = io.WriteString(w, `{"error":{"message":"busy","type":"upstream_error"}}`)
				return
			}
			writeOpenAIChatE2EResponse(w)
		}))
		t.Cleanup(server.Close)
		ch := &model.Channel{Type: constant.ChannelTypeOpenAI, Name: group, Models: name, Group: group, Key: "local", Status: common.ChannelStatusEnabled, BaseURL: common.GetPointer(server.URL)}
		require.NoError(t, model.DB.Create(ch).Error)
		require.NoError(t, ch.AddAbilities(nil))
		draft.Channels[ch.Id] = model.ChannelParameterPolicy{PolicyVersion: 2, UpstreamModel: name}
		draft.Users[user.Id] = append(draft.Users[user.Id], model.UserRequestPolicy{RoutingGroup: group, ModelRequestPolicy: model.ModelRequestPolicy{
			PolicyVersion: 2, Model: name, ParameterCapabilities: &dto.ParameterCapabilityConfig{Defaults: map[string]dto.ParameterCapability{"temperature": {Max: new(float64(i + 1))}}},
			ParamOverride: map[string]any{"temperature": temp, "operations": []any{map[string]any{"mode": "append", "path": "messages.0.content", "value": "-" + group}}},
		}})
	}
	model.InitChannelCache()
	sources, err := model.InspectParameterPolicySources(name, user.Id)
	require.NoError(t, err)
	draft.SourceDigest = sources.SourceDigest
	active, err := model.PublishParameterPolicy(draft, "")
	require.NoError(t, err)
	t.Cleanup(func() {
		_, err := model.RollbackParameterPolicy(name, user.Id, active.Revision)
		require.NoError(t, err)
	})
	engine := gin.New()
	SetRelayRouter(engine)
	body := []byte(`{"model":"public-policy-e2e","temperature":0.7,"messages":[{"role":"user","content":"hi"}]}`)
	response := serveParameterCapabilityE2ERequest(engine, body)
	require.Equal(t, 200, response.Code, response.Body.String())
	require.Positive(t, calls[0].Load())
	require.Equal(t, int32(1), calls[1].Load())
	require.NoError(t, model.DB.First(&user, user.Id).Error)
	assert.Equal(t, 960, user.Quota)
	assert.Equal(t, 40, user.UsedQuota)
	assert.Equal(t, 1, user.RequestCount)
	var reserve []model.BillingAdmissionReserveOperation
	require.NoError(t, model.DB.Order("id ASC").Find(&reserve).Error)
	require.Len(t, reserve, 2)
	assert.Equal(t, reserve[0].SessionID, reserve[1].SessionID)
	assert.Equal(t, 10, reserve[0].TargetQuota)
	assert.Equal(t, 30, reserve[1].DeltaQuota)
	assert.Equal(t, 40, reserve[1].TargetQuota)
	before := calls[0].Load()
	response = serveParameterCapabilityE2ERequest(engine, bytes.Replace(body, []byte("0.7"), []byte("1.8"), 1))
	require.Equal(t, 200, response.Code, response.Body.String())
	assert.Equal(t, before, calls[0].Load())
	assert.Equal(t, int32(2), calls[1].Load())

	// The first group's price is affordable, but the second group's
	// normalized request needs a larger reserve. Deny the second send
	// and restore both balances even if only one of them fell short.
	for _, balance := range []struct {
		name          string
		wallet, token int
	}{
		{"insufficient wallet", 20, 920},
		{"insufficient token", 920, 20},
	} {
		t.Run(balance.name, func(t *testing.T) {
			require.NoError(t, model.DB.Model(&user).Update("quota", balance.wallet).Error)
			require.NoError(t, model.DB.Model(&token).Update("remain_quota", balance.token).Error)
			before := calls[0].Load()
			rec := serveParameterCapabilityE2ERequest(engine, body)
			require.GreaterOrEqual(t, rec.Code, http.StatusBadRequest, rec.Body.String())
			assert.Greater(t, calls[0].Load(), before)
			assert.Equal(t, int32(2), calls[1].Load())
			waitForRefunds(t)
			require.NoError(t, model.DB.First(&user, user.Id).Error)
			require.NoError(t, model.DB.First(&token, token.Id).Error)
			assert.Equal(t, balance.wallet, user.Quota)
			assert.Equal(t, balance.token, token.RemainQuota)
			assert.Equal(t, 80, user.UsedQuota)
			assert.Equal(t, 80, token.UsedQuota)
			assert.Equal(t, 2, user.RequestCount)
		})
	}
}

func TestImageURLParameterCapabilityRoutesToSupportingChannelE2E(t *testing.T) {
	setupRelayRouterTestDB(t)
	require.NoError(t, model.DB.AutoMigrate(
		&model.Channel{},
		&model.ChannelModelOverride{},
		&model.Log{},
		&model.UserSubscription{},
	))
	ratio_setting.InitRatioSettings()
	originalMemoryCacheEnabled := common.MemoryCacheEnabled
	common.MemoryCacheEnabled = true
	t.Cleanup(func() { common.MemoryCacheEnabled = originalMemoryCacheEnabled })

	var unsupportedRequests atomic.Int32
	unsupportedUpstream := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		unsupportedRequests.Add(1)
		writeOpenAIChatE2EResponse(writer)
	}))
	t.Cleanup(unsupportedUpstream.Close)

	var supportedRequests atomic.Int32
	supportedBodies := make(chan string, 1)
	supportedUpstream := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		supportedRequests.Add(1)
		body, _ := io.ReadAll(request.Body)
		supportedBodies <- string(body)
		writeOpenAIChatE2EResponse(writer)
	}))
	t.Cleanup(supportedUpstream.Close)

	user := model.User{Username: "parameter-capability-e2e", Status: common.UserStatusEnabled, Group: "default", Quota: 1_000_000}
	require.NoError(t, model.DB.Create(&user).Error)
	require.NoError(t, model.DB.Create(&model.Token{
		UserId:         user.Id,
		Key:            "parametercapabilitye2ekey",
		Status:         common.TokenStatusEnabled,
		ExpiredTime:    -1,
		UnlimitedQuota: true,
	}).Error)

	disabled := false
	participates := true
	highPriority := int64(100)
	lowPriority := int64(10)
	channels := []*model.Channel{
		{
			Type: constant.ChannelTypeOpenAI, Name: "image-url-unsupported", Key: "test-key",
			Status: common.ChannelStatusEnabled, BaseURL: common.GetPointer(unsupportedUpstream.URL),
			Models: "gpt-4o-mini", Group: "default", Priority: &highPriority,
		},
		{
			Type: constant.ChannelTypeOpenAI, Name: "image-url-supported", Key: "test-key",
			Status: common.ChannelStatusEnabled, BaseURL: common.GetPointer(supportedUpstream.URL),
			Models: "gpt-4o-mini", Group: "default", Priority: &lowPriority,
		},
	}
	channels[0].SetOtherSettings(dto.ChannelOtherSettings{ParameterCapabilities: &dto.ParameterCapabilityConfig{
		Defaults: map[string]dto.ParameterCapability{
			"messages.*.content.*.image_url": {
				Supported:              &disabled,
				ParticipateInSelection: &participates,
			},
		},
	}})
	for _, channel := range channels {
		require.NoError(t, model.DB.Create(channel).Error)
		require.NoError(t, channel.AddAbilities(nil))
	}
	model.InitChannelCache()

	engine := gin.New()
	SetRelayRouter(engine)
	textBody := []byte(`{
		"model":"gpt-4o-mini",
		"messages":[{"role":"user","content":"Hello"}]
	}`)
	textRecorder := serveParameterCapabilityE2ERequest(engine, textBody)
	require.Equal(t, http.StatusOK, textRecorder.Code, textRecorder.Body.String())

	imageBody := []byte(`{
		"model":"gpt-4o-mini",
		"messages":[{"role":"user","content":[
			{"type":"text","text":"What is in this image?"},
			{"type":"image_url","image_url":{"url":"data:image/png;base64,AA=="}}
		]}]
	}`)
	imageRecorder := serveParameterCapabilityE2ERequest(engine, imageBody)

	require.Equal(t, http.StatusOK, imageRecorder.Code, imageRecorder.Body.String())
	assert.Equal(t, int32(1), unsupportedRequests.Load())
	assert.Equal(t, int32(1), supportedRequests.Load())
	assert.Contains(t, <-supportedBodies, `"image_url"`)
}

func TestRequestBodySizeParameterCapabilityRoutesToCompatibleChannelE2E(t *testing.T) {
	setupRelayRouterTestDB(t)
	require.NoError(t, model.DB.AutoMigrate(
		&model.Channel{},
		&model.ChannelModelOverride{},
		&model.Log{},
		&model.UserSubscription{},
	))
	ratio_setting.InitRatioSettings()
	originalMemoryCacheEnabled := common.MemoryCacheEnabled
	common.MemoryCacheEnabled = true
	t.Cleanup(func() { common.MemoryCacheEnabled = originalMemoryCacheEnabled })

	var smallBodyChannelRequests atomic.Int32
	smallBodyUpstream := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		smallBodyChannelRequests.Add(1)
		writeOpenAIChatE2EResponse(writer)
	}))
	t.Cleanup(smallBodyUpstream.Close)

	var largeBodyChannelRequests atomic.Int32
	largeBodyUpstream := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		largeBodyChannelRequests.Add(1)
		writeOpenAIChatE2EResponse(writer)
	}))
	t.Cleanup(largeBodyUpstream.Close)

	user := model.User{Username: "request-body-size-capability-e2e", Status: common.UserStatusEnabled, Group: "default", Quota: 1_000_000}
	require.NoError(t, model.DB.Create(&user).Error)
	require.NoError(t, model.DB.Create(&model.Token{
		UserId:         user.Id,
		Key:            "parametercapabilitye2ekey",
		Status:         common.TokenStatusEnabled,
		ExpiredTime:    -1,
		UnlimitedQuota: true,
	}).Error)

	smallBody := []byte(`{"model":"gpt-4o-mini","messages":[{"role":"user","content":"small"}]}`)
	maxSmallBodyBytes := float64(len(smallBody))
	participates := true
	highPriority := int64(100)
	lowPriority := int64(10)
	channels := []*model.Channel{
		{
			Type: constant.ChannelTypeOpenAI, Name: "small-body-only", Key: "test-key",
			Status: common.ChannelStatusEnabled, BaseURL: common.GetPointer(smallBodyUpstream.URL),
			Models: "gpt-4o-mini", Group: "default", Priority: &highPriority,
		},
		{
			Type: constant.ChannelTypeOpenAI, Name: "large-body-compatible", Key: "test-key",
			Status: common.ChannelStatusEnabled, BaseURL: common.GetPointer(largeBodyUpstream.URL),
			Models: "gpt-4o-mini", Group: "default", Priority: &lowPriority,
		},
	}
	channels[0].SetOtherSettings(dto.ChannelOtherSettings{ParameterCapabilities: &dto.ParameterCapabilityConfig{
		Defaults: map[string]dto.ParameterCapability{
			dto.ParameterCapabilityRequestBodySizeBytes: {
				Max:                    &maxSmallBodyBytes,
				OnViolation:            dto.ParameterCapabilityActionReject,
				ParticipateInSelection: &participates,
			},
		},
	}})
	for _, channel := range channels {
		require.NoError(t, model.DB.Create(channel).Error)
		require.NoError(t, channel.AddAbilities(nil))
	}
	model.InitChannelCache()

	engine := gin.New()
	SetRelayRouter(engine)
	smallRecorder := serveParameterCapabilityE2ERequest(engine, smallBody)
	require.Equal(t, http.StatusOK, smallRecorder.Code, smallRecorder.Body.String())

	largeBody := []byte(`{"model":"gpt-4o-mini","messages":[{"role":"user","content":"` + strings.Repeat("x", 256) + `"}]}`)
	largeRecorder := serveParameterCapabilityE2ERequest(engine, largeBody)
	require.Equal(t, http.StatusOK, largeRecorder.Code, largeRecorder.Body.String())

	assert.Equal(t, int32(1), smallBodyChannelRequests.Load())
	assert.Equal(t, int32(1), largeBodyChannelRequests.Load())
}

func TestKimiK3VideoURLParameterCapabilityRoutesToSupportingChannelE2E(t *testing.T) {
	setupRelayRouterTestDB(t)
	require.NoError(t, model.DB.AutoMigrate(
		&model.Channel{},
		&model.ChannelModelOverride{},
		&model.Log{},
		&model.UserSubscription{},
	))
	ratio_setting.InitRatioSettings()
	previousModelRatios := ratio_setting.ModelRatio2JSONString()
	require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(`{"kimi-k3":1}`))
	t.Cleanup(func() { require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(previousModelRatios)) })
	originalMemoryCacheEnabled := common.MemoryCacheEnabled
	common.MemoryCacheEnabled = true
	t.Cleanup(func() { common.MemoryCacheEnabled = originalMemoryCacheEnabled })

	var textOnlyRequests atomic.Int32
	textOnlyBodies := make(chan string, 1)
	textOnlyUpstream := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		textOnlyRequests.Add(1)
		body, _ := io.ReadAll(request.Body)
		textOnlyBodies <- string(body)
		writeKimiK3ChatE2EResponse(writer, "chatcmpl-text-only-channel")
	}))
	t.Cleanup(textOnlyUpstream.Close)

	var videoRequests atomic.Int32
	videoBodies := make(chan string, 1)
	videoUpstream := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		videoRequests.Add(1)
		body, _ := io.ReadAll(request.Body)
		videoBodies <- string(body)
		writeKimiK3ChatE2EResponse(writer, "chatcmpl-kimi-k3-video-channel")
	}))
	t.Cleanup(videoUpstream.Close)

	user := model.User{Username: "kimi-k3-video-capability-e2e", Status: common.UserStatusEnabled, Group: "default", Quota: 1_000_000}
	require.NoError(t, model.DB.Create(&user).Error)
	require.NoError(t, model.DB.Create(&model.Token{
		UserId:         user.Id,
		Key:            "parametercapabilitye2ekey",
		Status:         common.TokenStatusEnabled,
		ExpiredTime:    -1,
		UnlimitedQuota: true,
	}).Error)

	unsupported := false
	supported := true
	participates := true
	highPriority := int64(100)
	lowPriority := int64(10)
	channels := []*model.Channel{
		{
			Type: constant.ChannelTypeOpenAI, Name: "kimi-k3-text-only", Key: "test-key",
			Status: common.ChannelStatusEnabled, BaseURL: common.GetPointer(textOnlyUpstream.URL),
			Models: "kimi-k3", Group: "default", Priority: &highPriority,
		},
		{
			Type: constant.ChannelTypeOpenAI, Name: "kimi-k3-official-video-compatible", Key: "test-key",
			Status: common.ChannelStatusEnabled, BaseURL: common.GetPointer(videoUpstream.URL),
			Models: "kimi-k3", Group: "default", Priority: &lowPriority,
		},
	}
	channels[0].SetOtherSettings(dto.ChannelOtherSettings{ParameterCapabilities: &dto.ParameterCapabilityConfig{
		Defaults: map[string]dto.ParameterCapability{
			"messages.*.content.*.video_url": {
				Supported:              &unsupported,
				ParticipateInSelection: &participates,
			},
		},
	}})
	channels[1].SetOtherSettings(dto.ChannelOtherSettings{ParameterCapabilities: &dto.ParameterCapabilityConfig{
		Defaults: map[string]dto.ParameterCapability{
			"messages.*.content.*.video_url": {
				Supported:              &supported,
				ParticipateInSelection: &participates,
			},
		},
	}})
	for _, channel := range channels {
		require.NoError(t, model.DB.Create(channel).Error)
		require.NoError(t, channel.AddAbilities(nil))
	}
	model.InitChannelCache()

	engine := gin.New()
	SetRelayRouter(engine)
	gateway := httptest.NewServer(engine)
	t.Cleanup(gateway.Close)

	textResponse := postParameterCapabilityE2ERequest(t, gateway.URL, []byte(`{
		"model":"kimi-k3",
		"messages":[{"role":"user","content":"Hello"}]
	}`))
	require.Equal(t, http.StatusOK, textResponse.StatusCode)
	textResponseBody, err := io.ReadAll(textResponse.Body)
	require.NoError(t, err)
	require.NoError(t, textResponse.Body.Close())
	assert.Contains(t, string(textResponseBody), `"model":"kimi-k3"`)

	videoResponse := postParameterCapabilityE2ERequest(t, gateway.URL, []byte(`{
		"model":"kimi-k3",
		"messages":[{"role":"user","content":[
			{"type":"video_url","video_url":{"url":"ms://file-kimi-k3-video-e2e"}},
			{"type":"text","text":"Summarize this video."}
		]}]
	}`))
	require.Equal(t, http.StatusOK, videoResponse.StatusCode)
	videoResponseBody, err := io.ReadAll(videoResponse.Body)
	require.NoError(t, err)
	require.NoError(t, videoResponse.Body.Close())
	assert.Contains(t, string(videoResponseBody), `"model":"kimi-k3"`)

	assert.Equal(t, int32(1), textOnlyRequests.Load())
	assert.Equal(t, int32(1), videoRequests.Load())
	assert.NotContains(t, <-textOnlyBodies, `"video_url"`)
	videoBody := <-videoBodies
	assert.Contains(t, videoBody, `"type":"video_url"`)
	assert.Contains(t, videoBody, `"url":"ms://file-kimi-k3-video-e2e"`)
}

func TestVideoResolutionParameterCapabilitiesIgnoreRemovedLegacyConfigE2E(t *testing.T) {
	setupRelayRouterTestDB(t)
	require.NoError(t, model.DB.AutoMigrate(
		&model.Channel{},
		&model.ChannelModelOverride{},
		&model.Log{},
		&model.Task{},
		&model.UserSubscription{},
	))
	ratio_setting.InitRatioSettings()
	originalMemoryCacheEnabled := common.MemoryCacheEnabled
	common.MemoryCacheEnabled = true
	t.Cleanup(func() { common.MemoryCacheEnabled = originalMemoryCacheEnabled })

	var highPriorityRequests atomic.Int32
	highPriorityUpstream := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		highPriorityRequests.Add(1)
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"id":"task-high-priority"}`))
	}))
	t.Cleanup(highPriorityUpstream.Close)

	var compatibleRequests atomic.Int32
	compatibleBodies := make(chan string, 3)
	compatibleUpstream := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		compatibleRequests.Add(1)
		body, _ := io.ReadAll(request.Body)
		compatibleBodies <- string(body)
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"id":"task-parameter-compatible"}`))
	}))
	t.Cleanup(compatibleUpstream.Close)

	user := model.User{Username: "video-resolution-parameter-e2e", Status: common.UserStatusEnabled, Group: "default", Quota: 10_000_000}
	require.NoError(t, model.DB.Create(&user).Error)
	require.NoError(t, model.DB.Create(&model.Token{
		UserId:         user.Id,
		Key:            "videoresolutionparametere2ekey",
		Status:         common.TokenStatusEnabled,
		ExpiredTime:    -1,
		UnlimitedQuota: true,
	}).Error)

	highPriority := int64(100)
	lowPriority := int64(10)
	channels := []*model.Channel{
		{
			Type: constant.ChannelTypeDoubaoVideo, Name: "legacy-says-1080-parameter-says-720", Key: "test-key",
			Status: common.ChannelStatusEnabled, BaseURL: common.GetPointer(highPriorityUpstream.URL),
			Models: "doubao-seedance-2-0-260128", Group: "default", Priority: &highPriority,
			OtherSettings: `{
				"video_capabilities":{"models":{"doubao-seedance-2-0-260128":{"resolutions":["1080p"]}}},
				"parameter_capabilities":{"defaults":{
					"size":{"allowed_values":["1280x720"],"participate_in_selection":true},
					"resolution":{"allowed_values":["720p"],"participate_in_selection":true},
					"metadata.resolution":{"allowed_values":["720p"],"participate_in_selection":true}
				}}
			}`,
		},
		{
			Type: constant.ChannelTypeDoubaoVideo, Name: "legacy-says-720-parameter-says-1080", Key: "test-key",
			Status: common.ChannelStatusEnabled, BaseURL: common.GetPointer(compatibleUpstream.URL),
			Models: "doubao-seedance-2-0-260128", Group: "default", Priority: &lowPriority,
			OtherSettings: `{
				"video_capabilities":{"models":{"doubao-seedance-2-0-260128":{"resolutions":["720p"]}}},
				"parameter_capabilities":{"defaults":{
					"size":{"allowed_values":["1920x1080"],"participate_in_selection":true},
					"resolution":{"allowed_values":["1080p"],"participate_in_selection":true},
					"metadata.resolution":{"allowed_values":["1080p"],"participate_in_selection":true}
				}}
			}`,
		},
	}
	for _, channel := range channels {
		require.NoError(t, model.DB.Create(channel).Error)
		require.NoError(t, channel.AddAbilities(nil))
	}
	model.InitChannelCache()

	engine := gin.New()
	SetVideoRouter(engine)
	gateway := httptest.NewServer(engine)
	t.Cleanup(gateway.Close)

	requests := []string{
		`{"model":"doubao-seedance-2-0-260128","prompt":"size path","size":"1920x1080","duration":4}`,
		`{"model":"doubao-seedance-2-0-260128","prompt":"resolution path","resolution":"1080p","duration":4}`,
		`{"model":"doubao-seedance-2-0-260128","prompt":"metadata path","metadata":{"resolution":"1080p"},"duration":4}`,
	}
	for _, body := range requests {
		request, err := http.NewRequest(http.MethodPost, gateway.URL+"/v1/video/generations", bytes.NewBufferString(body))
		require.NoError(t, err)
		request.Header.Set("Authorization", "Bearer videoresolutionparametere2ekey")
		request.Header.Set("Content-Type", "application/json")
		response, err := http.DefaultClient.Do(request)
		require.NoError(t, err)
		responseBody, err := io.ReadAll(response.Body)
		require.NoError(t, err)
		require.NoError(t, response.Body.Close())
		require.Equal(t, http.StatusOK, response.StatusCode, string(responseBody))
	}

	assert.Zero(t, highPriorityRequests.Load())
	assert.Equal(t, int32(3), compatibleRequests.Load())
	for range requests {
		var payload map[string]any
		require.NoError(t, common.UnmarshalJsonStr(<-compatibleBodies, &payload))
		assert.Equal(t, "1080p", payload["resolution"])
		assert.Equal(t, "doubao-seedance-2-0-260128", payload["model"])
	}
}

// Rate windows are process-local and outlive a disposable test database.
var videoRouteTestChannelID atomic.Int32

func TestVideoResolutionPoolSelectsBeforeTaskDispatch(t *testing.T) {
	require.NoError(t, i18n.Init())
	setupRelayRouterTestDB(t)
	require.NoError(t, model.DB.AutoMigrate(&model.Channel{}, &model.ChannelModelOverride{}, &model.Log{}, &model.Task{}, &model.UserSubscription{}, &model.Option{}))
	ratio_setting.InitRatioSettings()
	originalCache := common.MemoryCacheEnabled
	common.MemoryCacheEnabled = true
	t.Cleanup(func() { common.MemoryCacheEnabled = originalCache })
	require.NoError(t, model.MigrateGrossProfit(model.DB))
	user := model.User{Username: "resolution-route", Group: "default", Status: common.UserStatusEnabled, Quota: 100_000_000}
	require.NoError(t, model.DB.Create(&user).Error)
	require.NoError(t, model.DB.Create(&model.Token{UserId: user.Id, Key: "resolutionrouteonly", Status: common.TokenStatusEnabled, ExpiredTime: -1, UnlimitedQuota: true}).Error)
	name := "doubao-seedance-2-0-260128"
	var calls [2]atomic.Int32
	ids := make([]int, 2)
	for i := range 2 {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls[i].Add(1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"id":"upstream-task"}`)
		}))
		t.Cleanup(server.Close)
		ch := &model.Channel{Type: constant.ChannelTypeDoubaoVideo, Name: fmt.Sprintf("route-%d", i), Models: name, Group: "default", Key: "secret", Status: common.ChannelStatusEnabled, BaseURL: common.GetPointer(server.URL), Priority: common.GetPointer(int64(100 - i*50))}
		if i == 1 {
			ch.RPM = common.GetPointer(int64(7))
		}
		ch.Id = 7400 + int(videoRouteTestChannelID.Add(1))
		require.NoError(t, model.DB.Create(ch).Error)
		require.NoError(t, ch.AddAbilities(nil))
		ids[i] = ch.Id
	}
	model.InitChannelCache()
	scope := model.VideoPoolScope{RoutingGroup: "default", Model: name}
	rows := []model.VideoRoutingPool{
		{VideoPoolScope: scope, Resolution: "1080p", Mode: "priority", WindowMinutes: 30, MinSamples: 1, Channels: []model.ModelRoutingPoolChannel{{ChannelID: ids[1], Enabled: true}}},
		{VideoPoolScope: scope, Resolution: "480p", Mode: "priority", WindowMinutes: 30, MinSamples: 1, Channels: []model.ModelRoutingPoolChannel{}},
		{VideoPoolScope: scope, Resolution: "4k", Mode: "smart", WindowMinutes: 30, MinSamples: 1, TargetSecondsPerSecond: 10, Channels: []model.ModelRoutingPoolChannel{{ChannelID: ids[0], Enabled: true, Priority: 100}, {ChannelID: ids[1], Enabled: true, Priority: 10}}},
	}
	require.NoError(t, model.SaveVideoRoutingPools(rows))
	// The lower-priority provider took longer per job but was faster per
	// output second. Prove that real HTTP dispatch uses the normalized time.
	now := time.Now().UnixMilli()
	history := []model.VideoRouteAttempt{
		{PoolKey: scope.MetricKey("4k"), ChannelID: ids[0], StartedMS: now - 37000, FinishedMS: now - 1000, Success: true, OutputSeconds: 4},
		{PoolKey: scope.MetricKey("4k"), ChannelID: ids[1], StartedMS: now - 49000, FinishedMS: now - 1000, Success: true, OutputSeconds: 8},
	}
	require.NoError(t, model.DB.Create(&history).Error)
	engine := gin.New()
	SetVideoRouter(engine)
	SetTaskPluginProtocolRouter(engine)
	engine.NoRoute(SetPluginRouter(engine))
	for _, tc := range []struct {
		path, body string
		form       bool
		want       int
		status     int
	}{
		{"/v1/video/generations", `{"prompt":"6s per second beats 9s","resolution":"4k","duration":4}`, false, 1, 200},
		{"/v1/video/generations", `{"prompt":"one","size":"1080x1920","duration":4}`, false, 1, 200},
		{"/v1/videos", `{"prompt":"two","metadata":{"resolution":"1080p"},"seconds":4}`, false, 1, 200},
		{"/v1/videos", `{"prompt":"three","size":"1920x1080","seconds":"4"}`, true, 1, 200},
		{"/api/v3/contents/generations/tasks", `{"content":[{"type":"text","text":"native"}],"resolution":"1080p","duration":4}`, false, 1, 200},
		{"/doubao/api/v3/contents/generations/tasks", `{"content":[{"type":"text","text":"native"}],"resolution":"1080p","duration":4}`, false, 1, 200},
		{"/v1/responses", `{"input":"submit video","background":true,"resolution":"1080p","duration":4}`, false, 1, 200},
		{"/v1/responses", `{"input":"deny video","background":true,"resolution":"480p","duration":4}`, false, -1, 503},
		{"/v1/video/generations", `{"prompt":"lower","resolution":"720p","duration":4}`, false, 0, 200},
		{"/v1/video/generations", `{"prompt":"shared rate limit spills to 4k backup","resolution":"4k","duration":4}`, false, 0, 200},
		{"/v1/video/generations", `{"prompt":"exhausted","resolution":"1080p","duration":4}`, false, -1, 429},
		{"/v1/video/generations", `{"prompt":"deny","resolution":"480p","duration":4}`, false, -1, 503},
		{"/v1/videos", `{"prompt":"conflict","resolution":"720p","metadata":{"resolution":"1080p"}}`, false, -1, 400},
	} {
		var fields map[string]any
		require.NoError(t, common.UnmarshalJsonStr(tc.body, &fields))
		fields["model"] = name
		data, err := common.Marshal(fields)
		require.NoError(t, err)
		ct := "application/json"
		if tc.form {
			var buf bytes.Buffer
			writer := multipart.NewWriter(&buf)
			for k, v := range fields {
				require.NoError(t, writer.WriteField(k, fmt.Sprint(v)))
			}
			require.NoError(t, writer.Close())
			ct, data = writer.FormDataContentType(), buf.Bytes()
		}
		before := [2]int32{calls[0].Load(), calls[1].Load()}
		req := httptest.NewRequest(http.MethodPost, tc.path, bytes.NewReader(data))
		req.Header.Set("Content-Type", ct)
		req.Header.Set("Authorization", "Bearer resolutionrouteonly")
		rec := httptest.NewRecorder()
		engine.ServeHTTP(rec, req)
		require.Equal(t, tc.status, rec.Code, "%s %s %s", tc.path, tc.body, rec.Body.String())
		if tc.want >= 0 {
			before[tc.want]++
		}
		assert.Equal(t, before, [2]int32{calls[0].Load(), calls[1].Load()}, tc.body)
	}
	var tasks []model.Task
	require.NoError(t, model.DB.Order("id").Find(&tasks).Error)
	require.Len(t, tasks, 9)
	var observations int64
	require.NoError(t, model.DB.Model(&model.VideoRouteAttempt{}).Count(&observations).Error)
	assert.EqualValues(t, len(history)+len(tasks), observations, "rate denials must release their slots and not create a failure sample")
	for i, task := range tasks {
		snapshot := task.PrivateData.VideoRouting
		require.NotNil(t, snapshot)
		assert.Positive(t, snapshot.AttemptID)
		assert.Equal(t, i == 7, snapshot.Inherited)
		switch i {
		case 7:
			assert.Equal(t, "720p", snapshot.Resolution)
		case 0, 8:
			assert.Equal(t, "4k", snapshot.Resolution)
			assert.Equal(t, "smart", snapshot.Mode)
			assert.Equal(t, "measured", snapshot.Reason)
			assert.Equal(t, 1, snapshot.Samples)
			assert.Equal(t, 10.0, snapshot.TargetSecondsPerSecond)
			assert.Equal(t, map[int]float64{ids[0]: 9, ids[1]: 6}[task.ChannelId], snapshot.SecondsPerSecond)
			assert.Equal(t, snapshot.SecondsPerSecond, snapshot.Score)
		default:
			assert.Equal(t, "1080p", snapshot.Resolution)
		}
	}
}

func serveParameterCapabilityE2ERequest(engine *gin.Engine, body []byte) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(body))
	request.Header.Set("Authorization", "Bearer parametercapabilitye2ekey")
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, request)
	return recorder
}

func postParameterCapabilityE2ERequest(t *testing.T, gatewayURL string, body []byte) *http.Response {
	t.Helper()
	request, err := http.NewRequest(http.MethodPost, gatewayURL+"/v1/chat/completions", bytes.NewReader(body))
	require.NoError(t, err)
	request.Header.Set("Authorization", "Bearer parametercapabilitye2ekey")
	request.Header.Set("Content-Type", "application/json")
	response, err := http.DefaultClient.Do(request)
	require.NoError(t, err)
	return response
}

func writeOpenAIChatE2EResponse(writer http.ResponseWriter) {
	writer.Header().Set("Content-Type", "application/json")
	_, _ = writer.Write([]byte(`{
		"id":"chatcmpl-parameter-capability-e2e",
		"object":"chat.completion",
		"created":1,
		"model":"gpt-4o-mini",
		"choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],
		"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}
	}`))
}

func writeKimiK3ChatE2EResponse(writer http.ResponseWriter, id string) {
	writer.Header().Set("Content-Type", "application/json")
	_, _ = writer.Write([]byte(`{
		"id":"` + id + `",
		"object":"chat.completion",
		"created":1,
		"model":"kimi-k3",
		"choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],
		"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}
	}`))
}
