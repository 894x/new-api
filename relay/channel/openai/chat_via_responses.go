package openai

import (
	"bufio"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/relayconvert"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"

	"github.com/gin-gonic/gin"
)

func OaiResponsesToChatHandler(c *gin.Context, info *relaycommon.RelayInfo, resp *http.Response) (*dto.Usage, *types.NewAPIError) {
	syntheticStream := info != nil && info.IsStream
	if syntheticStream {
		info.StreamStatus = relaycommon.NewStreamStatus()
	}
	if resp == nil || resp.Body == nil {
		handlerErr := types.NewOpenAIError(fmt.Errorf("invalid response"), types.ErrorCodeBadResponse, http.StatusBadGateway)
		if syntheticStream {
			info.StreamStatus.SetEndReason(relaycommon.StreamEndReasonScannerErr, handlerErr)
		}
		return nil, handlerErr
	}

	defer service.CloseResponseBodyGracefully(resp)

	var responsesResp dto.OpenAIResponsesResponse
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		handlerErr := types.NewOpenAIError(err, types.ErrorCodeReadResponseBodyFailed, http.StatusBadGateway)
		if syntheticStream {
			info.StreamStatus.SetEndReason(relaycommon.StreamEndReasonScannerErr, handlerErr)
		}
		return nil, handlerErr
	}
	if helper.IsNullJSONStreamEvent(string(body)) {
		handlerErr := types.NewOpenAIError(helper.ErrNullJSONStreamEvent, types.ErrorCodeBadResponseBody, http.StatusBadGateway)
		if syntheticStream {
			info.StreamStatus.SetEndReason(relaycommon.StreamEndReasonScannerErr, handlerErr)
		}
		return nil, handlerErr
	}

	if err := common.Unmarshal(body, &responsesResp); err != nil {
		handlerErr := types.NewOpenAIError(err, types.ErrorCodeBadResponseBody, http.StatusBadGateway)
		if syntheticStream {
			info.StreamStatus.SetEndReason(relaycommon.StreamEndReasonScannerErr, handlerErr)
		}
		return nil, handlerErr
	}

	if oaiError := responsesResp.GetOpenAIError(); oaiError != nil && oaiError.IsPresent() {
		handlerErr := newResponsesStreamError(string(body), resp.StatusCode)
		if syntheticStream {
			info.StreamStatus.SetEndReason(relaycommon.StreamEndReasonHandlerStop, handlerErr)
		}
		return nil, handlerErr
	}
	if syntheticStream {
		// This compatibility path received a complete JSON response for a client
		// stream request. Reading and validating that body is the first moment at
		// which upstream output can be known. Capture it before local conversion,
		// fallback token counting, serialization, or any downstream write.
		info.SetFirstResponseTime()
		info.RecordAttemptVisibleText(service.ExtractOutputTextFromResponses(&responsesResp))
	}

	info.ObserveResponseModel(responsesResp.Model)
	responseValue, usage, err := convertResponsesResponseForClient(c, info, &responsesResp)
	if err != nil {
		return nil, types.NewOpenAIError(err, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
	}
	responseBody, err := common.Marshal(responseValue)
	if err != nil {
		return nil, types.NewOpenAIError(err, types.ErrorCodeJsonMarshalFailed, http.StatusInternalServerError)
	}
	responseBody, err = helper.SanitizeResponseBody(responseBody, info.RelayFormat, c)
	if err != nil {
		return nil, types.NewError(err, types.ErrorCodeBadResponseBody)
	}
	responseBody, err = common.RewriteResponseModel(c, responseBody)
	if err != nil {
		return nil, types.NewError(err, types.ErrorCodeBadResponseBody)
	}

	for key, values := range resp.Header {
		if !service.ShouldCopyUpstreamHeader(c, key, values) || len(values) == 0 {
			continue
		}
		c.Writer.Header().Set(key, values[0])
	}
	c.Writer.Header().Set("Content-Length", fmt.Sprintf("%d", len(responseBody)))
	c.Writer.WriteHeader(resp.StatusCode)
	helper.ExtendWriteDeadline(c)
	if _, err := c.Writer.Write(responseBody); err != nil {
		if syntheticStream {
			info.StreamStatus.SetClientGone(err)
		}
		return nil, types.NewError(err, types.ErrorCodeBadResponseBody, types.ErrOptionWithSkipRetry())
	}
	if err := http.NewResponseController(c.Writer).Flush(); err != nil {
		if syntheticStream {
			info.StreamStatus.SetClientGone(err)
		}
		return nil, types.NewError(err, types.ErrorCodeBadResponseBody, types.ErrOptionWithSkipRetry())
	}
	if syntheticStream {
		info.StreamStatus.SetEndReason(relaycommon.StreamEndReasonDone, nil)
	}
	return usage, nil
}

func OaiResponsesToChatBufferedStreamHandler(c *gin.Context, info *relaycommon.RelayInfo, resp *http.Response) (*dto.Usage, *types.NewAPIError) {
	if resp == nil || resp.Body == nil {
		return nil, types.NewOpenAIError(fmt.Errorf("invalid response"), types.ErrorCodeBadResponse, http.StatusInternalServerError)
	}
	defer service.CloseResponseBodyGracefully(resp)

	info.StreamStatus = relaycommon.NewStreamStatus()
	info.StreamStatus.RequireTerminal()
	accumulator := relayconvert.NewResponsesBufferedAccumulator()
	var finalResponse *dto.OpenAIResponsesResponse
	var streamErr *types.NewAPIError

	scanner := helper.NewStreamScanner(resp.Body)
	scanner.Split(bufio.ScanLines)
	for scanner.Scan() {
		line := scanner.Text()
		if len(line) < 6 || line[:5] != "data:" {
			continue
		}
		data := line[5:]
		data = strings.TrimSpace(data)
		if data == "" || data == "[DONE]" {
			if data == "[DONE]" {
				break
			}
			continue
		}
		if helper.IsNullJSONStreamEvent(data) {
			streamErr = types.NewOpenAIError(helper.ErrNullJSONStreamEvent, types.ErrorCodeBadResponseBody, http.StatusBadGateway)
			break
		}

		var streamResp dto.ResponsesStreamResponse
		if err := common.UnmarshalJsonStr(data, &streamResp); err != nil {
			logger.LogError(c, common.LogText("failed to unmarshal buffered responses stream event: %s", err.Error()))
			streamErr = types.NewOpenAIError(err, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
			break
		}
		if streamResp.Response != nil {
			info.ObserveResponseModel(streamResp.Response.Model)
		}
		service.ObserveResponsesOutcome(info, &streamResp)
		accumulator.ProcessEvent(&streamResp)
		switch streamResp.Type {
		case "response.completed", "response.done", "response.incomplete":
			finalResponse = streamResp.Response
			if streamResp.Type == "response.incomplete" {
				if finalResponse == nil {
					finalResponse = &dto.OpenAIResponsesResponse{}
				}
				if len(finalResponse.Status) == 0 {
					finalResponse.Status = []byte(`"incomplete"`)
				}
			}
		case "response.failed", "response.error":
			if streamResp.Response != nil {
				if oaiErr := streamResp.Response.GetOpenAIError(); oaiErr != nil && oaiErr.Type != "" {
					streamErr = types.WithOpenAIError(*oaiErr, http.StatusInternalServerError)
					break
				}
			}
			streamErr = types.NewOpenAIError(fmt.Errorf("responses stream error: %s", streamResp.Type), types.ErrorCodeBadResponse, http.StatusInternalServerError)
		}
		if streamErr != nil || finalResponse != nil {
			break
		}
	}
	if streamErr != nil {
		return nil, streamErr
	}
	if err := scanner.Err(); err != nil {
		return nil, types.NewOpenAIError(err, types.ErrorCodeBadResponse, http.StatusInternalServerError)
	}
	if finalResponse == nil {
		finalResponse = &dto.OpenAIResponsesResponse{
			ID:        helper.GetResponseID(c),
			CreatedAt: dto.IntValue(time.Now().Unix()),
			Model:     info.UpstreamModelName,
			Status:    []byte(`"completed"`),
		}
	}
	accumulator.SupplementResponseOutput(finalResponse)

	responseValue, usage, err := convertResponsesResponseForClient(c, info, finalResponse)
	if err != nil {
		return nil, types.NewOpenAIError(err, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
	}
	responseBody, err := common.Marshal(responseValue)
	if err != nil {
		return nil, types.NewOpenAIError(err, types.ErrorCodeJsonMarshalFailed, http.StatusInternalServerError)
	}
	responseBody, err = helper.SanitizeResponseBody(responseBody, info.RelayFormat, c)
	if err != nil {
		return nil, types.NewError(err, types.ErrorCodeBadResponseBody)
	}

	service.IOCopyBytesGracefully(c, resp, responseBody)
	return usage, nil
}

func convertResponsesResponseForClient(c *gin.Context, info *relaycommon.RelayInfo, response *dto.OpenAIResponsesResponse) (any, *dto.Usage, error) {
	if responseID := helper.GetResponseID(c); responseID != "" {
		response.ID = responseID
	}

	usage := relayconvert.UsageFromResponsesUsage(response.Usage)
	if usage == nil || usage.TotalTokens == 0 {
		text := service.ExtractOutputTextFromResponses(response)
		usage = service.ResponseText2Usage(c, text, info.UpstreamModelName, info.GetEstimatePromptTokens())
		response.Usage = relayconvert.UsageFromChatUsage(usage)
	}

	result, err := service.ConvertResponse(c, info, info.RelayFormat, response)
	if err != nil {
		return nil, nil, err
	}
	if result.Usage != nil && result.Usage.TotalTokens != 0 {
		usage = result.Usage
	}
	return result.Value, usage, nil
}

func OaiResponsesToChatStreamHandler(c *gin.Context, info *relaycommon.RelayInfo, resp *http.Response) (*dto.Usage, *types.NewAPIError) {
	if resp == nil || resp.Body == nil {
		return nil, types.NewOpenAIError(fmt.Errorf("invalid response"), types.ErrorCodeBadResponse, http.StatusInternalServerError)
	}

	defer service.CloseResponseBodyGracefully(resp)

	responseId := helper.GetResponseID(c)
	createAt := time.Now().Unix()
	state, err := relayconvert.NewResponseStreamState(types.RelayFormatOpenAIResponses, info.RelayFormat, relayconvert.ResponseStreamOptions{
		ID:      responseId,
		Model:   info.UpstreamModelName,
		Created: createAt,
	})
	if err != nil {
		return nil, types.NewOpenAIError(err, types.ErrorCodeBadResponse, http.StatusInternalServerError)
	}
	streamErr := (*types.NewAPIError)(nil)
	var clientWriteErr error
	var failedUsage *dto.Usage
	var upstreamFailed bool
	recordWriteError := func(err error) {
		if helper.IsDownstreamWriteError(err) {
			clientWriteErr = err
			streamErr = types.NewClientGoneError(err)
			return
		}
		streamErr = types.NewError(err, types.ErrorCodeBadResponse, types.ErrOptionWithSkipRetry())
	}

	if info.RelayFormat == types.RelayFormatClaude && info.ClaudeConvertInfo == nil {
		info.ClaudeConvertInfo = &relaycommon.ClaudeConvertInfo{LastMessagesType: relaycommon.LastMessageTypeNone}
	}

	sendGeminiResponse := func(geminiResponse *dto.GeminiChatResponse) bool {
		if geminiResponse == nil {
			return true
		}
		geminiResponseStr, err := common.Marshal(geminiResponse)
		if err != nil {
			streamErr = types.NewOpenAIError(err, types.ErrorCodeJsonMarshalFailed, http.StatusInternalServerError)
			return false
		}
		if err := helper.StringData(c, string(geminiResponseStr)); err != nil {
			recordWriteError(err)
			return false
		}
		return true
	}

	sendStreamResult := func(result relayconvert.ResponseResult) bool {
		switch value := result.Value.(type) {
		case dto.ChatCompletionsStreamResponse:
			if len(value.Choices) == 0 && value.Usage == nil {
				return true
			}
			if err := helper.ObjectData(c, &value); err != nil {
				recordWriteError(err)
				return false
			}
			return true
		case *dto.ChatCompletionsStreamResponse:
			if value == nil || (len(value.Choices) == 0 && value.Usage == nil) {
				return true
			}
			if err := helper.ObjectData(c, value); err != nil {
				recordWriteError(err)
				return false
			}
			return true
		case dto.ClaudeResponse:
			if err := helper.ClaudeData(c, value); err != nil {
				recordWriteError(err)
				return false
			}
			return true
		case *dto.ClaudeResponse:
			if value == nil {
				return true
			}
			if err := helper.ClaudeData(c, *value); err != nil {
				recordWriteError(err)
				return false
			}
			return true
		case dto.GeminiChatResponse:
			return sendGeminiResponse(&value)
		case *dto.GeminiChatResponse:
			return sendGeminiResponse(value)
		default:
			streamErr = types.NewOpenAIError(fmt.Errorf("unsupported converted stream response type %T", result.Value), types.ErrorCodeBadResponse, http.StatusInternalServerError)
			return false
		}
	}

	helper.StreamScannerHandler(c, resp, info, func(data string, sr *helper.StreamResult) {
		if streamErr != nil {
			sr.Stop(streamErr)
			return
		}
		_, isStreamError := service.StreamErrorDataForClient(c, data)
		var streamResp dto.ResponsesStreamResponse
		if err := common.UnmarshalJsonStr(data, &streamResp); err != nil {
			if isStreamError {
				streamErr = markStreamErrorIfCommitted(c, newResponsesStreamError(data, resp.StatusCode))
				sr.Stop(streamErr)
				return
			}
			logger.LogError(c, "failed to unmarshal responses stream event: "+err.Error())
			sr.ScannerError(err)
			return
		}

		if streamResp.Response != nil {
			info.ObserveResponseModel(streamResp.Response.Model)
		}
		service.ObserveResponsesOutcome(info, &streamResp)
		if isStreamError {
			upstreamFailed = streamResp.Type == "response.error" || streamResp.Type == "response.failed"
			if streamResp.Response != nil {
				failedUsage = streamResp.Response.Usage
			}
			streamErr = markStreamErrorIfCommitted(c, newResponsesStreamError(data, resp.StatusCode))
			sr.Stop(streamErr)
			return
		}

		results, err := service.ConvertStreamResponseChunk(c, info, state, &streamResp)
		if err != nil {
			streamErr = types.NewOpenAIError(err, types.ErrorCodeBadResponse, http.StatusInternalServerError)
			sr.Stop(streamErr)
			return
		}
		for _, result := range results {
			if !sendStreamResult(result) {
				if clientWriteErr != nil {
					sr.ClientGone(clientWriteErr)
				} else {
					sr.Stop(streamErr)
				}
				return
			}
		}
		if streamResp.Type == "response.completed" || streamResp.Type == "response.done" {
			sr.Done()
		}
	})

	info.StreamStatus.RequireTerminal()
	if streamErr != nil && streamErr.GetErrorCode() != types.ErrorCodeClientGone {
		if !upstreamFailed || state.UsageText() == "" || !types.IsResponseCommittedError(streamErr) {
			return nil, streamErr
		}
		// The upstream failed after output reached the client: bill the
		// delivered output (upstream usage when reported, otherwise the
		// estimate) and send the client the same error the failed request
		// path writes. stream_status already records the failure.
		usage := relayconvert.UsageFromResponsesUsage(failedUsage)
		if usage.TotalTokens == 0 {
			usage = state.Usage()
		}
		if usage == nil || usage.TotalTokens == 0 {
			usage = service.ResponseText2Usage(c, state.UsageText(), info.UpstreamModelName, info.GetEstimatePromptTokens())
		} else if usage.CompletionTokens == 0 || usage.PromptTokens == 0 {
			// As in the native Responses accumulator, reported usage that
			// omits the output or the prompt is completed from the estimate of
			// the delivered output and the prompt.
			estimate := service.ResponseText2Usage(c, state.UsageText(), info.UpstreamModelName, info.GetEstimatePromptTokens())
			if usage.CompletionTokens == 0 {
				usage.CompletionTokens = estimate.CompletionTokens
			}
			if usage.PromptTokens == 0 {
				usage.PromptTokens = estimate.PromptTokens
			}
			usage.TotalTokens = usage.PromptTokens + usage.CompletionTokens
			if usage.BillingUsage != nil {
				usage.BillingUsage = dto.CloneBillingUsageWithEstimatedCompletion(usage.BillingUsage, usage.CompletionTokens)
			}
		}
		// The scanner retains the failure for routing. Return usage for normal
		// settlement and send one filtered error without a success terminal.
		if info.RelayFormat == types.RelayFormatClaude {
			_ = helper.ObjectData(c, gin.H{"type": "error", "error": service.ClaudeErrorForClient(c, streamErr)})
		} else {
			_ = helper.ObjectData(c, gin.H{"error": service.OpenAIErrorForClient(c, streamErr)})
		}
		return usage, nil
	}

	endReason, endErr := info.StreamStatus.End()
	clientGone := endReason == relaycommon.StreamEndReasonClientGone
	usage := state.Usage()
	hasObservedUsage := service.ValidUsage(usage) || state.UsageText() != ""
	if usage == nil || usage.TotalTokens == 0 {
		if clientGone && state.UsageText() == "" {
			return nil, markStreamErrorIfCommitted(c, types.NewClientGoneError(endErr))
		}
		usage = service.ResponseText2Usage(c, state.UsageText(), info.UpstreamModelName, info.GetEstimatePromptTokens())
		state.SetUsage(usage)
	} else if clientGone && usage.CompletionTokens == 0 && state.UsageText() != "" {
		partial := service.ResponseText2Usage(c, state.UsageText(), info.UpstreamModelName, usage.PromptTokens)
		usage.CompletionTokens = partial.CompletionTokens
		usage.TotalTokens = usage.PromptTokens + usage.CompletionTokens
		if usage.BillingUsage != nil {
			usage.BillingUsage = dto.CloneBillingUsageWithEstimatedCompletion(usage.BillingUsage, usage.CompletionTokens)
		}
		state.SetUsage(usage)
	}
	if clientGone {
		return usage, markStreamErrorIfCommitted(c, types.NewClientGoneError(endErr))
	}
	disconnectedUsage := usage
	if !hasObservedUsage {
		disconnectedUsage = nil
	}

	if info.RelayFormat == types.RelayFormatClaude && info.ClaudeConvertInfo != nil {
		info.ClaudeConvertInfo.Usage = usage
	}
	finalResults, err := service.FinalizeStreamResponse(c, info, state)
	if err != nil {
		return nil, types.NewOpenAIError(err, types.ErrorCodeBadResponse, http.StatusInternalServerError)
	}
	for _, result := range finalResults {
		if !sendStreamResult(result) {
			if clientWriteErr != nil && info.StreamStatus != nil {
				info.StreamStatus.SetClientGone(clientWriteErr)
			}
			return disconnectedUsage, markStreamErrorIfCommitted(c, streamErr)
		}
	}
	if info.RelayFormat == types.RelayFormatOpenAI && info.ShouldIncludeUsage && usage != nil {
		if err := helper.ObjectData(c, helper.GenerateFinalUsageResponse(responseId, createAt, info.UpstreamModelName, *usage)); err != nil {
			recordWriteError(err)
			if clientWriteErr != nil {
				info.StreamStatus.SetClientGone(err)
			}
			return disconnectedUsage, markStreamErrorIfCommitted(c, streamErr)
		}
	}

	if info.RelayFormat == types.RelayFormatOpenAI {
		if err := helper.Done(c); err != nil {
			recordWriteError(err)
			if clientWriteErr != nil {
				info.StreamStatus.SetClientGone(err)
			}
			return disconnectedUsage, markStreamErrorIfCommitted(c, streamErr)
		}
	}
	return usage, nil
}
