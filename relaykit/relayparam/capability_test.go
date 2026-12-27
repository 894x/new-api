package relayparam

import (
	"fmt"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/relayconvert/kitutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type parameterCapabilityValidationCase struct {
	name     string
	messages int
	body     []byte
}

func TestUnversionedChannelCapabilityRoundTrip(t *testing.T) {
	const original = `{
		"parameter_capabilities": {
			"defaults": {"temperature": {"max": 1, "on_violation": "clamp"}},
			"rules": [{
				"selector": {"type": "exact", "value": "vendor"},
				"parameters": {"top_k": {"supported": false, "on_violation": "drop", "participate_in_selection": true}}
			}]
		}
	}`
	var settings dto.ChannelOtherSettings
	require.NoError(t, kitutil.UnmarshalJsonStr(original, &settings))
	config := settings.ParameterCapabilities
	require.NotNil(t, config)
	require.NoError(t, config.Validate())
	encoded, err := kitutil.Marshal(settings)
	require.NoError(t, err)
	assert.JSONEq(t, original, string(encoded))

	body := []byte(`{"temperature":1.5,"top_k":0}`)
	require.ErrorContains(t, CheckSelectionCapabilities(body, config, "vendor"), "top_k")
	out, _, err := ApplyCapabilities(body, config, "vendor")
	require.NoError(t, err)
	assert.JSONEq(t, `{"temperature":1}`, string(out))
	require.NoError(t, CheckSelectionCapabilities(body, config, "other"))
	out, _, err = ApplyCapabilities(body, config, "other")
	require.NoError(t, err)
	assert.JSONEq(t, `{"temperature":1,"top_k":0}`, string(out))
}

func TestValidatePolicyJSON(t *testing.T) {
	for _, input := range []string{
		`{}`, "  { \"items\": [{\"value\":0},{\"value\":false}] }\n",
		`{"text":"quoted \"key\":{,}","key":{"key":"\"","items":[1,2,3]}}`,
		`{"a":"x","b":{"a":"y"},"c":{"a":"z"},"😀":"hello"}`,
	} {
		require.NoError(t, ValidatePolicyJSON([]byte(input)), input)
	}
	for _, input := range []string{
		"", "null", "[]", "true", "{}{}", "{} trailing", `{"field":12,}`, "{\"x\":\"\xff\"}",
		`{"x":1,"x":2}`, `{"items":[{"name":1,"n\u0061me":2}]}`,
		`{"😀":1,"\ud83d\ude00":2}`, `{"unrelated":{"":1,"":2}}`,
		`{"data":` + strings.Repeat("[", 128) + strings.Repeat("]", 128) + "}",
	} {
		require.Error(t, ValidatePolicyJSON([]byte(input)), input)
	}
}

func TestPolicyV2RejectsAmbiguousProtocolAndConfigurationFields(t *testing.T) {
	for _, body := range []string{
		`{"Temperature":2}`, `{"temperature":0,"TEMPERATURE":2}`,
		`{"Model":"example"}`, `{"m\u006fDEL":"example"}`, `{"messages":[{"Role":"user"}]}`,
	} {
		require.Error(t, ValidatePolicyRequestJSON([]byte(body), &dto.GeneralOpenAIRequest{}), body)
	}
	// Open objects hold application-defined keys. Exact names still work.
	require.NoError(t, ValidatePolicyRequestJSON([]byte(`{"temperature":0,"messages":[{"role":"user","content":"ok"}],"metadata":{"Model":"value","model":"case-sensitive"},"vendor":{"Temperature":2}}`), &dto.GeneralOpenAIRequest{}))

	for _, body := range []string{
		`{"defaults":{"value":{"on_violation":null}}}`, `{"defaults":{"value":{"on_violation":""}}}`,
		`{"defaults":{"value":{"transform":""}}}`, `{"defaults":{"value":{"allowed_values":[null]}}}`,
		`{"defaults":{"value":{"nonEmpty":true}}}`, `{"defaults":{"value":{"MAX":1}}}`,
		`{"defaults":{"value":{"media":{"conversions":{"url_to_base64":null}}}}}`, `{"defaults":{"value":null}}`,
		`{"rules":[{"selector":{"type":"exact","value":"vendor","unknown":true}}]}`,
	} {
		var config dto.ParameterCapabilityConfig
		// Existing V1 decoding is intentionally permissive.
		require.NoError(t, kitutil.UnmarshalJsonStr(body, &config))
		require.Error(t, ValidatePolicyConfigJSON([]byte(body), &config), body)
	}
	require.NoError(t, ValidatePolicyConfigJSON([]byte(`{"defaults":{"on_violation":{"supported":true},"transform":{"min":0},"content.*.video_url":{"media":{"formats":{"url":{"supported":true}},"conversions":{}}}}}`), &dto.ParameterCapabilityConfig{}))
}

func TestInspectPolicyJSONDistinguishesObjectKeysAndArrayIndexes(t *testing.T) {
	raw := []byte(`{"list":[0,{"n" : 2  ,"more":[{"n": 3.5}]},{"n":"a,b"}],"list[1]":{"n":false},"n":{"n":1},"nested":{"0":{"n":null}}}`)
	fields, err := InspectPolicyJSON(raw, func(key string, _ byte) bool { return key == "n" })
	require.NoError(t, err)
	assert.Equal(t, map[string][]byte{
		`["list"][1]["n"]`:            []byte("2"),
		`["list"][1]["more"][0]["n"]`: []byte("3.5"),
		`["list"][2]["n"]`:            []byte(`"a,b"`),
		`["list[1]"]["n"]`:            []byte("false"),
		`["n"]["n"]`:                  []byte("1"),
		`["n"]`:                       []byte(`{"n":1}`),
		`["nested"]["0"]["n"]`:        []byte("null"),
	}, fields)
}

func TestCapabilitiesV2AreReadOnlyAndScopeSpecific(t *testing.T) {
	for _, tc := range []struct {
		rule        string
		channelOnly bool
	}{
		{`"temperature":{"on_violation":"reject"}`, false},
		{`"temperature":{"min":0,"on_violation":"clamp"}`, false},
		{`"tools":{"on_violation":"drop"}`, false},
		{`"tools":{"supported":false,"required":true}`, false},
		{`"images":{"transform":"none"}`, false},
		{`"content.*.video_url":{"media":{"conversions":{"url_to_base64":false}}}`, false},
		{`"temperature":{"participate_in_selection":false}`, true},
		{`"generationConfig.temperature":{"selection_path":"temperature","participate_in_selection":true}`, true},
	} {
		var config dto.ParameterCapabilityConfig
		require.NoError(t, kitutil.UnmarshalJsonStr(`{"defaults":{`+tc.rule+`}}`, &config))
		require.NoError(t, config.Validate(), "V1: %s", tc.rule)
		require.Error(t, config.ValidateV2(false), tc.rule)
		if tc.channelOnly {
			require.NoError(t, config.ValidateV2(true), tc.rule)
		} else {
			require.Error(t, config.ValidateV2(true), tc.rule)
		}
	}

	for _, selector := range []string{"pattern", "exact"} {
		var config dto.ParameterCapabilityConfig
		require.NoError(t, kitutil.UnmarshalJsonStr(`{"defaults":{"temperature":{"min":1}},"rules":[{"selector":{"type":"`+selector+`","value":"model"},"parameters":{"temperature":{"max":0}}}]}`, &config))
		require.NoError(t, config.Validate())
		require.ErrorContains(t, config.ValidateV2(true, "model"), "minimum cannot exceed maximum")
	}
}

func TestCapabilitiesV2UseOriginalSizeAndStagePaths(t *testing.T) {
	var channel dto.ChannelOtherSettings
	require.NoError(t, kitutil.UnmarshalJsonStr(`{"policy_version":2,"parameter_capabilities":{"defaults":{
		"generationConfig.temperature":{"selection_path":"temperature","min":0,"max":1,"required":true,"participate_in_selection":true},
		"top_k":{"supported":false,"participate_in_selection":false},
		"$request.body_size_bytes":{"max":256,"participate_in_selection":true}
	}}}`, &channel))
	require.Equal(t, 2, channel.PolicyVersion)
	config := channel.ParameterCapabilities
	require.NoError(t, config.ValidateV2(true))
	size := int64(256)
	input := []byte(`{"temperature":0,"top_k":false}`)
	checker := NewSelectionCapabilityChecker(input, &size)
	require.NoError(t, checker.CheckV2(config, "vendor"))
	require.ErrorContains(t, checker.Check(config, "vendor"), "generationConfig.temperature", "V1 ignores selection_path")
	require.ErrorContains(t, CheckCapabilitiesV2(input, nil, config, "vendor"), "generationConfig.temperature")
	require.ErrorContains(t, CheckCapabilitiesV2([]byte(`{"generationConfig":{"temperature":1},"top_k":false}`), nil, config, "vendor"), "top_k")
	require.NoError(t, CheckCapabilitiesV2([]byte(`{"generationConfig":{"temperature":1}}`), nil, config, "vendor"))
	size++
	require.ErrorContains(t, NewSelectionCapabilityChecker(input, &size).CheckV2(config, "vendor"), "request body size")
	assert.Equal(t, `{"temperature":0,"top_k":false}`, string(input))

	admission := &dto.ParameterCapabilityConfig{Defaults: map[string]dto.ParameterCapability{
		dto.ParameterCapabilityRequestBodySizeBytes: {Max: config.Defaults[dto.ParameterCapabilityRequestBodySizeBytes].Max},
	}}
	require.NoError(t, admission.ValidateV2(false))
	require.ErrorContains(t, CheckCapabilitiesV2(input, &size, admission, "public"), "request body size")
	require.NoError(t, CheckCapabilitiesV2(nil, nil, admission, "public"), "outbound size is never checked here")
	require.ErrorContains(t, CheckCapabilitiesV2(nil, nil, config, "vendor"), "unavailable")
}

func TestCapabilitiesV2InspectVideoWithoutConverting(t *testing.T) {
	var config dto.ParameterCapabilityConfig
	require.NoError(t, kitutil.UnmarshalJsonStr(`{"defaults":{"content.*.video_url":{"media":{"formats":{
		"url":{"supported":true,"max_media_bytes":24},"base64":{"supported":true,"max_media_bytes":3}
	}}}}}`, &config))
	require.NoError(t, config.ValidateV2(false))
	require.ErrorContains(t, config.ValidateSupportOnlyV2(false), "media delivery")
	url := []byte(`{"content":[{"video_url":{"url":"https://example.test/video"}}]}`)
	require.ErrorContains(t, CheckCapabilitiesV2(url, nil, &config, "vendor"), "size is unavailable")
	processor := &deliveryTestProcessor{}
	require.NoError(t, CheckCapabilitiesV2WithMedia(url, nil, &config, "vendor", processor))
	assert.Zero(t, processor.conversions)
	require.NoError(t, CheckCapabilitiesV2([]byte(`{"content":[{"video_url":"data:video/mp4;base64,AAAA"}]}`), nil, &config, "vendor"))
	require.ErrorContains(t, CheckCapabilitiesV2([]byte(`{"content":[{"video_url":"data:video/mp4;base64,AAAAAA=="}]}`), nil, &config, "vendor"), "file size")
}

func TestSupportOnlyMediaDeclarations(t *testing.T) {
	for _, path := range []string{
		dto.ParameterCapabilityImageInput, dto.ParameterCapabilityVideoInput,
		"messages.*.content.*.image_url", "custom.video_url.url", "input_reference",
		"messages.*.content.*.source", "contents.*.parts.*.inlineData", "parts.*.file_data",
	} {
		t.Run(path, func(t *testing.T) {
			raw := []byte(`{"defaults":{"` + path + `":{"supported":false}},"rules":[{
				"selector":{"type":"exact","value":"one"},"parameters":{"` + path + `":{"supported":true}}
			}]}`)
			var config dto.ParameterCapabilityConfig
			require.NoError(t, ValidateSupportOnlyPolicyConfigJSON(raw, &config))
			require.NoError(t, kitutil.Unmarshal(raw, &config))
			require.NoError(t, config.ValidateV2(true))
			require.NoError(t, config.ValidateSupportOnlyV2(true))
			require.NoError(t, config.ValidateSupportOnlyV2(false))
			if strings.HasPrefix(path, "$") {
				require.Error(t, config.Validate())
			} else {
				require.NoError(t, config.Validate())
			}
			for _, fields := range []string{
				`{}`, `{"required":true}`, `{"supported":false,"required":false}`,
				`{"supported":true,"non_empty":false}`, `{"supported":true,"min":0}`,
				`{"supported":false,"max":5}`, `{"supported":true,"allowed_values":[]}`,
				`{"supported":true,"participate_in_selection":false}`, `{"supported":false,"selection_path":"image"}`,
			} {
				bad := []byte(`{"rules":[{"selector":{"type":"pattern","value":"*"},"parameters":{"` + path + `":` + fields + `}}]}`)
				var invalid dto.ParameterCapabilityConfig
				require.Error(t, ValidateSupportOnlyPolicyConfigJSON(bad, &invalid), fields)
				require.NoError(t, kitutil.Unmarshal(bad, &invalid))
				require.Error(t, invalid.ValidateSupportOnlyV2(true), fields)
				if strings.HasPrefix(path, "$") {
					require.Error(t, invalid.ValidateV2(true), fields)
				}
			}
		})
	}
	var ordinary dto.ParameterCapabilityConfig
	raw := []byte(`{"defaults":{"metadata.source":{"required":true},"custom.inlineData":{"non_empty":true},
		"audio_url":{"supported":false,"participate_in_selection":false},"resolution":{"allowed_values":["480p"]},
		"duration":{"min":0},"quality":{"required":false},"video_config.quality":{"selection_path":"quality"}}}`)
	require.NoError(t, ValidateSupportOnlyPolicyConfigJSON(raw, &ordinary))
	require.NoError(t, kitutil.Unmarshal(raw, &ordinary))
	require.NoError(t, ordinary.ValidateSupportOnlyV2(true))
	old := []byte(`{"defaults":{"video_url":{"supported":false,"selection_path":""}}}`)
	require.NoError(t, ValidatePolicyConfigJSON(old, &ordinary))
	require.Error(t, ValidateSupportOnlyPolicyConfigJSON(old, &ordinary))
	wrapped := []byte(`{"parameter_capabilities":` + string(old) + `}`)
	require.Error(t, ValidateSupportOnlyPolicyConfigJSON(wrapped, &dto.ChannelOtherSettings{}))
	require.NoError(t, ValidatePolicyConfigJSON(wrapped, &dto.ChannelOtherSettings{}))
	custom := []byte(`{"defaults":{"custom.source":{"media":{"kind":"video"}}}}`)
	require.NoError(t, ValidatePolicyConfigJSON(custom, &ordinary))
	require.Error(t, ValidateSupportOnlyPolicyConfigJSON(custom, &ordinary))
	require.Error(t, ValidateSupportOnlyPolicyConfigJSON([]byte(`{"defaults":{"image_url":false}}`), &ordinary))
}

func TestVirtualMediaInputsAcrossProtocols(t *testing.T) {
	for _, tc := range []struct {
		name, body   string
		image, video bool
	}{
		{"chat", `{"messages":[{"role":"user","content":[{"type":"image_url","image_url":{"url":"data:image/png;base64,AA=="}},{"video_url":"https://example.test/video"}]}]}`, true, true},
		{"responses file", `{"input":[{"type":"message","role":"user","content":[{"type":"input_image","file_id":"file-id"}]}]}`, true, false},
		{"responses ws", `{"type":"response.create","response":{"input":[{"role":"user","content":[{"type":"input_video","video_url":"asset://video"}]}]}}`, false, true},
		{"responses flat ws", `{"type":"response.create","input":[{"type":"input_image","image_url":"asset://image"}]}`, true, false},
		{"messages", `{"messages":[{"content":[{"type":"image","source":{"type":"url","url":"https://example.test/image"}},{"type":"video","source":{"type":"base64","media_type":"video/mp4","data":"AA=="}}]}]}`, true, true},
		{"gemini", `{"contents":[{"parts":[{"inlineData":{"mimeType":"image/gif","data":"AA=="}},{"file_data":{"mime_type":"video/mp4","file_uri":"gs://video"}}]}]}`, true, true},
		{"gemini aliases", `{"contents":[{"parts":[{"inline_data":{"mime_type":"video/mp4","data":"AA=="}},{"fileData":{"mimeType":"image/jpeg","fileUri":"gs://image"}}]}]}`, true, true},
		{"gemini MIME precedence", `{"contents":[{"parts":[{"inlineData":{"mime_type":"image/jpeg","mimeType":"audio/ogg","data":"AA=="}}]}]}`, true, false},
		{"multipart edit", `{"image[]":["[file]","[file]"],"prompt":"edit"}`, true, false},
		{"indexed multipart edit", `{"image[0]":"[file]","prompt":"edit"}`, true, false},
		{"multipart mask", `{"mask":"[file]"}`, true, false},
		{"multipart task", `{"input_reference":"[file]","duration":4}`, true, false},
		{"seedance", `{"content":[{"type":"text","text":"video"},{"type":"video_url","video_url":{"url":"asset://video"},"role":"reference_video"}]}`, false, true},
		{"wan", `{"input":{"media":[{"type":"first_frame","url":"https://example.test/frame"},{"type":"reference_video","url":"https://example.test/clip"}]}}`, true, true},
		{"task metadata", `{"metadata":{"content":[{"type":"image_url","image_url":{"url":"asset://image"}}]}}`, true, false},
		{"encoded task", `{"metadata":"{\"input\":{\"video_url\":\"asset://clip\"}}"}`, false, true},
		{"generic task", `{"images":["asset://image"],"reference_videos":["asset://clip"]}`, true, true},
		{"task references", `{"image_refs":[{"__fileRef":"request_file:image"}],"video_reference":["https://example.test/clip"]}`, true, true},
		{"Claude typed tool media", `{"messages":[{"role":"user","content":[{"type":"tool_result","content":[{"type":"image","source":{"type":"url","url":"https://example.test/shot.png"}}]}]}]}`, true, false},
		{"Responses typed function and custom results", `{"input":[{"type":"function_call_output","output":[{"type":"input_image","image_url":"asset://shot"}]},{"type":"custom_tool_call_output","output":[{"type":"input_video","video_url":"asset://clip"}]}]}`, true, true},
		{"untyped tool output and nested text", `{"input":[{"type":"function_call_output","output":[{"video_url":"opaque"},{"type":"text","image_url":"ignored"}]}],"messages":[{"content":[{"type":"tool_result","content":[{"type":"text","text":"https://example.test/shot.jpg"}]}]}]}`, false, false},
		{"audio and documents", `{"messages":[{"content":[{"type":"document","source":{"media_type":"application/pdf","data":"data"}},{"type":"audio","source":{"url":"https://example.test/sound"}}]}],"contents":[{"parts":[{"inlineData":{"mimeType":"audio/ogg","data":"AA=="}},{"fileData":{"mimeType":"application/pdf","fileUri":"gs://video.mp4"}}]}]}`, false, false},
		{"custom metadata", `{"metadata":{"source":{"media_type":"image/jpeg","url":"asset://image"},"inlineData":{"mimeType":"video/mp4","data":"AA=="}}}`, false, false},
		{"tools and text", `{"messages":[{"content":"https://example.test/clip.mp4"},{"role":"tool","content":[{"image_url":"asset://result"}]}],"tools":[{"parameters":{"properties":{"image_url":{"type":"string"}}}}],"input":[{"type":"function_call_output","output":{"video_url":"asset://result"}}],"metadata":{"video_url":"tag"}}`, false, false},
		{"output options", `{"image":{"quality":"high"},"video":{"resolution":"4k"},"image_url":null,"videos":[],"images":[""],"response_format":"image_url","output":{"video_url":"https://example.test/clip"},"response":{"input":[{"image_url":"tag"}]},"$request":{"image_input":true},"$request.video_input":true}`, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := []byte(tc.body)
			checker := NewSelectionCapabilityChecker(body, nil)
			for _, input := range []struct {
				path    string
				present bool
			}{{dto.ParameterCapabilityImageInput, tc.image}, {dto.ParameterCapabilityVideoInput, tc.video}} {
				supported := false
				config := &dto.ParameterCapabilityConfig{Defaults: map[string]dto.ParameterCapability{input.path: {Supported: &supported}}}
				for _, err := range []error{
					checker.CheckV2(config, "upstream"),
					checker.CheckSupportOnlyV2(config, "upstream"),
					CheckCapabilitiesV2WithMedia(body, nil, config, "customer", nil),
					CheckSupportOnlyCapabilitiesV2(body, nil, config, "customer"),
				} {
					if !input.present {
						require.NoError(t, err, input.path)
						continue
					}
					var violation *CapabilityViolationError
					require.ErrorAs(t, err, &violation, input.path)
					assert.Equal(t, input.path, violation.Parameter)
					assert.Empty(t, violation.Value)
				}
				supported = true
				require.NoError(t, checker.CheckSupportOnlyV2(config, "other"))
			}
			assert.Equal(t, tc.body, string(body))
		})
	}
}

func TestSupportOnlyMediaPathSelectionIsScoped(t *testing.T) {
	const path = "messages.*.content.*.source"
	var config dto.ParameterCapabilityConfig
	require.NoError(t, kitutil.UnmarshalJsonStr(`{"defaults":{"messages.*.content.*.source":{"supported":false},
		"contents.*.parts.*.inlineData":{"supported":false},"input.*.content.*.image_url":{"supported":false},
		"temperature":{"max":1,"participate_in_selection":false}},"rules":[{
		"selector":{"type":"exact","value":"allow"},"parameters":{"messages.*.content.*.source":{"supported":true}}
	}]}`, &config))
	require.NoError(t, config.ValidateSupportOnlyV2(true))
	other := []byte(`{"messages":[{"content":[{"image_url":"asset://another-field"},{"type":"document","source":{"type":"url","url":"asset://document"}}]}],
		"contents":[{"parts":[{"inlineData":{"mimeType":"audio/ogg","data":"AA=="}}]}]}`)
	require.NoError(t, NewSelectionCapabilityChecker(other, nil).CheckSupportOnlyV2(&config, "one"))
	require.NoError(t, CheckSupportOnlyCapabilitiesV2(other, nil, &config, "one"))
	body := []byte(`{"messages":[{"content":[{"type":"image","source":{"type":"url","url":"asset://image"}}]}],"temperature":2}`)
	checker := NewSelectionCapabilityChecker(body, nil)
	require.NoError(t, checker.Check(&config, "one"))
	require.NoError(t, checker.CheckV2(&config, "one"))
	require.ErrorContains(t, checker.CheckSupportOnlyV2(&config, "one"), "messages.0.content.0.source")
	require.NoError(t, checker.CheckSupportOnlyV2(&config, "allow"))
	require.ErrorContains(t, CheckSupportOnlyCapabilitiesV2(body, nil, &config, "allow"), "temperature")
	assert.False(t, *config.Defaults[path].Supported)
	config.Defaults["messages.*.content.*.image_url.url"] = config.Defaults[path]
	opaque := []byte(`{"messages":[{"role":"tool","content":[{"type":"image_url","image_url":{"url":"asset://result"}}]},
		{"role":"user","content":[{"type":"text","text":"hello","image_url":{"url":"asset://ignored"}}]}],
		"input":[{"type":"function_call_output","content":[{"image_url":"asset://tool"}]}]}`)
	require.NoError(t, NewSelectionCapabilityChecker(opaque, nil).CheckSupportOnlyV2(&config, "one"))
	require.NoError(t, CheckSupportOnlyCapabilitiesV2(opaque, nil, &config, "one"))
	chat := []byte(`{"messages":[{"role":"user","content":[{"type":"image_url","image_url":{"url":"asset://image"}}]}]}`)
	require.ErrorContains(t, NewSelectionCapabilityChecker(chat, nil).CheckSupportOnlyV2(&config, "one"), "messages.0.content.0.image_url.url")
}

func parameterCapabilityValidationCases() []parameterCapabilityValidationCase {
	var cases []parameterCapabilityValidationCase
	for _, shape := range []string{"text", "mixed", "nested_tools", "base64"} {
		counts := []int{1, 16, 64, 256}
		if shape == "base64" {
			counts = []int{1, 8, 32}
		}
		for _, count := range counts {
			messages := make([]any, 0, count)
			for i := range count {
				message := map[string]any{"role": "user", "content": fmt.Sprintf("message %d: ", i) + strings.Repeat("context ", 64)}
				switch shape {
				case "mixed":
					switch i % 4 {
					case 0:
						message["content"] = []any{
							map[string]any{"type": "text", "text": strings.Repeat("quoted \"text\" \n", 128)},
							map[string]any{"type": "image_url", "image_url": map[string]any{"url": "https://media.example.test/image.png"}},
							map[string]any{"type": "video_url", "video_url": map[string]any{"url": "https://media.example.test/video.mp4"}},
						}
					case 1:
						message["role"], message["content"] = "assistant", nil
						message["tool_calls"] = []any{map[string]any{"id": fmt.Sprintf("call-%d", i), "type": "function", "function": map[string]any{"name": "inspect", "arguments": `{"nested":{"value":0,"enabled":false,"items":[null,{},[]]}}`}}}
					case 2:
						message["role"], message["tool_call_id"] = "tool", fmt.Sprintf("call-%d", i-1)
					case 3:
						message["content"] = []any{map[string]any{"type": "text", "text": "unicode: 中文 / 日本語 / 😀"}}
					}
				case "base64":
					message["content"] = []any{
						map[string]any{"type": "text", "text": "inspect this image"},
						map[string]any{"type": "image_url", "image_url": map[string]any{"url": "data:image/png;base64," + strings.Repeat("AAAA", 16*1024)}},
					}
				}
				messages = append(messages, message)
			}
			payload := map[string]any{"model": "validation-model", "messages": messages, "temperature": 0, "stream": false}
			if shape == "nested_tools" {
				properties := make(map[string]any)
				for _, key := range []string{"normal", "a.b", "*", "#", "@this", "quote\"key", "back\\slash", "中文"} {
					properties[key] = map[string]any{"type": "object", "description": "outer", "properties": map[string]any{
						"nested.key": map[string]any{"type": "string", "description": strings.Repeat("schema description ", 64)},
						"optional":   map[string]any{"type": []string{"string", "null"}, "description": "optional input"},
					}}
				}
				payload["tools"] = []any{
					map[string]any{"type": "function", "function": map[string]any{"name": "inspect", "parameters": map[string]any{"type": "object", "properties": properties}}},
					map[string]any{"type": "function", "function": map[string]any{"name": "empty", "parameters": map[string]any{"type": "object", "properties": map[string]any{}}}},
				}
				payload["metadata"] = map[string]any{"groups": []any{map[string]any{"a.b": map[string]any{"value": 0}, "#": map[string]any{"value": 3}}, map[string]any{}}}
			}
			body, err := kitutil.Marshal(payload)
			if err != nil {
				panic(err)
			}
			cases = append(cases, parameterCapabilityValidationCase{fmt.Sprintf("%s/messages_%d", shape, count), count, body})
		}
	}
	return cases
}

func parameterCapabilityValidationConfig() *dto.ParameterCapabilityConfig {
	participates, supported, nonempty := true, true, true
	zero, one, ten := 0.0, 1.0, 10.0
	return &dto.ParameterCapabilityConfig{Defaults: map[string]dto.ParameterCapability{
		"messages.*.content.*.image_url.url":                                {Supported: &supported, NonEmpty: &nonempty, ParticipateInSelection: &participates},
		"messages.*.content.*.video_url.url":                                {Supported: &supported, NonEmpty: &nonempty, ParticipateInSelection: &participates},
		"tools.*.function.parameters.properties.*.description":              {NonEmpty: &nonempty, ParticipateInSelection: &participates},
		"tools.*.function.parameters.properties.*.properties.*.description": {NonEmpty: &nonempty, ParticipateInSelection: &participates},
		"metadata.groups.*.*.value":                                         {Min: &zero, Max: &ten, ParticipateInSelection: &participates},
		"temperature":                                                       {Min: &zero, Max: &one, ParticipateInSelection: &participates},
		"stream":                                                            {AllowedValues: []string{"false", "true"}, ParticipateInSelection: &participates},
	}}
}

func TestParameterCapabilityComplexRequestMatrix(t *testing.T) {
	config := parameterCapabilityValidationConfig()
	require.NoError(t, config.Validate())
	for _, tc := range parameterCapabilityValidationCases() {
		t.Run(tc.name, func(t *testing.T) {
			original := append([]byte(nil), tc.body...)
			checker := NewSelectionCapabilityChecker(tc.body, nil)
			for _, model := range []string{"validation-model", "another-candidate", "retry-candidate"} {
				require.NoError(t, checker.Check(config, model))
			}
			result, changes, err := ApplyCapabilities(tc.body, config, "validation-model")
			require.NoError(t, err)
			assert.Empty(t, changes)
			assert.Equal(t, original, result, "a valid request must remain byte-for-byte unchanged")
			assert.Equal(t, original, tc.body, "selection must not mutate the original request")
			// A fresh candidate with an incompatible numeric bound must still be
			// rejected after the same body passed other candidates repeatedly.
			minimum, participates := 0.5, true
			reject := &dto.ParameterCapabilityConfig{Defaults: map[string]dto.ParameterCapability{
				"temperature": {Min: &minimum, ParticipateInSelection: &participates},
			}}
			var violation *CapabilityViolationError
			require.ErrorAs(t, checker.Check(reject, "incompatible"), &violation)
			assert.Equal(t, "temperature", violation.Parameter)
			assert.Equal(t, "value must be greater than or equal to 0.5", violation.Reason)
		})
	}
}

func BenchmarkParameterCapabilityRequestMatrix(b *testing.B) {
	config := parameterCapabilityValidationConfig()
	for _, tc := range parameterCapabilityValidationCases() {
		for _, candidates := range []int{1, 8} {
			for _, version := range []struct {
				name  string
				check func(*SelectionCapabilityChecker, *dto.ParameterCapabilityConfig, string) error
			}{
				{"V1", (*SelectionCapabilityChecker).Check},
				{"V2", (*SelectionCapabilityChecker).CheckV2},
			} {
				b.Run(fmt.Sprintf("%s/candidates_%d/%s", tc.name, candidates, version.name), func(b *testing.B) {
					b.ReportAllocs()
					b.SetBytes(int64(len(tc.body)))
					for b.Loop() {
						checker := NewSelectionCapabilityChecker(tc.body, nil)
						for range candidates {
							if err := version.check(checker, config, "validation-model"); err != nil {
								b.Fatal(err)
							}
						}
					}
					b.ReportMetric(float64(len(tc.body)), "body-B")
				})
			}
		}
	}
}

func TestSelectionCapabilityCheckerReevaluatesCandidateRules(t *testing.T) {
	participates, supported, required := true, true, false
	body := []byte(`{"messages":[{"content":[{"type":"image_url","image_url":{"url":"image"}},{"type":"text","text":"hello"}]}],"temperature":0,"stream":false}`)
	checker := NewSelectionCapabilityChecker(body, nil)
	config := &dto.ParameterCapabilityConfig{Defaults: map[string]dto.ParameterCapability{
		"messages.*.content.*.image_url": {Supported: &supported, ParticipateInSelection: &participates},
		"messages.*.content.*.missing":   {Required: &required, ParticipateInSelection: &participates},
	}}
	require.NoError(t, checker.Check(config, "vision"))
	supported = false
	var violation *CapabilityViolationError
	require.ErrorAs(t, checker.Check(config, "text-only"), &violation)
	assert.Equal(t, "messages.0.content.0.image_url", violation.Parameter)
	// Reusing path observations must never reuse a previous channel's decision.
	supported, required = true, true
	require.ErrorAs(t, checker.Check(config, "vision"), &violation)
	assert.Equal(t, "messages.0.content.0.missing", violation.Parameter)
	required = false
	require.NoError(t, checker.Check(config, "vision"))
	assert.JSONEq(t, `{"messages":[{"content":[{"type":"image_url","image_url":{"url":"image"}},{"type":"text","text":"hello"}]}],"temperature":0,"stream":false}`, string(body))

	other := NewSelectionCapabilityChecker([]byte(`{"messages":[{"content":"text only"}]}`), nil)
	supported = false
	require.NoError(t, other.Check(config, "text-only"), "another request must not inherit image observations")
}

func TestApplyCapabilitiesRefreshesObservationsAfterRewrites(t *testing.T) {
	disabled, participates := false, true
	limit := 1.0
	config := &dto.ParameterCapabilityConfig{Defaults: map[string]dto.ParameterCapability{
		"items.*.obsolete": {Supported: &disabled, OnViolation: dto.ParameterCapabilityActionDrop, ParticipateInSelection: &participates},
		"items.*.value":    {Max: &limit, OnViolation: dto.ParameterCapabilityActionClamp},
	}}
	result, changes, err := ApplyCapabilities([]byte(`{"items":[{"obsolete":true,"value":3},{"obsolete":false,"value":0}]}`), config, "model")
	require.NoError(t, err)
	assert.JSONEq(t, `{"items":[{"value":1},{"value":0}]}`, string(result))
	assert.Len(t, changes, 3)
	// Check the rewritten payload independently, including a previously dropped path.
	require.NoError(t, CheckSelectionCapabilities(result, config, "model"))
}

func TestSelectionCapabilityCheckerPreservesDuplicateObjectKeyLookups(t *testing.T) {
	disabled, participates := false, true
	config := &dto.ParameterCapabilityConfig{Defaults: map[string]dto.ParameterCapability{
		"items.*.image_url": {Supported: &disabled, ParticipateInSelection: &participates},
	}}
	for _, tc := range []struct {
		body          string
		wantViolation bool
	}{
		{`{"items":{"same":{"image_url":"image"},"same":{}}}`, true},
		{`{"items":{"same":{},"same":{"image_url":"image"}}}`, true},
		{`{"items":{"same":{},"same":{}}}`, false},
	} {
		err := NewSelectionCapabilityChecker([]byte(tc.body), nil).Check(config, "model")
		if tc.wantViolation {
			require.ErrorContains(t, err, "parameter is not supported")
		} else {
			require.NoError(t, err)
		}
	}
}

func TestSelectionCapabilityCheckerTracksExactRequestBodyAndSize(t *testing.T) {
	body := []byte(`{"messages":[]}`)
	size := int64(33)
	checker := NewSelectionCapabilityChecker(body, &size)
	assert.True(t, checker.Matches(body, &size))
	assert.False(t, checker.Matches(append([]byte(nil), body...), &size), "a replacement body needs new observations")
	assert.False(t, checker.Matches(body, nil), "unknown and exact request sizes are different")
	size = 32
	assert.False(t, checker.Matches(body, &size), "changed size metadata needs a new checker")
	limit, participates := 32.0, true
	config := &dto.ParameterCapabilityConfig{Defaults: map[string]dto.ParameterCapability{
		dto.ParameterCapabilityRequestBodySizeBytes: {Max: &limit, ParticipateInSelection: &participates},
	}}
	var violation *CapabilityViolationError
	require.ErrorAs(t, checker.Check(config, "model"), &violation)
	assert.Equal(t, "33", violation.Value, "the checker owns its original size metadata")
	require.NoError(t, NewSelectionCapabilityChecker(nil, nil).Check(config, "model"))
}

func TestParameterPresenceConstraints(t *testing.T) {
	for _, tc := range []struct {
		name, path, constraints, payload, wantPath, wantReason string
	}{
		{"missing required field", "value", `"required":true`, `{}`, "value", "parameter is required"},
		{"optional missing field", "value", `"non_empty":true`, `{}`, "", ""},
		{"required null is present", "value", `"required":true`, `{"value":null}`, "", ""},
		{"null is empty", "value", `"non_empty":true`, `{"value":null}`, "value", "value must not be empty"},
		{"blank string is empty", "value", `"non_empty":true`, `{"value":" \t\u0085"}`, "value", "value must not be empty"},
		{"empty object", "value", `"non_empty":true`, `{"value":{}}`, "value", "value must not be empty"},
		{"empty array", "value", `"non_empty":true`, `{"value":[]}`, "value", "value must not be empty"},
		{"zero is not empty", "value", `"non_empty":true`, `{"value":0}`, "", ""},
		{"false is not empty", "value", `"non_empty":true`, `{"value":false}`, "", ""},
		{"nonempty object", "value", `"non_empty":true`, `{"value":{"url":"video"}}`, "", ""},
		{"missing video URL", "messages.*.content.*.video_url.url", `"required":true,"non_empty":true`, `{"messages":[{"content":[{"type":"text","text":"hello"},{"type":"video_url","video_url":{}}]}]}`, "messages.0.content.1.video_url.url", "parameter is required"},
		{"blank video URL", "messages.*.content.*.video_url.url", `"required":true,"non_empty":true`, `{"messages":[{"content":[{"video_url":{"url":" "}}]}]}`, "messages.0.content.0.video_url.url", "value must not be empty"},
		{"text request has no video parent", "messages.*.content.*.video_url.url", `"required":true,"non_empty":true`, `{"messages":[{"content":[{"type":"text","text":"hello"}]}]}`, "", ""},
		{"empty wildcard collection", "messages.*.content.*.video_url.url", `"required":true`, `{"messages":[]}`, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var config dto.ParameterCapabilityConfig
			require.NoError(t, kitutil.Unmarshal([]byte(`{"defaults":{"`+tc.path+`":{`+tc.constraints+`,"participate_in_selection":true}}}`), &config))
			require.NoError(t, config.Validate())
			payload := []byte(tc.payload)
			selectionErr := CheckSelectionCapabilities(payload, &config, "model-a")
			v2SelectionErr := NewSelectionCapabilityChecker(payload, nil).CheckV2(&config, "model-a")
			v2FinalErr := CheckCapabilitiesV2(payload, nil, &config, "model-a")
			result, _, forwardingErr := ApplyCapabilities(payload, &config, "model-a")
			assert.Equal(t, tc.payload, string(payload), "selection must not mutate the request")
			for _, err := range []error{selectionErr, forwardingErr, v2SelectionErr, v2FinalErr} {
				if tc.wantReason == "" {
					require.NoError(t, err)
					continue
				}
				var violation *CapabilityViolationError
				require.ErrorAs(t, err, &violation)
				assert.Equal(t, tc.wantPath, violation.Parameter)
				assert.Equal(t, tc.wantReason, violation.Reason)
			}
			if tc.wantReason == "" {
				assert.JSONEq(t, tc.payload, string(result))
			}
		})
	}
}

func TestParameterPresenceOverridesAndSelectionOptOut(t *testing.T) {
	var config dto.ParameterCapabilityConfig
	require.NoError(t, kitutil.Unmarshal([]byte(`{"defaults":{"value":{"required":true,"non_empty":true,"participate_in_selection":false}},"rules":[{"selector":{"type":"exact","value":"optional"},"parameters":{"value":{"required":false,"non_empty":false}}}]}`), &config))
	require.NoError(t, config.Validate())
	require.NoError(t, CheckSelectionCapabilities([]byte(`{}`), &config, "model-a"))
	_, _, err := ApplyCapabilities([]byte(`{}`), &config, "model-a")
	require.ErrorContains(t, err, "parameter is required")
	result, _, err := ApplyCapabilities([]byte(`{}`), &config, "optional")
	require.NoError(t, err)
	assert.JSONEq(t, `{}`, string(result))
	result, _, err = ApplyCapabilities([]byte(`{"value":null}`), &config, "optional")
	require.NoError(t, err)
	assert.JSONEq(t, `{"value":null}`, string(result))
}

func TestParameterPresenceRejectsIncompatibleConfiguration(t *testing.T) {
	for _, configJSON := range []string{
		`{"defaults":{"value":{"required":true,"on_violation":"drop"}}}`,
		`{"defaults":{"value":{"non_empty":true,"on_violation":"clamp","min":0}}}`,
		`{"defaults":{"$request.body_size_bytes":{"required":true}}}`,
	} {
		var config dto.ParameterCapabilityConfig
		require.NoError(t, kitutil.Unmarshal([]byte(configJSON), &config))
		require.Error(t, config.Validate(), configJSON)
	}
}

func TestApplyCapabilitiesPreservesExplicitZeroAndClampsOutOfRangeValue(t *testing.T) {
	supported := true
	min := 0.0
	max := 1.0
	config := &dto.ParameterCapabilityConfig{Defaults: map[string]dto.ParameterCapability{
		"temperature": {
			Supported:   &supported,
			Min:         &min,
			Max:         &max,
			OnViolation: dto.ParameterCapabilityActionClamp,
		},
	}}

	zero, changes, err := ApplyCapabilities([]byte(`{"temperature":0}`), config, "model-a")
	require.NoError(t, err)
	assert.JSONEq(t, `{"temperature":0}`, string(zero))
	assert.Empty(t, changes)

	clamped, changes, err := ApplyCapabilities([]byte(`{"temperature":1.5}`), config, "model-a")
	require.NoError(t, err)
	assert.JSONEq(t, `{"temperature":1}`, string(clamped))
	require.Len(t, changes, 1)
	assert.Equal(t, dto.ParameterCapabilityActionClamp, changes[0].Action)
}

func TestApplyCapabilitiesRejectsOrDropsUnsupportedParameter(t *testing.T) {
	disabled := false
	rejectConfig := &dto.ParameterCapabilityConfig{Defaults: map[string]dto.ParameterCapability{
		"top_k": {Supported: &disabled},
	}}

	_, _, err := ApplyCapabilities([]byte(`{"top_k":10}`), rejectConfig, "model-a")
	var violation *CapabilityViolationError
	require.ErrorAs(t, err, &violation)
	assert.Equal(t, "top_k", violation.Parameter)

	dropConfig := &dto.ParameterCapabilityConfig{Defaults: map[string]dto.ParameterCapability{
		"top_k": {Supported: &disabled, OnViolation: dto.ParameterCapabilityActionDrop},
	}}
	dropped, changes, err := ApplyCapabilities([]byte(`{"model":"model-a","top_k":10}`), dropConfig, "model-a")
	require.NoError(t, err)
	assert.JSONEq(t, `{"model":"model-a"}`, string(dropped))
	require.Len(t, changes, 1)
	assert.Equal(t, "top_k", changes[0].Parameter)
}

func TestApplyCapabilitiesLeavesMissingParameterAbsent(t *testing.T) {
	min := 0.0
	config := &dto.ParameterCapabilityConfig{Defaults: map[string]dto.ParameterCapability{
		"temperature": {Min: &min},
	}}

	result, changes, err := ApplyCapabilities([]byte(`{"model":"model-a"}`), config, "model-a")
	require.NoError(t, err)
	assert.JSONEq(t, `{"model":"model-a"}`, string(result))
	assert.Empty(t, changes)
}

func TestApplyCapabilitiesCanDropNonNumericValueForNumericConstraint(t *testing.T) {
	max := 1.0
	config := &dto.ParameterCapabilityConfig{Defaults: map[string]dto.ParameterCapability{
		"temperature": {Max: &max, OnViolation: dto.ParameterCapabilityActionDrop},
	}}

	result, changes, err := ApplyCapabilities([]byte(`{"model":"model-a","temperature":"high"}`), config, "model-a")
	require.NoError(t, err)
	assert.JSONEq(t, `{"model":"model-a"}`, string(result))
	require.Len(t, changes, 1)
	assert.Equal(t, dto.ParameterCapabilityActionDrop, changes[0].Action)
}

func TestApplyCapabilitiesRejectsUnsupportedValueMatchedThroughArrayWildcards(t *testing.T) {
	disabled := false
	config := &dto.ParameterCapabilityConfig{Defaults: map[string]dto.ParameterCapability{
		"messages.*.content.*.image_url": {
			Supported: &disabled,
		},
	}}
	request := []byte(`{
		"messages": [
			{"role":"system","content":"describe the image"},
			{"role":"user","content":[
				{"type":"text","text":"what is this?"},
				{"type":"image_url","image_url":{"url":"data:image/png;base64,AA=="}}
			]}
		]
	}`)

	_, _, err := ApplyCapabilities(request, config, "vision-disabled-model")
	var violation *CapabilityViolationError
	require.ErrorAs(t, err, &violation)
	assert.Equal(t, "messages.1.content.1.image_url", violation.Parameter)
	assert.Equal(t, "parameter is not supported", violation.Reason)
}

func TestCheckSelectionCapabilitiesRejectsParticipatingWildcardConstraintWithoutMutatingRequest(t *testing.T) {
	disabled := false
	participates := true
	config := &dto.ParameterCapabilityConfig{Defaults: map[string]dto.ParameterCapability{
		"messages.*.content.*.image_url": {
			Supported:              &disabled,
			OnViolation:            dto.ParameterCapabilityActionDrop,
			ParticipateInSelection: &participates,
		},
	}}
	request := []byte(`{"messages":[{"role":"user","content":[{"type":"image_url","image_url":{"url":"data:image/png;base64,AA=="}}]}]}`)
	original := append([]byte(nil), request...)

	err := CheckSelectionCapabilities(request, config, "vision-disabled-model")
	var violation *CapabilityViolationError
	require.ErrorAs(t, err, &violation)
	assert.Equal(t, "messages.0.content.0.image_url", violation.Parameter)
	assert.Equal(t, original, request)
}

func TestCheckSelectionCapabilitiesIgnoresNonParticipatingAndMissingParameters(t *testing.T) {
	disabled := false
	participates := false
	config := &dto.ParameterCapabilityConfig{Defaults: map[string]dto.ParameterCapability{
		"messages.*.content.*.image_url": {
			Supported:              &disabled,
			ParticipateInSelection: &participates,
		},
		"tools": {Supported: &disabled},
	}}

	require.NoError(t, CheckSelectionCapabilities(
		[]byte(`{"messages":[{"role":"user","content":[{"type":"image_url","image_url":{"url":"https://example.com/a.png"}}]}]}`),
		config,
		"model-a",
	))

	participates = true
	require.NoError(t, CheckSelectionCapabilities([]byte(`{"messages":[{"role":"user","content":"hello"}]}`), config, "model-a"))
}

func TestApplyCapabilitiesDropsEveryArrayEntryMatchedByWildcard(t *testing.T) {
	disabled := false
	config := &dto.ParameterCapabilityConfig{Defaults: map[string]dto.ParameterCapability{
		"tools.*": {Supported: &disabled, OnViolation: dto.ParameterCapabilityActionDrop},
	}}

	result, changes, err := ApplyCapabilities(
		[]byte(`{"tools":[{"name":"a"},{"name":"b"},{"name":"c"}]}`),
		config,
		"model-a",
	)

	require.NoError(t, err)
	assert.JSONEq(t, `{"tools":[]}`, string(result))
	assert.Len(t, changes, 3)
}

func TestRequestBodySizeCapabilityFiltersSelectionWithoutMutatingPayload(t *testing.T) {
	max := 1024.0
	participates := true
	config := &dto.ParameterCapabilityConfig{Defaults: map[string]dto.ParameterCapability{
		dto.ParameterCapabilityRequestBodySizeBytes: {
			Max:                    &max,
			ParticipateInSelection: &participates,
		},
		"tools.*": {ParticipateInSelection: &participates},
	}}
	payload := []byte(`{"model":"model-a"}`)
	maxBoundarySize := int64(1024)
	oversizedBody := int64(1025)

	require.NoError(t, CheckSelectionCapabilitiesWithBodySize(nil, &maxBoundarySize, config, "model-a"))
	require.NoError(t, CheckSelectionCapabilitiesWithBodySize(nil, nil, config, "model-a"))
	err := CheckSelectionCapabilitiesWithBodySize(nil, &oversizedBody, config, "model-a")
	var violation *CapabilityViolationError
	require.ErrorAs(t, err, &violation)
	assert.Equal(t, dto.ParameterCapabilityRequestBodySizeBytes, violation.Parameter)
	assert.Equal(t, "1025", violation.Value)

	result, changes, err := ApplyCapabilities(payload, config, "model-a")
	require.NoError(t, err)
	assert.Equal(t, payload, result)
	assert.Empty(t, changes)
}
