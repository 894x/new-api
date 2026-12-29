package model

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// BindMultiKeyLease freezes the submitting identity and its policy before
// persistence. A channel edit or retry cannot reprice an earlier attempt.
func (t *Task) BindMultiKeyLease(c *gin.Context) {
	lease := GetMultiKeyLease(c)
	if lease == nil {
		return
	}
	t.PrivateData.MultiKeyLeaseID = lease.ID
	t.PrivateData.MultiKeyDiscountBPS = lease.DiscountBPS
	t.PrivateData.MultiKeyReleaseOnSubmit = lease.ReleaseOnSubmit
	t.PrivateData.Key = common.GetContextKeyString(c, constant.ContextKeyChannelKey)
	if err := BindMultiKeyTaskID(lease.ID, t.TaskID); err != nil {
		common.SysError(fmt.Sprintf("failed to associate key lease with task %s: %v", t.TaskID, err))
	}
}

// The local cursor only bounds work. More than one node can visit a lease,
// because settlement is keyed by the original attempt and is idempotent.
var multiKeyTaskScan struct {
	sync.Mutex
	db    *gorm.DB
	next  time.Time
	after string
}

func multiKeyRecoveryDue() bool {
	if !multiKeyTaskScan.TryLock() {
		return false
	}
	defer multiKeyTaskScan.Unlock()
	now := time.Now()
	if multiKeyTaskScan.db == DB && now.Before(multiKeyTaskScan.next) {
		return false
	}
	// Avoid creating an otherwise idle poll run when no task leases exist.
	var lease MultiKeyLease
	if DB.Migrator().HasTable(&lease) && DB.Select("id").Where("task_id <> ?", "").Limit(1).Find(&lease).RowsAffected > 0 {
		return true
	}
	multiKeyTaskScan.db, multiKeyTaskScan.next, multiKeyTaskScan.after = DB, now.Add(time.Minute), ""
	return false
}

// RecoverTerminalMultiKeyTasks covers process loss between the status CAS
// and the wallet debit. It never replays a provider call or a customer charge.
func RecoverTerminalMultiKeyTasks(ctx context.Context, now time.Time) error {
	if !multiKeyTaskScan.TryLock() {
		return nil
	}
	defer multiKeyTaskScan.Unlock()
	if multiKeyTaskScan.db != DB {
		multiKeyTaskScan.db, multiKeyTaskScan.after = DB, ""
	} else if now.Before(multiKeyTaskScan.next) {
		return nil
	}
	multiKeyTaskScan.next = now.Add(time.Minute)
	db := DB.WithContext(ctx)
	if !db.Migrator().HasTable(&MultiKeyLease{}) {
		return nil
	}
	const pageSize = 100
	var leases []MultiKeyLease
	if err := db.Select("id", "task_id", "channel_id", "hold_concurrency").Where("task_id <> ? AND id > ?", "", multiKeyTaskScan.after).
		Order("id").Limit(pageSize).Find(&leases).Error; err != nil {
		return err
	}
	multiKeyTaskScan.after = ""
	if len(leases) == 0 {
		return nil
	}
	if len(leases) == pageSize {
		multiKeyTaskScan.after = leases[len(leases)-1].ID
	}
	ids := make([]string, len(leases))
	byLease := make(map[string]MultiKeyLease, len(leases))
	for i, lease := range leases {
		ids[i] = lease.TaskID
		byLease[lease.ID] = lease
	}
	// Keep away from the live settlement owner. A duplicate provider ID or
	// a later generation on the same public task must never inherit a lease.
	cutoff := now.Add(-time.Minute).Unix()
	var tasks []Task
	if err := db.Select("task_id", "channel_id", "private_data", "status", "quota", "fail_reason", "billing_ready", "billing_recovery_pending").
		Where("task_id IN ? AND status IN ? AND updated_at < ? AND finish_time < ?", ids, []string{TaskStatusSuccess, TaskStatusFailure}, cutoff, cutoff).
		Limit(pageSize * 2).Find(&tasks).Error; err != nil {
		return err
	}
	for i := range tasks {
		if err := ctx.Err(); err != nil {
			return err
		}
		task := &tasks[i]
		lease, ok := byLease[task.PrivateData.MultiKeyLeaseID]
		if !ok || lease.TaskID != task.TaskID || lease.ChannelID != task.ChannelId || task.BillingRecoveryPending || (task.BillingReady != nil && !*task.BillingReady) {
			continue
		}
		bc := task.PrivateData.BillingContext
		if bc == nil || bc.ChargeState != TaskChargeStateCharged || (task.Status == TaskStatusSuccess && bc.RefundState != "") {
			continue
		}
		if task.Status == TaskStatusFailure && task.PrivateData.PendingSubmission != nil && !lease.HoldConcurrency && task.FailReason == TaskSubmissionUnknownReason {
			continue
		}
		task.FinishMultiKeyLease()
	}
	return nil
}

// A deferred submission still holds its slot until we have a vendor receipt.
func (t *Task) HoldsMultiKeyConcurrency() bool {
	return t.PrivateData.PendingSubmission != nil || !t.PrivateData.MultiKeyReleaseOnSubmit
}

// PromoteMultiKeyLease transfers ownership from the request to the task.
func (t *Task) PromoteMultiKeyLease(c *gin.Context) {
	if t.PrivateData.MultiKeyLeaseID == "" {
		return
	}
	if lease := GetMultiKeyLease(c); lease != nil {
		c.Set("multi_key_task_lease", *lease)
	}
	SetMultiKeyLease(c, nil)
	if t.Status == TaskStatusSuccess || t.Status == TaskStatusFailure {
		return
	}
	if err := PromoteMultiKeyLease(&MultiKeyLease{ID: t.PrivateData.MultiKeyLeaseID}, t.HoldsMultiKeyConcurrency()); err != nil {
		common.SysError(fmt.Sprintf("failed to retain multi-key lease for task %s: %v", t.TaskID, err))
	}
}

// FinishMultiKeyLease runs after terminal billing, including a zero-delta
// settlement. Failed attempts never transfer their reservation to a retry.
func (t *Task) FinishMultiKeyLease() {
	if t.PrivateData.MultiKeyLeaseID == "" {
		return
	}
	var err error
	switch t.Status {
	case TaskStatusSuccess:
		err = SettleMultiKeyTask(t)
	case TaskStatusFailure:
		lease := &MultiKeyLease{ID: t.PrivateData.MultiKeyLeaseID}
		if pending := t.PrivateData.PendingSubmission; pending != nil && (pending.Stage == TaskSubmissionUpstream || t.FailReason == TaskSubmissionUnknownReason) {
			// The vendor may have accepted this job. Free the slot but retain
			// the funds for reconciliation, as with customer-side funding.
			err = PromoteMultiKeyLease(lease, false)
			common.SysError(fmt.Sprintf("unknown provider receipt for task %s requires multi-key reconciliation", t.TaskID))
		} else {
			err = ReleaseMultiKeyLease(lease)
		}
	}
	if err != nil {
		common.SysError(fmt.Sprintf("failed to finalize multi-key lease for task %s: %v", t.TaskID, err))
	}
}
