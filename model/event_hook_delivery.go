package model

import (
	"context"
	"errors"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

var ErrHookChanged = errors.New("event hook changed")

// next_attempt_at doubles as the lease expiry while a row is being sent.
func DueHooks(kind string, now int64, occupied ...string) ([]HookDelivery, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var jobs []HookDelivery
	query := DB.WithContext(ctx).Model(&HookDelivery{})
	if len(occupied) > 0 {
		query = query.Where("hook_deliveries.endpoint_id NOT IN ?", occupied)
	}
	err := query.Select("hook_deliveries.*").
		Joins("LEFT JOIN hook_endpoints ON hook_endpoints.id = hook_deliveries.endpoint_id").
		Where("hook_endpoints.enabled = ? OR hook_endpoints.id IS NULL OR hook_endpoints.revision <> hook_deliveries.revision", true).
		Where("hook_deliveries.type = ? AND hook_deliveries.status IN ? AND hook_deliveries.next_attempt_at <= ?", kind, []string{"pending", "sending"}, now).
		Order("hook_deliveries.next_attempt_at, hook_deliveries.id").Limit(128).Find(&jobs).Error
	return jobs, err
}

func ClaimHook(job *HookDelivery, now int64) (HookEndpoint, HookEvent, bool, error) {
	var ep HookEndpoint
	var event HookEvent
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	db := DB.Session(&gorm.Session{Context: ctx, SkipDefaultTransaction: true})
	lease := common.GetUUID()
	result := db.Model(&HookDelivery{}).Where("id = ? AND status IN ? AND next_attempt_at <= ? AND attempts = ?", job.ID, []string{"pending", "sending"}, now, job.Attempts).
		Updates(map[string]any{"status": "sending", "lease": lease, "next_attempt_at": now + 30})
	if result.Error != nil || result.RowsAffected == 0 {
		return ep, event, false, result.Error
	}
	job.Lease = lease
	err := db.Where("id = ?", job.EndpointID).First(&ep).Error
	if errors.Is(err, gorm.ErrRecordNotFound) || err == nil && ep.Revision != job.Revision {
		return ep, event, false, FinishHook(*job, "cancelled", 0, 0, "", 0)
	}
	if err != nil || !ep.Enabled {
		return ep, event, false, err
	}
	if err = db.Where("id = ?", job.EventID).First(&event).Error; err != nil {
		return ep, event, false, err
	}
	// The reads above may have stalled while another node reclaimed the lease.
	// Reserve time for the five-second HTTP request and the independent ack.
	var live HookDelivery
	result = db.Model(&HookDelivery{}).Select("hook_deliveries.next_attempt_at").
		Joins("JOIN hook_endpoints ON hook_endpoints.id = hook_deliveries.endpoint_id").
		Where("hook_deliveries.id = ? AND hook_deliveries.lease = ? AND hook_deliveries.status = ?", job.ID, lease, "sending").
		Where("hook_endpoints.enabled = ? AND hook_endpoints.revision = ? AND hook_endpoints.version = ?", true, job.Revision, ep.Version).
		Limit(1).Find(&live)
	if result.Error != nil || result.RowsAffected != 1 {
		return ep, event, false, result.Error
	}
	if ctx.Err() != nil || live.NextAttemptAt <= time.Now().Unix()+8 {
		return ep, event, false, ctx.Err()
	}
	return ep, event, true, nil
}

func FinishHook(job HookDelivery, status string, next int64, code int, failure string, ms int64) error {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	return DB.Session(&gorm.Session{Context: ctx, SkipDefaultTransaction: true}).Model(&HookDelivery{}).Where("id = ? AND status = ? AND lease = ?", job.ID, "sending", job.Lease).
		Updates(map[string]any{"status": status, "next_attempt_at": next, "attempts": job.Attempts + 1, "http_status": code, "failure": failure, "duration_ms": ms, "lease": ""}).Error
}

func ReplayHook(id int64, userID int) error {
	return DB.Transaction(func(tx *gorm.DB) error {
		var job HookDelivery
		if err := tx.Where("type = ?", HookTopUp).First(&job, id).Error; err != nil {
			return err
		}
		var ep HookEndpoint
		if err := lockForUpdate(tx).Where("id = ? AND revision = ? AND enabled = ?", job.EndpointID, job.Revision, true).First(&ep).Error; err != nil {
			return err
		}
		result := tx.Model(&HookDelivery{}).Where("id = ? AND status = ?", id, "failed").
			Updates(map[string]any{"status": "pending", "attempts": 0, "next_attempt_at": common.GetTimestamp(), "replayed_by": userID, "failure": "", "http_status": 0, "duration_ms": 0})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return ErrHookChanged
		}
		return nil
	})
}

func CleanHookHistory(before int64) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	db := DB.Session(&gorm.Session{Context: ctx, SkipDefaultTransaction: true})
	// Keep original IDs and successful targets as long as the source can be
	// rescanned. Otherwise a long outage could turn cleanup into a duplicate.
	pendingOrders := db.Model(&TopUp{}).Select("1").Where("top_ups.id = hook_events.order_id AND top_ups.hook_pending_at > ?", 0)
	pendingEvents := db.Model(&HookEvent{}).Select("1").Where("hook_events.id = hook_deliveries.event_id").Where("EXISTS (?)", pendingOrders)
	// Limit each deletion as well as the total time spent per sweep.
	for range 20 {
		var ids []int64
		terminal := []string{"delivered", "cancelled", "failed"}
		if err := db.Model(&HookDelivery{}).Where("status IN ? AND updated_at < ?", terminal, before).Where("NOT EXISTS (?)", pendingEvents).Limit(500).Pluck("id", &ids).Error; err != nil {
			return err
		}
		if len(ids) > 0 {
			if err := db.Where("id IN ? AND status IN ? AND updated_at < ?", ids, terminal, before).Delete(&HookDelivery{}).Error; err != nil {
				return err
			}
		}
		var events []string
		if err := db.Model(&HookEvent{}).Where("created_at < ? AND NOT EXISTS (?)", before, db.Model(&HookDelivery{}).Select("1").Where("hook_deliveries.event_id = hook_events.id")).Where("NOT EXISTS (?)", pendingOrders).Limit(500).Pluck("id", &events).Error; err != nil {
			return err
		}
		if len(events) > 0 {
			if err := db.Where("id IN ?", events).Delete(&HookEvent{}).Error; err != nil {
				return err
			}
		}
		if len(events) < 500 && len(ids) < 500 {
			break
		}
	}
	return nil
}
