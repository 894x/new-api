package middleware

import (
	"net/http"
	"strconv"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/pkg/channelcapacity"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"

	"github.com/gin-gonic/gin"
)

func modelRateLimitHandler(limiter *channelcapacity.Limiter, subject string, total, success int) gin.HandlerFunc {
	return func(c *gin.Context) {
		if total <= 0 && success <= 0 {
			c.Next()
			return
		}
		// The second budget holds one slot per pending or successful request.
		limits := channelcapacity.Limits{RPM: int64(max(0, total)), TPM: int64(max(0, success))}
		d, err := limiter.Reserve(c.Request.Context(), "requests:"+subject, limits, 1, time.Now())
		if err != nil {
			common.SysError("model request rate limit check failed: " + err.Error())
			abortWithOpenAiMessage(c, http.StatusInternalServerError, "rate_limit_check_failed")
			return
		}
		if !d.Allowed {
			c.Header("Retry-After", strconv.FormatInt((d.RetryAfter.Milliseconds()+999)/1000, 10))
			key, count := i18n.MsgRateLimitTotalReached, total
			if d.TPMLimited {
				key, count = i18n.MsgRateLimitReached, success
			}
			abortWithOpenAiMessage(c, http.StatusTooManyRequests, i18n.T(c, key, map[string]any{"Minutes": 1, "Max": count}))
			return
		}
		if success <= 0 {
			c.Next()
			return
		}
		var completed int64
		defer func() {
			if err := d.Reservation.Settle(completed, time.Now()); err != nil {
				common.SysError("model request success settlement failed: " + err.Error())
			}
		}()
		c.Next()
		if modelRequestSucceeded(c) {
			completed = 1
		}
	}
}

func modelRequestSucceeded(c *gin.Context) bool {
	status, _ := common.GetContextKeyType[*relaycommon.StreamStatus](c, constant.ContextKeyResponseStreamStatus)
	return c.Writer.Status() < 400 && !status.ResponseFailed()
}

// ModelRequestRateLimit 模型请求限流中间件
func ModelRequestRateLimit() func(c *gin.Context) {
	return func(c *gin.Context) {
		// 在每个请求时检查是否启用限流
		if !setting.ModelRequestRateLimitEnabled {
			c.Next()
			return
		}

		// Reuse the distributor's protocol-aware model extraction. Invalid
		// requests keep the legacy user bucket and are rejected by Distribute.
		modelName := ""
		if request, _, err := getModelRequest(c); err == nil {
			modelName = request.Model
			common.SetContextKey(c, constant.ContextKeyOriginalModel, modelName)
		}

		// 获取分组
		group := common.GetContextKeyString(c, constant.ContextKeyUserGroup)

		if group == "" {
			group = common.GetContextKeyString(c, constant.ContextKeyTokenGroup)
		}
		totalMaxCount, successMaxCount, _, _ := setting.ResolveGroupModelRateLimit(group, modelName)
		subject := service.ModelRateLimitSubject(c.GetInt("id"), group, modelName)
		modelRateLimitHandler(service.ModelRequestLimiter(), subject, totalMaxCount, successMaxCount)(c)
	}
}
