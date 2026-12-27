package model

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	HookRequestError = "request.error_logged"
	HookTopUp        = "topup.succeeded"
)

type HookEndpoint struct {
	ID            string `gorm:"primaryKey;size:40" json:"id"`
	Version       int64  `json:"version"`
	Name          string `gorm:"size:128" json:"name"`
	Host          string `gorm:"size:255" json:"host"`
	Credentials   string `gorm:"type:text" json:"-"`
	Enabled       bool   `json:"enabled"`
	Errors        bool   `json:"errors"`
	TopUps        bool   `json:"topups"`
	Filters       string `gorm:"type:text" json:"-"`
	Revision      int64  `json:"revision"`
	ErrorRevision int64  `json:"-"`
	TopUpSince    int64  `json:"-"`
	TopUpWindows  string `gorm:"type:text" json:"-"`
	CreatedBy     int    `json:"-"`
	UpdatedBy     int    `json:"-"`
	UpdatedAt     int64  `json:"updated_at"`
}

type HookFilters struct {
	Channels    []int    `json:"channels"`
	Models      []string `json:"models"`
	StatusCodes []int    `json:"status_codes"`
	Providers   []string `json:"providers"`
}

func (f HookFilters) Valid() bool {
	if len(f.Channels)+len(f.Models)+len(f.StatusCodes)+len(f.Providers) > 200 {
		return false
	}
	for _, id := range f.Channels {
		if id <= 0 {
			return false
		}
	}
	for _, name := range f.Models {
		if strings.TrimSpace(name) == "" || len(name) > 256 {
			return false
		}
	}
	for _, status := range f.StatusCodes {
		if status < 100 || status > 599 {
			return false
		}
	}
	for _, provider := range f.Providers {
		if !slices.Contains([]string{PaymentProviderWechatPay, PaymentProviderEpay, PaymentProviderStripe, PaymentProviderCreem, PaymentProviderWaffo, PaymentProviderWaffoPancake}, provider) {
			return false
		}
	}
	return true
}

// An unreadable or null filter must never silently become an unrestricted subscription.
func (ep HookEndpoint) ParseFilters() (HookFilters, bool) {
	var f *HookFilters
	if err := common.UnmarshalJsonStr(ep.Filters, &f); err != nil || f == nil || !f.Valid() {
		return HookFilters{}, false
	}
	return *f, true
}

type HookTarget struct {
	ID       string
	Revision int64
}

type HookEvent struct {
	ID        string `gorm:"primaryKey;size:40"`
	Type      string `gorm:"size:32;uniqueIndex:hook_source"`
	SourceKey string `gorm:"size:64;uniqueIndex:hook_source"`
	OrderID   int    `json:"-"`
	CreatedAt int64  `gorm:"index"`
	Payload   string `gorm:"type:text"`
}

type HookDelivery struct {
	ID            int64  `json:"id"`
	EventID       string `gorm:"size:40;uniqueIndex:hook_target" json:"event_id"`
	EndpointID    string `gorm:"size:40;uniqueIndex:hook_target;index" json:"endpoint_id"`
	Revision      int64  `json:"-"`
	Type          string `gorm:"size:32;index:hook_due" json:"type"`
	Status        string `gorm:"size:16;index:hook_due;index:hook_cleanup" json:"status"`
	NextAttemptAt int64  `gorm:"index:hook_due" json:"next_attempt_at"`
	Lease         string `gorm:"size:40" json:"-"`
	Attempts      int    `json:"attempts"`
	HTTPStatus    int    `json:"http_status"`
	DurationMS    int64  `json:"duration_ms"`
	Failure       string `gorm:"size:32" json:"failure"`
	ReplayedBy    int    `json:"replayed_by"`
	CreatedAt     int64  `json:"created_at"`
	UpdatedAt     int64  `gorm:"index:hook_cleanup" json:"updated_at"`
}

// Registered once before serving requests. Only performs non-blocking admission.
var ErrorLogWritten func(*Log)
var legacyTopUpSchema atomic.Bool

func topUpMarkerAvailable(db *gorm.DB) bool {
	for _, field := range []string{"HookPendingAt", "HookPaidMinor", "HookCurrency"} {
		if !db.Migrator().HasColumn(&TopUp{}, field) {
			return false
		}
	}
	return true
}

// TopUpReceipt contains only provider-confirmed payment details, never inputs to quota calculation.
type TopUpReceipt struct {
	AmountMinor int64
	Currency    string
}

// Persist the receipt in the existing order update. Neither subscription
// configuration nor the delivery database is consulted in this transaction.
func creditOnlineTopUp(tx *gorm.DB, order *TopUp, quota int, updates map[string]any, receipt TopUpReceipt) error {
	now := time.Now()
	order.CompleteTime, order.Status = now.Unix(), common.TopUpStatusSuccess
	fields := map[string]any{
		"status": order.Status, "complete_time": order.CompleteTime, "payment_method": order.PaymentMethod,
	}
	if order.ProviderTransactionId != "" {
		fields["provider_transaction_id"] = order.ProviderTransactionId
	}
	if !legacyTopUpSchema.Load() {
		fields["credited_quota"] = quota
		fields["hook_pending_at"] = now.UnixNano()
		currency := strings.ToUpper(receipt.Currency)
		if receipt.AmountMinor > 0 && len(currency) == 3 && strings.Trim(currency, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") == "" {
			fields["hook_paid_minor"] = receipt.AmountMinor
			fields["hook_currency"] = currency
		}
	} else {
		common.SysError(common.LogText("online top-up hook marker unavailable for order %d: schema upgrade pending", order.Id))
	}
	result := tx.Table(tx.NamingStrategy.TableName("TopUp")).Where("id = ? AND status = ?", order.Id, common.TopUpStatusPending).Updates(fields)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrTopUpStatusInvalid
	}
	return creditTopUpQuota(tx, order.UserId, quota, updates)
}

func NewHook(kind, source string, timestamp int64, data any, test bool) (HookEvent, error) {
	id := "evt_" + common.GetUUID()
	if source == "" {
		source = id
	}
	envelope := map[string]any{"id": id, "type": kind, "version": 1, "occurred_at": time.Unix(timestamp, 0).UTC().Format(time.RFC3339), "data": data}
	if test {
		envelope["test"] = true
	}
	payload, err := common.Marshal(envelope)
	return HookEvent{ID: id, Type: kind, SourceKey: source, CreatedAt: timestamp, Payload: string(payload)}, err
}

// Closed intervals belong to the current destination and provider revision.
// Pausing ends eligibility for new receipts without invalidating older ones.
type topUpWindow struct {
	From  int64 `json:"from"`
	Until int64 `json:"until"`
}

func (ep *HookEndpoint) SetTopUpSubscription(enabled, subscribed, changed bool, now int64) error {
	wasActive := ep.Enabled && ep.TopUps
	active := enabled && subscribed
	if changed || !subscribed {
		ep.TopUpWindows = ""
		ep.TopUpSince = 0
	} else if wasActive && !active {
		var windows []topUpWindow
		if ep.TopUpWindows != "" {
			if err := common.UnmarshalJsonStr(ep.TopUpWindows, &windows); err != nil {
				return err
			}
		}
		windows = append(windows, topUpWindow{From: ep.TopUpSince, Until: now})
		raw, err := common.Marshal(windows)
		if err != nil {
			return err
		}
		ep.TopUpWindows = string(raw)
	}
	if active && (changed || !wasActive) {
		ep.TopUpSince = now
	}
	ep.Enabled, ep.TopUps = enabled, subscribed
	return nil
}

type topUpSubscription struct {
	endpoint       HookEndpoint
	windows        []topUpWindow
	providers      []string
	invalid        bool
	invalidWindows bool
}

func (s topUpSubscription) activeAt(at int64) bool {
	if s.endpoint.Enabled && at >= s.endpoint.TopUpSince {
		return true
	}
	for _, window := range s.windows {
		if window.From <= at && at < window.Until {
			return true
		}
	}
	return false
}

// Each write is a separate, idempotent statement. In particular, the SQLite
// writer lock is never held while preparing the next record or doing network I/O.
func DispatchTopUpHooks(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	db := DB.Session(&gorm.Session{Context: ctx, SkipDefaultTransaction: true})
	if legacyTopUpSchema.Load() {
		if !topUpMarkerAvailable(db) {
			return nil
		}
		legacyTopUpSchema.Store(false)
	}
	var orders []TopUp
	if err := db.Where("hook_pending_at > ? AND status = ? AND (hook_retry_at IS NULL OR hook_retry_at <= ?)", 0, common.TopUpStatusSuccess, common.GetTimestamp()).
		Order("COALESCE(hook_retry_at, 0), hook_pending_at, id").Limit(50).Find(&orders).Error; err != nil {
		return err
	}
	if len(orders) == 0 {
		return nil
	}
	var endpoints []HookEndpoint
	if err := db.Select("id", "revision", "enabled", "filters", "top_up_since", "top_up_windows").Where(&HookEndpoint{TopUps: true}).Find(&endpoints).Error; err != nil {
		return err
	}
	subscriptions := make([]topUpSubscription, 0, len(endpoints))
	for _, ep := range endpoints {
		s := topUpSubscription{endpoint: ep}
		if ep.TopUpWindows != "" {
			s.invalidWindows = common.UnmarshalJsonStr(ep.TopUpWindows, &s.windows) != nil || s.windows == nil
		}
		f, valid := ep.ParseFilters()
		s.invalid = !valid
		s.providers = f.Providers
		subscriptions = append(subscriptions, s)
	}
	var failures []error
	for _, order := range orders {
		if err := ctx.Err(); err != nil {
			return errors.Join(err, errors.Join(failures...))
		}
		if err := dispatchTopUpReceipt(db, order, subscriptions); err != nil {
			failures = append(failures, fmt.Errorf("order %d: %w", order.Id, err))
			// Keep the original eligibility timestamp and give later orders a turn.
			result := db.Table(db.NamingStrategy.TableName("TopUp")).Where("id = ? AND hook_pending_at = ?", order.Id, order.HookPendingAt).
				Update("hook_retry_at", common.GetTimestamp()+30)
			if result.Error != nil {
				failures = append(failures, result.Error)
			}
		}
	}
	return errors.Join(failures...)
}

func dispatchTopUpReceipt(db *gorm.DB, order TopUp, subscriptions []topUpSubscription) error {
	ctx, cancel := context.WithTimeout(db.Statement.Context, 500*time.Millisecond)
	defer cancel()
	db = db.WithContext(ctx)
	var targets []HookTarget
	var unresolved error
	for _, s := range subscriptions {
		if s.invalidWindows {
			unresolved = fmt.Errorf("invalid subscription intervals for endpoint %s", s.endpoint.ID)
			continue
		}
		if !s.activeAt(order.HookPendingAt) {
			continue
		}
		if s.invalid {
			unresolved = fmt.Errorf("invalid filters for endpoint %s", s.endpoint.ID)
			continue
		}
		if len(s.providers) == 0 || slices.Contains(s.providers, order.PaymentProvider) {
			targets = append(targets, HookTarget{s.endpoint.ID, s.endpoint.Revision})
		}
	}
	if len(targets) > 0 {
		data := map[string]any{
			"order_id": order.Id, "trade_no": order.TradeNo, "user_id": order.UserId,
			"payment_provider": order.PaymentProvider, "payment_method": order.PaymentMethod, "credited_quota": order.CreditedQuota,
		}
		if order.HookPaidMinor > 0 && order.HookCurrency != "" {
			data["paid_amount_minor"] = order.HookPaidMinor
			data["currency"] = order.HookCurrency
		}
		event, err := NewHook(HookTopUp, strconv.Itoa(order.Id), order.CompleteTime, data, false)
		if err != nil {
			return err
		}
		event.OrderID = order.Id
		// A different scanner or a partial previous run may already own this
		// source. Always recover its original ID, including on MySQL no-op inserts.
		conflict := clause.OnConflict{DoNothing: true}
		if err := db.Clauses(conflict).Create(&event).Error; err != nil {
			return err
		}
		var stored HookEvent
		if err := db.Select("id").Where("type = ? AND source_key = ?", HookTopUp, event.SourceKey).First(&stored).Error; err != nil {
			return err
		}
		deliveries := make([]HookDelivery, 0, len(targets))
		for _, target := range targets {
			deliveries = append(deliveries, HookDelivery{
				EventID: stored.ID, EndpointID: target.ID, Revision: target.Revision,
				Type: HookTopUp, Status: "pending", NextAttemptAt: order.CompleteTime,
			})
		}
		if err := db.Clauses(conflict).CreateInBatches(deliveries, 50).Error; err != nil {
			return err
		}
	}
	if unresolved != nil {
		return unresolved
	}
	// A crash before this last statement leaves a retryable marker. Unique
	// source and target keys above preserve already delivered results on retry.
	return db.Table(db.NamingStrategy.TableName("TopUp")).
		Where("id = ? AND hook_pending_at = ? AND status = ?", order.Id, order.HookPendingAt, common.TopUpStatusSuccess).
		Updates(map[string]any{"hook_pending_at": 0, "hook_retry_at": 0}).Error
}
