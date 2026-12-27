package relay

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/logger"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/gin-gonic/gin"
	"github.com/samber/lo"
)

// PrepareRequestBilling estimates and reserves one request's charge. Transports
// provide the current request body through BodyStorage or BillingRequestInput;
// channel retries retain the resulting billing session and pricing snapshot.
func PrepareRequestBilling(c *gin.Context, info *relaycommon.RelayInfo) *types.NewAPIError {
	if err := estimateRequestBilling(c, info); err != nil {
		return err
	}
	if info.PriceData.FreeModel {
		logger.LogInfo(c, common.LogText("model %s is free, skipping pre-consume", info.OriginModelName))
		return nil
	}
	return service.PreConsumeBilling(c, info.PriceData.QuotaToPreConsume, info)
}

// RepriceNormalizedRequest refreshes every input-derived value, including
// expression probes and image quantities. The existing billing session retains
// its original reservation until selected-group admission reconciles the delta.
func RepriceNormalizedRequest(c *gin.Context, info *relaycommon.RelayInfo) *types.NewAPIError {
	info.TieredBillingSnapshot = nil
	info.BillingRequestInput = nil
	info.BillingImageCount = nil
	info.ImageRequestCount = 0
	return estimateRequestBilling(c, info)
}

func estimateRequestBilling(c *gin.Context, info *relaycommon.RelayInfo) *types.NewAPIError {
	needSensitiveCheck := setting.ShouldCheckPromptSensitive()
	needCountToken := constant.CountToken || service.ResolveModelRequestTPMLimit(c) > 0
	meta := &types.TokenCountMeta{TokenType: types.TokenTypeTokenizer}
	if info.Request != nil && (needSensitiveCheck || needCountToken) {
		meta = info.Request.GetTokenCountMeta()
	} else {
		// Avoid building CombineText when only the pricing quantities are needed.
		switch request := info.Request.(type) {
		case *dto.GeneralOpenAIRequest:
			meta.MaxTokens = int(max(lo.FromPtr(request.MaxTokens), lo.FromPtr(request.MaxCompletionTokens)))
		case *dto.OpenAIResponsesRequest:
			meta.MaxTokens = int(lo.FromPtr(request.MaxOutputTokens))
		case *dto.ClaudeRequest:
			meta.MaxTokens = int(lo.FromPtr(request.MaxTokens))
		case *dto.ImageRequest:
			meta = request.GetTokenCountMeta()
		}
	}

	if needSensitiveCheck && meta != nil {
		if contains, words := service.CheckSensitiveText(meta.CombineText); contains {
			service.RequestPolicy(c).AddEvent(service.PolicyEvent{ErrorCode: string(types.ErrorCodeSensitiveWordsDetected), ErrorSource: "local", Decision: service.PolicyDecision{Action: "stop", Reason: "local_rejection", Source: "global"}, Health: "unchanged"})
			message := fmt.Sprintf("user sensitive words detected: %s", strings.Join(words, ", "))
			logger.LogWarn(c, message)
			return types.NewError(errors.New(message), types.ErrorCodeSensitiveWordsDetected)
		}
	}

	tokens := 0
	if needCountToken {
		var err error
		tokens, err = service.CountRequestToken(c, meta, info)
		if err != nil {
			return service.TokenCountAPIError(err)
		}
	}
	info.SetEstimatePromptTokens(tokens)

	_, err := helper.ModelPriceHelper(c, info, tokens, meta)
	if err != nil {
		return types.NewError(err, types.ErrorCodeModelPriceError, types.ErrOptionWithStatusCode(http.StatusBadRequest))
	}
	return nil
}

// PrepareSelectedGroupBilling reprices auto-group attempts when their public
// unit price changes, then uses the existing reservation and refund lifecycle.
func PrepareSelectedGroupBilling(c *gin.Context, info *relaycommon.RelayInfo) *types.NewAPIError {
	prices := info.CaptureGroupModelPrices()
	if info.GroupPriceGroup != info.UsingGroup && (len(prices[info.GroupPriceGroup]) != 0 || len(prices[info.UsingGroup]) != 0) {
		meta := &types.TokenCountMeta{}
		if request, ok := info.Request.(*dto.ImageRequest); ok {
			meta = request.GetTokenCountMeta()
		}
		info.TieredBillingSnapshot = nil
		if _, err := helper.ModelPriceHelper(c, info, info.GetEstimatePromptTokens(), meta); err != nil {
			return types.NewErrorWithStatusCode(err, types.ErrorCodeModelPriceError, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
		}
	}
	return service.PrepareTieredBillingForSelectedGroup(c, info)
}

// RefundFailedRequestBilling settles dispatched text requests canceled by the
// client from local input usage, and refunds other final failures.
func RefundFailedRequestBilling(c *gin.Context, info *relaycommon.RelayInfo, apiErr *types.NewAPIError) *types.NewAPIError {
	if apiErr == nil {
		return nil
	}
	apiErr = service.NormalizeViolationFeeError(apiErr)
	if info.ClientGoneInputBilled {
		return apiErr
	}
	if apiErr.GetErrorCode() == types.ErrorCodeClientGone && info.UpstreamRequestStarted &&
		!info.StreamStatus.ResponseFailed() {
		switch info.Request.(type) {
		case *dto.GeneralOpenAIRequest, *dto.OpenAIResponsesRequest, *dto.OpenAIResponsesCompactionRequest,
			*dto.ClaudeRequest, *dto.GeminiChatRequest:
			// No usable usage reached the normal settlement path. Keep the
			// input estimate only; cancellation cannot establish output usage.
			promptTokens := info.GetEstimatePromptTokens()
			if promptTokens == 0 {
				var err error
				promptTokens, err = service.CountRequestToken(c, info.Request.GetTokenCountMeta(), info)
				if err != nil {
					logger.LogError(c, "count canceled request input tokens: "+err.Error())
					break
				}
			}
			usage := service.ResponseText2Usage(c, "", info.GetUpstreamModelName(), promptTokens)
			if info.StreamStatus == nil {
				info.StreamStatus = relaycommon.NewStreamStatus()
			}
			info.StreamStatus.SetClientGone(apiErr)
			// PostTextConsumeQuota owns settlement and reports ambiguous billing
			// failures. Do not subsequently refund or repeat that operation.
			info.ClientGoneInputBilled = true
			service.PostTextConsumeQuota(c, info, usage, nil)
			return apiErr
		}
	}
	if info.Billing != nil {
		info.Billing.Refund(c)
	}
	service.ChargeViolationFeeIfNeeded(c, info, apiErr)
	return apiErr
}
