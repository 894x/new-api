package model

import (
	"context"
	"crypto/sha256"
	"fmt"
	"maps"
	"math"
	"slices"
	"time"

	"github.com/QuantumNous/new-api/common"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/types"
	"github.com/tidwall/gjson"
	"gorm.io/gorm"
)

// VideoRouteSnapshot follows a task across restarts and deferred submission.
// It is private. Only the administrator log receives the routing decision.
type VideoRouteSnapshot struct {
	AttemptID        int64          `json:"attempt_id"`
	Scope            VideoPoolScope `json:"scope"`
	Requested        string         `json:"requested,omitempty"`
	Resolution       string         `json:"resolution"`
	Inherited        bool           `json:"inherited"`
	Mode             string         `json:"mode"`
	Reason           string         `json:"reason"`
	RequestedSeconds float64        `json:"requested_seconds,omitempty"`
	// Freeze the ranking inputs used for this choice. The live observation
	// window or the editor's target may change before the task settles.
	TargetSecondsPerSecond float64 `json:"target_seconds_per_second,omitempty"`
	SecondsPerSecond       float64 `json:"seconds_per_second,omitempty"`
	Score                  float64 `json:"score,omitempty"`
	Samples                int     `json:"samples,omitempty"`
}

func (scope VideoPoolScope) MetricKey(resolution string) string {
	key := fmt.Sprintf("%d\x00%d\x00%s\x00%s\x00%s", scope.UserID, scope.ServiceTypeID, scope.RoutingGroup, scope.Model, resolution)
	return fmt.Sprintf("%x", sha256.Sum256([]byte(key)))
}

// One row per upstream attempt, from admission until the terminal task CAS.
// No prompt, upstream payload, credential or private task identifier is stored.
type VideoRouteAttempt struct {
	ID            int64   `json:"-" gorm:"primaryKey"`
	PoolKey       string  `json:"-" gorm:"type:varchar(64);not null;index:idx_video_window,priority:1"`
	ChannelID     int     `json:"channel_id"`
	TaskRowID     int64   `json:"-"`
	StartedMS     int64   `json:"started_ms" gorm:"index"`
	ProcessingMS  int64   `json:"processing_ms"`
	AcceptedMS    int64   `json:"accepted_ms"`
	FinishedMS    int64   `json:"finished_ms" gorm:"not null;index:idx_video_window,priority:2"`
	Success       bool    `json:"success"`
	OutputSeconds float64 `json:"output_seconds"`
	Estimated     bool    `json:"estimated"`
}

// Probe the task primary key for each active reservation. Avoid scanning the
// entire task table to materialize every outstanding job on every selection.
func unfinishedVideoTask(tx *gorm.DB) *gorm.DB {
	return tx.Session(&gorm.Session{NewDB: true}).Model(&Task{}).Select("1").
		Where("id = video_route_attempts.task_row_id AND status NOT IN ?", []string{TaskStatusSuccess, TaskStatusFailure})
}

// An interrupted HTTP submission has no durable task. Bound its lease without
// dropping real, long-running tasks. Check their actual state so a missed
// observation can never block capacity after completion or task deletion.
func activeVideoAttempts(tx *gorm.DB, now int64) *gorm.DB {
	return tx.Model(&VideoRouteAttempt{}).Where("finished_ms = 0").
		Where("(task_row_id = 0 AND started_ms > ?) OR EXISTS (?)", now-time.Hour.Milliseconds(), unfinishedVideoTask(tx))
}

func ReserveVideoAttempt(attempt *VideoRouteAttempt, pool *VideoRoutingPool) error {
	if pool == nil || pool.MaxConcurrent == 0 {
		return DB.Create(attempt).Error
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		// Insert first to take SQLite's writer lock before reading. On server
		// engines the pool row serializes the count across all gateway replicas.
		if err := tx.Create(attempt).Error; err != nil {
			return err
		}
		var current VideoRoutingPool
		if err := lockForUpdate(tx).Select("id", "revision").Where("id = ? AND revision = ?", pool.ID, pool.Revision).Take(&current).Error; err != nil {
			return err
		}
		var count int64
		if err := activeVideoAttempts(tx, attempt.StartedMS).Where("pool_key = ?", attempt.PoolKey).Count(&count).Error; err != nil {
			return err
		}
		if count > int64(pool.MaxConcurrent) {
			return ErrVideoPoolBusy
		}
		return nil
	})
}

func CloseVideoSubmission(id int64, failed bool, now int64) {
	if id == 0 {
		return
	}
	query := DB.Where("id = ? AND task_row_id = 0 AND finished_ms = 0", id)
	var err error
	if failed {
		err = query.Model(&VideoRouteAttempt{}).Update("finished_ms", now).Error
	} else {
		err = query.Delete(&VideoRouteAttempt{}).Error
	}
	if err != nil {
		common.SysError(common.LogText("close video routing attempt: %s", err.Error()))
	}
}

// A local asset rejection can finish a durable job before any provider call.
func (t *Task) recordPendingVideoRouting(dispatched bool) {
	route := t.PrivateData.VideoRouting
	if route == nil || route.AttemptID == 0 {
		return
	}
	if t.Status == TaskStatusFailure && !dispatched {
		if err := DB.Where("id = ? AND finished_ms = 0 AND (task_row_id = 0 OR task_row_id = ?)", route.AttemptID, t.ID).Delete(&VideoRouteAttempt{}).Error; err != nil {
			common.SysError(common.LogText("release video preparation slot: %s", err.Error()))
		}
		return
	}
	t.RecordVideoRouting(time.Now().UnixMilli())
}

// A failed metrics write must never roll back successful provider work or billing.
func (t *Task) RecordVideoRouting(now int64) {
	route := t.PrivateData.VideoRouting
	if route == nil || route.AttemptID == 0 {
		return
	}
	updates := map[string]any{"task_row_id": t.ID, "pool_key": route.Scope.MetricKey(route.Resolution)}
	terminal := t.Status == TaskStatusSuccess || t.Status == TaskStatusFailure
	if terminal {
		updates["finished_ms"] = now
		updates["success"] = t.Status == TaskStatusSuccess
		if t.Status == TaskStatusSuccess {
			if t.StartTime > 0 && t.StartTime <= now/1000 {
				updates["processing_ms"] = t.StartTime * 1000
			}
			seconds, estimated := t.VideoOutputSeconds()
			updates["output_seconds"], updates["estimated"] = seconds, estimated
		}
	} else if t.PrivateData.PendingSubmission == nil {
		updates["accepted_ms"] = now
	}
	if err := DB.Model(&VideoRouteAttempt{}).Where("id = ? AND finished_ms = 0 AND (task_row_id = 0 OR task_row_id = ?)", route.AttemptID, t.ID).Updates(updates).Error; err != nil {
		common.SysError(common.LogText("record video routing observation: %s", err.Error()))
	}
}

// Only output duration is meaningful for speed. Never use total/input seconds,
// reserved billing duration, or a provider's automatic-duration sentinel.
func (t *Task) VideoOutputSeconds() (float64, bool) {
	valid := func(v float64) bool { return v >= 0.001 && v <= relaycommon.MaxTaskDurationSeconds }
	if usage := t.PrivateData.Usage; usage != nil && usage.Kind == types.TaskUsageKindVideoDuration && usage.Unit == types.TaskUsageUnitSecond {
		if valid(usage.Output) {
			return usage.Output, false
		}
		return 0, false
	}
	for _, path := range []string{"usage.output_video_duration", "output.duration", "output.duration_seconds", "content.duration", "result.duration", "data.duration", "data.seconds", "duration", "seconds", "video_duration", "usage.duration"} {
		value := gjson.GetBytes(t.Data, path)
		if !value.Exists() || value.Type == gjson.Null {
			continue
		}
		if (value.Type == gjson.Number || value.Type == gjson.String) && valid(value.Float()) {
			return value.Float(), false
		}
		return 0, false
	}
	if route := t.PrivateData.VideoRouting; route != nil && valid(route.RequestedSeconds) {
		return route.RequestedSeconds, true
	}
	return 0, false
}

type VideoChannelMetrics struct {
	ChannelID           int     `json:"channel_id"`
	Active              int     `json:"active"`
	Successes           int     `json:"successes"`
	Failures            int     `json:"failures"`
	Samples             int     `json:"samples"`
	EstimatedSamples    int     `json:"estimated_samples"`
	SecondsPerSecond    float64 `json:"seconds_per_second"`
	QueueSamples        int     `json:"queue_samples"`
	AverageQueueSeconds float64 `json:"average_queue_seconds"`
	TimedSuccesses      int     `json:"timed_successes"`
	AverageSeconds      float64 `json:"average_seconds"`
	ConsecutiveFailures int     `json:"consecutive_failures"`
	LastFailureMS       int64   `json:"last_failure_ms"`
	CooldownUntilMS     int64   `json:"cooldown_until_ms,omitempty"`
}

const VideoWindowLimit = 5000

type VideoHistoryBucket struct {
	Successes int `json:"successes"`
	Failures  int `json:"failures"`
}

type VideoChannelHistory struct {
	ChannelID      int                          `json:"channel_id"`
	Active         int                          `json:"active"`
	AverageSeconds *float64                     `json:"average_seconds,omitempty"`
	Buckets        map[int64]VideoHistoryBucket `json:"buckets" gorm:"-"`
}

type VideoPoolHistory struct {
	Start     int64                 `json:"start"`
	Truncated bool                  `json:"truncated"`
	Channels  []VideoChannelHistory `json:"channels"`
}

// Video routing records belong to a pool owner, not to the channel globally.
// Group by completion time across its resolutions. Pending jobs never affect reliability.
func ReadVideoPoolHistory(ctx context.Context, scope VideoPoolScope, resolution string, now time.Time) (VideoPoolHistory, error) {
	if !scope.Valid() || resolution != "" && !ValidVideoResolution(resolution) {
		return VideoPoolHistory{}, ErrInvalidRoutingPool
	}
	tiers := VideoResolutions()
	if resolution != "" {
		tiers = []string{resolution}
	}
	keys := make([]string, len(tiers))
	for i, tier := range tiers {
		keys[i] = scope.MetricKey(tier)
	}
	start := (now.Unix()/channelWindowSeconds - 95) * channelWindowSeconds
	db := DB.WithContext(ctx)
	var active []VideoChannelHistory
	if err := activeVideoAttempts(db, now.UnixMilli()).Where("pool_key IN ?", keys).
		Select("channel_id, COUNT(*) AS active").Group("channel_id").Scan(&active).Error; err != nil {
		return VideoPoolHistory{}, err
	}
	var rows []VideoRouteAttempt
	if err := db.Select("channel_id", "started_ms", "accepted_ms", "finished_ms", "success").
		Where("pool_key IN ? AND finished_ms BETWEEN ? AND ?", keys, start*1000, now.UnixMilli()).
		Order("finished_ms DESC, id DESC").Limit(VideoWindowLimit + 1).Find(&rows).Error; err != nil {
		return VideoPoolHistory{}, err
	}
	history := VideoPoolHistory{Start: start, Truncated: len(rows) > VideoWindowLimit}
	rows = rows[:min(len(rows), VideoWindowLimit)]
	metrics := make(map[int]*VideoChannelMetrics)
	for _, row := range active {
		metrics[row.ChannelID] = &VideoChannelMetrics{ChannelID: row.ChannelID, Active: row.Active}
	}
	aggregateMediaMetrics(metrics, rows, nil)
	history.Channels = make([]VideoChannelHistory, 0, len(metrics))
	buckets := make(map[int]map[int64]VideoHistoryBucket, len(metrics))
	for _, id := range slices.Sorted(maps.Keys(metrics)) {
		m := metrics[id]
		channel := VideoChannelHistory{ChannelID: id, Active: m.Active, Buckets: make(map[int64]VideoHistoryBucket)}
		if m.TimedSuccesses > 0 {
			channel.AverageSeconds = &m.AverageSeconds
		}
		buckets[id] = channel.Buckets
		history.Channels = append(history.Channels, channel)
	}
	for _, row := range rows {
		slot := (row.FinishedMS/1000 - start) / channelWindowSeconds
		bucket := buckets[row.ChannelID][slot]
		if row.Success {
			bucket.Successes++
		} else {
			bucket.Failures++
		}
		buckets[row.ChannelID][slot] = bucket
	}
	return history, nil
}

// Newest first, bounded even on busy routes. Each completed job has the same
// weight regardless of its duration. Unknown lengths still affect reliability.
func VideoMetrics(key string, now int64, pool *VideoRoutingPool) (map[int]*VideoChannelMetrics, int, error) {
	minutes := pool.SampleWindowMinutes()
	var active []struct {
		ChannelID int
		Active    int
	}
	if err := activeVideoAttempts(DB, now).Where("pool_key = ?", key).Select("channel_id, COUNT(*) AS active").Group("channel_id").Scan(&active).Error; err != nil {
		return nil, 0, err
	}
	total := 0
	metrics := make(map[int]*VideoChannelMetrics)
	for _, a := range active {
		metrics[a.ChannelID] = &VideoChannelMetrics{ChannelID: a.ChannelID, Active: a.Active}
		total += a.Active
	}
	window := int64(minutes) * time.Minute.Milliseconds()
	var cooldown int64
	if pool != nil && pool.FailureThreshold > 0 {
		cooldown = int64(pool.CooldownSeconds) * 1000
	}
	// A failure just inside the cooldown interval may have tripped the
	// threshold using samples that have since left the scoring window.
	var rows []VideoRouteAttempt
	if err := DB.Where("pool_key = ? AND finished_ms > 0 AND finished_ms BETWEEN ? AND ?", key, now-window-cooldown, now).
		Order("finished_ms DESC, id DESC").Limit(VideoWindowLimit).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	end := len(rows)
	for end > 0 && rows[end-1].FinishedMS < now-window {
		end--
	}
	aggregateMediaMetrics(metrics, rows[:end], pool)
	if cooldown > 0 {
		// Replay in completion order. A success ends the streak but cannot
		// cancel a cooldown already triggered by earlier concurrent jobs.
		streaks := make(map[int][]int64)
		for _, row := range slices.Backward(rows) {
			if row.Success {
				delete(streaks, row.ChannelID)
				continue
			}
			failures := append(streaks[row.ChannelID], row.FinishedMS)
			streaks[row.ChannelID] = failures
			until := row.FinishedMS + cooldown
			if until <= now || len(failures) < pool.FailureThreshold {
				continue
			}
			if m := metrics[row.ChannelID]; m != nil && failures[len(failures)-pool.FailureThreshold] >= row.FinishedMS-window {
				m.CooldownUntilMS = until
			}
		}
	}
	return metrics, total, nil
}

// Rows must be newest first so a success ends the current failure streak.
func aggregateMediaMetrics(metrics map[int]*VideoChannelMetrics, rows []VideoRouteAttempt, pool *VideoRoutingPool) {
	for _, row := range rows {
		m := metrics[row.ChannelID]
		if m == nil {
			m = &VideoChannelMetrics{ChannelID: row.ChannelID}
			metrics[row.ChannelID] = m
		}
		if !row.Success {
			m.Failures++
			if m.Successes == 0 {
				m.ConsecutiveFailures++
			}
			if m.LastFailureMS == 0 {
				m.LastFailureMS = row.FinishedMS
			}
			continue
		}
		m.Successes++
		start := row.AcceptedMS
		if start == 0 {
			start = row.StartedMS
		}
		if start <= 0 || start >= row.FinishedMS {
			continue
		}
		// Only compare processing-only times when a genuine start was
		// observed. Never substitute zero for an unknown provider queue time.
		if row.ProcessingMS >= start && row.ProcessingMS < row.FinishedMS {
			m.QueueSamples++
			m.AverageQueueSeconds += float64(row.ProcessingMS-start) / 1000
			if pool != nil && pool.ExcludeQueue {
				start = row.ProcessingMS
			}
		} else if pool != nil && pool.ExcludeQueue {
			continue
		}
		elapsed := float64(row.FinishedMS-start) / 1000
		m.TimedSuccesses++
		m.AverageSeconds += elapsed
		if row.OutputSeconds < 0.001 || row.OutputSeconds > relaycommon.MaxTaskDurationSeconds || (row.Estimated && (pool == nil || !pool.AllowEstimates)) {
			continue
		}
		ratio := elapsed / row.OutputSeconds
		if math.IsInf(ratio, 0) || math.IsNaN(ratio) {
			continue
		}
		m.Samples++
		if row.Estimated {
			m.EstimatedSamples++
		}
		m.SecondsPerSecond += ratio
	}
	for _, m := range metrics {
		if m.TimedSuccesses > 0 {
			m.AverageSeconds /= float64(m.TimedSuccesses)
		}
		if m.QueueSamples > 0 {
			m.AverageQueueSeconds /= float64(m.QueueSamples)
		}
		if m.Samples > 0 {
			m.SecondsPerSecond /= float64(m.Samples)
		}
	}
}

// A rolling day is the largest selectable window. Keep an additional day of
// history and clean up in small batches without touching unfinished jobs.
func PruneVideoAttempts(now int64) error {
	var ids []int64
	cutoff := now - 48*time.Hour.Milliseconds()
	if err := DB.Model(&VideoRouteAttempt{}).Where("started_ms < ?", cutoff).Where("finished_ms BETWEEN 1 AND ? OR (finished_ms = 0 AND NOT EXISTS (?))", cutoff, unfinishedVideoTask(DB)).Order("started_ms").Limit(500).Pluck("id", &ids).Error; err != nil || len(ids) == 0 {
		return err
	}
	return DB.Where("id IN ?", ids).Delete(&VideoRouteAttempt{}).Error
}
