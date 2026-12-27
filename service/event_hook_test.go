package service

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/go-redis/redis/v8"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestEventHookOutbox(t *testing.T) {
	oldDB, oldLog := model.DB, model.LOG_DB
	oldError := model.ErrorLogWritten
	oldSubs := errorHooks.Load()
	oldMain, oldLogs := common.MainDatabaseType(), common.LogDatabaseType()
	oldQuota, oldRedis := common.QuotaPerUnit, common.RedisEnabled
	t.Cleanup(func() {
		model.DB, model.LOG_DB = oldDB, oldLog
		model.ErrorLogWritten = oldError
		errorHooks.Store(oldSubs)
		common.SetDatabaseTypes(oldMain, oldLogs)
		common.QuotaPerUnit, common.RedisEnabled = oldQuota, oldRedis
	})
	common.QuotaPerUnit, common.RedisEnabled = 100, false
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	logs, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	for _, conn := range []*gorm.DB{db, logs} {
		raw, err := conn.DB()
		require.NoError(t, err)
		raw.SetMaxOpenConns(1)
		t.Cleanup(func() { assert.NoError(t, raw.Close()) })
	}
	model.DB, model.LOG_DB = db, logs
	common.SetDatabaseTypes(common.DatabaseType(db.Dialector.Name()), common.DatabaseTypeSQLite)
	require.NoError(t, db.AutoMigrate(&model.TopUp{}, &model.User{}))
	require.NoError(t, logs.AutoMigrate(&model.Log{}))
	require.NoError(t, db.Create(&model.User{Id: 1, Username: "hookuser", Quota: 10, Status: common.UserStatusEnabled}).Error)
	for _, provider := range []string{"epay", "wechatpay", "stripe", "creem", "waffo", "waffo_pancake"} {
		order := model.TopUp{UserId: 1, TradeNo: provider, PaymentProvider: provider, Status: common.TopUpStatusPending, Amount: 2, Money: 2, MoneyCents: 200, CreditedQuota: 33}
		require.NoError(t, db.Create(&order).Error)
		switch provider {
		case "epay":
			_, err = model.RechargeEpay(provider, "alipay", "")
			require.NoError(t, err)
			done, err := model.RechargeEpay(provider, "alipay", "")
			require.NoError(t, err)
			require.True(t, done)
		case "wechatpay":
			_, err = model.RechargeWechatPay(provider, 200, "tx", "")
		case "stripe":
			err = model.RechargeStripeWithReceipt(provider, "customer", "", model.TopUpReceipt{AmountMinor: 153, Currency: "usd"})
		case "creem":
			err = model.RechargeCreem(provider, "", "", "")
		case "waffo":
			err = model.RechargeWaffo(provider, "")
		case "waffo_pancake":
			err = model.RechargeWaffoPancake(provider)
		}
		require.NoError(t, err)
	}
	var wallet model.User
	require.NoError(t, db.First(&wallet, 1).Error)
	assert.Equal(t, 678, wallet.Quota)
	// All six payments have settled while every Hook table was missing.
	require.Error(t, model.DispatchTopUpHooks(t.Context()))
	require.NoError(t, db.AutoMigrate(&model.HookEndpoint{}, &model.HookEvent{}, &model.HookDelivery{}))
	require.NoError(t, db.Create(&[]model.HookEndpoint{
		{ID: "both", Revision: 1, Enabled: true, TopUps: true, Errors: true, Filters: `{"channels":[9],"models":["m"],"status_codes":[429]}`},
		{ID: "pay", Revision: 1, Enabled: true, TopUps: true, Filters: `{"providers":["wechatpay"]}`},
		{ID: "new", Enabled: true, TopUps: true, TopUpSince: time.Now().UnixNano() + 1, Filters: "{}"},
		{ID: "off", Revision: 1, TopUps: true, Errors: true, Filters: "{}"},
	}).Error)

	// Two dispatchers can see the same settled orders, but only one claims each marker.
	if db.Dialector.Name() != "sqlite" {
		raw, err := db.DB()
		require.NoError(t, err)
		raw.SetMaxOpenConns(2)
	}
	var scans sync.WaitGroup
	var scanErr [2]error
	for i := range scanErr {
		scans.Go(func() { scanErr[i] = model.DispatchTopUpHooks(t.Context()) })
	}
	scans.Wait()
	for _, err := range scanErr {
		require.NoError(t, err)
	}
	require.NoError(t, model.DispatchTopUpHooks(t.Context()))
	var events []model.HookEvent
	require.NoError(t, db.Find(&events).Error)
	require.Len(t, events, 6)
	for _, e := range events {
		assert.Equal(t, model.HookTopUp, e.Type)
		assert.NotContains(t, e.Payload, "customer")
		var body struct {
			Data struct {
				Provider string `json:"payment_provider"`
			} `json:"data"`
		}
		require.NoError(t, common.UnmarshalJsonStr(e.Payload, &body))
		if body.Data.Provider == "stripe" {
			assert.Contains(t, e.Payload, `"paid_amount_minor":153`)
			assert.Contains(t, e.Payload, `"currency":"USD"`)
		}
		if body.Data.Provider == "wechatpay" {
			assert.Contains(t, e.Payload, `"paid_amount_minor":200`)
			assert.Contains(t, e.Payload, `"credited_quota":33`)
		}
	}
	order := model.TopUp{UserId: 1, TradeNo: "rollback", PaymentProvider: "epay", Status: common.TopUpStatusPending, CreditedQuota: 53}
	require.NoError(t, db.Create(&order).Error)
	require.NoError(t, model.ManualCompleteTopUp("rollback", ""))
	require.Zero(t, model.GetTopUpByTradeNo("rollback").HookPendingAt)
	require.NoError(t, model.DispatchTopUpHooks(t.Context()))
	now := common.GetTimestamp()
	jobs, err := model.DueHooks(model.HookTopUp, now)
	require.NoError(t, err)
	require.Len(t, jobs, 7)
	var job model.HookDelivery
	for _, candidate := range jobs {
		if candidate.EndpointID == "both" {
			job = candidate
			break
		}
	}
	require.NotZero(t, job.ID)
	_, _, claimed, err := model.ClaimHook(&job, now)
	require.NoError(t, err)
	require.True(t, claimed)
	stale := job
	_, _, claimed, err = model.ClaimHook(&job, now+1)
	require.NoError(t, err)
	require.False(t, claimed)
	_, _, claimed, err = model.ClaimHook(&job, now+31)
	require.NoError(t, err)
	require.True(t, claimed)
	require.NoError(t, model.FinishHook(stale, "delivered", 0, 200, "", 4))
	require.NoError(t, model.FinishHook(job, "failed", 0, 403, "http", 10))
	require.NoError(t, model.ReplayHook(job.ID, 42))
	require.Error(t, model.ReplayHook(job.ID, 42))
	require.NoError(t, db.First(&job, job.ID).Error)
	assert.Equal(t, stale.EventID, job.EventID)
	assert.Equal(t, 42, job.ReplayedBy)
	assert.Equal(t, "pending", job.Status)
	// A disabled endpoint retains pending jobs. An incompatible revision cancels them.
	require.NoError(t, db.Model(&model.HookEndpoint{}).Where("id = ?", "both").Update("enabled", false).Error)
	due, err := model.DueHooks(model.HookTopUp, now+60)
	require.NoError(t, err)
	require.Len(t, due, 1)
	require.Equal(t, "pay", due[0].EndpointID)
	require.NoError(t, db.Model(&model.HookEndpoint{}).Where("id = ?", "pay").Update("revision", 2).Error)
	_, _, claimed, err = model.ClaimHook(&due[0], now+60)
	require.NoError(t, err)
	assert.False(t, claimed)
	require.NoError(t, model.CleanHookHistory(now+3600))
	var remaining int64
	require.NoError(t, db.Model(&model.HookDelivery{}).Count(&remaining).Error)
	assert.EqualValues(t, 6, remaining)
	require.NoError(t, db.Model(&model.HookEndpoint{}).Where("id = ?", "both").Update("enabled", true).Error)
	ctx, cancel := context.WithCancel(t.Context())
	require.NoError(t, deliverHook(ctx, job, func(_ context.Context, _ model.HookEndpoint, event model.HookEvent) (int, string) {
		require.Equal(t, job.EventID, event.ID)
		cancel()
		return 204, ""
	}))
	require.NoError(t, db.First(&job, job.ID).Error)
	require.Equal(t, "delivered", job.Status)
	after, err := model.DueHooks(model.HookTopUp, now+120)
	require.NoError(t, err)
	for _, entry := range after {
		require.NotEqual(t, job.ID, entry.ID)
	}
	require.NoError(t, refreshErrorHooks())
	queue := &errorQueue{ready: make(chan errorDelivery, 3), slots: make(chan struct{}, 3)}
	model.ErrorLogWritten = queue.enqueue
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Set(common.RequestIdKey, "same")
	other := model.NewLogOther()
	other.SetPublic("status_code", 429)
	other.SetAdmin("failure_stage", "relay_attempt")
	other.SetAdmin("private", "hidden")
	for _, channel := range []int{9, 9, 7} {
		require.NoError(t, model.RecordErrorLog(c, 1, channel, "m", "secret", "sensitive", 1, 0, false, "", other))
	}
	model.RecordTaskBillingLog(model.RecordTaskBillingLogParams{UserId: 1, RequestID: "same", ModelName: "m", ChannelId: 9, LogType: model.LogTypeError, Failure: "sensitive", Other: other})
	require.Len(t, queue.ready, 3)
	// Full admission queue drops only the notification, never the original error log.
	require.NoError(t, model.RecordErrorLog(c, 1, 9, "m", "secret", "sensitive", 1, 0, false, "", other))
	assert.EqualValues(t, 1, queue.dropped.Load())
	var count int64
	require.NoError(t, logs.Model(&model.Log{}).Where("type = ?", model.LogTypeError).Count(&count).Error)
	require.EqualValues(t, 5, count)
	require.NoError(t, db.Model(&model.HookEvent{}).Where("type = ?", model.HookRequestError).Count(&count).Error)
	require.Zero(t, count)
	require.NoError(t, db.Model(&model.HookDelivery{}).Where("type = ?", model.HookRequestError).Count(&count).Error)
	require.Zero(t, count)
	events = nil
	ctx, timeout := context.WithTimeout(t.Context(), 3*time.Second)
	defer timeout()
	queue.run(ctx, func(_ context.Context, ep model.HookEndpoint, event model.HookEvent) (int, string) {
		assert.Equal(t, "both", ep.ID)
		events = append(events, event)
		if len(events) == 3 {
			timeout()
		}
		return 204, ""
	})
	require.Len(t, events, 3)
	assert.NotEqual(t, events[0].ID, events[1].ID)
	for _, e := range events {
		assert.Contains(t, e.Payload, `"request_id":"same"`)
		assert.Contains(t, e.Payload, `"failure_stage":"relay_attempt"`)
		assert.NotContains(t, e.Payload, "hidden")
		assert.NotContains(t, e.Payload, "sensitive")
		assert.NotContains(t, e.Payload, "secret")
	}
}

func TestEventHookCredentialsAndSignature(t *testing.T) {
	t.Setenv("CRYPTO_SECRET", "12345678901234567890123456789012")
	ep := model.HookEndpoint{ID: "a"}
	secret, err := SealHookCredentials(&ep, HookCredentials{URL: "https://example.com/private"}, true)
	require.NoError(t, err)
	assert.NotContains(t, ep.Credentials, "private")
	key, err := base64.StdEncoding.DecodeString(secret[len("whsec_"):])
	require.NoError(t, err)
	credentials, err := OpenHookCredentials(ep)
	require.NoError(t, err)
	event := model.HookEvent{ID: "evt_1", Payload: `{"a":1}`}
	req, err := signedHookRequest(t.Context(), credentials, event, 1700000000)
	require.NoError(t, err)
	raw, err := io.ReadAll(req.Body)
	require.NoError(t, err)
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte("evt_1.1700000000." + string(raw)))
	assert.Equal(t, "v1,"+base64.StdEncoding.EncodeToString(mac.Sum(nil)), req.Header.Get("webhook-signature"))
	assert.Empty(t, req.Header.Get("Authorization"))
	ep.ID = "b"
	_, err = OpenHookCredentials(ep)
	require.Error(t, err)
	for _, url := range []string{"http://example.org", "https://127.0.0.1", "https://[::1]", "https://[::ffff:10.0.0.1]", "https://169.254.169.254", "https://user:password@1.1.1.1"} {
		_, _, err := ResolveHookURL(context.Background(), url)
		require.Error(t, err)
	}
	for _, tc := range []struct {
		code, attempt int
		status        string
	}{{200, 1, "delivered"}, {302, 1, "failed"}, {400, 1, "failed"}, {408, 1, "pending"}, {429, 1, "pending"}, {503, 5, "pending"}, {503, 6, "failed"}, {0, 2, "pending"}} {
		status, next := hookResult(tc.code, tc.attempt, 100)
		assert.Equal(t, tc.status, status)
		assert.Equal(t, status == "pending", next > 100)
	}
}

func TestEventHookErrorRetryStaysInMemory(t *testing.T) {
	prior := errorHooks.Load()
	t.Cleanup(func() { errorHooks.Store(prior) })
	synctest.Test(t, func(t *testing.T) {
		errorHooks.Store(&map[string]errorSubscription{"e": {endpoint: model.HookEndpoint{ID: "e"}}})
		q := &errorQueue{ready: make(chan errorDelivery, 1), slots: make(chan struct{}, 1)}
		q.enqueue(&model.Log{RequestId: "req", StatusCode: 503, CreatedAt: common.GetTimestamp()})
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		var ids []string
		go q.run(ctx, func(_ context.Context, _ model.HookEndpoint, event model.HookEvent) (int, string) {
			ids = append(ids, event.ID)
			if len(ids) == 1 {
				return 503, "http"
			}
			return 204, ""
		})
		synctest.Wait()
		require.Len(t, ids, 1)
		time.Sleep(time.Second)
		synctest.Wait()
		require.Len(t, ids, 2)
		assert.Equal(t, ids[0], ids[1])
		assert.Empty(t, q.slots)
	})
}

func TestEventHookRemoteRefresh(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	oldEnabled, oldRedis, oldDB, oldFn, oldSubs := common.RedisEnabled, common.RDB, model.DB, model.ErrorLogWritten, errorHooks.Load()
	db, err := gorm.Open(sqlite.Open("file:hook_refresh?mode=memory&cache=shared"), &gorm.Config{})
	require.NoError(t, err)
	raw, err := db.DB()
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.HookEndpoint{}, &model.HookDelivery{}, &model.TopUp{}))
	common.RedisEnabled, common.RDB, model.DB = true, client, db
	t.Cleanup(func() {
		common.RedisEnabled, common.RDB, model.DB, model.ErrorLogWritten = oldEnabled, oldRedis, oldDB, oldFn
		errorHooks.Store(oldSubs)
		assert.NoError(t, client.Close())
		assert.NoError(t, raw.Close())
	})
	stop := StartEventHooks()
	defer stop(context.Background())
	require.NoError(t, db.Create(&model.HookEndpoint{ID: "other", Enabled: true, Errors: true, Filters: "{}"}).Error)
	require.Eventually(t, func() bool {
		n, err := client.Publish(t.Context(), hookChangeTopic(), "refresh").Result()
		return err == nil && n > 0
	}, 2*time.Second, 10*time.Millisecond)
	require.Eventually(t, func() bool {
		subs := errorHooks.Load()
		return subs != nil && (*subs)["other"].endpoint.ID == "other"
	}, 2*time.Second, 10*time.Millisecond)
}

func setupHookRecoveryDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.ToSlash(filepath.Join(t.TempDir(), "review.db"))+"?_pragma=busy_timeout(100)&_pragma=journal_mode(WAL)&_txlock=immediate"), &gorm.Config{})
	require.NoError(t, err)
	raw, err := db.DB()
	require.NoError(t, err)
	raw.SetMaxOpenConns(5)
	prevMain, prevLog := common.MainDatabaseType(), common.LogDatabaseType()
	common.SetDatabaseTypes(common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)
	t.Cleanup(func() { common.SetDatabaseTypes(prevMain, prevLog) })
	old, oldlog, redis := model.DB, model.LOG_DB, common.RedisEnabled
	t.Cleanup(func() { model.DB, model.LOG_DB, common.RedisEnabled = old, oldlog, redis; raw.Close() })
	model.DB, model.LOG_DB, common.RedisEnabled = db, db, false
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.TopUp{}, &model.Log{}, &model.HookEndpoint{}, &model.HookEvent{}, &model.HookDelivery{}))
	require.NoError(t, db.Create(&model.User{Id: 1, Username: "test", Quota: 10, Status: common.UserStatusEnabled}).Error)
	require.NoError(t, db.Create(&model.HookEndpoint{ID: "target", Revision: 1, TopUps: true, Enabled: true, Filters: "{}"}).Error)
	for _, ref := range []string{"first", "second"} {
		require.NoError(t, db.Create(&model.TopUp{UserId: 1, TradeNo: ref, PaymentProvider: "epay", Status: common.TopUpStatusPending, CreditedQuota: 25}).Error)
	}
	_, err = model.RechargeEpay("first", "alipay", "")
	require.NoError(t, err)
	return db
}

func TestEventHookPoisonReceipt(t *testing.T) {
	db := setupHookRecoveryDB(t)
	_, err := model.RechargeEpay("second", "alipay", "")
	require.NoError(t, err)
	one := model.GetTopUpByTradeNo("first")
	two := model.GetTopUpByTradeNo("second")
	require.NoError(t, db.Table("top_ups").Where("id = ?", two.Id).Update("hook_pending_at", one.HookPendingAt+1).Error)
	require.NoError(t, db.Callback().Create().Before("gorm:create").Register("review:fail_first", func(tx *gorm.DB) {
		if event, ok := tx.Statement.Dest.(*model.HookEvent); ok && event.SourceKey == "1" {
			tx.AddError(errors.New("test-only first order persistence error"))
		}
	}))
	require.ErrorContains(t, model.DispatchTopUpHooks(t.Context()), "first order persistence")
	require.NoError(t, model.DispatchTopUpHooks(t.Context()))
	var user model.User
	require.NoError(t, db.First(&user, 1).Error)
	require.Equal(t, 60, user.Quota)
	var count int64
	require.NoError(t, db.Model(&model.HookDelivery{}).Count(&count).Error)
	require.EqualValues(t, 1, count)
	require.Zero(t, model.GetTopUpByTradeNo("second").HookPendingAt)
	require.Positive(t, model.GetTopUpByTradeNo("first").HookRetryAt)
	require.NoError(t, db.Callback().Create().Remove("review:fail_first"))
	require.NoError(t, db.Table("top_ups").Where("id = ?", one.Id).Update("hook_retry_at", 0).Error)
	require.NoError(t, model.DispatchTopUpHooks(t.Context()))
	require.NoError(t, db.Model(&model.HookDelivery{}).Count(&count).Error)
	assert.EqualValues(t, 2, count)
}

func TestEventHookLeaseTakeover(t *testing.T) {
	db := setupHookRecoveryDB(t)
	require.NoError(t, model.DispatchTopUpHooks(t.Context()))
	var job model.HookDelivery
	require.NoError(t, db.First(&job).Error)
	var sent []string
	send := func(_ context.Context, _ model.HookEndpoint, e model.HookEvent) (int, string) {
		sent = append(sent, e.ID)
		return 204, ""
	}
	intervened := false
	require.NoError(t, db.Callback().Query().Before("gorm:query").Register("review:second_node", func(tx *gorm.DB) {
		if _, ok := tx.Statement.Dest.(*model.HookEvent); !ok || intervened {
			return
		}
		intervened = true
		// Move the lease deadline into the past instead of sleeping 30 seconds.
		require.NoError(t, db.Model(&model.HookDelivery{}).Where("id = ?", job.ID).Update("next_attempt_at", time.Now().Unix()-1).Error)
		due, err := model.DueHooks(model.HookTopUp, time.Now().Unix())
		require.NoError(t, err)
		require.Len(t, due, 1)
		require.NoError(t, deliverHook(t.Context(), due[0], send))
	}))
	require.NoError(t, deliverHook(t.Context(), job, send))
	require.Equal(t, []string{job.EventID}, sent)
	var end model.HookDelivery
	require.NoError(t, db.First(&end, job.ID).Error)
	assert.Equal(t, 1, end.Attempts)
	assert.Equal(t, "delivered", end.Status)
}

func TestEventHookSQLiteContention(t *testing.T) {
	db := setupHookRecoveryDB(t)
	var paymentErr error
	require.NoError(t, db.Callback().Create().Before("gorm:create").Register("review:busy_hook_write", func(tx *gorm.DB) {
		if _, ok := tx.Statement.Dest.(*model.HookEvent); ok {
			_, paymentErr = model.RechargeEpay("second", "alipay", "")
		}
	}))
	require.NoError(t, model.DispatchTopUpHooks(t.Context()))
	require.NoError(t, paymentErr)
	require.Equal(t, common.TopUpStatusSuccess, model.GetTopUpByTradeNo("second").Status)
	var user model.User
	require.NoError(t, db.First(&user, 1).Error)
	assert.Equal(t, 60, user.Quota)
}

func TestEventHookPartialDeliveryRecovery(t *testing.T) {
	db := setupHookRecoveryDB(t)
	require.NoError(t, db.Create(&model.HookEndpoint{ID: "damaged", Revision: 1, TopUps: true, Enabled: true, Filters: "null"}).Error)
	require.Error(t, model.DispatchTopUpHooks(t.Context()))
	jobs, err := model.DueHooks(model.HookTopUp, common.GetTimestamp())
	require.NoError(t, err)
	require.Len(t, jobs, 1)
	require.Equal(t, "target", jobs[0].EndpointID)
	require.NoError(t, deliverHook(t.Context(), jobs[0], func(context.Context, model.HookEndpoint, model.HookEvent) (int, string) { return 204, "" }))
	// Retention must not erase delivery deduplication while a receipt needs repair.
	require.NoError(t, model.CleanHookHistory(common.GetTimestamp()+3600))
	require.NoError(t, db.Model(&model.HookEndpoint{}).Where("id = ?", "damaged").Update("filters", "{}").Error)
	require.NoError(t, db.Table("top_ups").Where("trade_no = ?", "first").Update("hook_retry_at", 0).Error)
	require.NoError(t, model.DispatchTopUpHooks(t.Context()))
	after, err := model.DueHooks(model.HookTopUp, common.GetTimestamp())
	require.NoError(t, err)
	require.Len(t, after, 1)
	assert.Equal(t, "damaged", after[0].EndpointID)
	assert.Equal(t, jobs[0].EventID, after[0].EventID)
	var previous model.HookDelivery
	require.NoError(t, db.First(&previous, jobs[0].ID).Error)
	assert.Equal(t, "delivered", previous.Status)
	assert.Zero(t, model.GetTopUpByTradeNo("first").HookPendingAt)
}
