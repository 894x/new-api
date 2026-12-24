package common

import (
	"bytes"
	"mime/multipart"
	"testing"

	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMultipartCapabilitiesObserveFieldsWithoutChangingUpload(t *testing.T) {
	info := &RelayInfo{ChannelMeta: &ChannelMeta{
		HasUserParameterCapabilities: true, UpstreamModelName: "images",
		ChannelOtherSettings: dto.ChannelOtherSettings{ParameterCapabilities: &dto.ParameterCapabilityConfig{Defaults: map[string]dto.ParameterCapability{
			"n":       {Max: new(2.0), Required: new(true)},
			"image":   {Required: new(true)},
			"quality": {AllowedValues: []string{"high"}},
		}}},
	}}
	for _, n := range []string{"2", "3", "invalid"} {
		var body bytes.Buffer
		writer := multipart.NewWriter(&body)
		require.NoError(t, writer.WriteField("n", n))
		require.NoError(t, writer.WriteField("quality", "high"))
		file, err := writer.CreateFormFile("image", "test.png")
		require.NoError(t, err)
		_, err = file.Write([]byte("opaque-content"))
		require.NoError(t, err)
		require.NoError(t, writer.Close())
		raw := bytes.Clone(body.Bytes())
		observations, err := MultipartCapabilityParameters(bytes.NewReader(raw), writer.FormDataContentType())
		require.NoError(t, err)
		assert.NotContains(t, string(observations), "opaque-content")
		err = info.CheckFixedRequestBody(body.Bytes(), writer.FormDataContentType())
		if n == "2" {
			require.NoError(t, err)
		} else {
			require.ErrorContains(t, err, "parameter n")
		}
		assert.Equal(t, raw, body.Bytes())
	}
}

func TestUserParameterCapabilitiesCheckOverriddenChatEffort(t *testing.T) {
	rule := dto.ParameterCapability{AllowedValues: []string{"low", "medium", "high"}}
	info := &RelayInfo{RelayFormat: types.RelayFormatOpenAI, ChannelMeta: &ChannelMeta{
		HasUserParameterCapabilities: true, UpstreamModelName: "chat",
		ParamOverride: map[string]any{"reasoning_effort": "med"},
		ChannelOtherSettings: dto.ChannelOtherSettings{ParameterCapabilities: &dto.ParameterCapabilityConfig{Defaults: map[string]dto.ParameterCapability{
			"reasoning_effort": rule,
		}}},
	}}
	body := []byte(`{"reasoning_effort":"low","other":false}`)
	_, err := ApplyRequestPoliciesWithRelayInfo(body, info)
	require.ErrorContains(t, err, "parameter reasoning_effort")
	violation, ok := AsParameterCapabilityViolation(err)
	require.True(t, ok)
	assert.Equal(t, 400, NewAPIErrorFromParameterCapability(violation).StatusCode)
	rule.OnViolation = dto.ParameterCapabilityActionDrop
	info.ChannelOtherSettings.ParameterCapabilities.Defaults["reasoning_effort"] = rule
	out, err := ApplyRequestPoliciesWithRelayInfo(body, info)
	require.NoError(t, err)
	assert.JSONEq(t, `{"other":false}`, string(out))
	require.Len(t, info.ParameterCapabilityAudit, 1)
	assert.Equal(t, "reasoning_effort", info.ParameterCapabilityAudit[0].Parameter)
	assert.Equal(t, dto.ParameterCapabilityActionDrop, info.ParameterCapabilityAudit[0].Action)
}

func TestUserParameterCapabilitiesValidateTheClampedResult(t *testing.T) {
	info := &RelayInfo{ChannelMeta: &ChannelMeta{
		HasUserParameterCapabilities: true, UpstreamModelName: "chat",
		ChannelOtherSettings: dto.ChannelOtherSettings{ParameterCapabilities: &dto.ParameterCapabilityConfig{Defaults: map[string]dto.ParameterCapability{
			"temperature": {Max: new(0.7), AllowedValues: []string{"0.2", "0.5"}, OnViolation: "clamp"},
		}}},
	}}
	_, err := ApplyRequestPoliciesWithRelayInfo([]byte(`{"temperature":1}`), info)
	require.ErrorContains(t, err, "value must be one of")
}

func TestApplyRequestPoliciesValidatesFinalOverriddenBody(t *testing.T) {
	max := 1.0
	info := &RelayInfo{
		OriginModelName: "client-model",
		ChannelMeta: &ChannelMeta{
			UpstreamModelName: "upstream-model",
			ParamOverride: map[string]interface{}{
				"temperature": 1.5,
			},
			ChannelOtherSettings: dto.ChannelOtherSettings{
				ParameterCapabilities: &dto.ParameterCapabilityConfig{Defaults: map[string]dto.ParameterCapability{
					"temperature": {Max: &max, OnViolation: dto.ParameterCapabilityActionClamp},
				}},
			},
		},
	}

	result, err := ApplyRequestPoliciesWithRelayInfo([]byte(`{"temperature":0.2}`), info)
	require.NoError(t, err)
	assert.JSONEq(t, `{"temperature":1}`, string(result))
	require.Len(t, info.ParameterCapabilityAudit, 1)
	assert.Equal(t, "temperature", info.ParameterCapabilityAudit[0].Parameter)
}

func TestApplyRequestPoliciesDoesNotRestoreParameterDeletedByOverride(t *testing.T) {
	max := 1.0
	info := &RelayInfo{
		OriginModelName: "upstream-model",
		ChannelMeta: &ChannelMeta{
			UpstreamModelName: "upstream-model",
			ParamOverride: map[string]interface{}{
				"operations": []interface{}{
					map[string]interface{}{
						"path": "temperature",
						"mode": "delete",
					},
				},
			},
			ChannelOtherSettings: dto.ChannelOtherSettings{
				ParameterCapabilities: &dto.ParameterCapabilityConfig{Defaults: map[string]dto.ParameterCapability{
					"temperature": {Max: &max, OnViolation: dto.ParameterCapabilityActionClamp},
				}},
			},
		},
	}

	result, err := ApplyRequestPoliciesWithRelayInfo([]byte(`{"model":"upstream-model","temperature":2}`), info)
	require.NoError(t, err)
	assert.JSONEq(t, `{"model":"upstream-model"}`, string(result))
	assert.Empty(t, info.ParameterCapabilityAudit)
}

func TestApplyParameterCapabilitiesUsesMappedUpstreamModel(t *testing.T) {
	disabled := false
	info := &RelayInfo{
		OriginModelName: "public-model",
		ChannelMeta: &ChannelMeta{
			UpstreamModelName: "vendor-model-v2",
			ChannelOtherSettings: dto.ChannelOtherSettings{
				ParameterCapabilities: &dto.ParameterCapabilityConfig{Rules: []dto.ModelParameterCapabilityRule{
					{
						Selector: dto.ParameterCapabilitySelector{Type: dto.ParameterCapabilitySelectorExact, Value: "vendor-model-v2"},
						Parameters: map[string]dto.ParameterCapability{
							"top_k": {Supported: &disabled},
						},
					},
				}},
			},
		},
	}

	_, err := ApplyParameterCapabilitiesWithRelayInfo([]byte(`{"top_k":10}`), info)
	violation, ok := AsParameterCapabilityViolation(err)
	require.True(t, ok)
	assert.Equal(t, "vendor-model-v2", violation.Model)
}

func TestApplyRequestPoliciesRejectsIncompatibleTokenHubKimiTemperatureOverride(t *testing.T) {
	config := &dto.ParameterCapabilityConfig{Rules: []dto.ModelParameterCapabilityRule{
		{
			Selector: dto.ParameterCapabilitySelector{Type: dto.ParameterCapabilitySelectorExact, Value: "kimi-k3"},
			Parameters: map[string]dto.ParameterCapability{
				"temperature": {AllowedValues: []string{"1"}, OnViolation: dto.ParameterCapabilityActionReject},
			},
		},
		{
			Selector: dto.ParameterCapabilitySelector{Type: dto.ParameterCapabilitySelectorExact, Value: "kimi-k2.7-code"},
			Parameters: map[string]dto.ParameterCapability{
				"temperature": {AllowedValues: []string{"1"}, OnViolation: dto.ParameterCapabilityActionReject},
			},
		},
		{
			Selector: dto.ParameterCapabilitySelector{Type: dto.ParameterCapabilitySelectorExact, Value: "kimi-k2.6"},
			Parameters: map[string]dto.ParameterCapability{
				"temperature": {AllowedValues: []string{"0.6", "1"}, OnViolation: dto.ParameterCapabilityActionReject},
			},
		},
		{
			Selector: dto.ParameterCapabilitySelector{Type: dto.ParameterCapabilitySelectorExact, Value: "kimi-k2.5"},
			Parameters: map[string]dto.ParameterCapability{
				"temperature": {AllowedValues: []string{"0.6", "1"}, OnViolation: dto.ParameterCapabilityActionReject},
			},
		},
	}}

	models := []string{"kimi-k3", "kimi-k2.7-code", "kimi-k2.6", "kimi-k2.5"}
	for _, modelName := range models {
		t.Run(modelName, func(t *testing.T) {
			info := &RelayInfo{
				OriginModelName: modelName,
				ChannelMeta: &ChannelMeta{
					UpstreamModelName: modelName,
					ParamOverride: map[string]interface{}{
						"temperature": 1.0,
					},
					ChannelOtherSettings: dto.ChannelOtherSettings{ParameterCapabilities: config},
				},
			}

			result, err := ApplyRequestPoliciesWithRelayInfo([]byte(`{"temperature":0.2}`), info)
			require.NoError(t, err)
			assert.JSONEq(t, `{"temperature":1}`, string(result))

			info.ParamOverride["temperature"] = 0.2
			_, err = ApplyRequestPoliciesWithRelayInfo([]byte(`{"temperature":1}`), info)
			violation, ok := AsParameterCapabilityViolation(err)
			require.True(t, ok)
			assert.Equal(t, modelName, violation.Model)
			assert.Equal(t, "temperature", violation.Parameter)
		})
	}
}

func TestApplyRequestPoliciesClampsInvalidTokenHubKimiTemperature(t *testing.T) {
	fixedTemperature := 1.0
	models := []string{"kimi-k3", "kimi-k2.7-code", "kimi-k2.6", "kimi-k2.5"}
	for _, modelName := range models {
		t.Run(modelName, func(t *testing.T) {
			info := &RelayInfo{
				OriginModelName: modelName,
				ChannelMeta: &ChannelMeta{
					UpstreamModelName: modelName,
					ChannelOtherSettings: dto.ChannelOtherSettings{
						ParameterCapabilities: &dto.ParameterCapabilityConfig{Rules: []dto.ModelParameterCapabilityRule{
							{
								Selector: dto.ParameterCapabilitySelector{Type: dto.ParameterCapabilitySelectorExact, Value: modelName},
								Parameters: map[string]dto.ParameterCapability{
									"temperature": {
										Min:         &fixedTemperature,
										Max:         &fixedTemperature,
										OnViolation: dto.ParameterCapabilityActionClamp,
									},
								},
							},
						}},
					},
				},
			}

			result, err := ApplyRequestPoliciesWithRelayInfo([]byte(`{"temperature":0.2}`), info)
			require.NoError(t, err)
			assert.JSONEq(t, `{"temperature":1}`, string(result))
			require.Len(t, info.ParameterCapabilityAudit, 1)
			assert.Equal(t, dto.ParameterCapabilityActionClamp, info.ParameterCapabilityAudit[0].Action)
			assert.Equal(t, "0.2", info.ParameterCapabilityAudit[0].From)
			assert.Equal(t, "1", info.ParameterCapabilityAudit[0].To)
		})
	}
}
