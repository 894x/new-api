package relay

import (
	"bytes"
	"errors"
	"io"
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/model_setting"
	"github.com/gin-gonic/gin"
)

func newAPIErrorFromParamOverride(err error) *types.NewAPIError {
	if fixedErr, ok := relaycommon.AsParamOverrideReturnError(err); ok {
		return relaycommon.NewAPIErrorFromParamOverride(fixedErr)
	}
	return types.NewError(err, types.ErrorCodeChannelParamOverrideInvalid, types.ErrOptionWithSkipRetry())
}

func newAPIErrorFromRequestPolicy(err error) *types.NewAPIError {
	if capabilityErr, ok := relaycommon.AsParameterCapabilityViolation(err); ok {
		return relaycommon.NewAPIErrorFromParameterCapability(capabilityErr)
	}
	return newAPIErrorFromParamOverride(err)
}

func checkPassThroughPolicy(c *gin.Context, info *relaycommon.RelayInfo) error {
	if info.UsesParameterPolicyV2() && (model_setting.GetGlobalSettings().PassThroughRequestEnabled || info.ChannelSetting.PassThroughBodyEnabled) {
		// Attach the request-scoped inspector for video URL size checks.
		service.NewParameterMediaTransformer(c, info)
	}
	return relaycommon.CheckMediaTransformPassThrough(info)
}

func incompatiblePassThroughPolicy(info *relaycommon.RelayInfo) *types.NewAPIError {
	return newAPIErrorFromRequestPolicy(info.ChannelParameterPolicyFailure("channel_fixed", errors.New("provider requires protocol conversion")))
}

// prepareChannelFormV2 is used only for editable image/audio forms. Signed
// descriptors use CheckFixedRequestBody and are never rebuilt. The returned
// storage is owned by this attempt; the group snapshot is never touched.
func prepareChannelFormV2(c *gin.Context, info *relaycommon.RelayInfo, raw io.Reader) (common.BodyStorage, *types.NewAPIError) {
	var body common.BodyStorage
	var err error
	if buffer, ok := raw.(*bytes.Buffer); ok {
		body, err = common.CreateBodyStorage(buffer.Bytes())
	} else {
		limit := constant.MaxRequestBodyMB
		if limit <= 0 {
			limit = 128
		}
		body, err = common.CreateBodyStorageFromReader(raw, c.Request.ContentLength, int64(limit)<<20)
	}
	if err != nil {
		return nil, types.NewError(err, types.ErrorCodeConvertRequestFailed, types.ErrOptionWithSkipRetry())
	}
	contentType := c.GetHeader("Content-Type")
	fields, err := service.FormPolicyFields(body, contentType)
	if err != nil {
		_ = body.Close()
		return nil, newAPIErrorFromRequestPolicy(info.ChannelParameterPolicyFailure("channel_fixed", err))
	}
	result, err := relaycommon.ApplyRequestPoliciesWithRelayInfo(fields, info, service.NewParameterMediaTransformer(c, info))
	if err != nil {
		_ = body.Close()
		return nil, newAPIErrorFromRequestPolicy(err)
	}
	if !bytes.Equal(fields, result) {
		original := body
		body, contentType, err = service.RewritePolicyForm(original, contentType, fields, result)
		_ = original.Close()
		if err != nil {
			return nil, newAPIErrorFromRequestPolicy(info.ChannelParameterPolicyFailure("channel_fixed", err))
		}
		wireFields, err := service.FormPolicyFields(body, contentType)
		if err != nil {
			_ = body.Close()
			return nil, newAPIErrorFromRequestPolicy(info.ChannelParameterPolicyFailure("channel_fixed", err))
		}
		if err := info.CheckChannelPolicyResultV2(fields, wireFields); err != nil {
			_ = body.Close()
			return nil, newAPIErrorFromRequestPolicy(err)
		}
	}
	c.Request.Header.Set("Content-Type", contentType)
	c.Request.ContentLength = body.Size()
	if c.GetHeader("Content-Length") != "" {
		c.Request.Header.Set("Content-Length", strconv.FormatInt(body.Size(), 10))
	}
	return body, nil
}
