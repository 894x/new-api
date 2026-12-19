package service

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/pkg/channelcapacity"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/setting"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newModelRequestTPMTestContext() *gin.Context {
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	return ctx
}

func useModelRequestTPMRedis(t *testing.T) *miniredis.Miniredis {
	t.Helper()

	previousRedisEnabled := common.RedisEnabled
	previousRedisClient := common.RDB
	redisServer := miniredis.RunT(t)
	redisClient := redis.NewClient(&redis.Options{Addr: redisServer.Addr()})
	require.NoError(t, redisClient.Ping(context.Background()).Err())

	common.RedisEnabled = true
	common.RDB = redisClient
	t.Cleanup(func() {
		_ = redisClient.Close()
		common.RedisEnabled = previousRedisEnabled
		common.RDB = previousRedisClient
	})

	return redisServer
}

func useModelRequestTPMSettings(t *testing.T, enabled bool, globalTPM int, groups string) {
	t.Helper()

	previousEnabled := setting.ModelRequestRateLimitEnabled
	previousTPM := setting.ModelRequestRateLimitTPM
	previousGroups := setting.ModelRequestRateLimitGroup2JSONString()
	setting.ModelRequestRateLimitEnabled = enabled
	setting.ModelRequestRateLimitTPM = globalTPM
	require.NoError(t, setting.UpdateModelRequestRateLimitGroupByJSONString(groups))
	t.Cleanup(func() {
		setting.ModelRequestRateLimitEnabled = previousEnabled
		setting.ModelRequestRateLimitTPM = previousTPM
		require.NoError(t, setting.UpdateModelRequestRateLimitGroupByJSONString(previousGroups))
	})
}

func useModelRequestTPMMemory(t *testing.T) {
	t.Helper()

	previousRedisEnabled := common.RedisEnabled
	oldLimiter, oldNow := modelRequestMemoryLimiter, modelRequestTPMNow
	modelRequestMemoryLimiter = channelcapacity.NewMemoryLimiter()
	common.RedisEnabled = false
	t.Cleanup(func() {
		common.RedisEnabled = previousRedisEnabled
		modelRequestMemoryLimiter, modelRequestTPMNow = oldLimiter, oldNow
	})
}

func TestResolveModelRequestTPMLimitUsesActualUserGroup(t *testing.T) {
	gin.SetMode(gin.TestMode)
	useModelRequestTPMSettings(t, true, 1000, `{"customer":[0,1000,60000],"token-group":[0,1000,20000]}`)
	ctx := newModelRequestTPMTestContext()
	common.SetContextKey(ctx, constant.ContextKeyTokenGroup, "token-group")
	common.SetContextKey(ctx, constant.ContextKeyUserGroup, "customer")

	assert.Equal(t, 60000, ResolveModelRequestTPMLimit(ctx))
}

func TestResolveModelRequestTPMLimitFallsBackToGlobalLimit(t *testing.T) {
	gin.SetMode(gin.TestMode)
	useModelRequestTPMSettings(t, true, 1000, `{}`)
	ctx := newModelRequestTPMTestContext()
	common.SetContextKey(ctx, constant.ContextKeyUserGroup, "default")

	assert.Equal(t, 1000, ResolveModelRequestTPMLimit(ctx))
}

func TestResolveModelRequestTPMLimitIsUnlimitedWhenRateLimitingIsDisabled(t *testing.T) {
	gin.SetMode(gin.TestMode)
	useModelRequestTPMSettings(t, false, 1000, `{"vip":[0,1000,60000]}`)
	ctx := newModelRequestTPMTestContext()
	common.SetContextKey(ctx, constant.ContextKeyTokenGroup, "vip")

	assert.Zero(t, ResolveModelRequestTPMLimit(ctx))
}

func TestModelTPMOverridesInheritPerField(t *testing.T) {
	useModelRequestTPMSettings(t, true, 1000, `{"vip":{"limits":[200,100,60000],"models":{"rpm-only":{"rpm":30},"limited":{"tpm":100},"unlimited":{"tpm":0}}}}`)
	for _, test := range []struct {
		model string
		want  int
	}{
		{"rpm-only", 60000}, {"limited", 100}, {"unlimited", 0}, {"unconfigured", 60000},
	} {
		ctx := newModelRequestTPMTestContext()
		common.SetContextKey(ctx, constant.ContextKeyUserGroup, "vip")
		common.SetContextKey(ctx, constant.ContextKeyTokenGroup, "token-group")
		common.SetContextKey(ctx, constant.ContextKeyOriginalModel, test.model)
		assert.Equal(t, test.want, ResolveModelRequestTPMLimit(ctx), test.model)
	}
}

func TestModelTPMReservationsAreIndependentByUserAndModel(t *testing.T) {
	for _, useRedis := range []bool{false, true} {
		t.Run(fmt.Sprint(useRedis), func(t *testing.T) {
			if useRedis {
				useModelRequestTPMRedis(t)
			} else {
				useModelRequestTPMMemory(t)
			}
			for _, request := range []struct {
				user  int
				model string
				want  bool
			}{
				{501, "gpt-5", true}, {501, "gpt-5", false}, {501, "claude-sonnet", true}, {502, "gpt-5", true},
			} {
				ctx := newModelRequestTPMTestContext()
				common.SetContextKey(ctx, constant.ContextKeyOriginalModel, request.model)
				allowed, _, err := ReserveModelRequestTPM(ctx, request.user, 100, 60)
				require.NoError(t, err)
				assert.Equal(t, request.want, allowed, "%d/%s", request.user, request.model)
			}
		})
	}
}

func TestModelTPMConfiguredGroupsHaveIndependentReservations(t *testing.T) {
	for _, redisEnabled := range []bool{false, true} {
		t.Run(fmt.Sprint(redisEnabled), func(t *testing.T) {
			useModelRequestTPMSettings(t, true, 100, `{"a":[0,100,100],"b":[0,100,100]}`)
			if redisEnabled {
				useModelRequestTPMRedis(t)
			} else {
				useModelRequestTPMMemory(t)
			}
			for _, step := range []struct {
				group   string
				allowed bool
			}{{"a", true}, {"b", true}, {"a", false}, {"c", true}, {"d", false}} {
				ctx := newModelRequestTPMTestContext()
				common.SetContextKey(ctx, constant.ContextKeyUserGroup, step.group)
				common.SetContextKey(ctx, constant.ContextKeyOriginalModel, "test-model")
				allowed, _, err := ReserveModelRequestTPM(ctx, 77, ResolveModelRequestTPMLimit(ctx), 60)
				require.NoError(t, err)
				assert.Equal(t, step.allowed, allowed, step.group)
			}
		})
	}
}

func TestModelModifiersShareTPMReservationAndSettlement(t *testing.T) {
	for _, useRedis := range []bool{false, true} {
		t.Run(fmt.Sprint(useRedis), func(t *testing.T) {
			useModelRequestTPMSettings(t, true, 0, `{"vip":{"limits":[0,100,0],"models":{"model-a":{"tpm":100}}}}`)
			if useRedis {
				useModelRequestTPMRedis(t)
			} else {
				useModelRequestTPMMemory(t)
			}
			first := newModelRequestTPMTestContext()
			common.SetContextKey(first, constant.ContextKeyUserGroup, "vip")
			common.SetContextKey(first, constant.ContextKeyTokenGroup, "token-group")
			common.SetContextKey(first, constant.ContextKeyOriginalModel, "model-a@temperature:0.2")
			require.Equal(t, 100, ResolveModelRequestTPMLimit(first))
			allowed, _, err := ReserveModelRequestTPM(first, 503, 100, 60)
			require.NoError(t, err)
			require.True(t, allowed)
			second := newModelRequestTPMTestContext()
			common.SetContextKey(second, constant.ContextKeyUserGroup, "vip")
			common.SetContextKey(second, constant.ContextKeyTokenGroup, "token-group")
			common.SetContextKey(second, constant.ContextKeyOriginalModel, "model-a@temperature:0.3")
			allowed, _, err = ReserveModelRequestTPM(second, 503, 100, 50)
			require.NoError(t, err)
			assert.False(t, allowed, "changing temperature must not reset the TPM window")
			require.NoError(t, SettleModelRequestTPM(first, 20, 10))
			allowed, _, err = ReserveModelRequestTPM(second, 503, 100, 50)
			require.NoError(t, err)
			assert.True(t, allowed, "actual usage releases the unused estimate in the shared window")
		})
	}
}

func TestRedisModelRequestTPMSettlementReplacesEstimateWithActualUsage(t *testing.T) {
	gin.SetMode(gin.TestMode)
	useModelRequestTPMRedis(t)

	first := newModelRequestTPMTestContext()
	allowed, _, err := ReserveModelRequestTPM(first, 101, 100, 60)
	require.NoError(t, err)
	require.True(t, allowed)

	blocked := newModelRequestTPMTestContext()
	allowed, retryAfter, err := ReserveModelRequestTPM(blocked, 101, 100, 50)
	require.NoError(t, err)
	assert.False(t, allowed)
	assert.Positive(t, retryAfter)

	require.NoError(t, SettleModelRequestTPM(first, 30, 10))
	afterSettlement := newModelRequestTPMTestContext()
	allowed, _, err = ReserveModelRequestTPM(afterSettlement, 101, 100, 50)
	require.NoError(t, err)
	assert.True(t, allowed)
}

func TestRedisModelRequestTPMSettlementCarriesOutputDebt(t *testing.T) {
	gin.SetMode(gin.TestMode)
	useModelRequestTPMRedis(t)

	first := newModelRequestTPMTestContext()
	allowed, _, err := ReserveModelRequestTPM(first, 102, 100, 20)
	require.NoError(t, err)
	require.True(t, allowed)
	require.NoError(t, SettleModelRequestTPM(first, 20, 60))

	next := newModelRequestTPMTestContext()
	allowed, _, err = ReserveModelRequestTPM(next, 102, 100, 21)
	require.NoError(t, err)
	assert.False(t, allowed)
}

func TestRedisModelRequestTPMSettlementSurvivesClientCancellation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	useModelRequestTPMRedis(t)

	first := newModelRequestTPMTestContext()
	allowed, _, err := ReserveModelRequestTPM(first, 105, 100, 60)
	require.NoError(t, err)
	require.True(t, allowed)

	requestContext, cancel := context.WithCancel(first.Request.Context())
	cancel()
	first.Request = first.Request.WithContext(requestContext)
	require.NoError(t, SettleModelRequestTPM(first, 30, 10))

	afterSettlement := newModelRequestTPMTestContext()
	allowed, _, err = ReserveModelRequestTPM(afterSettlement, 105, 100, 50)
	require.NoError(t, err)
	assert.True(t, allowed)
}

func TestRedisModelRequestTPMSettlementStartsWithActualUsageAfterWindowExpires(t *testing.T) {
	gin.SetMode(gin.TestMode)
	redisServer := useModelRequestTPMRedis(t)

	first := newModelRequestTPMTestContext()
	allowed, _, err := ReserveModelRequestTPM(first, 106, 100, 60)
	require.NoError(t, err)
	require.True(t, allowed)

	redisServer.FastForward(time.Minute)
	require.NoError(t, SettleModelRequestTPM(first, 30, 10))

	afterSettlement := newModelRequestTPMTestContext()
	allowed, _, err = ReserveModelRequestTPM(afterSettlement, 106, 100, 70)
	require.NoError(t, err)
	assert.False(t, allowed)
}

func TestRedisModelRequestTPMReservationIsAtomicUnderConcurrency(t *testing.T) {
	gin.SetMode(gin.TestMode)
	useModelRequestTPMRedis(t)
	const requestCount = 20

	var allowedCount atomic.Int64
	errorsFound := make(chan error, requestCount)
	var waitGroup sync.WaitGroup
	waitGroup.Add(requestCount)
	for range requestCount {
		go func() {
			defer waitGroup.Done()
			allowed, _, err := ReserveModelRequestTPM(newModelRequestTPMTestContext(), 103, 70, 10)
			if err != nil {
				errorsFound <- err
				return
			}
			if allowed {
				allowedCount.Add(1)
			}
		}()
	}
	waitGroup.Wait()
	close(errorsFound)
	for err := range errorsFound {
		require.NoError(t, err)
	}

	assert.Equal(t, int64(7), allowedCount.Load())
}

func TestMemoryModelRequestTPMUsesTheSameReservationContract(t *testing.T) {
	gin.SetMode(gin.TestMode)
	useModelRequestTPMMemory(t)

	first := newModelRequestTPMTestContext()
	allowed, _, err := ReserveModelRequestTPM(first, 104, 100, 60)
	require.NoError(t, err)
	require.True(t, allowed)
	require.NoError(t, SettleModelRequestTPM(first, 30, 10))

	second := newModelRequestTPMTestContext()
	allowed, _, err = ReserveModelRequestTPM(second, 104, 100, 60)
	require.NoError(t, err)
	assert.True(t, allowed)

	third := newModelRequestTPMTestContext()
	allowed, _, err = ReserveModelRequestTPM(third, 104, 100, 1)
	require.NoError(t, err)
	assert.False(t, allowed)
}

func TestLateTPMSettlementDoesNotSubtractFromNewRequests(t *testing.T) {
	for _, shared := range []bool{false, true} {
		t.Run(fmt.Sprint(shared), func(t *testing.T) {
			useModelRequestTPMMemory(t)
			now := time.Unix(179, 0)
			modelRequestTPMNow = func() time.Time { return now }
			var server *miniredis.Miniredis
			if shared {
				server = useModelRequestTPMRedis(t)
				server.SetTime(now)
			}
			first := newModelRequestTPMTestContext()
			allowed, _, err := ReserveModelRequestTPM(first, 107, 100, 60)
			require.NoError(t, err)
			require.True(t, allowed)
			now = now.Add(time.Minute)
			if shared {
				server.SetTime(now)
			}
			second := newModelRequestTPMTestContext()
			allowed, _, err = ReserveModelRequestTPM(second, 107, 100, 50)
			require.NoError(t, err)
			require.True(t, allowed)
			require.NoError(t, SettleModelRequestTPM(second, 40, 10))
			require.NoError(t, SettleModelRequestTPM(first, 30, 10))
			require.NoError(t, SettleModelRequestTPM(first, 30, 10))
			allowed, _, err = ReserveModelRequestTPM(newModelRequestTPMTestContext(), 107, 100, 11)
			require.NoError(t, err)
			assert.False(t, allowed)
			allowed, _, err = ReserveModelRequestTPM(newModelRequestTPMTestContext(), 107, 100, 10)
			require.NoError(t, err)
			assert.True(t, allowed)
		})
	}
}

func TestCountRequestTokenRunsWhenExplicitlyCalledForTPM(t *testing.T) {
	gin.SetMode(gin.TestMode)
	previousCountToken := constant.CountToken
	constant.CountToken = false
	t.Cleanup(func() {
		constant.CountToken = previousCountToken
	})
	ctx := newModelRequestTPMTestContext()
	common.SetContextKey(ctx, constant.ContextKeyOriginalModel, "test-model")
	meta := &types.TokenCountMeta{
		TokenType:   types.TokenTypeTextNumber,
		CombineText: "hello",
	}
	info := &relaycommon.RelayInfo{RelayFormat: types.RelayFormatClaude}

	tokens, err := CountRequestToken(ctx, meta, info)

	require.NoError(t, err)
	assert.Equal(t, 5, tokens)
}
