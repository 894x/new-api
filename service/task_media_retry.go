package service

import (
	"context"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
)

// Registered by the task controller so polling can use the same channel
// admission, protocol decoders and submit transport as the first request.
var ResubmitMediaTask func(context.Context, *model.Task) (*model.Task, *relaycommon.TaskInfo, error)

func recordMediaAttempt(task *model.Task) {
	state := task.PrivateData.MediaRetry
	if state == nil || model.LOG_DB == nil {
		return
	}
	other := taskBillingOther(task)
	other.SetPublic("task_id", task.TaskID)
	other.SetAdmin("attempt", len(state.Channels))
	other.SetAdmin("use_channel", state.Channels)
	other.SetAdmin("upstream_retry_count", len(state.Channels)-1)
	params := model.RecordTaskBillingLogParams{
		UserId: task.UserId, ChannelId: task.ChannelId, ModelName: state.Model,
		TokenId: task.PrivateData.TokenId, Group: task.Group, Other: other, NodeName: task.PrivateData.NodeName,
	}
	if execution := task.PrivateData.Execution; execution != nil {
		params.RequestID = execution.RequestID
		other.SetPublic("request_path", execution.RequestPath)
	}
	if task.Status == model.TaskStatusSuccess {
		params.LogType = model.LogTypeConsume
		params.Quota = task.Quota
		params.Content = []*common.Message{common.NewMessage("Action {{action}}", map[string]any{"action": task.Action})}
	} else {
		params.LogType = model.LogTypeError
		params.Failure = common.MaskSensitiveInfo(task.FailReason)
		if params.Failure == "" {
			params.Failure = "Generation failed"
		}
		other.SetAdmin("failure_stage", "generation")
	}
	model.RecordTaskBillingLog(params)
}

// Only an explicit generation failure is eligible. Poll transport failures,
// unknown submission outcomes and timeouts never duplicate upstream work.
func retryFailedGeneration(ctx context.Context, task *model.Task, from model.TaskStatus, submitStatus int) (bool, error) {
	state := task.PrivateData.MediaRetry
	bc := task.PrivateData.BillingContext
	if task.Status != model.TaskStatusFailure || state == nil || len(state.Body) == 0 ||
		len(state.Channels) > state.Policy.MaxRetries || ResubmitMediaTask == nil || bc == nil || bc.ChargeState != model.TaskChargeStateCharged || bc.RefundState != "" {
		return false, nil
	}
	if submitStatus == 0 {
		if !state.Policy.OnFailure {
			return false, nil
		}
	} else if MediaRetryDecision(&state.Policy, submitStatus, state.Policy.MaxRetries+1-len(state.Channels)).Action != "retry" {
		return false, nil
	}
	won, err := task.ClaimMediaRetry(from)
	if err != nil || !won {
		// A synchronous image waiter must observe the winning row as well.
		if current, ok, loadErr := model.GetByTaskId(task.UserId, task.TaskID); loadErr == nil && ok {
			*task = *current
		}
		return true, err
	}
	task.RecordVideoRouting(time.Now().UnixMilli())
	recordMediaAttempt(task)
	replayCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), model.TaskSubmissionTimeout)
	defer cancel()
	next, immediate, submitErr := ResubmitMediaTask(replayCtx, task)
	if submitErr != nil {
		logger.LogWarn(ctx, common.LogText("media task %s retry failed: %s", task.TaskID, common.MaskSensitiveInfo(submitErr.Error())))
	}
	if next == nil {
		won, err = task.UpdateFromAttempt(model.TaskStatusRetrying, task.ChannelId)
		if won && err == nil && taskNeedsBillingRefund(task) {
			RefundTaskQuota(ctx, task, task.FailReason)
		}
		return true, err
	}
	won, err = next.UpdateFromAttempt(model.TaskStatusRetrying, task.ChannelId)
	if !won || err != nil {
		return true, err
	}
	*task = *next
	if immediate != nil && task.Status == model.TaskStatusSuccess {
		finalizeTerminalTask(ctx, GetTaskAdaptorFunc(task.Platform), task, immediate)
	}
	return true, nil
}
