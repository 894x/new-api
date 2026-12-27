package relay

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/QuantumNous/new-api/common"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/model_setting"

	"github.com/gin-gonic/gin"
)

func AudioHelper(c *gin.Context, info *relaycommon.RelayInfo) (newAPIError *types.NewAPIError) {
	info.InitChannelMeta(c)

	audioReq, ok := info.Request.(*dto.AudioRequest)
	if !ok {
		return types.NewError(errors.New("invalid request type"), types.ErrorCodeInvalidRequest, types.ErrOptionWithSkipRetry())
	}

	request, err := common.DeepCopy(audioReq)
	if err != nil {
		return types.NewError(fmt.Errorf("failed to copy request to AudioRequest: %w", err), types.ErrorCodeInvalidRequest, types.ErrOptionWithSkipRetry())
	}

	err = helper.ModelMappedHelper(c, info, request)
	if err != nil {
		return types.NewError(err, types.ErrorCodeChannelModelMappedError, types.ErrOptionWithSkipRetry())
	}

	adaptor := GetAdaptor(info.ApiType)
	if adaptor == nil {
		return types.NewError(fmt.Errorf("invalid api type: %d", info.ApiType), types.ErrorCodeInvalidApiType, types.ErrOptionWithSkipRetry())
	}
	adaptor.Init(info)

	var ioReader io.Reader
	passThrough := info.UsesParameterPolicyV2() && (info.ChannelSetting.PassThroughBodyEnabled || model_setting.GetGlobalSettings().PassThroughRequestEnabled)
	if passThrough {
		if err := checkPassThroughPolicy(c, info); err != nil {
			return newAPIErrorFromRequestPolicy(err)
		}
		storage, err := common.GetBodyStorage(c)
		if err != nil {
			return types.NewError(err, types.ErrorCodeReadRequestBodyFailed, types.ErrOptionWithSkipRetry())
		}
		ioReader = common.NewReplayableBodyReader(storage)
	} else {
		ioReader, err = adaptor.ConvertAudioRequest(c, info, *request)
		if err != nil {
			return types.NewError(err, types.ErrorCodeConvertRequestFailed, types.ErrOptionWithSkipRetry())
		}
	}

	checkPolicy := !passThrough && (info.HasUserParameterCapabilities || info.UsesParameterPolicyV2())
	if !passThrough && info.RelayMode == relayconstant.RelayModeAudioSpeech && ioReader != nil {
		if _, replayable := ioReader.(common.ReplayableBody); !replayable || checkPolicy {
			data, bodyErr := io.ReadAll(ioReader)
			if bodyErr != nil {
				return types.NewError(bodyErr, types.ErrorCodeConvertRequestFailed, types.ErrOptionWithSkipRetry())
			}
			if checkPolicy {
				data, bodyErr = relaycommon.ApplyRequestPoliciesWithRelayInfo(data, info, service.NewParameterMediaTransformer(c, info))
				if bodyErr != nil {
					return newAPIErrorFromRequestPolicy(bodyErr)
				}
			}
			body, closer, bodyErr := relaycommon.NewOutboundJSONBody(data)
			if bodyErr != nil {
				return types.NewError(bodyErr, types.ErrorCodeConvertRequestFailed, types.ErrOptionWithSkipRetry())
			}
			defer closer.Close()
			ioReader = body
		}
	} else if checkPolicy && info.UsesParameterPolicyV2() && ioReader != nil && (c.ContentType() == gin.MIMEMultipartPOSTForm || c.ContentType() == gin.MIMEPOSTForm) {
		form, policyErr := prepareChannelFormV2(c, info, ioReader)
		if policyErr != nil {
			return policyErr
		}
		defer form.Close()
		ioReader = common.NewReplayableBodyReader(form)
	} else if checkPolicy && ioReader != nil {
		data, err := io.ReadAll(ioReader)
		if err != nil {
			return types.NewError(err, types.ErrorCodeConvertRequestFailed, types.ErrOptionWithSkipRetry())
		}
		if err := info.CheckFixedRequestBody(data, c.GetHeader("Content-Type")); err != nil {
			return newAPIErrorFromRequestPolicy(err)
		}
		ioReader = bytes.NewReader(data)
	} else if checkPolicy && info.UsesParameterPolicyV2() {
		return newAPIErrorFromRequestPolicy(info.ChannelParameterPolicyFailure("channel_fixed", errors.New("audio request is unavailable for validation")))
	}
	if capacityErr := admitFinalChannelModelCapacity(c, info, ioReader); capacityErr != nil {
		return capacityErr
	}
	resp, err := adaptor.DoRequest(c, info, ioReader)
	if err != nil {
		return types.NewOpenAIError(err, types.ErrorCodeDoRequestFailed, http.StatusInternalServerError)
	}
	statusCodeMappingStr := c.GetString("status_code_mapping")

	var httpResp *http.Response
	if resp != nil {
		httpResp = resp.(*http.Response)
		if httpResp.StatusCode != http.StatusOK {
			newAPIError = service.RelayErrorHandler(c.Request.Context(), httpResp, false)
			// reset status code 重置状态码
			service.ResetStatusCode(newAPIError, statusCodeMappingStr)
			return newAPIError
		}
	}

	usage, newAPIError := adaptor.DoResponse(c, httpResp, info)
	if newAPIError != nil {
		// reset status code 重置状态码
		service.ResetStatusCode(newAPIError, statusCodeMappingStr)
		return newAPIError
	}
	if usage.(*dto.Usage).CompletionTokenDetails.AudioTokens > 0 || usage.(*dto.Usage).PromptTokensDetails.AudioTokens > 0 {
		service.PostAudioConsumeQuota(c, info, usage.(*dto.Usage), nil)
	} else {
		service.PostTextConsumeQuota(c, info, usage.(*dto.Usage), nil)
	}

	return nil
}
