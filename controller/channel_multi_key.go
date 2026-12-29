package controller

import (
	"errors"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service/authz"
	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

type MultiKeyManageRequest struct {
	ChannelId          int                   `json:"channel_id"`
	Action             string                `json:"action"`
	KeyIndex           *int                  `json:"key_index,omitempty"`
	KeyID              string                `json:"key_id,omitempty"`
	KeyIDs             []string              `json:"key_ids,omitempty"`
	Page               int                   `json:"page,omitempty"`
	PageSize           int                   `json:"page_size,omitempty"`
	Status             *int                  `json:"status,omitempty"`
	Mode               constant.MultiKeyMode `json:"mode,omitempty"`
	PrefixEnabled      *bool                 `json:"prefix_enabled,omitempty"`
	ReleaseOnSubmit    *bool                 `json:"release_on_submit,omitempty"`
	OperationID        string                `json:"operation_id,omitempty"`
	Remark             *string               `json:"remark,omitempty"`
	Note               string                `json:"note,omitempty"`
	Enabled            *bool                 `json:"enabled,omitempty"`
	BalanceEnabled     *bool                 `json:"balance_enabled,omitempty"`
	BalanceUSD         *string               `json:"balance_usd,omitempty"`
	ExpectedBalanceUSD *string               `json:"expected_balance_usd,omitempty"`
	AmountUSD          *string               `json:"amount_usd,omitempty"`
	Discount           *float64              `json:"discount,omitempty"`
	MaxConcurrency     *int                  `json:"max_concurrency,omitempty"`
}

type MultiKeyStatusResponse struct {
	Keys                []KeyStatus           `json:"keys"`
	Total               int                   `json:"total"`
	Page                int                   `json:"page"`
	PageSize            int                   `json:"page_size"`
	TotalPages          int                   `json:"total_pages"`
	TotalCount          int                   `json:"total_count"`
	EnabledCount        int                   `json:"enabled_count"`
	ManualDisabledCount int                   `json:"manual_disabled_count"`
	AutoDisabledCount   int                   `json:"auto_disabled_count"`
	AvailableCount      int                   `json:"available_count"`
	BalanceTracked      bool                  `json:"balance_tracked"`
	BalanceUSD          string                `json:"balance_usd"`
	ConsumedUSD         string                `json:"consumed_usd"`
	Concurrency         int                   `json:"concurrency"`
	MaxConcurrency      int                   `json:"max_concurrency"`
	Mode                constant.MultiKeyMode `json:"mode"`
	PrefixEnabled       bool                  `json:"prefix_enabled"`
	ReleaseOnSubmit     bool                  `json:"release_on_submit"`
}

type KeyStatus struct {
	Index          int     `json:"index"`
	Status         int     `json:"status"`
	DisabledTime   int64   `json:"disabled_time,omitempty"`
	Reason         string  `json:"reason,omitempty"`
	KeyPreview     string  `json:"key_preview"`
	KeyID          string  `json:"key_id"`
	Remark         string  `json:"remark"`
	BalanceEnabled bool    `json:"balance_enabled"`
	BalanceUSD     string  `json:"balance_usd"`
	ReservedUSD    string  `json:"reserved_usd"`
	ConsumedUSD    string  `json:"consumed_usd"`
	RechargedUSD   string  `json:"recharged_usd"`
	Discount       float64 `json:"discount"`
	MaxConcurrency int     `json:"max_concurrency"`
	Concurrency    int     `json:"concurrency"`
}

func (r *MultiKeyManageRequest) status(channel *model.Channel) (MultiKeyStatusResponse, error) {
	keys := channel.GetKeys()
	info := channel.ChannelInfo
	data := MultiKeyStatusResponse{
		TotalCount: len(keys), Page: r.Page, PageSize: r.PageSize, Mode: info.MultiKeyMode,
		PrefixEnabled: info.MultiKeyPrefix, ReleaseOnSubmit: info.MultiKeyReleaseOnSubmit,
	}
	if data.Mode == "" {
		data.Mode = constant.MultiKeyModeRandom
	}
	wallets, err := model.ListMultiKeyWallets(model.DB, channel)
	if err != nil {
		return data, err
	}
	balance, consumed := decimal.Zero, decimal.Zero
	unlimited := false
	seen := make(map[string]bool, len(keys))
	rows := make([]KeyStatus, 0, len(keys))
	for i, key := range keys {
		w := wallets[i]
		status := info.MultiKeyStatusList[i]
		switch status {
		case common.ChannelStatusManuallyDisabled:
			data.ManualDisabledCount++
		case common.ChannelStatusAutoDisabled:
			data.AutoDisabledCount++
		default:
			status = common.ChannelStatusEnabled
			data.EnabledCount++
		}
		if key != "" && status == common.ChannelStatusEnabled && (!w.BalanceEnabled || w.BalanceNano > w.ReservedNano) && (w.MaxConcurrency == 0 || w.InFlight < w.MaxConcurrency) {
			data.AvailableCount++
		}
		// Repeated credentials are separate legacy slots but share a wallet.
		if !seen[w.KeyID] {
			seen[w.KeyID] = true
			if w.BalanceEnabled {
				data.BalanceTracked = true
				balance = balance.Add(model.MultiKeyUSD(w.BalanceNano))
			}
			consumed = consumed.Add(model.MultiKeyUSD(w.UsedNano))
			data.Concurrency += w.InFlight
			data.MaxConcurrency += w.MaxConcurrency
			unlimited = unlimited || w.MaxConcurrency == 0
		}
		if r.Status != nil && *r.Status != status {
			continue
		}
		preview := "••••"
		if len(key) > 10 && !strings.HasPrefix(strings.TrimSpace(key), "{") {
			preview += key[len(key)-4:]
		}
		row := KeyStatus{
			Index: i, Status: status, KeyPreview: preview, KeyID: w.KeyID, Remark: w.Remark,
			BalanceEnabled: w.BalanceEnabled, BalanceUSD: model.MultiKeyUSD(w.BalanceNano).String(),
			ReservedUSD: model.MultiKeyUSD(w.ReservedNano).String(), ConsumedUSD: model.MultiKeyUSD(w.UsedNano).String(),
			RechargedUSD: model.MultiKeyUSD(w.RechargedNano).String(), Discount: float64(w.DiscountBPS) / 10000,
			MaxConcurrency: w.MaxConcurrency, Concurrency: w.InFlight,
		}
		if status != common.ChannelStatusEnabled {
			row.DisabledTime = info.MultiKeyDisabledTime[i]
			row.Reason = info.MultiKeyDisabledReason[i]
			if key != "" {
				row.Reason = strings.ReplaceAll(row.Reason, key, preview)
			}
		}
		rows = append(rows, row)
	}
	if unlimited {
		data.MaxConcurrency = 0
	}
	data.BalanceUSD, data.ConsumedUSD = balance.String(), consumed.String()
	data.Total = len(rows)
	data.TotalPages = max(1, (data.Total+data.PageSize-1)/data.PageSize)
	data.Page = min(data.Page, data.TotalPages)
	start := (data.Page - 1) * data.PageSize
	data.Keys = rows[start:min(start+data.PageSize, data.Total)]
	return data, nil
}

func (r *MultiKeyManageRequest) history(c *gin.Context) {
	if len(r.KeyIDs) != 1 || r.KeyIDs[0] == "" || r.Page > 1_000_000 {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	records, total, err := model.ListMultiKeyLedger(r.ChannelId, r.KeyIDs[0], (r.Page-1)*r.PageSize, r.PageSize)
	if err != nil {
		common.ApiErrorT(c, "Failed to load key balances")
		return
	}
	items := make([]gin.H, 0, len(records))
	for _, record := range records {
		kind := record.Kind
		if kind == "configure" {
			kind = "adjust"
		}
		items = append(items, gin.H{"id": record.ID, "type": kind, "amount_usd": model.MultiKeyUSD(record.AmountNano).String(),
			"balance_usd": model.MultiKeyUSD(record.AfterNano).String(), "note": record.Note,
			"created_at": record.CreatedAt, "operator_id": record.OperatorID,
			"cost_usd": model.MultiKeyUSD(record.CostNano).String(), "discount": float64(record.DiscountBPS) / 10000, "concurrency": record.InFlight})
	}
	common.ApiSuccess(c, gin.H{"items": items, "total": total})
}

// Reject scientific notation and excessive precision before decimal parsing.
// Only the expected value may be negative after an upstream overage.
var keyUSDPattern = regexp.MustCompile(`^-?[0-9]{1,10}(\.[0-9]{1,9})?$`)

func keyWalletAmount(raw *string, signed bool) (*int64, error) {
	if raw == nil {
		return nil, nil
	}
	if !keyUSDPattern.MatchString(*raw) || !signed && strings.HasPrefix(*raw, "-") {
		return nil, common.NewMessage("Invalid key balance amount")
	}
	amount, err := decimal.NewFromString(*raw)
	if err != nil {
		return nil, common.NewMessage("Invalid key balance amount")
	}
	nano, err := model.MultiKeyNanoUSD(amount.Abs())
	if err != nil {
		return nil, common.NewMessage("Invalid key balance amount")
	}
	if amount.IsNegative() {
		nano = -nano
	}
	return &nano, nil
}

func (r *MultiKeyManageRequest) walletChange(operatorID int) (model.MultiKeyWalletChange, error) {
	change := model.MultiKeyWalletChange{
		OperatorID: operatorID, OperationID: r.OperationID, KeyIDs: r.KeyIDs, Note: strings.TrimSpace(r.Note), Remark: r.Remark,
		Enabled: r.Enabled, BalanceEnabled: r.BalanceEnabled, MaxConcurrency: r.MaxConcurrency,
	}
	if len(r.KeyIDs) == 0 || len(r.KeyIDs) > 200 || strings.TrimSpace(r.OperationID) == "" || len(r.OperationID) > 128 ||
		utf8.RuneCountInString(r.Note) > 256 || r.Remark != nil && utf8.RuneCountInString(*r.Remark) > 64 ||
		r.MaxConcurrency != nil && (*r.MaxConcurrency < 0 || *r.MaxConcurrency > 999999) {
		return change, model.ErrMultiKeyInvalid
	}
	single := r.Remark != nil || r.BalanceEnabled != nil || r.BalanceUSD != nil || r.ExpectedBalanceUSD != nil || r.Enabled != nil
	config := single || r.Discount != nil || r.MaxConcurrency != nil
	if r.Action == "recharge_keys" {
		if config || r.AmountUSD == nil {
			return change, model.ErrMultiKeyInvalid
		}
		amount, err := keyWalletAmount(r.AmountUSD, false)
		if err != nil || *amount <= 0 {
			return change, common.NewMessage("Invalid key balance amount")
		}
		change.RechargeNano = amount
		return change, nil
	}
	if !config || r.AmountUSD != nil || single && len(r.KeyIDs) != 1 || (r.BalanceUSD == nil) != (r.ExpectedBalanceUSD == nil) {
		return change, model.ErrMultiKeyInvalid
	}
	if r.Discount != nil {
		discount := decimal.NewFromFloat(*r.Discount).Shift(4)
		if !discount.IsInteger() || !discount.IsPositive() || discount.GreaterThan(decimal.NewFromInt(10000)) {
			return change, model.ErrMultiKeyInvalid
		}
		change.DiscountBPS = common.GetPointer(int(discount.IntPart()))
	}
	var err error
	change.BalanceNano, err = keyWalletAmount(r.BalanceUSD, false)
	if err != nil {
		return change, err
	}
	change.ExpectedBalanceNano, err = keyWalletAmount(r.ExpectedBalanceUSD, true)
	return change, err
}

func (r *MultiKeyManageRequest) updateWallets(tx *gorm.DB, channel *model.Channel, operatorID int) error {
	change, err := r.walletChange(operatorID)
	if err != nil {
		return err
	}
	replay, err := model.UpdateMultiKeyWallets(tx, channel, change)
	if err != nil || replay {
		return err
	}
	channel.ChannelInfo.MultiKeyManaged = true
	if channel.ChannelInfo.MultiKeyMode == "" {
		channel.ChannelInfo.MultiKeyMode = constant.MultiKeyModeRandom
	}
	if r.Enabled == nil {
		return nil
	}
	wallets, err := model.ListMultiKeyWallets(tx, channel)
	if err != nil {
		return err
	}
	for i, w := range wallets {
		if w.KeyID == r.KeyIDs[0] {
			setKeyEnabled(&channel.ChannelInfo, i, *r.Enabled)
		}
	}
	channel.NormalizeMultiKeyStatus()
	return nil
}

func setKeyEnabled(info *model.ChannelInfo, index int, enabled bool) {
	delete(info.MultiKeyDisabledReason, index)
	delete(info.MultiKeyDisabledTime, index)
	if enabled {
		delete(info.MultiKeyStatusList, index)
		return
	}
	if info.MultiKeyStatusList == nil {
		info.MultiKeyStatusList = make(map[int]int)
	}
	info.MultiKeyStatusList[index] = common.ChannelStatusManuallyDisabled
}

// ChannelOperate users can still manage enabled states. Wallet writes, route
// changes and deletion also require ChannelSensitiveWrite.
func ManageMultiKeys(c *gin.Context) {
	var r MultiKeyManageRequest
	if c.ShouldBindJSON(&r) != nil || r.ChannelId <= 0 {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	switch r.Action {
	case "get_key_status", "get_key_history":
		markAuditLogged(c)
		channel, err := model.GetChannelById(r.ChannelId, true)
		if err != nil {
			common.ApiErrorT(c, "Channel does not exist")
			return
		}
		if !channel.ChannelInfo.IsMultiKey {
			common.ApiErrorT(c, "This channel is not in multi-key mode")
			return
		}
		r.Page = max(1, r.Page)
		if r.PageSize <= 0 {
			r.PageSize = 50
		}
		r.PageSize = min(r.PageSize, 200)
		if r.Action == "get_key_history" {
			r.history(c)
			return
		}
		data, err := r.status(channel)
		if err != nil {
			common.ApiErrorT(c, "Failed to load key balances")
			return
		}
		common.ApiSuccess(c, data)
		return
	case "delete_key", "delete_disabled_keys", "configure_keys", "recharge_keys", "configure_routing":
		if !authz.Can(c.GetInt("id"), c.GetInt("role"), authz.ChannelSensitiveWrite) {
			common.ApiErrorT(c, "Unauthorized, insufficient privileges")
			return
		}
	case "enable_key", "disable_key", "enable_all_keys", "disable_all_keys":
	default:
		common.ApiErrorT(c, "Unsupported operation")
		return
	}
	var closeSockets bool
	var message string
	var count int
	err := model.EditMultiKeyChannel(r.ChannelId, func(tx *gorm.DB, channel *model.Channel) error {
		switch r.Action {
		case "configure_keys", "recharge_keys":
			if err := r.updateWallets(tx, channel, c.GetInt("id")); err != nil {
				return err
			}
		case "configure_routing":
			if r.Mode != constant.MultiKeyModeRandom && r.Mode != constant.MultiKeyModePolling || r.PrefixEnabled == nil || r.ReleaseOnSubmit == nil {
				return model.ErrMultiKeyInvalid
			}
			channel.ChannelInfo.MultiKeyMode = r.Mode
			channel.ChannelInfo.MultiKeyPrefix = *r.PrefixEnabled
			channel.ChannelInfo.MultiKeyReleaseOnSubmit = *r.ReleaseOnSubmit
			channel.ChannelInfo.MultiKeyManaged = true
		default:
			var err error
			message, count, err = r.editStatus(tx, channel)
			if err != nil {
				return err
			}
		}
		closeSockets = channel.Status != common.ChannelStatusEnabled && !hasEnabledMultiKey(channel)
		return nil
	})
	if err != nil {
		var msg *common.Message
		switch {
		case errors.As(err, &msg):
			common.ApiError(c, msg)
		case errors.Is(err, gorm.ErrRecordNotFound):
			common.ApiErrorT(c, "Channel does not exist")
		case errors.Is(err, model.ErrMultiKeyConflict):
			common.ApiErrorT(c, "Key configuration has changed. Refresh and try again.")
		case errors.Is(err, model.ErrMultiKeyBalanceDisabled):
			common.ApiErrorT(c, "Enable balance management before recharging")
		case errors.Is(err, model.ErrMultiKeyInvalid):
			common.ApiErrorT(c, "Invalid key settings")
		default:
			common.ApiErrorT(c, "Failed to update key settings")
		}
		return
	}
	// An ordinary recharge changes only wallet rows; routing reads these live.
	if r.Action != "recharge_keys" {
		model.InitChannelCache()
	}
	if closeSockets {
		closeActiveChannelWebSockets([]int{r.ChannelId})
	}
	recordManageAudit(c, "channel.multi_key_manage", map[string]any{"action": r.Action, "id": r.ChannelId, "count": max(count, len(r.KeyIDs))})
	if message == "" {
		common.ApiSuccess(c, nil)
		return
	}
	var result any
	if r.Action == "delete_disabled_keys" {
		result = count
	}
	common.ApiSuccessT(c, message, result, map[string]any{"count": count})
}

func (r *MultiKeyManageRequest) editStatus(tx *gorm.DB, channel *model.Channel) (string, int, error) {
	keys := channel.GetKeys()
	info := &channel.ChannelInfo
	index := -1
	if r.Action == "enable_key" || r.Action == "disable_key" || r.Action == "delete_key" {
		if r.KeyIndex == nil || *r.KeyIndex < 0 || *r.KeyIndex >= len(keys) {
			return "", 0, common.NewMessage("Key index out of range")
		}
		index = *r.KeyIndex
		if r.KeyID != "" {
			wallets, err := model.ListMultiKeyWallets(tx, channel)
			if err != nil {
				return "", 0, err
			}
			if wallets[index].KeyID != r.KeyID {
				return "", 0, model.ErrMultiKeyConflict
			}
		}
	}
	var message string
	count := 0
	switch r.Action {
	case "enable_key", "disable_key":
		setKeyEnabled(info, index, r.Action == "enable_key")
		count = 1
		message = "Key disabled"
		if r.Action == "enable_key" {
			message = "Key enabled"
		}
	case "enable_all_keys", "disable_all_keys":
		enable := r.Action == "enable_all_keys"
		for i := range keys {
			status := info.MultiKeyStatusList[i]
			disabled := status == common.ChannelStatusManuallyDisabled || status == common.ChannelStatusAutoDisabled
			if disabled == enable {
				setKeyEnabled(info, i, enable)
				count++
			}
		}
		message = "Enabled {{count}} keys"
		if !enable {
			if count == 0 {
				return "", 0, common.NewMessage("No keys to disable")
			}
			message = "Disabled {{count}} keys"
		}
	case "delete_key", "delete_disabled_keys":
		remaining := make([]string, 0, len(keys))
		removed := make(map[int]bool)
		for i, key := range keys {
			if i == index || index < 0 && info.MultiKeyStatusList[i] == common.ChannelStatusAutoDisabled {
				count++
				removed[i] = true
				continue
			}
			remaining = append(remaining, key)
		}
		if count == 0 {
			return "", 0, common.NewMessage("No auto-disabled keys to delete")
		}
		if len(remaining) == 0 {
			return "", 0, common.NewMessage("Cannot delete the last key")
		}
		channel.Key = strings.Join(remaining, "\n")
		channel.ReindexMultiKeyStatus(keys, removed)
		message = "Key deleted"
		if index < 0 {
			message = "Deleted {{count}} auto-disabled keys"
		}
	}
	channel.NormalizeMultiKeyStatus()
	return message, count, nil
}
