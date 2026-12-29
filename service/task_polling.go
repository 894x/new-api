package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	taskdto "github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	perfmetrics "github.com/QuantumNous/new-api/pkg/perf_metrics"
	"github.com/QuantumNous/new-api/relay/channel/task/taskcommon"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/types"

	"github.com/MoeForge/moego/ojson"
	"github.com/bytedance/gopkg/util/gopool"
	"github.com/samber/lo"
)

// TaskPollingAdaptor 定义轮询所需的最小适配器接口，避免 service -> relay 的循环依赖
type TaskPollingAdaptor interface {
	Init(info *relaycommon.RelayInfo)
	FetchTask(baseURL string, key string, task *model.Task, proxy string) (*http.Response, error)
	ParseTaskResult(task *model.Task, resp *http.Response, body []byte) (*relaycommon.TaskInfo, error)
	// AdjustBillingOnComplete 在任务到达终态（成功/失败）时由轮询循环调用。
	// 返回正数触发差额结算（补扣/退还），返回 0 保持预扣费金额不变。
	AdjustBillingOnComplete(task *model.Task, taskResult *relaycommon.TaskInfo) int
}

type wrappedTaskResultParser interface {
	ParseWrappedTaskResult(task *model.Task, resp *http.Response, body []byte) (*relaycommon.TaskInfo, error)
}

type taskDataSanitizer interface {
	SanitizeTaskData(body []byte, publicTaskID string) []byte
}

type BatchTaskPollingAdaptor interface {
	TaskPollingAdaptor
	FetchMode() string
	FetchBatchTasks(baseURL, key string, tasks []*model.Task, proxy string) (*http.Response, error)
	ParseBatchResult(tasks []*model.Task, resp *http.Response, body []byte) (map[string]*BatchTaskResult, error)
}

const (
	pollClassOK           = "ok"
	pollClassOtherClient  = "other_client"
	pollClassNotFound     = "not_found"
	pollClassAuth         = "auth"
	pollClassTransient    = "transient"
	pollClassUnrecognized = "unrecognized"
	pollClassHookError    = "hook_error"
	pollClassTransport    = "transport_error"
)

type BatchTaskResult struct {
	TaskInfo   relaycommon.TaskInfo
	Action     string
	SubmitTime int64
	StartTime  int64
	FinishTime int64
	Data       any
}

// GetTaskAdaptorFunc 由 main 包注入，用于获取指定平台的任务适配器。
// 打破 service -> relay -> relay/channel -> service 的循环依赖。
var GetTaskAdaptorFunc func(platform constant.TaskPlatform) TaskPollingAdaptor

// sweepTimedOutTasks 在主轮询之前独立清理超时任务。
// 每次最多处理 100 条，剩余的下个周期继续处理。
// 使用 per-task CAS (UpdateWithStatus) 防止覆盖被正常轮询已推进的任务。
func sweepTimedOutTasks(ctx context.Context) {
	if constant.TaskTimeoutMinutes <= 0 {
		return
	}
	cutoff := time.Now().Unix() - int64(constant.TaskTimeoutMinutes)*60
	tasks := model.GetTimedOutUnfinishedTasks(cutoff, 100)
	if len(tasks) == 0 {
		return
	}

	reason := "Task timed out"
	legacyReason := "Task timed out (a task left by the old system is not refunded; contact the administrator)"
	now := time.Now().Unix()
	timedOutCount := 0

	for _, task := range tasks {
		if task.Status == model.TaskStatusRetrying {
			continue
		}
		isLegacy := task.SubmitTime > 0 && task.SubmitTime < model.TaskRefundLegacyCutoff
		if task.PrivateData.PendingSubmission != nil {
			expired, won, err := model.ExpireTaskSubmission(ctx, task.ID, cutoff, now)
			if err != nil {
				logger.LogError(ctx, fmt.Sprintf("expire task submission %s: %v", task.TaskID, err))
				continue
			}
			if won {
				expired.FinishMultiKeyLease()
				recordMediaAttempt(expired)
				timedOutCount++
				if !isLegacy && expired.PrivateData.PendingSubmission.Stage != model.TaskSubmissionUpstream && taskNeedsBillingRefund(expired) {
					RefundTaskQuota(ctx, expired, expired.FailReason)
				}
			}
			continue
		}

		oldStatus := task.Status
		task.Status = model.TaskStatusFailure
		task.Progress = "100%"
		task.FinishTime = now
		if isLegacy {
			task.FailReason = legacyReason
			// 旧系统任务明确不退款，随终态 CAS 一并清掉 quota，
			// 避免留下可再次退款的计费状态。
			task.Quota = 0
		} else {
			task.FailReason = reason
		}

		won, err := task.UpdateWithStatus(oldStatus)
		if err != nil {
			logger.LogError(ctx, common.LogText("sweepTimedOutTasks CAS update error for task %s: %v", task.TaskID, err))
			continue
		}
		if !won {
			logger.LogInfo(ctx, common.LogText("sweepTimedOutTasks: task %s already transitioned, skip", task.TaskID))
			continue
		}
		timedOutCount++
		task.FinishMultiKeyLease()
		recordMediaAttempt(task)
		if !isLegacy && taskNeedsBillingRefund(task) {
			RefundTaskQuota(ctx, task, reason)
		}
	}

	if timedOutCount > 0 {
		logger.LogInfo(ctx, common.LogText("sweepTimedOutTasks: timed out %d tasks", timedOutCount))
	}
}

// TaskPollSummary is the result recorded on an async_task_poll system task row,
// summarizing one polling pass.
type TaskPollSummary struct {
	UnfinishedTasks  int `json:"unfinished_tasks"`
	PlatformsScanned int `json:"platforms_scanned"`
	NullTasksFailed  int `json:"null_tasks_failed"`
}

// RunTaskPollingOnce performs one async-task (Suno/video) polling pass
// synchronously. It honors ctx cancellation (the system-task runner cancels it
// when the lease is lost) and, when report is non-nil, reports progress as
// (processedPlatforms, totalPlatforms). It returns immediately if the task
// adaptor factory has not been wired yet, to avoid a nil call during startup.
func RunTaskPollingOnce(ctx context.Context, report func(processed, total int)) TaskPollSummary {
	summary := TaskPollSummary{}
	if GetTaskAdaptorFunc == nil {
		return summary
	}
	if ctx == nil {
		ctx = context.Background()
	}

	common.SysLog(common.LogText("task progress polling started"))
	if err := model.RecoverTerminalMultiKeyTasks(ctx, time.Now()); err != nil {
		logger.LogError(ctx, common.LogText("failed to recover terminal task key leases: %v", err))
	}
	sweepTimedOutTasks(ctx)
	allTasks := model.GetAllUnFinishSyncTasks(constant.TaskQueryLimit)
	summary.UnfinishedTasks = len(allTasks)
	platformTask := make(map[constant.TaskPlatform][]*model.Task)
	leases := make(map[bool][]string)
	for _, t := range allTasks {
		if t.Status == model.TaskStatusRetrying {
			if t.UpdatedAt+int64(model.TaskSubmissionTimeout/time.Second)+60 < time.Now().Unix() {
				if err := failTaskFromPoll(ctx, nil, t, t.Status, "Task retry outcome unknown"); err != nil {
					logger.LogError(ctx, err.Error())
				}
			}
			continue
		}
		if id := t.PrivateData.MultiKeyLeaseID; id != "" {
			hold := t.HoldsMultiKeyConcurrency()
			leases[hold] = append(leases[hold], id)
		}
		platformTask[t.Platform] = append(platformTask[t.Platform], t)
	}
	// Recover a failed hand-off after insertion or dispatch receipt, and
	// retain reservations for jobs whose configured timeout exceeds the TTL.
	for hold, ids := range leases {
		if err := model.EnsureAsyncMultiKeyLeases(ids, hold); err != nil {
			logger.LogError(ctx, common.LogText("failed to retain multi-key task reservations: %v", err))
		}
	}

	totalPlatforms := len(platformTask)
	processedPlatforms := 0
	for platform, tasks := range platformTask {
		if ctx.Err() != nil {
			break
		}
		if report != nil {
			report(processedPlatforms, totalPlatforms)
		}
		processedPlatforms++
		if len(tasks) == 0 {
			continue
		}
		summary.PlatformsScanned++
		taskChannelM := make(map[int][]string)
		taskM := make(map[string]*model.Task)
		nullTaskIds := make([]int64, 0)
		for _, task := range tasks {
			upstreamID := task.GetUpstreamTaskID()
			if upstreamID == "" {
				if task.PrivateData.MultiKeyLeaseID != "" {
					if err := failTaskFromPoll(ctx, nil, task, task.Status, "Missing upstream task ID"); err != nil {
						logger.LogError(ctx, err.Error())
					}
					summary.NullTasksFailed++
					continue
				}
				// 统计失败的未完成任务
				nullTaskIds = append(nullTaskIds, task.ID)
				continue
			}
			// Provider IDs can collide across accounts. Only translate to
			// provider IDs after grouping by credential in pollTaskBatch.
			rowID := strconv.FormatInt(task.ID, 10)
			taskM[rowID] = task
			taskChannelM[task.ChannelId] = append(taskChannelM[task.ChannelId], rowID)
		}
		if len(nullTaskIds) > 0 {
			summary.NullTasksFailed += len(nullTaskIds)
			err := model.TaskBulkUpdateByID(nullTaskIds, map[string]any{
				"status":   "FAILURE",
				"progress": "100%",
			})
			if err != nil {
				logger.LogError(ctx, common.LogText("Fix null task_id task error: %v", err))
			} else {
				logger.LogInfo(ctx, common.LogText("Fix null task_id task success: %v", nullTaskIds))
			}
		}
		if len(taskChannelM) == 0 {
			continue
		}

		DispatchPlatformUpdate(ctx, platform, taskChannelM, taskM)
	}
	if report != nil && ctx.Err() == nil {
		report(totalPlatforms, totalPlatforms)
	}
	common.SysLog(common.LogText("task progress polling finished"))
	return summary
}

// DispatchPlatformUpdate 按平台分发轮询更新
func DispatchPlatformUpdate(ctx context.Context, platform constant.TaskPlatform, taskChannelM map[int][]string, taskM map[string]*model.Task) {
	if ctx == nil {
		ctx = context.Background()
	}
	if platform == constant.TaskPlatformMidjourney {
		// MJ 轮询由其自身处理，这里预留入口
		return
	}
	adaptor := GetTaskAdaptorFunc(platform)
	if batchAdaptor, ok := adaptor.(BatchTaskPollingAdaptor); ok && batchAdaptor.FetchMode() == "batch" {
		if err := UpdateBatchTasks(ctx, batchAdaptor, taskChannelM, taskM); err != nil {
			common.SysLog(common.LogText("UpdateBatchTasks fail: %s", err))
		}
		return
	}
	if err := UpdateVideoTasks(ctx, platform, taskChannelM, taskM); err != nil {
		common.SysLog(common.LogText("UpdateVideoTasks fail: %s", err))
	}
}

func UpdateBatchTasks(ctx context.Context, adaptor BatchTaskPollingAdaptor, taskChannelM map[int][]string, taskM map[string]*model.Task) error {
	for channelId, taskIds := range taskChannelM {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		err := updateBatchTasks(ctx, adaptor, channelId, taskIds, taskM)
		if err != nil {
			logger.LogError(ctx, common.LogText("channel #%d failed to update async tasks: %s", channelId, err.Error()))
		}
	}
	return nil
}

func updateBatchTasks(ctx context.Context, adaptor BatchTaskPollingAdaptor, channelId int, taskIds []string, taskM map[string]*model.Task) error {
	logger.LogInfo(ctx, common.LogText("channel #%d has %d unfinished tasks", channelId, len(taskIds)))
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if len(taskIds) == 0 {
		return nil
	}
	ch, err := model.CacheGetChannel(channelId)
	if err != nil {
		common.SysLog(common.LogText("CacheGetChannel: %v", err))
		// Collect DB primary key IDs for bulk update (taskIds are upstream IDs, not task_id column values)
		var failedIDs []int64
		for _, upstreamID := range taskIds {
			if t, ok := taskM[upstreamID]; ok {
				if t.PrivateData.MediaRetry != nil || t.PrivateData.MultiKeyLeaseID != "" {
					if pollErr := recordPollFailure(ctx, nil, t, t.Status, pollClassTransport, 0, "channel unavailable"); pollErr != nil {
						logger.LogError(ctx, pollErr.Error())
					}
					continue
				}
				failedIDs = append(failedIDs, t.ID)
			}
		}
		err = model.TaskBulkUpdateByID(failedIDs, map[string]any{
			"fail_reason": "Failed to get the channel information. Please contact the administrator",
			"status":      "FAILURE",
			"progress":    "100%",
		})
		if err != nil {
			common.SysLog(common.LogText("UpdateSunoTask error: %v", err))
		}
		return err
	}
	type batchScope struct {
		model.RequestHeaderPolicies
		key string
	}
	batches := make(map[batchScope][]*model.Task)
	for _, upstreamID := range taskIds {
		if task := taskM[upstreamID]; task != nil {
			policies := batchScope{task.RequestHeaderPolicies(), task.PrivateData.Key}
			batches[policies] = append(batches[policies], task)
		}
	}
	headers := ch.GetHeaderOverride()
	var failures []error
	for policies, tasks := range batches {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := pollTaskBatch(ctx, adaptor, ch, tasks, policies.Merge(headers)); err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

func pollTaskBatch(ctx context.Context, adaptor BatchTaskPollingAdaptor, ch *model.Channel, tasks []*model.Task, headers map[string]any) error {
	proxy := ch.GetSetting().Proxy
	baseURL := ch.GetBaseURL()
	if baseURL == "" {
		baseURL = constant.GetChannelBaseURL(ch.Type)
	}
	// Ignore IDs from any other batch, including other users on this channel.
	taskM := make(map[string]*model.Task, len(tasks))
	for _, task := range tasks {
		taskM[task.GetUpstreamTaskID()] = task
	}
	// The channel type tells plugin adaptors whether the upstream is another
	// New API gateway, the same signal submission derives from the request.
	info := &relaycommon.RelayInfo{}
	info.ChannelMeta = &relaycommon.ChannelMeta{
		ChannelType:          ch.Type,
		ChannelId:            ch.Id,
		ChannelBaseUrl:       baseURL,
		ChannelSetting:       ch.GetSetting(),
		ChannelOtherSettings: ch.GetOtherSettings(),
		HeadersOverride:      headers,
	}
	info.ApiKey = ch.Key
	if len(tasks) > 0 && tasks[0].PrivateData.Key != "" {
		info.ApiKey = tasks[0].PrivateData.Key
	}
	adaptor.Init(info)
	resp, err := adaptor.FetchBatchTasks(baseURL, info.ApiKey, tasks, proxy)
	if err != nil {
		common.SysLog(common.LogText("Get Task Do req error: %v", err))
		return recordPollFailureForTasks(ctx, adaptor, tasks, pollClassTransport, 0, err.Error())
	}
	defer resp.Body.Close()
	responseBody, err := io.ReadAll(resp.Body)
	if err != nil {
		common.SysLog(common.LogText("Get Suno Task parse body error: %v", err))
		return recordPollFailureForTasks(ctx, adaptor, tasks, pollClassTransport, resp.StatusCode, err.Error())
	}
	switch classifyPollHTTP(resp.StatusCode) {
	case pollClassNotFound:
		for _, task := range tasks {
			if task != nil {
				logger.LogWarn(ctx, common.LogText("task %s poll %s (failures=%d, http=%d): %s", task.TaskID, pollClassNotFound, task.PrivateData.PollFailures, resp.StatusCode, unrecognizedPollDetail("", responseBody)))
			}
		}
		return failTasksFromPoll(ctx, adaptor, tasks, "Upstream task not found")
	case pollClassAuth:
		logger.LogWarn(ctx, common.LogText("task poll auth failure channel_id=%d http=%d", ch.Id, resp.StatusCode))
		return recordPollFailureForTasks(ctx, adaptor, tasks, pollClassAuth, resp.StatusCode, "")
	case pollClassTransient:
		return recordPollFailureForTasks(ctx, adaptor, tasks, pollClassTransient, resp.StatusCode, "")
	}
	responseItems, err := adaptor.ParseBatchResult(tasks, resp, responseBody)
	if err != nil {
		return recordPollFailureForTasks(ctx, adaptor, tasks, pollClassHookError, resp.StatusCode, err.Error())
	}
	for upstreamID, responseItem := range responseItems {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		task := taskM[upstreamID]
		if task == nil {
			logger.LogWarn(ctx, common.LogText("Batch task response ignored: unknown task_id=%s", upstreamID))
			continue
		}
		snap := task.Snapshot()
		httpClass := classifyPollHTTP(resp.StatusCode)
		parsedStatus := model.TaskStatus(responseItem.TaskInfo.Status)
		if parsedStatus == model.TaskStatusUnknown || parsedStatus == "" || !knownPollStatus(parsedStatus) {
			if err := recordPollFailure(ctx, adaptor, task, snap.Status, pollClassUnrecognized, resp.StatusCode, responseItem.TaskInfo.Reason); err != nil {
				common.SysLog(common.LogText("UpdateSunoTask task error: %s", err.Error()))
			}
			continue
		}
		if httpClass == pollClassOtherClient && isNonTerminalPollStatus(parsedStatus) {
			if err := recordPollFailure(ctx, adaptor, task, snap.Status, pollClassUnrecognized, resp.StatusCode, responseItem.TaskInfo.Reason); err != nil {
				common.SysLog(common.LogText("UpdateSunoTask task error: %s", err.Error()))
			}
			continue
		}
		if isNonTerminalPollStatus(parsedStatus) {
			task.PrivateData.PollFailures = 0
		}
		if len(responseItem.TaskInfo.PluginState) > 0 {
			task.PrivateData.PluginState = responseItem.TaskInfo.PluginState
		}
		task.Status = lo.If(parsedStatus != "", parsedStatus).Else(task.Status)
		task.FailReason = lo.If(responseItem.TaskInfo.Reason != "", responseItem.TaskInfo.Reason).Else(task.FailReason)
		task.SubmitTime = lo.If(responseItem.SubmitTime != 0, responseItem.SubmitTime).Else(task.SubmitTime)
		task.StartTime = lo.If(responseItem.StartTime != 0, responseItem.StartTime).Else(task.StartTime)
		task.FinishTime = lo.If(responseItem.FinishTime != 0, responseItem.FinishTime).Else(task.FinishTime)
		if responseItem.TaskInfo.Progress != "" {
			task.Progress = responseItem.TaskInfo.Progress
		}
		if responseItem.TaskInfo.Reason != "" || task.Status == model.TaskStatusFailure {
			logger.LogInfo(ctx, common.LogText("%s failed: %s", task.TaskID, task.FailReason))
			task.Status = model.TaskStatusFailure
			task.Progress = "100%"
		}
		if responseItem.TaskInfo.Status == model.TaskStatusSuccess {
			task.Progress = "100%"
		}
		if responseItem.Data != nil {
			task.SetData(responseItem.Data)
		} else if task.Status == model.TaskStatusSuccess || task.Status == model.TaskStatusFailure {
			logger.LogWarn(ctx, common.LogText(
				"Batch task %s reached terminal status without data; preserving existing task data",
				task.TaskID,
			))
		}
		if responseItem.TaskInfo.Url != "" {
			task.PrivateData.ResultURL = responseItem.TaskInfo.Url
		}
		if responseItem.TaskInfo.Usage != nil {
			task.PrivateData.Usage = responseItem.TaskInfo.Usage
			task.Usage = responseItem.TaskInfo.Usage
		}

		isDone := task.Status == model.TaskStatusSuccess || task.Status == model.TaskStatusFailure
		terminalTransition := isDone && snap.Status != task.Status
		if terminalTransition && task.Status == model.TaskStatusFailure {
			if handled, retryErr := retryFailedGeneration(ctx, task, snap.Status, 0); handled {
				if retryErr != nil {
					return retryErr
				}
				continue
			}
		}
		if terminalTransition && task.Status == model.TaskStatusSuccess {
			if task.FinishTime == 0 {
				task.FinishTime = common.GetTimestamp()
			}
			captureTaskProcurement(ctx, task, &responseItem.TaskInfo)
		}
		won, updateErr := task.UpdateWithStatus(snap.Status)
		if updateErr != nil {
			common.SysLog(common.LogText("UpdateSunoTask task error: %s", updateErr.Error()))
			continue
		}
		if !won {
			logger.LogWarn(ctx, common.LogText("Batch task %s already transitioned by another process, skip billing", task.TaskID))
			continue
		}
		if terminalTransition {
			finalizeTerminalTask(ctx, adaptor, task, &responseItem.TaskInfo)
		}
	}
	return nil
}

// UpdateVideoTasks 按渠道更新所有视频任务
func UpdateVideoTasks(ctx context.Context, platform constant.TaskPlatform, taskChannelM map[int][]string, taskM map[string]*model.Task) error {
	channelIDs := make([]int, 0, len(taskChannelM))
	for channelID := range taskChannelM {
		channelIDs = append(channelIDs, channelID)
	}
	sort.Ints(channelIDs)

	var wg sync.WaitGroup
	for _, channelId := range channelIDs {
		taskIds := taskChannelM[channelId]
		if len(taskIds) == 0 {
			continue
		}
		taskIds = append([]string(nil), taskIds...)

		wg.Add(1)
		gopool.Go(func() {
			defer wg.Done()
			if err := updateVideoTasks(ctx, platform, channelId, taskIds, taskM); err != nil {
				logger.LogError(ctx, common.LogText("Channel #%d failed to update video async tasks: %s", channelId, err.Error()))
			}
		})
	}
	wg.Wait()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return nil
}

func updateVideoTasks(ctx context.Context, platform constant.TaskPlatform, channelId int, taskIds []string, taskM map[string]*model.Task) error {
	logger.LogInfo(ctx, common.LogText("Channel #%d pending video tasks: %d", channelId, len(taskIds)))
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if len(taskIds) == 0 {
		return nil
	}
	cacheGetChannel, err := model.CacheGetChannel(channelId)
	if err != nil {
		// Collect DB primary key IDs for bulk update (taskIds are upstream IDs, not task_id column values)
		var failedIDs []int64
		for _, upstreamID := range taskIds {
			if t, ok := taskM[upstreamID]; ok {
				if t.PrivateData.PendingSubmission != nil {
					if pendingErr := submitPendingTask(ctx, nil, t, fmt.Errorf("failed to get submission channel: %w", err)); pendingErr != nil {
						logger.LogError(ctx, pendingErr.Error())
					}
					continue
				}
				if t.PrivateData.MediaRetry != nil || t.PrivateData.MultiKeyLeaseID != "" {
					if pollErr := recordPollFailure(ctx, nil, t, t.Status, pollClassTransport, 0, "channel unavailable"); pollErr != nil {
						logger.LogError(ctx, pollErr.Error())
					}
					continue
				}
				failedIDs = append(failedIDs, t.ID)
			}
		}
		errUpdate := model.TaskBulkUpdateByID(failedIDs, map[string]any{
			"fail_reason": "Failed to get the channel information. Please contact the administrator",
			"status":      "FAILURE",
			"progress":    "100%",
		})
		if errUpdate != nil {
			common.SysLog(common.LogText("UpdateVideoTask error: %v", errUpdate))
		}
		return fmt.Errorf("CacheGetChannel failed: %w", err)
	}
	adaptor := GetTaskAdaptorFunc(platform)
	if adaptor == nil {
		return fmt.Errorf("video adaptor not found")
	}
	channelOtherSettings := cacheGetChannel.GetOtherSettings()
	channelHeaders := cacheGetChannel.GetHeaderOverride()
	meta := relaycommon.ChannelMeta{
		ChannelType:          cacheGetChannel.Type,
		ChannelId:            cacheGetChannel.Id,
		ChannelBaseUrl:       cacheGetChannel.GetBaseURL(),
		ChannelSetting:       cacheGetChannel.GetSetting(),
		ChannelOtherSettings: channelOtherSettings,
		ApiKey:               cacheGetChannel.Key,
	}
	disablePollingSleep := channelOtherSettings.DisableTaskPollingSleep
	for i, taskId := range taskIds {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		attempt := meta
		if key := taskM[taskId].PrivateData.Key; key != "" {
			attempt.ApiKey = key
		}
		attempt.HeadersOverride = taskM[taskId].RequestHeaderPolicies().Merge(channelHeaders)
		adaptor.Init(&relaycommon.RelayInfo{ChannelMeta: &attempt})
		if err := updateVideoSingleTask(ctx, adaptor, cacheGetChannel, taskId, taskM); err != nil {
			logger.LogError(ctx, common.LogText("Failed to update video task %s: %s", taskId, err.Error()))
		}
		if disablePollingSleep || i == len(taskIds)-1 {
			continue
		}

		// sleep 1 second between tasks for this channel only.
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(1 * time.Second):
		}
	}
	return nil
}

func updateVideoSingleTask(ctx context.Context, adaptor TaskPollingAdaptor, ch *model.Channel, taskId string, taskM map[string]*model.Task) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	baseURL := constant.GetChannelBaseURL(ch.Type)
	if ch.GetBaseURL() != "" {
		baseURL = ch.GetBaseURL()
	}
	proxy := ch.GetSetting().Proxy

	task := taskM[taskId]
	if task == nil {
		logger.LogError(ctx, common.LogText("Task %s not found in taskM", taskId))
		return fmt.Errorf("task %s not found", taskId)
	}
	if task.Status == model.TaskStatusRetrying || (task.PrivateData.MediaRetry != nil && (task.Status == model.TaskStatusSuccess || task.Status == model.TaskStatusFailure)) {
		return nil
	}
	if task.PrivateData.PendingSubmission != nil {
		var admissionErr error
		if ch.Status != common.ChannelStatusEnabled {
			admissionErr = fmt.Errorf("submission channel is disabled")
		}
		return submitPendingTask(ctx, adaptor, task, admissionErr)
	}
	key := ch.Key

	privateData := task.PrivateData
	if privateData.Key != "" {
		key = privateData.Key
	}
	snap := task.Snapshot()
	resp, err := adaptor.FetchTask(baseURL, key, task, proxy)
	if err != nil {
		return recordPollFailure(ctx, adaptor, task, snap.Status, pollClassTransport, 0, err.Error())
	}
	defer resp.Body.Close()
	responseBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return recordPollFailure(ctx, adaptor, task, snap.Status, pollClassTransport, resp.StatusCode, err.Error())
	}

	logger.LogDebug(ctx, "updateVideoSingleTask response: %s", responseBody)

	switch classifyPollHTTP(resp.StatusCode) {
	case pollClassNotFound:
		logger.LogWarn(ctx, common.LogText("task %s poll %s (failures=%d, http=%d): %s", task.TaskID, pollClassNotFound, task.PrivateData.PollFailures, resp.StatusCode, unrecognizedPollDetail("", responseBody)))
		return failTaskFromPoll(ctx, adaptor, task, snap.Status, "Upstream task not found")
	case pollClassAuth:
		logger.LogWarn(ctx, common.LogText("task poll auth failure channel_id=%d task=%s http=%d", ch.Id, task.TaskID, resp.StatusCode))
		return recordPollFailure(ctx, adaptor, task, snap.Status, pollClassAuth, resp.StatusCode, "")
	case pollClassTransient:
		return recordPollFailure(ctx, adaptor, task, snap.Status, pollClassTransient, resp.StatusCode, "")
	}

	taskResult := &relaycommon.TaskInfo{}
	if wrappedAdaptor, ok := adaptor.(wrappedTaskResultParser); ok {
		if taskResult, err = wrappedAdaptor.ParseWrappedTaskResult(task, resp, responseBody); err != nil {
			return recordPollFailure(ctx, adaptor, task, snap.Status, pollClassHookError, resp.StatusCode, err.Error())
		}
	} else {
		// try parse as New API response format
		var responseItems taskdto.TaskResponse[model.Task]
		if err = common.Unmarshal(responseBody, &responseItems); err == nil && responseItems.IsSuccess() {
			logger.LogDebug(ctx, "updateVideoSingleTask parsed as new api response format: %+v", responseItems)
			t := responseItems.Data
			taskResult.TaskID = t.TaskID
			taskResult.Status = string(t.Status)
			taskResult.Url = t.GetResultURL()
			taskResult.Progress = t.Progress
			taskResult.Reason = t.FailReason
			task.Data = t.Data
		} else if taskResult, err = adaptor.ParseTaskResult(task, resp, responseBody); err != nil {
			return recordPollFailure(ctx, adaptor, task, snap.Status, pollClassHookError, resp.StatusCode, err.Error())
		}
	}
	logger.LogDebug(ctx, "updateVideoSingleTask taskResult: %+v", taskResult)

	parsedStatus := model.TaskStatus(taskResult.Status)
	if parsedStatus == model.TaskStatusUnknown || parsedStatus == "" || !knownPollStatus(parsedStatus) {
		return recordPollFailure(ctx, adaptor, task, snap.Status, pollClassUnrecognized, resp.StatusCode, unrecognizedPollDetail(taskResult.Reason, responseBody))
	}
	if classifyPollHTTP(resp.StatusCode) == pollClassOtherClient && isNonTerminalPollStatus(parsedStatus) {
		return recordPollFailure(ctx, adaptor, task, snap.Status, pollClassUnrecognized, resp.StatusCode, unrecognizedPollDetail(taskResult.Reason, responseBody))
	}

	storedResponseBody := responseBody
	if sanitizer, ok := adaptor.(taskDataSanitizer); ok {
		storedResponseBody = sanitizer.SanitizeTaskData(responseBody, task.TaskID)
	}
	if privateID := task.PrivateData.UpstreamTaskID; privateID != "" && privateID != task.TaskID {
		var payload any
		if common.Unmarshal(storedResponseBody, &payload) == nil {
			if sanitized, marshalErr := common.Marshal(replacePrivateTaskID(payload, privateID, task.TaskID)); marshalErr == nil {
				storedResponseBody = sanitized
			}
		}
	}
	task.Data = redactVideoResponseBody(storedResponseBody)
	if taskResult.Usage != nil {
		task.PrivateData.Usage = taskResult.Usage
		task.Usage = taskResult.Usage
	}
	if len(taskResult.PluginState) > 0 {
		task.PrivateData.PluginState = taskResult.PluginState
	}
	if isNonTerminalPollStatus(parsedStatus) {
		task.PrivateData.PollFailures = 0
	}

	now := time.Now().Unix()
	shouldFinalizeBilling := false

	task.Status = parsedStatus
	switch parsedStatus {
	case model.TaskStatusSubmitted:
		task.Progress = taskcommon.ProgressSubmitted
	case model.TaskStatusQueued:
		task.Progress = taskcommon.ProgressQueued
	case model.TaskStatusInProgress:
		task.Progress = taskcommon.ProgressInProgress
		if task.StartTime == 0 {
			task.StartTime = now
		}
	case model.TaskStatusSuccess:
		task.Progress = taskcommon.ProgressComplete
		if task.FinishTime == 0 {
			task.FinishTime = now
		}
		if strings.HasPrefix(taskResult.Url, "data:") {
			// data: URI (e.g. Vertex base64 encoded video) — keep in Data, not in ResultURL
			task.PrivateData.ResultURL = taskcommon.BuildProxyURL(task.TaskID)
		} else if taskResult.Url != "" {
			// Direct upstream URL (e.g. Kling, Ali, Doubao, etc.)
			task.PrivateData.ResultURL = taskResult.Url
		} else {
			// No URL from adaptor — construct proxy URL using public task ID
			task.PrivateData.ResultURL = taskcommon.BuildProxyURL(task.TaskID)
		}
		shouldFinalizeBilling = true
	case model.TaskStatusFailure:
		logger.LogJson(ctx, common.LogText("Task %s failed", taskId), task)
		task.Status = model.TaskStatusFailure
		task.Progress = taskcommon.ProgressComplete
		if task.FinishTime == 0 {
			task.FinishTime = now
		}
		task.FailReason = taskResult.Reason
		logger.LogInfo(ctx, common.LogText("Task %s failed: %s", task.TaskID, task.FailReason))
		taskResult.Progress = taskcommon.ProgressComplete
		if handled, retryErr := retryFailedGeneration(ctx, task, snap.Status, 0); handled {
			return retryErr
		}
		shouldFinalizeBilling = true
	}
	if taskResult.Progress != "" {
		task.Progress = taskResult.Progress
	}

	isDone := task.Status == model.TaskStatusSuccess || task.Status == model.TaskStatusFailure
	if isDone && snap.Status != task.Status {
		captureTaskProcurement(ctx, task, taskResult)
		won, err := task.UpdateWithStatus(snap.Status)
		if err != nil {
			logger.LogError(ctx, common.LogText("UpdateWithStatus failed for task %s: %s", task.TaskID, err.Error()))
			shouldFinalizeBilling = false
		} else if !won {
			logger.LogWarn(ctx, common.LogText("Task %s CAS lost or no-op update, skip billing", task.TaskID))
			shouldFinalizeBilling = false
		}
	} else if !snap.Equal(task.Snapshot()) {
		if _, err := task.UpdateWithStatus(snap.Status); err != nil {
			logger.LogError(ctx, common.LogText("Failed to update task %s: %s", task.TaskID, err.Error()))
		}
	} else {
		// No changes, skip update
		logger.LogDebug(ctx, "No update needed for task %s", task.TaskID)
	}

	if shouldFinalizeBilling {
		finalizeTerminalTask(ctx, adaptor, task, taskResult)
	}

	return nil
}

// Freeze the measured procurement basis in the terminal CAS. Free groups and
// other zero-delta settlements do not write a later customer billing update.
func captureTaskProcurement(ctx context.Context, task *model.Task, result *relaycommon.TaskInfo) {
	task.CaptureCostQuantity(result.UsageFacts)
	private := &task.PrivateData
	bc := private.BillingContext
	if task.Status != model.TaskStatusSuccess || private.MultiKeyLeaseID == "" || bc == nil || private.GrossProfit == nil || private.GrossProfit.ChannelDiscount == nil {
		return
	}
	var original int
	var clamp *common.QuotaClamp
	if bc.TieredSnapshot != nil {
		// Evaluating a copy leaves the customer's frozen admission and its
		// usage transition untouched until the successful CAS winner settles.
		snapshot := *bc.TieredSnapshot
		price, err := ComputeTaskUsagePrice(&snapshot, result)
		if err != nil {
			logger.LogWarn(ctx, common.LogText("task %s original price unavailable; retaining estimate: %v", task.TaskID, err))
			return
		}
		original, clamp = common.QuotaRoundChecked(price.ActualQuotaBeforeGroup)
		if bc.DiscountSettlementID != "" && price.ActualQuotaBeforeGroup > 0 && original == 0 {
			original = 1
		}
	} else {
		tokens := result.TotalTokens
		if tokens == 0 {
			tokens = result.CompletionTokens
		}
		if bc.PerCallBilling || bc.GroupRatio != 0 || bc.ModelRatio <= 0 || tokens <= 0 {
			return
		}
		multiplier := 1.0
		if priceData := taskBillingContextPriceData(bc); priceData != nil {
			multiplier = priceData.OtherRatioMultiplier()
		}
		original, _, clamp, _ = taskTokenQuotaFromFrozenRatios(tokens, bc.ModelRatio, bc.GroupRatio, multiplier)
	}
	if clamp != nil {
		logger.LogWarn(ctx, common.LogText("task %s original price was clamped: %+v", task.TaskID, clamp))
		if result.QuotaClamp == nil {
			result.QuotaClamp = clamp
		}
	}
	private.MultiKeyOriginalQuota = &original
}

// finalizeTerminalTask 终态统一收尾（状态 CAS 赢家调用，恰好一次）：采样 + 结算 + 失败兜底退款。
func finalizeTerminalTask(ctx context.Context, adaptor TaskPollingAdaptor, task *model.Task, taskResult *relaycommon.TaskInfo) {
	perfmetrics.RecordTaskResult(task, taskResult)
	billingSettled := settleTaskBillingOnComplete(ctx, adaptor, task, taskResult)
	task.FinishMultiKeyLease()
	recordMediaAttempt(task)
	if task.Status == model.TaskStatusSuccess && task.PrivateData.GrossProfit != nil {
		profitCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if err := task.RecordCompletedTaskProfit(profitCtx); err != nil {
			logger.LogError(ctx, fmt.Sprintf("failed to record gross profit for task %s: %v", task.TaskID, err))
		}
	}
	if task.Status == model.TaskStatusFailure && !billingSettled && taskNeedsBillingRefund(task) {
		RefundTaskQuota(ctx, task, task.FailReason)
	}
}

func redactVideoResponseBody(body []byte) []byte {
	// Only the redacted members change; the rest keeps the upstream bytes.
	if !ojson.ValidBytes(body) || !ojson.GetBytesNoCopy(body, "@this").IsObject() {
		return body
	}
	doc := ojson.NewDoc(body)
	if resp := ojson.GetBytesNoCopy(body, "response"); resp.IsObject() {
		_ = doc.Delete("response.bytesBase64Encoded")
		if video := resp.Get("video"); video.Type == ojson.String {
			_ = doc.Set("response.video", truncateBase64(video.Str))
		}
		if videos := resp.Get("videos"); videos.IsArray() {
			for i, video := range videos.Array() {
				if video.IsObject() {
					_ = doc.Delete(fmt.Sprintf("response.videos.%d.bytesBase64Encoded", i))
				}
			}
		}
	}
	if steps := ojson.GetBytesNoCopy(body, "steps"); steps.IsArray() {
		for i, step := range steps.Array() {
			parts := step.Get("content")
			if !parts.IsArray() {
				continue
			}
			for j, part := range parts.Array() {
				if part.Get("type").String() == "video" {
					_ = doc.Delete(fmt.Sprintf("steps.%d.content.%d.data", i, j))
				}
			}
		}
	}
	return doc.Bytes()
}

func truncateBase64(s string) string {
	const maxKeep = 256
	if len(s) <= maxKeep {
		return s
	}
	return s[:maxKeep] + "..."
}

// settleTaskBillingOnComplete 任务完成时的统一计费调整。
// 返回 true 表示用量结算路径已接管最终计费；失败任务仅在返回 false 时补做全额退款。
// 优先级：1. tiered snapshot → 2. adaptor 调整 → 3. token 重算。
//
// 表达式求值失败会保留预扣额度，因此也视为已接管，避免错误全退。
func settleTaskBillingOnComplete(ctx context.Context, adaptor TaskPollingAdaptor, task *model.Task, taskResult *relaycommon.TaskInfo) bool {
	// Provider usage can accompany a failure. Every pricing mode must leave
	// failure billing to the caller's full refund path.
	if task.Status == model.TaskStatusFailure {
		return false
	}
	if bc := task.PrivateData.BillingContext; bc != nil && bc.TieredSnapshot != nil {
		result, err := ComputeTaskUsagePrice(bc.TieredSnapshot, taskResult)
		if err != nil {
			logger.LogWarn(ctx, common.LogText("task %s expression settlement failed, keeping the pre-consumed quota: %v", task.TaskID, err))
			return true
		}
		if result.Clamp != nil {
			logger.LogWarn(ctx, common.LogText("task %s expression settlement quota was clamped: %+v", task.TaskID, result.Clamp))
		}
		if bc.DiscountSettlementID != "" {
			originalQuota, originalClamp := common.QuotaRoundChecked(result.ActualQuotaBeforeGroup)
			if result.ActualQuotaBeforeGroup > 0 && originalQuota == 0 {
				originalQuota = 1
			}
			adjustTaskMonthlyModelCharge(ctx, task, originalQuota, result.ActualQuotaAfterGroup, common.NewMessage("Settled by the task usage expression"), originalClamp, result.Clamp)
		} else {
			RecalculateTaskQuota(ctx, task, result.ActualQuotaAfterGroup, common.NewMessage("Settled by the task usage expression"), result.Clamp)
		}
		return true
	}
	// 按次计费的成功任务保持预扣；失败任务由调用方全额退款。
	if bc := task.PrivateData.BillingContext; bc != nil && bc.PerCallBilling {
		logger.LogInfo(ctx, common.LogText("task %s is billed per request, skipping difference settlement", task.TaskID))
		return false
	}
	// 优先让 adaptor 决定最终额度。
	if actualQuota := adaptor.AdjustBillingOnComplete(task, taskResult); actualQuota > 0 {
		if bc := task.PrivateData.BillingContext; bc != nil && bc.DiscountSettlementID != "" {
			// Adaptor quota has no pre-group original contract. Prefer the
			// token path when available; otherwise fail closed instead of
			// corrupting the monthly original-quota cursor.
			if taskResult.TotalTokens > 0 {
				RecalculateTaskQuotaByTokens(ctx, task, taskResult.TotalTokens, taskResult.QuotaClamp)
			} else {
				logger.LogError(ctx, fmt.Sprintf("任务 %s adaptor 计费缺少月度折扣原始额度，保持提交结算", task.TaskID))
			}
			return true
		}
		RecalculateTaskQuota(ctx, task, actualQuota, common.NewMessage("Adjusted by the channel adaptor"))
		return true
	}
	// 回退到 token 重算。
	tokens := taskResult.TotalTokens
	if tokens == 0 && taskResult.CompletionTokens > 0 {
		tokens = taskResult.CompletionTokens
	}
	if tokens > 0 {
		return RecalculateTaskQuotaByTokens(ctx, task, tokens, taskResult.QuotaClamp)
	}
	return false
}

// GroupPriceVideoSecondsFact is still referenced by previously frozen group prices.
const GroupPriceVideoSecondsFact = "group_model_price_seconds"

func ValidGroupPriceVideoSeconds(seconds float64) bool {
	return seconds > 0 && seconds <= relaycommon.MaxTaskDurationSeconds
}

// Direct and shared video prices meter delivered seconds. A provider's own
// seconds may include input video and must remain intact for procurement.
func ComputeTaskUsagePrice(snap *billingexpr.BillingSnapshot, result *relaycommon.TaskInfo) (billingexpr.TieredResult, error) {
	direct := snap.GroupModelPriceUnit == ratio_setting.GroupModelPricePerSecond
	if !direct && !snap.RetailVideoOutputSeconds {
		return billingexpr.ComputeTaskUsageQuota(snap, result.UsageFacts)
	}
	var seconds float64
	if usage := result.Usage; usage != nil && usage.Kind == types.TaskUsageKindVideoDuration && usage.Unit == types.TaskUsageUnitSecond {
		seconds = usage.Output
	} else {
		seconds, _ = result.UsageFacts["seconds"].(float64)
	}
	if direct {
		if !ValidGroupPriceVideoSeconds(seconds) {
			return billingexpr.ComputeTaskUsageQuota(snap, nil)
		}
		key := "seconds"
		if !snap.RetailVideoOutputSeconds {
			key = GroupPriceVideoSecondsFact
		}
		return billingexpr.ComputeTaskUsageQuota(snap, map[string]any{key: seconds})
	}
	facts := make(map[string]any, len(result.UsageFacts)+1)
	maps.Copy(facts, result.UsageFacts)
	if ValidGroupPriceVideoSeconds(seconds) {
		facts["seconds"] = seconds
	} else {
		delete(facts, "seconds")
	}
	return billingexpr.ComputeTaskUsageQuota(snap, facts)
}

func classifyPollHTTP(statusCode int) string {
	switch {
	case statusCode >= 200 && statusCode < 300:
		return pollClassOK
	case statusCode == http.StatusNotFound || statusCode == http.StatusGone:
		return pollClassNotFound
	case statusCode == http.StatusUnauthorized || statusCode == http.StatusForbidden:
		return pollClassAuth
	case statusCode == http.StatusTooManyRequests || statusCode >= 500:
		return pollClassTransient
	case statusCode >= 400 && statusCode < 500:
		return pollClassOtherClient
	default:
		return pollClassTransient
	}
}

func knownPollStatus(status model.TaskStatus) bool {
	switch status {
	case model.TaskStatusNotStart, model.TaskStatusSubmitted, model.TaskStatusQueued, model.TaskStatusInProgress, model.TaskStatusSuccess, model.TaskStatusFailure:
		return true
	default:
		return false
	}
}

func isNonTerminalPollStatus(status model.TaskStatus) bool {
	switch status {
	case model.TaskStatusNotStart, model.TaskStatusSubmitted, model.TaskStatusQueued, model.TaskStatusInProgress:
		return true
	default:
		return false
	}
}

// unrecognizedPollDetail pairs the plugin's reason with a bounded copy of the
// upstream body so the WARN line is enough to diagnose a parser gap.
func unrecognizedPollDetail(reason string, body []byte) string {
	const maxBodyChars = 512
	redacted := string(redactVideoResponseBody(body))
	if len(redacted) > maxBodyChars {
		redacted = redacted[:maxBodyChars] + "…"
	}
	if strings.TrimSpace(reason) == "" {
		return "body=" + redacted
	}
	return reason + "; body=" + redacted
}

func recordPollFailure(ctx context.Context, adaptor TaskPollingAdaptor, task *model.Task, fromStatus model.TaskStatus, class string, statusCode int, detail string) error {
	task.PrivateData.PollFailures++
	// TASK_POLL_MAX_FAILURES <= 0 disables the consecutive-failure cutoff, matching
	// TASK_TIMEOUT_MINUTES semantics; the 72h sweep (TASK_TIMEOUT_MINUTES default
	// 4320) remains the only backstop.
	giveUp := constant.TaskPollMaxFailures > 0 && task.PrivateData.PollFailures >= constant.TaskPollMaxFailures
	if giveUp || class == pollClassUnrecognized || class == pollClassHookError {
		// The redacted body is intentionally not persisted to Task.Data on these
		// paths, and the fail reason of a task that is given up is a fixed
		// sentence, so the WARN line is the only operator-visible copy of the
		// class, the status and what the plugin could not interpret.
		logger.LogWarn(ctx, common.LogText("task %s poll %s (failures=%d, http=%d): %s", task.TaskID, class, task.PrivateData.PollFailures, statusCode, detail))
	}
	if giveUp {
		return failTaskFromPoll(ctx, adaptor, task, fromStatus, "Failed to query the upstream task status")
	}
	if _, err := task.UpdateWithStatus(fromStatus); err != nil {
		return err
	}
	return nil
}

func recordPollFailureForTasks(ctx context.Context, adaptor TaskPollingAdaptor, tasks []*model.Task, class string, statusCode int, detail string) error {
	var firstErr error
	for _, task := range tasks {
		if task == nil {
			continue
		}
		if err := recordPollFailure(ctx, adaptor, task, task.Status, class, statusCode, detail); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func failTaskFromPoll(ctx context.Context, adaptor TaskPollingAdaptor, task *model.Task, fromStatus model.TaskStatus, reason string) error {
	now := time.Now().Unix()
	task.Status = model.TaskStatusFailure
	task.Progress = taskcommon.ProgressComplete
	if task.FinishTime == 0 {
		task.FinishTime = now
	}
	task.FailReason = reason
	won, err := task.UpdateWithStatus(fromStatus)
	if err != nil {
		return err
	}
	if !won {
		return nil
	}
	finalizeTerminalTask(ctx, adaptor, task, relaycommon.FailTaskInfo(reason))
	return nil
}

func failTasksFromPoll(ctx context.Context, adaptor TaskPollingAdaptor, tasks []*model.Task, reason string) error {
	var firstErr error
	for _, task := range tasks {
		if task == nil {
			continue
		}
		if err := failTaskFromPoll(ctx, adaptor, task, task.Status, reason); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}
