package channelcapacity

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/go-redis/redis/v8"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAdmissionIsAtomicAndDeniedRequestsDoNotConsumeCapacity(t *testing.T) {
	for _, shared := range []bool{false, true} {
		t.Run(map[bool]string{false: "memory", true: "redis"}[shared], func(t *testing.T) {
			now := time.Unix(120, 0)
			limiter := NewMemoryLimiter()
			if shared {
				server := miniredis.RunT(t)
				server.SetTime(now)
				client := redis.NewClient(&redis.Options{Addr: server.Addr()})
				t.Cleanup(func() { require.NoError(t, client.Close()) })
				limiter = NewRedisLimiter(client)
			}
			ctx := context.Background()
			key := Key{ChannelID: 1, Model: "public-model"}
			decision, err := limiter.Acquire(ctx, key, Limits{RPM: 2, TPM: 10}, 11, now)
			require.NoError(t, err)
			assert.False(t, decision.Allowed)
			assert.False(t, decision.RPMLimited)
			assert.True(t, decision.TPMLimited)
			var admitted atomic.Int32
			var wg sync.WaitGroup
			for range 4 {
				wg.Go(func() {
					result, acquireErr := limiter.Acquire(ctx, key, Limits{RPM: 2, TPM: 10}, 5, now)
					assert.NoError(t, acquireErr)
					if result.Allowed {
						admitted.Add(1)
					}
				})
			}
			wg.Wait()
			assert.Equal(t, int32(2), admitted.Load())
			decision, err = limiter.Acquire(ctx, key, Limits{RPM: 2, TPM: 10}, 1, now)
			require.NoError(t, err)
			assert.False(t, decision.Allowed)
			assert.Equal(t, time.Minute, decision.RetryAfter)
			assert.True(t, decision.RPMLimited)
			assert.True(t, decision.TPMLimited)
			decision, err = limiter.Acquire(ctx, key, Limits{RPM: 2, TPM: 10}, 0, now)
			require.NoError(t, err)
			assert.True(t, decision.RPMLimited)
			assert.False(t, decision.TPMLimited)
			decision, err = limiter.Acquire(ctx, Key{ChannelID: 2, Model: key.Model}, Limits{RPM: 2, TPM: 10}, 5, now)
			require.NoError(t, err)
			assert.True(t, decision.Allowed)
		})
	}
}

func TestRedisCapacitySharesServerTimeAcrossMinuteBoundary(t *testing.T) {
	server := miniredis.RunT(t)
	server.SetTime(time.Unix(179, 0))
	first := redis.NewClient(&redis.Options{Addr: server.Addr()})
	defer first.Close()
	second := redis.NewClient(&redis.Options{Addr: server.Addr()})
	defer second.Close()
	key := Key{ChannelID: 1, Model: "public-model"}
	decision, err := NewRedisLimiter(first).Acquire(context.Background(), key, Limits{RPM: 1}, 0, time.Unix(0, 0))
	require.NoError(t, err)
	assert.True(t, decision.Allowed)
	decision, err = NewRedisLimiter(second).Acquire(context.Background(), key, Limits{RPM: 1}, 0, time.Unix(9999, 0))
	require.NoError(t, err)
	assert.False(t, decision.Allowed)
	assert.Equal(t, time.Minute, decision.RetryAfter)
	server.SetTime(time.Unix(180, 0))
	decision, err = NewRedisLimiter(second).Acquire(context.Background(), key, Limits{RPM: 1}, 0, time.Unix(0, 0))
	require.NoError(t, err)
	assert.False(t, decision.Allowed)
	assert.Equal(t, 59*time.Second, decision.RetryAfter)
	server.SetTime(time.Unix(239, 0))
	decision, err = NewRedisLimiter(second).Acquire(t.Context(), key, Limits{RPM: 1}, 0, time.Time{})
	require.NoError(t, err)
	assert.True(t, decision.Allowed)
}

func TestRollingUsageSettlementAndRelease(t *testing.T) {
	for _, shared := range []bool{false, true} {
		t.Run(map[bool]string{false: "memory", true: "redis"}[shared], func(t *testing.T) {
			now := time.Unix(179, 0)
			l := NewMemoryLimiter()
			if shared {
				server := miniredis.RunT(t)
				client := redis.NewClient(&redis.Options{Addr: server.Addr()})
				t.Cleanup(func() { require.NoError(t, client.Close()) })
				l = NewRedisLimiter(client)
				server.SetTime(now)
				// Drive the actual server clock independently of the caller's time.
				testRollingUsage(t, l, server.SetTime, now)
				return
			}
			testRollingUsage(t, l, func(time.Time) {}, now)
		})
	}
}

func testRollingUsage(t *testing.T, l *Limiter, setClock func(time.Time), start time.Time) {
	key := Key{ChannelID: 77, Model: "chat"}
	limits := Limits{RPM: 3, TPM: 100}
	reserve := func(offset time.Duration, n int64) Decision {
		now := start.Add(offset)
		setClock(now)
		d, err := l.Acquire(t.Context(), key, limits, n, now)
		require.NoError(t, err)
		return d
	}
	first := reserve(0, 30)
	require.True(t, first.Allowed)
	second := reserve(10*time.Second, 60)
	require.True(t, second.Allowed)
	blocked := reserve(20*time.Second, 50)
	require.False(t, blocked.Allowed)
	assert.Equal(t, 50*time.Second, blocked.RetryAfter)
	now := start.Add(20 * time.Second)
	require.NoError(t, second.Reservation.Settle(10, now))
	require.NoError(t, second.Reservation.Settle(80, now))
	third := reserve(20*time.Second, 60)
	require.True(t, third.Allowed)
	snapshot := func(now time.Time) Snapshot {
		setClock(now)
		got, err := l.Snapshots(t.Context(), []string{key.Subject()}, now)
		require.NoError(t, err)
		return got[key.Subject()]
	}
	assert.Equal(t, Snapshot{RPM: 3, TPM: 100, Reserved: 90, RPMNext: 40, TPMNext: 40}, snapshot(now))
	require.NoError(t, third.Reservation.Cancel(now))
	require.NoError(t, third.Reservation.Settle(90, now))
	assert.Equal(t, Snapshot{RPM: 2, TPM: 40, Reserved: 30, RPMNext: 40, TPMNext: 40}, snapshot(now))
	d := reserve(time.Minute-time.Millisecond, 61)
	assert.False(t, d.Allowed)
	assert.Equal(t, time.Millisecond, d.RetryAfter)
	now = start.Add(time.Minute)
	assert.Equal(t, Snapshot{RPM: 1, TPM: 10, RPMNext: 10, TPMNext: 20}, snapshot(now))
	require.NoError(t, first.Reservation.Settle(40, now))
	assert.Equal(t, Snapshot{RPM: 1, TPM: 50, RPMNext: 10, TPMNext: 20}, snapshot(now))
	assert.Equal(t, Snapshot{}, snapshot(now.Add(time.Minute)))
}

func TestRollingLimitsPreserveLargeTokenCounts(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	t.Cleanup(func() { require.NoError(t, client.Close()) })
	for _, l := range []*Limiter{NewMemoryLimiter(), NewRedisLimiter(client)} {
		now := time.Now()
		d, err := l.Reserve(t.Context(), "large", Limits{TPM: MaxLimit}, MaxLimit, now)
		require.NoError(t, err)
		require.True(t, d.Allowed)
		require.NoError(t, d.Reservation.Settle(1, now))
		d, err = l.Reserve(t.Context(), "large", Limits{TPM: MaxLimit}, MaxLimit-1, now)
		require.NoError(t, err)
		assert.True(t, d.Allowed)
		d, err = l.Reserve(t.Context(), "large", Limits{TPM: MaxLimit}, 1, now)
		require.NoError(t, err)
		assert.False(t, d.Allowed)
	}
}
