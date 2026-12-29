package model

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"math"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrMultiKeyConflict        = errors.New("multi-key wallet changed or operation conflicted")
	ErrMultiKeyInvalid         = errors.New("invalid multi-key wallet change")
	ErrMultiKeyBalanceDisabled = errors.New("balance management is disabled")
	ErrMultiKeyUnavailable     = errors.New("multi-key wallet has insufficient available funds or concurrency")
)

// The credential never leaves the channel record. KeyID is an independent,
// opaque public identifier. Reordering the channel's keys, including while a
// request is in flight, must never redirect costs to a different wallet.
type MultiKeyWallet struct {
	ID             int64  `gorm:"primaryKey"`
	ChannelID      int    `gorm:"not null;uniqueIndex:ux_multi_key_credential,priority:1"`
	Fingerprint    string `json:"-" gorm:"type:char(64);not null;uniqueIndex:ux_multi_key_credential,priority:2"`
	KeyID          string `gorm:"type:char(32);not null;uniqueIndex"`
	Remark         string `gorm:"type:varchar(64);not null"`
	BalanceEnabled bool   `gorm:"not null"`
	BalanceNano    int64  `gorm:"not null"`
	UsedNano       int64  `gorm:"not null"`
	RechargedNano  int64  `gorm:"not null"`
	DiscountBPS    int    `gorm:"not null"`
	MaxConcurrency int    `gorm:"not null"`

	InFlight     int   `gorm:"-"`
	ReservedNano int64 `gorm:"-"`
}

// Each upstream attempt owns one short-lived lease. A lease keeps the cost
// policy captured at admission even if an operator changes it while in flight.
// ExpiresAt is a soft validity boundary for capacity only: a late result can
// still settle against its original wallet after the slot is reclaimed.
type MultiKeyLease struct {
	WalletID        int64  `gorm:"not null"`
	TaskID          string `json:"-" gorm:"type:varchar(191);index"`
	ID              string `gorm:"type:char(32);primaryKey"`
	ChannelID       int    `gorm:"not null;index:idx_multi_key_live,priority:1"`
	KeyID           string `gorm:"type:char(32);not null;index:idx_multi_key_live,priority:2"`
	ExpiresAt       int64  `gorm:"not null;index:idx_multi_key_live,priority:3"`
	Remark          string `gorm:"type:varchar(64);not null"`
	BalanceEnabled  bool   `gorm:"not null"`
	DiscountBPS     int    `gorm:"not null"`
	InFlight        int    `gorm:"not null"`
	ReservedNano    int64  `gorm:"not null"`
	HoldConcurrency bool   `gorm:"not null"`
	Async           bool   `gorm:"not null"`
	ReleaseOnSubmit bool   `json:"-" gorm:"-"`
	Settled         bool   `json:"-" gorm:"-"`
}

// Successful settlement atomically replaces the active lease with its receipt.
// Admin operations can span multiple wallets; their payload hash prevents a
// repeated operation ID from being silently applied with different parameters.
type MultiKeyLedgerEntry struct {
	ID          int64  `gorm:"primaryKey"`
	OperationID string `json:"-" gorm:"type:varchar(140);not null;uniqueIndex:ux_multi_key_operation,priority:1"`
	KeyID       string `gorm:"type:char(32);not null;uniqueIndex:ux_multi_key_operation,priority:2;index:idx_multi_key_history,priority:1"`
	ChannelID   int    `gorm:"not null"`
	Kind        string `gorm:"type:varchar(16);not null"`
	ChangeHash  string `json:"-" gorm:"type:varchar(64);not null"`
	OperatorID  int    `gorm:"not null"`
	Note        string `gorm:"type:varchar(256);not null"`
	Remark      string `gorm:"type:varchar(64);not null"`
	DiscountBPS int    `gorm:"not null"`
	InFlight    int    `gorm:"not null"`
	BeforeNano  int64  `gorm:"not null"`
	AfterNano   int64  `gorm:"not null"`
	AmountNano  int64  `gorm:"not null"`
	CostNano    int64  `gorm:"not null"`
	CreatedAt   int64  `gorm:"not null;index:idx_multi_key_history,priority:2"`
}

type MultiKeyWalletChange struct {
	KeyIDs              []string
	OperationID         string
	OperatorID          int
	Note                string
	Remark              *string
	BalanceEnabled      *bool
	Enabled             *bool
	BalanceNano         *int64
	ExpectedBalanceNano *int64
	RechargeNano        *int64
	DiscountBPS         *int
	MaxConcurrency      *int
}

func MultiKeyFingerprint(key string) string {
	hash := sha256.Sum256([]byte(key))
	return hex.EncodeToString(hash[:])
}

// Wallet balances are denomination-independent. Never round them to the UI's
// current currency or through a float, even for small cached-token charges.
func MultiKeyUSD(nano int64) decimal.Decimal {
	return decimal.New(nano, -9)
}

func MultiKeyNanoUSD(usd decimal.Decimal) (int64, error) {
	return DiscountMultiKeyCost(usd, 10000)
}

func DiscountMultiKeyCost(costUSD decimal.Decimal, discountBPS int) (int64, error) {
	if discountBPS < 1 || discountBPS > 10000 || costUSD.IsNegative() || costUSD.Exponent() < -1000 || costUSD.Exponent() > 1000 {
		return 0, ErrMultiKeyInvalid
	}
	// 1e9 nanoUSD per dollar divided by 1e4 basis points.
	nano, err := common.WalletQuotaFromDecimalStrict(costUSD.Mul(decimal.NewFromInt(int64(discountBPS))).Shift(5))
	return int64(nano), err
}

func SetMultiKeyLease(c *gin.Context, lease *MultiKeyLease) {
	c.Set("multi_key_wallet_lease", lease)
}

func GetMultiKeyLease(c *gin.Context) *MultiKeyLease {
	if c == nil {
		return nil
	}
	value, _ := c.Get("multi_key_wallet_lease")
	lease, _ := value.(*MultiKeyLease)
	return lease
}

// Use one grouped query for the entire pool. Expired capacity is reclaimed
// without requiring a sweeper or trusting counters on individual API nodes.
type multiKeyUsage struct {
	KeyID        string
	InFlight     int
	ReservedNano int64
}

func liveMultiKeyUsage(tx *gorm.DB, channelID int) *gorm.DB {
	return tx.Model(&MultiKeyLease{}).
		Select("key_id, SUM(CASE WHEN hold_concurrency THEN 1 ELSE 0 END) AS in_flight, SUM(reserved_nano) AS reserved_nano").
		Where("channel_id = ? AND expires_at > ?", channelID, common.GetTimestamp()).Group("key_id")
}

// ListMultiKeyWallets returns one entry per GetKeys position. Duplicated
// credentials intentionally share both budget and capacity. New identities are
// initialized only on first view/managed use; legacy traffic needs no backfill.
func ListMultiKeyWallets(tx *gorm.DB, channel *Channel) ([]MultiKeyWallet, error) {
	if channel == nil || channel.Id <= 0 {
		return nil, ErrMultiKeyInvalid
	}
	keys := channel.GetKeys()
	var rows []MultiKeyWallet
	if err := tx.Where("channel_id = ?", channel.Id).Find(&rows).Error; err != nil {
		return nil, err
	}
	byHash := make(map[string]MultiKeyWallet, len(rows))
	for _, row := range rows {
		byHash[row.Fingerprint] = row
	}
	fingerprints := make([]string, len(keys))
	var missing []MultiKeyWallet
	for i, key := range keys {
		fp := MultiKeyFingerprint(key)
		fingerprints[i] = fp
		if _, ok := byHash[fp]; ok {
			continue
		}
		row := MultiKeyWallet{ChannelID: channel.Id, Fingerprint: fp, KeyID: common.GetUUID(), DiscountBPS: 10000}
		missing = append(missing, row)
		byHash[fp] = row
	}
	if len(missing) > 0 {
		if err := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "channel_id"}, {Name: "fingerprint"}}, DoNothing: true}).CreateInBatches(&missing, 64).Error; err != nil {
			return nil, err
		}
		// A concurrently initialized row may have won with a different KeyID.
		if err := tx.Where("channel_id = ?", channel.Id).Find(&rows).Error; err != nil {
			return nil, err
		}
		for _, row := range rows {
			byHash[row.Fingerprint] = row
		}
	}
	var usage []multiKeyUsage
	if err := liveMultiKeyUsage(tx, channel.Id).Find(&usage).Error; err != nil {
		return nil, err
	}
	byKeyID := make(map[string]multiKeyUsage, len(usage))
	for _, u := range usage {
		byKeyID[u.KeyID] = u
	}
	out := make([]MultiKeyWallet, len(keys))
	for i, fp := range fingerprints {
		wallet := byHash[fp]
		if wallet.ID == 0 {
			return nil, ErrMultiKeyConflict
		}
		u := byKeyID[wallet.KeyID]
		wallet.InFlight = u.InFlight
		wallet.ReservedNano = u.ReservedNano
		out[i] = wallet
	}
	return out, nil
}

func ListMultiKeyLedger(channelID int, keyID string, offset, limit int) ([]MultiKeyLedgerEntry, int64, error) {
	var rows []MultiKeyLedgerEntry
	var total int64
	q := DB.Model(&MultiKeyLedgerEntry{}).Where("channel_id = ? AND key_id = ?", channelID, keyID)
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	err := q.Order("id DESC").Offset(max(0, offset)).Limit(min(max(limit, 1), 200)).Find(&rows).Error
	return rows, total, err
}

// UpdateMultiKeyWallets joins the caller's transaction, which must lock the
// channel first. This keeps status changes and multi-wallet writes atomic.
func UpdateMultiKeyWallets(tx *gorm.DB, channel *Channel, change MultiKeyWalletChange) (bool, error) {
	if channel == nil || channel.Id <= 0 || len(change.KeyIDs) == 0 || len(change.KeyIDs) > 200 ||
		strings.TrimSpace(change.OperationID) == "" || len(change.OperationID) > 128 || change.OperatorID <= 0 ||
		utf8.RuneCountInString(change.Note) > 256 || (change.Remark != nil && utf8.RuneCountInString(*change.Remark) > 64) ||
		(change.DiscountBPS != nil && (*change.DiscountBPS < 1 || *change.DiscountBPS > 10000)) ||
		(change.MaxConcurrency != nil && (*change.MaxConcurrency < 0 || *change.MaxConcurrency > 999999)) {
		return false, ErrMultiKeyInvalid
	}
	if (change.BalanceNano == nil) != (change.ExpectedBalanceNano == nil) ||
		change.BalanceNano != nil && (len(change.KeyIDs) != 1 ||
			*change.BalanceNano < 0 || *change.BalanceNano > common.MaxWalletQuota) {
		return false, ErrMultiKeyInvalid
	}
	if change.RechargeNano != nil && (*change.RechargeNano <= 0 || *change.RechargeNano > common.MaxWalletQuota ||
		change.BalanceNano != nil || change.BalanceEnabled != nil || change.DiscountBPS != nil ||
		change.MaxConcurrency != nil || change.Remark != nil || change.Enabled != nil) {
		return false, ErrMultiKeyInvalid
	}
	data, err := common.Marshal(change)
	if err != nil {
		return false, err
	}
	hash := sha256.Sum256(data)
	changeHash := hex.EncodeToString(hash[:])
	operation := "admin:" + change.OperationID
	var receipt MultiKeyLedgerEntry
	result := tx.Where("channel_id = ? AND operation_id = ?", channel.Id, operation).Limit(1).Find(&receipt)
	if result.Error != nil {
		return false, result.Error
	}
	if result.RowsAffected > 0 {
		if receipt.ChangeHash != changeHash {
			return false, ErrMultiKeyConflict
		}
		return true, nil
	}
	// Lock by wallet ID, never the browser's row order. Reject detached keys:
	// their historic wallets remain available only to outstanding settlements.
	var wallets []MultiKeyWallet
	if err := lockForUpdate(tx).Where("channel_id = ? AND key_id IN ?", channel.Id, change.KeyIDs).Order("id").Find(&wallets).Error; err != nil {
		return false, err
	}
	if len(wallets) != len(change.KeyIDs) {
		return false, ErrMultiKeyConflict
	}
	current := make(map[string]bool)
	for _, key := range channel.GetKeys() {
		current[MultiKeyFingerprint(key)] = true
	}
	entries := make([]MultiKeyLedgerEntry, 0, len(wallets))
	for _, w := range wallets {
		if !current[w.Fingerprint] {
			return false, ErrMultiKeyConflict
		}
		before := w.BalanceNano
		kind := "configure"
		if change.RechargeNano != nil {
			if !w.BalanceEnabled {
				return false, ErrMultiKeyBalanceDisabled
			}
			if w.BalanceNano > common.MaxWalletQuota-*change.RechargeNano || w.RechargedNano > math.MaxInt64-*change.RechargeNano {
				return false, ErrMultiKeyInvalid
			}
			w.BalanceNano += *change.RechargeNano
			w.RechargedNano += *change.RechargeNano
			kind = "recharge"
		}
		if change.Remark != nil {
			w.Remark = *change.Remark
		}
		if change.BalanceEnabled != nil {
			w.BalanceEnabled = *change.BalanceEnabled
		}
		if change.DiscountBPS != nil {
			w.DiscountBPS = *change.DiscountBPS
		}
		if change.MaxConcurrency != nil {
			w.MaxConcurrency = *change.MaxConcurrency
		}
		if change.BalanceNano != nil {
			if !w.BalanceEnabled {
				return false, ErrMultiKeyBalanceDisabled
			}
			if *change.ExpectedBalanceNano != before || before < *change.BalanceNano-math.MaxInt64 {
				return false, ErrMultiKeyConflict
			}
			w.BalanceNano = *change.BalanceNano
		}
		if err := tx.Model(&w).Select("Remark", "BalanceEnabled", "BalanceNano", "RechargedNano", "DiscountBPS", "MaxConcurrency").Updates(&w).Error; err != nil {
			return false, err
		}
		entries = append(entries, MultiKeyLedgerEntry{
			KeyID: w.KeyID, ChannelID: channel.Id, Kind: kind, ChangeHash: changeHash, OperationID: operation,
			OperatorID: change.OperatorID, Note: change.Note, Remark: w.Remark, DiscountBPS: w.DiscountBPS,
			BeforeNano: before, AfterNano: w.BalanceNano, AmountNano: w.BalanceNano - before,
		})
	}
	return false, tx.CreateInBatches(&entries, 50).Error
}

const (
	multiKeyRequestTTL = 5 * 60
	multiKeyTaskTTL    = 7 * 24 * 60 * 60
)

// Only retry known transient contention, never an ambiguous transport failure.
// SQLite lacks row locks: two readers racing to upgrade to writers must retry
// the whole transaction so the loser observes the winning reservation.
func multiKeyTransaction(change func(*gorm.DB) error) error {
	for attempt := 0; ; attempt++ {
		err := DB.Transaction(change)
		if err == nil || attempt >= 15 || !isRetryableBillingAdmissionReserveError(err) {
			return err
		}
		time.Sleep(billingAdmissionReserveRetryDelay(attempt))
	}
}

// AcquireMultiKeyLease serializes decisions for one wallet, never a full pool.
// No database transaction is kept open for the upstream operation.
func AcquireMultiKeyLease(wallet *MultiKeyWallet) (*MultiKeyLease, error) {
	if wallet == nil || wallet.ID <= 0 || wallet.KeyID == "" {
		return nil, ErrMultiKeyInvalid
	}
	var lease MultiKeyLease
	err := multiKeyTransaction(func(tx *gorm.DB) error {
		var w MultiKeyWallet
		if err := lockForUpdate(tx).Where("id = ? AND channel_id = ? AND key_id = ?", wallet.ID, wallet.ChannelID, wallet.KeyID).Take(&w).Error; err != nil {
			return err
		}
		var u multiKeyUsage
		if err := liveMultiKeyUsage(tx, w.ChannelID).Where("key_id = ?", w.KeyID).Find(&u).Error; err != nil {
			return err
		}
		if (w.MaxConcurrency > 0 && u.InFlight >= w.MaxConcurrency) || (w.BalanceEnabled && w.BalanceNano <= u.ReservedNano) {
			return ErrMultiKeyUnavailable
		}
		lease = MultiKeyLease{
			ID: common.GetUUID(), WalletID: w.ID, ChannelID: w.ChannelID, KeyID: w.KeyID, Remark: w.Remark,
			BalanceEnabled: w.BalanceEnabled, DiscountBPS: w.DiscountBPS, InFlight: u.InFlight + 1,
			HoldConcurrency: true, ExpiresAt: common.GetTimestamp() + multiKeyRequestTTL,
		}
		return tx.Create(&lease).Error
	})
	if err != nil {
		return nil, err
	}
	return &lease, nil
}

// Link the lease before a job can reach its terminal state. Recovery verifies
// the task's private lease ID before applying any debit, including media retries.
func BindMultiKeyTaskID(leaseID, taskID string) error {
	if leaseID == "" || taskID == "" {
		return ErrMultiKeyInvalid
	}
	return multiKeyTransaction(func(tx *gorm.DB) error {
		return tx.Model(&MultiKeyLease{}).Where("id = ? AND (task_id IS NULL OR task_id = '' OR task_id = ?)", leaseID, taskID).
			Update("task_id", taskID).Error
	})
}

func LoadMultiKeyLease(leaseID string) (*MultiKeyLease, error) {
	var lease MultiKeyLease
	if err := DB.Where("id = ?", leaseID).Take(&lease).Error; err != nil {
		return nil, err
	}
	return &lease, nil
}

// Replaces rather than adds to a previous estimate for this attempt.
func ReserveMultiKeyLease(lease *MultiKeyLease, costUSD decimal.Decimal) error {
	if lease == nil {
		return nil
	}
	return multiKeyTransaction(func(tx *gorm.DB) error {
		var l MultiKeyLease
		if err := lockForUpdate(tx).Where("id = ?", lease.ID).Take(&l).Error; err != nil {
			return err
		}
		if !l.BalanceEnabled {
			return nil
		}
		estimate, err := DiscountMultiKeyCost(costUSD, l.DiscountBPS)
		if err != nil {
			return err
		}
		var w MultiKeyWallet
		if err := lockForUpdate(tx).Where("id = ?", l.WalletID).Take(&w).Error; err != nil {
			return err
		}
		var usage multiKeyUsage
		if err := liveMultiKeyUsage(tx, l.ChannelID).Where("key_id = ? AND id <> ?", l.KeyID, l.ID).Find(&usage).Error; err != nil {
			return err
		}
		if l.ExpiresAt <= common.GetTimestamp() || w.BalanceNano <= usage.ReservedNano || estimate > w.BalanceNano-usage.ReservedNano {
			return ErrMultiKeyUnavailable
		}
		return tx.Model(&l).Update("reserved_nano", estimate).Error
	})
}

// Promotion preserves the reserved funds even in submit-only concurrency mode.
// A task first recorded as pending can release its slot on receipt of the ID.
func PromoteMultiKeyLease(lease *MultiKeyLease, holdConcurrency bool) error {
	if lease == nil {
		return nil
	}
	return EnsureAsyncMultiKeyLeases([]string{lease.ID}, holdConcurrency)
}

// EnsureAsyncMultiKeyLeases also lets polling repair an interrupted transfer.
// Gate the write on the old state: repeated polls do not rewrite fresh leases
// or reacquire slots already released when the provider accepted submission.
func EnsureAsyncMultiKeyLeases(ids []string, holdConcurrency bool) error {
	now := common.GetTimestamp()
	fields := map[string]any{"async": true, "expires_at": now + multiKeyTaskTTL}
	condition := "(async = ? OR expires_at < ?)"
	args := []any{false, now + multiKeyTaskTTL - 86400}
	if !holdConcurrency {
		fields["hold_concurrency"] = false
		condition = "(async = ? OR expires_at < ? OR hold_concurrency = ?)"
		args = append(args, true)
	}
	for batch := range slices.Chunk(ids, 100) {
		err := multiKeyTransaction(func(tx *gorm.DB) error {
			return tx.Model(&MultiKeyLease{}).Where("id IN ? AND expires_at > ?", batch, now).
				Where(condition, args...).Updates(fields).Error
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func RenewMultiKeyLease(lease *MultiKeyLease) error {
	if lease == nil {
		return nil
	}
	now := common.GetTimestamp()
	// A late heartbeat must never revive a reclaimed slot. Do not shorten
	// promoted leases when a request heartbeat races task submission.
	// Give CASE a numeric type even when PostgreSQL receives untyped binds.
	return DB.Model(&MultiKeyLease{}).Where("id = ? AND expires_at > ? AND expires_at < ?", lease.ID, now, now+multiKeyTaskTTL-86400).
		Update("expires_at", gorm.Expr("CASE WHEN async THEN CAST(? AS DECIMAL(20,0)) ELSE ? END", now+multiKeyTaskTTL, now+multiKeyRequestTTL)).Error
}

func ReleaseMultiKeyLease(lease *MultiKeyLease) error {
	if lease == nil || lease.Settled {
		return nil
	}
	return multiKeyTransaction(func(tx *gorm.DB) error {
		return tx.Where("id = ?", lease.ID).Delete(&MultiKeyLease{}).Error
	})
}

// SettleMultiKeyLease charges actual upstream cost once, even for duplicate
// callbacks. A larger-than-estimated response can overdraw the wallet. Keep
// that debit visible: a later recharge must fund it before routing resumes.
func SettleMultiKeyLease(leaseID string, costUSD decimal.Decimal) (*MultiKeyLedgerEntry, error) {
	if leaseID == "" {
		return nil, ErrMultiKeyInvalid
	}
	var entry MultiKeyLedgerEntry
	err := multiKeyTransaction(func(tx *gorm.DB) error {
		return settleMultiKeyLease(tx, leaseID, costUSD, &entry)
	})
	if err != nil {
		return nil, err
	}
	return &entry, nil
}

// Midjourney persists its terminal status and the receipt in one transaction.
func settleMultiKeyLease(tx *gorm.DB, leaseID string, costUSD decimal.Decimal, entry *MultiKeyLedgerEntry) error {
	operation := "consume:" + leaseID
	*entry = MultiKeyLedgerEntry{}
	var lease MultiKeyLease
	result := lockForUpdate(tx).Where("id = ?", leaseID).Limit(1).Find(&lease)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		if err := tx.Where("operation_id = ?", operation).Take(entry).Error; err != nil {
			return err
		}
		cost, err := DiscountMultiKeyCost(costUSD, entry.DiscountBPS)
		if err != nil {
			return err
		}
		if cost != entry.CostNano {
			return ErrMultiKeyConflict
		}
		return nil
	}
	cost, err := DiscountMultiKeyCost(costUSD, lease.DiscountBPS)
	if err != nil {
		return err
	}
	var w MultiKeyWallet
	if err := lockForUpdate(tx).Where("id = ?", lease.WalletID).Take(&w).Error; err != nil {
		return err
	}
	before := w.BalanceNano
	if w.UsedNano > math.MaxInt64-cost {
		return ErrMultiKeyInvalid
	}
	w.UsedNano += cost
	if lease.BalanceEnabled {
		if before < math.MinInt64+cost {
			return ErrMultiKeyInvalid
		}
		w.BalanceNano -= cost
	}
	if err := tx.Model(&w).Select("BalanceNano", "UsedNano").Updates(&w).Error; err != nil {
		return err
	}
	*entry = MultiKeyLedgerEntry{
		OperationID: operation, KeyID: w.KeyID, ChannelID: w.ChannelID, Kind: "consume", Remark: lease.Remark,
		DiscountBPS: lease.DiscountBPS, InFlight: lease.InFlight, BeforeNano: before, AfterNano: w.BalanceNano,
		AmountNano: w.BalanceNano - before, CostNano: cost,
	}
	if err := tx.Create(entry).Error; err != nil {
		return err
	}
	return tx.Delete(&lease).Error
}
