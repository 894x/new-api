package middleware

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/gin-contrib/static"
	"github.com/gin-gonic/gin"
)

const redisRateLimitNamespace = "rateLimit:v2"

// Redis rate limiting intentionally uses a fixed window. The single Lua script
// makes increment, expiry, and the limit decision atomic, while retaining the
// simple fixed-window behavior: traffic at a window boundary can burst up to
// twice the configured limit. Do not replace this with a sliding-window ZSET
// unless that externally visible behavior is intentionally changed.
const redisFixedWindowScript = `
local count = redis.call('INCR', KEYS[1])
if count == 1 then
  redis.call('EXPIRE', KEYS[1], ARGV[2])
end
local ttl = redis.call('TTL', KEYS[1])
if ttl < 0 then
  redis.call('EXPIRE', KEYS[1], ARGV[2])
  ttl = redis.call('TTL', KEYS[1])
end
if count > tonumber(ARGV[1]) then
  return {0, count, ttl}
end
return {1, count, ttl}
`

var inMemoryRateLimiter common.InMemoryRateLimiter

var defNext = func(c *gin.Context) {
	c.Next()
}

func redisIPRateLimitKey(mark string, clientIP string) string {
	return fmt.Sprintf("%s:ip:%s:%s", redisRateLimitNamespace, mark, clientIP)
}

func redisUserRateLimitKey(mark string, userID int) string {
	return fmt.Sprintf("%s:user:%s:%d", redisRateLimitNamespace, mark, userID)
}

func redisReplyInteger(value any) (int64, error) {
	switch typed := value.(type) {
	case int64:
		return typed, nil
	case string:
		return strconv.ParseInt(typed, 10, 64)
	case []byte:
		return strconv.ParseInt(string(typed), 10, 64)
	default:
		return 0, fmt.Errorf("unexpected Redis integer reply type %T", value)
	}
}

func redisFixedWindowTake(ctx context.Context, key string, maxRequestNum int, duration int64) (bool, int64, int64, error) {
	if common.RDB == nil {
		return false, 0, 0, errors.New("Redis client is not initialized")
	}
	if key == "" {
		return false, 0, 0, errors.New("rate limit key is empty")
	}
	if maxRequestNum <= 0 {
		return false, 0, 0, errors.New("rate limit maximum must be positive")
	}
	if duration <= 0 {
		return false, 0, 0, errors.New("rate limit duration must be positive")
	}

	values, err := common.RDB.Eval(
		ctx,
		redisFixedWindowScript,
		[]string{key},
		maxRequestNum,
		duration,
	).Slice()
	if err != nil {
		return false, 0, 0, err
	}
	if len(values) != 3 {
		return false, 0, 0, fmt.Errorf("unexpected Redis rate limit reply length %d", len(values))
	}

	allowedValue, err := redisReplyInteger(values[0])
	if err != nil {
		return false, 0, 0, err
	}
	count, err := redisReplyInteger(values[1])
	if err != nil {
		return false, 0, 0, err
	}
	ttlSeconds, err := redisReplyInteger(values[2])
	if err != nil {
		return false, 0, 0, err
	}

	return allowedValue == 1, count, ttlSeconds, nil
}

func redisRateLimiter(c *gin.Context, maxRequestNum int, duration int64, mark string) {
	allowed, _, ttlSeconds, err := redisFixedWindowTake(
		c.Request.Context(),
		redisIPRateLimitKey(mark, c.ClientIP()),
		maxRequestNum,
		duration,
	)
	if err != nil {
		logger.LogError(c.Request.Context(), common.LogText("rate limit check failed (mark=%s): %v", mark, err))
		c.Status(http.StatusInternalServerError)
		c.Abort()
		return
	}
	if !allowed {
		writeRateLimited(c, ttlSeconds)
	}
}

func memoryRateLimiter(c *gin.Context, maxRequestNum int, duration int64, mark string) {
	key := mark + c.ClientIP()
	if !inMemoryRateLimiter.Request(key, maxRequestNum, duration) {
		writeRateLimited(c, duration)
		return
	}
}

// writeRateLimited rejects the request with 429 and a Retry-After hint so
// clients can back off instead of treating the rejection as a fatal error.
// The in-memory limiter cannot report the remaining window, so callers
// without a TTL pass the full window duration as a conservative upper bound.
func writeRateLimited(c *gin.Context, retryAfterSeconds int64) {
	if retryAfterSeconds > 0 {
		c.Header("Retry-After", strconv.FormatInt(retryAfterSeconds, 10))
	}
	c.Status(http.StatusTooManyRequests)
	c.Abort()
}

func rateLimitFactory(maxRequestNum int, duration int64, mark string) func(c *gin.Context) {
	if common.RedisEnabled {
		return func(c *gin.Context) {
			redisRateLimiter(c, maxRequestNum, duration, mark)
		}
	}
	// It's safe to call multi times.
	inMemoryRateLimiter.Init(common.RateLimitKeyExpirationDuration)
	return func(c *gin.Context) {
		memoryRateLimiter(c, maxRequestNum, duration, mark)
	}
}

// GlobalWebRateLimit limits dashboard pages and other fallback paths per IP.
// Files that exist in the frontend build count against a separate static
// limiter instead, so lazy-loaded chunks and icons do not use up the page
// budget. The static limiter is disabled by default.
func GlobalWebRateLimit(frontendFS static.ServeFileSystem) func(c *gin.Context) {
	webLimit := defNext
	if common.GlobalWebRateLimitEnable {
		webLimit = rateLimitFactory(common.GlobalWebRateLimitNum, common.GlobalWebRateLimitDuration, "GW")
	}
	staticLimit := defNext
	if common.GlobalStaticRateLimitEnable {
		staticLimit = rateLimitFactory(common.GlobalStaticRateLimitNum, common.GlobalStaticRateLimitDuration, "GS")
	}
	return func(c *gin.Context) {
		if (c.Request.Method == http.MethodGet || c.Request.Method == http.MethodHead) && frontendFS.Exists("/", c.Request.URL.Path) {
			staticLimit(c)
			return
		}
		webLimit(c)
	}
}

// Use the original key until a window is reconfigured, so count edits
// preserve consumption and new windows never inherit an obsolete Redis TTL.
func windowMark(mark string, seconds, initial int64) string {
	if seconds == initial {
		return mark
	}
	return mark + ":" + strconv.FormatInt(seconds, 10) + ":"
}

func dashboardIPLimit(c *gin.Context, cfg common.RateLimitConfig, mark string, initial int64) {
	if !cfg.Enabled {
		return
	}
	mark = windowMark(mark, cfg.Duration, initial)
	if common.RedisEnabled {
		redisRateLimiter(c, cfg.Limit, cfg.Duration, mark)
		return
	}
	inMemoryRateLimiter.Init(common.RateLimitKeyExpirationDuration)
	memoryRateLimiter(c, cfg.Limit, cfg.Duration, mark)
}

func GlobalAPIRateLimit() gin.HandlerFunc {
	return func(c *gin.Context) {
		dashboardIPLimit(c, model.GetDashboardRateLimits().APIIP, "GA", common.GlobalApiRateLimitDuration)
	}
}

func CriticalRateLimit() gin.HandlerFunc {
	return func(c *gin.Context) {
		dashboardIPLimit(c, model.GetDashboardRateLimits().CriticalIP, "CT", common.CriticalRateLimitDuration)
	}
}

func UserCriticalRateLimit(scope string) func(c *gin.Context) {
	if !common.CriticalRateLimitEnable {
		return defNext
	}
	return userRateLimitFactory(
		common.CriticalRateLimitNum,
		common.CriticalRateLimitDuration,
		"UC:"+scope,
	)
}

func DownloadRateLimit() func(c *gin.Context) {
	return rateLimitFactory(common.DownloadRateLimitNum, common.DownloadRateLimitDuration, "DW")
}

func UploadRateLimit() func(c *gin.Context) {
	return rateLimitFactory(common.UploadRateLimitNum, common.UploadRateLimitDuration, "UP")
}

// userRateLimitFactory creates a rate limiter keyed by authenticated user ID
// instead of client IP, making it resistant to proxy rotation attacks.
// Must be used AFTER authentication middleware (UserAuth).
func userRateLimitFactory(maxRequestNum int, duration int64, mark string) func(c *gin.Context) {
	policy := UserRateLimitPolicy{Enabled: true, DefaultLimit: maxRequestNum, WindowSeconds: duration}
	return func(c *gin.Context) { policy.allow(c, c.GetInt("id"), mark, 0) }
}

// userRedisRateLimiter is like redisRateLimiter but accepts a pre-built key
// (to support user-ID-based keys).
func userRedisRateLimiter(c *gin.Context, maxRequestNum int, duration int64, key string) {
	allowed, _, ttlSeconds, err := redisFixedWindowTake(c.Request.Context(), key, maxRequestNum, duration)
	if err != nil {
		logger.LogError(c.Request.Context(), common.LogText("rate limit check failed (key=%s): %v", key, err))
		c.Status(http.StatusInternalServerError)
		c.Abort()
		return
	}
	if !allowed {
		writeRateLimited(c, ttlSeconds)
	}
}

// UserRateLimitPolicy describes a per-account limit. The anonymous IP
// protections run independently, before credentials can be trusted.
type UserRateLimitPolicy struct {
	Enabled       bool  `json:"enabled"`
	DefaultLimit  int   `json:"default_limit"`
	WindowSeconds int64 `json:"window_seconds"`
	MaxLimit      int   `json:"max_limit"`
}

type DashboardPolicies struct {
	Login   UserRateLimitPolicy `json:"login"`
	Refresh UserRateLimitPolicy `json:"refresh"`
	API     UserRateLimitPolicy `json:"api"`
	Search  UserRateLimitPolicy `json:"search"`
}

func userPolicy(cfg common.RateLimitConfig) UserRateLimitPolicy {
	return UserRateLimitPolicy{cfg.Enabled, cfg.Limit, cfg.Duration, common.MaxUserRateLimit}
}

func DashboardRateLimitPolicies(limits model.DashboardRateLimitSettings) DashboardPolicies {
	return DashboardPolicies{
		Login:   userPolicy(limits.Login),
		Refresh: userPolicy(limits.Refresh),
		API:     userPolicy(limits.API),
		Search:  userPolicy(limits.Search),
	}
}

func RefreshIPRateLimit() gin.HandlerFunc {
	return func(c *gin.Context) {
		dashboardIPLimit(c, model.GetDashboardRateLimits().RefreshIP, "refresh", common.RefreshIPRateLimit.Duration)
	}
}

func (p UserRateLimitPolicy) allow(c *gin.Context, userID int, mark string, override int) bool {
	if !p.Enabled {
		return true
	}
	if userID <= 0 {
		c.AbortWithStatus(http.StatusUnauthorized)
		return false
	}
	limit := p.DefaultLimit
	if override > 0 && override <= p.MaxLimit {
		limit = override
	}
	if common.RedisEnabled {
		userRedisRateLimiter(c, limit, p.WindowSeconds, redisUserRateLimitKey(mark, userID))
		return !c.IsAborted()
	}
	inMemoryRateLimiter.Init(common.RateLimitKeyExpirationDuration)
	if !inMemoryRateLimiter.Request(fmt.Sprintf("%s:user:%d", mark, userID), limit, p.WindowSeconds) {
		writeRateLimited(c, p.WindowSeconds)
		return false
	}
	return true
}

// AllowLogin is called once after verifying the primary credential and
// before creating a login challenge or issuing a session.
func AllowLogin(c *gin.Context, user *model.User) bool {
	cfg := model.GetDashboardRateLimits().Login
	return userPolicy(cfg).allow(c, user.Id, windowMark("login", cfg.Duration, common.LoginRateLimit.Duration), user.GetSetting().DashboardRateLimits.Login)
}

func AllowRefresh(c *gin.Context, user *model.User) bool {
	cfg := model.GetDashboardRateLimits().Refresh
	return userPolicy(cfg).allow(c, user.Id, windowMark("refresh", cfg.Duration, common.RefreshRateLimit.Duration), user.GetSetting().DashboardRateLimits.Refresh)
}

func allowDashboardAPI(c *gin.Context, userID int) bool {
	// Some routes compose more than one dashboard authentication middleware.
	if _, counted := c.Get("dashboard_api_counted"); counted || !strings.HasPrefix(c.Request.URL.Path, "/api/") {
		return true
	}
	c.Set("dashboard_api_counted", true)
	setting, _ := common.GetContextKeyType[dto.UserSetting](c, constant.ContextKeyUserSetting)
	cfg := model.GetDashboardRateLimits().API
	return userPolicy(cfg).allow(c, userID, windowMark("dashboard", cfg.Duration, common.DashboardAPIRateLimit.Duration), setting.DashboardRateLimits.API)
}

// SearchRateLimit returns a per-user rate limiter for search endpoints.
func SearchRateLimit() gin.HandlerFunc {
	return func(c *gin.Context) {
		cfg := model.GetDashboardRateLimits().Search
		setting, _ := common.GetContextKeyType[dto.UserSetting](c, constant.ContextKeyUserSetting)
		userPolicy(cfg).allow(c, c.GetInt("id"), windowMark("SR", cfg.Duration, common.SearchRateLimitDuration), setting.DashboardRateLimits.Search)
	}
}

// LogQueryRateLimit must run after TokenAuthReadOnly. All API keys belonging
// to one user share a single quota independent of dashboard searches.
func LogQueryRateLimit() gin.HandlerFunc {
	return func(c *gin.Context) {
		cfg := model.GetDashboardRateLimits().LogQuery
		if !cfg.Enabled {
			return
		}
		userID := c.GetInt("id")
		if userID <= 0 {
			c.AbortWithStatus(http.StatusUnauthorized)
			return
		}
		limit, err := model.GetUserLogQueryRateLimit(userID)
		if err != nil {
			logger.LogError(c.Request.Context(), fmt.Sprintf("log query limit lookup failed (user=%d): %v", userID, err))
			c.AbortWithStatus(http.StatusInternalServerError)
			return
		}
		userPolicy(cfg).allow(c, userID, windowMark("LQ", cfg.Duration, common.LogQueryRateLimitDuration), limit)
	}
}
