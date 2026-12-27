package relay

import (
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/logger"
	relaychannel "github.com/QuantumNous/new-api/relay/channel"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/model_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/samber/lo"

	"github.com/gin-gonic/gin"
)

func TextHelper(c *gin.Context, info *relaycommon.RelayInfo) (newAPIError *types.NewAPIError) {
	info.InitChannelMeta(c)

	textReq, ok := info.Request.(*dto.GeneralOpenAIRequest)
	if !ok {
		return types.NewErrorWithStatusCode(fmt.Errorf("invalid request type, expected dto.GeneralOpenAIRequest, got %T", info.Request), types.ErrorCodeInvalidRequest, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
	}

	passThroughGlobal := model_setting.GetGlobalSettings().PassThroughRequestEnabled
	useResponses := info.RelayMode == relayconstant.RelayModeChatCompletions &&
		!passThroughGlobal &&
		!info.ChannelSetting.PassThroughBodyEnabled &&
		service.ShouldChatCompletionsUseResponsesGlobal(info.ChannelId, info.ChannelType, info.OriginModelName)
	request, err := cloneTextRequestForAttempt(textReq, info, useResponses)
	if err != nil {
		return types.NewError(fmt.Errorf("failed to copy request to GeneralOpenAIRequest: %w", err), types.ErrorCodeInvalidRequest, types.ErrOptionWithSkipRetry())
	}

	if request.WebSearchOptions != nil {
		c.Set("chat_completion_web_search_context_size", request.WebSearchOptions.SearchContextSize)
	}

	err = helper.ModelMappedHelper(c, info, request)
	if err != nil {
		return types.NewError(err, types.ErrorCodeChannelModelMappedError, types.ErrOptionWithSkipRetry())
	}
	if err := helper.ApplyReasoningModelSuffix(c, info, request); err != nil {
		return newConvertRequestFailedError(c, info, err)
	}

	includeUsage := true
	// 判断用户是否需要返回使用情况
	if request.StreamOptions != nil {
		includeUsage = request.StreamOptions.IncludeUsage
	}

	// 如果不支持StreamOptions，将StreamOptions设置为nil
	if !info.SupportStreamOptions || !lo.FromPtrOr(request.Stream, false) {
		request.StreamOptions = nil
	} else {
		// 如果支持StreamOptions，且请求中没有设置StreamOptions，根据配置文件设置StreamOptions
		if constant.ForceStreamOption {
			request.StreamOptions = &dto.StreamOptions{
				IncludeUsage: true,
			}
		}
	}

	info.ShouldIncludeUsage = includeUsage
	if info.RelayMode == relayconstant.RelayModeChatCompletions && info.RelayFormat == types.RelayFormatOpenAI {
		defer helper.ConfigureChatStreamUsage(c, includeUsage, info.UserSetting)()
	}

	if err := checkPassThroughPolicy(c, info); err != nil {
		return newAPIErrorFromRequestPolicy(err)
	}

	adaptor := GetAdaptor(info.ApiType)
	if adaptor == nil {
		return types.NewError(fmt.Errorf("invalid api type: %d", info.ApiType), types.ErrorCodeInvalidApiType, types.ErrOptionWithSkipRetry())
	}
	adaptor.Init(info)
	chatCompletionsOnly := relaychannel.IsChatCompletionsOnly(adaptor)

	if useResponses && !chatCompletionsOnly {
		applySystemPromptIfNeeded(c, info, request)
		usage, newApiErr := textRequestViaResponses(c, info, adaptor, request)
		if newApiErr != nil && !canSettleDisconnectedStream(info, usage, newApiErr) {
			return newApiErr
		}

		var containAudioTokens = usage.CompletionTokenDetails.AudioTokens > 0 || usage.PromptTokensDetails.AudioTokens > 0
		var containsAudioRatios = ratio_setting.ContainsAudioRatio(info.OriginModelName) || ratio_setting.ContainsAudioCompletionRatio(info.OriginModelName)

		if containAudioTokens && containsAudioRatios {
			service.PostAudioConsumeQuota(c, info, usage, nil)
		} else {
			service.PostTextConsumeQuota(c, info, usage, nil)
		}
		return nil
	}

	var requestBody io.Reader

	if passThroughGlobal || info.ChannelSetting.PassThroughBodyEnabled {
		if _, needsConversion := adaptor.(relaychannel.FinalOutboundRequestPreparer); needsConversion && info.UsesParameterPolicyV2() {
			return incompatiblePassThroughPolicy(info)
		}
		storage, err := common.GetBodyStorage(c)
		if err != nil {
			return types.NewErrorWithStatusCode(err, types.ErrorCodeReadRequestBodyFailed, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
		}
		if common.DebugEnabled && !info.UsesParameterPolicyV2() {
			if debugBytes, bErr := storage.Bytes(); bErr == nil {
				logger.LogDebug(c, "requestBody: %s", debugBytes)
			}
		}
		requestBody = common.NewReplayableBodyReader(storage)
	} else {
		convertedRequest, err := adaptor.ConvertOpenAIRequest(c, info, request)
		if err != nil {
			return newConvertRequestFailedError(c, info, err)
		}
		relaycommon.AppendRequestConversionFromRequest(info, convertedRequest)

		if req, ok := convertedRequest.(*dto.GeneralOpenAIRequest); ok {
			applySystemPromptIfNeeded(c, info, req)
		}

		if preparer, ok := adaptor.(relaychannel.FinalOutboundRequestPreparer); ok {
			convertedRequest, err = preparer.PrepareFinalOutboundRequest(c, info, convertedRequest)
			if err != nil {
				return types.NewError(err, types.ErrorCodeConvertRequestFailed, types.ErrOptionWithSkipRetry())
			}
		}
		jsonData, buildBody, err := relaycommon.MarshalChatRequest(c, info, convertedRequest)
		if err != nil {
			return types.NewError(err, types.ErrorCodeJsonMarshalFailed, types.ErrOptionWithSkipRetry())
		}

		// remove disabled fields for OpenAI API
		jsonData, err = relaycommon.RemoveDisabledFields(jsonData, info.ChannelOtherSettings, info.ChannelSetting.PassThroughBodyEnabled)
		if err != nil {
			return types.NewError(err, types.ErrorCodeConvertRequestFailed, types.ErrOptionWithSkipRetry())
		}

		jsonData, err = relaycommon.ApplyRequestPoliciesWithRelayInfo(jsonData, info, service.NewParameterMediaTransformer(c, info))
		if err != nil {
			return newAPIErrorFromRequestPolicy(err)
		}

		if info.ShouldLogRequestBody() {
			logger.LogDebug(c, "text request body: %s", jsonData)
		}

		body, closer, err := buildBody(jsonData)
		if err != nil {
			return types.NewError(err, types.ErrorCodeConvertRequestFailed, types.ErrOptionWithSkipRetry())
		}
		defer closer.Close()
		jsonData = nil
		requestBody = body
	}

	var httpResp *http.Response
	deferred, custom := adaptor.(relaychannel.CapacityAdmissionDeferrer)
	if !custom || !deferred.DeferChannelModelCapacityAdmission() {
		if capacityErr := admitFinalChannelModelCapacity(c, info, requestBody); capacityErr != nil {
			return capacityErr
		}
	}

	resp, err := adaptor.DoRequest(c, info, requestBody)
	if err != nil {
		return types.NewOpenAIError(err, types.ErrorCodeDoRequestFailed, http.StatusInternalServerError)
	}

	statusCodeMappingStr := c.GetString("status_code_mapping")

	if resp != nil {
		httpResp = resp.(*http.Response)
		info.SetAttemptHTTPStatus(httpResp.StatusCode)
		info.IsStream = info.IsStream || strings.HasPrefix(httpResp.Header.Get("Content-Type"), "text/event-stream")
		if httpResp.StatusCode != http.StatusOK {
			newApiErr := service.RelayErrorHandler(c.Request.Context(), httpResp, false)
			newApiErr = relaychannel.NormalizeUpstreamError(adaptor, newApiErr)
			// reset status code 重置状态码
			service.ResetStatusCode(newApiErr, statusCodeMappingStr)
			return newApiErr
		}
	}

	usage, newApiErr := adaptor.DoResponse(c, httpResp, info)
	if newApiErr == nil && info.IsStream &&
		(info.StreamStatus == nil || info.StreamStatus.IsNormalEnd() && !info.StreamStatus.HasErrors()) {
		if err := helper.FinishBufferedChatStream(c); err != nil {
			if !helper.IsDownstreamWriteError(err) {
				return types.NewOpenAIError(err, types.ErrorCodeBadResponseBody, http.StatusBadGateway, types.ErrOptionWithSkipRetry())
			}
			if info.StreamStatus != nil {
				info.StreamStatus.SetClientGone(err)
			}
			newApiErr = types.NewClientGoneError(err)
		}
	}
	if newApiErr != nil {
		if newApiErr.GetErrorCode() != types.ErrorCodeClientGone {
			service.ResetStatusCode(newApiErr, statusCodeMappingStr)
			return newApiErr
		}
		// A disconnected client does not erase observed upstream usage. Settle
		// through the same billing session; a settled session cannot be refunded.
		partialUsage, ok := usage.(*dto.Usage)
		if !ok || !canSettleDisconnectedStream(info, partialUsage, newApiErr) {
			return newApiErr
		}
	}

	var containAudioTokens = usage.(*dto.Usage).CompletionTokenDetails.AudioTokens > 0 || usage.(*dto.Usage).PromptTokensDetails.AudioTokens > 0
	var containsAudioRatios = ratio_setting.ContainsAudioRatio(info.OriginModelName) || ratio_setting.ContainsAudioCompletionRatio(info.OriginModelName)

	if containAudioTokens && containsAudioRatios {
		service.PostAudioConsumeQuota(c, info, usage.(*dto.Usage), nil)
	} else {
		service.PostTextConsumeQuota(c, info, usage.(*dto.Usage), nil)
	}
	// The consume log already records client_gone, just as scanner-side
	// cancellation does. Do not add a second channel-error log after settlement.
	return nil
}

// The native OpenAI Chat adaptor replaces top-level fields and message entries;
// nested content, tool definitions and raw JSON are read-only until encoding.
// Keep those payloads shared, while isolating the fields changed by an attempt.
// Other adaptors and protocol conversions retain a fully independent request.
func cloneTextRequestForAttempt(request *dto.GeneralOpenAIRequest, info *relaycommon.RelayInfo, useResponses bool) (*dto.GeneralOpenAIRequest, error) {
	if request == nil || info == nil || info.ChannelMeta == nil ||
		info.ChannelType != constant.ChannelTypeOpenAI || info.ApiType != constant.APITypeOpenAI ||
		info.RelayMode != relayconstant.RelayModeChatCompletions || useResponses {
		return common.DeepCopy(request)
	}
	clone := *request
	clone.Messages = slices.Clone(request.Messages)
	return &clone, nil
}

// canSettleDisconnectedStream accepts observed usage only for a downstream
// disconnect. Provider failures retain their existing error settlement policy.
func canSettleDisconnectedStream(info *relaycommon.RelayInfo, usage *dto.Usage, apiErr *types.NewAPIError) bool {
	if apiErr == nil || apiErr.GetErrorCode() != types.ErrorCodeClientGone ||
		!info.IsStream || info.StreamStatus == nil || info.StreamStatus.ResponseFailed() {
		return false
	}
	reason, _ := info.StreamStatus.End()
	return reason == relaycommon.StreamEndReasonClientGone && service.ValidUsage(usage)
}
