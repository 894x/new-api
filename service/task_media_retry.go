package service

import (
	"context"
	"errors"
	"mime"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	hostreasoning "github.com/QuantumNous/new-api/setting/reasoning"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

// Registered by the task controller so polling can use the same channel
// admission, protocol decoders and submit transport as the first request.
var ResubmitMediaTask func(context.Context, *model.Task) (*model.Task, *relaycommon.TaskInfo, error)

// Freeze only the normalized public request, never a vendor descriptor or
// an attempt's current request (it may already contain custody rewrites).
func (p *ParameterPolicyRequest) FreezeMediaRetry(state *model.TaskMediaRetry, group string, attempts int, retainBody bool) error {
	s := p.selected
	if s == nil || s.Group != group || state.Model != p.PublicModel || p.Release.Revision == "" {
		return ErrParameterPolicyConfiguration
	}
	state.PolicyVersion, state.PolicyRevision = 2, p.Release.Revision
	state.RoutingGroup, state.OriginalSize, state.BodyStage = group, p.OriginalSize, "normalized"
	state.ContentType, state.AttemptCount = s.contentType, attempts
	if retainBody {
		var err error
		state.Body, err = s.body.Bytes()
		return err
	}
	return nil
}

// RestoreMediaRetryPolicy only restores the funded group. The scheduler has
// no original client payload and may never reinterpret the saved normalized
// bytes as new input, even after publication or rollback of another revision.
func RestoreMediaRetryPolicy(c *gin.Context, task *model.Task) (*ParameterPolicyRequest, error) {
	state := task.PrivateData.MediaRetry
	if state == nil {
		return nil, errors.New("missing media retry snapshot")
	}
	if state.PolicyVersion == 0 || state.PolicyVersion == 1 {
		if state.BodyStage != "" || state.PolicyRevision != "" || state.RoutingGroup != "" {
			return nil, ErrParameterPolicyConfiguration
		}
		return nil, nil
	}
	group := task.Group
	if state.PolicyVersion != 2 || state.BodyStage != "normalized" || state.PolicyRevision == "" ||
		state.OriginalSize <= 0 || len(state.Body) == 0 || state.RoutingGroup != group || state.Model != task.Properties.OriginModelName ||
		task.UserId <= 0 || task.UserId != common.GetContextKeyInt(c, constant.ContextKeyUserId) ||
		!IsUserSelectableGroup(common.GetContextKeyString(c, constant.ContextKeyUserGroup), group) ||
		!model.IsGroupModelAllowed(group, state.Model) {
		return nil, ErrParameterPolicyConfiguration
	}
	release, err := model.GetParameterPolicyRevision(state.PolicyRevision)
	if err != nil || release.UserID != 0 && release.UserID != task.UserId ||
		release.Model.Model != state.Model && release.Model.Model != hostreasoning.BaseModelName(state.Model) {
		return nil, ErrParameterPolicyConfiguration
	}
	common.SetContextKey(c, constant.ContextKeySelectionBodySize, state.OriginalSize)
	storage, err := common.GetBodyStorage(c)
	if err != nil {
		return nil, err
	}
	contentType, _, err := mime.ParseMediaType(state.ContentType)
	if err != nil {
		return nil, err
	}
	fields := state.Body
	switch contentType {
	case gin.MIMEMultipartPOSTForm, gin.MIMEPOSTForm:
		fields, err = FormPolicyFields(storage, state.ContentType)
		if err != nil {
			return nil, err
		}
	case gin.MIMEJSON:
		switch state.ResponseFormat {
		case constant.TaskResponseFormatAliVideo, constant.TaskResponseFormatDoubaoVideo, constant.TaskResponseFormatMiniMaxVideoV2:
			// The compatibility envelope is the decoder's input. Selection
			// observes the native vendor payload retained inside it.
			native := gjson.GetBytes(state.Body, "metadata")
			if !native.IsObject() {
				return nil, ErrParameterPolicyConfiguration
			}
			fields = []byte(native.Raw)
		}
	default:
		return nil, ErrParameterPolicyConfiguration
	}
	p, err := StartParameterPolicy(c, release, state.Model, fields, nil)
	if err != nil {
		return nil, err
	}
	p.frozenGroup = group
	policy := release.PublicPolicy(task.UserId, group, state.Model)
	p.groups[group] = &GroupRequestSnapshot{
		Group: group, body: storage, contentType: state.ContentType, SelectionBody: fields,
		rewritesBody: relaycommon.HasBodyOverrideV2(policy.ParamOverride),
	}
	return p, nil
}

func recordMediaAttempt(task *model.Task) {
	state := task.PrivateData.MediaRetry
	if state == nil || model.LOG_DB == nil {
		return
	}
	other := taskBillingOther(task)
	other.SetPublic("task_id", task.TaskID)
	other.SetAdmin("attempt", state.Attempts())
	other.SetAdmin("use_channel", state.Channels)
	other.SetAdmin("upstream_retry_count", max(0, state.Attempts()-1))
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
		state.Attempts() > state.Policy.MaxRetries || ResubmitMediaTask == nil || bc == nil || bc.ChargeState != model.TaskChargeStateCharged || bc.RefundState != "" {
		return false, nil
	}
	if submitStatus == 0 {
		if !state.Policy.OnFailure {
			return false, nil
		}
	} else if MediaRetryDecision(&state.Policy, submitStatus, state.Policy.MaxRetries+1-state.Attempts()).Action != "retry" {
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
	task.FinishMultiKeyLease()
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
		if id := next.PrivateData.MultiKeyLeaseID; id != "" {
			// A lost CAS is safe to release only before provider submission.
			if next.Status == model.TaskStatusSuccess {
				next.FinishMultiKeyLease()
			} else if next.PrivateData.PendingSubmission != nil {
				err = errors.Join(err, model.ReleaseMultiKeyLease(&model.MultiKeyLease{ID: id}))
			} else {
				logger.LogError(ctx, common.LogText("unpersisted replacement task %s requires multi-key reconciliation for lease %s", next.TaskID, id))
			}
		}
		return true, err
	}
	*task = *next
	if immediate != nil && task.Status == model.TaskStatusSuccess {
		finalizeTerminalTask(ctx, GetTaskAdaptorFunc(task.Platform), task, immediate)
	}
	return true, nil
}
