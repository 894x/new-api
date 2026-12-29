package controller

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	taskdto "github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/dynamicrouting"
	pluginruntime "github.com/QuantumNous/new-api/pkg/jsplugin"
	perfmetrics "github.com/QuantumNous/new-api/pkg/perf_metrics"
	"github.com/QuantumNous/new-api/relay"
	"github.com/QuantumNous/new-api/relay/channel/task/taskcommon"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

// Adaptors can replace Content-Type when rebuilding multipart uploads. The
// next channel replays the cached client body, so it needs the client boundary.
func restoreRequestContentType(header http.Header, original []string) {
	if slices.Equal(header.Values("Content-Type"), original) {
		return
	}
	if original == nil {
		header.Del("Content-Type")
		return
	}
	header["Content-Type"] = original
}

func relayHandler(c *gin.Context, info *relaycommon.RelayInfo) *types.NewAPIError {
	var err *types.NewAPIError
	switch info.RelayMode {
	case relayconstant.RelayModeImagesGenerations, relayconstant.RelayModeImagesEdits:
		err = relay.ImageHelper(c, info)
	case relayconstant.RelayModeAudioSpeech:
		fallthrough
	case relayconstant.RelayModeAudioTranslation:
		fallthrough
	case relayconstant.RelayModeAudioTranscription:
		err = relay.AudioHelper(c, info)
	case relayconstant.RelayModeRerank:
		err = relay.RerankHelper(c, info)
	case relayconstant.RelayModeEmbeddings:
		err = relay.EmbeddingHelper(c, info)
	case relayconstant.RelayModeResponses, relayconstant.RelayModeResponsesCompact:
		err = relay.ResponsesHelper(c, info)
	case relayconstant.RelayModeAlphaSearch:
		err = relay.AlphaSearchHelper(c, info)
	case relayconstant.RelayModeToolsSearch, relayconstant.RelayModeToolsFetch:
		err = relay.DeepSeekToolsHelper(c, info)
	default:
		err = relay.TextHelper(c, info)
	}
	return err
}

func taskRequestParametersFromRequest(request any) *model.TaskRequestParameters {
	// Plugin decoders return JSON objects, while legacy routes still use the
	// typed request during migration. Persist only the existing safe display
	// fields; never retain provider credentials or reference URLs here.
	encoded, err := common.Marshal(request)
	if err != nil {
		return nil
	}
	var body map[string]any
	if err := common.Unmarshal(encoded, &body); err != nil {
		return nil
	}
	metadata, _ := body["metadata"].(map[string]any)
	if text, ok := body["metadata"].(string); ok {
		_ = common.UnmarshalJsonStr(text, &metadata)
	}
	nested, _ := body["parameters"].(map[string]any)
	metadataNested, _ := metadata["parameters"].(map[string]any)
	payload, _ := body["payload"].(map[string]any)
	parameters := &model.TaskRequestParameters{}
	for _, values := range []map[string]any{body, metadata, nested, metadataNested, payload} {
		if parameters.Resolution == "" {
			parameters.Resolution, _ = values["size"].(string)
			if parameters.Resolution == "" {
				parameters.Resolution, _ = values["resolution"].(string)
			}
		}
		if parameters.Ratio == "" {
			parameters.Ratio, _ = values["ratio"].(string)
		}
		if parameters.Duration == 0 {
			for _, key := range []string{"duration", "seconds", "duration_seconds", "billing_duration_seconds"} {
				duration, err := strconv.Atoi(fmt.Sprint(values[key]))
				if err == nil && duration >= -1 && duration <= relaycommon.MaxTaskDurationSeconds && duration != 0 {
					parameters.Duration = duration
					break
				}
			}
		}
	}
	if parameters.Resolution == "" && parameters.Duration == 0 && parameters.Ratio == "" {
		return nil
	}
	return parameters
}

func geminiRelayHandler(c *gin.Context, info *relaycommon.RelayInfo) *types.NewAPIError {
	var err *types.NewAPIError
	if strings.Contains(c.Request.URL.Path, "embed") {
		err = relay.GeminiEmbeddingHandler(c, info)
	} else {
		err = relay.GeminiHelper(c, info)
	}
	return err
}

func Relay(c *gin.Context, relayFormat types.RelayFormat) {
	defer service.ReleaseRequestMultiKey(c)
	//group := common.GetContextKeyString(c, constant.ContextKeyUsingGroup)
	//originalModel := common.GetContextKeyString(c, constant.ContextKeyOriginalModel)

	var (
		newAPIError *types.NewAPIError
		ws          *websocket.Conn
		relayInfo   *relaycommon.RelayInfo
	)
	failureStage := "request_validation"

	if relayFormat == types.RelayFormatOpenAIRealtime {
		var err error
		ws, err = upgrader.Upgrade(c.Writer, c.Request, nil)
		if err != nil {
			newAPIError := types.NewError(err, types.ErrorCodeGetChannelFailed, types.ErrOptionWithSkipRetry())
			helper.WssError(c, ws, service.OpenAIErrorForClient(c, newAPIError))
			return
		}
		defer ws.Close()
	}

	defer func() {
		if newAPIError != nil {
			service.RecordRequestPolicyTermination(c, newAPIError)
			channelID := common.GetContextKeyInt(c, constant.ContextKeyChannelId)
			if relayInfo != nil && relayInfo.ChannelMeta != nil {
				channelID = relayInfo.ChannelId
			}
			if c.GetInt("id") > 0 {
				service.RecordRelayErrorLog(c, channelID, newAPIError, relayInfo, failureStage)
			}
			if newAPIError.GetErrorCode() == types.ErrorCodeClientGone {
				return
			}
			logger.LogError(c, common.LogText("relay error: %s", common.LocalLogPreview(newAPIError.MaskSensitiveError(common.UpstreamAddresses(c)...))))
			if service.OnlyStreamKeepAlive(c) {
				writeRelayStreamError(c, relayFormat, newAPIError)
				return
			}
			if types.IsResponseCommittedError(newAPIError) || c.Writer.Written() {
				_ = helper.WriteChatEarlyChunkError(c, newAPIError)
				return
			}
			if relayFormat != types.RelayFormatOpenAIRealtime {
				c.Header("Content-Type", "application/json; charset=utf-8")
			}
			switch relayFormat {
			case types.RelayFormatOpenAIRealtime:
				helper.WssError(c, ws, service.OpenAIErrorForClient(c, newAPIError))
			case types.RelayFormatClaude:
				c.JSON(newAPIError.StatusCode, gin.H{
					"type":  "error",
					"error": service.ClaudeErrorForClient(c, newAPIError),
				})
			default:
				c.JSON(newAPIError.StatusCode, gin.H{
					"error": service.OpenAIErrorForClient(c, newAPIError),
				})
			}
		}
	}()

	request, err := helper.GetAndValidateRequest(c, relayFormat)
	if err != nil {
		// Map "request body too large" to 413 so clients can handle it correctly
		if common.IsRequestBodyTooLargeError(err) || errors.Is(err, common.ErrRequestBodyTooLarge) {
			newAPIError = types.NewErrorWithStatusCode(err, types.ErrorCodeReadRequestBodyFailed, http.StatusRequestEntityTooLarge, types.ErrOptionWithSkipRetry())
		} else {
			newAPIError = types.NewError(err, types.ErrorCodeInvalidRequest,
				types.ErrOptionWithStatusCode(http.StatusBadRequest), types.ErrOptionWithSkipRetry())
		}
		return
	}

	failureStage = "relay_info"
	relayInfo, err = relaycommon.GenRelayInfo(c, relayFormat, request, ws)
	if err != nil {
		newAPIError = types.NewError(err, types.ErrorCodeGenRelayInfoFailed)
		return
	}

	defer func() {
		recovered := recover()
		resultErr := newAPIError
		if recovered != nil {
			resultErr = types.NewError(fmt.Errorf("relay panic: %v", recovered), types.ErrorCodeBadResponse)
		}
		if relayFormat != types.RelayFormatOpenAIRealtime {
			if size, ok := common.GetContextKeyType[int64](c, constant.ContextKeySelectionBodySize); ok {
				relayInfo.PerformanceRequestBodyBytes = &size
			}
			perfmetrics.RecordRelayResult(c.Request.Context(), relayInfo, resultErr)
		}
		if recovered != nil {
			panic(recovered)
		}
	}()

	generalSettings := operation_setting.GetGeneralSetting()
	if relayFormat == types.RelayFormatClaude && relayInfo.IsStream && !relayInfo.DisablePing && generalSettings.PingIntervalEnabled {
		stopKeepAlive := helper.StartStreamKeepAlive(c, time.Duration(generalSettings.PingIntervalSeconds)*time.Second)
		defer stopKeepAlive()
	}

	publicModelName := relayInfo.OriginModelName
	selectionRequestBody, _ := common.GetContextKeyType[[]byte](c, constant.ContextKeySelectionRequestBody)
	selectionRequestBodySize, selectionRequestBodySizeRecorded := common.GetContextKeyType[int64](c, constant.ContextKeySelectionBodySize)
	var selectionRequestBodySizePointer *int64
	if selectionRequestBodySizeRecorded {
		selectionRequestBodySizePointer = &selectionRequestBodySize
	}
	retryParam := &service.RetryParam{
		Ctx:                    c,
		TokenGroup:             relayInfo.TokenGroup,
		ModelName:              publicModelName,
		DynamicRoutingEligible: common.GetContextKeyBool(c, constant.ContextKeyDynamicRoutingEligible),
		RequestPath:            c.Request.URL.Path,
		RequestBody:            selectionRequestBody,
		RequestBodySize:        selectionRequestBodySizePointer,
		Retry:                  common.GetPointer(0),
	}
	handoff := sharedRetry(c)
	if handoff != nil && handoff.previous != nil {
		retryParam = handoff.param
	} else if err := retryParam.ConfigureMediaRetry(); err != nil {
		newAPIError = types.NewError(err, types.ErrorCodeGetChannelFailed, types.ErrOptionWithSkipRetry())
		return
	}
	failureStage = "channel_capacity"
	capacityNeedsTokens, capacityErr := service.ConfigureChannelModelCapacity(retryParam, relayInfo)
	if capacityErr != nil {
		newAPIError = channelCapacityAPIError(c, capacityErr)
		return
	}
	failureStage = "billing_preparation"
	if handoff != nil && handoff.previous != nil {
		if err := handoff.resume(relayInfo); err != nil {
			newAPIError = types.NewError(err, types.ErrorCodeUpdateDataError, types.ErrOptionWithSkipRetry())
			return
		}
	}
	if newAPIError = relay.PrepareRequestBilling(c, relayInfo); newAPIError != nil {
		if relayInfo.Billing != nil {
			relayInfo.Billing.Refund(c)
		}
		return
	}
	defer func() {
		if newAPIError != nil {
			service.ReleaseUndispatchedCapacity(c, relayInfo, true)
		}
		newAPIError = relay.RefundFailedRequestBilling(c, relayInfo, newAPIError)
	}()

	tokens := relayInfo.GetEstimatePromptTokens()
	tpmLimit := service.ResolveModelRequestTPMLimit(c)
	if retryParam.Capacity != nil {
		capacityPromptTokens := tokens
		if capacityNeedsTokens && !constant.CountToken && tpmLimit == 0 {
			capacityPromptTokens, err = service.EstimateRequestTokenForCapacity(c, request.GetTokenCountMeta(), relayInfo)
			if err != nil {
				newAPIError = service.TokenCountAPIError(err)
				return
			}
		}
		retryParam.Capacity.PromptTokens = int64(capacityPromptTokens)
	}

	if tpmLimit > 0 && (handoff == nil || !handoff.tpmReserved) {
		failureStage = "request_tpm"
		allowed, retryAfter, limitErr := service.ReserveModelRequestTPM(c, relayInfo.UserId, tpmLimit, tokens)
		if limitErr != nil {
			newAPIError = types.NewError(limitErr, types.ErrorCodeModelRequestTPMCheckFailed, types.ErrOptionWithSkipRetry())
			return
		}
		if !allowed {
			if retryAfter > 0 {
				c.Header("Retry-After", strconv.FormatInt(retryAfter, 10))
			}
			newAPIError = types.NewErrorWithStatusCode(
				fmt.Errorf("您已达到 Token 限制：每分钟最多使用 %d tokens", tpmLimit),
				types.ErrorCodeModelRequestTPMLimitExceeded,
				http.StatusTooManyRequests,
				types.ErrOptionWithSkipRetry(),
			)
			return
		}
	}

	if handoff != nil && tpmLimit > 0 {
		handoff.tpmReserved = true
	}
	relayInfo.RetryIndex = 0
	relayInfo.LastError = nil
	var localFailure *types.NewAPIError
	admittedGroup := relayInfo.UsingGroup

	for ; retryParam.WithinRetryLimit(); retryParam.IncreaseRetry() {
		retryIndex := retryParam.AttemptIndex
		channel, channelErr := getChannel(c, relayInfo, retryParam)
		if channel == nil && channelErr == nil {
			if handoff.switching() {
				newAPIError = nil
				return
			}
			// An empty fallback search is not another upstream attempt.
			newAPIError = relayInfo.LastError
			break
		}
		relayInfo.RetryIndex = retryIndex
		relayInfo.StreamStatus = nil
		relayInfo.PerformanceBusinessRejection = false
		relayInfo.PerformanceOutputTokens = 0
		relayInfo.PerformanceInputTokens = 0
		relayInfo.PerformanceCacheReadTokens = 0
		relayInfo.PerformanceCacheWriteTokens = 0
		relayInfo.PerformanceCacheWrite5mTokens = 0
		relayInfo.PerformanceCacheWrite1hTokens = 0
		relayInfo.PerformanceCacheReadKnown = false
		relayInfo.PerformanceCacheWriteKnown = false
		service.ResetUpstreamResponseMetadata(c)
		failureStage = "channel_selection"
		if channelErr != nil {
			if localFailure != nil && (channelErr.GetErrorCode() == types.ErrorCodeGetChannelFailed || channelErr.GetErrorCode() == types.ErrorCodeInvalidRequest) {
				newAPIError = localFailure
				if relayInfo.LastError != nil {
					newAPIError = relayInfo.LastError
				}
				break
			}
			logger.LogError(c, channelErr.Error())
			newAPIError = channelErr
			break
		}
		failureStage = "billing_preparation"
		if policy := service.ParameterPolicy(c); policy != nil && relayInfo.HasChannelMeta() {
			if newAPIError = prepareNormalizedRetry(c, relayInfo, relayFormat, retryParam, policy, admittedGroup); newAPIError != nil {
				break
			}
			admittedGroup = relayInfo.UsingGroup
		}
		service.AppendUsedChannel(c, channel.Id)
		firstAttempt := retryParam.MarkAttempted(channel.Id)
		if billingErr := relay.PrepareSelectedGroupBilling(c, relayInfo); billingErr != nil {
			service.RecordParameterPolicyBillingFailure(c)
			newAPIError = billingErr
			break
		}

		failureStage = "request_body"
		bodyStorage, bodyErr := common.GetBodyStorage(c)
		if bodyErr != nil {
			// Ensure consistent 413 for oversized bodies even when error occurs later (e.g., retry path)
			if common.IsRequestBodyTooLargeError(bodyErr) || errors.Is(bodyErr, common.ErrRequestBodyTooLarge) {
				newAPIError = types.NewErrorWithStatusCode(bodyErr, types.ErrorCodeReadRequestBodyFailed, http.StatusRequestEntityTooLarge, types.ErrOptionWithSkipRetry())
			} else {
				newAPIError = types.NewErrorWithStatusCode(bodyErr, types.ErrorCodeReadRequestBodyFailed, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
			}
			break
		}
		c.Request.Body = io.NopCloser(bodyStorage)
		priorityMonitor := service.PriorityRoutingMonitorEnabled(c)
		observeAttempt := !priorityMonitor && service.RequestDynamicRoutingEnabled(c) && shouldObserveDynamicRoutingAttempt(c, relayInfo)
		monitorEndpoint := service.ConfigureChannelTrafficMonitoring(channel, relayInfo, publicModelName)
		if observeAttempt {
			relayInfo.BeginDynamicRoutingAttempt(channel.Id, channel.Type, publicModelName, true)
		} else if priorityMonitor || monitorEndpoint != "" {
			relayInfo.BeginChannelMonitoringAttempt(channel.Id, channel.Type, publicModelName)
		}
		service.BindRoutingMonitorAttempt(c, relayInfo, channel.Id)

		failureStage = "relay_attempt"
		bound := common.GetContextKeyInt(c, constant.ContextKeyTokenBoundChannelId) > 0
		if !bound {
			service.BeginChatEarlyChunkAttempt(retryParam, relayInfo, channel)
		}
		contentTypes := c.Request.Header.Values("Content-Type")
		switch relayFormat {
		case types.RelayFormatOpenAIRealtime:
			newAPIError = relay.WssHelper(c, relayInfo)
		case types.RelayFormatClaude:
			newAPIError = relay.ClaudeHelper(c, relayInfo)
		case types.RelayFormatGemini:
			newAPIError = geminiRelayHandler(c, relayInfo)
		default:
			newAPIError = relayHandler(c, relayInfo)
		}
		restoreRequestContentType(c.Request.Header, contentTypes)
		if newAPIError == nil {
			newAPIError = service.ChatEarlyChunkStreamError(c)
		}
		service.FinishChatEarlyChunkAttempt(c, relayInfo, newAPIError)
		if newAPIError != nil && errors.Is(newAPIError, model.ErrMultiKeyUnavailable) && !relayInfo.UpstreamRequestStarted && retryParam.RejectMultiKey(channel.Id) {
			service.ReleaseUndispatchedCapacity(c, relayInfo, false)
			if firstAttempt {
				delete(retryParam.AttemptedChannelIds, channel.Id)
			}
			newAPIError = nil
			continue
		}
		if newAPIError != nil && relayInfo.HasLocalParameterPolicyError() {
			// Preserve an earlier real upstream error if no candidate survives.
			service.ReleaseUndispatchedCapacity(c, relayInfo, false)
			if priorityMonitor || observeAttempt || monitorEndpoint != "" {
				relayInfo.FinishDynamicRoutingAttempt(newAPIError)
			}
			if trail := c.GetStringSlice("use_channel"); len(trail) > 0 {
				c.Set("use_channel", trail[:len(trail)-1])
			}
			if firstAttempt {
				delete(retryParam.AttemptedChannelIds, channel.Id)
			}
			if guard := relayInfo.ParameterPolicyGuard; guard != nil {
				newAPIError = relaycommon.NewAPIErrorFromParamOverride(guard)
				break
			}
			localFailure = newAPIError
			if !retryParam.ExcludeLocalParameterFailure(relayInfo) {
				if relayInfo.LastError != nil {
					newAPIError = relayInfo.LastError
				}
				break
			}
			newAPIError = nil
			continue
		}
		localFailure = nil
		if monitorEndpoint != "" {
			service.ObserveChannelTraffic(c.Request.Context(), relayInfo, monitorEndpoint, newAPIError)
		}
		if observeAttempt {
			if attempt, ok := finishDynamicRoutingAttempt(c, relayInfo, newAPIError); ok && shouldPublishDynamicRoutingAttempt(attempt) {
				key, sample := dynamicRoutingSampleFromAttempt(attempt)
				service.ObserveDynamicRoutingSample(key, sample, service.RequestDynamicRoutingEnabled(c))
			}
		} else if priorityMonitor {
			if attempt, ok := finishDynamicRoutingAttempt(c, relayInfo, newAPIError); ok {
				_, sample := dynamicRoutingSampleFromAttempt(attempt)
				service.ObservePriorityRoutingSample(c, sample)
			}
		} else if monitorEndpoint != "" {
			relayInfo.FinishDynamicRoutingAttempt(newAPIError)
		}

		if newAPIError == nil {
			if settlementErr := service.TakeGroupModelDiscountAdmissionError(c); settlementErr != nil {
				newAPIError = types.NewErrorWithStatusCode(
					settlementErr,
					types.ErrorCodeUpdateDataError,
					http.StatusInternalServerError,
					types.ErrOptionWithSkipRetry(),
				)
			}
		}

		if newAPIError == nil {
			service.MarkRequestPolicySuccess(c, relayInfo.StreamStatus)
			if !bound && !relayInfo.PerformanceBusinessRejection {
				service.RecordChatPrefixSuccess(retryParam, channel.Id)
			}
			relayInfo.LastError = nil
			return
		}
		service.ReleaseUndispatchedCapacity(c, relayInfo, false)
		var denied *service.ChannelModelCapacityError
		if errors.As(newAPIError, &denied) && (!c.Writer.Written() || service.OnlyStreamKeepAlive(c)) {
			if !retryParam.RetryAfterCapacityDenial() {
				newAPIError = channelCapacityAPIError(c, denied)
				break
			}
			if firstAttempt {
				delete(retryParam.AttemptedChannelIds, channel.Id)
			}
			newAPIError = nil
			continue
		}
		if c.Writer.Written() && !service.OnlyStreamKeepAlive(c) && !service.CanRetryChatEarlyChunk(c) {
			newAPIError = types.MarkResponseCommitted(newAPIError)
		}

		newAPIError = service.NormalizeViolationFeeError(newAPIError)
		relayInfo.LastError = newAPIError

		decision := service.DecideRelayRetry(c, newAPIError, retryParam.RemainingRetries())
		service.RecordPolicyFailure(c, channel.Id, newAPIError, decision)
		processChannelError(c, *types.NewChannelError(channel.Id, channel.Type, channel.Name, channel.ChannelInfo.IsMultiKey, common.GetContextKeyString(c, constant.ContextKeyChannelKey), channel.GetAutoBan()), newAPIError, relayInfo)

		if decision.Action != "retry" {
			break
		}
	}

	useChannel := c.GetStringSlice("use_channel")
	if len(useChannel) > 1 {
		retryLogStr := common.LogText("retry: %s", strings.Trim(strings.Join(strings.Fields(fmt.Sprint(useChannel)), "->"), "[]"))
		logger.LogInfo(c, retryLogStr)
	}
}

func shouldObserveDynamicRoutingAttempt(c *gin.Context, info *relaycommon.RelayInfo) bool {
	if c == nil || info == nil {
		return false
	}
	if _, forced := c.Get("specific_channel_id"); forced {
		return false
	}
	if !common.GetContextKeyBool(c, constant.ContextKeyDynamicRoutingEligible) {
		return false
	}
	// Channel tests and task relays use different controller paths today. Keep
	// these guards here so future call-path reuse cannot contaminate live QoS.
	if info.IsChannelTest || (info.TaskRelayInfo != nil && info.LockedChannel != nil) {
		return false
	}
	return true
}

func finishDynamicRoutingAttempt(c *gin.Context, info *relaycommon.RelayInfo, handlerErr *types.NewAPIError) (relaycommon.DynamicRoutingAttemptSample, bool) {
	if info == nil {
		return relaycommon.DynamicRoutingAttemptSample{}, false
	}
	if c != nil && c.Request != nil && c.Request.Context().Err() != nil {
		info.DiscardDynamicRoutingAttempt()
		return relaycommon.DynamicRoutingAttemptSample{}, false
	}
	return info.FinishDynamicRoutingAttempt(handlerErr)
}

func shouldPublishDynamicRoutingAttempt(attempt relaycommon.DynamicRoutingAttemptSample) bool {
	return attempt.Success || attempt.HardFailure || attempt.HasTTFT || attempt.HasTPOT
}

func dynamicRoutingSampleFromAttempt(attempt relaycommon.DynamicRoutingAttemptSample) (dynamicrouting.ObservationKey, dynamicrouting.Sample) {
	return dynamicrouting.ObservationKey{
			ChannelID: attempt.ChannelID,
			Model:     attempt.Model,
		}, dynamicrouting.Sample{
			ObservedAt:        attempt.ObservedAt,
			UpstreamStartedAt: attempt.UpstreamStartedAt,
			TTFT:              attempt.TTFT,
			TPOT:              attempt.TPOT,
			HasTTFT:           attempt.HasTTFT,
			HasTPOT:           attempt.HasTPOT,
			Success:           attempt.Success,
			HardFailure:       attempt.HardFailure,
		}
}

func writeRelayStreamError(c *gin.Context, format types.RelayFormat, apiError *types.NewAPIError) {
	// 心跳提交响应头后，最终错误继续通过同一个流返回。
	status, _ := common.GetContextKeyType[*relaycommon.StreamStatus](c, constant.ContextKeyResponseStreamStatus)
	if status == nil {
		status = relaycommon.NewStreamStatus()
		common.SetContextKey(c, constant.ContextKeyResponseStreamStatus, status)
	}
	status.MarkFailed(string(apiError.GetErrorCode()), string(apiError.GetErrorType()), apiError.StatusCode)
	helper.ExtendWriteDeadline(c)
	if format == types.RelayFormatClaude {
		_ = helper.ClaudeData(c, dto.ClaudeResponse{Type: "error", Error: service.ClaudeErrorForClient(c, apiError)})
		return
	}
	_ = helper.ObjectData(c, gin.H{"error": service.OpenAIErrorForClient(c, apiError)})
	helper.Done(c)
}

// CountClaudeTokens implements Anthropic's token-counting utility endpoint.
// It deliberately skips upstream generation and billing; callers use this
// endpoint to size prompts before creating a Message.
func CountClaudeTokens(c *gin.Context) {
	request, err := helper.GetAndValidateClaudeRequest(c)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"type": "error",
			"error": gin.H{
				"type":    "invalid_request_error",
				"message": common.MessageWithRequestId(err.Error(), c.GetString(common.RequestIdKey)),
			},
		})
		return
	}

	info := relaycommon.GenRelayInfoClaude(c, request)
	inputTokens, err := service.CountRequestToken(c, request.GetTokenCountMeta(), info)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"type": "error",
			"error": gin.H{
				"type":    "api_error",
				"message": common.MessageWithRequestId(err.Error(), c.GetString(common.RequestIdKey)),
			},
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{"input_tokens": inputTokens})
}

var upgrader = websocket.Upgrader{
	Subprotocols: []string{"realtime", "responses"}, // WS 握手支持的协议，如果有使用 Sec-WebSocket-Protocol，则必须在此声明对应的 Protocol
	CheckOrigin: func(r *http.Request) bool {
		return true // 允许跨域
	},
}

// getChannel returns (nil, nil) for an empty fallback or a pending handler switch.
// Callers keep the original relay or task error in that case.
func getChannel(c *gin.Context, info *relaycommon.RelayInfo, retryParam *service.RetryParam) (*model.Channel, *types.NewAPIError) {
	retryParam.Ctx = c
	for {
		channel, apiErr := getChannelAttempt(c, info, retryParam)
		if apiErr == nil || !errors.Is(apiErr, model.ErrMultiKeyUnavailable) || channel == nil || !retryParam.SkipMultiKeyChannel(channel.Id) {
			return channel, apiErr
		}
	}
}

func getChannelAttempt(c *gin.Context, info *relaycommon.RelayInfo, retryParam *service.RetryParam) (*model.Channel, *types.NewAPIError) {
	// Provider-specific billing aliases may mutate OriginModelName during an
	// attempt. Every retry must start from the immutable client-facing model so
	// channel setup and the next adaptor do not inherit the previous attempt's
	// alias.
	info.OriginModelName = retryParam.ModelName
	if id := retryParam.MultiKeyRetryChannel; id != 0 {
		retryParam.MultiKeyRetryChannel = 0
		channel, err := model.CacheGetChannel(id)
		if err != nil || channel == nil || channel.Status != common.ChannelStatusEnabled {
			return nil, types.NewError(errors.New("channel unavailable"), types.ErrorCodeGetChannelFailed, types.ErrOptionWithSkipRetry())
		}
		return channel, middleware.SetupContextForSelectedChannel(c, channel, info.OriginModelName)
	}
	if info.ChannelMeta == nil {
		group := retryParam.TokenGroup
		if group == "auto" {
			group = common.GetContextKeyString(c, constant.ContextKeyAutoGroup)
		}
		retryParam.RecordCapacitySelection(group, retryParam.GetRetry())
		channelId := c.GetInt("channel_id")
		if err := service.ValidateSelectedChannelGroupPolicy(c, channelId, retryParam.ModelName); err != nil {
			return nil, types.NewError(err, types.ErrorCodeAccessDenied, types.ErrOptionWithStatusCode(http.StatusForbidden), types.ErrOptionWithSkipRetry())
		}
		autoBan := c.GetBool("auto_ban")
		autoBanInt := 1
		if !autoBan {
			autoBanInt = 0
		}
		channel := &model.Channel{
			Id:            channelId,
			Type:          c.GetInt("channel_type"),
			Name:          c.GetString("channel_name"),
			AutoBan:       &autoBanInt,
			MonitorConfig: c.GetString("channel_monitor_config"),
			Models:        c.GetString("channel_monitor_models"),
			ChannelInfo: model.ChannelInfo{
				IsMultiKey: common.GetContextKeyBool(c, constant.ContextKeyChannelIsMultiKey),
			},
		}
		if err := retryParam.ApplyChannelRetryPolicy(group, channelId); err != nil {
			return nil, types.NewError(err, types.ErrorCodeGetChannelFailed, types.ErrOptionWithSkipRetry())
		}
		service.RequestPolicy(c).BeginAttempt(channel, info.UsingGroup)
		return channel, nil
	}
	channel, selectGroup, err := sharedRetry(c).selectChannel(c, info, retryParam)
	if err != nil {
		if errors.Is(err, service.ErrGroupModelChannelDenied) {
			return nil, types.NewErrorWithStatusCode(err, types.ErrorCodeAccessDenied, http.StatusForbidden, types.ErrOptionWithSkipRetry())
		}
		if guard, ok := relaycommon.AsParamOverrideReturnError(err); ok {
			return nil, relaycommon.NewAPIErrorFromParamOverride(guard)
		}
		if errors.Is(err, service.ErrParameterPolicyConfiguration) {
			return nil, types.NewErrorWithStatusCode(err, types.ErrorCodeChannelParamOverrideInvalid, http.StatusInternalServerError, types.ErrOptionWithSkipRetry())
		}
		if errors.Is(err, model.ErrParameterCapabilityUnsupported) {
			if violation, ok := relaycommon.AsParameterCapabilityViolation(err); ok {
				return nil, relaycommon.NewAPIErrorFromParameterCapability(violation)
			}
			return nil, types.NewErrorWithStatusCode(err, types.ErrorCodeInvalidRequest, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
		}
		var capacityErr *service.ChannelModelCapacityError
		if errors.As(err, &capacityErr) {
			return nil, channelCapacityAPIError(c, capacityErr)
		}
		return nil, types.NewError(errors.New(i18n.T(c, i18n.MsgRelayRetryGetChannelFailed, map[string]any{"Group": selectGroup, "Model": info.OriginModelName, "Error": err.Error()})), types.ErrorCodeGetChannelFailed, types.ErrOptionWithSkipRetry())
	}
	if channel == nil {
		if info.LastError != nil || sharedRetry(c).switching() {
			return nil, nil
		}
		return nil, types.NewError(errors.New(i18n.T(c, i18n.MsgRelayRetryNoAvailableChannel, map[string]any{"Group": selectGroup, "Model": info.OriginModelName})), types.ErrorCodeGetChannelFailed, types.ErrOptionWithSkipRetry())
	}

	info.PriceData.GroupRatioInfo = helper.HandleGroupRatio(c, info)

	service.RequestPolicy(c).BeginAttempt(channel, selectGroup)
	newAPIError := middleware.SetupContextForSelectedChannel(c, channel, info.OriginModelName)
	if newAPIError != nil {
		return channel, newAPIError
	}
	return channel, nil
}

// A retry needs a new protocol DTO even within a group. Cross-group retries
// also reset admission estimates before the common selected-group top-up.
func prepareNormalizedRetry(c *gin.Context, info *relaycommon.RelayInfo, format types.RelayFormat, p *service.RetryParam, policy *service.ParameterPolicyRequest, previousGroup string) *types.NewAPIError {
	request, err := helper.GetAndValidateRequest(c, format)
	if err != nil {
		return types.NewError(service.ErrParameterPolicyConfiguration, types.ErrorCodeInvalidRequest, types.ErrOptionWithSkipRetry())
	}
	info.Request = request
	info.IsStream = request.IsStream(c.Request)
	common.SetContextKey(c, constant.ContextKeyIsStream, info.IsStream)
	info.UpstreamRequestStarted = false
	p.RequestBody, _ = common.GetContextKeyType[[]byte](c, constant.ContextKeySelectionRequestBody)
	p.DynamicRoutingEligible = common.GetContextKeyBool(c, constant.ContextKeyDynamicRoutingEligible)
	switch req := request.(type) {
	case *dto.OpenAIResponsesRequest:
		info.ResponsesUsageInfo = relaycommon.GenRelayInfoResponses(c, req).ResponsesUsageInfo
	case *dto.RerankRequest:
		info.RerankerInfo = relaycommon.GenRelayInfoRerank(c, req).RerankerInfo
	case *dto.ClaudeRequest:
		info.ClaudeConvertInfo = &relaycommon.ClaudeConvertInfo{LastMessagesType: relaycommon.LastMessageTypeNone}
	}
	if info.UsingGroup == previousGroup {
		return nil
	}
	needEstimate, err := service.ConfigureChannelModelCapacity(p, info)
	if err != nil {
		return channelCapacityAPIError(c, err)
	}
	if billingErr := relay.RepriceNormalizedRequest(c, info); billingErr != nil {
		service.RecordParameterPolicyBillingFailure(c)
		return billingErr
	}
	limit := service.ResolveModelRequestTPMLimit(c)
	tokens := info.GetEstimatePromptTokens()
	if p.Capacity != nil {
		estimate := tokens
		if needEstimate && !constant.CountToken && limit == 0 {
			estimate, err = service.EstimateRequestTokenForCapacity(c, request.GetTokenCountMeta(), info)
			if err != nil {
				return service.TokenCountAPIError(err)
			}
		}
		p.Capacity.PromptTokens = int64(estimate)
	}
	if delta := policy.AdditionalTPM(tokens); limit > 0 && delta > 0 {
		allowed, wait, err := service.ReserveModelRequestTPM(c, info.UserId, limit, delta)
		if err != nil {
			return types.NewError(err, types.ErrorCodeModelRequestTPMCheckFailed, types.ErrOptionWithSkipRetry())
		}
		if !allowed {
			if wait > 0 {
				c.Header("Retry-After", strconv.FormatInt(wait, 10))
			}
			return types.NewErrorWithStatusCode(errors.New("request exceeds the token rate limit"), types.ErrorCodeModelRequestTPMLimitExceeded, http.StatusTooManyRequests, types.ErrOptionWithSkipRetry())
		}
	}
	return nil
}

func shouldRetry(c *gin.Context, apiErr *types.NewAPIError, retryTimes int) bool {
	return service.ShouldRetryRelayError(c, apiErr, retryTimes)
}

func refundRelayBillingOnFailure(c *gin.Context, info *relaycommon.RelayInfo, err *types.NewAPIError) {
	if err == nil || info == nil || info.Billing == nil {
		return
	}
	info.Billing.Refund(c)
}

func processChannelError(c *gin.Context, channelError types.ChannelError, err *types.NewAPIError, relayInfo *relaycommon.RelayInfo) {
	service.ProcessChannelError(c, channelError, err, relayInfo)
}

func RelayMidjourney(c *gin.Context) {
	policy := service.RequestPolicy(c)
	defer func() {
		if policy.Attempts > 0 && !policy.Successful {
			service.RecordRequestPolicyTermination(c, types.NewErrorWithStatusCode(errors.New("Midjourney submission failed"), types.ErrorCodeBadResponseStatusCode, http.StatusBadGateway, types.ErrOptionWithSkipRetry()))
		}
	}()
	relayInfo, err := relaycommon.GenRelayInfo(c, types.RelayFormatMjProxy, nil, nil)

	if err != nil {
		description := common.MessageWithRequestId(fmt.Sprintf("failed to generate relay info: %s", err.Error()), c.GetString(common.RequestIdKey))
		if service.ShouldHideErrorDetails(c) {
			description = service.PublicErrorMessage(c.GetString(common.RequestIdKey))
		}
		c.JSON(http.StatusInternalServerError, gin.H{
			"description": description,
			"type":        "upstream_error",
			"code":        4,
		})
		return
	}

	var mjErr *taskdto.MidjourneyResponse
	switch relayInfo.RelayMode {
	case relayconstant.RelayModeMidjourneyNotify:
		mjErr = relay.RelayMidjourneyNotify(c)
	case relayconstant.RelayModeMidjourneyTaskFetch, relayconstant.RelayModeMidjourneyTaskFetchByCondition:
		mjErr = relay.RelayMidjourneyTask(c, relayInfo.RelayMode)
	case relayconstant.RelayModeMidjourneyTaskImageSeed:
		mjErr = relay.RelayMidjourneyTaskImageSeed(c)
	case relayconstant.RelayModeSwapFace:
		mjErr = relay.RelaySwapFace(c, relayInfo)
	default:
		mjErr = relay.RelayMidjourneySubmit(c, relayInfo)
	}
	//err = relayMidjourneySubmit(c, relayMode)
	log.Println(mjErr)
	if mjErr != nil {
		policy.Successful = false
		statusCode := http.StatusBadRequest
		if mjErr.Code == 30 {
			mjErr.Result = i18n.T(c, i18n.MsgRelayGroupSaturated)
			statusCode = http.StatusTooManyRequests
		}
		description := fmt.Sprintf("%s %s", mjErr.Description, mjErr.Result)
		logger.LogError(c, fmt.Sprintf("relay error (channel #%d, status code %d): %s", c.GetInt("channel_id"), statusCode, description))
		code := mjErr.Code
		if service.ShouldHideErrorDetails(c) {
			description = service.PublicErrorMessage(c.GetString(common.RequestIdKey))
			code = 4
		} else {
			description = common.MessageWithRequestId(description, c.GetString(common.RequestIdKey))
		}
		c.JSON(statusCode, gin.H{
			"description": description,
			"type":        "upstream_error",
			"code":        code,
		})
	}
}

func RelayNotImplemented(c *gin.Context) {
	err := types.NewOpenAIError(errors.New("API not implemented"), "api_not_implemented", http.StatusNotImplemented)
	c.JSON(http.StatusNotImplemented, gin.H{
		"error": service.OpenAIErrorForClient(c, err),
	})
}

func RelayNotFound(c *gin.Context) {
	// The web fallback may already have applied static-asset cache headers.
	// A missing API or asset can appear after an upgrade; never cache its 404.
	c.Header("Cache-Control", "no-store, no-cache, must-revalidate, private, max-age=0")
	c.Header("Pragma", "no-cache")
	c.Header("Expires", "0")
	err := types.NewOpenAIError(
		fmt.Errorf("Invalid URL (%s %s)", c.Request.Method, c.Request.URL.Path),
		"invalid_request_error",
		http.StatusNotFound,
	)
	c.JSON(http.StatusNotFound, gin.H{
		"error": service.OpenAIErrorForClient(c, err),
	})
}

// dispatchTaskPluginEndpoint keeps unclaimed shared-endpoint traffic on its
// existing handler while claimed requests enter the generation-pinned
// host-owned protocol bridge.
func dispatchTaskPluginEndpoint(c *gin.Context, fallback gin.HandlerFunc) {
	pinnedValue, exists := c.Get(pluginruntime.ContextKeyPinnedEndpoint)
	if !exists {
		fallback(c)
		return
	}
	pinned, ok := pinnedValue.(pluginruntime.PinnedEndpoint)
	if !ok || pinned.Plugin == nil || pinned.Generation == nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": gin.H{
				"message": "Task protocol request failed",
				"type":    "new_api_error",
				"code":    "task_protocol_error",
			},
		})
		return
	}
	switch pinned.Protocol {
	case "openai_responses":
		serveTaskPluginProtocol(c, pinned, defaultPluginProtocolBridgeDeps())
	case pluginruntime.ProtocolOpenAIImage:
		serveTaskPluginImageProtocol(c, pinned, defaultPluginProtocolBridgeDeps())
	default:
		fallback(c)
	}
}

func RelayTaskFetch(c *gin.Context) {
	relayInfo, err := relaycommon.GenRelayInfo(c, types.RelayFormatTask, nil, nil)
	if err != nil {
		respondTaskError(c, &taskdto.TaskError{
			Code:       "gen_relay_info_failed",
			Message:    err.Error(),
			StatusCode: http.StatusInternalServerError,
		})
		return
	}
	if taskErr := relay.RelayTaskFetch(c, relayInfo.RelayMode); taskErr != nil {
		respondTaskError(c, taskErr)
	}
}

type taskSubmissionOutcome struct {
	Result    *relay.TaskSubmitResult
	Task      *model.Task
	RelayInfo *relaycommon.RelayInfo
}

func RelayTask(c *gin.Context) {
	relayInfo, err := relaycommon.GenRelayInfo(c, types.RelayFormatTask, nil, nil)
	if err != nil {
		respondTaskSubmissionError(c, &taskdto.TaskError{
			Code:       "gen_relay_info_failed",
			Message:    err.Error(),
			StatusCode: http.StatusInternalServerError,
		})
		return
	}
	if action := c.GetString("task_action"); action != "" {
		relayInfo.Action = action
	}

	if taskErr := relay.ResolveOriginTask(c, relayInfo); taskErr != nil {
		respondTaskSubmissionError(c, taskErr)
		return
	}
	if taskErr := relay.ApplyOriginTaskAffinity(c, relayInfo); taskErr != nil {
		respondTaskSubmissionError(c, taskErr)
		return
	}

	outcome, taskErr := executeTaskSubmission(c, relayInfo)
	if sharedRetry(c).switching() {
		return
	}
	if taskErr != nil {
		respondTaskSubmissionError(c, taskErr)
		return
	}
	presentTaskSubmission(c, outcome)
}

// executeTaskSubmission owns the retry, billing, and persistence lifecycle.
// It deliberately performs no client response writes so JSON and protocol
// presenters share the same durable task barrier. Its cancellation semantics
// come from c.Request.Context: native task endpoints use the client context,
// while the Responses bridge supplies an independently bounded context.
func executeTaskSubmission(c *gin.Context, relayInfo *relaycommon.RelayInfo) (*taskSubmissionOutcome, *taskdto.TaskError) {
	return executeTaskSubmissionWith(c, relayInfo, relay.RelayTaskSubmit)
}

type taskSubmitAttempt func(*gin.Context, *relaycommon.RelayInfo) (*relay.TaskSubmitResult, *taskdto.TaskError)

func executeTaskSubmissionWith(
	c *gin.Context,
	relayInfo *relaycommon.RelayInfo,
	submit taskSubmitAttempt,
) (*taskSubmissionOutcome, *taskdto.TaskError) {
	defer service.ReleaseRequestMultiKey(c)
	policy := service.RequestPolicy(c)
	diagnostics := newTaskPluginSubmitDiagnostics(c)
	diagnostics.start(relayInfo)
	var result *relay.TaskSubmitResult
	var taskErr *taskdto.TaskError
	var lastDispatchedError, localPolicyError *taskdto.TaskError
	var videoAttempt *model.VideoRouteSnapshot
	durable := false
	settlementStarted := false
	stage := "start"
	defer func() {
		if !durable {
			relay.SettleUndeliveredMultiKeyTask(c, relayInfo, result)
		}
		if !durable && videoAttempt != nil {
			service.FinishVideoSubmission(videoAttempt, false)
			service.ReleaseUndispatchedCapacity(c, relayInfo, true)
		}
		if !durable && !settlementStarted && relayInfo.Billing != nil && !sharedRetry(c).switching() && !c.Writer.Written() {
			diagnostics.refund(stage)
			relayInfo.Billing.Refund(c)
		}
	}()
	stage = "before_attempt"
	if requestErr := c.Request.Context().Err(); requestErr != nil {
		diagnostics.cancelled("before_attempt", 0)
		return nil, service.TaskErrorWrapperLocal(requestErr, "request_cancelled", http.StatusRequestTimeout)
	}

	selectionRequestBody, _ := common.GetContextKeyType[[]byte](c, constant.ContextKeySelectionRequestBody)
	selectionRequestBodySize, selectionRequestBodySizeRecorded := common.GetContextKeyType[int64](c, constant.ContextKeySelectionBodySize)
	var selectionRequestBodySizePointer *int64
	if selectionRequestBodySizeRecorded {
		selectionRequestBodySizePointer = &selectionRequestBodySize
	}
	retryParam := &service.RetryParam{
		Ctx:             c,
		TokenGroup:      relayInfo.TokenGroup,
		ModelName:       relayInfo.OriginModelName,
		RequestPath:     c.Request.URL.Path,
		RequestBody:     selectionRequestBody,
		RequestBodySize: selectionRequestBodySizePointer,
		Retry:           common.GetPointer(0),
	}

	handoff := sharedRetry(c)
	if handoff != nil && handoff.previous != nil {
		retryParam = handoff.param
		if err := handoff.resume(relayInfo); err != nil {
			return nil, service.TaskErrorWrapperLocal(err, "billing_session_failed", http.StatusInternalServerError)
		}
	} else if err := retryParam.ConfigureMediaRetry(); err != nil {
		return nil, service.TaskErrorWrapperLocal(err, "get_channel_failed", http.StatusServiceUnavailable)
	}
	if service.HasVideoRouting(c) || handoff != nil {
		if _, err := service.ConfigureChannelModelCapacity(retryParam, relayInfo); err != nil {
			logger.LogWarn(c, common.LogText("video capacity lookup failed: %s", err.Error()))
			return nil, service.TaskErrorWrapperLocal(errors.New(i18n.T(c, i18n.MsgVideoRouteUnavailable)), "video_capacity_unavailable", http.StatusServiceUnavailable)
		}
	}
	for ; retryParam.WithinRetryLimit(); retryParam.IncreaseRetry() {
		stage = "select_channel"
		result = nil
		rebind := relayInfo.HasChannelMeta() && service.ParameterPolicy(c) != nil
		if requestErr := c.Request.Context().Err(); requestErr != nil {
			diagnostics.cancelled("before_attempt", retryParam.AttemptIndex+1)
			taskErr = service.TaskErrorWrapperLocal(requestErr, "request_cancelled", http.StatusRequestTimeout)
			break
		}
		var channel *model.Channel

		if lockedCh, ok := relayInfo.LockedChannel.(*model.Channel); ok && lockedCh != nil {
			if err := service.ValidateSelectedChannelGroupPolicy(c, lockedCh.Id, retryParam.ModelName); err != nil {
				taskErr = service.TaskErrorWrapperLocal(err, "access_denied", http.StatusForbidden)
				break
			}
			channel = lockedCh
			if err := retryParam.ApplyChannelRetryPolicy(relayInfo.UsingGroup, channel.Id); err != nil {
				taskErr = service.TaskErrorWrapperLocal(err, "user_channel_routing_unavailable", http.StatusServiceUnavailable)
				break
			}
			policy.BeginAttempt(channel, relayInfo.UsingGroup)
			if retryParam.AttemptIndex > 0 {
				if setupErr := middleware.SetupContextForSelectedChannel(c, channel, relayInfo.OriginModelName); setupErr != nil {
					taskErr = service.TaskErrorWrapperLocal(setupErr.Err, "setup_locked_channel_failed", http.StatusInternalServerError)
					break
				}
			}
		} else {
			var channelErr *types.NewAPIError
			channel, channelErr = getChannel(c, relayInfo, retryParam)
			if channel == nil && channelErr == nil {
				if handoff.switching() {
					return nil, nil
				}
				if localPolicyError != nil {
					taskErr = localPolicyError
					if lastDispatchedError != nil {
						taskErr = lastDispatchedError
					}
				}
				stage = "submit"
				break
			}
			if channelErr != nil {
				if localPolicyError != nil && (channelErr.GetErrorCode() == types.ErrorCodeGetChannelFailed || channelErr.GetErrorCode() == types.ErrorCodeInvalidRequest) {
					taskErr = localPolicyError
					if lastDispatchedError != nil {
						taskErr = lastDispatchedError
					}
					break
				}
				logger.LogError(c, channelErr.Error())
				taskErr = service.TaskErrorWrapperLocal(channelErr.Err, "get_channel_failed", channelErr.StatusCode)
				break
			}
		}
		relayInfo.RetryIndex = retryParam.AttemptIndex
		if rebind {
			retryParam.RequestBody, _ = common.GetContextKeyType[[]byte](c, constant.ContextKeySelectionRequestBody)
			if err := middleware.PrepareParameterPolicyTaskAttempt(c, retryParam, relayInfo.UsingGroup, channel); err != nil {
				taskErr = service.TaskErrorWrapperLocal(err, "plugin_request_invalid", http.StatusBadRequest)
				break
			}
			if action := c.GetString("task_action"); action != "" {
				relayInfo.Action = action
			}
		}
		service.ResetUpstreamResponseMetadata(c)
		diagnostics.attempt(retryParam.AttemptIndex+1, channel, relayInfo.LockedChannel != nil)

		service.AppendUsedChannel(c, channel.Id)
		firstAttempt := retryParam.MarkAttempted(channel.Id)
		bodyStorage, bodyErr := common.GetBodyStorage(c)
		if bodyErr != nil {
			stage = "read_body"
			if common.IsRequestBodyTooLargeError(bodyErr) || errors.Is(bodyErr, common.ErrRequestBodyTooLarge) {
				taskErr = service.TaskErrorWrapperLocal(bodyErr, "read_request_body_failed", http.StatusRequestEntityTooLarge)
			} else {
				taskErr = service.TaskErrorWrapperLocal(bodyErr, "read_request_body_failed", http.StatusBadRequest)
			}
			break
		}
		c.Request.Body = io.NopCloser(bodyStorage)

		stage = "submit"
		var admissionErr error
		videoAttempt, admissionErr = retryParam.BeginVideoSubmission(channel.Id)
		if admissionErr != nil {
			logger.LogWarn(c, common.LogText("video route admission failed: %s", admissionErr.Error()))
			taskErr = service.TaskErrorWrapperLocal(errors.New(i18n.T(c, i18n.MsgVideoRouteUnavailable)), "video_route_unavailable", http.StatusServiceUnavailable)
			break
		}
		contentTypes := c.Request.Header.Values("Content-Type")
		result, taskErr = submit(c, relayInfo)
		restoreRequestContentType(c.Request.Header, contentTypes)
		if taskErr == nil && result != nil && result.PendingSubmission == nil && result.UpstreamTaskID != "" && !immediateTaskTerminal(result) && model.GetMultiKeyLease(c) != nil {
			// The vendor accepted an asynchronous job. Retain its identity
			// for polling and cost settlement even if the client disconnects.
			request := c.Request
			persistCtx, cancel := context.WithTimeout(context.WithoutCancel(request.Context()), 15*time.Second)
			c.Request = request.WithContext(persistCtx)
			defer func() {
				c.Request = request
				cancel()
			}()
		}
		if taskErr != nil && taskErr.LocalError && errors.Is(taskErr.Error, model.ErrMultiKeyUnavailable) && relayInfo.LockedChannel == nil && retryParam.RejectMultiKey(channel.Id) {
			service.ReleaseUndispatchedCapacity(c, relayInfo, false)
			service.FinishVideoSubmission(videoAttempt, false)
			videoAttempt = nil
			if firstAttempt {
				delete(retryParam.AttemptedChannelIds, channel.Id)
			}
			taskErr = nil
			continue
		}
		if requestErr := c.Request.Context().Err(); requestErr != nil {
			diagnostics.cancelled("after_submit", retryParam.AttemptIndex+1)
			taskErr = service.TaskErrorWrapperLocal(requestErr, "request_cancelled", http.StatusRequestTimeout)
			break
		}
		if taskErr != nil && relayInfo.HasLocalParameterPolicyError() {
			service.ReleaseUndispatchedCapacity(c, relayInfo, false)
			service.FinishVideoSubmission(videoAttempt, false)
			videoAttempt = nil
			if trail := c.GetStringSlice("use_channel"); len(trail) > 0 {
				c.Set("use_channel", trail[:len(trail)-1])
			}
			if firstAttempt {
				delete(retryParam.AttemptedChannelIds, channel.Id)
			}
			if guard := relayInfo.ParameterPolicyGuard; guard != nil {
				taskErr = service.TaskErrorWrapperLocal(guard, guard.Code, guard.StatusCode)
				break
			}
			localPolicyError = taskErr
			if relayInfo.LockedChannel != nil || !retryParam.ExcludeLocalParameterFailure(relayInfo) {
				if lastDispatchedError != nil {
					taskErr = lastDispatchedError
				}
				break
			}
			continue
		}
		localPolicyError = nil
		if taskErr == nil && result != nil && result.Immediate != nil && result.Immediate.Status == model.TaskStatusFailure && retryParam.MediaRetry != nil && retryParam.MediaRetry.OnFailure && retryParam.MediaRetry.MaxRetries > 0 {
			failure := service.TaskErrorWrapper(errors.New(result.Immediate.Reason), "generation_failed", http.StatusBadGateway, common.UpstreamAddresses(c)...)
			apiErr := taskSubmissionAPIError(failure)
			service.RecordRelayErrorLog(c, channel.Id, apiErr, relayInfo, "generation")
			if retryParam.RemainingRetries() > 0 && relayInfo.LockedChannel == nil {
				service.FinishVideoSubmission(videoAttempt, true)
				videoAttempt = nil
				taskErr = failure
				lastDispatchedError = failure
				relayInfo.LastError = apiErr
				service.RecordPolicyFailure(c, channel.Id, apiErr, service.PolicyDecision{Action: "retry", Source: "media", Reason: "task_failed"})
				continue
			}
		}
		if taskErr == nil {
			diagnostics.attemptSucceeded(retryParam.AttemptIndex+1, result)
			break
		}

		if retryParam.Capacity != nil {
			service.ReleaseUndispatchedCapacity(c, relayInfo, false)
			var denied *service.ChannelModelCapacityError
			if errors.As(taskErr.Error, &denied) {
				service.FinishVideoSubmission(videoAttempt, false)
				videoAttempt = nil
				if relayInfo.LockedChannel != nil || !retryParam.RetryAfterCapacityDenial() {
					_ = channelCapacityAPIError(c, denied)
					break
				}
				if firstAttempt {
					delete(retryParam.AttemptedChannelIds, channel.Id)
				}
				taskErr = nil
				continue
			}
		}
		transient := taskErr.StatusCode >= 500 || taskErr.StatusCode == http.StatusTooManyRequests || taskErr.StatusCode == http.StatusRequestTimeout
		service.FinishVideoSubmission(videoAttempt, relayInfo.UpstreamRequestStarted && !taskErr.LocalError && transient)
		videoAttempt = nil
		taskAPIError := taskSubmissionAPIError(taskErr)
		relayInfo.LastError = taskAPIError
		remaining := retryParam.RemainingRetries()
		if relayInfo.LockedChannel != nil {
			// An origin task can never spend the fallback budget on another channel.
			remaining = retryParam.MaxRetries() - retryParam.AttemptIndex
		}
		decision := decideTaskRetry(c, taskErr, remaining)
		service.RecordPolicyFailure(c, channel.Id, taskAPIError, decision)
		if !taskErr.LocalError {
			lastDispatchedError = taskErr
			processChannelError(c,
				*types.NewChannelError(channel.Id, channel.Type, channel.Name, channel.ChannelInfo.IsMultiKey,
					common.GetContextKeyString(c, constant.ContextKeyChannelKey), channel.GetAutoBan()),
				taskAPIError,
				relayInfo)
		}

		willRetry := decision.Action == "retry"
		diagnostics.attemptFailed(retryParam.AttemptIndex+1, channel, taskErr, willRetry)
		if !willRetry {
			break
		}
	}

	useChannel := c.GetStringSlice("use_channel")
	if len(useChannel) > 1 {
		retryLogStr := common.LogText("retry: %s", strings.Trim(strings.Join(strings.Fields(fmt.Sprint(useChannel)), "->"), "[]"))
		logger.LogInfo(c, retryLogStr)
	}

	if taskErr != nil {
		if taskErr.LocalError && taskErr.Code != "request_cancelled" {
			channelID, logInfo := c.GetInt("channel_id"), relayInfo
			logStage := stage
			switch {
			case stage == "select_channel":
				// A failed retry selection has no channel or upstream of its own.
				service.ResetUpstreamResponseMetadata(c)
				channelID, logInfo = 0, nil
			case taskErr.Code == "model_price_error" || taskErr.Code == "plugin_usage_invalid":
				logStage = "billing_preparation"
			case stage == "submit":
				logStage = "task_validation"
			}
			service.RecordTaskValidationError(c, channelID, taskSubmissionAPIError(taskErr), logInfo, logStage)
		}
		diagnostics.failed(stage, "task_error", taskErr, false)
		return nil, taskErr
	}
	if result == nil {
		taskErr = service.TaskErrorWrapperLocal(errors.New("task submission returned no result"), "task_submit_failed", http.StatusInternalServerError)
		diagnostics.failed("submit", "missing_result", taskErr, false)
		return nil, taskErr
	}
	if requestErr := c.Request.Context().Err(); requestErr != nil {
		diagnostics.cancelled("before_reserve", retryParam.AttemptIndex+1)
		return nil, service.TaskErrorWrapperLocal(requestErr, "request_cancelled", http.StatusRequestTimeout)
	}

	// Reserve any submit-time upward billing adjustment before persistence.
	// This keeps insertion failures fully refundable while ensuring settlement
	// after the barrier normally has a zero positive delta. A relayed event
	// stream is billed even when this reserve fails: settlement then charges
	// past the available quota, as it does for any usage above its reservation.
	if relayInfo.Billing != nil {
		stage = "reserve"
		reserveQuota := result.Quota
		if relayInfo.GroupModelDiscountSnapshot != nil {
			reserveQuota = result.OriginalQuota
		}
		diagnostics.reserve("reserve_start", reserveQuota)
		if reserveErr := relayInfo.Billing.Reserve(reserveQuota); reserveErr != nil {
			common.SysError(common.LogText("reserve adjusted task billing error: %s", reserveErr.Error()))
			if !c.Writer.Written() {
				taskErr = service.TaskErrorWrapperLocal(errors.New("insufficient quota for adjusted task cost"), string(types.ErrorCodeInsufficientUserQuota), http.StatusForbidden)
				diagnostics.failed("reserve", "insufficient_quota", taskErr, false)
				return nil, taskErr
			}
		} else {
			diagnostics.reserve("reserve_complete", reserveQuota)
		}
	}
	if requestErr := c.Request.Context().Err(); requestErr != nil {
		diagnostics.cancelled("before_insert", retryParam.AttemptIndex+1)
		return nil, service.TaskErrorWrapperLocal(requestErr, "request_cancelled", http.StatusRequestTimeout)
	}

	stage = "insert"
	task := model.InitTask(result.Platform, relayInfo)
	task.PrivateData.VideoRouting = videoAttempt
	settlementKey := "task:" + relayInfo.PublicTaskID
	if request, exists := c.Get("task_request"); exists {
		task.Properties.RequestParameters = taskRequestParametersFromRequest(request)
	}
	task.PrivateData.Execution = service.TaskExecutionSnapshotFromContext(c)
	task.PrivateData.PendingSubmission = result.PendingSubmission
	if rule := retryParam.MediaRetry; rule != nil && (rule.OnFailure || result.PendingSubmission != nil || retryParam.AttemptIndex > 0) && !immediateTaskTerminal(result) && relayInfo.LockedChannel == nil && rule.MaxRetries > 0 {
		task.PrivateData.MediaRetry = mediaRetrySnapshot(c, retryParam, task)
	}
	task.PrivateData.UpstreamTaskID = result.UpstreamTaskID
	if result.PendingSubmission != nil {
		task.PrivateData.Key = relayInfo.ApiKey
	}
	task.PrivateData.BillingSource = relayInfo.BillingSource
	task.PrivateData.SubscriptionId = relayInfo.SubscriptionId
	task.PrivateData.TokenId = relayInfo.TokenId
	task.PrivateData.NodeName = common.NodeName
	task.PrivateData.BillingContext = &model.TaskBillingContext{
		ModelPrice:      relayInfo.PriceData.ModelPrice,
		GroupRatio:      relayInfo.PriceData.GroupRatioInfo.GroupRatio,
		ModelRatio:      relayInfo.PriceData.ModelRatio,
		OtherRatios:     relayInfo.PriceData.OtherRatios(),
		OriginModelName: relayInfo.OriginModelName,
		PerCallBilling:  common.StringsContains(constant.TaskPricePatches, relayInfo.OriginModelName) || relayInfo.PriceData.UsePrice,
		TieredSnapshot:  relayInfo.TieredBillingSnapshot,
		OriginalQuota:   result.OriginalQuota,
		ChargeState:     model.TaskChargeStatePrepared,
	}
	if relayInfo.GroupModelDiscountSnapshot != nil {
		snapshot := *relayInfo.GroupModelDiscountSnapshot
		task.PrivateData.BillingContext.GroupModelDiscountSnapshot = &snapshot
		task.PrivateData.BillingContext.DiscountSettlementID = settlementKey
	}
	task.Quota = 0
	task.Data = result.TaskData
	if len(result.PluginState) > 0 {
		task.PrivateData.PluginState = result.PluginState
	}
	task.Action = relayInfo.Action
	if immediate := result.Immediate; immediate != nil {
		task.PrivateData.Usage = immediate.Usage
		task.Usage = immediate.Usage
		task.Status = model.TaskStatus(immediate.Status)
		task.Progress = immediate.Progress
		if immediate.Status == model.TaskStatusSuccess || immediate.Status == model.TaskStatusFailure {
			task.FinishTime = time.Now().Unix()
		}
		if immediate.Status == model.TaskStatusFailure {
			task.FailReason = immediate.Reason
		}
		if immediate.Url != "" {
			task.PrivateData.ResultURL = immediate.Url
		} else if immediate.Status == model.TaskStatusSuccess {
			task.PrivateData.ResultURL = taskcommon.BuildProxyURL(task.TaskID)
		}
	}
	// A native submit route may declare retainResult: false. It applies only
	// to immediate terminal results: the client receives the complete response
	// once, the upstream snapshot is never persisted, and the task is not
	// retrievable afterwards. An asynchronous result on such a route keeps its
	// snapshot because polling and retrieval need it. The OpenAI Images
	// protocol delivers its images inline in the same HTTP response, so its
	// immediate results follow the same rule; an asynchronous image task is
	// expected there and is polled inside the request.
	var insertOmits []string
	immediateTerminal := immediateTaskTerminal(result)
	if pinnedValue, exists := c.Get(pluginruntime.ContextKeyPinnedRoute); exists {
		pinned, ok := pinnedValue.(pluginruntime.PinnedRoute)
		if ok && pinned.Route.RetainResult != nil && !*pinned.Route.RetainResult {
			if immediateTerminal {
				task.PrivateData.ResultDiscarded = true
				insertOmits = append(insertOmits, "data")
			} else {
				logger.LogWarn(c, common.LogText("task plugin route %s %s declares retainResult: false but returned an asynchronous result; retaining task %s", pinned.Route.Method, pinned.Route.Path, task.TaskID))
			}
		}
	}
	if pinnedValue, exists := c.Get(pluginruntime.ContextKeyPinnedEndpoint); exists && immediateTerminal {
		if pinned, ok := pinnedValue.(pluginruntime.PinnedEndpoint); ok && pinned.Protocol == pluginruntime.ProtocolOpenAIImage {
			task.PrivateData.ResultDiscarded = true
			insertOmits = append(insertOmits, "data")
		}
	}
	task.PrivateData.GrossProfit = result.CostSnapshot
	task.BindMultiKeyLease(c)
	task.FreezeTaskGrossProfit(result.Immediate)
	diagnostics.insertStart(task)
	if insertErr := task.InsertWithContext(c.Request.Context(), insertOmits...); insertErr != nil {
		common.SysError(common.LogText("insert task error: %s", insertErr.Error()))
		taskErr = service.TaskErrorWrapperLocal(errors.New("failed to persist task"), "task_insert_failed", http.StatusInternalServerError)
		diagnostics.failed("insert", "database_error", taskErr, false)
		// The client of a relayed event stream already holds the vendor's
		// work, so it is settled and logged without a task row.
		if c.Writer.Written() {
			decision, settleErr := service.SettleModelCharge(c, relayInfo, settlementKey, result.OriginalQuota, result.Quota)
			applyTaskSettlementDecision(task, decision, settleErr)
			if immediateTerminal {
				task.PromoteMultiKeyLease(c)
				task.FinishMultiKeyLease()
			}
			if settleErr != nil {
				common.SysError(common.LogText("settle task billing error: %s", settleErr.Error()))
				return nil, taskErr
			}
			if task.PrivateData.BillingContext.ChargeState == model.TaskChargeStateCharged {
				relayInfo.PriceData.Quota = task.Quota
				service.LogTaskConsumption(c, relayInfo, task, decision)
			}
		}
		return nil, taskErr
	}
	durable = true
	task.PromoteMultiKeyLease(c)
	stage = "settle"
	diagnostics.durable(task)
	diagnostics.settleStart(task, result.Quota)

	decision, settleErr := settlePersistedTaskSubmission(c, relayInfo, task, settlementKey, result.OriginalQuota, result.Quota)
	task.FinishMultiKeyLease()
	settlementStarted = decision.FundingStarted
	if settleErr != nil {
		if decision.AdmissionRefundSafe {
			durable = false
		}
		common.SysError("settle task billing error: " + settleErr.Error())
		taskErr = service.TaskErrorWrapperLocal(errors.New("failed to settle task billing"), "task_billing_settlement_failed", http.StatusInternalServerError)
		diagnostics.failed("settle", "billing_error", taskErr, true)
		return nil, taskErr
	}
	perfmetrics.RecordImmediateTaskResult(relayInfo, result.Immediate)
	if task.Status != model.TaskStatusFailure {
		service.MarkRequestPolicySuccess(c, nil)
	} else {
		policy.AddEvent(service.PolicyEvent{Decision: service.PolicyDecision{Action: "stop", Reason: "task_failed", Source: "upstream"}})
	}
	relayInfo.PriceData.Quota = task.Quota
	if task.PrivateData.BillingContext.ChargeState == model.TaskChargeStateCharged && !(retryParam.MediaRetry != nil && retryParam.MediaRetry.OnFailure && retryParam.MediaRetry.MaxRetries > 0 && task.Status == model.TaskStatusFailure) {
		service.LogTaskConsumption(c, relayInfo, task, decision)
	}
	diagnostics.complete(task, task.Quota)

	return &taskSubmissionOutcome{Result: result, Task: task, RelayInfo: relayInfo}, nil
}

func presentTaskSubmission(c *gin.Context, outcome *taskSubmissionOutcome) {
	diagnostics := newTaskPluginSubmitDiagnostics(c)
	// A native route that relayed the vendor's event stream has answered.
	if c.Writer.Written() {
		diagnostics.present(outcome.Task, "native_stream")
		return
	}
	otherRatios := outcome.RelayInfo.PriceData.OtherRatios()
	if otherRatios == nil {
		otherRatios = map[string]float64{}
	}
	if ratiosJSON, err := common.Marshal(otherRatios); err == nil {
		c.Header("X-New-Api-Other-Ratios", string(ratiosJSON))
	}
	if pinnedValue, exists := c.Get(pluginruntime.ContextKeyPinnedRoute); exists {
		if pinned, ok := pinnedValue.(pluginruntime.PinnedRoute); ok && pinned.Plugin != nil && pinned.Route.Render != "" {
			view, err := service.BuildTaskPluginView(outcome.Task)
			requestValue, _ := c.Get(pluginruntime.ContextKeyRouteRequest)
			requestContext, _ := requestValue.(pluginruntime.RouteRequestContext)
			if err == nil {
				viewValue, valueErr := taskPluginProtocolJSONValue(view)
				if valueErr == nil {
					if body, callErr := pinned.Route.CallHook(c.Request.Context(), pinned.Plugin.Engine, pinned.Route.Render, requestContext.JSValue(), viewValue); callErr == nil {
						body = service.AddWanTaskID(body, pinned.Plugin.Meta.Key, outcome.Task)
						if replyErr := middleware.WriteNativeReply(c, http.StatusOK, body); replyErr == nil {
							diagnostics.present(outcome.Task, "native_presenter")
							return
						} else {
							logger.LogError(c, common.LogText("task plugin native submit presenter failed: %s", replyErr.Error()))
						}
					} else {
						logger.LogError(c, common.LogText("task plugin native submit presenter failed: %s", callErr.Error()))
					}
				} else {
					logger.LogError(c, common.LogText("encode task plugin native submit view failed: %s", valueErr.Error()))
				}
			} else {
				logger.LogError(c, common.LogText("build task plugin native submit view failed: %s", err.Error()))
			}
		}
	}
	if pinnedValue, exists := c.Get(pluginruntime.ContextKeyPinnedEndpoint); exists {
		if pinned, ok := pinnedValue.(pluginruntime.PinnedEndpoint); ok && pinned.Protocol == "openai_video" && pinned.Operation.Name == "create" {
			diagnostics.present(outcome.Task, "openai_video_create")
			c.JSON(http.StatusOK, outcome.Task.ToOpenAIVideo())
			return
		}
	}
	createdAt := outcome.Task.CreatedAt
	if createdAt == 0 {
		createdAt = outcome.Task.SubmitTime
	}
	diagnostics.present(outcome.Task, "host_fallback")
	body := map[string]any{
		"id":         outcome.Task.TaskID,
		"task_id":    outcome.Task.TaskID,
		"status":     "queued",
		"model":      outcome.RelayInfo.OriginModelName,
		"created_at": createdAt,
	}
	c.JSON(http.StatusOK, service.AddWanTaskID(body, string(outcome.Task.Platform), outcome.Task))
}

func respondTaskSubmissionError(c *gin.Context, taskErr *taskdto.TaskError) {
	service.RecordRequestPolicyTermination(c, taskSubmissionAPIError(taskErr))
	newTaskPluginSubmitDiagnostics(c).presentError(taskErr)
	// The client of a relayed event stream already has the vendor's events,
	// including any error event; nothing can follow them.
	if c.Writer.Written() {
		return
	}
	if middleware.RespondTaskPluginError(c, taskErr) {
		return
	}
	respondTaskError(c, taskErr)
}

func settlePersistedTaskSubmission(
	c *gin.Context,
	relayInfo *relaycommon.RelayInfo,
	task *model.Task,
	settlementKey string,
	originalQuota int,
	intendedQuota int,
) (service.GroupModelDiscountDecision, error) {
	if task == nil || task.PrivateData.BillingContext == nil {
		return service.GroupModelDiscountDecision{}, errors.New("persisted task billing context is missing")
	}
	if originalQuota < 0 || intendedQuota < 0 {
		return service.GroupModelDiscountDecision{
			AdmissionRefundSafe: true,
			RequestID:           settlementKey,
			OriginalQuota:       originalQuota,
			ChargedQuota:        intendedQuota,
		}, fmt.Errorf("task billing quota cannot be negative: original=%d intended=%d", originalQuota, intendedQuota)
	}
	billingContext := task.PrivateData.BillingContext
	isFixedGroupRatio := relayInfo != nil && relayInfo.GroupModelDiscountSnapshot == nil
	if isFixedGroupRatio {
		decision := service.GroupModelDiscountDecision{
			RequestID:     settlementKey,
			OriginalQuota: originalQuota,
			ChargedQuota:  intendedQuota,
		}
		if billingContext.ChargeState == model.TaskChargeStatePendingReconcile {
			decision.RequiresReconciliation = true
			return decision, errors.New("fixed task billing requires manual reconciliation")
		}

		previousOriginalQuota := billingContext.OriginalQuota
		previousNetQuota := billingContext.NetQuota
		previousPendingNetQuota := billingContext.PendingNetQuota
		previousChargeState := billingContext.ChargeState
		billingContext.OriginalQuota = originalQuota
		billingContext.NetQuota = intendedQuota
		billingContext.PendingNetQuota = intendedQuota
		billingContext.ChargeState = model.TaskChargeStatePendingReconcile
		if updateErr := task.UpdateBillingState(); updateErr != nil {
			billingContext.OriginalQuota = previousOriginalQuota
			billingContext.NetQuota = previousNetQuota
			billingContext.PendingNetQuota = previousPendingNetQuota
			billingContext.ChargeState = previousChargeState
			decision.AdmissionRefundSafe = true
			return decision, fmt.Errorf("persist pending fixed task billing intent: %w", updateErr)
		}

		decision, settleErr := service.SettleModelCharge(c, relayInfo, settlementKey, originalQuota, intendedQuota)
		if settleErr != nil || decision.RequiresReconciliation {
			task.Quota = 0
			billingContext.NetQuota = intendedQuota
			billingContext.PendingNetQuota = intendedQuota
			billingContext.ChargeState = model.TaskChargeStatePendingReconcile
			return decision, settleErr
		}

		task.Quota = decision.ChargedQuota
		billingContext.NetQuota = decision.ChargedQuota
		billingContext.PendingNetQuota = 0
		billingContext.ChargeState = model.TaskChargeStateCharged
		confirmed, updateErr := task.ConfirmBillingState()
		if updateErr != nil {
			task.Quota = 0
			billingContext.NetQuota = intendedQuota
			billingContext.PendingNetQuota = intendedQuota
			billingContext.ChargeState = model.TaskChargeStatePendingReconcile
			return decision, fmt.Errorf("persist fixed task billing state: %w", updateErr)
		}
		if !confirmed {
			task.Quota = 0
			billingContext.NetQuota = intendedQuota
			billingContext.PendingNetQuota = intendedQuota
			billingContext.ChargeState = model.TaskChargeStatePendingReconcile
			return decision, errors.New("fixed task billing state was claimed by another owner")
		}
		return decision, nil
	}

	decision, settleErr := service.SettleModelCharge(c, relayInfo, settlementKey, originalQuota, intendedQuota)
	applyTaskSettlementDecision(task, decision, settleErr)
	if billingContext.ChargeState == model.TaskChargeStatePendingReconcile {
		if updateErr := task.UpdateBillingState(); updateErr != nil {
			return decision, fmt.Errorf("persist task billing state: %w", updateErr)
		}
		return decision, settleErr
	}

	confirmed, updateErr := task.ConfirmBillingState()
	if updateErr != nil {
		if settleErr == nil && decision.Applied && !decision.Reused &&
			billingContext.ChargeState == model.TaskChargeStateCharged {
			handoffErr := task.MarkBillingRecoveryPending()
			if handoffErr != nil {
				manualErr := model.MarkGroupModelDiscountPendingReconcile(
					decision.RequestID,
					model.GroupModelDiscountPendingActionUnknownManual,
				)
				return decision, errors.Join(
					fmt.Errorf("persist task billing state: %w", updateErr),
					fmt.Errorf("persist task billing recovery handoff: %w", handoffErr),
					manualErr,
				)
			}
		}
		return decision, fmt.Errorf("persist task billing state: %w", updateErr)
	}
	if !confirmed {
		return decision, errors.New("task billing state was claimed by another owner")
	}
	return decision, settleErr
}

// applyTaskSettlementDecision records the durable task-side evidence for a
// settlement attempt. An error from the funding/settlement boundary is always
// ambiguous: only an error-free replay may clear the fresh task's markers.
func applyTaskSettlementDecision(task *model.Task, decision service.GroupModelDiscountDecision, settleErr error) {
	if task == nil || task.PrivateData.BillingContext == nil {
		return
	}
	billingContext := task.PrivateData.BillingContext
	if settleErr != nil && decision.AdmissionRefundSafe && !decision.Applied && billingContext.DiscountSettlementID != "" {
		task.Quota = 0
		billingContext.NetQuota = 0
		billingContext.DiscountSettlementID = ""
		billingContext.ChargeState = model.TaskChargeStateUncharged
		return
	}
	billingContext.NetQuota = decision.ChargedQuota
	task.Quota = decision.ChargedQuota
	if decision.Applied {
		billingContext.DiscountSettlementID = decision.RequestID
	}

	switch {
	case settleErr != nil || decision.RequiresReconciliation:
		billingContext.ChargeState = model.TaskChargeStatePendingReconcile
	case decision.Reused:
		task.Quota = 0
		billingContext.NetQuota = 0
		billingContext.DiscountSettlementID = ""
		billingContext.ChargeState = model.TaskChargeStateReused
	default:
		billingContext.ChargeState = model.TaskChargeStateCharged
	}
}

func refundTaskBillingOnFailure(c *gin.Context, relayInfo *relaycommon.RelayInfo, taskErr *taskdto.TaskError, settlementStarted bool) {
	if taskErr == nil || settlementStarted || relayInfo == nil || relayInfo.Billing == nil {
		return
	}
	relayInfo.Billing.Refund(c)
}

// respondTaskError 统一输出 Task 错误响应（含 429 限流提示改写）
func respondTaskError(c *gin.Context, taskErr *taskdto.TaskError) {
	if taskErr.StatusCode == http.StatusTooManyRequests {
		taskErr.Message = i18n.T(c, i18n.MsgRelayGroupUpstreamSaturated)
	}
	if common.GetContextKeyString(c, constant.ContextKeyTaskResponseFormat) == constant.TaskResponseFormatMiniMaxVideoV2 {
		clientError := service.TaskErrorForClientWithSeparateRequestID(c, taskErr)
		c.JSON(taskErr.StatusCode, middleware.MiniMaxVideoV2ErrorPayload(
			taskErr.StatusCode,
			clientError.Code,
			clientError.Message,
			c.GetString(common.RequestIdKey),
		))
		return
	}
	clientError := service.TaskErrorForClient(c, taskErr)
	c.JSON(taskErr.StatusCode, clientError)
}

// taskSubmissionAPIError adapts a task error for the shared relay error paths.
// TaskError.Error is nil for many local rejections, so fall back to the message.
func taskSubmissionAPIError(taskErr *taskdto.TaskError) *types.NewAPIError {
	err := taskErr.Error
	if err == nil {
		err = errors.New(taskErr.Message)
	}
	if taskErr.LocalError {
		return types.NewErrorWithStatusCode(err, types.ErrorCode(taskErr.Code), taskErr.StatusCode, types.ErrOptionWithSkipRetry())
	}
	return types.NewOpenAIError(err, types.ErrorCodeBadResponseStatusCode, taskErr.StatusCode)
}

// decideTaskRetry is the single retry decision for task submissions. The
// reason is recorded in the request policy decision events of the log details.
func decideTaskRetry(c *gin.Context, taskErr *taskdto.TaskError, retryTimes int) service.PolicyDecision {
	stop := service.PolicyDecision{Action: "stop", Source: "system"}
	retry := service.PolicyDecision{Action: "retry", Reason: "retry_status_matched", Source: "system"}
	limit, overridden := service.ChannelRetryOverride(c)
	budgetSource := "global"
	if overridden {
		budgetSource, retry.Source = "user_channel", "user_channel"
	}
	switch {
	case taskErr == nil:
		stop.Reason = "request_completed"
	case taskErr.NoRetry:
		stop.Reason = "task_accepted"
	case service.ShouldSkipRetryAfterChannelAffinityFailure(c):
		stop.Reason, stop.Source = "strict_session", "session_rule"
		if source := service.RequestPolicy(c).SessionModeSource; source != "" {
			stop.Source = source
		}
	case overridden && limit == 0:
		stop.Reason, stop.Source = "retry_disabled", budgetSource
	case retryTimes <= 0:
		stop.Reason, stop.Source = "attempt_budget_exhausted", budgetSource
	case service.GetChannelConstraints(c).SuppressesRetry():
		stop.Reason, stop.Source = "pinned_channel", "channel_constraint"
	case service.MediaRetryPolicy(c) != nil:
		if taskErr.LocalError {
			stop.Reason = "local_rejection"
			return stop
		}
		return service.MediaRetryDecision(service.MediaRetryPolicy(c), taskErr.StatusCode, retryTimes)
	case taskErr.StatusCode == http.StatusTooManyRequests, taskErr.StatusCode == 307:
		return retry
	case taskErr.StatusCode/100 == 5:
		// 超时不重试
		if operation_setting.IsAlwaysSkipRetryStatusCode(taskErr.StatusCode) {
			stop.Reason = "system_retry_exclusion"
			break
		}
		return retry
	case taskErr.StatusCode == http.StatusBadRequest, taskErr.StatusCode == 408:
		// azure处理超时不重试
		stop.Reason = "status_not_retryable"
	case taskErr.LocalError:
		stop.Reason = "local_rejection"
	case taskErr.StatusCode/100 == 2:
		stop.Reason = "system_retry_exclusion"
	default:
		return retry
	}
	return stop
}
