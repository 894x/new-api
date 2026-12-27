package common

import (
	"bytes"
	"mime/multipart"
	"testing"

	"github.com/QuantumNous/new-api/pkg/billingexpr"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestChannelPolicyV2ChecksOnlyFinalRepresentation(t *testing.T) {
	config := &dto.ParameterCapabilityConfig{Rules: []dto.ModelParameterCapabilityRule{{
		Selector: dto.ParameterCapabilitySelector{Type: "exact", Value: "mapped"},
		Parameters: map[string]dto.ParameterCapability{
			"temperature": {AllowedValues: []string{"1"}, Required: new(true)},
			"top_k":       {Supported: new(false), ParticipateInSelection: new(false)},
		},
	}}}
	info := &RelayInfo{OriginModelName: "public", ChannelMeta: &ChannelMeta{
		ParameterPolicyUpstream: "mapped", UpstreamModelName: "adapter-alias",
		ChannelOtherSettings: dto.ChannelOtherSettings{PolicyVersion: 2, ParameterCapabilities: config},
		ParamOverride: map[string]any{"operations": []any{
			map[string]any{"mode": "clamp", "path": "temperature", "max": 1},
			map[string]any{"mode": "delete", "path": "top_k"},
		}},
	}}
	const request = `{"temperature":1.5,"top_k":0}`
	body := []byte(request)
	out, err := ApplyRequestPoliciesWithRelayInfo(body, info)
	require.NoError(t, err)
	assert.JSONEq(t, `{"temperature":1}`, string(out))
	assert.Equal(t, request, string(body))
	assert.False(t, info.ParameterPolicyFailure)
	assert.Empty(t, info.ParameterCapabilityAudit)

	info.ParamOverride = map[string]any{"temperature": 1}
	_, err = ApplyRequestPoliciesWithRelayInfo([]byte(`{"top_k":"private input"}`), info)
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "private input")
	assert.True(t, info.ParameterPolicyFailure)
	_, rejected := AsParameterCapabilityViolation(err)
	assert.True(t, rejected)
}

func TestChannelPolicyV2KeepsBillingInputsAndGuardSemantics(t *testing.T) {
	const body = `{"parameters":{"n":2},"input":[{"duration":3}],"service_tier":"basic","temperature":0}`
	const expression = `(p < 1 ? tier("base",p) : tier("priority",p * (param("service_tier") == "priority" ? 2 : 1))) * (header("X-Plan") == "premium" ? 3 : 1)`
	for _, tc := range []struct {
		name     string
		override map[string]any
		allowed  bool
	}{
		{"nested count replacement", map[string]any{"parameters": map[string]any{"n": 3}}, false},
		{"nested duration removal", map[string]any{"input": []any{}}, false},
		{"injected nested multiplier", map[string]any{"metadata": map[string]any{"batch_size": 50}}, false},
		{"encoded form multiplier", map[string]any{"metadata": `{"batch_size": 50}`}, false},
		{"unvisited price branch", map[string]any{"service_tier": "priority"}, false},
		{"billing header", map[string]any{"operations": []any{map[string]any{"mode": "set_header", "path": "X-Plan", "value": "premium"}}}, false},
		{"unrelated header", map[string]any{"operations": []any{map[string]any{"mode": "set_header", "path": "X-Feature", "value": "enabled"}}}, true},
		{"same price input", map[string]any{"service_tier": "basic", "temperature": 1}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			info := &RelayInfo{
				TieredBillingSnapshot: &billingexpr.BillingSnapshot{ExprString: expression},
				RequestHeaders:        map[string]string{"X-Plan": "basic"},
				ChannelMeta: &ChannelMeta{
					ChannelOtherSettings: dto.ChannelOtherSettings{PolicyVersion: 2},
					ParamOverride:        tc.override,
				},
			}
			out, err := ApplyRequestPoliciesWithRelayInfo([]byte(body), info)
			if tc.allowed {
				require.NoError(t, err)
				assert.NotEmpty(t, out)
				assert.False(t, info.ParameterPolicyFailure)
				return
			}
			require.Error(t, err)
			assert.Nil(t, out)
			assert.True(t, info.ParameterPolicyFailure)
			assert.False(t, info.UseRuntimeHeadersOverride)
			assert.NotContains(t, err.Error(), "premium")
		})
	}

	info := &RelayInfo{ChannelMeta: &ChannelMeta{
		ChannelOtherSettings: dto.ChannelOtherSettings{PolicyVersion: 2},
		ParamOverride: map[string]any{"operations": []any{
			map[string]any{"mode": "return_error", "value": map[string]any{"message": "denied", "skip_retry": false}},
		}},
	}}
	_, err := ApplyRequestPoliciesWithRelayInfo([]byte(body), info)
	guard, ok := AsParamOverrideReturnError(err)
	require.True(t, ok)
	assert.True(t, guard.SkipRetry)
	assert.True(t, info.HasLocalParameterPolicyError())
	assert.False(t, info.ParameterPolicyFailure, "guards must never be treated as local channel exclusions")
}

func TestChannelPolicyV2ValidatesFixedAndPassThroughBodies(t *testing.T) {
	const raw = "{ \"temperature\": 0, \"other\": false }"
	body := []byte(raw)
	info := &RelayInfo{ChannelMeta: &ChannelMeta{
		ChannelSetting: dto.ChannelSettings{PassThroughBodyEnabled: true},
		ChannelOtherSettings: dto.ChannelOtherSettings{PolicyVersion: 2, ParameterCapabilities: &dto.ParameterCapabilityConfig{
			Defaults: map[string]dto.ParameterCapability{"temperature": {Required: new(true), Max: new(1.0)}},
		}},
		parameterPolicyBody: body,
	}}
	require.NoError(t, CheckMediaTransformPassThrough(info))
	require.NoError(t, info.CheckFixedRequestBody(body, "application/json"))
	info.parameterPolicyBody = []byte(`{"temperature":2}`)
	require.Error(t, CheckMediaTransformPassThrough(info))
	assert.True(t, info.ParameterPolicyFailure)
	info.ParamOverride = map[string]any{"temperature": 1}
	require.Error(t, info.CheckFixedRequestBody(body, "application/json"))
	assert.Equal(t, raw, string(body))
}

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
