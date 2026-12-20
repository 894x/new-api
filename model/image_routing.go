package model

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/samber/hot"
)

type ImageHistoryScope struct {
	Group, Model, Path string
	UserID             int
}

type imageHistoryMetrics = map[int]*VideoChannelMetrics

var imageHistoryCache = hot.NewHotCache[ImageHistoryScope, imageHistoryMetrics](hot.LRU, 512).
	WithTTL(5 * time.Second).Build()

// Cache only aggregates. Concurrent requests for the same route share one
// bounded lookup, including when the primary and log databases are separate.
func ImageMetrics(scope ImageHistoryScope) (imageHistoryMetrics, error) {
	if !common.MemoryCacheEnabled {
		return scope.metrics()
	}
	metrics, _, err := imageHistoryCache.GetWithLoaders(scope, func(keys []ImageHistoryScope) (map[ImageHistoryScope]imageHistoryMetrics, error) {
		results := make(map[ImageHistoryScope]imageHistoryMetrics, len(keys))
		for _, key := range keys {
			value, err := key.metrics()
			if err != nil {
				return nil, err
			}
			results[key] = value
		}
		return results, nil
	})
	return metrics, err
}

type imageHistoryLog struct {
	Path   string `json:"request_path"`
	TaskID string `json:"task_id"`
	IsTask bool   `json:"is_task"`
	Stream struct {
		Status    string `json:"status"`
		EndReason string `json:"end_reason"`
	} `json:"stream_status"`
	Admin struct {
		Channels []string                     `json:"use_channel"`
		Retries  *int                         `json:"upstream_retry_count"`
		Stage    string                       `json:"failure_stage"`
		Timing   common.RequestTimingSnapshot `json:"request_timing"`
	} `json:"admin_info"`
}

func (scope ImageHistoryScope) metrics() (imageHistoryMetrics, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	now := time.Now().Unix()
	since := now - DefaultVideoWindowMinutes*60
	order := "created_at DESC, id DESC"
	if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		order = clickHouseLogOrder("")
	}
	query := LOG_DB.WithContext(ctx).Model(&Log{}).
		Select("user_id, channel_id, created_at, type, status_code, use_time, other").
		Where(map[string]any{"group": scope.Group, "model_name": scope.Model}).
		Where("created_at BETWEEN ? AND ? AND channel_id > 0 AND type IN ?", since, now, []int{LogTypeConsume, LogTypeError}).
		Where("other LIKE ?", "%"+scope.Path+"%")
	if scope.UserID > 0 {
		query = query.Where("user_id = ?", scope.UserID)
	}
	// Limit the amount of log JSON read and keep task lookups below SQLite's
	// bind limit. Validate the actual path after the coarse database filter.
	var logs []Log
	if err := query.Order(order).Limit(500).Find(&logs).Error; err != nil {
		return nil, err
	}
	rows := make([]VideoRouteAttempt, 0, len(logs))
	type taskKey struct {
		id            string
		user, channel int
	}
	tasks := make(map[taskKey]struct{})
	var ids []string
	for _, log := range logs {
		var data imageHistoryLog
		if common.UnmarshalJsonStr(log.Other, &data) != nil || data.Path != scope.Path {
			continue
		}
		if log.Type == LogTypeConsume && (data.IsTask || data.TaskID != "") {
			if data.TaskID != "" {
				tasks[taskKey{data.TaskID, log.UserId, log.ChannelId}] = struct{}{}
				ids = append(ids, data.TaskID)
			}
			continue
		}
		if data.Stream.EndReason == "client_gone" || data.Stream.EndReason == "handler_stop" || data.Stream.EndReason == "ping_fail" {
			continue
		}
		if log.Type == LogTypeError && data.Admin.Stage != "" && data.Admin.Stage != "relay_attempt" {
			continue
		}
		status := log.StatusCode
		if status == 0 {
			status = recordedLogStatusCode(log.Other)
		}
		if status >= 400 && status < 500 && status != 408 && status != 429 {
			continue
		}
		success := log.Type == LogTypeConsume && status < 400 && data.Stream.Status != "error"
		timing := data.Admin.Timing
		// A local capacity skip adds a channel to the trail without a dispatch.
		retried := len(data.Admin.Channels) > 1
		if data.Admin.Retries != nil {
			retried = *data.Admin.Retries > 0
		}
		var elapsed int64
		switch {
		case timing.UpstreamRetryStartedAtMs > 0 && timing.RequestCompletedAtMs > timing.UpstreamRetryStartedAtMs:
			elapsed = timing.RequestCompletedAtMs - timing.UpstreamRetryStartedAtMs
		case retried || timing.UpstreamRetryStartedAtMs > 0:
			// Older retry logs only time the whole request. Preserve the
			// outcome without charging earlier failures to the final channel.
		case timing.UpstreamRequestStartedAtMs > 0 && timing.RequestCompletedAtMs > timing.UpstreamRequestStartedAtMs:
			elapsed = timing.RequestCompletedAtMs - timing.UpstreamRequestStartedAtMs
		default:
			elapsed = int64(log.UseTime) * 1000
		}
		end := log.CreatedAt * 1000
		rows = append(rows, VideoRouteAttempt{ChannelID: log.ChannelId, StartedMS: end - elapsed, FinishedMS: end, Success: success})
	}
	// Task consumption is recorded at submission. Only the terminal task
	// establishes success or failure, even if multiple logs refer to it.
	if len(ids) > 0 {
		var completed []Task
		err := DB.WithContext(ctx).Select("task_id, user_id, channel_id, status, submit_time, finish_time").
			Where("task_id IN ? AND status IN ?", ids, []TaskStatus{TaskStatusSuccess, TaskStatusFailure}).
			Where(map[string]any{"group": scope.Group}).Where("finish_time BETWEEN ? AND ?", since, now).
			Find(&completed).Error
		if err != nil {
			return nil, err
		}
		for _, task := range completed {
			key := taskKey{task.TaskID, task.UserId, task.ChannelId}
			if _, ok := tasks[key]; !ok {
				continue
			}
			delete(tasks, key)
			rows = append(rows, VideoRouteAttempt{ChannelID: task.ChannelId, StartedMS: task.SubmitTime * 1000,
				FinishedMS: task.FinishTime * 1000, Success: task.Status == TaskStatusSuccess})
		}
		slices.SortStableFunc(rows, func(a, b VideoRouteAttempt) int { return cmp.Compare(b.FinishedMS, a.FinishedMS) })
	}
	metrics := make(imageHistoryMetrics)
	aggregateMediaMetrics(metrics, rows, nil)
	return metrics, nil
}
