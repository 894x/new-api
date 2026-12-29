package model

import (
	"bytes"
	"context"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	hostdto "github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	"github.com/QuantumNous/new-api/pkg/groupdiscount"
	commonRelay "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	hosttypes "github.com/QuantumNous/new-api/types"
	"gorm.io/gorm"
)

type TaskStatus string

func (t TaskStatus) ToVideoStatus() string {
	var status string
	switch t {
	case TaskStatusNotStart, TaskStatusQueued, TaskStatusSubmitted:
		status = dto.VideoStatusQueued
	case TaskStatusInProgress, TaskStatusRetrying:
		status = dto.VideoStatusInProgress
	case TaskStatusSuccess:
		status = dto.VideoStatusCompleted
	case TaskStatusFailure:
		status = dto.VideoStatusFailed
	default:
		status = dto.VideoStatusUnknown // Default fallback
	}
	return status
}

const (
	TaskStatusNotStart   TaskStatus = "NOT_START"
	TaskStatusSubmitted             = "SUBMITTED"
	TaskStatusQueued                = "QUEUED"
	TaskStatusInProgress            = "IN_PROGRESS"
	TaskStatusFailure               = "FAILURE"
	TaskStatusSuccess               = "SUCCESS"
	TaskStatusUnknown               = "UNKNOWN"
	TaskStatusRetrying   TaskStatus = "RETRYING"
)

// TaskRefundLegacyCutoff separates tasks created before timeout refunds were
// introduced. Those legacy tasks are failed without an automatic refund.
const TaskRefundLegacyCutoff int64 = 1771718400 // 2026-02-22 00:00:00 UTC

type Task struct {
	ID        int64                 `json:"id" gorm:"primary_key;AUTO_INCREMENT"`
	CreatedAt int64                 `json:"created_at" gorm:"index"`
	UpdatedAt int64                 `json:"updated_at"`
	TaskID    string                `json:"task_id" gorm:"type:varchar(191);index"` // 第三方id，不一定有/ song id\ Task id
	Platform  constant.TaskPlatform `json:"platform" gorm:"type:varchar(30);index"` // 平台
	UserId    int                   `json:"user_id" gorm:"index"`
	Group     string                `json:"group" gorm:"type:varchar(50)"` // 修正计费用
	ChannelId int                   `json:"channel_id" gorm:"index"`
	Quota     int                   `json:"quota"`
	// nil preserves polling compatibility for rows created before the billing
	// readiness gate. New prepared/pending rows stay false until their billing
	// state is durably confirmed.
	BillingReady           *bool                `json:"-" gorm:"index"`
	BillingRecoveryPending bool                 `json:"-" gorm:"index"`
	Action                 string               `json:"action" gorm:"type:varchar(40);index"` // 任务类型, song, lyrics, description-mode
	Status                 TaskStatus           `json:"status" gorm:"type:varchar(20);index"` // 任务状态
	FailReason             string               `json:"fail_reason"`
	SubmitTime             int64                `json:"submit_time" gorm:"index"`
	StartTime              int64                `json:"start_time" gorm:"index"`
	FinishTime             int64                `json:"finish_time" gorm:"index"`
	Progress               string               `json:"progress" gorm:"type:varchar(20);index"`
	Properties             Properties           `json:"properties" gorm:"type:json"`
	Username               string               `json:"username,omitempty" gorm:"-"`
	Usage                  *hosttypes.TaskUsage `json:"usage,omitempty" gorm:"-"`
	// 禁止返回给用户，内部可能包含key等隐私信息
	PrivateData TaskPrivateData `json:"-" gorm:"column:private_data;type:json"`
	Data        json.RawMessage `json:"data" gorm:"type:json"`
}

func (t *Task) SetData(data any) {
	b, _ := common.Marshal(data)
	t.Data = json.RawMessage(b)
}

func (t *Task) GetData(v any) error {
	return common.Unmarshal(t.Data, &v)
}

type Properties struct {
	Input             string                 `json:"input"`
	UpstreamModelName string                 `json:"upstream_model_name,omitempty"`
	OriginModelName   string                 `json:"origin_model_name,omitempty"`
	RequestParameters *TaskRequestParameters `json:"request_parameters,omitempty"`
}

type TaskRequestParameters struct {
	Resolution string `json:"resolution,omitempty"`
	Duration   int    `json:"duration,omitempty"`
	Ratio      string `json:"ratio,omitempty"`
}

func (m *Properties) Scan(val any) error {
	bytesValue := jsonScanBytes(val)
	if len(bytesValue) == 0 {
		*m = Properties{}
		return nil
	}
	return common.Unmarshal(bytesValue, m)
}

func (m Properties) Value() (driver.Value, error) {
	if m == (Properties{}) {
		return nil, nil
	}
	// 必须返回 string 而非 []byte:PG simple protocol 下 []byte 按 bytea 编码,
	// 写 json 列会触发 SQLSTATE 22P02。
	b, err := common.Marshal(m)
	if err != nil {
		return nil, err
	}
	return string(b), nil
}

type MediaRetryPolicy struct {
	Kind        string `json:"kind"`
	MaxRetries  int    `json:"max_retries"`
	StatusCodes string `json:"status_codes"`
	Inherited   bool   `json:"inherited,omitempty"`
	OnFailure   bool   `json:"on_failure"`
}

// TaskMediaRetry is private to the scheduler. Never persist a client token,
// cookie or the selected provider's request headers in the replay envelope.
type TaskMediaRetry struct {
	Policy          MediaRetryPolicy        `json:"policy"`
	PolicyVersion   int                     `json:"policy_version,omitempty"`
	PolicyRevision  string                  `json:"policy_revision,omitempty"`
	RoutingGroup    string                  `json:"routing_group,omitempty"`
	BodyStage       string                  `json:"body_stage,omitempty"`
	OriginalSize    int64                   `json:"original_size,omitempty"`
	AttemptCount    int                     `json:"attempt_count,omitempty"`
	Channels        []int                   `json:"channels"`
	Body            []byte                  `json:"body,omitempty"`
	ContentType     string                  `json:"content_type,omitempty"`
	IdempotencyKey  string                  `json:"idempotency_key,omitempty"`
	ResponseFormat  string                  `json:"response_format,omitempty"`
	Model           string                  `json:"model"`
	Protocol        string                  `json:"protocol,omitempty"`
	NativeRoute     string                  `json:"native_route,omitempty"`
	Plugin          string                  `json:"plugin,omitempty"`
	InitialPlatform constant.TaskPlatform   `json:"initial_platform"`
	Filters         []hostdto.ChannelFilter `json:"filters,omitempty"`
}

// Attempts includes same-channel retries, which do not extend Channels. An
// older replay envelope has only the distinct channel list.
func (s *TaskMediaRetry) Attempts() int {
	return max(len(s.Channels), s.AttemptCount)
}

type TaskPrivateData struct {
	MultiKeyLeaseID         string                 `json:"multi_key_lease_id,omitempty"`
	MultiKeyDiscountBPS     int                    `json:"multi_key_discount_bps,omitempty"`
	MultiKeyOriginalQuota   *int                   `json:"multi_key_original_quota,omitempty"`
	MultiKeyReleaseOnSubmit bool                   `json:"multi_key_release_on_submit,omitempty"`
	MediaRetry              *TaskMediaRetry        `json:"media_retry,omitempty"`
	GrossProfit             *TaskCostSnapshot      `json:"gross_profit,omitempty"`
	VideoRouting            *VideoRouteSnapshot    `json:"video_routing,omitempty"`
	PendingSubmission       *TaskPendingSubmission `json:"pending_submission,omitempty"`
	Execution               *TaskExecutionSnapshot `json:"execution,omitempty"`
	ResponsesBackground     bool                   `json:"responses_background,omitempty"`
	AssetReferences         *TaskAssetReferences   `json:"asset_references,omitempty"`
	Key                     string                 `json:"key,omitempty"`
	UpstreamTaskID          string                 `json:"upstream_task_id,omitempty"` // 上游真实 task ID
	ResultURL               string                 `json:"result_url,omitempty"`       // 任务成功后的结果 URL（视频地址等）
	// 计费上下文：用于异步退款/差额结算（轮询阶段读取）
	BillingSource  string               `json:"billing_source,omitempty"`  // "wallet" 或 "subscription"
	SubscriptionId int                  `json:"subscription_id,omitempty"` // 订阅 ID，用于订阅退款
	TokenId        int                  `json:"token_id,omitempty"`        // 令牌 ID，用于令牌额度退款
	NodeName       string               `json:"node_name,omitempty"`       // 发起任务的节点名，轮询结算阶段据此归属日志而非最后查询节点
	BillingContext *TaskBillingContext  `json:"billing_context,omitempty"` // 计费参数快照（用于轮询阶段重新计算）
	Usage          *hosttypes.TaskUsage `json:"usage,omitempty"`           // 上游最终用量（安全公开字段的持久化来源）
	// PluginState is plugin-owned cross-round data. Unlike Task.Data it is
	// only replaced when a hook explicitly returns state.
	PluginState json.RawMessage `json:"plugin_state,omitempty"`
	// PollFailures counts consecutive unrecognized or transient poll outcomes.
	PollFailures int `json:"poll_failures,omitempty"`
	// ResultDiscarded marks an immediate terminal result whose submit route
	// declared retainResult: false. The upstream snapshot was never written
	// and every retrieval surface treats the task as not found. The zero
	// value keeps historical rows retained and retrievable.
	ResultDiscarded bool `json:"result_discarded,omitempty"`
}

// TaskAssetReferences preserves metadata when historical tasks are updated.
type TaskAssetReferences struct {
	Items []TaskAssetReference `json:"items"`
}

type TaskAssetReference struct {
	AssetID        string `json:"asset_id"`
	StoredObjectID string `json:"stored_object_id"`
}

func (t *Task) AfterFind(_ *gorm.DB) error {
	t.Usage = t.PrivateData.Usage
	return nil
}

type TaskExecutionSnapshot struct {
	RequestID         string              `json:"request_id,omitempty"`
	RequestPath       string              `json:"request_path,omitempty"`
	TaskPlugin        *TaskPluginSnapshot `json:"task_plugin,omitempty"`
	ChannelRejections []ChannelRejection  `json:"channel_rejections,omitempty"`
}

// ChannelRejection records a local plugin decision, never an upstream attempt.
type ChannelRejection struct {
	ChannelID   int    `json:"channel_id"`
	ChannelName string `json:"channel_name"`
	Plugin      string `json:"plugin"`
	Reason      string `json:"reason"`
}

// TaskPluginSnapshot contains credential-free identity only. Plugin source,
// request/response payloads, and channel secrets must never be added here.
type TaskPluginSnapshot struct {
	Key        string                    `json:"key"`
	Name       string                    `json:"name"`
	Version    string                    `json:"version"`
	Author     *TaskPluginAuthorSnapshot `json:"author,omitempty"`
	APIVersion int                       `json:"api_version"`
	Generation uint64                    `json:"generation"`
}

type TaskPluginAuthorSnapshot struct {
	Name string `json:"name"`
	URL  string `json:"url,omitempty"`
}

// TaskBillingContext 记录任务提交时的计费参数，以便轮询阶段可以重新计算额度。
type TaskBillingContext struct {
	ModelPrice                 float64                      `json:"model_price,omitempty"`                   // 模型单价
	GroupRatio                 float64                      `json:"group_ratio,omitempty"`                   // 分组倍率
	ModelRatio                 float64                      `json:"model_ratio,omitempty"`                   // 模型倍率
	OtherRatios                map[string]float64           `json:"other_ratios,omitempty"`                  // 附加倍率（时长、分辨率等）
	OriginModelName            string                       `json:"origin_model_name,omitempty"`             // 模型名称，必须为OriginModelName
	OriginalQuota              int                          `json:"original_quota,omitempty"`                // 分组折扣前的原始额度
	NetQuota                   int                          `json:"net_quota,omitempty"`                     // 提交阶段最终结算额度
	PendingNetQuota            int                          `json:"pending_net_quota,omitempty"`             // 固定折扣提交/差额结算目标；task.Quota 保留最后确认值
	DiscountSettlementID       string                       `json:"discount_settlement_id,omitempty"`        // 持久化账本幂等键
	DiscountAdjustmentID       string                       `json:"discount_adjustment_id,omitempty"`        // 完成阶段账本调整幂等键
	RefundedQuota              int                          `json:"refunded_quota,omitempty"`                // 已完成资金及统计退款的额度
	ChargeState                string                       `json:"charge_state,omitempty"`                  // 计费状态；非 charged 状态不得自动退款或重算
	RefundState                string                       `json:"refund_state,omitempty"`                  // 退款阶段；模糊 pending 状态必须人工对账
	GroupModelDiscountSnapshot *groupdiscount.Snapshot      `json:"group_model_discount_snapshot,omitempty"` // 提交时冻结的月度策略
	PerCallBilling             bool                         `json:"per_call_billing,omitempty"`              // 按次计费：跳过轮询阶段的差额结算
	TieredSnapshot             *billingexpr.BillingSnapshot `json:"tiered_snapshot,omitempty"`
}

const (
	TaskChargeStatePrepared         = "prepared"
	TaskChargeStateCharged          = "charged"
	TaskChargeStateUncharged        = "uncharged"
	TaskChargeStateReused           = "reused"
	TaskChargeStatePendingReconcile = "pending_reconcile"

	TaskRefundStateFundingPending    = "funding_pending"
	TaskRefundStateFundingApplied    = "funding_applied"
	TaskRefundStateTokenPending      = "token_pending"
	TaskRefundStateTokenApplied      = "token_applied"
	TaskRefundStateAccountingPending = "accounting_pending"
	TaskRefundStateAccountingApplied = "accounting_applied"
	TaskRefundStateCommitted         = "committed"
)

// ResultRetrievable reports whether retrieval surfaces (native query routes,
// protocol retrieve endpoints, artifact projection) may serve this task.
func (t *Task) ResultRetrievable() bool {
	return !t.PrivateData.ResultDiscarded
}

// GetUpstreamTaskID 获取上游真实 task ID（用于与 provider 通信）
// 旧数据没有 UpstreamTaskID 时，TaskID 本身就是上游 ID
func (t *Task) GetUpstreamTaskID() string {
	if t.PrivateData.UpstreamTaskID != "" {
		return t.PrivateData.UpstreamTaskID
	}
	return t.TaskID
}

// GetResultURL 获取任务结果 URL（视频地址等）
// 新数据存在 PrivateData.ResultURL 中；旧数据回退到 FailReason（历史兼容）
func (t *Task) GetResultURL() string {
	if t.PrivateData.ResultURL != "" {
		return t.PrivateData.ResultURL
	}
	return t.FailReason
}

// GenerateTaskID 生成对外暴露的 task_xxxx 格式 ID
func GenerateTaskID() string {
	key, _ := common.GenerateRandomCharsKey(32)
	return "task_" + key
}

func (p *TaskPrivateData) Scan(val any) error {
	bytesValue := jsonScanBytes(val)
	if len(bytesValue) == 0 {
		return nil
	}
	return common.Unmarshal(bytesValue, p)
}

func (p TaskPrivateData) Value() (driver.Value, error) {
	if p.Key == "" && p.UpstreamTaskID == "" && p.ResultURL == "" && p.MultiKeyLeaseID == "" &&
		p.VideoRouting == nil && p.Execution == nil && p.BillingSource == "" && p.SubscriptionId == 0 &&
		p.TokenId == 0 && p.NodeName == "" && p.BillingContext == nil && p.GrossProfit == nil &&
		!p.ResponsesBackground && p.Usage == nil && p.AssetReferences == nil &&
		len(p.PluginState) == 0 && p.PollFailures == 0 && !p.ResultDiscarded && p.PendingSubmission == nil && p.MediaRetry == nil {
		return nil, nil
	}
	// 同 Properties.Value:string 避免 PG simple protocol 的 bytea 编码。
	b, err := common.Marshal(p)
	if err != nil {
		return nil, err
	}
	return string(b), nil
}

// SyncTaskQueryParams 用于包含所有搜索条件的结构体，可以根据需求添加更多字段
type SyncTaskQueryParams struct {
	Platform       constant.TaskPlatform
	ChannelID      string
	TaskID         string
	UserID         string
	Action         string
	Status         string
	StartTimestamp int64
	EndTimestamp   int64
	UserIDs        []int
}

func InitTask(platform constant.TaskPlatform, relayInfo *commonRelay.RelayInfo) *Task {
	properties := Properties{}
	privateData := TaskPrivateData{}
	if relayInfo != nil && relayInfo.ChannelMeta != nil {
		// A New API channel may rotate between several gateway tokens, so the
		// task keeps the key that submitted it and polls with the same identity.
		if relayInfo.ChannelMeta.ChannelType == constant.ChannelTypeGemini ||
			relayInfo.ChannelMeta.ChannelType == constant.ChannelTypeVertexAi ||
			relayInfo.ChannelMeta.ChannelType == constant.ChannelTypeNewAPI {
			privateData.Key = relayInfo.ChannelMeta.ApiKey
		}
		if relayInfo.UpstreamModelName != "" {
			properties.UpstreamModelName = relayInfo.UpstreamModelName
		}
		if relayInfo.OriginModelName != "" {
			properties.OriginModelName = relayInfo.OriginModelName
		}
	}

	// 使用预生成的公开 ID（如果有），否则新生成
	taskID := ""
	if relayInfo.TaskRelayInfo != nil && relayInfo.TaskRelayInfo.PublicTaskID != "" {
		taskID = relayInfo.TaskRelayInfo.PublicTaskID
	} else {
		taskID = GenerateTaskID()
	}

	t := &Task{
		TaskID:      taskID,
		UserId:      relayInfo.UserId,
		Group:       relayInfo.UsingGroup,
		SubmitTime:  time.Now().Unix(),
		Status:      TaskStatusNotStart,
		Progress:    "0%",
		ChannelId:   relayInfo.ChannelId,
		Platform:    platform,
		Properties:  properties,
		PrivateData: privateData,
	}
	return t
}

func TaskGetAllUserTask(userId int, startIdx int, num int, queryParams SyncTaskQueryParams) []*Task {
	var tasks []*Task
	var err error

	// 初始化查询构建器
	query := DB.Where("user_id = ?", userId)

	if queryParams.TaskID != "" {
		query = query.Where("task_id = ?", queryParams.TaskID)
	}
	if queryParams.Action != "" {
		query = query.Where("action = ?", queryParams.Action)
	}
	if queryParams.Status != "" {
		query = query.Where("status = ?", queryParams.Status)
	}
	if queryParams.Platform != "" {
		query = query.Where("platform = ?", queryParams.Platform)
	}
	if queryParams.StartTimestamp != 0 {
		// 假设您已将前端传来的时间戳转换为数据库所需的时间格式，并处理了时间戳的验证和解析
		query = query.Where("submit_time >= ?", queryParams.StartTimestamp)
	}
	if queryParams.EndTimestamp != 0 {
		query = query.Where("submit_time <= ?", queryParams.EndTimestamp)
	}

	// 获取数据
	// Task lists never render the persisted upstream snapshot; the dashboard
	// loads media through the artifacts endpoint instead.
	err = query.Omit("channel_id", "data").Order("id desc").Limit(num).Offset(startIdx).Find(&tasks).Error
	if err != nil {
		return nil
	}

	return tasks
}

func TaskGetAllTasks(startIdx int, num int, queryParams SyncTaskQueryParams) []*Task {
	var tasks []*Task
	var err error

	// 初始化查询构建器
	query := DB

	// 添加过滤条件
	if queryParams.ChannelID != "" {
		query = query.Where("channel_id = ?", queryParams.ChannelID)
	}
	if queryParams.Platform != "" {
		query = query.Where("platform = ?", queryParams.Platform)
	}
	if queryParams.UserID != "" {
		query = query.Where("user_id = ?", queryParams.UserID)
	}
	if len(queryParams.UserIDs) != 0 {
		query = query.Where("user_id in (?)", queryParams.UserIDs)
	}
	if queryParams.TaskID != "" {
		query = query.Where("task_id = ?", queryParams.TaskID)
	}
	if queryParams.Action != "" {
		query = query.Where("action = ?", queryParams.Action)
	}
	if queryParams.Status != "" {
		query = query.Where("status = ?", queryParams.Status)
	}
	if queryParams.StartTimestamp != 0 {
		query = query.Where("submit_time >= ?", queryParams.StartTimestamp)
	}
	if queryParams.EndTimestamp != 0 {
		query = query.Where("submit_time <= ?", queryParams.EndTimestamp)
	}

	// 获取数据
	err = query.Omit("data").Order("id desc").Limit(num).Offset(startIdx).Find(&tasks).Error
	if err != nil {
		return nil
	}

	return tasks
}

func GetTimedOutUnfinishedTasks(cutoffUnix int64, limit int) []*Task {
	recoverTaskBillingRowsBeforePolling()
	var tasks []*Task
	err := DB.Where("progress != ?", "100%").
		Where("status NOT IN ?", []string{TaskStatusFailure, TaskStatusSuccess}).
		Where("(billing_ready IS NULL OR billing_ready = ?)", true).
		Where("submit_time < ?", cutoffUnix).
		Order("submit_time").
		Limit(limit).
		Find(&tasks).Error
	if err != nil {
		return nil
	}
	return tasks
}

func GetAllUnFinishSyncTasks(limit int) []*Task {
	recoverTaskBillingRowsBeforePolling()
	var tasks []*Task
	var err error
	// get all tasks progress is not 100%
	err = DB.Where("progress != ?", "100%").
		Where("status != ?", TaskStatusFailure).
		Where("status != ?", TaskStatusSuccess).
		Where("(billing_ready IS NULL OR billing_ready = ?)", true).
		Limit(limit).
		Order("id").
		Find(&tasks).Error
	if err != nil {
		return nil
	}
	return tasks
}

// HasUnfinishedSyncTasks reports whether at least one async (Suno/video) task is
// still in progress. It is a cheap existence check (LIMIT 1) used to decide
// whether the async_task_poll system task needs to run; when no task is pending
// the scheduler skips creating a row entirely.
func HasUnfinishedSyncTasks() bool {
	recoverTaskBillingRowsBeforePolling()
	var id int64
	err := DB.Model(&Task{}).
		Where("progress != ?", "100%").
		Where("status != ?", TaskStatusFailure).
		Where("status != ?", TaskStatusSuccess).
		Where("(billing_ready IS NULL OR billing_ready = ?)", true).
		Limit(1).
		Pluck("id", &id).Error
	return err == nil && (id != 0 || multiKeyRecoveryDue())
}

func GetByOnlyTaskId(taskId string) (*Task, bool, error) {
	if taskId == "" {
		return nil, false, nil
	}
	var task *Task
	var err error
	err = DB.Where("task_id = ?", taskId).First(&task).Error
	exist, err := RecordExist(err)
	if err != nil {
		return nil, false, err
	}
	return task, exist, err
}

// GetUniqueByOnlyTaskId resolves a public task identifier only when exactly one
// row owns it. Historical task identifiers were not globally unique, so
// capability-based reads must fail closed instead of selecting an arbitrary
// tenant's row.
func GetUniqueByOnlyTaskId(taskId string) (*Task, bool, error) {
	if taskId == "" {
		return nil, false, nil
	}
	var tasks []*Task
	if err := DB.Where("task_id = ?", taskId).Order("id").Limit(2).Find(&tasks).Error; err != nil {
		return nil, false, err
	}
	if len(tasks) != 1 {
		return nil, false, nil
	}
	return tasks[0], true, nil
}

func GetByTaskId(userId int, taskId string) (*Task, bool, error) {
	if taskId == "" {
		return nil, false, nil
	}
	var task *Task
	var err error
	err = DB.Where("user_id = ? and task_id = ?", userId, taskId).
		First(&task).Error
	exist, err := RecordExist(err)
	if err != nil {
		return nil, false, err
	}
	return task, exist, err
}

func GetByTaskIdsForPlatforms(userID int, platforms []constant.TaskPlatform, taskIDs []string) ([]*Task, error) {
	if len(platforms) == 0 || len(taskIDs) == 0 {
		return nil, nil
	}
	var tasks []*Task
	err := DB.
		Where("user_id = ? AND platform IN ? AND task_id IN ?", userID, platforms, taskIDs).
		Find(&tasks).Error
	if err != nil {
		return nil, err
	}
	return tasks, nil
}

// GetTaskForProtocolObservation reloads one public task through the ownership
// boundary used by long-lived plugin protocol observers. A missing task,
// foreign user, and wrong plugin platform are deliberately indistinguishable.
func GetTaskForProtocolObservation(ctx context.Context, userID int, platform constant.TaskPlatform, taskID string) (*Task, bool, error) {
	if taskID == "" {
		return nil, false, nil
	}
	var task Task
	err := DB.WithContext(ctx).
		Where("user_id = ? AND task_id = ?", userID, taskID).
		First(&task).Error
	exists, err := RecordExist(err)
	if err != nil || !exists {
		return nil, exists, err
	}
	if task.Platform != platform && (task.PrivateData.MediaRetry == nil || task.PrivateData.MediaRetry.InitialPlatform != platform) {
		return nil, false, nil
	}
	return &task, true, nil
}

func GetTasksByTaskIDsAndUsers(taskIDs []string, userIDs []int) ([]*Task, error) {
	if len(taskIDs) == 0 || len(userIDs) == 0 {
		return nil, nil
	}
	var tasks []*Task
	err := DB.Where("task_id IN ? AND user_id IN ?", taskIDs, userIDs).Find(&tasks).Error
	return tasks, err
}

func (Task *Task) Insert() error {
	return Task.InsertWithContext(context.Background())
}

// InsertWithContext creates the row. omitColumns are left out of the INSERT
// (for example "data" when the submit route discards the upstream snapshot)
// while the in-memory task keeps its values for presentation.
func (Task *Task) InsertWithContext(ctx context.Context, omitColumns ...string) error {
	tx := DB.WithContext(ctx)
	if len(omitColumns) > 0 {
		tx = tx.Omit(omitColumns...)
	}
	if err := tx.Create(Task).Error; err != nil {
		return err
	}
	Task.RecordVideoRouting(time.Now().UnixMilli())
	return nil
}

func (t *Task) BeforeCreate(_ *gorm.DB) error {
	t.syncBillingReady()
	return nil
}

func (t *Task) syncBillingReady() {
	billingContext := t.PrivateData.BillingContext
	if billingContext == nil || billingContext.ChargeState == "" {
		return
	}
	ready := billingContext.ChargeState != TaskChargeStatePrepared &&
		billingContext.ChargeState != TaskChargeStatePendingReconcile &&
		!t.BillingRecoveryPending
	t.BillingReady = &ready
}

type taskSnapshot struct {
	Status       TaskStatus
	Progress     string
	StartTime    int64
	FinishTime   int64
	FailReason   string
	ResultURL    string
	Data         json.RawMessage
	PluginState  json.RawMessage
	PollFailures int
}

func (s taskSnapshot) Equal(other taskSnapshot) bool {
	return s.Status == other.Status &&
		s.Progress == other.Progress &&
		s.StartTime == other.StartTime &&
		s.FinishTime == other.FinishTime &&
		s.FailReason == other.FailReason &&
		s.ResultURL == other.ResultURL &&
		bytes.Equal(s.Data, other.Data) &&
		bytes.Equal(s.PluginState, other.PluginState) &&
		s.PollFailures == other.PollFailures
}

func (t *Task) Snapshot() taskSnapshot {
	return taskSnapshot{
		Status:       t.Status,
		Progress:     t.Progress,
		StartTime:    t.StartTime,
		FinishTime:   t.FinishTime,
		FailReason:   t.FailReason,
		ResultURL:    t.PrivateData.ResultURL,
		Data:         t.Data,
		PluginState:  t.PrivateData.PluginState,
		PollFailures: t.PrivateData.PollFailures,
	}
}

func (Task *Task) Update() error {
	var err error
	err = DB.Save(Task).Error
	return err
}

func (t *Task) UpdateQuota() error {
	return DB.Model(t).Update("quota", t.Quota).Error
}

// UpdateBillingState persists the task's charge marker together with its
// private billing snapshot. Refund and adjustment flows use this instead of
// updating quota alone so a retry cannot repeat an already-applied fund move.
func (t *Task) UpdateBillingState() error {
	t.syncBillingReady()
	return DB.Model(t).
		Select("quota", "private_data", "billing_ready", "billing_recovery_pending").
		Updates(t).Error
}

// ConfirmBillingState atomically publishes a completed initial charge. Polling
// cannot observe the task until this compare-and-set wins.
func (t *Task) ConfirmBillingState() (bool, error) {
	t.syncBillingReady()
	if t.BillingReady == nil || !*t.BillingReady {
		return false, errors.New("task billing state is not ready to confirm")
	}
	result := DB.Model(&Task{}).
		Where("id = ? AND billing_ready = ? AND billing_recovery_pending = ?", t.ID, false, false).
		Select("quota", "private_data", "billing_ready", "billing_recovery_pending").
		Updates(t)
	return result.RowsAffected == 1, result.Error
}

// MarkBillingRecoveryPending is the post-settlement handoff used only when a
// dynamic ledger is settled but the task-side final snapshot could not be
// written. Keeping this marker separate from BillingReady prevents an active
// or replayed prepared submission from being mistaken for a recoverable row.
func (t *Task) MarkBillingRecoveryPending() error {
	result := DB.Model(&Task{}).
		Where("id = ? AND billing_ready = ? AND billing_recovery_pending = ?", t.ID, false, false).
		Updates(map[string]any{
			"billing_ready":            false,
			"billing_recovery_pending": true,
		})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return errors.New("task billing recovery handoff was not claimed")
	}
	ready := false
	t.BillingReady = &ready
	t.BillingRecoveryPending = true
	return nil
}

// RecoverSettledInitialBilling promotes only an explicitly handed-off dynamic
// settlement. It never performs funding, token, statistics, or upstream work.
func (t *Task) RecoverSettledInitialBilling() bool {
	if t == nil || t.ID == 0 || !t.BillingRecoveryPending || t.PrivateData.BillingContext == nil {
		return false
	}
	billingContext := t.PrivateData.BillingContext
	if billingContext.DiscountSettlementID == "" || billingContext.DiscountAdjustmentID != "" ||
		(billingContext.ChargeState != TaskChargeStatePrepared &&
			billingContext.ChargeState != TaskChargeStatePendingReconcile) {
		return false
	}
	settlement, err := GetGroupModelDiscountSettlement(billingContext.DiscountSettlementID)
	if err != nil || settlement.Status != GroupModelDiscountStatusSettled ||
		!settlement.AccountingApplied || settlement.UserID != t.UserId ||
		settlement.AccountingUserID != t.UserId || settlement.AccountingChannelID != t.ChannelId ||
		settlement.AccountingQuotaDelta < 0 || settlement.AccountingRequestCountDelta != 1 ||
		settlement.AccountingQuotaDelta != int(settlement.ChargedQuota) ||
		settlement.OriginalQuota != int64(billingContext.OriginalQuota) {
		return false
	}

	previousQuota := t.Quota
	previousNetQuota := billingContext.NetQuota
	previousChargeState := billingContext.ChargeState
	previousRecoveryPending := t.BillingRecoveryPending
	previousBillingReady := t.BillingReady
	t.Quota = settlement.AccountingQuotaDelta
	billingContext.NetQuota = settlement.AccountingQuotaDelta
	billingContext.ChargeState = TaskChargeStateCharged
	t.BillingRecoveryPending = false
	t.syncBillingReady()
	result := DB.Model(&Task{}).
		Where("id = ? AND billing_ready = ? AND billing_recovery_pending = ?", t.ID, false, true).
		Select("quota", "private_data", "billing_ready", "billing_recovery_pending").
		Updates(t)
	if result.Error != nil || result.RowsAffected != 1 {
		t.Quota = previousQuota
		billingContext.NetQuota = previousNetQuota
		billingContext.ChargeState = previousChargeState
		t.BillingRecoveryPending = previousRecoveryPending
		t.BillingReady = previousBillingReady
		return false
	}
	return true
}

func recoverTaskBillingRowsBeforePolling() {
	var tasks []*Task
	if err := DB.Where("billing_recovery_pending = ?", true).Find(&tasks).Error; err != nil {
		return
	}
	for _, task := range tasks {
		task.RecoverSettledInitialBilling()
	}
}

// GetTaskBillingState reloads only the durable evidence needed to reconcile a
// completion-stage discount adjustment without replaying its funding delta.
func GetTaskBillingState(id int64) (*Task, error) {
	var task Task
	err := DB.Select("id", "quota", "private_data", "billing_ready", "billing_recovery_pending").First(&task, id).Error
	return &task, err
}

// UpdateWithStatus performs a conditional UPDATE guarded by fromStatus (CAS).
// Returns (true, nil) if this caller won the update, (false, nil) if
// another process already moved the task out of fromStatus. MySQL commonly
// reports changed rows rather than matched rows, so a same-value no-op update
// can also return false even when the status predicate still matched.
//
// Uses Model().Select("*").Updates() instead of Save() because GORM's Save
// falls back to INSERT ON CONFLICT when the WHERE-guarded UPDATE matches
// zero rows, which silently bypasses the CAS guard.
func (t *Task) UpdateWithStatus(fromStatus TaskStatus) (bool, error) {
	return t.UpdateFromAttempt(fromStatus, t.ChannelId)
}

// Fence stale pollers even if the replacement later has the same status.
func (t *Task) UpdateFromAttempt(fromStatus TaskStatus, fromChannel int) (bool, error) {
	if t.PrivateData.MediaRetry != nil && (t.Status == TaskStatusSuccess || t.Status == TaskStatusFailure) {
		t.PrivateData.MediaRetry.Body = nil
	}
	if fromStatus == TaskStatusRetrying && t.ChannelId != fromChannel {
		return t.commitMediaFailover(fromChannel)
	}
	query := DB.Model(t).Where("status = ?", fromStatus)
	if t.PrivateData.MediaRetry != nil {
		query = query.Where("channel_id = ?", fromChannel)
	}
	result := query.Select("*").Updates(t)
	if result.Error != nil {
		return false, result.Error
	}
	if result.RowsAffected > 0 && (t.Status == TaskStatusSuccess || t.Status == TaskStatusFailure) {
		t.RecordVideoRouting(time.Now().UnixMilli())
	}
	return result.RowsAffected > 0, nil
}

// ClaimMediaRetry moves exactly one attempt out of polling before any I/O.
// A late poll from an older channel cannot win a subsequent generation.
func (t *Task) ClaimMediaRetry(from TaskStatus) (bool, error) {
	result := DB.Model(&Task{}).Where("id = ? AND status = ? AND channel_id = ?", t.ID, from, t.ChannelId).
		Updates(map[string]any{"status": TaskStatusRetrying, "updated_at": time.Now().Unix()})
	return result.RowsAffected == 1, result.Error
}

// TaskBulkUpdateByID performs an unconditional bulk UPDATE by primary key IDs.
// WARNING: This function has NO CAS (Compare-And-Swap) guard — it will overwrite
// any concurrent status changes. DO NOT use in billing/quota lifecycle flows
// (e.g., timeout, success, failure transitions that trigger refunds or settlements).
// For status transitions that involve billing, use Task.UpdateWithStatus() instead.
func TaskBulkUpdateByID(ids []int64, params map[string]any) error {
	if len(ids) == 0 {
		return nil
	}
	return DB.Model(&Task{}).
		Where("id in (?)", ids).
		Updates(params).Error
}

type TaskQuotaUsage struct {
	Mode  string  `json:"mode"`
	Count float64 `json:"count"`
}

// TaskCountAllTasks returns total tasks that match the given query params (admin usage)
func TaskCountAllTasks(queryParams SyncTaskQueryParams) (int64, error) {
	var total int64
	query := DB.Model(&Task{})
	if queryParams.ChannelID != "" {
		query = query.Where("channel_id = ?", queryParams.ChannelID)
	}
	if queryParams.Platform != "" {
		query = query.Where("platform = ?", queryParams.Platform)
	}
	if queryParams.UserID != "" {
		query = query.Where("user_id = ?", queryParams.UserID)
	}
	if len(queryParams.UserIDs) != 0 {
		query = query.Where("user_id in (?)", queryParams.UserIDs)
	}
	if queryParams.TaskID != "" {
		query = query.Where("task_id = ?", queryParams.TaskID)
	}
	if queryParams.Action != "" {
		query = query.Where("action = ?", queryParams.Action)
	}
	if queryParams.Status != "" {
		query = query.Where("status = ?", queryParams.Status)
	}
	if queryParams.StartTimestamp != 0 {
		query = query.Where("submit_time >= ?", queryParams.StartTimestamp)
	}
	if queryParams.EndTimestamp != 0 {
		query = query.Where("submit_time <= ?", queryParams.EndTimestamp)
	}
	err := query.Count(&total).Error
	return total, err
}

// TaskCountAllUserTask returns total tasks for given user
func TaskCountAllUserTask(userId int, queryParams SyncTaskQueryParams) (int64, error) {
	var total int64
	query := DB.Model(&Task{}).Where("user_id = ?", userId)
	if queryParams.TaskID != "" {
		query = query.Where("task_id = ?", queryParams.TaskID)
	}
	if queryParams.Action != "" {
		query = query.Where("action = ?", queryParams.Action)
	}
	if queryParams.Status != "" {
		query = query.Where("status = ?", queryParams.Status)
	}
	if queryParams.Platform != "" {
		query = query.Where("platform = ?", queryParams.Platform)
	}
	if queryParams.StartTimestamp != 0 {
		query = query.Where("submit_time >= ?", queryParams.StartTimestamp)
	}
	if queryParams.EndTimestamp != 0 {
		query = query.Where("submit_time <= ?", queryParams.EndTimestamp)
	}
	err := query.Count(&total).Error
	return total, err
}
func (t *Task) ToOpenAIVideo() *dto.OpenAIVideo {
	openAIVideo := dto.NewOpenAIVideo()
	openAIVideo.ID = t.TaskID
	openAIVideo.Status = t.Status.ToVideoStatus()
	openAIVideo.Model = t.Properties.OriginModelName
	openAIVideo.SetProgressStr(t.Progress)
	openAIVideo.CreatedAt = t.CreatedAt
	if t.Status == TaskStatusSuccess {
		if t.FinishTime != 0 {
			openAIVideo.CompletedAt = t.FinishTime
		} else {
			openAIVideo.CompletedAt = t.UpdatedAt
		}
	}
	return openAIVideo
}

// Publish a replacement and reassign the single existing accounting entry in
// the same transaction. The monthly ledger validates the channel on both the
// completion adjustment and the refund, so both must see the same owner.
func (t *Task) commitMediaFailover(fromChannel int) (bool, error) {
	won := false
	err := DB.Transaction(func(tx *gorm.DB) error {
		result := tx.Model(t).Where("status = ? AND channel_id = ?", TaskStatusRetrying, fromChannel).Select("*").Updates(t)
		if result.Error != nil || result.RowsAffected != 1 {
			return result.Error
		}
		bc := t.PrivateData.BillingContext
		if bc == nil || bc.ChargeState != TaskChargeStateCharged || bc.RefundState != "" || t.Quota < 0 {
			return ErrGroupModelDiscountAccountingConflict
		}
		if bc.DiscountSettlementID != "" {
			var settlement GroupModelDiscountSettlement
			if err := lockForUpdate(tx).Where("request_id = ?", bc.DiscountSettlementID).First(&settlement).Error; err != nil {
				return err
			}
			if settlement.Status != GroupModelDiscountStatusSettled || settlement.AdjustmentRevision != 0 || settlement.ReverseAccountingApplied || settlement.CurrentChargedQuota != int64(t.Quota) || settlement.UserID != t.UserId {
				return ErrGroupModelDiscountAccountingConflict
			}
			if err := validateGroupModelDiscountSettlementAccountingEvidence(settlement, BillingUsageDelta{UserID: t.UserId, ChannelID: fromChannel, QuotaDelta: t.Quota, RequestCountDelta: 1}); err != nil {
				return err
			}
			result = tx.Model(&settlement).Where("accounting_channel_id = ?", fromChannel).Update("accounting_channel_id", t.ChannelId)
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return ErrGroupModelDiscountAccountingConflict
			}
		}
		if t.Quota > 0 {
			// Lock the two counters in a stable order, even for opposite routes.
			for _, id := range []int{min(fromChannel, t.ChannelId), max(fromChannel, t.ChannelId)} {
				delta := t.Quota
				if id == fromChannel {
					delta = -delta
				}
				result = tx.Model(&Channel{}).Where("id = ?", id).Update("used_quota", gorm.Expr("used_quota + ?", delta))
				if result.Error != nil {
					return result.Error
				}
				if result.RowsAffected != 1 {
					return ErrBillingUsageTargetNotFound
				}
			}
		}
		won = true
		return nil
	})
	if err != nil {
		return false, err
	}
	if won {
		t.RecordVideoRouting(time.Now().UnixMilli())
	}
	return won, nil
}
