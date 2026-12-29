package model

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	"github.com/QuantumNous/new-api/types"

	"github.com/gin-gonic/gin"

	"gorm.io/gorm"
)

func applyExplicitLogTextFilter(tx *gorm.DB, column string, value string) (*gorm.DB, error) {
	if value == "" {
		return tx, nil
	}
	if strings.Contains(value, "%") {
		condition, pattern, err := buildLogLikeCondition(column, value)
		if err != nil {
			return nil, err
		}
		return tx.Where(condition, pattern), nil
	}
	return tx.Where(column+" = ?", value), nil
}

func buildLogLikeCondition(column string, value string) (string, string, error) {
	if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		pattern, err := sanitizeClickHouseLikePattern(value)
		if err != nil {
			return "", "", err
		}
		return column + " LIKE ?", pattern, nil
	}

	pattern, err := sanitizeLikePattern(value)
	if err != nil {
		return "", "", err
	}
	return column + " LIKE ? ESCAPE '!'", pattern, nil
}

func sanitizeClickHouseLikePattern(input string) (string, error) {
	input = strings.ReplaceAll(input, `\`, `\\`)
	input = strings.ReplaceAll(input, `_`, `\_`)

	if err := validateLikePattern(input); err != nil {
		return "", err
	}
	return input, nil
}

type Log struct {
	Id                int    `json:"id" gorm:"index:idx_created_at_id,priority:2;index:idx_user_id_id,priority:2;index:idx_log_name_time_id,priority:3"`
	UserId            int    `json:"user_id" gorm:"index;index:idx_user_id_id,priority:1;index:idx_log_user_time,priority:1"`
	CreatedAt         int64  `json:"created_at" gorm:"bigint;index:idx_created_at_id,priority:1;index:idx_created_at_type;index:idx_log_status_time,priority:2;index:idx_log_user_time,priority:2;index:idx_log_name_time_id,priority:2;index:idx_log_type_time_quota,priority:2"`
	Type              int    `json:"type" gorm:"index:idx_created_at_type;index:idx_log_status_time,priority:3;index:idx_log_type_time_quota,priority:1"`
	Content           string `json:"content"`
	Username          string `json:"username" gorm:"index;index:index_username_model_name,priority:2;default:'';index:idx_log_status_time,priority:4;index:idx_log_name_time_id,priority:1"`
	TokenName         string `json:"token_name" gorm:"index;default:''"`
	ModelName         string `json:"model_name" gorm:"index;index:index_username_model_name,priority:1;default:''"`
	Quota             int    `json:"quota" gorm:"default:0;index:idx_log_type_time_quota,priority:3"`
	PromptTokens      int    `json:"prompt_tokens" gorm:"default:0"`
	CompletionTokens  int    `json:"completion_tokens" gorm:"default:0"`
	UseTime           int    `json:"use_time" gorm:"default:0"`
	IsStream          bool   `json:"is_stream"`
	ChannelId         int    `json:"channel" gorm:"index"`
	ChannelName       string `json:"channel_name" gorm:"->"`
	TokenId           int    `json:"token_id" gorm:"default:0;index"`
	Group             string `json:"group" gorm:"index"`
	Ip                string `json:"ip" gorm:"index;default:''"`
	RequestId         string `json:"request_id,omitempty" gorm:"type:varchar(64);index:idx_logs_request_id;default:''"`
	UpstreamRequestId string `json:"upstream_request_id,omitempty" gorm:"type:varchar(128);index:idx_logs_upstream_request_id;default:''"`
	Other             string `json:"other"`
	StatusCode        int    `json:"status_code" gorm:"index:idx_log_status_time,priority:1"`
}

// don't use iota, avoid change log type value
const (
	LogTypeUnknown          = 0
	LogTypeTopup            = 1
	LogTypeConsume          = 2
	LogTypeManage           = 3
	LogTypeSystem           = 4
	LogTypeError            = 5
	LogTypeRefund           = 6
	LogTypeLogin            = 7
	LogTypeAssetUpload      = 8
	LogTypeAssetDelete      = 9
	LogTypeAssetUpdate      = 10
	LogTypeAssetGroupCreate = 11
	LogTypeAssetSync        = 12
)

func ensureLogRequestId(log *Log) {
	if log != nil && log.RequestId == "" {
		log.RequestId = common.NewRequestId()
	}
}

func createLog(log *Log) error {
	ensureLogRequestId(log)
	if err := LOG_DB.Create(log).Error; err != nil {
		return err
	}
	if log.Type == LogTypeError && ErrorLogWritten != nil {
		ErrorLogWritten(log)
	}
	return nil
}

func clickHouseLogOrder(prefix string) string {
	return prefix + "created_at desc, " + prefix + "request_id desc"
}

func assignDisplayLogIds(logs []*Log, startIdx int) {
	for i := range logs {
		logs[i].Id = startIdx + i + 1
	}
}

func formatUserLogs(logs []*Log, startIdx int) {
	for i := range logs {
		logs[i].ChannelName = ""
		logs[i].UpstreamRequestId = ""
		logs[i].Other = formatLogOtherJSON(logs[i].Other, logOtherVisibilityUser)
	}
	assignDisplayLogIds(logs, startIdx)
}

// FormatAdminLogs removes root-only diagnostics while retaining operational
// admin_info. Root callers must not pass their results through this formatter.
func FormatAdminLogs(logs []*Log) {
	for i := range logs {
		logs[i].Other = formatLogOtherJSON(logs[i].Other, logOtherVisibilityAdmin)
	}
}

// FormatRootLogs normalizes legacy metadata into the current scoped shape
// without removing root-only diagnostics.
func FormatRootLogs(logs []*Log) {
	for i := range logs {
		logs[i].Other = formatLogOtherJSON(logs[i].Other, logOtherVisibilityRoot)
	}
}

func GetLogByTokenId(tokenId int) (logs []*Log, err error) {
	order := "id desc"
	if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		order = clickHouseLogOrder("")
	}
	err = LOG_DB.Model(&Log{}).Where("token_id = ?", tokenId).Order(order).Limit(common.MaxRecentItems).Find(&logs).Error
	formatUserLogs(logs, 0)
	return logs, err
}

func RecordLog(userId int, logType int, content *common.Message) {
	if logType == LogTypeConsume && !common.LogConsumeEnabled {
		return
	}
	username, _ := GetUsernameById(userId, false)
	other := NewLogOther()
	log := &Log{
		UserId:    userId,
		Username:  username,
		CreatedAt: common.GetTimestamp(),
		Type:      logType,
		Content:   other.setContent([]*common.Message{content}),
		Other:     other.JSONString(),
	}
	err := createLog(log)
	if err != nil {
		common.SysLog(common.LogText("failed to record log: %s", err.Error()))
	}
}

// RecordLogWithAdminInfo stores operator metadata under other.admin_info and
// an optional, user-visible operation descriptor under other.op for localization.
func RecordLogWithAdminInfo(userId int, logType int, content string, adminInfo *AuditAdminInfo, operation *AuditOperation, request ...*gin.Context) {
	if logType == LogTypeConsume && !common.LogConsumeEnabled {
		return
	}
	username, _ := GetUsernameById(userId, false)
	log := &Log{
		UserId:    userId,
		Username:  username,
		CreatedAt: common.GetTimestamp(),
		Type:      logType,
		Content:   content,
	}
	if logType == LogTypeManage {
		var c *gin.Context
		if len(request) > 0 {
			c = request[0]
		}
		actorRole := 0
		if c != nil {
			actorRole = c.GetInt("role")
		}
		RecordAuditLog(c, AuditLog{UserId: userId, Username: username, ActorRole: actorRole, Category: AuditCategoryOperation, Content: content, Other: AuditOther{AdminInfo: adminInfo, Op: operation}, Success: true})
		return
	}
	if len(request) > 0 && request[0] != nil {
		log.RequestId = request[0].GetString(common.RequestIdKey)
	}
	if adminInfo != nil || operation != nil {
		data, err := common.Marshal(AuditOther{AdminInfo: adminInfo, Op: operation})
		if err != nil {
			common.SysError(common.LogText("failed to encode log admin info: %s", err.Error()))
			return
		}
		log.Other = string(data)
	}
	if err := createLog(log); err != nil {
		common.SysLog(common.LogText("failed to record log: %s", err.Error()))
	}
}

// RecordLoginLog writes new login events to the independent audit table.
// username 由调用方传入（登录流程已持有用户对象），避免额外的数据库查询。
// content 为英文兜底文本（用于导出）；action+params 供前端本地化渲染。
// other 包含 login_method、user_agent 等结构化信息。
func RecordLoginLog(userId, actorRole int, username string, content string, ip string, action string, params map[string]any, other AuditOther, request ...*gin.Context) {
	other.Op = &AuditOperation{Action: action, Params: params}
	var c *gin.Context
	if len(request) > 0 {
		c = request[0]
	}
	RecordAuditLog(c, AuditLog{UserId: userId, Username: username, ActorRole: actorRole, Category: AuditCategoryLogin, Action: action, Content: content, Ip: ip, Other: other, Success: true})
}

// RecordOperationAuditLog 将管理和安全事件写入独立审计表。
// logUserId 为日志归属者，管理审计日志应归属实际操作者；目标资源/用户放入
// action params。username 内部按 logUserId 查询。content 为英文兜底文本（供导出使用）。
// action+params 写入 Other.op，供前端本地化渲染（普通用户可见，不含敏感信息）。
// adminInfo 存放操作者身份（写入 Other.admin_info，普通用户查询时剥离）；
// auditInfo 存放路由/方法/结果等中间件兜底信息（写入 Other.audit_info，普通用户查询时剥离）。
func RecordOperationAuditLog(logUserId, actorRole int, content string, ip string, action string, params map[string]any, adminInfo *AuditAdminInfo, auditInfo *AuditRequestInfo, request ...*gin.Context) {
	username, _ := GetUsernameById(logUserId, false)
	other := AuditOther{
		Op:        &AuditOperation{Action: action, Params: params},
		AdminInfo: adminInfo,
		AuditInfo: auditInfo,
	}
	var c *gin.Context
	if len(request) > 0 {
		c = request[0]
	}
	category := AuditCategoryOperation
	if adminInfo == nil {
		category = AuditCategorySecurity
	}
	status, success := 200, true
	if auditInfo != nil {
		status = auditInfo.Status
		success = auditInfo.Success
	}
	RecordAuditLog(c, AuditLog{UserId: logUserId, Username: username, ActorRole: actorRole, Category: category, Action: action, Content: content, Ip: ip, Status: status, Success: success, Other: other})
}

func RecordTopupLog(userId int, content *common.Message, callerIp string, paymentMethod string, callbackPaymentMethod string) {
	username, _ := GetUsernameById(userId, false)
	other := NewLogOther()
	other.MergeAdmin(map[string]any{
		"server_ip":               common.GetIp(),
		"node_name":               common.NodeName,
		"caller_ip":               callerIp,
		"payment_method":          paymentMethod,
		"callback_payment_method": callbackPaymentMethod,
		"version":                 common.Version,
	})
	log := &Log{
		UserId:    userId,
		Username:  username,
		CreatedAt: common.GetTimestamp(),
		Type:      LogTypeTopup,
		Content:   other.setContent([]*common.Message{content}),
		Ip:        callerIp,
		Other:     other.JSONString(),
	}
	err := createLog(log)
	if err != nil {
		common.SysLog(common.LogText("failed to record topup log: %s", err.Error()))
	}
}

func RecordErrorLog(c *gin.Context, userId int, channelId int, modelName string, tokenName string, content string, tokenId int, useTimeSeconds int,
	isStream bool, group string, other *LogOther) error {
	logger.LogInfo(c, common.LogText("record error log: userId=%d, channelId=%d, modelName=%s, tokenName=%s, content=%s", userId, channelId, modelName, tokenName, common.LocalLogPreview(content)))
	username := c.GetString("username")
	requestId := c.GetString(common.RequestIdKey)
	upstreamRequestId := c.GetString(common.UpstreamRequestIdKey)
	otherStr := other.JSONString()
	// 判断是否需要记录 IP
	needRecordIp := false
	if settingMap, err := GetUserSetting(userId, false); err == nil {
		if settingMap.RecordIpLog {
			needRecordIp = true
		}
	}
	log := &Log{
		UserId:           userId,
		Username:         username,
		CreatedAt:        common.GetTimestamp(),
		Type:             LogTypeError,
		Content:          content,
		PromptTokens:     0,
		CompletionTokens: 0,
		TokenName:        tokenName,
		ModelName:        modelName,
		Quota:            0,
		ChannelId:        channelId,
		TokenId:          tokenId,
		UseTime:          useTimeSeconds,
		IsStream:         isStream,
		Group:            group,
		Ip: func() string {
			if needRecordIp {
				return c.ClientIP()
			}
			return ""
		}(),
		RequestId:         requestId,
		UpstreamRequestId: upstreamRequestId,
		Other:             otherStr,
	}
	err := createLog(log)
	if err != nil {
		logger.LogError(c, common.LogText("failed to record log: %s", err.Error()))
	}
	return err
}

type RecordConsumeLogParams struct {
	// OriginalQuota is independent of customer pricing, including free groups.
	OriginalQuota    *int                                                                             `json:"-"`
	CostInput        func(map[string]bool) (billingexpr.TokenParams, billingexpr.RequestInput, error) `json:"-"`
	Task             *Task                                                                            `json:"-"`
	ImageCount       int                                                                              `json:"-"`
	ChannelId        int                                                                              `json:"channel_id"`
	PromptTokens     int                                                                              `json:"prompt_tokens"`
	CompletionTokens int                                                                              `json:"completion_tokens"`
	ModelName        string                                                                           `json:"model_name"`
	TokenName        string                                                                           `json:"token_name"`
	Quota            int                                                                              `json:"quota"`
	Content          []*common.Message                                                                `json:"content"`
	TokenId          int                                                                              `json:"token_id"`
	UseTimeSeconds   int                                                                              `json:"use_time_seconds"`
	IsStream         bool                                                                             `json:"is_stream"`
	Group            string                                                                           `json:"group"`
	Other            *LogOther                                                                        `json:"other"`
}

func RecordConsumeLog(c *gin.Context, userId int, params RecordConsumeLogParams) {
	if !common.LogConsumeEnabled {
		SettleMultiKeyUsage(c, params)
		return
	}
	logger.LogInfo(c, common.LogText("record consume log: userId=%d, params=%s", userId, common.GetJsonString(params)))
	username := c.GetString("username")
	requestId := c.GetString(common.RequestIdKey)
	upstreamRequestId := c.GetString(common.UpstreamRequestIdKey)
	createdAt := common.GetTimestamp()
	if params.Other == nil {
		params.Other = NewLogOther()
	}
	// Record the observed HTTP status independently of billing or SSE outcome.
	// Async settlement has no response writer and must not invent HTTP success.
	if _, exists := params.Other.public["status_code"]; !exists && c.Writer != nil {
		status := c.Writer.Status()
		if status >= 100 && status <= 599 {
			params.Other.SetPublic("status_code", status)
		}
	}
	if _, exists := params.Other.public["quota_per_unit"]; !exists {
		params.Other.SetPublic("quota_per_unit", common.QuotaPerUnit)
	}
	if !SettleMultiKeyUsage(c, params) {
		params.OriginalQuota = nil
		recordConsumeGrossProfit(params)
	}
	other := params.Other
	content := other.setContent(params.Content)
	otherStr := other.JSONString()
	// 判断是否需要记录 IP
	needRecordIp := false
	if settingMap, err := GetUserSetting(userId, false); err == nil {
		if settingMap.RecordIpLog {
			needRecordIp = true
		}
	}
	log := &Log{
		UserId:           userId,
		Username:         username,
		CreatedAt:        createdAt,
		Type:             LogTypeConsume,
		Content:          content,
		PromptTokens:     params.PromptTokens,
		CompletionTokens: params.CompletionTokens,
		TokenName:        params.TokenName,
		ModelName:        params.ModelName,
		Quota:            params.Quota,
		ChannelId:        params.ChannelId,
		TokenId:          params.TokenId,
		UseTime:          params.UseTimeSeconds,
		IsStream:         params.IsStream,
		Group:            params.Group,
		Ip: func() string {
			if needRecordIp {
				return c.ClientIP()
			}
			return ""
		}(),
		RequestId:         requestId,
		UpstreamRequestId: upstreamRequestId,
		Other:             otherStr,
	}
	// The outbox is persisted before the separate log write. A crash or failed
	// daily update leaves a durable pending event for the recovery worker.
	ensureLogRequestId(log)
	profitCtx, profitCancel := context.WithTimeout(context.Background(), 5*time.Second)
	profitKeys, profitErr := QueueGrossProfitLogs(profitCtx, []Log{*log})
	profitCancel()
	if profitErr != nil {
		logger.LogError(c, "failed to queue gross profit; background log repair will retry: "+profitErr.Error())
	}
	err := createLog(log)
	if err != nil {
		logger.LogError(c, common.LogText("failed to record log: %s", err.Error()))
	}
	for _, key := range profitKeys {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		if err := ApplyGrossProfitEvent(ctx, key); err != nil {
			logger.LogError(c, "gross profit update pending retry: "+err.Error())
		}
		cancel()
	}
	if common.DataExportEnabled {
		var cacheReadTokens, cacheCreationTokens int
		if other != nil {
			cacheReadTokens, _ = other.public["cache_tokens"].(int)
			// The settlement path already normalizes the cache creation total.
			// Do not add the 5m/1h breakdown again or infer tokens from prices.
			cacheCreationTokens, _ = other.public["cache_write_tokens"].(int)
		}
		LogQuotaData(QuotaDataLogParams{
			UserID:              userId,
			Username:            username,
			ModelName:           params.ModelName,
			Quota:               params.Quota,
			CreatedAt:           createdAt,
			TokenUsed:           params.PromptTokens + params.CompletionTokens,
			CacheReadTokens:     int64(cacheReadTokens),
			CacheCreationTokens: int64(cacheCreationTokens),
			UseGroup:            params.Group,
			TokenID:             params.TokenId,
			ChannelID:           params.ChannelId,
			NodeName:            common.NodeName,
		})
	}
}

type RecordTaskBillingLogParams struct {
	RequestID string
	Failure   string
	UserId    int
	LogType   int
	Content   []*common.Message
	ChannelId int
	ModelName string
	Quota     int
	TokenId   int
	Group     string
	Other     *LogOther
	NodeName  string // 任务发起节点；为空时回退当前节点
}

func RecordTaskBillingLog(params RecordTaskBillingLogParams) {
	if params.LogType == LogTypeConsume && !common.LogConsumeEnabled {
		return
	}
	username, _ := GetUsernameById(params.UserId, false)
	tokenName := ""
	if params.TokenId > 0 {
		if token, err := GetTokenById(params.TokenId); err == nil {
			tokenName = token.Name
		}
	}
	createdAt := common.GetTimestamp()
	if params.Other == nil {
		params.Other = NewLogOther()
	}
	if params.LogType == LogTypeConsume {
		if _, exists := params.Other.public["quota_per_unit"]; !exists {
			params.Other.SetPublic("quota_per_unit", common.QuotaPerUnit)
		}
	}
	other := params.Other
	log := &Log{
		UserId:    params.UserId,
		Username:  username,
		CreatedAt: createdAt,
		Type:      params.LogType,
		Content:   other.setContent(params.Content),
		RequestId: params.RequestID,
		TokenName: tokenName,
		ModelName: params.ModelName,
		Quota:     params.Quota,
		ChannelId: params.ChannelId,
		TokenId:   params.TokenId,
		Group:     params.Group,
		Other:     other.JSONString(),
	}
	if params.LogType == LogTypeError && params.Failure != "" {
		log.Content = params.Failure
	}
	err := createLog(log)
	if err != nil {
		common.SysLog(common.LogText("failed to record task billing log: %s", err.Error()))
	}
	if params.LogType == LogTypeConsume && common.DataExportEnabled {
		nodeName := params.NodeName
		if nodeName == "" {
			nodeName = common.NodeName
		}
		LogQuotaData(QuotaDataLogParams{
			UserID:    params.UserId,
			Username:  username,
			ModelName: params.ModelName,
			Quota:     params.Quota,
			CreatedAt: createdAt,
			UseGroup:  params.Group,
			TokenID:   params.TokenId,
			ChannelID: params.ChannelId,
			NodeName:  nodeName,
		})
	}
}

// GetLogStatusCodes returns the valid HTTP statuses recorded anywhere in the
// retained log history, independently of list filters and pagination.
func GetLogStatusCodes(ctx context.Context) ([]int, error) {
	codes := []int{}
	if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		err := LOG_DB.WithContext(ctx).Model(&Log{}).Distinct("status_code").
			Where("status_code >= ? AND status_code <= ?", 100, 599).Order("status_code ASC").Pluck("status_code", &codes).Error
		return codes, err
	}
	// Seek to the next distinct value rather than reading every entry in a
	// low-cardinality index. Reads depend on the number of codes, not log rows.
	for previous := 99; previous < 599; {
		var next struct{ Code int }
		if err := LOG_DB.WithContext(ctx).Model(&Log{}).Select("status_code AS code").
			Where("status_code > ? AND status_code <= ?", previous, 599).
			Order("status_code ASC").Limit(1).Scan(&next).Error; err != nil {
			return nil, err
		}
		if next.Code == 0 {
			break
		}
		codes = append(codes, next.Code)
		previous = next.Code
	}
	return codes, nil
}

type LogStatusCodeCount struct {
	StatusCode int   `json:"status_code"`
	Count      int64 `json:"count"`
}

type LogStatusCodeStats struct {
	Items      []LogStatusCodeCount `json:"items"`
	Total      int64                `json:"total"`
	Recorded   int64                `json:"recorded"`
	Unrecorded int64                `json:"unrecorded"`
}

// GetLogStatusCodeStats counts consumption/error log records, including retry
// records. Missing or invalid statuses stay separate rather than implying 200.
func GetLogStatusCodeStats(ctx context.Context, startTimestamp, endTimestamp int64, username string) (LogStatusCodeStats, error) {
	stats := LogStatusCodeStats{Items: []LogStatusCodeCount{}}
	tx := LOG_DB.WithContext(ctx).Model(&Log{}).
		Where("logs.type IN ?", []int{LogTypeConsume, LogTypeError}).
		Where("logs.created_at >= ? AND logs.created_at <= ?", startTimestamp, endTimestamp)
	tx, err := applyExplicitLogTextFilter(tx, "logs.username", username)
	if err != nil {
		return stats, err
	}
	if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		var rows []LogStatusCodeCount
		if err := tx.Select("logs.status_code, COUNT(*) AS count").Group("logs.status_code").Order("logs.status_code ASC").Scan(&rows).Error; err != nil {
			return stats, err
		}
		for _, row := range rows {
			stats.Total += row.Count
			if row.StatusCode < 100 || row.StatusCode > 599 {
				stats.Unrecorded += row.Count
			} else {
				stats.Recorded += row.Count
				stats.Items = append(stats.Items, row)
			}
		}
		return stats, nil
	}
	// Old rows initially have NULL so adding the column does not rewrite a
	// large PostgreSQL table, including on versions before fast defaults.
	if err := tx.Session(&gorm.Session{}).Where("logs.status_code IS NULL").Count(&stats.Unrecorded).Error; err != nil {
		return stats, err
	}
	stats.Total = stats.Unrecorded
	codes, err := GetLogStatusCodes(ctx)
	if err != nil {
		return stats, err
	}
	// Each equality opens a bounded, covering index range for this status and
	// time window; neither JSON payloads nor unrelated history need to be read.
	for _, code := range append([]int{0}, codes...) {
		var count int64
		if err := tx.Session(&gorm.Session{}).Where("logs.status_code = ?", code).Count(&count).Error; err != nil {
			return stats, err
		}
		stats.Total += count
		if code == 0 {
			stats.Unrecorded += count
		} else if count > 0 {
			stats.Recorded += count
			stats.Items = append(stats.Items, LogStatusCodeCount{StatusCode: code, Count: count})
		}
	}
	return stats, nil
}

// LogFilter holds the search filters for the usage log list.
// Username and Channel are administrator filters.
type LogFilter struct {
	ExcludeLocalValidation bool
	Type                   int
	StatusCode             int
	StartTimestamp         int64
	EndTimestamp           int64
	ModelName              string
	Username               string
	TokenName              string
	Channel                int
	Group                  string
	RequestId              string
	UpstreamRequestId      string
}

func (f LogFilter) apply(tx *gorm.DB) (*gorm.DB, error) {
	var err error
	if f.ExcludeLocalValidation {
		tx = excludeLocalValidation(tx)
	}
	if f.StatusCode != 0 {
		tx = tx.Where("logs.status_code = ?", f.StatusCode)
	}
	if f.Type != LogTypeUnknown {
		tx = tx.Where("logs.type = ?", f.Type)
	}
	if tx, err = applyExplicitLogTextFilter(tx, "logs.model_name", f.ModelName); err != nil {
		return nil, err
	}
	if tx, err = applyExplicitLogTextFilter(tx, "logs.username", f.Username); err != nil {
		return nil, err
	}
	if f.TokenName != "" {
		tx = tx.Where("logs.token_name = ?", f.TokenName)
	}
	if f.RequestId != "" {
		tx = tx.Where("logs.request_id = ?", f.RequestId)
	}
	if f.UpstreamRequestId != "" {
		tx = tx.Where("logs.upstream_request_id = ?", f.UpstreamRequestId)
	}
	if f.StartTimestamp != 0 {
		tx = tx.Where("logs.created_at >= ?", f.StartTimestamp)
	}
	if f.EndTimestamp != 0 {
		tx = tx.Where("logs.created_at <= ?", f.EndTimestamp)
	}
	if f.Channel != 0 {
		tx = tx.Where("logs.channel_id = ?", f.Channel)
	}
	if f.Group != "" {
		tx = tx.Where(map[string]any{"group": f.Group})
	}
	return tx, nil
}

func GetAllLogs(filter LogFilter, startIdx int, num int) (logs []*Log, total int64, err error) {
	tx, err := filter.apply(LOG_DB)
	if err != nil {
		return nil, 0, err
	}
	err = tx.Model(&Log{}).Count(&total).Error
	if err != nil {
		return nil, 0, err
	}
	if num == 0 {
		return nil, total, nil
	}
	order := "logs.created_at desc, logs.id desc"
	if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		order = clickHouseLogOrder("logs.")
	}
	err = tx.Order(order).Limit(num).Offset(startIdx).Find(&logs).Error
	if err != nil {
		return nil, 0, err
	}
	if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		assignDisplayLogIds(logs, startIdx)
	}

	if err = populateLogChannelNames(logs); err != nil {
		return logs, total, err
	}

	return logs, total, nil
}

type LogExportQuery struct {
	Type              int
	StatusCode        int
	StartTimestamp    int64
	EndTimestamp      int64
	ModelName         string
	Username          string
	TokenName         string
	ChannelID         int
	Group             string
	RequestID         string
	UpstreamRequestID string
}

// SelfLogExportQuery contains only filters available to a user's consumption ledger.
// Ownership is a separate required argument, never a client-supplied filter.
type SelfLogExportQuery struct {
	Type           int
	Group          string
	StartTimestamp int64
	EndTimestamp   int64
	ModelName      string
	TokenName      string
	RequestID      string
}

func GetUserConsumptionLogsForExport(userID int, query SelfLogExportQuery, limit int) (logs []*Log, total int64, err error) {
	return GetUserConsumptionLogsForExportContext(context.Background(), userID, query, limit)
}

func GetUserConsumptionLogsForExportContext(ctx context.Context, userID int, query SelfLogExportQuery, limit int) (logs []*Log, total int64, err error) {
	if userID <= 0 || limit <= 0 {
		return nil, 0, errors.New("invalid user consumption export scope")
	}
	tx, err := userConsumptionExportScope(ctx, userID, query)
	if err != nil {
		return nil, 0, err
	}
	if err = tx.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	columns := []string{"created_at", "type", "request_id", "token_name", "model_name", "prompt_tokens", "completion_tokens", "quota", "other"}
	order := "created_at desc, id desc"
	if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		order = clickHouseLogOrder("")
	} else {
		columns = append(columns, "id")
	}
	err = tx.Select(columns).Order(order).Limit(limit + 1).Find(&logs).Error
	return logs, total, err
}

func GetLogsForExport(query LogExportQuery, limit int) (logs []*Log, total int64, err error) {
	return GetLogsForExportContext(context.Background(), query, limit)
}

func GetLogsForExportContext(ctx context.Context, query LogExportQuery, limit int) (logs []*Log, total int64, err error) {
	tx, err := administrativeLogExportScope(ctx, query)
	if err != nil {
		return nil, 0, err
	}
	if err = tx.Model(&Log{}).Count(&total).Error; err != nil {
		return nil, 0, err
	}

	order := "logs.created_at desc, logs.id desc"
	if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		order = clickHouseLogOrder("logs.")
	}
	if err = tx.Order(order).Limit(limit + 1).Find(&logs).Error; err != nil {
		return nil, 0, err
	}
	if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		assignDisplayLogIds(logs, 0)
	}
	if err = populateLogChannelNames(logs); err != nil {
		return logs, total, err
	}
	return logs, total, nil
}

func GetUsageLogsByRequestIDsForExport(requestIDs []string, limit int) (logs []*Log, truncated bool, err error) {
	return GetUsageLogsByRequestIDsForExportContext(context.Background(), requestIDs, limit)
}

func GetUsageLogsByRequestIDsForExportContext(ctx context.Context, requestIDs []string, limit int) (logs []*Log, truncated bool, err error) {
	const requestIDBatchSize = 500
	for start := 0; start < len(requestIDs); start += requestIDBatchSize {
		end := min(start+requestIDBatchSize, len(requestIDs))
		var batch []*Log
		remaining := limit + 1 - len(logs)
		if remaining <= 0 {
			return logs, true, nil
		}
		err = LOG_DB.WithContext(ctx).Where("logs.type IN ?", []int{LogTypeConsume, LogTypeError}).
			Where("logs.request_id IN ?", requestIDs[start:end]).
			Limit(remaining).
			Find(&batch).Error
		if err != nil {
			return nil, false, err
		}
		logs = append(logs, batch...)
		if len(logs) > limit {
			return logs[:limit], true, nil
		}
	}
	return logs, false, nil
}

func populateLogChannelNames(logs []*Log) error {
	channelIds := types.NewSet[int]()
	for _, log := range logs {
		if log.ChannelId != 0 {
			channelIds.Add(log.ChannelId)
		}
	}
	if channelIds.Len() == 0 {
		return nil
	}

	var channels []struct {
		Id   int    `gorm:"column:id"`
		Name string `gorm:"column:name"`
	}
	if common.MemoryCacheEnabled {
		for _, channelId := range channelIds.Items() {
			if cacheChannel, err := CacheGetChannel(channelId); err == nil {
				channels = append(channels, struct {
					Id   int    `gorm:"column:id"`
					Name string `gorm:"column:name"`
				}{Id: channelId, Name: cacheChannel.Name})
			}
		}
	} else if err := DB.Table("channels").Select("id, name").Where("id IN ?", channelIds.Items()).Find(&channels).Error; err != nil {
		return err
	}

	channelMap := make(map[int]string, len(channels))
	for _, channel := range channels {
		channelMap[channel.Id] = channel.Name
	}
	for i := range logs {
		logs[i].ChannelName = channelMap[logs[i].ChannelId]
	}
	return nil
}

const logSearchCountLimit = 10000

func GetUserLogs(userId int, filter LogFilter, startIdx int, num int) (logs []*Log, total int64, err error) {
	tx, err := filter.apply(LOG_DB.Where("logs.user_id = ?", userId))
	if err != nil {
		return nil, 0, err
	}
	err = tx.Model(&Log{}).Limit(logSearchCountLimit).Count(&total).Error
	if err != nil {
		common.SysError(common.LogText("failed to count user logs: %s", err.Error()))
		return nil, 0, common.NewMessage("Failed to query logs")
	}
	if num == 0 {
		return nil, total, nil
	}
	order := "logs.id desc"
	if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		order = clickHouseLogOrder("logs.")
	}
	page := tx.Order(order).Limit(num).Offset(startIdx)
	if common.UsingLogDatabase(common.DatabaseTypeSQLite) && (filter.StartTimestamp != 0 || filter.EndTimestamp != 0) {
		// The time index covers rowids, but timestamps can arrive out of order.
		// Sort just IDs so SQLite only reads large payloads for the selected page.
		page = LOG_DB.Where("logs.id IN (?)", page.Select("logs.id")).Order(order)
	}
	err = page.Find(&logs).Error
	if err != nil {
		common.SysError(common.LogText("failed to search user logs: %s", err.Error()))
		return nil, 0, common.NewMessage("Failed to query logs")
	}

	formatUserLogs(logs, startIdx)
	return logs, total, err
}

type Stat struct {
	Quota   int                `json:"quota"`
	Rpm     int                `json:"rpm"`
	Tpm     int                `json:"tpm"`
	Metrics *LogRequestMetrics `json:"metrics,omitempty" gorm:"-"`
}

func SumUsedQuota(logType int, startTimestamp int64, endTimestamp int64, modelName string, username string, tokenName string, channel int, group string) (Stat, error) {
	return QueryLogStats(context.Background(), LogFilter{
		Type: logType, StartTimestamp: startTimestamp, EndTimestamp: endTimestamp,
		ModelName: modelName, Username: username, TokenName: tokenName, Channel: channel, Group: group,
	}, nil, false)
}

func QueryLogStats(ctx context.Context, filter LogFilter, userID *int, metrics bool) (stat Stat, err error) {
	base := LOG_DB.WithContext(ctx).Model(&Log{})
	if userID != nil {
		base = base.Where("logs.user_id = ?", *userID)
	}
	base = base.Session(&gorm.Session{})
	filtered, err := filter.apply(base)
	if err != nil {
		return stat, err
	}
	filtered = filtered.Session(&gorm.Session{})
	tx := filtered.Where("logs.type = ?", LogTypeConsume).Select("COALESCE(sum(quota), 0) quota")

	// Rates always refer to the live minute, even for a historical selection.
	now := time.Now().Unix()
	live := filter
	live.StartTimestamp, live.EndTimestamp = now-60, now
	rpmTpmQuery, err := live.apply(base)
	if err != nil {
		return stat, err
	}
	rpmTpmQuery = rpmTpmQuery.Where("logs.type = ?", LogTypeConsume).
		Select("count(*) rpm, COALESCE(sum(prompt_tokens), 0) + COALESCE(sum(completion_tokens), 0) tpm")

	startTimestamp, endTimestamp := filter.StartTimestamp, filter.EndTimestamp
	// Only the unfiltered common view can reuse whole-day totals. Keep
	// the live minute and any partial days exact, including both endpoints.
	var aggregated bool
	if common.UsingLogDatabase(common.DatabaseTypeSQLite) &&
		userID == nil && filter == (LogFilter{StartTimestamp: startTimestamp, EndTimestamp: endTimestamp}) &&
		startTimestamp > 0 && endTimestamp > startTimestamp && endTimestamp-startTimestamp >= 2*logDaySeconds &&
		endTimestamp-startTimestamp <= 366*logDaySeconds && endTimestamp <= time.Now().Unix()+logDaySeconds {
		quota, cacheErr := sumLogQuotaDays(LOG_DB, startTimestamp, endTimestamp)
		if cacheErr == nil {
			stat.Quota = int(quota)
			aggregated = true
		}
	}
	if !aggregated {
		err = tx.Scan(&stat).Error
	}
	if err != nil {
		common.SysError("failed to query log stat: " + err.Error())
		return stat, errors.New("查询统计数据失败")
	}
	var rateStat struct {
		Rpm int
		Tpm int
	}
	if err := rpmTpmQuery.Scan(&rateStat).Error; err != nil {
		common.SysError(common.LogText("failed to query rpm/tpm stat: %s", err.Error()))
		return stat, common.NewMessage("Failed to query statistics")
	}
	stat.Rpm = rateStat.Rpm
	stat.Tpm = rateStat.Tpm
	if metrics {
		scanCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		stat.Metrics, err = queryLogRequestMetrics(filtered.WithContext(scanCtx))
		if err != nil {
			if ctx.Err() != nil {
				return Stat{}, ctx.Err()
			}
			// Preserve the fast totals if extended metrics cannot be read in time.
			common.SysError("failed to query usage log metrics: " + err.Error())
			stat.Metrics = nil
		}
	}

	return stat, nil
}

func SumUsedToken(logType int, startTimestamp int64, endTimestamp int64, modelName string, username string, tokenName string) (token int) {
	tx := LOG_DB.Table("logs").Select("COALESCE(sum(prompt_tokens), 0) + COALESCE(sum(completion_tokens), 0)")
	if username != "" {
		tx = tx.Where("username = ?", username)
	}
	if tokenName != "" {
		tx = tx.Where("token_name = ?", tokenName)
	}
	if startTimestamp != 0 {
		tx = tx.Where("created_at >= ?", startTimestamp)
	}
	if endTimestamp != 0 {
		tx = tx.Where("created_at <= ?", endTimestamp)
	}
	if modelName != "" {
		tx = tx.Where("model_name = ?", modelName)
	}
	tx.Where("type = ?", LogTypeConsume).Scan(&token)
	return token
}

// UserChannelStat 指定用户在单个渠道上的聚合用量；RPM/TPM 与 SumUsedQuota
// 同口径，取最近 60 秒的实时速率。
type UserChannelStat struct {
	ChannelId        int    `json:"channel_id"`
	ChannelName      string `json:"channel_name"`
	Count            int64  `json:"count"`
	PromptTokens     int64  `json:"prompt_tokens"`
	CompletionTokens int64  `json:"completion_tokens"`
	Quota            int64  `json:"quota"`
	Rpm              int64  `json:"rpm"`
	Tpm              int64  `json:"tpm"`
	FirstAt          int64  `json:"first_at"`
	LastAt           int64  `json:"last_at"`
}

// MySQL can keep running a SELECT after the driver closes its socket. Identify
// only this statement on cancellation, never a connection ID from a prior query.
func scanChannelAnalytics(query *gorm.DB, columns string, dest any, mysql bool) error {
	ctx := query.Statement.Context
	if err := ctx.Err(); err != nil {
		return err
	}
	if !mysql {
		return query.Select(columns).Scan(dest).Error
	}
	pool, err := query.DB()
	if err != nil {
		return err
	}
	// Use an uncached statement so the unique marker doesn't grow GORM's
	// prepared statement cache. Release the pool slot before cleanup, even
	// when the deployment only allows one open connection.
	marker := "/*" + rand.Text() + "*/ "
	scan := func(tx *gorm.DB) error {
		return tx.Select(marker + columns).Scan(dest).Error
	}
	if _, inTx := query.Statement.ConnPool.(gorm.TxCommitter); inTx {
		err = scan(query)
	} else {
		err = query.Connection(scan)
	}
	if ctx.Err() == nil {
		return err
	}

	// The disconnected driver's connection is discarded, but its statement
	// may still be waiting for a lock. Match its random tag on the same server.
	cleanup, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	conn, err := pool.Conn(cleanup)
	if err == nil {
		defer conn.Close()
		var id uint64
		err = conn.QueryRowContext(cleanup,
			"SELECT ID FROM information_schema.PROCESSLIST WHERE DB = DATABASE() AND INFO LIKE ? LIMIT 1",
			"SELECT "+marker+"%").Scan(&id)
		if err == nil {
			_, err = conn.ExecContext(cleanup, "KILL QUERY "+strconv.FormatUint(id, 10))
		}
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		common.SysError("failed to cancel MySQL channel analytics: " + err.Error())
	}
	return ctx.Err()
}

func GetUserChannelStats(ctx context.Context, username string, startTimestamp, endTimestamp int64) ([]UserChannelStat, error) {
	// The console sends browser-local bounds. Keep older links and API calls
	// bounded to one calendar day when either timestamp is omitted.
	if startTimestamp == 0 || endTimestamp == 0 {
		date := time.Now()
		if bound := max(startTimestamp, endTimestamp); bound > 0 {
			date = time.Unix(bound, 0)
		}
		midnight := time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, date.Location())
		if startTimestamp == 0 {
			startTimestamp = midnight.Unix()
		}
		if endTimestamp == 0 {
			endTimestamp = midnight.AddDate(0, 0, 1).Unix() - 1
		}
	}

	logs := LOG_DB.WithContext(ctx).Table("logs").Where("type = ?", LogTypeConsume)
	base, err := applyExplicitLogTextFilter(logs, "username", username)
	if err != nil {
		return nil, err
	}
	// The live rate must not inherit the historical time filter.
	base = base.Session(&gorm.Session{})
	mysql := common.UsingLogDatabase(common.DatabaseTypeMySQL)
	var stats []UserChannelStat
	totals := base.Where("created_at >= ? AND created_at <= ?", startTimestamp, endTimestamp).Group("channel_id")
	const totalColumns = "channel_id, count(*) as count, COALESCE(sum(prompt_tokens), 0) as prompt_tokens, " +
		"COALESCE(sum(completion_tokens), 0) as completion_tokens, COALESCE(sum(quota), 0) as quota, " +
		"min(created_at) as first_at, max(created_at) as last_at"
	if err := scanChannelAnalytics(totals, totalColumns, &stats, mysql); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		common.SysError("failed to query user channel stats: " + err.Error())
		return nil, errors.New("查询用户渠道统计失败")
	}
	if len(stats) == 0 {
		return stats, nil
	}

	var rateRows []UserChannelStat
	rates := base.Where("created_at >= ?", time.Now().Add(-60*time.Second).Unix()).Group("channel_id")
	const rateColumns = "channel_id, count(*) as rpm, COALESCE(sum(prompt_tokens), 0) + COALESCE(sum(completion_tokens), 0) as tpm"
	if err := scanChannelAnalytics(rates, rateColumns, &rateRows, mysql); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		common.SysError("failed to query user channel rpm/tpm: " + err.Error())
		return nil, errors.New("查询用户渠道统计失败")
	}
	rateByChannel := make(map[int]*UserChannelStat, len(rateRows))
	for i := range rateRows {
		rateByChannel[rateRows[i].ChannelId] = &rateRows[i]
	}

	for i := range stats {
		if rate, ok := rateByChannel[stats[i].ChannelId]; ok {
			stats[i].Rpm = rate.Rpm
			stats[i].Tpm = rate.Tpm
		}
	}
	// 按渠道 ID 升序输出，便于与渠道管理页对照
	sort.Slice(stats, func(i, j int) bool {
		return stats[i].ChannelId < stats[j].ChannelId
	})
	fillUserChannelStatNames(ctx, stats)
	return stats, ctx.Err()
}

func fillUserChannelStatNames(ctx context.Context, stats []UserChannelStat) {
	if DB == nil || ctx.Err() != nil {
		return
	}
	ids := make([]int, 0, len(stats))
	for _, stat := range stats {
		if stat.ChannelId != 0 {
			ids = append(ids, stat.ChannelId)
		}
	}
	if len(ids) == 0 {
		return
	}
	var channels []struct {
		Id   int    `gorm:"column:id"`
		Name string `gorm:"column:name"`
	}
	if common.MemoryCacheEnabled {
		for _, id := range ids {
			if cacheChannel, err := CacheGetChannel(id); err == nil {
				channels = append(channels, struct {
					Id   int    `gorm:"column:id"`
					Name string `gorm:"column:name"`
				}{Id: id, Name: cacheChannel.Name})
			}
		}
	} else if err := scanChannelAnalytics(DB.WithContext(ctx).Table("channels").Where("id IN ?", ids), "id, name", &channels, common.UsingMainDatabase(common.DatabaseTypeMySQL)); err != nil {
		if ctx.Err() == nil {
			common.SysError("failed to fill channel names for user channel stats: " + err.Error())
		}
		return
	}
	names := make(map[int]string, len(channels))
	for _, channel := range channels {
		names[channel.Id] = channel.Name
	}
	for i := range stats {
		stats[i].ChannelName = names[stats[i].ChannelId]
	}
}

func CountOldLog(ctx context.Context, targetTimestamp int64) (int64, error) {
	var total int64
	if err := LOG_DB.WithContext(ctx).Model(&Log{}).Where("created_at < ?", targetTimestamp).Count(&total).Error; err != nil {
		return 0, err
	}
	return total, nil
}

func DeleteOldLogBatch(ctx context.Context, targetTimestamp int64, limit int) (int64, error) {
	if limit <= 0 {
		limit = 100
	}
	if nil != ctx.Err() {
		return 0, ctx.Err()
	}

	if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		// ClickHouse DELETE is a heavy mutation that rewrites data parts, so
		// per-batch mutations would be pathologically slow. Remove all matching
		// rows in a single synchronous mutation regardless of limit; the reported
		// count lets the caller's progress loop complete in one pass.
		total, err := CountOldLog(ctx, targetTimestamp)
		if err != nil {
			return 0, err
		}
		if total == 0 {
			return 0, nil
		}
		if err := LOG_DB.WithContext(ctx).Exec(
			"ALTER TABLE logs DELETE WHERE created_at < ? SETTINGS mutations_sync = 1",
			targetTimestamp,
		).Error; err != nil {
			return 0, err
		}
		return total, nil
	}

	result := LOG_DB.WithContext(ctx).Where("created_at < ?", targetTimestamp).Limit(limit).Delete(&Log{})
	if nil != result.Error {
		return 0, result.Error
	}
	return result.RowsAffected, nil
}

// ChannelErrorCount 渠道在时间窗口内的错误日志计数（健康看门狗用）。
type ChannelErrorCount struct {
	ChannelId int   `json:"channel_id"`
	Count     int64 `json:"count"`
}

// Local validation errors have a channel for diagnostics but provide no
// evidence about upstream health. Other is compact JSON text on all dialects.
func excludeLocalValidation(tx *gorm.DB) *gorm.DB {
	return tx.Where("logs.other IS NULL OR logs.other NOT LIKE ?", `%"local_validation":true%`)
}

// GetChannelErrorCounts 统计自 startTimestamp 起各渠道的错误日志数，只统计
// 已启用渠道交给调用方判断，这里只做聚合。
func GetChannelErrorCounts(startTimestamp int64) ([]ChannelErrorCount, error) {
	var counts []ChannelErrorCount
	err := excludeLocalValidation(LOG_DB.Model(&Log{})).
		Select("channel_id, COUNT(*) as count").
		Where("type = ? AND created_at >= ? AND channel_id > 0", LogTypeError, startTimestamp).
		Group("channel_id").
		Find(&counts).Error
	return counts, err
}
