package service

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/pkg/channelcapacity"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/setting"
	"github.com/gin-gonic/gin"
)

var modelRequestMemoryLimiter = channelcapacity.NewMemoryLimiter()
var modelRequestTPMNow = time.Now

func ModelRequestLimiter() *channelcapacity.Limiter {
	if common.RedisEnabled {
		return channelcapacity.NewRedisLimiter(common.RDB)
	}
	return modelRequestMemoryLimiter
}

func ModelRateLimitSubject(userID int, group, modelName string) string {
	key := fmt.Sprintf("%d", userID)

	if _, _, _, configured := setting.GetGroupRateLimit(group); configured {
		key += fmt.Sprintf(":group:%x", sha256.Sum256([]byte(group)))
	}
	if modelName != "" {
		modelName = setting.ResolveGroupModelRateLimitIdentity(group, modelName)
		key += fmt.Sprintf(":model:%x", sha256.Sum256([]byte(modelName)))
	}
	return key
}

func ResolveModelRequestTPMLimit(c *gin.Context) int {
	if !setting.ModelRequestRateLimitEnabled {
		return 0
	}

	group := common.GetContextKeyString(c, constant.ContextKeyUserGroup)
	_, _, limit, _ := setting.ResolveGroupModelRateLimit(group, common.GetContextKeyString(c, constant.ContextKeyOriginalModel))
	if limit < 0 {
		return 0
	}
	return limit
}

func ReserveModelRequestTPM(c *gin.Context, userID, limit, estimatedTokens int) (bool, int64, error) {
	if limit <= 0 {
		return true, 0, nil
	}
	if userID <= 0 {
		return false, 0, errors.New("model request TPM user ID must be positive")
	}
	if estimatedTokens < 0 {
		estimatedTokens = 0
	}

	group := common.GetContextKeyString(c, constant.ContextKeyUserGroup)
	name := common.GetContextKeyString(c, constant.ContextKeyOriginalModel)
	key := "user-tpm:" + ModelRateLimitSubject(userID, group, name)
	limiter := ModelRequestLimiter()
	ctx := context.Background()
	if c.Request != nil {
		ctx = c.Request.Context()
	}
	decision, err := limiter.Reserve(ctx, key, channelcapacity.Limits{TPM: int64(limit)}, int64(estimatedTokens), modelRequestTPMNow())
	if err != nil {
		return false, 0, err
	}
	if decision.Allowed {
		if policy := ParameterPolicy(c); policy != nil {
			if current, ok := common.GetContextKeyType[*channelcapacity.Reservation](c, constant.ContextKeyModelRequestTPMReservation); ok && current != nil {
				policy.supplementalTPM = append(policy.supplementalTPM, decision.Reservation)
				policy.reservedTokens += estimatedTokens
				return true, 0, nil
			}
			policy.reservedTokens = estimatedTokens
		}
		common.SetContextKey(c, constant.ContextKeyModelRequestTPMReservation, decision.Reservation)
	}
	return decision.Allowed, (decision.RetryAfter.Milliseconds() + 999) / 1000, nil
}

// User reservations span retries. Channel reservations belong only to the
// attempt reporting usage, including when the user has no token limit.
func SettleModelRequestTPM(c *gin.Context, promptTokens, completionTokens int) error {
	user, _ := common.GetContextKeyType[*channelcapacity.Reservation](c, constant.ContextKeyModelRequestTPMReservation)
	actual := modelRequestTPMTokenTotal(promptTokens, completionTokens)
	channelErr := channelReservation(c).Settle(actual, channelCapacityNow())
	return errors.Join(user.Settle(actual, modelRequestTPMNow()), channelErr, releaseSupplementalTPM(c))
}

func releaseSupplementalTPM(c *gin.Context) error {
	p := ParameterPolicy(c)
	if p == nil {
		return nil
	}
	var err error
	for _, r := range p.supplementalTPM {
		err = errors.Join(err, r.Cancel(modelRequestTPMNow()))
	}
	p.supplementalTPM = nil
	return err
}

func channelReservation(c *gin.Context) *channelcapacity.Reservation {
	param, _ := c.Get(channelCapacityContextKey)
	if retry, ok := param.(*RetryParam); ok && retry.Capacity != nil {
		return retry.Capacity.reservation
	}
	return nil
}

// ReleaseUndispatchedCapacity runs before retrying a local error and at final
// failure. A previous upstream attempt still counts against the user budget.
func ReleaseUndispatchedCapacity(c *gin.Context, info *relaycommon.RelayInfo, final bool) {
	if !info.UpstreamRequestStarted {
		if err := channelReservation(c).Cancel(channelCapacityNow()); err != nil {
			common.SysError("channel capacity release failed: " + err.Error())
		}
	}
	if final && info.UpstreamAttempts() == 0 && !info.UpstreamRequestStarted {
		user, _ := common.GetContextKeyType[*channelcapacity.Reservation](c, constant.ContextKeyModelRequestTPMReservation)
		if err := errors.Join(user.Cancel(modelRequestTPMNow()), releaseSupplementalTPM(c)); err != nil {
			common.SysError("user TPM release failed: " + err.Error())
		}
	}
}

func modelRequestTPMTokenTotal(promptTokens, completionTokens int) int64 {
	prompt := int64(promptTokens)
	if prompt < 0 {
		prompt = 0
	}
	completion := int64(completionTokens)
	if completion < 0 {
		completion = 0
	}
	if prompt > int64(common.MaxQuota)-completion {
		return int64(common.MaxQuota)
	}
	return prompt + completion
}
