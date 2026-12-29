package model

import (
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/rand"
	"slices"
	"strings"
	"sync"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"

	"github.com/samber/lo"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const MaxChannelGroups = 16

type Channel struct {
	Id                 int     `json:"id"`
	Type               int     `json:"type" gorm:"default:0"`
	Key                string  `json:"key" gorm:"not null"`
	OpenAIOrganization *string `json:"openai_organization"`
	TestModel          *string `json:"test_model"`
	MonitorConfig      string  `json:"monitor_config" gorm:"type:text"`
	Status             int     `json:"status" gorm:"default:1"`
	Name               string  `json:"name" gorm:"index"`
	Weight             *uint   `json:"weight" gorm:"default:0"`
	CreatedTime        int64   `json:"created_time" gorm:"bigint"`
	TestTime           int64   `json:"test_time" gorm:"bigint"`
	ResponseTime       int     `json:"response_time"` // in milliseconds
	BaseURL            *string `json:"base_url" gorm:"column:base_url;default:''"`
	Other              string  `json:"other"`
	Balance            float64 `json:"balance"` // in USD
	BalanceUpdatedTime int64   `json:"balance_updated_time" gorm:"bigint"`
	Models             string  `json:"models"`
	// Accommodate 16 group names of up to 64 characters, including separators.
	Group        string  `json:"group" gorm:"type:varchar(2048);default:'default'"`
	UsedQuota    int64   `json:"used_quota" gorm:"bigint;default:0"`
	ModelMapping *string `json:"model_mapping" gorm:"type:text"`
	//MaxInputTokens     *int    `json:"max_input_tokens" gorm:"default:0"`
	StatusCodeMapping *string  `json:"status_code_mapping" gorm:"type:varchar(1024);default:''"`
	RPM               *int64   `json:"rpm" gorm:"bigint"`
	TPM               *int64   `json:"tpm" gorm:"bigint"`
	Priority          *int64   `json:"priority" gorm:"bigint;default:0"`
	CostDiscount      *float64 `json:"cost_discount"`
	InvoiceVATRate    *float64 `json:"invoice_vat_rate"`
	AutoBan           *int     `json:"auto_ban" gorm:"default:1"`
	OtherInfo         string   `json:"other_info"`
	Tag               *string  `json:"tag" gorm:"index"`
	Setting           *string  `json:"setting" gorm:"type:text"` // 渠道额外设置
	ParamOverride     *string  `json:"param_override" gorm:"type:text"`
	HeaderOverride    *string  `json:"header_override" gorm:"type:text"`
	Remark            *string  `json:"remark" gorm:"type:varchar(255)" validate:"max=255"`
	// add after v0.8.5
	ChannelInfo ChannelInfo `json:"channel_info" gorm:"type:json"`

	OtherSettings string `json:"settings" gorm:"column:settings"` // 其他设置，存储azure版本等不需要检索的信息，详见dto.ChannelOtherSettings

	// cache info
	Keys []string `json:"-" gorm:"-"`
}

const ChannelStatusReasonAllKeysDisabled = "All keys are disabled"

type ChannelInfo struct {
	IsMultiKey              bool                  `json:"is_multi_key"`                        // 是否多Key模式
	MultiKeySize            int                   `json:"multi_key_size"`                      // 多Key模式下的Key数量
	MultiKeyStatusList      map[int]int           `json:"multi_key_status_list"`               // key状态列表，key index -> status
	MultiKeyDisabledReason  map[int]string        `json:"multi_key_disabled_reason,omitempty"` // key禁用原因列表，key index -> reason
	MultiKeyDisabledTime    map[int]int64         `json:"multi_key_disabled_time,omitempty"`   // key禁用时间列表，key index -> time
	MultiKeyPollingIndex    int                   `json:"multi_key_polling_index"`             // 多Key模式下轮询的key索引
	MultiKeyMode            constant.MultiKeyMode `json:"multi_key_mode"`
	MultiKeyManaged         bool                  `json:"multi_key_managed,omitempty"`
	MultiKeyPrefix          bool                  `json:"multi_key_prefix,omitempty"`
	MultiKeyReleaseOnSubmit bool                  `json:"multi_key_release_on_submit,omitempty"`
	MultiKeyBalanceTracked  bool                  `json:"multi_key_balance_tracked,omitempty"` // computed for channel management responses only
}

type ChannelSortOptions struct {
	SortBy    string
	SortOrder string
	IDSort    bool
}

// MaxChannelWeight keeps each effective weight plus the compatibility baseline
// within a signed int on all supported architectures.
const MaxChannelWeight uint = math.MaxInt32 - 10

func ValidateChannelWeight(weight *uint) error {
	if weight != nil && *weight > MaxChannelWeight {
		return fmt.Errorf("channel weight exceeds %d", MaxChannelWeight)
	}
	return nil
}

var channelSortColumns = map[string]string{
	"id":            "id",
	"name":          "name",
	"priority":      "priority",
	"balance":       "balance",
	"response_time": "response_time",
	"test_time":     "test_time",
}

func NewChannelSortOptions(sortBy string, sortOrder string, idSort bool) ChannelSortOptions {
	normalizedSortBy := strings.ToLower(strings.TrimSpace(sortBy))
	normalizedSortOrder := strings.ToLower(strings.TrimSpace(sortOrder))
	if _, ok := channelSortColumns[normalizedSortBy]; !ok {
		normalizedSortBy = ""
		normalizedSortOrder = ""
	} else if normalizedSortOrder != "asc" {
		normalizedSortOrder = "desc"
	}

	return ChannelSortOptions{
		SortBy:    normalizedSortBy,
		SortOrder: normalizedSortOrder,
		IDSort:    idSort,
	}
}

func (options ChannelSortOptions) Apply(query *gorm.DB) *gorm.DB {
	if columnName, ok := channelSortColumns[options.SortBy]; ok {
		column := clause.Column{Name: columnName}
		if columnName == "priority" {
			// Routing treats a missing priority as zero on every database.
			column = clause.Column{Name: "COALESCE(priority, 0)", Raw: true}
		}
		return query.Order(clause.OrderByColumn{
			Column: column,
			Desc:   options.SortOrder != "asc",
		}).Order(clause.OrderByColumn{Column: clause.Column{Name: "id"}, Desc: true})
	}
	if options.IDSort {
		return query.Order(clause.OrderByColumn{
			Column: clause.Column{Name: "id"},
			Desc:   true,
		})
	}
	return query.Order(clause.OrderByColumn{
		Column: clause.Column{Name: "COALESCE(priority, 0)", Raw: true},
		Desc:   true,
	}).Order(clause.OrderByColumn{Column: clause.Column{Name: "id"}, Desc: true})
}

func resolveChannelSortOptions(idSort bool, sortOptions []ChannelSortOptions) ChannelSortOptions {
	if len(sortOptions) == 0 {
		return NewChannelSortOptions("", "", idSort)
	}
	options := sortOptions[0]
	options.IDSort = options.IDSort || idSort
	return options
}

func NormalizeChannelGroupFilter(group string) string {
	group = strings.TrimSpace(group)
	if group == "" || strings.EqualFold(group, "all") || strings.EqualFold(group, "null") {
		return ""
	}
	return group
}

func channelGroupFilterCondition() string {
	if common.UsingMainDatabase(common.DatabaseTypeMySQL) {
		return `CONCAT(',', ` + commonGroupCol + `, ',') LIKE ? ESCAPE '!'`
	}
	return `(',' || ` + commonGroupCol + ` || ',') LIKE ? ESCAPE '!'`
}

func channelGroupFilterPattern(group string) string {
	group = strings.NewReplacer(
		"!", "!!",
		"%", "!%",
		"_", "!_",
	).Replace(group)
	return "%," + group + ",%"
}

func ApplyChannelGroupFilter(query *gorm.DB, group string) *gorm.DB {
	group = NormalizeChannelGroupFilter(group)
	if group == "" {
		return query
	}
	return query.Where(channelGroupFilterCondition(), channelGroupFilterPattern(group))
}

// Value implements driver.Valuer interface
// 必须返回 string 而非 []byte:PG simple protocol 下 []byte 参数按 bytea
// 编码,写 json 列会触发 SQLSTATE 22P02。
func (c ChannelInfo) Value() (driver.Value, error) {
	b, err := common.Marshal(&c)
	if err != nil {
		return nil, err
	}
	return string(b), nil
}

// Scan implements sql.Scanner interface
func (c *ChannelInfo) Scan(value any) error {
	return common.Unmarshal(jsonScanBytes(value), c)
}

func (channel *Channel) GetKeys() []string {
	if channel.Key == "" {
		return []string{}
	}
	if len(channel.Keys) > 0 {
		return channel.Keys
	}
	trimmed := strings.TrimSpace(channel.Key)
	// If the key starts with '[', try to parse it as a JSON array (e.g., for Vertex AI scenarios)
	if strings.HasPrefix(trimmed, "[") {
		var arr []json.RawMessage
		if err := common.Unmarshal([]byte(trimmed), &arr); err == nil {
			res := make([]string, len(arr))
			for i, v := range arr {
				res[i] = string(v)
			}
			return res
		}
	}
	// Otherwise, fall back to splitting by newline
	keys := strings.Split(strings.Trim(channel.Key, "\n"), "\n")
	return keys
}

func (channel *Channel) GetNextEnabledKey() (string, int, *types.NewAPIError) {
	// If not in multi-key mode, return the original key string directly.
	if !channel.ChannelInfo.IsMultiKey {
		return channel.Key, 0, nil
	}

	// Obtain all keys (split by \n)
	keys := channel.GetKeys()
	if len(keys) == 0 {
		// No keys available, return error, should disable the channel
		return "", 0, types.NewError(errors.New("no keys available"), types.ErrorCodeChannelNoAvailableKey)
	}

	lock := GetChannelPollingLock(channel.Id)
	lock.Lock()
	defer lock.Unlock()

	statusList := channel.ChannelInfo.MultiKeyStatusList
	// helper to get key status, default to enabled when missing
	getStatus := func(idx int) int {
		if statusList == nil {
			return common.ChannelStatusEnabled
		}
		if status, ok := statusList[idx]; ok {
			return status
		}
		return common.ChannelStatusEnabled
	}

	// Collect indexes of enabled keys
	enabledIdx := make([]int, 0, len(keys))
	for i := range keys {
		if getStatus(i) == common.ChannelStatusEnabled {
			enabledIdx = append(enabledIdx, i)
		}
	}
	// If no specific status list or none enabled, return an explicit error so caller can
	// properly handle a channel with no available keys (e.g. mark channel disabled).
	// Returning the first key here caused requests to keep using an already-disabled key.
	if len(enabledIdx) == 0 {
		return "", 0, types.NewError(errors.New("no enabled keys"), types.ErrorCodeChannelNoAvailableKey)
	}

	switch channel.ChannelInfo.MultiKeyMode {
	case constant.MultiKeyModeRandom:
		// Randomly pick one enabled key
		selectedIdx := enabledIdx[rand.Intn(len(enabledIdx))]
		return keys[selectedIdx], selectedIdx, nil
	case constant.MultiKeyModePolling:
		// Use channel-specific lock to ensure thread-safe polling

		channelInfo, err := CacheGetChannelInfo(channel.Id)
		if err != nil {
			return "", 0, types.NewError(err, types.ErrorCodeGetChannelFailed, types.ErrOptionWithSkipRetry())
		}
		defer func() {
			if common.DebugEnabled {
				logger.LogDebug(nil, "channel %d polling index: %d", channel.Id, channel.ChannelInfo.MultiKeyPollingIndex)
			}
			if !common.MemoryCacheEnabled {
				_ = channel.SaveChannelInfo()
			} else {
				// CacheUpdateChannel(channel)
			}
		}()
		// Start from the saved polling index and look for the next enabled key
		start := channelInfo.MultiKeyPollingIndex
		if start < 0 || start >= len(keys) {
			start = 0
		}
		for i := range keys {
			idx := (start + i) % len(keys)
			if getStatus(idx) == common.ChannelStatusEnabled {
				// update polling index for next call (point to the next position)
				channel.ChannelInfo.MultiKeyPollingIndex = (idx + 1) % len(keys)
				return keys[idx], idx, nil
			}
		}
		// Fallback – should not happen, but return first enabled key
		return keys[enabledIdx[0]], enabledIdx[0], nil
	default:
		// Unknown mode, default to first enabled key (or original key string)
		return keys[enabledIdx[0]], enabledIdx[0], nil
	}
}

func (channel *Channel) SaveChannelInfo() error {
	// A polling request can outlive an administrator's changes on another node.
	// Write its cursor only, never the stale status or wallet routing options.
	return DB.Transaction(func(tx *gorm.DB) error {
		var current Channel
		if err := lockForUpdate(tx).Select("id", "channel_info").First(&current, channel.Id).Error; err != nil {
			return err
		}
		current.ChannelInfo.MultiKeyPollingIndex = channel.ChannelInfo.MultiKeyPollingIndex
		return tx.Model(&current).Update("channel_info", current.ChannelInfo).Error
	})
}

// EditMultiKeyChannel serializes wallet changes with changes to the channel's
// key list and status. The callback must use tx for all wallet reads/writes.
func EditMultiKeyChannel(channelID int, edit func(tx *gorm.DB, channel *Channel) error) error {
	lock := GetChannelPollingLock(channelID)
	lock.Lock()
	defer lock.Unlock()
	return multiKeyTransaction(func(tx *gorm.DB) error {
		var channel Channel
		if err := lockForUpdate(tx).First(&channel, channelID).Error; err != nil {
			return err
		}
		if !channel.ChannelInfo.IsMultiKey {
			return common.NewMessage("This channel is not in multi-key mode")
		}
		key, status := channel.Key, channel.Status
		if err := edit(tx, &channel); err != nil {
			return err
		}
		updates := map[string]any{"channel_info": channel.ChannelInfo}
		if key != channel.Key {
			updates["key"] = channel.Key
		}
		if status != channel.Status {
			updates["status"] = channel.Status
			updates["other_info"] = channel.OtherInfo
			if err := tx.Model(&Ability{}).Where("channel_id = ?", channelID).
				Update("enabled", channel.Status == common.ChannelStatusEnabled).Error; err != nil {
				return err
			}
		}
		return tx.Model(&channel).Updates(updates).Error
	})
}

// ReindexMultiKeyStatus keeps disablement attached to a credential across
// reorder, append and deletion. Each occurrence of a legacy duplicate has
// its own status, while its balance is shared by credential.
func (channel *Channel) ReindexMultiKeyStatus(previous []string, removed map[int]bool) {
	keys := channel.GetKeys()
	info := &channel.ChannelInfo
	info.MultiKeySize = len(keys)
	if slices.Equal(previous, keys) {
		return
	}
	positions := make(map[string][]int, len(previous))
	for i, key := range previous {
		if removed[i] {
			continue
		}
		positions[key] = append(positions[key], i)
	}
	status, reason, disabled := info.MultiKeyStatusList, info.MultiKeyDisabledReason, info.MultiKeyDisabledTime
	info.MultiKeyStatusList = make(map[int]int)
	info.MultiKeyDisabledReason = make(map[int]string)
	info.MultiKeyDisabledTime = make(map[int]int64)
	info.MultiKeyPollingIndex = 0
	for i, key := range keys {
		indexes := positions[key]
		if len(indexes) == 0 {
			continue
		}
		old := indexes[0]
		positions[key] = indexes[1:]
		if s := status[old]; s == common.ChannelStatusManuallyDisabled || s == common.ChannelStatusAutoDisabled {
			info.MultiKeyStatusList[i] = s
			if value, ok := reason[old]; ok {
				info.MultiKeyDisabledReason[i] = value
			}
			if value, ok := disabled[old]; ok {
				info.MultiKeyDisabledTime[i] = value
			}
		}
	}
}

// ApplyMultiKeyBalances projects totals onto admin response copies only. A
// removed credential can still have pending charges, so its wallet remains
// in the ledger but must not count towards the displayed pool balance.
func ApplyMultiKeyBalances(channels []*Channel) error {
	managed := make(map[int]*Channel)
	var ids []int
	for _, ch := range channels {
		if ch.ChannelInfo.IsMultiKey && ch.ChannelInfo.MultiKeyManaged {
			ch.Balance = 0
			ch.ChannelInfo.MultiKeyBalanceTracked = false
			managed[ch.Id] = ch
			ids = append(ids, ch.Id)
		}
	}
	for batch := range slices.Chunk(ids, 200) {
		var credentials []Channel
		if err := DB.Select("id", "key").Where("id IN ?", batch).Find(&credentials).Error; err != nil {
			return err
		}
		var wallets []MultiKeyWallet
		if err := DB.Select("channel_id", "fingerprint", "balance_nano").
			Where("channel_id IN ? AND balance_enabled = ?", batch, true).Find(&wallets).Error; err != nil {
			return err
		}
		balances := make(map[int]map[string]int64)
		for _, w := range wallets {
			if balances[w.ChannelID] == nil {
				balances[w.ChannelID] = make(map[string]int64)
			}
			balances[w.ChannelID][w.Fingerprint] = w.BalanceNano
		}
		for _, channel := range credentials {
			total := decimal.Zero
			active := balances[channel.Id]
			for _, key := range channel.GetKeys() {
				hash := MultiKeyFingerprint(key)
				if amount, ok := active[hash]; ok {
					managed[channel.Id].ChannelInfo.MultiKeyBalanceTracked = true
					total = total.Add(MultiKeyUSD(amount))
					delete(active, hash)
				}
			}
			managed[channel.Id].Balance, _ = total.Float64()
		}
	}
	return nil
}

func (channel *Channel) GetModels() []string {
	if channel.Models == "" {
		return []string{}
	}
	return strings.Split(strings.Trim(channel.Models, ","), ",")
}

func (channel *Channel) GetGroups() []string {
	if channel.Group == "" {
		return []string{}
	}
	groups := strings.Split(strings.Trim(channel.Group, ","), ",")
	for i, group := range groups {
		groups[i] = strings.TrimSpace(group)
	}
	return groups
}

func ValidateChannelGroups(groups []string) error {
	if len(groups) > MaxChannelGroups {
		return errors.New("A channel can belong to at most 16 groups.")
	}
	return nil
}

func (channel *Channel) GetOtherInfo() map[string]any {
	otherInfo := make(map[string]any)
	if channel.OtherInfo != "" {
		err := common.Unmarshal([]byte(channel.OtherInfo), &otherInfo)
		if err != nil {
			common.SysLog(common.LogText("failed to unmarshal other info: channel_id=%d, tag=%s, name=%s, error=%v", channel.Id, channel.GetTag(), channel.Name, err))
		}
	}
	return otherInfo
}

func (channel *Channel) SetOtherInfo(otherInfo map[string]any) {
	otherInfoBytes, err := json.Marshal(otherInfo)
	if err != nil {
		common.SysLog(common.LogText("failed to marshal other info: channel_id=%d, tag=%s, name=%s, error=%v", channel.Id, channel.GetTag(), channel.Name, err))
		return
	}
	channel.OtherInfo = string(otherInfoBytes)
}

func (channel *Channel) GetTag() string {
	if channel.Tag == nil {
		return ""
	}
	return *channel.Tag
}

func (channel *Channel) SetTag(tag string) {
	channel.Tag = &tag
}

func (channel *Channel) GetAutoBan() bool {
	if channel.AutoBan == nil {
		return false
	}
	return *channel.AutoBan == 1
}

// HasAutoDisabledKey includes partially available channels in recovery checks.
func (channel *Channel) HasAutoDisabledKey() bool {
	if !channel.ChannelInfo.IsMultiKey {
		return false
	}
	for i := range channel.GetKeys() {
		if channel.ChannelInfo.MultiKeyStatusList[i] == common.ChannelStatusAutoDisabled {
			return true
		}
	}
	return false
}

func (channel *Channel) Save() error {
	return DB.Save(channel).Error
}

// saveStatusState persists only the fields owned by the channel status flow.
// Keeping this allowlist here prevents a stale channel snapshot from
// overwriting credentials, accounting counters, or channel configuration.
func (channel *Channel) saveStatusState() error {
	return channel.saveStatusStateWithDB(DB)
}

func (channel *Channel) saveStatusStateWithDB(db *gorm.DB) error {
	if channel.Id == 0 {
		return errors.New("channel ID is 0")
	}
	updates := map[string]any{
		"status":     channel.Status,
		"other_info": channel.OtherInfo,
	}
	if channel.ChannelInfo.IsMultiKey {
		updates["channel_info"] = channel.ChannelInfo
	}
	return db.Model(&Channel{}).Where("id = ?", channel.Id).Updates(updates).Error
}

func GetAllChannels(startIdx int, num int, selectAll bool, idSort bool, sortOptions ...ChannelSortOptions) ([]*Channel, error) {
	var channels []*Channel
	var err error
	order := resolveChannelSortOptions(idSort, sortOptions)
	if selectAll {
		err = order.Apply(DB).Find(&channels).Error
	} else {
		err = order.Apply(DB).Limit(num).Offset(startIdx).Omit("key").Find(&channels).Error
	}
	return channels, err
}

func GetChannelsByTag(tag string, idSort bool, selectAll bool, sortOptions ...ChannelSortOptions) ([]*Channel, error) {
	var channels []*Channel
	order := resolveChannelSortOptions(idSort, sortOptions)
	query := order.Apply(DB.Where("tag = ?", tag))
	if !selectAll {
		query = query.Omit("key")
	}
	err := query.Find(&channels).Error
	return channels, err
}

func channelSearchQuery(keyword, group, model string) *gorm.DB {
	pattern := "%" + keyword + "%"
	query := DB.Model(&Channel{}).Omit("key").
		Where("(id = ? OR LOWER(name) LIKE LOWER(?) OR "+commonKeyCol+" = ? OR LOWER(base_url) LIKE LOWER(?))",
			common.String2Int(keyword), pattern, keyword, pattern).
		Where("LOWER(models) LIKE LOWER(?)", "%"+model+"%")
	return ApplyChannelGroupFilter(query, group)
}

func SearchChannels(keyword string, group string, model string, idSort bool, sortOptions ...ChannelSortOptions) ([]*Channel, error) {
	var channels []*Channel
	order := resolveChannelSortOptions(idSort, sortOptions)
	err := order.Apply(channelSearchQuery(keyword, group, model)).Find(&channels).Error
	if err != nil {
		return nil, err
	}
	return channels, nil
}

// GetChannelById loads a channel directly from the database, bypassing the
// in-memory channel cache.
//
// WARNING: do NOT call this on request hot paths (middleware, distribution,
// relay submit/retry, polling). Every call is a synchronous DB query and will
// not see cache-only state. Use CacheGetChannel instead: it serves from the
// in-memory cache and falls back to this function automatically when
// MemoryCacheEnabled is false. Direct use is appropriate only where fresh DB
// state is required, e.g. admin CRUD, channel testing, or cache (re)building.
func GetChannelById(id int, selectAll bool) (*Channel, error) {
	channel := &Channel{Id: id}
	var err error = nil
	if selectAll {
		err = DB.First(channel, "id = ?", id).Error
	} else {
		err = DB.Omit("key").First(channel, "id = ?", id).Error
	}
	if err != nil {
		return nil, err
	}
	return channel, nil
}

func BatchInsertChannels(channels []Channel) error {
	if len(channels) == 0 {
		return nil
	}
	for i := range channels {
		if err := ValidateChannelRoutingLimits(&channels[i]); err != nil {
			return err
		}
	}
	tx := DB.Begin()
	if tx.Error != nil {
		return tx.Error
	}
	defer func() {
		if r := recover(); r != nil {
			tx.Rollback()
			panic(r)
		}
	}()

	// Keep each chunk backed by channels so generated IDs reach the caller.
	for chunk := range slices.Chunk(channels, 50) {
		if err := tx.Create(&chunk).Error; err != nil {
			tx.Rollback()
			return err
		}
		for _, channel_ := range chunk {
			if err := channel_.AddAbilities(tx); err != nil {
				tx.Rollback()
				return err
			}
		}
	}
	return tx.Commit().Error
}

func BatchDeleteChannels(ids []int) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	// 使用事务 分批删除channel表和abilities表
	tx := DB.Begin()
	if tx.Error != nil {
		return 0, tx.Error
	}
	var deletedCount int64
	for _, chunk := range lo.Chunk(ids, 200) {
		result := tx.Where("id in (?)", chunk).Delete(&Channel{})
		if result.Error != nil {
			tx.Rollback()
			return 0, result.Error
		}
		deletedCount += result.RowsAffected
		if err := tx.Where("channel_id in (?)", chunk).Delete(&Ability{}).Error; err != nil {
			tx.Rollback()
			return 0, err
		}
		if err := tx.Where("channel_id in (?)", chunk).Delete(&ChannelModelOverride{}).Error; err != nil {
			tx.Rollback()
			return 0, err
		}
	}
	if err := tx.Commit().Error; err != nil {
		return 0, err
	}
	return deletedCount, nil
}

func (channel *Channel) GetPriority() int64 {
	if channel.Priority == nil {
		return 0
	}
	return *channel.Priority
}

func (channel *Channel) GetWeight() int {
	if channel.Weight == nil {
		return 0
	}
	return int(*channel.Weight)
}

func (channel *Channel) GetBaseURL() string {
	if channel.BaseURL == nil {
		return ""
	}
	url := *channel.BaseURL
	if url == "" {
		url = constant.GetChannelBaseURL(channel.Type)
	}
	return url
}

func (channel *Channel) GetModelMapping() string {
	if channel.ModelMapping == nil {
		return ""
	}
	return *channel.ModelMapping
}

func (channel *Channel) GetStatusCodeMapping() string {
	if channel.StatusCodeMapping == nil {
		return ""
	}
	return *channel.StatusCodeMapping
}

func (channel *Channel) Insert() error {
	if err := ValidateChannelRoutingLimits(channel); err != nil {
		return err
	}
	tx := DB.Begin()
	if tx.Error != nil {
		return tx.Error
	}
	if err := tx.Create(channel).Error; err != nil {
		tx.Rollback()
		return err
	}
	if err := channel.AddAbilities(tx); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit().Error
}

// Update preserves omitted fields. explicitFields also persist zero or nil values.
func (channel *Channel) Update(explicitFields ...string) error {
	return channel.UpdateFromSnapshot(nil, explicitFields...)
}

// UpdateFromSnapshot commits an edit derived from a previous channel read.
// An append or reorder prepared before a concurrent key deletion must never
// put the removed credential back. Unrelated edits keep live routing state.
func (channel *Channel) UpdateFromSnapshot(origin *Channel, explicitFields ...string) error {
	if err := ValidateChannelRoutingLimits(channel); err != nil {
		return err
	}
	tx := DB.Begin()
	if tx.Error != nil {
		return tx.Error
	}
	if channel.ChannelInfo.IsMultiKey {
		var current Channel
		if err := lockForUpdate(tx).First(&current, channel.Id).Error; err != nil {
			tx.Rollback()
			return err
		}
		mode := channel.ChannelInfo.MultiKeyMode
		modeChanged := origin != nil && mode != origin.ChannelInfo.MultiKeyMode
		if origin != nil && channel.Key != "" && origin.Key != current.Key ||
			modeChanged && (origin.ChannelInfo.MultiKeyMode != current.ChannelInfo.MultiKeyMode ||
				origin.ChannelInfo.MultiKeyManaged != current.ChannelInfo.MultiKeyManaged) {
			tx.Rollback()
			return common.NewMessage("Key configuration has changed. Refresh and try again.")
		}
		channel.ChannelInfo = current.ChannelInfo
		if modeChanged {
			channel.ChannelInfo.MultiKeyMode = mode
		}
		channel.Status = current.Status
		channel.OtherInfo = current.OtherInfo
		if channel.Key != "" && channel.Key != current.Key {
			channel.Keys = nil
			channel.ReindexMultiKeyStatus(current.GetKeys(), nil)
			channel.NormalizeMultiKeyStatus()
		}
	}
	if err := tx.Model(channel).Updates(channel).Error; err != nil {
		tx.Rollback()
		return err
	}
	if len(explicitFields) > 0 {
		if err := tx.Model(channel).Select(explicitFields).Updates(channel).Error; err != nil {
			tx.Rollback()
			return err
		}
	}
	if err := tx.Model(channel).First(channel, "id = ?", channel.Id).Error; err != nil {
		tx.Rollback()
		return err
	}
	if err := ValidateChannelRoutingLimits(channel); err != nil {
		tx.Rollback()
		return err
	}
	if err := channel.UpdateAbilities(tx); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit().Error
}

func (channel *Channel) UpdateModelsAndSettings(models string, settings string) error {
	if err := ValidateChannelRoutingLimits(channel); err != nil {
		return err
	}
	tx := DB.Begin()
	if tx.Error != nil {
		return tx.Error
	}
	if err := tx.Model(&Channel{}).Where("id = ?", channel.Id).Updates(map[string]interface{}{
		"models":   models,
		"settings": settings,
	}).Error; err != nil {
		tx.Rollback()
		return err
	}
	channel.Models = models
	channel.OtherSettings = settings
	if err := ValidateChannelRoutingLimits(channel); err != nil {
		tx.Rollback()
		return err
	}
	if err := channel.UpdateAbilities(tx); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit().Error
}

func (channel *Channel) UpdateResponseTime(responseTime int64) {
	err := DB.Model(channel).Select("response_time", "test_time").Updates(Channel{
		TestTime:     common.GetTimestamp(),
		ResponseTime: int(responseTime),
	}).Error
	if err != nil {
		common.SysLog(common.LogText("failed to update response time: channel_id=%d, error=%v", channel.Id, err))
	}
}

func (channel *Channel) UpdateBalance(balance float64) {
	err := DB.Model(channel).Select("balance_updated_time", "balance").Updates(Channel{
		BalanceUpdatedTime: common.GetTimestamp(),
		Balance:            balance,
	}).Error
	if err != nil {
		common.SysLog(common.LogText("failed to update balance: channel_id=%d, error=%v", channel.Id, err))
	}
}

func (channel *Channel) Delete() error {
	return DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Delete(channel).Error; err != nil {
			return err
		}
		if err := tx.Where("channel_id = ?", channel.Id).Delete(&Ability{}).Error; err != nil {
			return err
		}
		return tx.Where("channel_id = ?", channel.Id).Delete(&ChannelModelOverride{}).Error
	})
}

var channelStatusLock sync.Mutex

// Managed polling must not mutate a cached ChannelInfo while the channel
// cache is being refreshed. Its cursor shares the lock's lifetime.
type channelPollingState struct {
	mu   sync.Mutex
	next *int
}

var channelPollingLocks sync.Map

func pollingState(channelID int) *channelPollingState {
	if state, exists := channelPollingLocks.Load(channelID); exists {
		return state.(*channelPollingState)
	}
	actual, _ := channelPollingLocks.LoadOrStore(channelID, &channelPollingState{})
	return actual.(*channelPollingState)
}

func GetChannelPollingLock(channelID int) *sync.Mutex {
	return &pollingState(channelID).mu
}

// ManagedPollingCursor requires the caller to hold GetChannelPollingLock.
func ManagedPollingCursor(channelID int, initial int) *int {
	state := pollingState(channelID)
	if state.next == nil {
		state.next = &initial
	}
	return state.next
}

// CleanupChannelPollingLocks removes locks for channels that no longer exist
// This is optional and can be called periodically to prevent memory leaks
func CleanupChannelPollingLocks() {
	var activeChannelIds []int
	DB.Model(&Channel{}).Pluck("id", &activeChannelIds)

	activeChannelSet := make(map[int]bool)
	for _, id := range activeChannelIds {
		activeChannelSet[id] = true
	}

	channelPollingLocks.Range(func(key, value any) bool {
		channelId := key.(int)
		if !activeChannelSet[channelId] {
			channelPollingLocks.Delete(channelId)
		}
		return true
	})
}

func handlerMultiKeyUpdate(channel *Channel, usingKey string, status int, reason string) {
	keys := channel.GetKeys()
	if len(keys) == 0 {
		channel.Status = status
	} else {
		keyIndex := -1
		for i, key := range keys {
			if key == usingKey {
				keyIndex = i
				break
			}
		}
		if keyIndex < 0 {
			if usingKey != "" {
				common.SysLog(common.LogText("failed to update multi-key status: channel_id=%d, using key not found", channel.Id))
				return
			}
			channel.Status = status
			info := channel.GetOtherInfo()
			info["status_reason"] = reason
			info["status_time"] = common.GetTimestamp()
			channel.SetOtherInfo(info)
			return
		}
		if channel.ChannelInfo.MultiKeyStatusList == nil {
			channel.ChannelInfo.MultiKeyStatusList = make(map[int]int)
		}
		if status == common.ChannelStatusEnabled {
			delete(channel.ChannelInfo.MultiKeyStatusList, keyIndex)
		} else {
			channel.ChannelInfo.MultiKeyStatusList[keyIndex] = status
			if channel.ChannelInfo.MultiKeyDisabledReason == nil {
				channel.ChannelInfo.MultiKeyDisabledReason = make(map[int]string)
			}
			if channel.ChannelInfo.MultiKeyDisabledTime == nil {
				channel.ChannelInfo.MultiKeyDisabledTime = make(map[int]int64)
			}
			channel.ChannelInfo.MultiKeyDisabledReason[keyIndex] = reason
			channel.ChannelInfo.MultiKeyDisabledTime[keyIndex] = common.GetTimestamp()
		}
		channel.NormalizeMultiKeyStatus()
	}
}

// NormalizeMultiKeyStatus derives the channel's routable status from its key
// states. Manual channel disablement is preserved while at least one key is
// usable; only an auto-disabled channel is restored by enabling a key.
func (channel *Channel) NormalizeMultiKeyStatus() {
	if channel == nil || !channel.ChannelInfo.IsMultiKey {
		return
	}
	info := channel.GetOtherInfo()
	exhausted := info["status_reason"] == ChannelStatusReasonAllKeysDisabled
	if channel.Status == common.ChannelStatusManuallyDisabled && !exhausted {
		return
	}
	if hasEnabledMultiKey(channel.GetKeys(), channel.ChannelInfo.MultiKeyStatusList) {
		if channel.Status == common.ChannelStatusAutoDisabled || exhausted {
			channel.Status = common.ChannelStatusEnabled
			info["status_reason"] = ""
			info["status_time"] = common.GetTimestamp()
			channel.SetOtherInfo(info)
		}
		return
	}

	channel.Status = common.ChannelStatusAutoDisabled
	info["status_reason"] = ChannelStatusReasonAllKeysDisabled
	info["status_time"] = common.GetTimestamp()
	channel.SetOtherInfo(info)
}

func hasEnabledMultiKey(keys []string, statusList map[int]int) bool {
	for i := range keys {
		if statusList == nil {
			return true
		}
		status, ok := statusList[i]
		if !ok || status == common.ChannelStatusEnabled {
			return true
		}
	}
	return false
}

func UpdateChannelStatus(channelId int, usingKey string, status int, reason string) bool {
	return updateChannelStatus(channelId, usingKey, status, reason, false)
}

// EnableAutoDisabledChannel rechecks the persisted state under the status lock;
// a successful probe must never undo a later manual channel or key disable.
func EnableAutoDisabledChannel(channelId int, usingKey string) bool {
	return updateChannelStatus(channelId, usingKey, common.ChannelStatusEnabled, "", true)
}

func updateChannelStatus(channelId int, usingKey string, status int, reason string, recovery bool) bool {
	if common.MemoryCacheEnabled {
		channelStatusLock.Lock()
		defer channelStatusLock.Unlock()
	}

	// ChannelInfo stores both multi-key status and the polling cursor. Hold the
	// same per-channel lock from the first read through persistence so neither
	// writer can save a stale JSON snapshot over the other.
	pollingLock := GetChannelPollingLock(channelId)
	pollingLock.Lock()
	defer pollingLock.Unlock()

	tx := DB.Begin()
	if tx.Error != nil {
		return false
	}
	defer tx.Rollback()
	channel := &Channel{}
	if err := lockForUpdate(tx).First(channel, channelId).Error; err != nil {
		return false
	}
	if recovery {
		if channel.Status == common.ChannelStatusManuallyDisabled {
			return false
		}
		if channel.ChannelInfo.IsMultiKey {
			keyIndex := slices.Index(channel.GetKeys(), usingKey)
			if keyIndex < 0 {
				return false
			}
			keyStatus := channel.ChannelInfo.MultiKeyStatusList[keyIndex]
			if keyStatus == common.ChannelStatusManuallyDisabled ||
				(keyStatus != common.ChannelStatusAutoDisabled && channel.Status != common.ChannelStatusAutoDisabled) {
				return false
			}
		} else if channel.Status != common.ChannelStatusAutoDisabled || channel.Key != usingKey {
			return false
		}
	}
	if !channel.ChannelInfo.IsMultiKey && channel.Status == status {
		return false
	}

	statusChanged := true
	if channel.ChannelInfo.IsMultiKey {
		beforeStatus := channel.Status
		handlerMultiKeyUpdate(channel, usingKey, status, reason)
		statusChanged = beforeStatus != channel.Status
	} else {
		info := channel.GetOtherInfo()
		info["status_reason"] = reason
		info["status_time"] = common.GetTimestamp()
		channel.SetOtherInfo(info)
		channel.Status = status
	}

	if err := channel.saveStatusStateWithDB(tx); err != nil {
		tx.Rollback()
		common.SysLog(fmt.Sprintf("failed to update channel status: channel_id=%d, status=%d, error=%v", channel.Id, status, err))
		return false
	}
	if statusChanged {
		if err := tx.Model(&Ability{}).Where("channel_id = ?", channelId).
			Select("enabled").Update("enabled", channel.Status == common.ChannelStatusEnabled).Error; err != nil {
			tx.Rollback()
			common.SysLog(fmt.Sprintf("failed to update ability status: channel_id=%d, error=%v", channelId, err))
			return false
		}
	}
	if err := tx.Commit().Error; err != nil {
		return false
	}
	if common.MemoryCacheEnabled {
		InitChannelCache()
	}
	return true
}

func EnableChannelByTag(tag string) error {
	return updateChannelStatusByTag(tag, common.ChannelStatusEnabled)
}

func DisableChannelByTag(tag string) error {
	// Explicit tag-level disable also cancels automatic restoration for
	// channels that were already disabled because all keys were unavailable.
	var channels []Channel
	if err := DB.Where("tag = ?", tag).Find(&channels).Error; err != nil {
		return err
	}
	for _, channel := range channels {
		if channel.ChannelInfo.IsMultiKey && channel.GetOtherInfo()["status_reason"] == ChannelStatusReasonAllKeysDisabled {
			if !UpdateChannelStatus(channel.Id, "", common.ChannelStatusManuallyDisabled, "manual tag operation") {
				return fmt.Errorf("failed to disable channel #%d by tag", channel.Id)
			}
		}
	}
	return updateChannelStatusByTag(tag, common.ChannelStatusManuallyDisabled)
}

func updateChannelStatusByTag(tag string, status int) error {
	tx := DB.Begin()
	if tx.Error != nil {
		return tx.Error
	}
	if err := tx.Model(&Channel{}).Where("tag = ?", tag).Update("status", status).Error; err != nil {
		tx.Rollback()
		return err
	}
	channelIds := tx.Model(&Channel{}).Select("id").Where("tag = ?", tag)
	if err := tx.Model(&Ability{}).Where("channel_id IN (?)", channelIds).
		Select("enabled").Update("enabled", status == common.ChannelStatusEnabled).Error; err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit().Error
}

func EditChannelByTag(tag string, newTag *string, modelMapping *string, models *string, group *string, priority *int64, weight *uint, paramOverride *string, headerOverride *string) error {
	if err := ValidateChannelWeight(weight); err != nil {
		return err
	}
	updateData := Channel{}
	shouldReCreateAbilities := false
	// 如果 newTag 不为空且不等于 tag，则更新 tag
	if newTag != nil && *newTag != tag {
		updateData.Tag = newTag
	}
	if modelMapping != nil {
		updateData.ModelMapping = modelMapping
	}
	if models != nil && *models != "" {
		shouldReCreateAbilities = true
		updateData.Models = *models
	}
	if group != nil && *group != "" {
		shouldReCreateAbilities = true
		updateData.Group = *group
	}
	if priority != nil {
		shouldReCreateAbilities = true
		updateData.Priority = priority
	}
	if weight != nil {
		shouldReCreateAbilities = true
		updateData.Weight = weight
	}
	if paramOverride != nil {
		updateData.ParamOverride = paramOverride
	}
	if headerOverride != nil {
		updateData.HeaderOverride = headerOverride
	}

	tx := DB.Begin()
	if tx.Error != nil {
		return tx.Error
	}
	var channelIds []int
	if err := tx.Model(&Channel{}).Where("tag = ?", tag).Pluck("id", &channelIds).Error; err != nil {
		tx.Rollback()
		return err
	}
	if len(channelIds) == 0 {
		return tx.Commit().Error
	}
	if err := tx.Model(&Channel{}).Where("id IN ?", channelIds).Updates(updateData).Error; err != nil {
		tx.Rollback()
		return err
	}
	if shouldReCreateAbilities {
		var channels []*Channel
		if err := tx.Where("id IN ?", channelIds).Find(&channels).Error; err != nil {
			tx.Rollback()
			return err
		}
		for _, channel := range channels {
			if err := ValidateChannelRoutingLimits(channel); err != nil {
				tx.Rollback()
				return err
			}
			if err := channel.UpdateAbilities(tx); err != nil {
				tx.Rollback()
				return err
			}
		}
	} else {
		ability := Ability{}
		if newTag != nil {
			ability.Tag = newTag
		}
		if err := tx.Model(&Ability{}).Where("channel_id IN ?", channelIds).Updates(ability).Error; err != nil {
			tx.Rollback()
			return err
		}
	}
	return tx.Commit().Error
}

func UpdateChannelUsedQuota(id int, quota int) {
	if common.BatchUpdateEnabled {
		addNewRecord(BatchUpdateTypeChannelUsedQuota, id, quota)
		return
	}
	updateChannelUsedQuota(id, quota)
}

func updateChannelUsedQuota(id int, quota int) {
	err := DB.Model(&Channel{}).Where("id = ?", id).Update("used_quota", gorm.Expr("used_quota + ?", quota)).Error
	if err != nil {
		common.SysLog(common.LogText("failed to update channel used quota: channel_id=%d, delta_quota=%d, error=%v", id, quota, err))
	}
}

func DeleteChannelByStatus(status int64) (int64, error) {
	return deleteChannelsByStatuses([]int64{status})
}

func DeleteDisabledChannel() (int64, error) {
	return deleteChannelsByStatuses([]int64{common.ChannelStatusAutoDisabled, common.ChannelStatusManuallyDisabled})
}

func deleteChannelsByStatuses(statuses []int64) (int64, error) {
	var ids []int
	if err := DB.Model(&Channel{}).Where("status IN ?", statuses).Pluck("id", &ids).Error; err != nil {
		return 0, err
	}
	return BatchDeleteChannels(ids)
}

func GetPaginatedTags(offset int, limit int) ([]*string, error) {
	return GetPaginatedChannelTags(DB.Model(&Channel{}), offset, limit)
}

func GetPaginatedChannelTags(query *gorm.DB, offset int, limit int) ([]*string, error) {
	var tags []*string
	err := query.
		Select("DISTINCT tag").
		Where("tag is not null AND tag != ''").
		Order(clause.OrderByColumn{Column: clause.Column{Name: "tag"}}).
		Offset(offset).
		Limit(limit).
		Find(&tags).Error
	return tags, err
}

func SearchTags(keyword string, group string, model string, idSort bool) ([]*string, error) {
	var tags []*string
	order := "priority desc"
	if idSort {
		order = "id desc"
	}

	subQuery := channelSearchQuery(keyword, group, model).
		Select("tag").
		Where("tag != ''").
		Order(order)

	err := DB.Table("(?) as sub", subQuery).
		Select("DISTINCT tag").
		Find(&tags).Error

	if err != nil {
		return nil, err
	}

	return tags, nil
}

func (channel *Channel) ValidateSettings() error {
	channelParams := &dto.ChannelSettings{}
	if channel.Setting != nil && *channel.Setting != "" {
		err := common.Unmarshal([]byte(*channel.Setting), channelParams)
		if err != nil {
			return err
		}
	}
	if _, err := common.ParseProxyURLStrict(channelParams.Proxy); err != nil {
		return fmt.Errorf("invalid channel proxy: %w", err)
	}
	if err := channelParams.ValidateHTTPTransport(); err != nil {
		return err
	}
	if err := channelParams.ValidateStreamResponseHeaders(); err != nil {
		return err
	}
	channelOtherSettings := &dto.ChannelOtherSettings{}
	if channel.OtherSettings != "" {
		err := common.UnmarshalJsonStr(channel.OtherSettings, channelOtherSettings)
		if err != nil {
			return err
		}
	}
	// A live channel can serve both V1 and V2 requests. Its original settings
	// remain V1; V2 bodies are published per model in immutable releases.
	if !isLegacyParameterPolicy(channelOtherSettings.PolicyVersion) {
		return errors.New("Invalid parameters")
	}
	if err := channelOtherSettings.ValidateToolLossPolicy(); err != nil {
		return err
	}
	if err := channelOtherSettings.CacheWriteSimulation.Validate(); err != nil {
		return err
	}
	if preset := common.GetAdvancedCustomPreset(channel.Type); preset != nil {
		channelOtherSettings.AdvancedCustom = preset
	}
	if constant.IsAdvancedCustomChannel(channel.Type) {
		if channelOtherSettings.AdvancedCustom == nil {
			return fmt.Errorf("advanced_custom is required")
		}
	}
	if channelOtherSettings.AdvancedCustom != nil {
		if err := channelOtherSettings.AdvancedCustom.Validate(); err != nil {
			return err
		}
	}
	if channelOtherSettings.ParameterCapabilities != nil {
		if err := channelOtherSettings.ParameterCapabilities.Validate(); err != nil {
			return err
		}
	}
	if constant.IsAdvancedCustomChannel(channel.Type) && channelOtherSettings.UpstreamModelUpdateCheckEnabled {
		if _, ok := channelOtherSettings.AdvancedCustom.ModelListRoute(); !ok {
			return fmt.Errorf("advanced custom channels require a %s route when upstream model update checks are enabled", dto.AdvancedCustomModelListPath)
		}
	}
	return nil
}

func (channel *Channel) GetSetting() dto.ChannelSettings {
	setting := dto.ChannelSettings{}
	if channel.Setting != nil && *channel.Setting != "" {
		err := common.Unmarshal([]byte(*channel.Setting), &setting)
		if err != nil {
			common.SysLog(common.LogText("failed to unmarshal setting: channel_id=%d, error=%v", channel.Id, err))
			channel.Setting = nil // 清空设置以避免后续错误
			_ = channel.Save()    // 保存修改
		}
	}
	return setting
}

func (channel *Channel) SetSetting(setting dto.ChannelSettings) {
	settingBytes, err := common.Marshal(setting)
	if err != nil {
		common.SysLog(common.LogText("failed to marshal setting: channel_id=%d, error=%v", channel.Id, err))
		return
	}
	channel.Setting = common.GetPointer[string](string(settingBytes))
}

func (channel *Channel) GetOtherSettings() dto.ChannelOtherSettings {
	setting := dto.ChannelOtherSettings{}
	if channel.OtherSettings != "" {
		err := common.UnmarshalJsonStr(channel.OtherSettings, &setting)
		if err != nil {
			common.SysLog(common.LogText("failed to unmarshal setting: channel_id=%d, error=%v", channel.Id, err))
			channel.OtherSettings = "{}" // 清空设置以避免后续错误
			_ = channel.Save()           // 保存修改
		}
	}
	if preset := common.GetAdvancedCustomPreset(channel.Type); preset != nil {
		setting.AdvancedCustom = preset
	}
	return setting
}

func (channel *Channel) SetOtherSettings(setting dto.ChannelOtherSettings) {
	settingBytes, err := common.Marshal(setting)
	if err != nil {
		common.SysLog(common.LogText("failed to marshal setting: channel_id=%d, error=%v", channel.Id, err))
		return
	}
	channel.OtherSettings = string(settingBytes)
}

func (channel *Channel) GetParamOverride() map[string]any {
	paramOverride := make(map[string]any)
	if channel.ParamOverride != nil && *channel.ParamOverride != "" {
		err := common.Unmarshal([]byte(*channel.ParamOverride), &paramOverride)
		if err != nil {
			common.SysLog(common.LogText("failed to unmarshal param override: channel_id=%d, error=%v", channel.Id, err))
		}
	}
	return paramOverride
}

func (channel *Channel) GetHeaderOverride() map[string]any {
	headerOverride := make(map[string]any)
	if channel.HeaderOverride != nil && *channel.HeaderOverride != "" {
		err := common.Unmarshal([]byte(*channel.HeaderOverride), &headerOverride)
		if err != nil {
			common.SysLog(common.LogText("failed to unmarshal header override: channel_id=%d, error=%v", channel.Id, err))
		}
	}
	return headerOverride
}

func GetChannelsByIds(ids []int) ([]*Channel, error) {
	var channels []*Channel
	err := DB.Where("id in (?)", ids).Find(&channels).Error
	return channels, err
}

func BatchSetChannelTag(ids []int, tag *string) error {
	// 开启事务
	tx := DB.Begin()
	if tx.Error != nil {
		return tx.Error
	}

	// 更新标签
	err := tx.Model(&Channel{}).Where("id in (?)", ids).Update("tag", tag).Error
	if err != nil {
		tx.Rollback()
		return err
	}

	// update ability status
	var channels []*Channel
	err = tx.Where("id IN ?", ids).Find(&channels).Error
	if err != nil {
		tx.Rollback()
		return err
	}

	for _, channel := range channels {
		err = channel.UpdateAbilities(tx)
		if err != nil {
			tx.Rollback()
			return err
		}
	}

	// 提交事务
	return tx.Commit().Error
}

// CountAllChannels returns total channels in DB
func CountAllChannels() (int64, error) {
	var total int64
	err := DB.Model(&Channel{}).Count(&total).Error
	return total, err
}

// CountAllTags returns number of non-empty distinct tags
func CountAllTags() (int64, error) {
	return CountChannelTags(DB.Model(&Channel{}))
}

func CountChannelTags(query *gorm.DB) (int64, error) {
	var total int64
	err := query.Where("tag is not null AND tag != ''").Distinct("tag").Count(&total).Error
	return total, err
}

// Get channels of specified type with pagination
func GetChannelsByType(startIdx int, num int, idSort bool, channelType int) ([]*Channel, error) {
	var channels []*Channel
	order := "priority desc"
	if idSort {
		order = "id desc"
	}
	err := DB.Where("type = ?", channelType).Order(order).Limit(num).Offset(startIdx).Omit("key").Find(&channels).Error
	return channels, err
}

// Count channels of specific type
func CountChannelsByType(channelType int) (int64, error) {
	var count int64
	err := DB.Model(&Channel{}).Where("type = ?", channelType).Count(&count).Error
	return count, err
}

// Return map[type]count for all channels
func CountChannelsGroupByType() (map[int64]int64, error) {
	type result struct {
		Type  int64 `gorm:"column:type"`
		Count int64 `gorm:"column:count"`
	}
	var results []result
	err := DB.Model(&Channel{}).Select("type, count(*) as count").Group("type").Find(&results).Error
	if err != nil {
		return nil, err
	}
	counts := make(map[int64]int64)
	for _, r := range results {
		counts[r.Type] = r.Count
	}
	return counts, nil
}
