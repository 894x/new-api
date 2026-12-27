package jsplugin

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"reflect"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	kitdto "github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/relayparam"
	"github.com/QuantumNous/new-api/service"
	hostreasoning "github.com/QuantumNous/new-api/setting/reasoning"
	"github.com/gin-gonic/gin"
)

func prepareDeferredPolicyV2(data []byte, info *relaycommon.RelayInfo) ([]byte, error) {
	ops, _, err := relaycommon.SplitDeferredMediaOverridesV2(info.ParamOverride, info.ParameterPolicyModelName(), info.ParameterMediaSupportOnly)
	if err != nil {
		return nil, info.ChannelParameterPolicyFailure("channel_override", err)
	}
	original := info.ChannelMeta
	attempt := *original
	attempt.ParamOverride = ops
	// The final media representation only exists in the leased background
	// worker. All scalar and presence checks still precede quota reservation.
	rules := attempt.ChannelOtherSettings.ParameterCapabilities.Resolve(info.ParameterPolicyModelName())
	for path, rule := range rules {
		if rule.Media != nil {
			rule.Media = nil
			rules[path] = rule
		}
	}
	attempt.ChannelOtherSettings.ParameterCapabilities = &kitdto.ParameterCapabilityConfig{Defaults: rules}
	info.ChannelMeta = &attempt
	result, err := relaycommon.ApplyRequestPoliciesWithRelayInfo(data, info)
	info.ChannelMeta = original
	info.ParameterPolicyFailure, info.ParameterPolicyStage = attempt.ParameterPolicyFailure, attempt.ParameterPolicyStage
	info.ParameterPolicyGuard = attempt.ParameterPolicyGuard
	return result, err
}

func (a *TaskAdaptor) PrepareTaskSubmission(c *gin.Context, info *relaycommon.RelayInfo) (*model.TaskPendingSubmission, error) {
	if a.plugin.Meta.Key != "seedance-sls" {
		return nil, nil
	}
	descriptor, err := a.buildSubmit(c, info)
	if err != nil {
		return nil, err
	}
	payload, err := inlineJSONFilePlaceholders(c, descriptor.Body)
	if err != nil {
		return nil, err
	}
	body, err := common.Marshal(payload)
	if err != nil {
		return nil, err
	}
	maxMB := constant.MaxRequestBodyMB
	if maxMB <= 0 {
		maxMB = 128
	}
	if int64(len(body)) > int64(maxMB)<<20 {
		return nil, common.ErrRequestBodyTooLarge
	}
	pending := &model.TaskPendingSubmission{Body: body, BaseURL: info.ChannelBaseUrl, Proxy: info.ChannelSetting.Proxy}
	convertMedia := info.ChannelOtherSettings.SeedanceBase64VideoToURL == nil || *info.ChannelOtherSettings.SeedanceBase64VideoToURL
	pending.ConvertBase64Media = &convertMedia
	if info.UsesParameterPolicyV2() {
		policy := service.ParameterPolicy(c)
		if policy == nil || policy.Release.Revision == "" || policy.UserID != info.UserId {
			return nil, service.ErrParameterPolicyConfiguration
		}
		channel, ok := policy.Release.Channels[info.ChannelId]
		supportOnly := policy.Release.SupportOnlyMedia()
		_, planned, err := relaycommon.SplitDeferredMediaOverridesV2(channel.ParamOverride, info.ParameterPolicyModelName(), supportOnly)
		if !ok || err != nil {
			return nil, service.ErrParameterPolicyConfiguration
		}
		_, effective, err := relaycommon.SplitDeferredMediaOverridesV2(info.ParamOverride, info.ParameterPolicyModelName(), supportOnly)
		if err != nil || !reflect.DeepEqual(planned, effective) {
			return nil, service.ErrParameterPolicyConfiguration
		}
		pending.PolicyVersion, pending.PolicyRevision, pending.BodyStage = 2, policy.Release.Revision, "channel_prepared"
	} else if info.ChannelOtherSettings.ParameterCapabilities != nil {
		pending.MediaPolicy, err = common.Marshal(info.ChannelOtherSettings.ParameterCapabilities)
		if err != nil {
			return nil, err
		}
	}
	return pending, nil
}

// SubmitPendingTask consumes only persisted data and the runner's bounded
// context. The caller's HTTP request and Gin context are never retained.
func (a *TaskAdaptor) SubmitPendingTask(ctx context.Context, task *model.Task) (*service.PendingTaskSubmitResult, error) {
	if a.plugin.Meta.Key != "seedance-sls" {
		return nil, fmt.Errorf("pending submission requires the Seedance SLS plugin")
	}
	pending := task.PrivateData.PendingSubmission
	if pending == nil || pending.Stage == model.TaskSubmissionUpstream {
		return nil, errors.New("invalid pending submission stage")
	}
	leaseID := pending.LeaseID
	var payload map[string]any
	if err := common.Unmarshal(pending.Body, &payload); err != nil {
		return nil, err
	}
	info := &relaycommon.RelayInfo{UserId: task.UserId, OriginModelName: task.Properties.OriginModelName,
		TaskRelayInfo: &relaycommon.TaskRelayInfo{PublicTaskID: task.TaskID, Action: task.Action},
		ChannelMeta: &relaycommon.ChannelMeta{ChannelId: task.ChannelId, ChannelType: a.info.ChannelType,
			UpstreamModelName: task.Properties.UpstreamModelName,
			HeadersOverride:   a.info.HeadersOverride,
			ChannelBaseUrl:    pending.BaseURL, ApiKey: task.PrivateData.Key,
			ChannelSetting: a.info.ChannelSetting, ChannelOtherSettings: a.info.ChannelOtherSettings}}
	info.ChannelSetting.Proxy = pending.Proxy
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, pending.BaseURL, nil)
	if err != nil {
		return nil, err
	}
	request.Body = http.NoBody
	c := &gin.Context{Request: request}
	if task.PrivateData.Execution != nil {
		c.Set(common.RequestIdKey, task.PrivateData.Execution.RequestID)
	}
	if err := service.RejectAssetReferences(payload); err != nil {
		return nil, err
	}
	switch pending.PolicyVersion {
	case 2:
		if pending.BodyStage != "channel_prepared" || len(pending.MediaPolicy) != 0 {
			return nil, service.ErrParameterPolicyConfiguration
		}
		release, err := model.GetParameterPolicyRevision(pending.PolicyRevision)
		if err != nil || release.UserID != 0 && release.UserID != task.UserId ||
			release.Model.Model != info.OriginModelName && release.Model.Model != hostreasoning.BaseModelName(info.OriginModelName) {
			return nil, service.ErrParameterPolicyConfiguration
		}
		channel, ok := release.Channels[task.ChannelId]
		if !ok || hostreasoning.BaseModelName(channel.UpstreamModel) != hostreasoning.BaseModelName(info.UpstreamModelName) {
			return nil, service.ErrParameterPolicyConfiguration
		}
		info.ChannelOtherSettings.PolicyVersion = 2
		info.ParameterMediaSupportOnly = release.SupportOnlyMedia()
		info.ChannelOtherSettings.ParameterCapabilities = channel.ParameterCapabilities
		info.ParameterPolicyUpstream = hostreasoning.BaseModelName(channel.UpstreamModel)
		info.UsingGroup = task.Group
		if task.PrivateData.BillingContext != nil {
			info.TieredBillingSnapshot = task.PrivateData.BillingContext.TieredSnapshot
		}
		_, media, err := relaycommon.SplitDeferredMediaOverridesV2(channel.ParamOverride, info.ParameterPolicyModelName(), info.ParameterMediaSupportOnly)
		if err != nil {
			return nil, service.ErrParameterPolicyConfiguration
		}
		// Keep the archived, model-scoped delivery available to the final
		// wire check after SLS has normalized its media. Never replay the
		// scalar operations already applied before the receipt was created.
		info.ParamOverride = media
		transform := service.NewParameterMediaTransformer(c, info)
		if len(media) > 0 {
			data, err := relaycommon.ApplyParamOverrideV2(pending.Body, media, info, true, transform)
			if err != nil {
				return nil, service.ErrParameterPolicyConfiguration
			}
			payload = nil
			if err := common.Unmarshal(data, &payload); err != nil {
				return nil, err
			}
		}
	case 0, 1:
		if pending.PolicyRevision != "" || pending.BodyStage != "" {
			return nil, service.ErrParameterPolicyConfiguration
		}
	default:
		return nil, service.ErrParameterPolicyConfiguration
	}
	if len(pending.MediaPolicy) > 0 {
		var policy kitdto.ParameterCapabilityConfig
		if err := common.Unmarshal(pending.MediaPolicy, &policy); err != nil {
			return nil, err
		}
		data, err := common.Marshal(payload)
		if err != nil {
			return nil, err
		}
		transform := service.NewParameterMediaTransformer(c, info)
		data, _, err = relayparam.ApplyMediaDelivery(data, &policy, info.UpstreamModelName, info.MediaProcessor)
		if err != nil {
			return nil, err
		}
		data, _, err = relayparam.ApplyMediaTransforms(data, &policy, info.UpstreamModelName, transform)
		if err != nil {
			return nil, err
		}
		if err := common.Unmarshal(data, &payload); err != nil {
			return nil, err
		}
	}
	convertMedia := pending.ConvertBase64Media == nil || *pending.ConvertBase64Media
	payload, err = service.ConvertSeedanceBase64Media(ctx, payload, convertMedia)
	if err != nil {
		return nil, err
	}
	ctx, err = service.ValidateSeedanceMedia(ctx, task.UserId, task.Properties.UpstreamModelName, payload)
	if err != nil {
		return nil, err
	}
	c.Request = c.Request.WithContext(ctx)
	c.Set("task_request", map[string]any{"payload": payload})
	a.submit = nil
	a.requestPrepared = false
	a.modelMappingResolved = true
	descriptor, err := a.buildSubmit(c, info)
	if err != nil {
		return nil, err
	}
	descriptor.Body = payload
	a.requestPrepared = true
	body, err := common.Marshal(payload)
	if err != nil {
		return nil, err
	}
	if pending.PolicyVersion == 2 {
		if err := info.CheckChannelPolicyResultV2(pending.Body, body); err != nil {
			return nil, err
		}
	}
	// This barrier precedes the billable POST. A crash or ambiguous transport
	// outcome after it must never trigger an automatic duplicate submission.
	pending.Stage = model.TaskSubmissionUpstream
	task.Status = model.TaskStatusSubmitted
	won, err := model.UpdateClaimedTaskSubmission(ctx, task, leaseID)
	if err != nil {
		return nil, err
	}
	if !won {
		return nil, fmt.Errorf("pending task submission lost its lease")
	}
	resp, err := a.DoRequest(c, info, bytes.NewReader(body))
	if err != nil {
		return nil, &service.PendingTaskSubmitError{Err: err, Unknown: true}
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		failure := a.ParseSubmitError(c, resp, info)
		return nil, &service.PendingTaskSubmitError{Err: errors.New(failure.Message), StatusCode: resp.StatusCode}
	}
	parsed, taskErr := a.ParseResponse(c, resp, info)
	if taskErr != nil {
		return nil, &service.PendingTaskSubmitError{Err: fmt.Errorf("%s", taskErr.Message), Unknown: true}
	}
	if parsed.Immediate != nil {
		return nil, &service.PendingTaskSubmitError{Err: fmt.Errorf("SLS returned an unexpected immediate result"), Unknown: true}
	}
	return &service.PendingTaskSubmitResult{UpstreamTaskID: parsed.UpstreamTaskID, TaskData: parsed.TaskData, PluginState: parsed.PluginState}, nil
}
