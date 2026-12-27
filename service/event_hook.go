package service

import (
	"context"
	"math/rand/v2"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/go-redis/redis/v8"
	"github.com/tidwall/gjson"
)

type errorSubscription struct {
	endpoint model.HookEndpoint
	filters  model.HookFilters
}

var errorHooks atomic.Pointer[map[string]errorSubscription]
var hookRefreshMu sync.Mutex

func refreshErrorHooks() error {
	hookRefreshMu.Lock()
	defer hookRefreshMu.Unlock()
	var endpoints []model.HookEndpoint
	if err := model.DB.Where(&model.HookEndpoint{Enabled: true, Errors: true}).Find(&endpoints).Error; err != nil {
		return err
	}
	subs := make(map[string]errorSubscription, len(endpoints))
	for _, ep := range endpoints {
		f, valid := ep.ParseFilters()
		if !valid {
			common.SysError(common.LogText("ignoring invalid error hook configuration %s", ep.ID))
			continue
		}
		subs[ep.ID] = errorSubscription{ep, f}
	}
	errorHooks.Store(&subs)
	return nil
}

func hookChangeTopic() string {
	return "new-api:event-hooks:" + strconv.Itoa(common.RDB.Options().DB)
}

func NotifyHookChange() {
	if err := refreshErrorHooks(); err != nil {
		common.SysError("event hook subscription refresh failed")
	}
	if common.RedisEnabled && common.RDB != nil {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if err := common.RDB.Publish(ctx, hookChangeTopic(), "refresh").Err(); err != nil {
			common.SysError("event hook change notification failed")
		}
	}
}

type errorHookData struct {
	RequestID  string `json:"request_id"`
	UserID     int    `json:"user_id,omitempty"`
	ChannelID  int    `json:"channel_id,omitempty"`
	Model      string `json:"model,omitempty"`
	StatusCode int    `json:"status_code,omitempty"`
	ErrorCode  string `json:"error_code,omitempty"`
	Stage      string `json:"failure_stage,omitempty"`
	Attempt    int    `json:"attempt,omitempty"`
	TaskID     string `json:"task_id,omitempty"`
}

type hookSender func(context.Context, model.HookEndpoint, model.HookEvent) (int, string)

type errorDelivery struct {
	target  model.HookTarget
	event   model.HookEvent
	attempt int
}

// Both ready jobs and delayed retries count toward the same memory limit.
type errorQueue struct {
	ready   chan errorDelivery
	slots   chan struct{}
	dropped atomic.Int64
}

func (q *errorQueue) enqueue(log *model.Log) {
	subs := errorHooks.Load()
	if subs == nil || len(*subs) == 0 {
		return
	}
	var event model.HookEvent
	for _, sub := range *subs {
		f := sub.filters
		if (len(f.Channels) > 0 && !slices.Contains(f.Channels, log.ChannelId)) ||
			(len(f.Models) > 0 && !slices.Contains(f.Models, log.ModelName)) ||
			(len(f.StatusCodes) > 0 && !slices.Contains(f.StatusCodes, log.StatusCode)) {
			continue
		}
		select {
		case q.slots <- struct{}{}:
		default:
			q.dropped.Add(1)
			continue
		}
		if event.ID == "" {
			data := errorHookData{RequestID: log.RequestId, UserID: log.UserId, ChannelID: log.ChannelId, Model: log.ModelName, StatusCode: log.StatusCode,
				ErrorCode: gjson.Get(log.Other, "error_code").String(), TaskID: gjson.Get(log.Other, "task_id").String(),
				Stage: gjson.Get(log.Other, "admin_info.failure_stage").String(), Attempt: int(gjson.Get(log.Other, "admin_info.attempt").Int())}
			var err error
			event, err = model.NewHook(model.HookRequestError, "", log.CreatedAt, data, false)
			if err != nil {
				<-q.slots
				q.dropped.Add(1)
				return
			}
		}
		q.ready <- errorDelivery{target: model.HookTarget{ID: sub.endpoint.ID, Revision: sub.endpoint.ErrorRevision}, event: event}
	}
}

func (q *errorQueue) run(ctx context.Context, send hookSender) {
	for {
		select {
		case <-ctx.Done():
			return
		case job := <-q.ready:
			subs := errorHooks.Load()
			sub, ok := (*subs)[job.target.ID]
			if !ok || sub.endpoint.ErrorRevision != job.target.Revision {
				<-q.slots
				continue
			}
			code, _ := send(ctx, sub.endpoint, job.event)
			job.attempt++
			if retryableHookStatus(code) && job.attempt <= 2 && ctx.Err() == nil {
				delay := time.Second
				if job.attempt == 2 {
					delay = 5 * time.Second
				}
				time.AfterFunc(delay, func() {
					select {
					case <-ctx.Done():
						<-q.slots
					case q.ready <- job:
					}
				})
				continue
			}
			if code < 200 || code >= 300 {
				q.dropped.Add(1)
			}
			<-q.slots
		}
	}
}

func StartEventHooks() func(context.Context) {
	ctx, cancel := context.WithCancel(context.Background())
	queue := &errorQueue{ready: make(chan errorDelivery, 2048), slots: make(chan struct{}, 2048)}
	var changes <-chan *redis.Message
	var subscriber *redis.PubSub
	if common.RedisEnabled && common.RDB != nil {
		subscriber = common.RDB.Subscribe(ctx, hookChangeTopic())
		changes = subscriber.Channel()
	}
	if err := refreshErrorHooks(); err != nil {
		common.SysError("event hook subscription refresh failed")
	}
	model.ErrorLogWritten = queue.enqueue
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() { queue.run(ctx, SendHook) })
	}
	wg.Go(func() {
		refresh := time.NewTicker(10 * time.Second)
		defer refresh.Stop()
		if subscriber != nil {
			defer subscriber.Close()
		}
		for {
			select {
			case <-ctx.Done():
				return
			case _, ok := <-changes:
				if !ok {
					changes = nil
					continue
				}
			case <-refresh.C:
				if n := queue.dropped.Swap(0); n > 0 {
					common.SysError(common.LogText("dropped %d error hook deliveries", n))
				}
			}
			if err := refreshErrorHooks(); err != nil {
				common.SysError("event hook subscription refresh failed")
			}
		}
	})
	wg.Go(func() {
		scan := time.NewTicker(time.Second)
		defer scan.Stop()
		cleanup := time.NewTicker(10 * time.Minute)
		defer cleanup.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-scan.C:
				if err := model.DispatchTopUpHooks(ctx); err != nil && ctx.Err() == nil {
					common.SysError(common.LogText("top-up hook recovery failed, pending receipts will be retried: %v", err))
				}
			case <-cleanup.C:
				if err := model.CleanHookHistory(time.Now().Add(-14 * 24 * time.Hour).Unix()); err != nil {
					common.SysError("event hook cleanup failed")
				}
			}
		}
	})
	wg.Go(func() { runHookLane(ctx, model.HookTopUp) })
	return func(deadline context.Context) {
		cancel()
		done := make(chan struct{})
		go func() { wg.Wait(); close(done) }()
		select {
		case <-done:
		case <-deadline.Done():
			common.SysError("event hook shutdown timed out")
		}
	}
}

func runHookLane(ctx context.Context, kind string) {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	active := make(chan string, 8)
	busy := map[string]bool{}
	for {
		select {
		case <-ctx.Done():
			for len(busy) > 0 {
				delete(busy, <-active)
			}
			return
		case id := <-active:
			delete(busy, id)
		case <-tick.C:
			if len(busy) >= cap(active) {
				continue
			}
			var occupied []string
			for id := range busy {
				occupied = append(occupied, id)
			}
			jobs, err := model.DueHooks(kind, time.Now().Unix(), occupied...)
			if err != nil {
				common.SysError("event hook queue read failed")
				continue
			}
			grouped := make(map[string][]model.HookDelivery)
			for _, job := range jobs {
				grouped[job.EndpointID] = append(grouped[job.EndpointID], job)
			}
			for _, job := range jobs {
				if busy[job.EndpointID] {
					continue
				}
				busy[job.EndpointID] = true
				go func() {
					defer func() { active <- job.EndpointID }()
					for _, item := range grouped[job.EndpointID] {
						if ctx.Err() != nil {
							break
						}
						if err := deliverHook(ctx, item, SendHook); err != nil {
							common.SysError("event hook delivery storage failed")
							break
						}
					}
				}()
				if len(busy) >= cap(active) {
					break
				}
			}
		}
	}
}

func deliverHook(ctx context.Context, job model.HookDelivery, send hookSender) error {
	ep, event, claimed, err := model.ClaimHook(&job, time.Now().Unix())
	if err != nil || !claimed {
		return err
	}
	start := time.Now()
	// Stop claiming new jobs on shutdown, but let an in-flight request finish
	// within SendHook's timeout and persist even a last-moment 2xx.
	code, failure := send(context.WithoutCancel(ctx), ep, event)
	now := time.Now()
	status, next := hookResult(code, job.Attempts+1, now.Unix())
	return model.FinishHook(job, status, next, code, failure, now.Sub(start).Milliseconds())
}

func retryableHookStatus(code int) bool {
	return code == 0 || code == 408 || code == 429 || code >= 500
}

func hookResult(code, attempt int, now int64) (string, int64) {
	if code >= 200 && code < 300 {
		return "delivered", 0
	}
	delays := []int64{30, 120, 600, 3600, 21600}
	if attempt > len(delays) || !retryableHookStatus(code) {
		return "failed", 0
	}
	delay := delays[attempt-1]
	return "pending", now + delay + rand.Int64N(delay/10+1)
}
