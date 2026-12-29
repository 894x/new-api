package controller

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/relay"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

func init() {
	service.ResubmitMediaTask = resubmitMediaTask
}

func immediateTaskTerminal(result *relay.TaskSubmitResult) bool {
	return result.Immediate != nil && (result.Immediate.Status == model.TaskStatusSuccess || result.Immediate.Status == model.TaskStatusFailure)
}

func mediaRetrySnapshot(c *gin.Context, p *service.RetryParam, task *model.Task) *model.TaskMediaRetry {
	state := &model.TaskMediaRetry{
		Policy: *p.MediaRetry, Model: p.ModelName, InitialPlatform: task.Platform,
		ContentType: c.Request.Header.Get("Content-Type"), IdempotencyKey: c.Request.Header.Get("Idempotency-Key"),
		ResponseFormat: common.GetContextKeyString(c, constant.ContextKeyTaskResponseFormat),
		Filters:        service.GetChannelConstraints(c).Filters,
	}
	for _, value := range c.GetStringSlice("use_channel") {
		if id, err := strconv.Atoi(value); err == nil && p.HasAttempted(id) && !slices.Contains(state.Channels, id) {
			state.Channels = append(state.Channels, id)
		}
	}
	retainBody := p.RemainingRetries() > 0 && (state.Policy.OnFailure || task.PrivateData.PendingSubmission != nil)
	if policy := service.ParameterPolicy(c); policy != nil {
		if err := policy.FreezeMediaRetry(state, task.Group, p.AttemptIndex+1, retainBody); err != nil {
			return nil
		}
	}
	if !retainBody {
		return state
	}
	if state.PolicyVersion != 2 {
		body, err := common.GetBodyStorage(c)
		if err != nil {
			return nil
		}
		state.Body, err = body.Bytes()
		if err != nil {
			return nil
		}
	}
	if endpoint, ok := common.GetContextKeyType[jsplugin.PinnedEndpoint](c, jsplugin.ContextKeyPinnedEndpoint); ok {
		state.Protocol = endpoint.Protocol
	}
	if pin, ok := common.GetContextKeyType[jsplugin.PinnedPlugin](c, jsplugin.ContextKeyPinnedPlugin); ok && pin.Plugin != nil {
		state.Plugin = pin.Plugin.Meta.Key
	}
	if route, ok := common.GetContextKeyType[jsplugin.PinnedRoute](c, jsplugin.ContextKeyPinnedRoute); ok {
		state.NativeRoute = route.Route.Path
	}
	return state
}

// Replay uses the original V1 input or the frozen V2 group's normalized body.
// No channel key, client credential or vendor descriptor is reused.
func resubmitMediaTask(ctx context.Context, task *model.Task) (*model.Task, *relaycommon.TaskInfo, error) {
	state := task.PrivateData.MediaRetry
	execution := task.PrivateData.Execution
	if state == nil || execution == nil || execution.RequestPath == "" || task.Group == "" || task.Group == "auto" {
		return nil, nil, errors.New("missing media retry route")
	}
	user, err := model.GetUserCache(task.UserId)
	if err != nil || user == nil || user.Status != common.UserStatusEnabled {
		return nil, nil, errors.New("media retry owner unavailable")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, execution.RequestPath, bytes.NewReader(state.Body))
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("Content-Type", state.ContentType)
	if state.IdempotencyKey != "" {
		req.Header.Set("Idempotency-Key", state.IdempotencyKey)
	}
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = req
	defer service.ReleaseRequestMultiKey(c)
	defer common.CleanupBodyStorage(c)
	defer func() {
		if req.MultipartForm != nil {
			_ = req.MultipartForm.RemoveAll()
		}
	}()
	user.WriteContext(c)
	c.Set("id", task.UserId)
	c.Set("original_model", state.Model)
	c.Set(common.RequestIdKey, execution.RequestID)
	service.RecordChannelRejections(c, execution.ChannelRejections)
	c.Set("token_id", task.PrivateData.TokenId)
	common.SetContextKey(c, constant.ContextKeyTokenGroup, task.Group)
	common.SetContextKey(c, constant.ContextKeyUsingGroup, task.Group)
	common.SetContextKey(c, constant.ContextKeyTaskResponseFormat, state.ResponseFormat)
	common.SetContextKey(c, constant.ContextKeyChannelConstraints, &dto.ChannelConstraints{Filters: slices.Clone(state.Filters)})
	if task.PrivateData.TokenId > 0 {
		token, err := model.GetTokenById(task.PrivateData.TokenId)
		if err != nil || token == nil || token.UserId != task.UserId || token.BoundChannelId != 0 || token.Status != common.TokenStatusEnabled || (token.ExpiredTime != -1 && token.ExpiredTime < time.Now().Unix()) ||
			(token.ModelLimitsEnabled && !token.GetModelLimitsMap()[state.Model]) {
			return nil, nil, errors.New("media retry token unavailable")
		}
		group := token.Group
		if group == "" {
			group = user.Group
		}
		if group == "auto" {
			groups, err := token.GetAutoGroups()
			if err != nil || (len(groups) > 0 && !slices.Contains(groups, task.Group)) {
				return nil, nil, errors.New("media retry group unavailable")
			}
			if state.PolicyVersion == 2 {
				if groups != nil {
					common.SetContextKey(c, constant.ContextKeyTokenAutoGroups, groups)
				}
				if !slices.Contains(service.GetRequestAutoGroups(c, user.Group), task.Group) {
					return nil, nil, errors.New("media retry group unavailable")
				}
			}
		} else if group != task.Group {
			return nil, nil, errors.New("media retry group changed")
		}
		c.Set("token_name", token.Name)
	}
	policy, err := service.RestoreMediaRetryPolicy(c, task)
	if err != nil {
		return nil, nil, err
	}
	p := &service.RetryParam{Ctx: c, TokenGroup: task.Group, ModelName: state.Model, RequestPath: execution.RequestPath, RequestBody: state.Body, AttemptIndex: state.Attempts()}
	if policy != nil {
		defer policy.Close(c)
		p.RequestBody, _ = common.GetContextKeyType[[]byte](c, constant.ContextKeySelectionRequestBody)
		p.RequestBodySize = &policy.OriginalSize
	}
	if state.Policy.Kind == "video" {
		if err := service.PrepareVideoRouting(c, state.Model, p.RequestBody); err != nil {
			return nil, nil, err
		}
	}
	p.SetMediaRetry(&state.Policy)
	for _, id := range state.Channels {
		p.MarkAttempted(id)
		service.AppendUsedChannel(c, id)
	}
	switch {
	case state.Protocol != "":
		middleware.PinTaskPluginReplay(c, p)
		pin, ok := common.GetContextKeyType[jsplugin.PinnedEndpoint](c, jsplugin.ContextKeyPinnedEndpoint)
		if c.IsAborted() || !ok || pin.Protocol != state.Protocol {
			return nil, nil, errors.New("media protocol unavailable")
		}
		middleware.PrepareTaskPluginEndpoint()(c)
	case state.NativeRoute != "":
		generation := jsplugin.DefaultRegistry.Generation()
		binding, ok := generation.LookupDeclaredRoute(http.MethodPost, state.NativeRoute)
		if !ok || binding.Plugin.Meta.Key != state.Plugin {
			return nil, nil, errors.New("media route unavailable")
		}
		c.Set(jsplugin.ContextKeyPinnedRoute, jsplugin.PinnedRoute{Generation: generation, Plugin: binding.Plugin, Route: binding.Route})
		middleware.PrepareTaskPluginRoute()(c)
	case state.Plugin != "":
		c.Params = gin.Params{{Key: "key", Value: state.Plugin}}
		middleware.PrepareTaskPluginSubmit()(c)
	}
	if c.IsAborted() || (c.GetString("resolved_task_model") != "" && c.GetString("resolved_task_model") != state.Model) {
		return nil, nil, errors.New("media retry input rejected")
	}
	if _, pinned, err := service.GetChannelConstraints(c).ResolvedPin(); err != nil || pinned {
		return nil, nil, errors.New("cannot replay a pinned task")
	}
	info, err := relaycommon.GenRelayInfo(c, types.RelayFormatTask, nil, nil)
	if err != nil {
		return nil, nil, err
	}
	info.PublicTaskID = task.TaskID
	info.Action = task.Action
	info.ChannelMeta = &relaycommon.ChannelMeta{}
	quota := task.Quota
	if bc := task.PrivateData.BillingContext; bc.DiscountSettlementID != "" {
		quota = bc.OriginalQuota
	}
	info.FundedTaskQuota = &quota
	info.TieredBillingSnapshot = task.PrivateData.BillingContext.TieredSnapshot
	if service.HasVideoRouting(c) {
		if _, err := service.ConfigureChannelModelCapacity(p, info); err != nil {
			return nil, nil, err
		}
	}
	defer service.ReleaseUndispatchedCapacity(c, info, true)
	for ; p.WithinRetryLimit() && ctx.Err() == nil; p.IncreaseRetry() {
		channel, apiErr := getChannel(c, info, p)
		if apiErr != nil {
			// Exhaustion already has a generation failure for each attempt.
			// Only a new validation rejection warrants another usage entry.
			if apiErr.StatusCode >= http.StatusBadRequest && apiErr.StatusCode < http.StatusInternalServerError {
				service.ResetUpstreamResponseMetadata(c)
				service.RecordTaskValidationError(c, 0, apiErr, nil, "select_channel")
			}
			return nil, nil, apiErr
		}
		if channel == nil {
			return nil, nil, nil
		}
		if policy != nil {
			if err := middleware.PrepareParameterPolicyTaskAttempt(c, p, task.Group, channel); err != nil {
				return nil, nil, err
			}
			if action := c.GetString("task_action"); action != "" {
				info.Action = action
			}
		}
		info.RetryIndex = p.AttemptIndex
		service.ResetUpstreamResponseMetadata(c)
		service.AppendUsedChannel(c, channel.Id)
		storage, err := common.GetBodyStorage(c)
		if err != nil {
			return nil, nil, err
		}
		c.Request.Body = io.NopCloser(storage)
		video, err := p.BeginVideoSubmission(channel.Id)
		if err != nil {
			return nil, nil, err
		}
		result, failure := relay.RelayTaskSubmit(c, info)
		if failure != nil {
			service.ReleaseUndispatchedCapacity(c, info, false)
			if failure.LocalError && errors.Is(failure.Error, model.ErrMultiKeyUnavailable) && p.RejectMultiKey(channel.Id) {
				service.FinishVideoSubmission(video, false)
				continue
			}
			if info.UsesParameterPolicyV2() && info.ParameterPolicyFailure && !info.UpstreamRequestStarted {
				service.FinishVideoSubmission(video, false)
				if trail := c.GetStringSlice("use_channel"); len(trail) > 0 {
					c.Set("use_channel", trail[:len(trail)-1])
				}
				if !p.ExcludeLocalParameterFailure(info) {
					return nil, nil, nil
				}
				continue
			}
			var denied *service.ChannelModelCapacityError
			if errors.As(failure.Error, &denied) && p.RetryAfterCapacityDenial() {
				service.FinishVideoSubmission(video, false)
				continue
			}
		}
		p.MarkAttempted(channel.Id)
		state.Channels = append(state.Channels, channel.Id)
		if policy != nil {
			state.AttemptCount = p.AttemptIndex + 1
		}
		generationFailed := failure == nil && result.Immediate != nil && result.Immediate.Status == model.TaskStatusFailure
		if generationFailed {
			failure = service.TaskErrorWrapper(errors.New(result.Immediate.Reason), "generation_failed", http.StatusBadGateway, common.UpstreamAddresses(c)...)
		}
		if failure != nil {
			service.FinishVideoSubmission(video, !failure.LocalError)
			info.LastError = taskSubmissionAPIError(failure)
			decision := decideTaskRetry(c, failure, p.RemainingRetries())
			if generationFailed {
				decision.Action = "stop"
			}
			if generationFailed && state.Policy.OnFailure && p.RemainingRetries() > 0 {
				decision = service.PolicyDecision{Action: "retry", Source: "media", Reason: "task_failed"}
			}
			service.RecordPolicyFailure(c, channel.Id, info.LastError, decision)
			if failure.LocalError {
				service.RecordTaskValidationError(c, channel.Id, info.LastError, info, "media_retry")
			} else {
				service.RecordRelayErrorLog(c, channel.Id, info.LastError, info, "media_retry")
			}
			if decision.Action != "retry" {
				return nil, nil, nil
			}
			continue
		}
		next := model.InitTask(result.Platform, info)
		next.ID, next.CreatedAt, next.SubmitTime = task.ID, task.CreatedAt, task.SubmitTime
		next.Quota, next.BillingReady = task.Quota, task.BillingReady
		next.Action, next.Data = info.Action, result.TaskData
		next.Properties.RequestParameters = task.Properties.RequestParameters
		private := &next.PrivateData
		private.BillingContext = task.PrivateData.BillingContext
		private.BillingSource, private.SubscriptionId = task.PrivateData.BillingSource, task.PrivateData.SubscriptionId
		private.TokenId, private.NodeName = task.PrivateData.TokenId, task.PrivateData.NodeName
		private.AssetReferences, private.ResponsesBackground = task.PrivateData.AssetReferences, task.PrivateData.ResponsesBackground
		private.Execution = service.TaskExecutionSnapshotFromContext(c)
		private.VideoRouting, private.GrossProfit = video, result.CostSnapshot
		private.UpstreamTaskID, private.PluginState = result.UpstreamTaskID, result.PluginState
		private.PendingSubmission = result.PendingSubmission
		if result.PendingSubmission != nil {
			private.Key = info.ApiKey
		}
		if state.Attempts() > state.Policy.MaxRetries || (!state.Policy.OnFailure && result.PendingSubmission == nil) {
			state.Body = nil
		}
		private.MediaRetry = state
		if immediate := result.Immediate; immediate != nil {
			private.Usage, next.Usage = immediate.Usage, immediate.Usage
			next.Status, next.Progress = model.TaskStatus(immediate.Status), immediate.Progress
			if next.Status == model.TaskStatusSuccess {
				next.FinishTime = time.Now().Unix()
				private.ResultURL = immediate.Url
			}
		}
		next.BindMultiKeyLease(c)
		next.FreezeTaskGrossProfit(result.Immediate)
		next.PromoteMultiKeyLease(c)
		return next, result.Immediate, nil
	}
	return nil, nil, ctx.Err()
}
