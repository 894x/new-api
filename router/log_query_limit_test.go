package router

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func setupLogQueryE2E(t *testing.T) (*managedUserE2EFixture, *miniredis.Miniredis) {
	t.Helper()
	previousEnable, previousNum, previousDuration := common.LogQueryRateLimitEnable, common.LogQueryRateLimitNum, common.LogQueryRateLimitDuration
	previousGlobal, previousCritical := common.GlobalApiRateLimitEnable, common.CriticalRateLimitEnable
	previousGlobalNum, previousGlobalDuration := common.GlobalApiRateLimitNum, common.GlobalApiRateLimitDuration
	previousCriticalNum, previousCriticalDuration := common.CriticalRateLimitNum, common.CriticalRateLimitDuration
	previousRDB := common.RDB
	common.LogQueryRateLimitEnable, common.LogQueryRateLimitNum, common.LogQueryRateLimitDuration = true, 2, 60
	common.GlobalApiRateLimitEnable, common.GlobalApiRateLimitNum, common.GlobalApiRateLimitDuration = true, 100, 180
	common.CriticalRateLimitEnable, common.CriticalRateLimitNum, common.CriticalRateLimitDuration = true, 20, 1200
	t.Cleanup(func() {
		common.LogQueryRateLimitEnable, common.LogQueryRateLimitNum, common.LogQueryRateLimitDuration = previousEnable, previousNum, previousDuration
		common.GlobalApiRateLimitEnable, common.CriticalRateLimitEnable = previousGlobal, previousCritical
		common.GlobalApiRateLimitNum, common.GlobalApiRateLimitDuration = previousGlobalNum, previousGlobalDuration
		common.CriticalRateLimitNum, common.CriticalRateLimitDuration = previousCriticalNum, previousCriticalDuration
		common.RDB = previousRDB
	})
	f := setupManagedUserE2E(t)
	t.Setenv("LOG_SQL_DSN", "")
	require.NoError(t, model.InitLogDB())
	require.NoError(t, model.DB.AutoMigrate(&model.Token{}))
	redisServer := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: redisServer.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	common.RedisEnabled, common.RDB = true, client
	f.server.Close()
	engine := gin.New()
	require.NoError(t, engine.SetTrustedProxies(nil))
	SetApiRouter(engine)
	f.server = httptest.NewServer(engine)
	return f, redisServer
}

func TestAdminLogQueryLimitPersistenceAndPermissions(t *testing.T) {
	f, _ := setupLogQueryE2E(t)
	target := f.managerA
	payload := map[string]any{"id": target.Id, "username": target.Username, "display_name": target.DisplayName, "group": target.Group}
	for _, limit := range []int{300, 0, 60} {
		payload["log_query_rate_limit"] = limit
		status, result := f.request(t, http.MethodPut, "/api/user/", f.root.Id, payload)
		require.Equal(t, http.StatusOK, status)
		require.Equal(t, true, result["success"], result)
		status, result = f.request(t, http.MethodGet, "/api/user/"+strconv.Itoa(target.Id), f.root.Id, nil)
		require.Equal(t, http.StatusOK, status)
		data := result["data"].(map[string]any)
		assert.EqualValues(t, limit, data["log_query_rate_limit"])
		policy := data["log_query_rate_limit_policy"].(map[string]any)
		assert.EqualValues(t, 2, policy["default_limit"])
		assert.EqualValues(t, 60, policy["window_seconds"])
	}
	delete(payload, "log_query_rate_limit")
	_, result := f.request(t, http.MethodPut, "/api/user/", f.root.Id, payload)
	require.Equal(t, true, result["success"])
	limit, err := model.GetUserLogQueryRateLimit(target.Id)
	require.NoError(t, err)
	assert.Equal(t, 60, limit, "legacy updates must preserve an existing override")
	for _, invalid := range []any{-1, 60001, 1.5, "300"} {
		payload["log_query_rate_limit"] = invalid
		_, result = f.request(t, http.MethodPut, "/api/user/", f.root.Id, payload)
		assert.Equal(t, false, result["success"], result)
	}
	payload["log_query_rate_limit"] = 300
	status, _ := f.request(t, http.MethodPut, "/api/user/", target.Id, payload)
	assert.Equal(t, http.StatusForbidden, status)
	status, _ = f.request(t, http.MethodPut, "/api/user/self", target.Id, map[string]any{"display_name": "changed", "log_query_rate_limit": 300})
	assert.Equal(t, http.StatusForbidden, status)
	_, result = f.request(t, http.MethodPut, "/api/user/self", target.Id, map[string]any{"display_name": "updated"})
	require.Equal(t, true, result["success"])
	limit, err = model.GetUserLogQueryRateLimit(target.Id)
	require.NoError(t, err)
	assert.Equal(t, 60, limit)
	var stored model.User
	require.NoError(t, model.DB.First(&stored, target.Id).Error)
	assert.Equal(t, target.AuthVersion, stored.AuthVersion, "changing query limits must not revoke login sessions")
	assert.Equal(t, target.Quota, stored.Quota)
}

func requestTokenLogs(t *testing.T, serverURL, key string) (int, http.Header, []byte) {
	t.Helper()
	request, err := http.NewRequest(http.MethodGet, serverURL+"/api/log/token", nil)
	require.NoError(t, err)
	request.Header.Set("Authorization", "Bearer sk-"+key)
	response, err := http.DefaultClient.Do(request)
	require.NoError(t, err)
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	return response.StatusCode, response.Header, body
}

func TestTokenLogRouteSharesUserLimitAndPreservesOtherBoundaries(t *testing.T) {
	f, redisServer := setupLogQueryE2E(t)
	tokens := []model.Token{
		{UserId: f.managerA.Id, Key: "limitkeya", Status: common.TokenStatusEnabled},
		{UserId: f.managerA.Id, Key: "limitkeyb", Status: common.TokenStatusExpired},
		{UserId: f.managerB.Id, Key: "limitkeyc", Status: common.TokenStatusExhausted},
		{UserId: f.managerA.Id, Key: "limitkeydisabled", Status: common.TokenStatusDisabled},
	}
	require.NoError(t, model.DB.Create(&tokens).Error)
	for i, token := range tokens[:3] {
		require.NoError(t, model.DB.Create(&model.Log{UserId: token.UserId, TokenId: token.Id, Type: model.LogTypeConsume, ModelName: "only-token-" + strconv.Itoa(i)}).Error)
	}
	// Exhausting the sensitive-operation bucket must no longer block log reads.
	redisServer.Set("rateLimit:v2:ip:CT:127.0.0.1", "20")
	redisServer.SetTTL("rateLimit:v2:ip:CT:127.0.0.1", 1200*time.Second)
	for i, key := range []string{"limitkeya", "limitkeyb", "limitkeyc"} {
		status, _, body := requestTokenLogs(t, f.server.URL, key)
		require.Equal(t, http.StatusOK, status, string(body))
		var response struct {
			Success bool        `json:"success"`
			Data    []model.Log `json:"data"`
		}
		require.NoError(t, common.Unmarshal(body, &response))
		require.True(t, response.Success)
		require.Len(t, response.Data, 1)
		assert.Equal(t, "only-token-"+strconv.Itoa(i), response.Data[0].ModelName)
	}
	status, headers, _ := requestTokenLogs(t, f.server.URL, "limitkeya")
	assert.Equal(t, http.StatusTooManyRequests, status)
	assert.Equal(t, "60", headers.Get("Retry-After"))
	for _, key := range []string{"missing", "limitkeydisabled"} {
		status, _, _ = requestTokenLogs(t, f.server.URL, key)
		assert.Equal(t, http.StatusUnauthorized, status)
	}
	// A new server instance must use the same user's Redis bucket.
	engine := gin.New()
	SetApiRouter(engine)
	second := httptest.NewServer(engine)
	defer second.Close()
	status, _, _ = requestTokenLogs(t, second.URL, "limitkeyb")
	assert.Equal(t, http.StatusTooManyRequests, status)
	// Admin edits take effect even with the previous auth snapshot cached.
	_, result := f.request(t, http.MethodPut, "/api/user/", f.root.Id, map[string]any{
		"id": f.managerA.Id, "username": f.managerA.Username, "display_name": f.managerA.DisplayName, "group": f.managerA.Group, "log_query_rate_limit": 10,
	})
	require.Equal(t, true, result["success"], result)
	status, _, _ = requestTokenLogs(t, second.URL, "limitkeya")
	assert.Equal(t, http.StatusOK, status)
	_, result = f.request(t, http.MethodPut, "/api/user/", f.root.Id, map[string]any{
		"id": f.managerA.Id, "username": f.managerA.Username, "display_name": f.managerA.DisplayName, "group": f.managerA.Group, "log_query_rate_limit": 0,
	})
	require.Equal(t, true, result["success"], result)
	status, _, _ = requestTokenLogs(t, second.URL, "limitkeya")
	assert.Equal(t, http.StatusTooManyRequests, status)
	redisServer.FastForward(time.Minute)
	status, _, _ = requestTokenLogs(t, f.server.URL, "limitkeya")
	assert.Equal(t, http.StatusOK, status)
	// The outer IP ceiling remains effective even with available user quota.
	redisServer.Set("rateLimit:v2:ip:GA:127.0.0.1", "100")
	redisServer.SetTTL("rateLimit:v2:ip:GA:127.0.0.1", 180*time.Second)
	status, headers, _ = requestTokenLogs(t, f.server.URL, "limitkeyc")
	assert.Equal(t, http.StatusTooManyRequests, status)
	assert.Equal(t, "180", headers.Get("Retry-After"))
}

func TestDashboardRateLimits(t *testing.T) {
	previousLoginLimit, previousRefresh := common.LoginRateLimit, common.RefreshRateLimit
	previousAPI, previousIP := common.DashboardAPIRateLimit, common.RefreshIPRateLimit
	common.LoginRateLimit = common.RateLimitConfig{Enabled: true, Limit: 20, Duration: 1200}
	common.RefreshRateLimit = common.RateLimitConfig{Enabled: true, Limit: 120, Duration: 60}
	common.DashboardAPIRateLimit = common.RateLimitConfig{Enabled: true, Limit: 360, Duration: 180}
	common.RefreshIPRateLimit = common.RateLimitConfig{Enabled: true, Limit: 10, Duration: 60}
	t.Cleanup(func() {
		common.LoginRateLimit, common.RefreshRateLimit = previousLoginLimit, previousRefresh
		common.DashboardAPIRateLimit, common.RefreshIPRateLimit = previousAPI, previousIP
	})
	f, redisServer := setupLogQueryE2E(t)
	target := f.managerA
	payload := map[string]any{"id": target.Id, "username": target.Username, "display_name": target.DisplayName, "group": target.Group}
	limits := map[string]int{"login": 1, "refresh": 1, "api": 4, "search": 1}
	payload["dashboard_rate_limits"] = limits
	status, result := f.request(t, http.MethodPut, "/api/user/", f.root.Id, payload)
	require.Equal(t, 200, status)
	require.Equal(t, true, result["success"], result)
	status, result = f.request(t, http.MethodGet, "/api/user/"+strconv.Itoa(target.Id), f.root.Id, nil)
	require.Equal(t, 200, status)
	data := result["data"].(map[string]any)
	require.Equal(t, map[string]any{"login": float64(1), "refresh": float64(1), "api": float64(4), "search": float64(1)}, data["dashboard_rate_limits"])
	policies := data["dashboard_rate_limit_policies"].(map[string]any)
	assert.EqualValues(t, 120, policies["refresh"].(map[string]any)["default_limit"])
	assert.EqualValues(t, 60, policies["refresh"].(map[string]any)["window_seconds"])
	for _, invalid := range []any{-1, 60001, 1.5, "1", nil} {
		payload["dashboard_rate_limits"] = map[string]any{"login": invalid}
		_, result = f.request(t, http.MethodPut, "/api/user/", f.root.Id, payload)
		assert.Equal(t, false, result["success"])
	}
	delete(payload, "dashboard_rate_limits")
	_, result = f.request(t, http.MethodPut, "/api/user/", f.root.Id, payload)
	require.Equal(t, true, result["success"])
	status, _ = f.request(t, http.MethodPut, "/api/user/self", target.Id, map[string]any{"dashboard_rate_limits": limits})
	assert.Equal(t, http.StatusForbidden, status)
	_, result = f.request(t, http.MethodPut, "/api/user/self", target.Id, map[string]any{"language": "en"})
	require.Equal(t, true, result["success"])
	for _, tc := range []struct {
		path         string
		userID, want int
	}{
		{"/api/token/search", target.Id, 200}, {"/api/token/search", target.Id, 429},
		{"/api/user/self", target.Id, 429}, {"/api/user/self", f.managerB.Id, 200},
	} {
		req, err := http.NewRequest(http.MethodGet, f.server.URL+tc.path, nil)
		require.NoError(t, err)
		req.Header.Set("Authorization", "Bearer "+f.tokens[tc.userID])
		res, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		res.Body.Close()
		assert.Equal(t, tc.want, res.StatusCode, tc.path)
		if tc.want == 429 {
			assert.NotEmpty(t, res.Header.Get("Retry-After"))
		}
	}
	payload["dashboard_rate_limits"] = map[string]int{"api": 0, "search": 0}
	_, result = f.request(t, http.MethodPut, "/api/user/", f.root.Id, payload)
	require.Equal(t, true, result["success"])
	status, _ = f.request(t, http.MethodGet, "/api/token/search", target.Id, nil)
	assert.Equal(t, 200, status)

	// A rejected refresh must not rotate the cookie or consume the login bucket.
	bundle, err := service.CreateLoginSession(target.Id, "password", "127.0.0.1", "rate-limit-test")
	require.NoError(t, err)
	refresh := func(token string) *http.Response {
		req, err := http.NewRequest(http.MethodPost, f.server.URL+"/api/user/auth/refresh", nil)
		require.NoError(t, err)
		req.AddCookie(&http.Cookie{Name: service.RefreshCookieName, Value: token})
		req.Header.Set("Origin", f.server.URL)
		res, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		res.Body.Close()
		return res
	}
	prefix, _, ok := strings.Cut(bundle.RefreshToken, ".")
	require.True(t, ok)
	assert.Equal(t, http.StatusUnauthorized, refresh(prefix+".invalid").StatusCode)
	// Refresh must still work when other sensitive actions have hit the IP limit.
	redisServer.Set("rateLimit:v2:ip:CT:127.0.0.1", "20")
	redisServer.SetTTL("rateLimit:v2:ip:CT:127.0.0.1", time.Second)
	res := refresh(bundle.RefreshToken)
	redisServer.FastForward(time.Second)
	require.Equal(t, 200, res.StatusCode)
	var next string
	for _, cookie := range res.Cookies() {
		if cookie.Name == service.RefreshCookieName {
			next = cookie.Value
		}
	}
	require.NotEmpty(t, next)
	res = refresh(next)
	require.Equal(t, 429, res.StatusCode)
	assert.Equal(t, "59", res.Header.Get("Retry-After"))
	assert.Empty(t, res.Cookies())
	hash, err := common.HashAccountPassword("example-user-password")
	require.NoError(t, err)
	require.NoError(t, model.DB.Model(&model.User{}).Where("id = ?", target.Id).Update("password", hash).Error)
	previousEncryption, previousLogin := common.PasswordLoginEncryptionEnabled, common.PasswordLoginEnabled
	common.PasswordLoginEncryptionEnabled, common.PasswordLoginEnabled = false, true
	t.Cleanup(func() {
		common.PasswordLoginEncryptionEnabled, common.PasswordLoginEnabled = previousEncryption, previousLogin
	})
	for _, want := range []int{200, 429} {
		req, err := http.NewRequest(http.MethodPost, f.server.URL+"/api/user/login", strings.NewReader(`{"username":"manager-a","password":"example-user-password"}`))
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/json")
		res, err = http.DefaultClient.Do(req)
		require.NoError(t, err)
		res.Body.Close()
		require.Equal(t, want, res.StatusCode)
		if want == 200 {
			assert.NotEmpty(t, res.Cookies())
		}
	}
	redisServer.FastForward(time.Minute)
	assert.Equal(t, 200, refresh(next).StatusCode)
	// The valid previous cookie cannot bypass the exhausted personal budget.
	assert.Equal(t, 429, refresh(next).StatusCode)
	require.NoError(t, model.DB.Model(&model.UserSession{}).Where("sid = ?", bundle.Session.SID).Update("previous_valid_until", time.Now().Unix()-1).Error)
	assert.Equal(t, 401, refresh(next).StatusCode)
	revoked, err := model.GetUserSessionBySID(bundle.Session.SID)
	require.NoError(t, err)
	assert.Equal(t, model.UserSessionStatusRevoked, revoked.Status)
}

// The process-wide memory limiter retains keys across -count runs.
var memoryRateTestUser atomic.Int32

func TestDashboardInMemoryRateLimits(t *testing.T) {
	oldRedis, oldRefresh := common.RedisEnabled, common.RefreshRateLimit
	common.RedisEnabled = false
	common.RefreshRateLimit = common.RateLimitConfig{Enabled: true, Limit: 1, Duration: 45}
	t.Cleanup(func() { common.RedisEnabled, common.RefreshRateLimit = oldRedis, oldRefresh })
	user := model.User{Id: 900000 + int(memoryRateTestUser.Add(1))}
	setting := user.GetSetting()
	setting.DashboardRateLimits.Refresh = 2
	user.SetSetting(setting)
	router := gin.New()
	router.POST("/refresh", func(c *gin.Context) {
		if middleware.AllowRefresh(c, &user) {
			c.Status(http.StatusNoContent)
		}
	})
	for _, want := range []int{204, 204, 429} {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/refresh", nil))
		assert.Equal(t, want, w.Code)
		if want == 429 {
			assert.Equal(t, "45", w.Header().Get("Retry-After"))
		}
	}
}

func TestDashboardRateLimitDefaults(t *testing.T) {
	f, redisServer := setupLogQueryE2E(t)
	require.NoError(t, model.DB.AutoMigrate(&model.Option{}))
	common.OptionMapRWMutex.Lock()
	previous := common.OptionMap
	common.OptionMap = map[string]string{}
	common.OptionMapRWMutex.Unlock()
	t.Cleanup(func() {
		common.OptionMapRWMutex.Lock()
		common.OptionMap = previous
		common.OptionMapRWMutex.Unlock()
	})
	const key = "DashboardRateLimits"
	const config = `{"login":{"enabled":true,"limit":15,"window_seconds":900},"refresh":{"enabled":true,"limit":150,"window_seconds":45},"api":{"enabled":true,"limit":20,"window_seconds":90},"search":{"enabled":true,"limit":1,"window_seconds":37},"log_query":{"enabled":true,"limit":30,"window_seconds":49},"critical_ip":{"enabled":true,"limit":40,"window_seconds":1200},"refresh_ip":{"enabled":true,"limit":180,"window_seconds":60},"api_ip":{"enabled":true,"limit":500,"window_seconds":180}}`
	save := func(value string, userID int) (int, map[string]any) {
		return f.request(t, http.MethodPut, "/api/option/", userID, map[string]any{"key": key, "value": value})
	}
	status, _ := save(config, f.managerA.Id)
	require.Equal(t, http.StatusForbidden, status)
	status, result := save(config, f.root.Id)
	require.Equal(t, http.StatusOK, status)
	require.Equal(t, true, result["success"], result)
	for _, invalid := range []string{
		"{}",
		strings.Replace(config, "900", "0", 1),
		strings.Replace(config, "900", "1201", 1),
		strings.Replace(config, "150", "60001", 1),
		strings.Replace(config, "150", "1.5", 1),
		strings.Replace(config, `"enabled":true`, `"enabled":null`, 1),
		strings.Replace(config, `"critical_ip":{"enabled":true`, `"critical_ip":{"enabled":false`, 1),
	} {
		_, result = save(invalid, f.root.Id)
		require.Equal(t, false, result["success"], invalid)
	}
	var stored model.Option
	require.NoError(t, model.DB.First(&stored, model.Option{Key: key}).Error)
	assert.JSONEq(t, config, stored.Value)
	_, result = f.request(t, http.MethodGet, "/api/option/", f.root.Id, nil)
	require.Equal(t, true, result["success"])
	var readBack string
	for _, option := range result["data"].([]any) {
		item := option.(map[string]any)
		if item["key"] == key {
			readBack = item["value"].(string)
			break
		}
	}
	require.JSONEq(t, config, readBack)
	_, result = f.request(t, http.MethodGet, "/api/user/"+strconv.Itoa(f.managerA.Id), f.root.Id, nil)
	data := result["data"].(map[string]any)
	policies := data["dashboard_rate_limit_policies"].(map[string]any)
	assert.EqualValues(t, 150, policies["refresh"].(map[string]any)["default_limit"])
	assert.EqualValues(t, 49, data["log_query_rate_limit_policy"].(map[string]any)["window_seconds"])
	search := func(want int) {
		req, err := http.NewRequest(http.MethodGet, f.server.URL+"/api/token/search", nil)
		require.NoError(t, err)
		req.Header.Set("Authorization", "Bearer "+f.tokens[f.managerA.Id])
		res, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		res.Body.Close()
		require.Equal(t, want, res.StatusCode)
		if want == 429 {
			assert.Equal(t, "37", res.Header.Get("Retry-After"))
		}
	}
	search(200)
	search(429)
	target := f.managerA
	_, result = f.request(t, http.MethodPut, "/api/user/", f.root.Id, map[string]any{"id": target.Id, "username": target.Username, "group": target.Group, "dashboard_rate_limits": map[string]int{"search": 4}})
	require.Equal(t, true, result["success"])
	search(200)
	_, result = save(strings.Replace(config, `"limit":1,`, `"limit":2,`, 1), f.root.Id)
	require.Equal(t, true, result["success"])
	search(200)
	search(429)
	redisServer.FastForward(37 * time.Second)
	search(200)
	_, result = save(strings.Replace(config, `"search":{"enabled":true`, `"search":{"enabled":false`, 1), f.root.Id)
	require.Equal(t, true, result["success"])
	for range 3 {
		search(200)
	}

	// A new IP window must take effect on the existing router, without
	// inheriting the previous TTL or splitting the limit between accounts.
	ipConfig := strings.Replace(config, `"limit":500,"window_seconds":180`, `"limit":1,"window_seconds":11`, 1)
	_, result = save(ipConfig, f.root.Id)
	require.Equal(t, true, result["success"])
	status, _ = f.request(t, http.MethodGet, "/api/user/self", f.managerB.Id, nil)
	require.Equal(t, http.StatusOK, status)
	req, err := http.NewRequest(http.MethodGet, f.server.URL+"/api/user/self", nil)
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+f.tokens[f.root.Id])
	res, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	res.Body.Close()
	assert.Equal(t, http.StatusTooManyRequests, res.StatusCode)
	assert.Equal(t, "11", res.Header.Get("Retry-After"))
	redisServer.FastForward(11 * time.Second)
	status, _ = f.request(t, http.MethodGet, "/api/user/self", f.root.Id, nil)
	assert.Equal(t, http.StatusOK, status)
}
