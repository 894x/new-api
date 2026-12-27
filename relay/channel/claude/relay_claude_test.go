package claude

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/relayconvert"
	"github.com/QuantumNous/new-api/relaykit/relayconvert/convmeta"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/tokenkit"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func commonPointer[T any](value T) *T {
	return &value
}

func TestClaudeStreamFinalUsageEstimatesOnlyUncountedUsage(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct {
		name, startUsage, deltaUsage, stopReason string // no deltaUsage: the stream broke before message_delta
		streamText                               bool
		wantInput, wantOutput                    int
		wantLocalCount                           bool
	}{
		{name: "cache-only refusal keeps zeros", startUsage: `{"input_tokens":0,"output_tokens":0,"cache_creation_input_tokens":20000,"cache_creation":{"ephemeral_5m_input_tokens":0,"ephemeral_1h_input_tokens":20000}}`, deltaUsage: `{"output_tokens":0}`, stopReason: "refusal"},
		{name: "broken stream keeps cache-only input", startUsage: `{"input_tokens":0,"output_tokens":1,"cache_read_input_tokens":50000}`, streamText: true, wantOutput: 2, wantLocalCount: true},
		{name: "zeros after streamed text are estimated", startUsage: `{"input_tokens":0,"output_tokens":0}`, deltaUsage: `{"output_tokens":0}`, stopReason: "end_turn", streamText: true, wantInput: 1200, wantOutput: 2, wantLocalCount: true},
		{name: "zero delta input keeps start input", startUsage: `{"input_tokens":1000,"output_tokens":1}`, deltaUsage: `{"input_tokens":0,"output_tokens":50}`, stopReason: "end_turn", streamText: true, wantInput: 1000, wantOutput: 50},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
			info := &relaycommon.RelayInfo{RelayFormat: types.RelayFormatClaude, ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: "claude-opus-4-8"}}
			info.SetEstimatePromptTokens(1200)
			state := &ClaudeResponseInfo{Usage: &dto.Usage{}}
			start := fmt.Sprintf(`{"type":"message_start","message":{"id":"msg_1","model":"claude-opus-4-8","usage":%s}}`, tc.startUsage)
			require.Nil(t, HandleStreamResponseData(c, info, state, start))
			if tc.streamText {
				require.Nil(t, HandleStreamResponseData(c, info, state, `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"hello"}}`))
			}
			if tc.deltaUsage != "" {
				delta := fmt.Sprintf(`{"type":"message_delta","delta":{"stop_reason":%q},"usage":%s}`, tc.stopReason, tc.deltaUsage)
				require.Nil(t, HandleStreamResponseData(c, info, state, delta))
				require.Nil(t, HandleStreamResponseData(c, info, state, `{"type":"message_stop"}`))
			}
			HandleStreamFinalResponse(c, info, state)
			assert.Equal(t, tc.wantInput, state.Usage.PromptTokens)
			assert.Equal(t, tc.wantOutput, state.Usage.CompletionTokens)
			assert.Equal(t, tc.wantLocalCount, common.GetContextKeyBool(c, constant.ContextKeyLocalCountTokens))
			canonical, ok := state.Usage.BillingUsage.CanonicalUsage()
			require.True(t, ok)
			assert.Equal(t, tc.wantInput, canonical.PromptTokens, "settlement must bill the same input")
			assert.Equal(t, tc.wantOutput, canonical.CompletionTokens)
		})
	}
}

func TestResponseOpenAI2ClaudeToolUseInputIsObject(t *testing.T) {
	tests := []struct {
		name string
		args string
		want map[string]any
	}{
		{name: "object", args: `{"q":"x"}`, want: map[string]any{"q": "x"}},
		{name: "empty", args: "", want: map[string]any{}},
		{name: "invalid", args: "{", want: map[string]any{}},
		{name: "null", args: "null", want: map[string]any{}},
		{name: "array", args: `["x"]`, want: map[string]any{}},
		{name: "string", args: `"x"`, want: map[string]any{}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			msg := dto.Message{Role: "assistant"}
			msg.SetToolCalls([]dto.ToolCallRequest{
				{
					ID:   "call_1",
					Type: "function",
					Function: dto.FunctionRequest{
						Name:      "lookup",
						Arguments: tt.args,
					},
				},
			})
			resp := relayconvert.ResponseOpenAI2Claude(&dto.OpenAITextResponse{
				Id:    "chatcmpl_1",
				Model: "gpt-test",
				Choices: []dto.OpenAITextResponseChoice{
					{Message: msg, FinishReason: "tool_calls"},
				},
			}, nil)

			require.Len(t, resp.Content, 1)
			assert.Equal(t, "tool_use", resp.Content[0].Type)
			encoded, err := common.Marshal(resp.Content[0].Input)
			require.NoError(t, err)
			want, err := common.Marshal(tt.want)
			require.NoError(t, err)
			assert.Equal(t, string(want), string(encoded))
		})
	}
}

func TestFormatClaudeResponseInfo_MessageStart(t *testing.T) {
	claudeInfo := &ClaudeResponseInfo{
		Usage: &dto.Usage{},
	}
	claudeResponse := &dto.ClaudeResponse{
		Type: "message_start",
		Message: &dto.ClaudeMediaMessage{
			Id:    "msg_123",
			Model: "claude-3-5-sonnet",
			Usage: &dto.ClaudeUsage{
				InputTokens:              100,
				OutputTokens:             1,
				CacheCreationInputTokens: 50,
				CacheReadInputTokens:     30,
			},
		},
	}

	ok := FormatClaudeResponseInfo(claudeResponse, nil, claudeInfo)
	if !ok {
		t.Fatal("expected true")
	}
	if claudeInfo.Usage.PromptTokens != 100 {
		t.Errorf("PromptTokens = %d, want 100", claudeInfo.Usage.PromptTokens)
	}
	if claudeInfo.Usage.PromptTokensDetails.CachedTokens != 30 {
		t.Errorf("CachedTokens = %d, want 30", claudeInfo.Usage.PromptTokensDetails.CachedTokens)
	}
	if claudeInfo.Usage.PromptTokensDetails.CachedCreationTokens != 50 {
		t.Errorf("CachedCreationTokens = %d, want 50", claudeInfo.Usage.PromptTokensDetails.CachedCreationTokens)
	}
	if claudeInfo.ResponseId != "msg_123" {
		t.Errorf("ResponseId = %s, want msg_123", claudeInfo.ResponseId)
	}
	if claudeInfo.Model != "claude-3-5-sonnet" {
		t.Errorf("Model = %s, want claude-3-5-sonnet", claudeInfo.Model)
	}
}

func TestFormatClaudeResponseInfo_MessageDelta_FullUsage(t *testing.T) {
	// message_start 先积累 usage
	claudeInfo := &ClaudeResponseInfo{
		Usage: &dto.Usage{
			PromptTokens: 100,
			PromptTokensDetails: dto.InputTokenDetails{
				CachedTokens:         30,
				CachedCreationTokens: 50,
			},
			CompletionTokens: 1,
		},
	}

	// message_delta 带完整 usage（原生 Anthropic 场景）
	claudeResponse := &dto.ClaudeResponse{
		Type: "message_delta",
		Usage: &dto.ClaudeUsage{
			InputTokens:              100,
			OutputTokens:             200,
			CacheCreationInputTokens: 50,
			CacheReadInputTokens:     30,
		},
	}

	ok := FormatClaudeResponseInfo(claudeResponse, nil, claudeInfo)
	if !ok {
		t.Fatal("expected true")
	}
	if claudeInfo.Usage.PromptTokens != 100 {
		t.Errorf("PromptTokens = %d, want 100", claudeInfo.Usage.PromptTokens)
	}
	if claudeInfo.Usage.CompletionTokens != 200 {
		t.Errorf("CompletionTokens = %d, want 200", claudeInfo.Usage.CompletionTokens)
	}
	if claudeInfo.Usage.TotalTokens != 300 {
		t.Errorf("TotalTokens = %d, want 300", claudeInfo.Usage.TotalTokens)
	}
	if !claudeInfo.Done {
		t.Error("expected Done = true")
	}
}

func TestFormatClaudeResponseInfo_MessageDelta_OnlyOutputTokens(t *testing.T) {
	// 模拟 Bedrock: message_start 已积累 usage
	claudeInfo := &ClaudeResponseInfo{
		Usage: &dto.Usage{
			PromptTokens: 100,
			PromptTokensDetails: dto.InputTokenDetails{
				CachedTokens:         30,
				CachedCreationTokens: 50,
			},
			CompletionTokens:            1,
			ClaudeCacheCreation5mTokens: 10,
			ClaudeCacheCreation1hTokens: 20,
		},
	}

	// Bedrock 的 message_delta 只有 output_tokens，缺少 input_tokens 和 cache 字段
	claudeResponse := &dto.ClaudeResponse{
		Type: "message_delta",
		Usage: &dto.ClaudeUsage{
			OutputTokens: 200,
			// InputTokens, CacheCreationInputTokens, CacheReadInputTokens 都是 0
		},
	}

	ok := FormatClaudeResponseInfo(claudeResponse, nil, claudeInfo)
	if !ok {
		t.Fatal("expected true")
	}
	// PromptTokens 应保持 message_start 的值（因为 message_delta 的 InputTokens=0，不更新）
	if claudeInfo.Usage.PromptTokens != 100 {
		t.Errorf("PromptTokens = %d, want 100", claudeInfo.Usage.PromptTokens)
	}
	if claudeInfo.Usage.CompletionTokens != 200 {
		t.Errorf("CompletionTokens = %d, want 200", claudeInfo.Usage.CompletionTokens)
	}
	if claudeInfo.Usage.TotalTokens != 300 {
		t.Errorf("TotalTokens = %d, want 300", claudeInfo.Usage.TotalTokens)
	}
	// cache 字段应保持 message_start 的值
	if claudeInfo.Usage.PromptTokensDetails.CachedTokens != 30 {
		t.Errorf("CachedTokens = %d, want 30", claudeInfo.Usage.PromptTokensDetails.CachedTokens)
	}
	if claudeInfo.Usage.PromptTokensDetails.CachedCreationTokens != 50 {
		t.Errorf("CachedCreationTokens = %d, want 50", claudeInfo.Usage.PromptTokensDetails.CachedCreationTokens)
	}
	if claudeInfo.Usage.ClaudeCacheCreation5mTokens != 10 {
		t.Errorf("ClaudeCacheCreation5mTokens = %d, want 10", claudeInfo.Usage.ClaudeCacheCreation5mTokens)
	}
	if claudeInfo.Usage.ClaudeCacheCreation1hTokens != 20 {
		t.Errorf("ClaudeCacheCreation1hTokens = %d, want 20", claudeInfo.Usage.ClaudeCacheCreation1hTokens)
	}
	if !claudeInfo.Done {
		t.Error("expected Done = true")
	}
}

func TestFormatClaudeResponseInfo_NilClaudeInfo(t *testing.T) {
	claudeResponse := &dto.ClaudeResponse{Type: "message_start"}
	ok := FormatClaudeResponseInfo(claudeResponse, nil, nil)
	if ok {
		t.Error("expected false for nil claudeInfo")
	}
}

func TestFormatClaudeResponseInfo_ContentBlockDelta(t *testing.T) {
	text := "hello"
	claudeInfo := &ClaudeResponseInfo{
		Usage:        &dto.Usage{},
		ResponseText: strings.Builder{},
	}
	claudeResponse := &dto.ClaudeResponse{
		Type: "content_block_delta",
		Delta: &dto.ClaudeMediaMessage{
			Text: &text,
		},
	}

	ok := FormatClaudeResponseInfo(claudeResponse, nil, claudeInfo)
	if !ok {
		t.Fatal("expected true")
	}
	if claudeInfo.ResponseText.String() != "hello" {
		t.Errorf("ResponseText = %q, want %q", claudeInfo.ResponseText.String(), "hello")
	}
}

// A stream cut off during an agent tool call must still estimate the call's
// output tokens when the final usage never arrives.
func TestClaudeStreamFallbackCountsInterruptedToolUse(t *testing.T) {
	claudeInfo := &ClaudeResponseInfo{Usage: &dto.Usage{}}
	events := []*dto.ClaudeResponse{
		{Type: "content_block_start", ContentBlock: &dto.ClaudeMediaMessage{Type: "tool_use", Id: "toolu_1", Name: "read_file"}},
		{Type: "content_block_delta", Delta: &dto.ClaudeMediaMessage{Type: "input_json_delta", PartialJson: commonPointer(`{"path":`)}},
		{Type: "content_block_delta", Delta: &dto.ClaudeMediaMessage{Type: "input_json_delta", PartialJson: commonPointer(`"main.go"}`)}},
	}
	for _, event := range events {
		require.True(t, FormatClaudeResponseInfo(event, nil, claudeInfo))
	}
	require.Equal(t, `read_file{"path":"main.go"}`, claudeInfo.ResponseText.String())

	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	info := &relaycommon.RelayInfo{
		RelayFormat: types.RelayFormatClaude,
		ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: "claude-sonnet-5"},
	}
	info.SetEstimatePromptTokens(100)
	HandleStreamFinalResponse(c, info, claudeInfo)

	// Text estimate plus the per-tool_use framing the upstream bills.
	assert.Equal(t, tokenkit.Estimate("claude-sonnet-5", `read_file{"path":"main.go"}`)+40, claudeInfo.Usage.CompletionTokens)
	assert.Equal(t, 100, claudeInfo.Usage.PromptTokens)
}

func TestBuildOpenAIStyleUsageFromClaudeUsage(t *testing.T) {
	usage := &dto.Usage{
		PromptTokens:     100,
		CompletionTokens: 20,
		PromptTokensDetails: dto.InputTokenDetails{
			CachedTokens:         30,
			CachedCreationTokens: 50,
		},
		ClaudeCacheCreation5mTokens: 10,
		ClaudeCacheCreation1hTokens: 20,
		UsageSemantic:               "anthropic",
	}

	openAIUsage := buildOpenAIStyleUsageFromClaudeUsage(usage)

	if openAIUsage.PromptTokens != 180 {
		t.Fatalf("PromptTokens = %d, want 180", openAIUsage.PromptTokens)
	}
	if openAIUsage.InputTokens != 180 {
		t.Fatalf("InputTokens = %d, want 180", openAIUsage.InputTokens)
	}
	if openAIUsage.TotalTokens != 200 {
		t.Fatalf("TotalTokens = %d, want 200", openAIUsage.TotalTokens)
	}
	if openAIUsage.UsageSemantic != "openai" {
		t.Fatalf("UsageSemantic = %s, want openai", openAIUsage.UsageSemantic)
	}
	if openAIUsage.UsageSource != "anthropic" {
		t.Fatalf("UsageSource = %s, want anthropic", openAIUsage.UsageSource)
	}
}

func TestBuildOpenAIStyleUsageFromClaudeUsagePreservesCacheCreationRemainder(t *testing.T) {
	tests := []struct {
		name                    string
		cachedCreationTokens    int
		cacheCreationTokens5m   int
		cacheCreationTokens1h   int
		expectedTotalInputToken int
	}{
		{
			name:                    "prefers aggregate when it includes remainder",
			cachedCreationTokens:    50,
			cacheCreationTokens5m:   10,
			cacheCreationTokens1h:   20,
			expectedTotalInputToken: 180,
		},
		{
			name:                    "falls back to split tokens when aggregate missing",
			cachedCreationTokens:    0,
			cacheCreationTokens5m:   10,
			cacheCreationTokens1h:   20,
			expectedTotalInputToken: 160,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			usage := &dto.Usage{
				PromptTokens:     100,
				CompletionTokens: 20,
				PromptTokensDetails: dto.InputTokenDetails{
					CachedTokens:         30,
					CachedCreationTokens: tt.cachedCreationTokens,
				},
				ClaudeCacheCreation5mTokens: tt.cacheCreationTokens5m,
				ClaudeCacheCreation1hTokens: tt.cacheCreationTokens1h,
				UsageSemantic:               "anthropic",
			}

			openAIUsage := buildOpenAIStyleUsageFromClaudeUsage(usage)

			if openAIUsage.PromptTokens != tt.expectedTotalInputToken {
				t.Fatalf("PromptTokens = %d, want %d", openAIUsage.PromptTokens, tt.expectedTotalInputToken)
			}
			if openAIUsage.InputTokens != tt.expectedTotalInputToken {
				t.Fatalf("InputTokens = %d, want %d", openAIUsage.InputTokens, tt.expectedTotalInputToken)
			}
		})
	}
}

func TestBuildOpenAIStyleUsageFromClaudeUsageKeepsAggregateCacheCreationTTLUnknown(t *testing.T) {
	usage := &dto.Usage{
		PromptTokens:     100,
		CompletionTokens: 20,
		PromptTokensDetails: dto.InputTokenDetails{
			CachedTokens:         30,
			CachedCreationTokens: 50,
		},
		UsageSemantic: "anthropic",
	}

	openAIUsage := buildOpenAIStyleUsageFromClaudeUsage(usage)

	assert.Zero(t, openAIUsage.ClaudeCacheCreation5mTokens)
	assert.Zero(t, openAIUsage.ClaudeCacheCreation1hTokens)
	assert.Equal(t, 50, openAIUsage.PromptTokensDetails.CacheWriteTokens)
}

func applyOpenAIChatReasoningThroughHandlerOrder(t *testing.T, original dto.GeneralOpenAIRequest) (*dto.GeneralOpenAIRequest, *relaycommon.RelayInfo) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())

	info := &relaycommon.RelayInfo{
		OriginModelName: original.Model,
		Request:         &original,
		ChannelMeta: &relaycommon.ChannelMeta{
			UpstreamModelName: original.Model,
		},
	}
	outbound, err := common.DeepCopy(&original)
	require.NoError(t, err)
	require.NoError(t, helper.ModelMappedHelper(c, info, outbound))
	err = helper.ApplyReasoningModelSuffix(nil, info, outbound)
	require.NoError(t, err)
	return outbound, info
}

func TestOpenAIChatRequestToClaudeMessages_ClaudeOpus48HighUsesAdaptiveThinking(t *testing.T) {
	original := dto.GeneralOpenAIRequest{
		Model:       "claude-opus-4-8-high",
		Temperature: commonPointer(0.7),
		TopP:        commonPointer(0.9),
		TopK:        commonPointer(40),
		Messages: []dto.Message{
			{
				Role:    "user",
				Content: "hello",
			},
		},
	}

	outbound, info := applyOpenAIChatReasoningThroughHandlerOrder(t, original)
	claudeRequest, err := relayconvert.OpenAIChatRequestToClaudeMessages(nil, info, *outbound)
	require.NoError(t, err)
	require.Equal(t, "claude-opus-4-8", claudeRequest.Model)
	require.NotNil(t, claudeRequest.Thinking)
	require.Equal(t, "adaptive", claudeRequest.Thinking.Type)
	require.Equal(t, "summarized", claudeRequest.Thinking.Display)
	require.JSONEq(t, `{"effort":"high"}`, string(claudeRequest.OutputConfig))
	require.Nil(t, claudeRequest.Temperature)
	require.Nil(t, claudeRequest.TopP)
	require.Nil(t, claudeRequest.TopK)
}

func TestOpenAIChatRequestToClaudeMessages_ClaudeOpus48ThinkingUsesAdaptiveHighEffort(t *testing.T) {
	original := dto.GeneralOpenAIRequest{
		Model:       "claude-opus-4-8-thinking",
		Temperature: commonPointer(0.7),
		TopP:        commonPointer(0.9),
		TopK:        commonPointer(40),
		Messages: []dto.Message{
			{
				Role:    "user",
				Content: "hello",
			},
		},
	}

	outbound, info := applyOpenAIChatReasoningThroughHandlerOrder(t, original)
	claudeRequest, err := relayconvert.OpenAIChatRequestToClaudeMessages(nil, info, *outbound)
	require.NoError(t, err)
	require.Equal(t, "claude-opus-4-8", claudeRequest.Model)
	require.NotNil(t, claudeRequest.Thinking)
	require.Equal(t, "adaptive", claudeRequest.Thinking.Type)
	require.Equal(t, "summarized", claudeRequest.Thinking.Display)
	require.JSONEq(t, `{"effort":"high"}`, string(claudeRequest.OutputConfig))
	require.Nil(t, claudeRequest.Temperature)
	require.Nil(t, claudeRequest.TopP)
	require.Nil(t, claudeRequest.TopK)
}

func TestClaudeResponsesOnlyExposeClientProtocolUsage(t *testing.T) {
	gin.SetMode(gin.TestMode)

	t.Run("non-stream response", func(t *testing.T) {
		recorder := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(recorder)
		info := &relaycommon.RelayInfo{RelayFormat: types.RelayFormatClaude}
		claudeInfo := &ClaudeResponseInfo{Usage: &dto.Usage{}}
		data := []byte(`{"type":"message","content":[{"type":"text","text":"hi"}],"usage":{"input_tokens":9,"output_tokens":3,"cache_read_input_tokens":2,"usage_semantic":"openai","usage_source":"oai_chat","billing_usage":{"source":"oai_chat","semantic":"openai","openai_usage":{"prompt_tokens":11,"completion_tokens":3,"total_tokens":14}}},"vendor_meta":{"trace_id":"trace_001"}}`)

		apiErr := HandleClaudeResponseData(c, info, claudeInfo, nil, data)
		require.Nil(t, apiErr)
		body := recorder.Body.String()
		assert.False(t, gjson.Get(body, "usage.billing_usage").Exists())
		assert.False(t, gjson.Get(body, "usage.usage_semantic").Exists())
		assert.False(t, gjson.Get(body, "usage.usage_source").Exists())
		assert.EqualValues(t, 9, gjson.Get(body, "usage.input_tokens").Int())
		assert.EqualValues(t, 3, gjson.Get(body, "usage.output_tokens").Int())
		assert.EqualValues(t, 2, gjson.Get(body, "usage.cache_read_input_tokens").Int())
		assert.Equal(t, "trace_001", gjson.Get(body, "vendor_meta.trace_id").String())
		require.NotNil(t, claudeInfo.Usage.BillingUsage)
		assert.Equal(t, dto.BillingUsageSemanticOpenAI, claudeInfo.Usage.BillingUsage.Semantic)
		billingUsage, ok := claudeInfo.Usage.BillingUsage.CanonicalUsage()
		require.True(t, ok)
		assert.Equal(t, 11, billingUsage.PromptTokens)
	})

	conversionTests := []struct {
		name         string
		relayFormat  types.RelayFormat
		keptField    string
		removedField string
	}{
		{name: "converted to chat", relayFormat: types.RelayFormatOpenAI, keptField: "prompt_tokens", removedField: "input_tokens"},
		{name: "converted to responses", relayFormat: types.RelayFormatOpenAIResponses, keptField: "input_tokens", removedField: "prompt_tokens"},
	}
	for _, tt := range conversionTests {
		t.Run(tt.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(recorder)
			info := &relaycommon.RelayInfo{
				RelayFormat: tt.relayFormat,
				ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: "kimi-k3"},
			}
			claudeInfo := &ClaudeResponseInfo{Usage: &dto.Usage{}}
			data := []byte(`{"type":"message","content":[{"type":"text","text":"hi"}],"usage":{"input_tokens":9,"output_tokens":3,"cache_read_input_tokens":2,"billing_usage":{"source":"claude_messages","semantic":"anthropic","claude_usage":{"input_tokens":9,"output_tokens":3,"cache_read_input_tokens":2}}}}`)

			apiErr := HandleClaudeResponseData(c, info, claudeInfo, nil, data)
			require.Nil(t, apiErr)
			body := recorder.Body.String()
			assert.True(t, gjson.Get(body, "usage."+tt.keptField).Exists())
			assert.False(t, gjson.Get(body, "usage."+tt.removedField).Exists())
			assert.False(t, gjson.Get(body, "usage.billing_usage").Exists())
			assert.False(t, gjson.Get(body, "usage.usage_semantic").Exists())
			assert.False(t, gjson.Get(body, "usage.usage_source").Exists())
			require.NotNil(t, claudeInfo.Usage.BillingUsage)
			assert.Equal(t, dto.BillingUsageSemanticAnthropic, claudeInfo.Usage.BillingUsage.Semantic)
		})
	}

	streamTests := []struct {
		name        string
		data        string
		billingPath string
		inputPath   string
	}{
		{
			name:        "message start",
			data:        `{"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"kimi-k3.1-pro","content":[],"usage":{"input_tokens":9,"output_tokens":1,"usage_semantic":"openai","usage_source":"oai_chat","billing_usage":{"source":"oai_chat","semantic":"openai","openai_usage":{"prompt_tokens":9,"completion_tokens":1,"total_tokens":10}}}}}`,
			billingPath: "message.usage.billing_usage",
			inputPath:   "message.usage.input_tokens",
		},
		{
			name:        "message delta",
			data:        `{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"input_tokens":9,"output_tokens":3,"cache_read_input_tokens":2,"usage_semantic":"openai","usage_source":"oai_chat","billing_usage":{"source":"oai_chat","semantic":"openai","openai_usage":{"prompt_tokens":11,"completion_tokens":3,"total_tokens":14}}}}`,
			billingPath: "usage.billing_usage",
			inputPath:   "usage.input_tokens",
		},
	}
	for _, tt := range streamTests {
		t.Run(tt.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(recorder)
			info := &relaycommon.RelayInfo{
				RelayFormat: types.RelayFormatClaude,
				ChannelMeta: &relaycommon.ChannelMeta{},
			}
			claudeInfo := &ClaudeResponseInfo{Usage: &dto.Usage{}}

			apiErr := HandleStreamResponseData(c, info, claudeInfo, tt.data)
			require.Nil(t, apiErr)
			_, body, found := strings.Cut(recorder.Body.String(), "data: ")
			require.True(t, found)
			body = strings.TrimSpace(body)
			assert.False(t, gjson.Get(body, tt.billingPath).Exists())
			usagePath := strings.TrimSuffix(tt.billingPath, "billing_usage")
			assert.False(t, gjson.Get(body, usagePath+"usage_semantic").Exists())
			assert.False(t, gjson.Get(body, usagePath+"usage_source").Exists())
			assert.EqualValues(t, 9, gjson.Get(body, tt.inputPath).Int())
			require.NotNil(t, claudeInfo.Usage.BillingUsage)
			assert.Equal(t, dto.BillingUsageSemanticOpenAI, claudeInfo.Usage.BillingUsage.Semantic)
		})
	}
}

func TestMessagesCacheUsageResponseContract(t *testing.T) {
	gin.SetMode(gin.TestMode)
	tests := []struct {
		name      string
		breakdown *dto.ClaudeCacheCreationUsage
		want      string
	}{
		{name: "5m", breakdown: &dto.ClaudeCacheCreationUsage{Ephemeral5mInputTokens: 2048}, want: `{"ephemeral_5m_input_tokens":2048,"ephemeral_1h_input_tokens":0}`},
		{name: "1h", breakdown: &dto.ClaudeCacheCreationUsage{Ephemeral1hInputTokens: 2048}, want: `{"ephemeral_5m_input_tokens":0,"ephemeral_1h_input_tokens":2048}`},
		{name: "mixed", breakdown: &dto.ClaudeCacheCreationUsage{Ephemeral5mInputTokens: 1024, Ephemeral1hInputTokens: 1024}, want: `{"ephemeral_5m_input_tokens":1024,"ephemeral_1h_input_tokens":1024}`},
		{name: "partial", breakdown: &dto.ClaudeCacheCreationUsage{Ephemeral5mInputTokens: 512, Ephemeral1hInputTokens: 256}, want: `{"ephemeral_5m_input_tokens":512,"ephemeral_1h_input_tokens":256}`},
		{name: "explicit zeros", breakdown: &dto.ClaudeCacheCreationUsage{}, want: `{"ephemeral_5m_input_tokens":0,"ephemeral_1h_input_tokens":0}`},
		{name: "aggregate only"},
	}
	for _, tt := range tests {
		for _, mode := range []string{"native JSON", "native SSE", "converted JSON", "converted SSE", "round trip JSON"} {
			t.Run(tt.name+"/"+mode, func(t *testing.T) {
				recorder := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(recorder)
				c.Request = httptest.NewRequest("POST", "/v1/messages", nil)
				info := &relaycommon.RelayInfo{
					RelayFormat: types.RelayFormatClaude,
					ChannelMeta: &relaycommon.ChannelMeta{},
				}
				claudeInfo := &ClaudeResponseInfo{Usage: &dto.Usage{}}
				nativeUsage := &dto.ClaudeUsage{
					InputTokens:              62,
					CacheCreationInputTokens: 2048,
					OutputTokens:             256,
					CacheCreation:            tt.breakdown,
				}
				usageJSON, err := common.Marshal(nativeUsage)
				require.NoError(t, err)
				oaiUsage := &dto.Usage{
					PromptTokens:        2110,
					CompletionTokens:    256,
					TotalTokens:         2366,
					PromptTokensDetails: dto.InputTokenDetails{CacheWriteTokens: 2048},
					CacheCreation:       tt.breakdown,
				}
				var payloads []string
				switch mode {
				case "native JSON":
					data := []byte(`{"type":"message","content":[],"usage":` + string(usageJSON) + `,"vendor_meta":{"trace_id":"cache_trace"}}`)
					require.Nil(t, HandleClaudeResponseData(c, info, claudeInfo, nil, data))
					payloads = append(payloads, recorder.Body.String())
					assert.Equal(t, "cache_trace", gjson.Get(payloads[0], "vendor_meta.trace_id").String())
				case "native SSE":
					start := `{"type":"message_start","message":{"id":"msg_1","model":"test-model","usage":` + string(usageJSON) + `}}`
					require.Nil(t, HandleStreamResponseData(c, info, claudeInfo, start))
					delta := `{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":256,"claude_cache_creation_5_m_tokens":0,"claude_cache_creation_1_h_tokens":0}}`
					require.Nil(t, HandleStreamResponseData(c, info, claudeInfo, delta))
				case "converted JSON", "round trip JSON":
					if mode == "round trip JSON" {
						oaiUsage = relayconvert.UsageFromClaudeUsage(&dto.Usage{
							PromptTokens:        62,
							CompletionTokens:    256,
							PromptTokensDetails: dto.InputTokenDetails{CachedCreationTokens: 2048},
							CacheCreation:       tt.breakdown,
							UsageSemantic:       dto.BillingUsageSemanticAnthropic,
						})
					}
					response := relayconvert.ResponseOpenAI2Claude(&dto.OpenAITextResponse{Usage: *oaiUsage}, nil)
					data, err := common.Marshal(response)
					require.NoError(t, err)
					data, err = helper.SanitizeResponseBody(data, types.RelayFormatClaude, c)
					require.NoError(t, err)
					payloads = append(payloads, string(data))
				case "converted SSE":
					meta := &convmeta.Values{SendResponseCount: 1}
					start := relayconvert.StreamResponseOpenAI2Claude(&dto.ChatCompletionsStreamResponse{
						Usage: oaiUsage,
						Choices: []dto.ChatCompletionsStreamResponseChoice{{
							Delta: dto.ChatCompletionsStreamResponseChoiceDelta{Content: commonPointer("hi")},
						}},
					}, meta)
					meta.SendResponseCount = 2
					finish := relayconvert.StreamResponseOpenAI2Claude(&dto.ChatCompletionsStreamResponse{
						Usage: &dto.Usage{CompletionTokens: 256},
					}, meta)
					for _, response := range append(start, finish...) {
						require.NoError(t, helper.ClaudeData(c, *response))
					}
				}
				if strings.HasSuffix(mode, "SSE") {
					for line := range strings.SplitSeq(recorder.Body.String(), "\n") {
						if payload, ok := strings.CutPrefix(line, "data: "); ok {
							payloads = append(payloads, payload)
						}
					}
				}
				usageCount := 0
				for _, payload := range payloads {
					usage := gjson.Get(payload, "usage")
					if !usage.Exists() {
						usage = gjson.Get(payload, "message.usage")
					}
					if !usage.Exists() {
						continue
					}
					usageCount++
					assert.False(t, usage.Get("claude_cache_creation_5_m_tokens").Exists())
					assert.False(t, usage.Get("claude_cache_creation_1_h_tokens").Exists())
					assert.EqualValues(t, 62, usage.Get("input_tokens").Int())
					assert.EqualValues(t, 2048, usage.Get("cache_creation_input_tokens").Int())
					assert.EqualValues(t, 256, usage.Get("output_tokens").Int())
					if tt.want == "" {
						assert.False(t, usage.Get("cache_creation").Exists())
					} else {
						assert.JSONEq(t, tt.want, usage.Get("cache_creation").Raw)
					}
				}
				wantCount := 1
				if strings.HasSuffix(mode, "SSE") {
					wantCount = 2
				}
				assert.Equal(t, wantCount, usageCount)
				if strings.HasPrefix(mode, "native") {
					require.NotNil(t, claudeInfo.Usage.BillingUsage)
					canonical, ok := claudeInfo.Usage.BillingUsage.CanonicalUsage()
					require.True(t, ok)
					total, fiveMinutes, oneHour := canonical.CacheCreationTokenCounts()
					assert.Equal(t, 2048, total)
					if tt.breakdown == nil {
						assert.Zero(t, fiveMinutes)
						assert.Zero(t, oneHour)
					} else {
						assert.Equal(t, tt.breakdown.Ephemeral5mInputTokens, fiveMinutes)
						assert.Equal(t, tt.breakdown.Ephemeral1hInputTokens, oneHour)
					}
				}
			})
		}
	}
}

func TestMessagesStreamPreservesCacheTTLZeroCorrection(t *testing.T) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest("POST", "/v1/messages", nil)
	info := &relaycommon.RelayInfo{
		RelayFormat: types.RelayFormatClaude,
		ChannelMeta: &relaycommon.ChannelMeta{},
	}
	claudeInfo := &ClaudeResponseInfo{Usage: &dto.Usage{}}
	start := `{"type":"message_start","message":{"id":"msg_1","usage":{"input_tokens":62,"cache_creation_input_tokens":2048,"cache_creation":{"ephemeral_5m_input_tokens":1024,"ephemeral_1h_input_tokens":1024},"output_tokens":1}}}`
	require.Nil(t, HandleStreamResponseData(c, info, claudeInfo, start))
	recorder.Body.Reset()
	correction := `{"type":"message_delta","usage":{"cache_creation":{"ephemeral_5m_input_tokens":0,"ephemeral_1h_input_tokens":0,"vendor_detail":"preserved"},"output_tokens":128}}`
	require.Nil(t, HandleStreamResponseData(c, info, claudeInfo, correction))
	assert.Contains(t, recorder.Body.String(), `"vendor_detail":"preserved"`)
	recorder.Body.Reset()
	require.Nil(t, HandleStreamResponseData(c, info, claudeInfo, `{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":256}}`))
	_, payload, found := strings.Cut(recorder.Body.String(), "data: ")
	require.True(t, found)
	assert.JSONEq(t, `{"ephemeral_5m_input_tokens":0,"ephemeral_1h_input_tokens":0}`, gjson.Get(payload, "usage.cache_creation").Raw)
	assert.EqualValues(t, 2048, gjson.Get(payload, "usage.cache_creation_input_tokens").Int())
	require.NotNil(t, claudeInfo.Usage.BillingUsage)
	canonical, ok := claudeInfo.Usage.BillingUsage.CanonicalUsage()
	require.True(t, ok)
	total, fiveMinutes, oneHour := canonical.CacheCreationTokenCounts()
	assert.Equal(t, 2048, total)
	assert.Zero(t, fiveMinutes)
	assert.Zero(t, oneHour)
}

func TestClaudeResponsePassesInputTransformationsThrough(t *testing.T) {
	gin.SetMode(gin.TestMode)
	info := &relaycommon.RelayInfo{
		RelayFormat: types.RelayFormatClaude,
		ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: "claude-opus-5-5"},
	}
	transformations := `"input_transformations":[{"type":"thinking_dropped","path":"messages.1.content.0","reason":"prefix_binding_mismatch"}]`

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", "/v1/messages", nil)
	body := `{"id":"msg_1","type":"message","role":"assistant","model":"claude-opus-5-5","content":[{"type":"text","text":"hi"}],` +
		`"stop_reason":"end_turn",` + transformations + `,"usage":{"input_tokens":5,"output_tokens":1}}`
	require.Nil(t, HandleClaudeResponseData(c, info, &ClaudeResponseInfo{Usage: &dto.Usage{}}, nil, []byte(body)))
	assert.Equal(t, body, w.Body.String())

	w = httptest.NewRecorder()
	c, _ = gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", "/v1/messages", nil)
	event := `{"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"claude-opus-5-5","content":[],` +
		transformations + `,"usage":{"input_tokens":5,"output_tokens":1}}}`
	require.Nil(t, HandleStreamResponseData(c, info, &ClaudeResponseInfo{Usage: &dto.Usage{}}, event))
	assert.Contains(t, w.Body.String(), "data: "+event+"\n")
}
