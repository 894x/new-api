package model

import (
	"encoding/json"
	"errors"

	"github.com/QuantumNous/new-api/common"
	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

type Midjourney struct {
	Id          int    `json:"id"`
	Code        int    `json:"code"`
	UserId      int    `json:"user_id" gorm:"index"`
	Action      string `json:"action" gorm:"type:varchar(40);index"`
	MjId        string `json:"mj_id" gorm:"index"`
	Prompt      string `json:"prompt"`
	PromptEn    string `json:"prompt_en"`
	Description string `json:"description"`
	State       string `json:"state"`
	SubmitTime  int64  `json:"submit_time" gorm:"index"`
	StartTime   int64  `json:"start_time" gorm:"index"`
	FinishTime  int64  `json:"finish_time" gorm:"index"`
	ImageUrl    string `json:"image_url"`
	VideoUrl    string `json:"video_url"`
	VideoUrls   string `json:"video_urls"`
	Status      string `json:"status" gorm:"type:varchar(20);index"`
	Progress    string `json:"progress" gorm:"type:varchar(30);index"`
	FailReason  string `json:"fail_reason"`
	ChannelId   int    `json:"channel_id"`
	Quota       int    `json:"quota"`
	Buttons     string `json:"buttons"`
	Properties  string `json:"properties"`

	TokenId          int `json:"-" gorm:"default:0"`
	BillingChannelId int `json:"-" gorm:"default:0"`

	OriginalQuota          int    `json:"-"`
	RefundedQuota          int    `json:"-"`
	ChargeState            string `json:"-" gorm:"type:varchar(32)"`
	RefundState            string `json:"-" gorm:"type:varchar(32)"`
	BillingSource          string `json:"-" gorm:"type:varchar(32)"`
	SubscriptionId         int    `json:"-"`
	UsingGroup             string `json:"-" gorm:"type:varchar(128)"`
	OriginModelName        string `json:"-" gorm:"type:varchar(255)"`
	DiscountSettlementID   string `json:"-" gorm:"type:varchar(191);index"`
	DiscountPolicySnapshot string `json:"-" gorm:"type:text"`
	BillingReady           *bool  `json:"-" gorm:"index"`
	BillingRecoveryPending bool   `json:"-" gorm:"index"`
}

// TaskQueryParams 用于包含所有搜索条件的结构体，可以根据需求添加更多字段
type TaskQueryParams struct {
	ChannelID      string
	MjID           string
	StartTimestamp string
	EndTimestamp   string
}

func GetAllUserTask(userId int, startIdx int, num int, queryParams TaskQueryParams) []*Midjourney {
	var tasks []*Midjourney
	var err error

	// 初始化查询构建器
	query := DB.Where("user_id = ?", userId)

	if queryParams.MjID != "" {
		query = query.Where("mj_id = ?", queryParams.MjID)
	}
	if queryParams.StartTimestamp != "" {
		// 假设您已将前端传来的时间戳转换为数据库所需的时间格式，并处理了时间戳的验证和解析
		query = query.Where("submit_time >= ?", queryParams.StartTimestamp)
	}
	if queryParams.EndTimestamp != "" {
		query = query.Where("submit_time <= ?", queryParams.EndTimestamp)
	}

	// 获取数据
	err = query.Order("id desc").Limit(num).Offset(startIdx).Find(&tasks).Error
	if err != nil {
		return nil
	}

	return tasks
}

func GetAllTasks(startIdx int, num int, queryParams TaskQueryParams) []*Midjourney {
	var tasks []*Midjourney
	var err error

	// 初始化查询构建器
	query := DB

	// 添加过滤条件
	if queryParams.ChannelID != "" {
		query = query.Where("channel_id = ?", queryParams.ChannelID)
	}
	if queryParams.MjID != "" {
		query = query.Where("mj_id = ?", queryParams.MjID)
	}
	if queryParams.StartTimestamp != "" {
		query = query.Where("submit_time >= ?", queryParams.StartTimestamp)
	}
	if queryParams.EndTimestamp != "" {
		query = query.Where("submit_time <= ?", queryParams.EndTimestamp)
	}

	// 获取数据
	err = query.Order("id desc").Limit(num).Offset(startIdx).Find(&tasks).Error
	if err != nil {
		return nil
	}

	return tasks
}

func GetAllUnFinishTasks() []*Midjourney {
	recoverMidjourneyBillingRowsBeforePolling()
	var tasks []*Midjourney
	var err error
	// get all tasks progress is not 100%
	err = DB.Where("progress != ?", "100%").
		Where("(billing_ready IS NULL OR billing_ready = ?)", true).
		Where("(billing_ready IS NOT NULL OR charge_state IS NULL OR charge_state = ? OR charge_state NOT IN ?)",
			"", []string{TaskChargeStatePrepared, TaskChargeStatePendingReconcile}).
		Find(&tasks).Error
	if err != nil {
		return nil
	}
	return tasks
}

// HasUnfinishedMidjourneyTasks reports whether at least one Midjourney task is
// still in progress. It is a cheap existence check (LIMIT 1) used to decide
// whether the midjourney_poll system task needs to run; when no task is pending
// the scheduler skips creating a row entirely.
func HasUnfinishedMidjourneyTasks() bool {
	recoverMidjourneyBillingRowsBeforePolling()
	var id int
	err := DB.Model(&Midjourney{}).
		Where("progress != ?", "100%").
		Where("(billing_ready IS NULL OR billing_ready = ?)", true).
		Where("(billing_ready IS NOT NULL OR charge_state IS NULL OR charge_state = ? OR charge_state NOT IN ?)",
			"", []string{TaskChargeStatePrepared, TaskChargeStatePendingReconcile}).
		Limit(1).
		Pluck("id", &id).Error
	return err == nil && id != 0
}

func GetByOnlyMJId(mjId string) *Midjourney {
	var mj *Midjourney
	var err error
	err = DB.Where("mj_id = ?", mjId).First(&mj).Error
	if err != nil {
		return nil
	}
	return mj
}

func GetByMJId(userId int, mjId string) *Midjourney {
	var mj *Midjourney
	var err error
	err = DB.Where("user_id = ? and mj_id = ?", userId, mjId).First(&mj).Error
	if err != nil {
		return nil
	}
	return mj
}

func GetByMJIds(userId int, mjIds []string) []*Midjourney {
	var mj []*Midjourney
	var err error
	err = DB.Where("user_id = ? and mj_id in (?)", userId, mjIds).Find(&mj).Error
	if err != nil {
		return nil
	}
	return mj
}

func GetMjByuId(id int) *Midjourney {
	var mj *Midjourney
	var err error
	err = DB.Where("id = ?", id).First(&mj).Error
	if err != nil {
		return nil
	}
	return mj
}

func UpdateProgress(id int, progress string) error {
	return DB.Model(&Midjourney{}).Where("id = ?", id).Update("progress", progress).Error
}

func (midjourney *Midjourney) Insert() error {
	var err error
	err = DB.Create(midjourney).Error
	return err
}

func (midjourney *Midjourney) BeforeCreate(_ *gorm.DB) error {
	midjourney.syncBillingReady()
	return nil
}

func (midjourney *Midjourney) syncBillingReady() {
	if midjourney.ChargeState == "" {
		return
	}
	ready := midjourney.ChargeState != TaskChargeStatePrepared &&
		midjourney.ChargeState != TaskChargeStatePendingReconcile &&
		!midjourney.BillingRecoveryPending
	midjourney.BillingReady = &ready
}

func (midjourney *Midjourney) Update() error {
	var err error
	err = DB.Save(midjourney).Error
	return err
}

func (midjourney *Midjourney) UpdateBillingState() error {
	midjourney.syncBillingReady()
	return DB.Model(midjourney).
		Select(
			"quota", "token_id", "billing_channel_id", "original_quota", "refunded_quota",
			"charge_state", "refund_state",
			"billing_source", "subscription_id", "using_group", "origin_model_name",
			"discount_settlement_id", "discount_policy_snapshot", "billing_ready", "billing_recovery_pending",
		).
		Updates(midjourney).Error
}

// ClaimBillingState persists the pending intent only while this row still has
// the caller's observed charge state. A stale concurrent owner must not move
// the same external funding/token charge twice.
func (midjourney *Midjourney) ClaimBillingState(fromState string) (bool, error) {
	midjourney.syncBillingReady()
	result := DB.Model(&Midjourney{}).
		Where("id = ? AND charge_state = ? AND billing_recovery_pending = ?", midjourney.Id, fromState, false).
		Select(
			"quota", "token_id", "billing_channel_id", "original_quota", "refunded_quota",
			"charge_state", "refund_state",
			"billing_source", "subscription_id", "using_group", "origin_model_name",
			"discount_settlement_id", "discount_policy_snapshot", "billing_ready", "billing_recovery_pending",
		).
		Updates(midjourney)
	return result.RowsAffected == 1, result.Error
}

// MarkBillingRecoveryPending hands a settled dynamic ledger to the local
// recovery pass after the final Midjourney snapshot write failed.
func (midjourney *Midjourney) MarkBillingRecoveryPending(fromState string) error {
	result := DB.Model(&Midjourney{}).
		Where(
			"id = ? AND charge_state = ? AND billing_recovery_pending = ?",
			midjourney.Id, fromState, false,
		).
		Updates(map[string]any{
			"billing_ready":            false,
			"billing_recovery_pending": true,
		})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return errors.New("Midjourney billing recovery handoff was not claimed")
	}
	ready := false
	midjourney.BillingReady = &ready
	midjourney.BillingRecoveryPending = true
	return nil
}

// RecoverSettledInitialBilling promotes only an explicitly handed-off dynamic
// settlement and never performs upstream, funding, token, or statistics work.
func (midjourney *Midjourney) RecoverSettledInitialBilling() bool {
	if midjourney == nil || midjourney.Id == 0 || !midjourney.BillingRecoveryPending ||
		midjourney.DiscountSettlementID == "" ||
		(midjourney.ChargeState != TaskChargeStatePrepared &&
			midjourney.ChargeState != TaskChargeStatePendingReconcile) {
		return false
	}
	settlement, err := GetGroupModelDiscountSettlement(midjourney.DiscountSettlementID)
	billingChannelID := midjourney.GetBillingChannelId()
	if err != nil || settlement.Status != GroupModelDiscountStatusSettled ||
		!settlement.AccountingApplied || settlement.UserID != midjourney.UserId ||
		settlement.AccountingUserID != midjourney.UserId || settlement.AccountingChannelID != billingChannelID ||
		settlement.AccountingQuotaDelta < 0 || settlement.AccountingRequestCountDelta != 1 ||
		settlement.AccountingQuotaDelta != int(settlement.ChargedQuota) ||
		settlement.OriginalQuota != int64(midjourney.OriginalQuota) {
		return false
	}

	previousQuota := midjourney.Quota
	previousChargeState := midjourney.ChargeState
	previousRecoveryPending := midjourney.BillingRecoveryPending
	previousBillingReady := midjourney.BillingReady
	midjourney.Quota = settlement.AccountingQuotaDelta
	midjourney.ChargeState = TaskChargeStateCharged
	midjourney.BillingRecoveryPending = false
	midjourney.syncBillingReady()
	result := DB.Model(&Midjourney{}).
		Where(
			"id = ? AND charge_state = ? AND billing_ready = ? AND billing_recovery_pending = ?",
			midjourney.Id, previousChargeState, false, true,
		).
		Select(
			"quota", "token_id", "billing_channel_id", "original_quota", "refunded_quota",
			"charge_state", "refund_state", "billing_source", "subscription_id", "using_group",
			"origin_model_name", "discount_settlement_id", "discount_policy_snapshot",
			"billing_ready", "billing_recovery_pending",
		).
		Updates(midjourney)
	if result.Error != nil || result.RowsAffected != 1 {
		midjourney.Quota = previousQuota
		midjourney.ChargeState = previousChargeState
		midjourney.BillingRecoveryPending = previousRecoveryPending
		midjourney.BillingReady = previousBillingReady
		return false
	}
	return true
}

func recoverMidjourneyBillingRowsBeforePolling() {
	var tasks []*Midjourney
	if err := DB.Where("billing_recovery_pending = ?", true).Find(&tasks).Error; err != nil {
		return
	}
	for _, task := range tasks {
		task.RecoverSettledInitialBilling()
	}
}

func (midjourney *Midjourney) GetBillingChannelId() int {
	if midjourney.BillingChannelId > 0 {
		return midjourney.BillingChannelId
	}
	return midjourney.ChannelId
}

// MidjourneyKeyBilling is stored alongside the monthly policy in its existing
// private JSON field. It must never contain a provider credential. The presence
// of this member alone does not create a monthly discount settlement.
type MidjourneyKeyBilling struct {
	KeyID   string `json:"key_id"`
	LeaseID string `json:"lease_id,omitempty"`
	BaseUSD string `json:"base_usd,omitempty"`
}

func (m *Midjourney) KeyBilling() MidjourneyKeyBilling {
	var data struct {
		Key MidjourneyKeyBilling `json:"multi_key"`
	}
	if m.DiscountPolicySnapshot != "" {
		_ = common.UnmarshalJsonStr(m.DiscountPolicySnapshot, &data)
	}
	return data.Key
}

// MidjourneyCredential resolves the original provider account even after a
// reorder. Polls only observe existing work and never consume a new slot.
func MidjourneyCredential(channel *Channel, keyID string) (string, error) {
	if keyID == "" {
		if channel.ChannelInfo.IsMultiKey {
			if channel.ChannelInfo.MultiKeyManaged {
				return "", ErrMultiKeyUnavailable
			}
			key, _, err := channel.GetNextEnabledKey()
			if err != nil {
				return "", err
			}
			return key, nil
		}
		return channel.Key, nil
	}
	var wallet MultiKeyWallet
	if err := DB.Select("fingerprint").Where("key_id = ? AND channel_id = ?", keyID, channel.Id).Take(&wallet).Error; err != nil {
		return "", err
	}
	for _, key := range channel.GetKeys() {
		if MultiKeyFingerprint(key) == wallet.Fingerprint {
			return key, nil
		}
	}
	return "", ErrMultiKeyUnavailable
}

func (m *Midjourney) InsertWithMultiKey(c *gin.Context, baseUSD string, accepted bool) error {
	lease := GetMultiKeyLease(c)
	if lease == nil {
		return m.Insert()
	}
	if lease.ChannelID != m.ChannelId {
		return ErrMultiKeyConflict
	}
	key := MidjourneyKeyBilling{KeyID: lease.KeyID}
	if accepted && (m.MjId != "" || m.Status == "SUCCESS") {
		key.LeaseID = lease.ID
		key.BaseUSD = baseUSD
	}
	data := map[string]json.RawMessage{}
	if m.DiscountPolicySnapshot != "" {
		if err := common.UnmarshalJsonStr(m.DiscountPolicySnapshot, &data); err != nil {
			return err
		}
	}
	payload, err := common.Marshal(key)
	if err != nil {
		return err
	}
	if data == nil {
		return ErrMultiKeyInvalid
	}
	data["multi_key"] = payload
	snapshot, err := common.Marshal(data)
	if err != nil {
		return err
	}
	m.DiscountPolicySnapshot = string(snapshot)
	if key.LeaseID == "" {
		// A rejected provider result cannot become a synchronous debit if a
		// legacy customer charge is logged independently.
		if err := ReleaseMultiKeyLease(lease); err != nil {
			return err
		}
		SetMultiKeyLease(c, nil)
		return m.Insert()
	}
	// Transfer ownership in the same commit as insertion. On a retry, do
	// not reuse a database-generated ID from a rolled-back insert.
	originalID := m.Id
	err = multiKeyTransaction(func(tx *gorm.DB) error {
		m.Id = originalID
		if err := tx.Create(m).Error; err != nil {
			return err
		}
		if m.Progress == "100%" {
			return m.finishKeyBilling(tx, key)
		}
		result := tx.Model(&MultiKeyLease{}).Where("id = ? AND key_id = ? AND channel_id = ?", lease.ID, lease.KeyID, m.ChannelId).
			Updates(map[string]any{"async": true, "expires_at": common.GetTimestamp() + multiKeyTaskTTL, "hold_concurrency": !lease.ReleaseOnSubmit})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrMultiKeyConflict
		}
		return nil
	})
	if err == nil {
		c.Set("multi_key_mj_submission", m)
		c.Set("multi_key_mj_lease", *lease)
		SetMultiKeyLease(c, nil)
	}
	return err
}

func (m *Midjourney) recordManagedKeyProfit(c *gin.Context, other *LogOther) bool {
	value, _ := c.Get("multi_key_mj_lease")
	lease, ok := value.(MultiKeyLease)
	if !ok || other == nil {
		return false
	}
	key := m.KeyBilling()
	admin := lease.adminLog(c.GetString("multi_key_route"))
	other.SetAdmin("multi_key", admin)
	snapshot := GetMultiKeyCost(c)
	if snapshot == nil || key.BaseUSD == "" {
		admin["state"] = "unknown"
		return false
	}
	admin["cost_usd"] = key.BaseUSD
	if m.Status == "SUCCESS" {
		var receipt MultiKeyLedgerEntry
		if err := DB.Where("operation_id = ?", "consume:"+lease.ID).Take(&receipt).Error; err == nil {
			receipt.addAdminAmounts(admin, lease.BalanceEnabled)
		}
	}
	// Legacy MJ accounting records a per-call charge at submission. Reflect
	// the frozen key discount without triggering synchronous wallet settlement.
	cost := snapshot.consumeGrossProfit
	cost.CostUSD = &key.BaseUSD
	cost.Reason = ""
	cost.applyKeyDiscount(lease.DiscountBPS)
	other.SetRoot("gross_profit", cost)
	return true
}

func (m *Midjourney) finishKeyBilling(tx *gorm.DB, key MidjourneyKeyBilling) error {
	if m.Status != "SUCCESS" || key.BaseUSD == "" {
		return tx.Where("id = ? AND channel_id = ? AND key_id = ?", key.LeaseID, m.ChannelId, key.KeyID).Delete(&MultiKeyLease{}).Error
	}
	cost, err := decimal.NewFromString(key.BaseUSD)
	if err != nil {
		return err
	}
	var entry MultiKeyLedgerEntry
	if err := settleMultiKeyLease(tx, key.LeaseID, cost, &entry); err != nil {
		return err
	}
	if entry.KeyID != key.KeyID || entry.ChannelID != m.ChannelId {
		return ErrMultiKeyConflict
	}
	return nil
}

// UpdateWithStatus conditionally updates only the observed status. A managed
// terminal result and its debit/release must commit or be polled again together.
func (midjourney *Midjourney) UpdateWithStatus(fromStatus string) (bool, error) {
	key := midjourney.KeyBilling()
	if midjourney.Progress != "100%" || key.LeaseID == "" {
		query := DB.Model(midjourney).Where("status = ?", fromStatus)
		if key.LeaseID != "" {
			query = query.Where("progress <> ?", "100%")
		}
		result := query.Select("*").Updates(midjourney)
		return result.RowsAffected > 0, result.Error
	}
	var won bool
	err := multiKeyTransaction(func(tx *gorm.DB) error {
		result := tx.Model(midjourney).Where("status = ? AND progress <> ?", fromStatus, "100%").Select("*").Updates(midjourney)
		won = result.RowsAffected > 0
		if result.Error != nil || !won {
			return result.Error
		}
		return midjourney.finishKeyBilling(tx, key)
	})
	return won && err == nil, err
}

func MjBulkUpdateByTaskIds(taskIDs []int, params map[string]any) error {
	return DB.Model(&Midjourney{}).
		Where("id in (?)", taskIDs).
		Updates(params).Error
}

// CountAllTasks returns total midjourney tasks for admin query
func CountAllTasks(queryParams TaskQueryParams) int64 {
	var total int64
	query := DB.Model(&Midjourney{})
	if queryParams.ChannelID != "" {
		query = query.Where("channel_id = ?", queryParams.ChannelID)
	}
	if queryParams.MjID != "" {
		query = query.Where("mj_id = ?", queryParams.MjID)
	}
	if queryParams.StartTimestamp != "" {
		query = query.Where("submit_time >= ?", queryParams.StartTimestamp)
	}
	if queryParams.EndTimestamp != "" {
		query = query.Where("submit_time <= ?", queryParams.EndTimestamp)
	}
	_ = query.Count(&total).Error
	return total
}

// CountAllUserTask returns total midjourney tasks for user
func CountAllUserTask(userId int, queryParams TaskQueryParams) int64 {
	var total int64
	query := DB.Model(&Midjourney{}).Where("user_id = ?", userId)
	if queryParams.MjID != "" {
		query = query.Where("mj_id = ?", queryParams.MjID)
	}
	if queryParams.StartTimestamp != "" {
		query = query.Where("submit_time >= ?", queryParams.StartTimestamp)
	}
	if queryParams.EndTimestamp != "" {
		query = query.Where("submit_time <= ?", queryParams.EndTimestamp)
	}
	_ = query.Count(&total).Error
	return total
}
