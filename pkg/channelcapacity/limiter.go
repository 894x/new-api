// Package channelcapacity tracks admissions and token usage over the last 60 seconds.
package channelcapacity

import (
	"container/list"
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/go-redis/redis/v8"
)

const MaxLimit int64 = 1<<53 - 1

type Key struct {
	ChannelID int
	Model     string
}

func (k Key) Subject() string {
	return fmt.Sprintf("channel:%d:%s", k.ChannelID, base64.RawURLEncoding.EncodeToString([]byte(k.Model)))
}

type Limits struct{ RPM, TPM int64 }
type Decision struct {
	Allowed     bool
	RetryAfter  time.Duration
	RPMLimited  bool
	TPMLimited  bool
	Reservation *Reservation
}

// Snapshot reports total occupied capacity, including pending tokens.
type Snapshot struct {
	RPM      int64 `json:"rpm"`
	TPM      int64 `json:"tpm"`
	Reserved int64 `json:"reserved"`
	RPMNext  int64 `json:"rpm_next"`
	TPMNext  int64 `json:"tpm_next"`
}

type Limiter struct {
	mu        sync.Mutex
	windows   map[string]*window
	cleanupAt int64
	redis     redis.UniversalClient
}

func NewMemoryLimiter() *Limiter { return &Limiter{windows: make(map[string]*window)} }

func NewRedisLimiter(client redis.UniversalClient) *Limiter {
	if c, ok := client.(*redis.Client); ok && c == nil {
		return &Limiter{}
	}
	return &Limiter{redis: client}
}

func (l *Limiter) Acquire(ctx context.Context, key Key, limits Limits, tokens int64, now time.Time) (Decision, error) {
	if key.ChannelID <= 0 || strings.TrimSpace(key.Model) == "" {
		return Decision{}, errors.New("invalid channel capacity key")
	}
	return l.Reserve(ctx, key.Subject(), limits, tokens, now)
}

// Reserve checks both budgets in one operation. A zero limit disables that counter.
func (l *Limiter) Reserve(ctx context.Context, subject string, limits Limits, tokens int64, now time.Time) (Decision, error) {
	if err := ctx.Err(); err != nil {
		return Decision{}, err
	}
	if subject == "" || limits.RPM < 0 || limits.TPM < 0 || limits.RPM > MaxLimit || limits.TPM > MaxLimit || tokens < 0 || tokens > MaxLimit+1 {
		return Decision{}, errors.New("invalid capacity reservation")
	}
	if limits.RPM == 0 && limits.TPM == 0 {
		return Decision{Allowed: true}, nil
	}
	if limits.TPM == 0 {
		tokens = 0
	}
	r := &Reservation{limiter: l, subject: subject, id: rand.Text(), trackTokens: limits.TPM > 0}
	var d Decision
	if l.redis != nil {
		values, err := rollingScript.Run(ctx, l.redis, redisKeys(subject), "reserve", r.id, limits.RPM, limits.TPM, tokens).Int64Slice()
		if err != nil {
			return Decision{}, err
		}
		if len(values) != 3 {
			return Decision{}, errors.New("invalid Redis capacity response")
		}
		d = Decision{
			Allowed:    values[0] == 0 && values[1] == 0,
			RPMLimited: values[0] != 0,
			TPMLimited: values[1] != 0,
			RetryAfter: time.Duration(values[2]) * time.Millisecond,
		}
	} else {
		if l.windows == nil {
			return Decision{}, errors.New("capacity backend is unavailable")
		}
		l.mu.Lock()
		defer l.mu.Unlock()
		ms := now.UnixMilli()
		w := l.active(subject, ms)
		rpmWait := w.requests.wait(limits.RPM, 1, ms)
		tpmWait := w.tokens.wait(limits.TPM, tokens, ms)
		d = Decision{Allowed: rpmWait == 0 && tpmWait == 0, RPMLimited: rpmWait > 0, TPMLimited: tpmWait > 0, RetryAfter: max(rpmWait, tpmWait)}
		if d.Allowed {
			if limits.RPM > 0 {
				w.requests.add(r.id, ms, 1, false)
			}
			if tokens > 0 {
				w.tokens.add(r.id, ms, tokens, true)
			}
		}
	}
	if d.Allowed {
		d.Reservation = r
	}
	return d, nil
}

// Reservation identifies one attempt even when several arrive in the same millisecond.
type Reservation struct {
	mu                sync.Mutex
	limiter           *Limiter
	subject, id       string
	trackTokens, done bool
}

// Settle replaces only this reservation. Actual usage ages from completion,
// including for requests that took longer than a minute.
func (r *Reservation) Settle(actual int64, now time.Time) error {
	if r == nil || !r.trackTokens {
		return nil
	}
	if actual < 0 || actual > MaxLimit {
		return errors.New("invalid settled token count")
	}
	return r.finish(actual, false, now)
}

// Cancel releases both counters for an attempt rejected before dispatch.
func (r *Reservation) Cancel(now time.Time) error {
	if r == nil {
		return nil
	}
	return r.finish(0, true, now)
}

func (r *Reservation) finish(actual int64, cancelRequest bool, now time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.done {
		return nil
	}
	l := r.limiter
	if l.redis != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		op := "settle"
		if cancelRequest {
			op = "cancel"
		}
		if err := rollingScript.Run(ctx, l.redis, redisKeys(r.subject), op, r.id, 0, 0, actual).Err(); err != nil {
			return err
		}
	} else {
		l.mu.Lock()
		defer l.mu.Unlock()
		w := l.active(r.subject, now.UnixMilli())
		if cancelRequest {
			w.requests.remove(r.id)
		}
		w.tokens.remove(r.id)
		if actual > 0 {
			w.tokens.add(r.id, now.UnixMilli(), actual, false)
		}
	}
	r.done = true
	return nil
}

type window struct{ requests, tokens timeline }
type event struct {
	id              string
	expires, amount int64
	pending         bool
}
type timeline struct {
	entries         list.List
	byID            map[string]*list.Element
	total, reserved int64
}

func (t *timeline) add(id string, now, amount int64, pending bool) {
	if t.byID == nil {
		t.byID = make(map[string]*list.Element)
	}
	// Concurrent handlers may have sampled the clock before taking the lock.
	expires := now + 60000
	if tail := t.entries.Back(); tail != nil {
		expires = max(expires, tail.Value.(event).expires)
	}
	t.byID[id] = t.entries.PushBack(event{id, expires, amount, pending})
	t.total += amount
	if pending {
		t.reserved += amount
	}
}

func (t *timeline) remove(id string) {
	if elem := t.byID[id]; elem != nil {
		e := t.entries.Remove(elem).(event)
		delete(t.byID, id)
		t.total -= e.amount
		if e.pending {
			t.reserved -= e.amount
		}
	}
}

func (t *timeline) expire(now int64) {
	for t.entries.Len() > 0 {
		e := t.entries.Front().Value.(event)
		if e.expires > now {
			return
		}
		t.remove(e.id)
	}
}

func (t *timeline) next(now int64) int64 {
	if first := t.entries.Front(); first != nil {
		return (first.Value.(event).expires - now + 999) / 1000
	}
	return 0
}

func (t *timeline) wait(limit, requested, now int64) time.Duration {
	if limit == 0 || t.total <= limit-requested {
		return 0
	}
	if requested > limit {
		return time.Minute
	}
	remaining := t.total
	for item := t.entries.Front(); item != nil; item = item.Next() {
		e := item.Value.(event)
		remaining -= e.amount
		if remaining <= limit-requested {
			return time.Duration(e.expires-now) * time.Millisecond
		}
	}
	return time.Minute
}

// Caller holds l.mu. Periodically reclaim inactive subjects as well.
func (l *Limiter) active(subject string, now int64) *window {
	if now >= l.cleanupAt {
		for key, w := range l.windows {
			w.requests.expire(now)
			w.tokens.expire(now)
			if w.requests.total == 0 && w.tokens.total == 0 {
				delete(l.windows, key)
			}
		}
		l.cleanupAt = now + 60000
	}
	w := l.windows[subject]
	if w == nil {
		w = &window{}
		l.windows[subject] = w
	}
	w.requests.expire(now)
	w.tokens.expire(now)
	return w
}

func (l *Limiter) Snapshots(ctx context.Context, keys []string, now time.Time) (map[string]Snapshot, error) {
	if l.redis != nil {
		return l.redisSnapshots(ctx, keys)
	}
	if l.windows == nil {
		return nil, errors.New("capacity backend is unavailable")
	}
	out := make(map[string]Snapshot, len(keys))
	l.mu.Lock()
	defer l.mu.Unlock()
	ms := now.UnixMilli()
	for _, k := range keys {
		w := l.windows[k]
		if w == nil {
			out[k] = Snapshot{}
			continue
		}
		w.requests.expire(ms)
		w.tokens.expire(ms)
		out[k] = Snapshot{RPM: w.requests.total, TPM: w.tokens.total, Reserved: w.tokens.reserved, RPMNext: w.requests.next(ms), TPMNext: w.tokens.next(ms)}
	}
	return out, nil
}
