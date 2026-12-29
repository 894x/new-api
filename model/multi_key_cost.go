package model

import (
	"errors"
	"fmt"
	"maps"
	"math"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

const multiKeyCostContext = "multi_key_cost_snapshot"

// CaptureMultiKeyCost freezes the selected provider's rules before submission.
// A nil snapshot excludes balance-managed keys; a configured zero is valid.
func CaptureMultiKeyCost(channelID int, modelName string) *TaskCostSnapshot {
	if DB == nil || channelID <= 0 {
		return nil
	}
	cost := captureGrossProfit(channelID, modelName)
	switch cost.CostUnit {
	case CostTaskExpression, CostRelayExpression:
		if _, err := billingexpr.CompileFromCache(cost.Expression); err != nil {
			return nil
		}
	default:
		if cost.ChannelDiscount == nil && cost.UnitPrice == nil || validateChannelCost(cost.CostUnit, cost.UnitPrice, cost.ChannelDiscount) != nil {
			return nil
		}
	}
	cost.QuotaPerUnit = common.QuotaPerUnit
	return &TaskCostSnapshot{consumeGrossProfit: cost}
}

func SetMultiKeyCost(c *gin.Context, snapshot *TaskCostSnapshot) {
	c.Set(multiKeyCostContext, snapshot)
}

func GetMultiKeyCost(c *gin.Context) *TaskCostSnapshot {
	v, _ := c.Get(multiKeyCostContext)
	snapshot, _ := v.(*TaskCostSnapshot)
	return snapshot
}

// EstimateMultiKeyUSD prices an attempt before the per-key discount. The quota
// is in original, pre-group quota units. Never mutate the settlement snapshot.
func (s *TaskCostSnapshot) EstimateMultiKeyUSD(tokens billingexpr.TokenParams, input billingexpr.RequestInput, originalQuota decimal.Decimal) (decimal.Decimal, error) {
	if s == nil {
		return decimal.Zero, errors.New("missing upstream price")
	}
	cost := s.consumeGrossProfit
	switch cost.CostUnit {
	case CostRelayExpression:
		cost.evaluateCost(tokens, input)
	case CostTaskExpression:
		frozen := *s
		if input.Usage != nil {
			frozen.Usage = nil
			frozen.SetUsage(input.Usage)
		}
		if frozen.Request == nil {
			frozen.Request = &input
		}
		facts := *frozen.Request
		facts.Usage = frozen.Usage
		for key := range billingexpr.UsedUsageKeys(cost.Expression) {
			if _, ok := facts.Usage[key]; !ok {
				return decimal.Zero, errors.New("missing upstream usage estimate")
			}
		}
		cost.evaluateCost(tokens, facts)
	case CostPerImage, CostPerSecond, CostPerRequest:
		var quantity float64
		switch cost.CostUnit {
		case CostPerImage:
			if input.ImageCount != nil {
				quantity = float64(*input.ImageCount)
			} else {
				quantity, _ = input.Usage["image_count"].(float64)
			}
		case CostPerSecond:
			quantity, _ = input.Usage["seconds"].(float64)
		}
		cost.Quantity = &quantity
		cost.calculateCost(RecordConsumeLogParams{})
	default:
		if cost.ChannelDiscount == nil || ValidateChannelCostDiscount(cost.ChannelDiscount) != nil ||
			cost.QuotaPerUnit <= 0 || math.IsNaN(cost.QuotaPerUnit) || math.IsInf(cost.QuotaPerUnit, 0) {
			return decimal.Zero, errors.New("invalid upstream cost discount")
		}
		if *cost.ChannelDiscount == 0 {
			return decimal.Zero, nil
		}
		if originalQuota.IsNegative() {
			return decimal.Zero, errors.New("missing original quota")
		}
		return originalQuota.Mul(decimal.NewFromFloat(*cost.ChannelDiscount)).Div(decimal.NewFromFloat(cost.QuotaPerUnit)), nil
	}
	return cost.upstreamUSD()
}

func (s *consumeGrossProfit) upstreamUSD() (decimal.Decimal, error) {
	if s.CostUSD == nil {
		return decimal.Zero, fmt.Errorf("upstream cost unknown: %s", s.Reason)
	}
	return decimal.NewFromString(*s.CostUSD)
}

// Rollup repairs may run without the original lease. Use its frozen discount
// and exactly the same rounding as the independent key ledger.
func (s *consumeGrossProfit) applyKeyDiscount(discountBPS int) {
	if s.CostUSD == nil {
		return
	}
	cost, err := s.upstreamUSD()
	if err == nil {
		var nano int64
		nano, err = DiscountMultiKeyCost(cost, discountBPS)
		if err == nil {
			s.CostUSD = common.GetPointer(MultiKeyUSD(nano).String())
			return
		}
	}
	s.CostUSD, s.Reason = nil, "billing_metadata_missing"
}

// SettleMultiKeyUsage accounts for synchronous provider work independently of
// customer billing and log persistence. Returns true if it also recorded profit.
func SettleMultiKeyUsage(c *gin.Context, params RecordConsumeLogParams) bool {
	if c == nil {
		return false
	}
	if params.Other == nil {
		params.Other = NewLogOther()
	}
	if mj, ok := c.Get("multi_key_mj_submission"); ok {
		if task, ok := mj.(*Midjourney); ok && task != nil && task.ChannelId == params.ChannelId {
			return task.recordManagedKeyProfit(c, params.Other)
		}
	}
	if task := params.Task; task != nil {
		if task.PrivateData.MultiKeyLeaseID == "" || !common.LogConsumeEnabled {
			return false
		}
		// Submission handed the lease to the durable task. Never settle it
		// here: the terminal transition, not logging, owns the debit.
		if value, ok := c.Get("multi_key_task_lease"); ok {
			if submitted, ok := value.(MultiKeyLease); ok && submitted.ID == task.PrivateData.MultiKeyLeaseID {
				params.Other.SetAdmin("multi_key", submitted.adminLog(c.GetString("multi_key_route")))
			}
		}
		AppendTaskMultiKeyInfo(task, params.Other)
		return false
	}
	lease := GetMultiKeyLease(c)
	if lease == nil || params.ChannelId != lease.ChannelID {
		return false
	}
	if params.Other.public["violation_fee"] == true {
		return false
	}
	admin := lease.adminLog(c.GetString("multi_key_route"))
	params.Other.SetAdmin("multi_key", admin)
	var cost consumeGrossProfit
	if frozen := GetMultiKeyCost(c); frozen != nil {
		cost = frozen.consumeGrossProfit
		params.Other.SetPublic("quota_per_unit", cost.QuotaPerUnit)
		cost.calculateCost(params)
	} else {
		cost = consumeGrossProfit{Version: 2, Reason: "discount_unconfigured"}
	}

	base, err := cost.upstreamUSD()
	if err == nil {
		admin["cost_usd"] = base.String()
		entry, settleErr := SettleMultiKeyLease(lease.ID, base)
		err = settleErr
		if err == nil {
			lease.Settled = true
			entry.addAdminAmounts(admin, lease.BalanceEnabled)
		} else {
			admin["state"] = "failed"
		}
	} else {
		admin["state"] = "unknown"
	}
	if err != nil && lease.BalanceEnabled {
		// Do not let request cleanup turn an ambiguous debit into a refund.
		holdErr := PromoteMultiKeyLease(lease, false)
		SetMultiKeyLease(c, nil)
		logger.LogError(c, fmt.Sprintf("multi-key debit requires reconciliation for lease %s: %v", lease.ID, errors.Join(err, holdErr)))
	} else if err != nil && cost.CostUSD != nil {
		logger.LogError(c, fmt.Sprintf("multi-key cost tracking failed for lease %s: %v", lease.ID, err))
	}
	cost.applyKeyDiscount(lease.DiscountBPS)
	params.Other.SetRoot("gross_profit", cost)
	return true
}

func (l *MultiKeyLease) adminLog(route string) map[string]any {
	return map[string]any{
		"key_id": l.KeyID, "nickname": l.Remark, "discount": float64(l.DiscountBPS) / 10000,
		"concurrency": l.InFlight, "route": route, "state": "pending",
	}
}

func (e *MultiKeyLedgerEntry) addAdminAmounts(admin map[string]any, tracked bool) {
	admin["state"] = "settled"
	admin["charged_usd"] = MultiKeyUSD(e.CostNano).String()
	if tracked {
		admin["before_usd"] = MultiKeyUSD(e.BeforeNano).String()
		admin["after_usd"] = MultiKeyUSD(e.AfterNano).String()
	}
}

// AppendTaskMultiKeyInfo records a receipt when it already exists. A delta
// can precede the terminal debit, so its projection remains pending until read.
func AppendTaskMultiKeyInfo(task *Task, other *LogOther) {
	if task == nil || task.PrivateData.MultiKeyLeaseID == "" || other == nil || !common.LogConsumeEnabled {
		return
	}
	admin, _ := other.adminInfo["multi_key"].(map[string]any)
	if admin == nil {
		admin = map[string]any{"state": "pending", "discount": float64(task.PrivateData.MultiKeyDiscountBPS) / 10000}
		other.SetAdmin("multi_key", admin)
	}
	if task.Status == TaskStatusFailure {
		admin["state"] = "failed"
		return
	}
	if task.Status != TaskStatusSuccess {
		return
	}
	receipts, err := MultiKeyTaskReceipts([]*Task{task})
	if err != nil {
		common.SysError("cannot load task key receipt: " + err.Error())
		return
	}
	maps.Copy(admin, receipts[task.PrivateData.MultiKeyLeaseID])
}

// MultiKeyTaskReceipts serves a bounded admin log page from the primary DB.
// A provider can finish without a customer quota delta or a second log entry.
// Do not mutate append-only logs or issue a transaction for every displayed row.
func MultiKeyTaskReceipts(tasks []*Task) (map[string]map[string]any, error) {
	byOperation := make(map[string]*Task)
	var operations []string
	for _, task := range tasks {
		if task == nil || task.Status != TaskStatusSuccess || task.PrivateData.MultiKeyLeaseID == "" {
			continue
		}
		operation := "consume:" + task.PrivateData.MultiKeyLeaseID
		byOperation[operation] = task
		operations = append(operations, operation)
	}
	if len(operations) == 0 {
		return nil, nil
	}
	var receipts []MultiKeyLedgerEntry
	if err := DB.Where("operation_id IN ?", operations).Find(&receipts).Error; err != nil {
		return nil, err
	}
	result := make(map[string]map[string]any, len(receipts))
	for _, receipt := range receipts {
		task := byOperation[receipt.OperationID]
		if task == nil || receipt.ChannelID != task.ChannelId {
			continue
		}
		admin := map[string]any{"key_id": receipt.KeyID, "nickname": receipt.Remark, "discount": float64(receipt.DiscountBPS) / 10000, "concurrency": receipt.InFlight}
		receipt.addAdminAmounts(admin, receipt.AmountNano != 0)
		if frozen := task.PrivateData.GrossProfit; frozen != nil && task.PrivateData.BillingContext != nil {
			cost := frozen.consumeGrossProfit
			cost.calculateCost(task.completedTaskCostParams())
			if cost.CostUSD != nil {
				admin["cost_usd"] = *cost.CostUSD
			}
		}
		result[task.PrivateData.MultiKeyLeaseID] = admin
	}
	return result, nil
}

// SettleMultiKeyTask uses only the persisted task's provider facts and pricing.
// SettleMultiKeyLease is idempotent even after its lease has been consumed.
func SettleMultiKeyTask(task *Task) error {
	if task == nil || task.Status != TaskStatusSuccess || task.PrivateData.MultiKeyLeaseID == "" {
		return nil
	}
	id := task.PrivateData.MultiKeyLeaseID
	var err error
	if frozen := task.PrivateData.GrossProfit; frozen != nil && task.PrivateData.BillingContext != nil {
		cost := frozen.consumeGrossProfit
		cost.calculateCost(task.completedTaskCostParams())
		var base decimal.Decimal
		base, err = cost.upstreamUSD()
		if err == nil {
			_, err = SettleMultiKeyLease(id, base)
			if err == nil {
				return nil
			}
		}
	} else {
		err = errors.New("missing upstream task price snapshot")
	}
	lease, loadErr := LoadMultiKeyLease(id)
	if errors.Is(loadErr, gorm.ErrRecordNotFound) && task.PrivateData.GrossProfit == nil {
		return nil
	}
	if loadErr != nil {
		return errors.Join(err, loadErr)
	}
	if !lease.BalanceEnabled {
		return ReleaseMultiKeyLease(lease)
	}
	return errors.Join(err, PromoteMultiKeyLease(lease, false))
}
