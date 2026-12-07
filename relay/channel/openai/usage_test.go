package openai

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/relayconvert"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestChatStreamUsageWaitsForTheNextChunk(t *testing.T) {
	writer := &streamFrameNotifyingWriter{
		ResponseRecorder: httptest.NewRecorder(),
		match:            `"finish_reason":"tool_calls"`,
		frames:           make(chan string, 1),
	}
	c, _ := gin.CreateTestContext(writer)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil).WithContext(ctx)
	defer helper.ConfigureChatStreamUsage(c, true, dto.UserSetting{
		StreamUsage: dto.UserStreamUsage{MergeStreamUsageWithFinishReason: true},
	})()
	info := &relaycommon.RelayInfo{
		RelayFormat:        types.RelayFormatOpenAI,
		ShouldIncludeUsage: true,
		DisablePing:        true,
		ChannelMeta:        &relaycommon.ChannelMeta{UpstreamModelName: "gpt-4o"},
	}
	reader, upstream := io.Pipe()
	defer upstream.Close()
	defer reader.Close()
	result := make(chan *types.NewAPIError, 1)
	go func() {
		_, apiErr := OaiStreamHandler(c, info, &http.Response{StatusCode: http.StatusOK, Body: reader})
		result <- apiErr
	}()

	const finish = `{"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}],"usage":null}`
	const usage = `{"choices":[],"usage":{"prompt_tokens":10,"completion_tokens":4,"total_tokens":14}}`
	_, err := io.WriteString(upstream, "data: "+finish+"\n\ndata: "+usage+"\n\n")
	require.NoError(t, err)
	select {
	case frame := <-writer.frames:
		assert.Equal(t, int64(14), gjson.Get(strings.TrimPrefix(frame, "data: "), "usage.total_tokens").Int())
	case <-ctx.Done():
		t.Fatal("finish frame was held until [DONE]")
	}
	_, err = io.WriteString(upstream, "data: [DONE]\n\n")
	require.NoError(t, err)
	select {
	case apiErr := <-result:
		require.Nil(t, apiErr)
	case <-ctx.Done():
		t.Fatal("stream did not finish")
	}
}

func TestOpenAIStreamUsageWithFinishReason(t *testing.T) {
	const finish = `{"choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":null}`
	const usage = `{"prompt_tokens":10,"completion_tokens":4,"total_tokens":14}`
	const standalone = `{"choices":[],"usage":` + usage + `}`
	const standaloneWithInternalFields = `{"choices":[],"usage":{"prompt_tokens":10,"completion_tokens":4,"total_tokens":14,"usage_source":"openai"}}`
	const inline = `{"choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":` + usage + `}`
	const choiceInline = `{"choices":[{"index":0,"delta":{},"finish_reason":"stop","usage":` + usage + `}]}`
	const earlierInline = `{"choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":3,"total_tokens":13}}`
	const earlierFinish = `{"choices":[{"index":1,"delta":{},"finish_reason":"length"}],"usage":null}`
	for _, tc := range []struct {
		name, upstream     string
		merge, include     bool
		insideChoice       bool
		want               []string
		wantEstimatedUsage bool
	}{
		{name: "default keeps usage separate", upstream: finish + "\n\ndata: " + standalone, include: true, want: []string{finish, standalone}},
		{name: "default splits inline usage from the finish reason", upstream: inline, include: true, want: []string{finish, standalone}},
		{name: "default prefers the upstream standalone usage chunk", upstream: earlierInline + "\n\ndata: " + standalone, include: true, want: []string{finish, standalone}},
		{name: "merges the usage chunk and retains the standalone copy", upstream: finish + "\n\ndata: " + standalone, merge: true, include: true, want: []string{inline, standalone}},
		{name: "normalizes a standalone usage chunk with omitted choices", upstream: finish + "\n\ndata: {\"usage\":" + usage + "}", merge: true, include: true, want: []string{inline, standalone}},
		{name: "duplicates inline usage into a standalone chunk", upstream: inline, merge: true, include: true, want: []string{inline, standalone}},
		{name: "prefers the later usage when both finish and standalone include it", upstream: earlierInline + "\n\ndata: " + standalone, merge: true, include: true, want: []string{inline, standalone}},
		{name: "merges the latest public usage into the first choice", upstream: earlierInline + "\n\ndata: " + standaloneWithInternalFields, merge: true, include: true, insideChoice: true, want: []string{choiceInline, standalone}},
		{name: "replaces upstream choice usage with the requested top-level usage", upstream: choiceInline + "\n\ndata: " + standalone, merge: true, include: true, want: []string{inline, standalone}},
		{name: "keeps the standalone usage at the top level for inline-only upstreams", upstream: inline, merge: true, include: true, insideChoice: true, want: []string{choiceInline, standalone}},
		{name: "choice placement has no effect without merging", upstream: inline, include: true, insideChoice: true, want: []string{finish, standalone}},
		{name: "choice placement respects a request with usage disabled", upstream: inline, merge: true, insideChoice: true, want: []string{`{"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`}},
		{name: "keeps finish reason when the request opts out of usage", upstream: inline, merge: true, want: []string{`{"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`}},
		{name: "keeps separate choice endings in order", upstream: earlierFinish + "\n\ndata: " + finish + "\n\ndata: " + standalone, merge: true, include: true, want: []string{earlierFinish, inline, standalone}},
		{name: "uses the existing usage estimate when upstream omits usage", upstream: finish, merge: true, include: true, wantEstimatedUsage: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writer := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(writer)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
			info := &relaycommon.RelayInfo{
				RelayFormat:        types.RelayFormatOpenAI,
				ShouldIncludeUsage: tc.include,
				DisablePing:        true,
				ChannelMeta:        &relaycommon.ChannelMeta{UpstreamModelName: "gpt-4o"},
			}
			defer helper.ConfigureChatStreamUsage(c, tc.include, dto.UserSetting{
				StreamUsage: dto.UserStreamUsage{
					MergeStreamUsageWithFinishReason: tc.merge,
					StreamUsageInFirstChoice:         tc.insideChoice,
				},
			})()
			resp := &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader("data: " + tc.upstream + "\n\ndata: [DONE]\n\n")),
			}
			observedUsage, apiErr := OaiStreamHandler(c, info, resp)
			require.Nil(t, apiErr)
			var frames []string
			for frame := range strings.SplitSeq(writer.Body.String(), "\n\n") {
				if data, ok := strings.CutPrefix(frame, "data: "); ok {
					frames = append(frames, data)
				}
			}
			require.NotEmpty(t, frames)
			assert.Equal(t, "[DONE]", frames[len(frames)-1])
			if tc.wantEstimatedUsage {
				require.Len(t, frames, 3)
				assert.Equal(t, "stop", gjson.Get(frames[0], "choices.0.finish_reason").String())
				assert.Equal(t, "[]", gjson.Get(frames[1], "choices").Raw)
				assert.NotEmpty(t, gjson.Get(frames[0], "usage").Raw)
				assert.JSONEq(t, gjson.Get(frames[0], "usage").Raw, gjson.Get(frames[1], "usage").Raw)
				return
			}
			require.Len(t, frames, len(tc.want)+1)
			for i, expected := range tc.want {
				assert.JSONEq(t, expected, frames[i])
			}
			assert.Equal(t, 14, observedUsage.TotalTokens)
		})
	}
}

func TestOpenAIStreamUsagePreservesNestedCacheCreationTTL(t *testing.T) {
	for _, protocol := range []string{"chat", "responses"} {
		for _, tc := range []struct {
			name       string
			breakdown  string
			five, hour int
		}{
			{name: "5m", breakdown: `,"cache_creation":{"ephemeral_5m_input_tokens":3584}`, five: 3584},
			{name: "1h", breakdown: `,"cache_creation":{"ephemeral_5m_input_tokens":0,"ephemeral_1h_input_tokens":3584}`, hour: 3584},
			{name: "mixed", breakdown: `,"cache_creation":{"ephemeral_5m_input_tokens":1024,"ephemeral_1h_input_tokens":2560}`, five: 1024, hour: 2560},
			{name: "unknown remainder", breakdown: `,"cache_creation":{"ephemeral_5m_input_tokens":512,"ephemeral_1h_input_tokens":2048}`, five: 512, hour: 2048},
			{name: "explicit zero", breakdown: `,"cache_creation":{"ephemeral_5m_input_tokens":0,"ephemeral_1h_input_tokens":0}`},
			{name: "aggregate only"},
			{name: "negative split", breakdown: `,"cache_creation":{"ephemeral_5m_input_tokens":-1,"ephemeral_1h_input_tokens":3585}`},
			{name: "split exceeds total", breakdown: `,"cache_creation":{"ephemeral_1h_input_tokens":3585}`},
		} {
			t.Run(protocol+"/"+tc.name, func(t *testing.T) {
				details := `{"cached_tokens":0,"cache_write_tokens":3584,"cache_creation_input_tokens":3584` + tc.breakdown + `}`
				body := `data: {"id":"chatcmpl-cache-ttl","model":"kimi-k3.1-pro","choices":[{"index":0,"delta":{"content":"OK"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3752,"completion_tokens":53,"total_tokens":3805,"prompt_tokens_details":` + details + `}}` + "\n\ndata: [DONE]\n\n"
				if protocol == "responses" {
					body = `data: {"type":"response.completed","response":{"id":"resp-cache-ttl","model":"kimi-k3.1-pro","status":"completed","output":[],"usage":{"input_tokens":3752,"output_tokens":53,"total_tokens":3805,"input_tokens_details":` + details + `}}}` + "\n\n"
				}
				c, recorder, resp, info := newChatCompletionResponseIDTestContext(t, body, true)
				info.ChannelSetting.ForceFormat = false
				var usage *dto.Usage
				var apiErr *types.NewAPIError
				if protocol == "responses" {
					c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
					info.RelayFormat = types.RelayFormatOpenAIResponses
					usage, apiErr = OaiResponsesStreamHandler(c, info, resp)
				} else {
					usage, apiErr = OaiStreamHandler(c, info, resp)
				}
				require.Nil(t, apiErr)
				require.NotNil(t, usage)
				assert.Contains(t, recorder.Body.String(), details, "forward the provider's native usage details")
				total, five, hour := usage.CacheCreationTokenCounts()
				assert.Equal(t, 3584, total)
				assert.Equal(t, tc.five, five)
				assert.Equal(t, tc.hour, hour)
				if usage.BillingUsage != nil {
					canonical, ok := usage.BillingUsage.CanonicalUsage()
					require.True(t, ok)
					usage = canonical
				}
				if tc.breakdown != "" {
					c.Set(common.UpstreamResponseHeadersKey, map[string]string{
						"Msh-Usage-Cache-Write-Tokens-5m": "0",
						"Msh-Usage-Cache-Write-Tokens-1h": "3584",
					})
					usage = common.CacheCreationUsageFromHeaders(c, usage)
				}
				params := service.BuildTieredTokenParams(usage, false, map[string]bool{"cc": true, "cc1h": true})
				assert.Equal(t, float64(3584-tc.hour), params.CC)
				assert.Equal(t, float64(tc.hour), params.CC1h)
				assert.Equal(t, float64(168), params.P)
			})
		}
	}
}

func TestK3EmptyReasoningUsagePreservesSettlement(t *testing.T) {
	for _, tc := range []struct {
		name         string
		model        string
		message      string
		details      string
		incomplete   bool
		finishReason string
		wantChat     int64
	}{
		{name: "chat details only", details: `"completion_tokens_details":{"reasoning_tokens":1}`},
		{name: "both detail families", details: `"completion_tokens_details":{"reasoning_tokens":1},"output_tokens_details":{"reasoning_tokens":1}`},
		{name: "output details only", details: `"output_tokens_details":{"reasoning_tokens":1}`},
		{name: "empty fields", message: `,"reasoning_content":"","reasoning":null`, details: `"completion_tokens_details":{"reasoning_tokens":1}`},
		{name: "actual reasoning", message: `,"reasoning_content":"think"`, details: `"completion_tokens_details":{"reasoning_tokens":1}`, wantChat: 1},
		{name: "reasoning alias", message: `,"reasoning":"think"`, details: `"completion_tokens_details":{"reasoning_tokens":1}`, wantChat: 1},
		{name: "nonempty alias with empty canonical field", message: `,"reasoning_content":"","reasoning":"think"`, details: `"completion_tokens_details":{"reasoning_tokens":1}`, wantChat: 1},
		{name: "tool call with hidden reasoning", finishReason: "tool_calls", message: `,"tool_calls":[{"id":"call_lookup","type":"function","function":{"name":"lookup","arguments":"{}"}}]`, details: `"completion_tokens_details":{"reasoning_tokens":3}`},
		{name: "larger count", details: `"completion_tokens_details":{"reasoning_tokens":143}`},
		{name: "large output details only", details: `"output_tokens_details":{"reasoning_tokens":3365}`},
		{name: "actual larger reasoning", message: `,"reasoning_content":"think"`, details: `"completion_tokens_details":{"reasoning_tokens":143}`, wantChat: 143},
		{name: "other model", model: "gpt-test", details: `"completion_tokens_details":{"reasoning_tokens":1}`, wantChat: 1},
		{name: "k3 model variant", model: "kimi-k3-pro", details: `"completion_tokens_details":{"reasoning_tokens":1}`},
		{name: "conflicting positive aliases", details: `"completion_tokens_details":{"reasoning_tokens":1},"output_tokens_details":{"reasoning_tokens":5}`},
		{name: "conflicting zero alias", details: `"completion_tokens_details":{"reasoning_tokens":1},"output_tokens_details":{"reasoning_tokens":0}`},
		{name: "incomplete response", incomplete: true, details: `"completion_tokens_details":{"reasoning_tokens":1}`, wantChat: 1},
		{name: "incomplete larger response", incomplete: true, details: `"completion_tokens_details":{"reasoning_tokens":143}`, wantChat: 143},
	} {
		for _, stream := range []bool{false, true} {
			for _, forceFormat := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/stream=%t/format=%t", tc.name, stream, forceFormat), func(t *testing.T) {
					completionTokens := max(20, int(gjson.Get("{"+tc.details+"}", "completion_tokens_details.reasoning_tokens").Int())+5, int(gjson.Get("{"+tc.details+"}", "output_tokens_details.reasoning_tokens").Int())+5)
					totalTokens := 100 + completionTokens
					usageJSON := fmt.Sprintf(`{"prompt_tokens":100,"completion_tokens":%d,"input_tokens":100,"output_tokens":%d,"total_tokens":%d,"prompt_tokens_details":{"cached_tokens":40,"cache_write_tokens":25},%s}`, completionTokens, completionTokens, totalTokens, tc.details)
					body := `{"id":"chatcmpl-reasoning","object":"chat.completion","model":"kimi-k3","choices":[{"index":0,"message":{"role":"assistant","content":"ok"` + tc.message + `},"finish_reason":"stop"}],"usage":` + usageJSON + `}`
					if stream {
						body = `data: {"id":"chatcmpl-reasoning","object":"chat.completion.chunk","model":"kimi-k3","choices":[{"index":0,"delta":{"content":"ok"` + tc.message + `},"finish_reason":"stop"}]}` + "\n\n" +
							`data: {"id":"chatcmpl-reasoning","object":"chat.completion.chunk","model":"kimi-k3","choices":[],"usage":` + usageJSON + `}` + "\n\ndata: [DONE]\n\n"
					}
					if tc.incomplete {
						body = strings.ReplaceAll(body, `"finish_reason":"stop"`, `"finish_reason":""`)
						body = strings.ReplaceAll(body, "data: [DONE]\n\n", "")
					}
					if tc.finishReason != "" {
						body = strings.ReplaceAll(body, `"finish_reason":"stop"`, `"finish_reason":"`+tc.finishReason+`"`)
					}
					c, recorder, resp, info := newChatCompletionResponseIDTestContext(t, body, stream)
					info.ChannelSetting.ForceFormat = forceFormat
					info.ChannelType = constant.ChannelTypeOpenAI
					if tc.model != "" {
						info.UpstreamModelName = tc.model
					}
					handler := OpenaiHandler
					if stream {
						handler = OaiStreamHandler
					}
					usage, apiErr := handler(c, info, resp)
					require.Nil(t, apiErr)
					require.NotNil(t, usage)
					assert.Equal(t, 100, usage.PromptTokens)
					assert.Equal(t, completionTokens, usage.CompletionTokens)
					assert.Equal(t, totalTokens, usage.TotalTokens)
					assert.Equal(t, 40, usage.PromptTokensDetails.CachedTokens)
					assert.Equal(t, 25, usage.PromptTokensDetails.CacheWriteTokens)
					assert.Equal(t, int(gjson.Get(usageJSON, "completion_tokens_details.reasoning_tokens").Int()), usage.CompletionTokenDetails.ReasoningTokens)
					if !stream && gjson.Get(usageJSON, "output_tokens_details").Exists() {
						require.NotNil(t, usage.OutputTokensDetails)
						assert.Equal(t, int(gjson.Get(usageJSON, "output_tokens_details.reasoning_tokens").Int()), usage.OutputTokensDetails.ReasoningTokens)
					}
					payload := recorder.Body.String()
					if stream {
						payload = ""
						for line := range strings.SplitSeq(recorder.Body.String(), "\n") {
							data, ok := strings.CutPrefix(line, "data: ")
							if ok && gjson.Get(data, "usage.prompt_tokens").Int() > 0 {
								require.Empty(t, payload, "usage must not be duplicated")
								payload = data
							}
						}
					}
					require.NotEmpty(t, payload)
					for path, want := range map[string]int64{"prompt_tokens": 100, "completion_tokens": int64(completionTokens), "total_tokens": int64(totalTokens)} {
						assert.Equal(t, want, gjson.Get(payload, "usage."+path).Int(), path)
					}
					assert.Equal(t, tc.wantChat, gjson.Get(payload, "usage.completion_tokens_details.reasoning_tokens").Int())
					assert.False(t, gjson.Get(payload, "usage.input_tokens").Exists())
					assert.False(t, gjson.Get(payload, "usage.output_tokens").Exists())
					assert.False(t, gjson.Get(payload, "usage.output_tokens_details").Exists())
				})
			}
		}
	}
}

func TestK3StreamReasoningUsageWaitsForCompleteResponse(t *testing.T) {
	usageJSON := `{"prompt_tokens":100,"completion_tokens":20,"total_tokens":120,"completion_tokens_details":{"reasoning_tokens":1}}`
	for _, tc := range []struct {
		name       string
		later      string
		terminal   string
		want       int64
		wantError  bool
		conversion bool
	}{
		{name: "penultimate usage", terminal: "data: [DONE]\n\n"},
		{name: "later reasoning on another choice", later: `{"choices":[{"index":1,"delta":{"reasoning_content":"think"}}]}`, terminal: "data: [DONE]\n\n", want: 1},
		{name: "reasoning converted to content", later: `{"choices":[{"index":0,"delta":{"reasoning_content":"think"}}]}`, terminal: "data: [DONE]\n\n", want: 1, conversion: true},
		{name: "missing terminal", want: 1},
		{name: "upstream error", later: `{"error":{"message":"upstream failed","type":"server_error","code":"upstream_error"}}`, want: 1, wantError: true},
	} {
		for _, forceFormat := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/format=%t", tc.name, forceFormat), func(t *testing.T) {
				// Usage shares a frame with text, followed by an empty event. Text
				// must be delivered once; the usage waits for later reasoning/errors.
				body := `data: {"id":"chatcmpl-early","model":"kimi-k3","choices":[{"index":0,"delta":{"content":"ok"}}],"usage":` + usageJSON + `}` + "\n\n" +
					`data: {"id":"chatcmpl-early","model":"kimi-k3","choices":[]}` + "\n\n"
				if tc.later != "" {
					body += "data: " + tc.later + "\n\n"
				}
				body += tc.terminal
				c, recorder, resp, info := newChatCompletionResponseIDTestContext(t, body, true)
				info.ChannelSetting.ForceFormat = forceFormat
				info.ChannelSetting.ThinkingToContent = tc.conversion
				info.ThinkingContentInfo.IsFirstThinkingContent = true
				usage, apiErr := OaiStreamHandler(c, info, resp)
				if tc.wantError {
					require.NotNil(t, apiErr)
				} else {
					require.Nil(t, apiErr)
					require.NotNil(t, usage)
					assert.Equal(t, 20, usage.CompletionTokens)
					assert.Equal(t, 120, usage.TotalTokens)
					assert.Equal(t, 1, usage.CompletionTokenDetails.ReasoningTokens)
				}
				assert.Equal(t, 1, strings.Count(recorder.Body.String(), `"content":"ok"`))
				found := 0
				for line := range strings.SplitSeq(recorder.Body.String(), "\n") {
					payload, ok := strings.CutPrefix(line, "data: ")
					if !ok || gjson.Get(payload, "usage.prompt_tokens").Int() == 0 {
						continue
					}
					found++
					assert.Equal(t, tc.want, gjson.Get(payload, "usage.completion_tokens_details.reasoning_tokens").Int())
					assert.Equal(t, int64(20), gjson.Get(payload, "usage.completion_tokens").Int())
					assert.Equal(t, int64(120), gjson.Get(payload, "usage.total_tokens").Int())
				}
				assert.Equal(t, 1, found)
			})
		}
	}
}

func TestK3StreamPreservesUsageSnapshots(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		metadata             string
		lastCount            int
		wantSettlementCount  int
		excludeTerminalUsage bool
		want                 []int64
	}{
		{name: "all snapshots normalized", lastCount: 1, wantSettlementCount: 1, want: []int64{0, 0}},
		{name: "later larger count", lastCount: 5, wantSettlementCount: 5, want: []int64{0, 0}},
		// The existing settlement merge keeps the earlier nonzero count. Client
		// normalization must not change that accounting behavior.
		{name: "later zero count", lastCount: 0, wantSettlementCount: 1, want: []int64{0, 0}},
		{name: "larger terminal usage excluded by client", lastCount: 5, wantSettlementCount: 5, excludeTerminalUsage: true, want: []int64{0}},
		// A large provider extension exercises the bounded-buffer fallback,
		// rather than silently discarding usage or buffering unbounded data.
		{name: "oversized provider metadata", metadata: strings.Repeat("x", 65<<10), lastCount: 1, wantSettlementCount: 1, want: []int64{1, 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := `data: {"id":"chatcmpl-snapshots","choices":[{"index":0,"delta":{"content":"ok"}}],"usage":{"prompt_tokens":100,"completion_tokens":20,"total_tokens":120,"completion_tokens_details":{"reasoning_tokens":1}}}` + "\n\n" +
				fmt.Sprintf(`data: {"id":"chatcmpl-snapshots","choices":[],"provider_metadata":"%s","usage":{"prompt_tokens":100,"completion_tokens":21,"total_tokens":121,"completion_tokens_details":{"reasoning_tokens":%d}}}`, tc.metadata, tc.lastCount) + "\n\n" +
				`data: {"id":"chatcmpl-snapshots","choices":[]}` + "\n\ndata: [DONE]\n\n"
			c, recorder, resp, info := newChatCompletionResponseIDTestContext(t, body, true)
			info.ChannelSetting.ForceFormat = false
			if tc.excludeTerminalUsage {
				body = strings.Replace(body, `data: {"id":"chatcmpl-snapshots","choices":[]}`+"\n\n", "", 1)
				resp.Body = io.NopCloser(strings.NewReader(body))
				info.ShouldIncludeUsage = false
			}
			usage, apiErr := OaiStreamHandler(c, info, resp)
			require.Nil(t, apiErr)
			require.NotNil(t, usage)
			assert.Equal(t, 21, usage.CompletionTokens)
			assert.Equal(t, 121, usage.TotalTokens)
			assert.Equal(t, tc.wantSettlementCount, usage.CompletionTokenDetails.ReasoningTokens)
			var snapshots []gjson.Result
			for line := range strings.SplitSeq(recorder.Body.String(), "\n") {
				payload, ok := strings.CutPrefix(line, "data: ")
				if ok && gjson.Get(payload, "usage").IsObject() {
					snapshots = append(snapshots, gjson.Get(payload, "usage"))
				}
			}
			require.Len(t, snapshots, len(tc.want))
			for i, snapshot := range snapshots {
				assert.Equal(t, tc.want[i], snapshot.Get("completion_tokens_details.reasoning_tokens").Int())
				assert.Equal(t, int64(20+i), snapshot.Get("completion_tokens").Int())
				assert.Equal(t, int64(120+i), snapshot.Get("total_tokens").Int())
			}
			assert.Equal(t, 1, strings.Count(recorder.Body.String(), `"content":"ok"`))
		})
	}
}

type streamFrameNotifyingWriter struct {
	*httptest.ResponseRecorder
	match  string
	frames chan string
}

func (w *streamFrameNotifyingWriter) Write(data []byte) (int, error) {
	n, err := w.ResponseRecorder.Write(data)
	if strings.Contains(string(data), w.match) {
		select {
		case w.frames <- string(data):
		default:
		}
	}
	return n, err
}

func TestK3StreamForwardsTextBeforeTerminalAndPreservesCancelledUsage(t *testing.T) {
	for _, cancelStream := range []bool{false, true} {
		for _, forceFormat := range []bool{false, true} {
			t.Run(fmt.Sprintf("cancel=%t/format=%t", cancelStream, forceFormat), func(t *testing.T) {
				c, recorder, resp, info := newChatCompletionResponseIDTestContext(t, "", true)
				writer := &streamFrameNotifyingWriter{
					ResponseRecorder: recorder,
					match:            `"content":"ok"`,
					frames:           make(chan string, 1),
				}
				wrapped, _ := gin.CreateTestContext(writer)
				wrapped.Request, wrapped.Keys = c.Request, c.Keys
				ctx, cancel := context.WithCancel(wrapped.Request.Context())
				t.Cleanup(cancel)
				wrapped.Request = wrapped.Request.WithContext(ctx)
				reader, upstream := io.Pipe()
				t.Cleanup(func() { _ = reader.Close(); _ = upstream.Close() })
				resp.Body = reader
				info.ChannelSetting.ForceFormat = forceFormat
				result := make(chan struct {
					usage *dto.Usage
					err   *types.NewAPIError
				}, 1)
				go func() {
					usage, apiErr := OaiStreamHandler(wrapped, info, resp)
					result <- struct {
						usage *dto.Usage
						err   *types.NewAPIError
					}{usage, apiErr}
				}()
				_, err := io.WriteString(upstream, `data: {"id":"chatcmpl-live","choices":[{"index":0,"delta":{"content":"ok"}}],"usage":{"prompt_tokens":100,"completion_tokens":20,"total_tokens":120,"completion_tokens_details":{"reasoning_tokens":1}}}`+"\n\n"+
					`data: {"id":"chatcmpl-live","choices":[]}`+"\n\n")
				require.NoError(t, err)
				select {
				case <-writer.frames:
					// The upstream is still open and has not sent its terminal.
				case <-time.After(5 * time.Second):
					t.Fatal("text was held until stream completion")
				}
				if cancelStream {
					cancel()
				} else {
					_, err = io.WriteString(upstream, "data: [DONE]\n\n")
					require.NoError(t, err)
				}
				select {
				case response := <-result:
					require.NotNil(t, response.usage)
					assert.Equal(t, 20, response.usage.CompletionTokens)
					assert.Equal(t, 120, response.usage.TotalTokens)
					assert.Equal(t, 1, response.usage.CompletionTokenDetails.ReasoningTokens)
					if cancelStream {
						require.NotNil(t, response.err)
						assert.Equal(t, types.ErrorCodeClientGone, response.err.GetErrorCode())
						assert.NotContains(t, recorder.Body.String(), `"reasoning_tokens":0`)
					} else {
						require.Nil(t, response.err)
						assert.Contains(t, recorder.Body.String(), `"reasoning_tokens":0`)
					}
				case <-time.After(5 * time.Second):
					t.Fatal("stream handler did not finish")
				}
			})
		}
	}
}

func TestForceFormattedChatUsageOnlyExposesChatUsage(t *testing.T) {
	body := `{"id":"chatcmpl-usage","object":"chat.completion","created":1710000000,"model":"kimi-k3","choices":[{"index":0,"message":{"role":"assistant","content":"ok","reasoning_content":"think"},"finish_reason":"stop"}],"usage":{"prompt_tokens":100,"completion_tokens":20,"total_tokens":120,"prompt_tokens_details":{"cached_tokens":40,"cache_write_tokens":25},"completion_tokens_details":{"reasoning_tokens":5}}}`
	c, recorder, resp, info := newChatCompletionResponseIDTestContext(t, body, false)
	info.ChannelType = constant.ChannelTypeOpenAI

	usage, apiErr := OpenaiHandler(c, info, resp)
	require.Nil(t, apiErr)
	require.NotNil(t, usage)
	assert.Equal(t, 0, usage.InputTokens)
	assert.Nil(t, usage.OutputTokensDetails)
	assert.Equal(t, 25, usage.PromptTokensDetails.CacheWriteTokens)
	assert.Zero(t, usage.PromptTokensDetails.CachedCreationTokens)
	assert.False(t, gjson.GetBytes(recorder.Body.Bytes(), "usage.input_tokens").Exists())
	assert.False(t, gjson.GetBytes(recorder.Body.Bytes(), "usage.output_tokens").Exists())
	assert.False(t, gjson.GetBytes(recorder.Body.Bytes(), "usage.input_tokens_details").Exists())
	assert.False(t, gjson.GetBytes(recorder.Body.Bytes(), "usage.output_tokens_details").Exists())
	assert.False(t, gjson.GetBytes(recorder.Body.Bytes(), "usage.prompt_tokens_details.cached_creation_tokens").Exists())
	assert.Equal(t, int64(100), gjson.GetBytes(recorder.Body.Bytes(), "usage.prompt_tokens").Int())
	assert.Equal(t, int64(20), gjson.GetBytes(recorder.Body.Bytes(), "usage.completion_tokens").Int())
	assert.Equal(t, int64(40), gjson.GetBytes(recorder.Body.Bytes(), "usage.prompt_tokens_details.cached_tokens").Int())
	assert.Equal(t, int64(25), gjson.GetBytes(recorder.Body.Bytes(), "usage.prompt_tokens_details.cache_write_tokens").Int())
	assert.Equal(t, int64(5), gjson.GetBytes(recorder.Body.Bytes(), "usage.completion_tokens_details.reasoning_tokens").Int())
	assert.Equal(t, int64(120), gjson.GetBytes(recorder.Body.Bytes(), "usage.total_tokens").Int())
}

func TestForceFormattedChatStreamUsageOnlyExposesChatUsage(t *testing.T) {
	body := strings.Join([]string{
		`data: {"id":"chatcmpl-usage","object":"chat.completion.chunk","created":1710000000,"model":"kimi-k3","choices":[{"index":0,"delta":{"content":"ok","reasoning_content":"think"},"finish_reason":null}]}`,
		`data: {"id":"chatcmpl-usage","object":"chat.completion.chunk","created":1710000000,"model":"kimi-k3","choices":[],"usage":{"prompt_tokens":100,"completion_tokens":20,"total_tokens":120,"prompt_tokens_details":{"cached_tokens":40,"cache_write_tokens":25},"completion_tokens_details":{"reasoning_tokens":5}}}`,
		`data: [DONE]`,
		``,
	}, "\n")
	c, recorder, resp, info := newChatCompletionResponseIDTestContext(t, body, true)
	info.ChannelType = constant.ChannelTypeOpenAI

	usage, apiErr := OaiStreamHandler(c, info, resp)
	require.Nil(t, apiErr)
	require.NotNil(t, usage)
	assert.Equal(t, 0, usage.InputTokens)
	assert.Equal(t, 25, usage.PromptTokensDetails.CacheWriteTokens)
	assert.Zero(t, usage.PromptTokensDetails.CachedCreationTokens)
	assert.Contains(t, recorder.Body.String(), `"prompt_tokens":100`)
	assert.Contains(t, recorder.Body.String(), `"completion_tokens":20`)
	assert.Contains(t, recorder.Body.String(), `"prompt_tokens_details":{"cached_tokens":40`)
	assert.Contains(t, recorder.Body.String(), `"completion_tokens_details":{"text_tokens":0,"audio_tokens":0,"image_tokens":0,"reasoning_tokens":5}`)
	foundUsage := false
	for line := range strings.SplitSeq(recorder.Body.String(), "\n") {
		payload, ok := strings.CutPrefix(line, "data: ")
		if !ok || gjson.Get(payload, "usage.prompt_tokens").Int() == 0 {
			continue
		}
		foundUsage = true
		assert.False(t, gjson.Get(payload, "usage.input_tokens").Exists())
		assert.False(t, gjson.Get(payload, "usage.output_tokens").Exists())
		assert.False(t, gjson.Get(payload, "usage.input_tokens_details").Exists())
		assert.False(t, gjson.Get(payload, "usage.output_tokens_details").Exists())
		assert.False(t, gjson.Get(payload, "usage.prompt_tokens_details.cached_creation_tokens").Exists())
		assert.Equal(t, int64(25), gjson.Get(payload, "usage.prompt_tokens_details.cache_write_tokens").Int())
	}
	assert.True(t, foundUsage)
}

func TestForceFormattedChatStreamEstimatedUsageOnlyExposesChatUsage(t *testing.T) {
	body := "data: " + `{"id":"chatcmpl-usage","object":"chat.completion.chunk","created":1710000000,"model":"kimi-k3","choices":[{"index":0,"delta":{"content":"ok"},"finish_reason":"stop"}]}` + "\n\ndata: [DONE]\n\n"
	c, recorder, resp, info := newChatCompletionResponseIDTestContext(t, body, true)
	info.ChannelType = constant.ChannelTypeOpenAI
	info.SetEstimatePromptTokens(7)

	usage, apiErr := OaiStreamHandler(c, info, resp)
	require.Nil(t, apiErr)
	require.NotNil(t, usage)
	assert.Equal(t, 7, usage.PromptTokens)

	var usageFrame string
	for _, line := range strings.Split(recorder.Body.String(), "\n") {
		if strings.HasPrefix(line, "data: {") && gjson.Get(strings.TrimPrefix(line, "data: "), "usage").Exists() {
			usageFrame = strings.TrimPrefix(line, "data: ")
		}
	}
	require.NotEmpty(t, usageFrame)
	assert.Equal(t, int64(7), gjson.Get(usageFrame, "usage.prompt_tokens").Int())
	assert.Equal(t, int64(usage.CompletionTokens), gjson.Get(usageFrame, "usage.completion_tokens").Int())
	assert.False(t, gjson.Get(usageFrame, "usage.input_tokens").Exists())
	assert.False(t, gjson.Get(usageFrame, "usage.output_tokens").Exists())
	assert.Equal(t, int64(usage.TotalTokens), gjson.Get(usageFrame, "usage.total_tokens").Int())
}

func TestForceFormattedResponsesUsageOnlyExposesResponsesUsage(t *testing.T) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	c.Set(common.RequestIdKey, common.NewRequestId())
	info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{ChannelSetting: dto.ChannelSettings{ForceFormat: true}}}
	body := `{"id":"resp_usage","object":"response","created_at":1710000000,"status":"completed","model":"gpt-test","output":[],"usage":{"input_tokens":100,"output_tokens":20,"total_tokens":120,"input_tokens_details":{"cached_tokens":40,"cache_write_tokens":25,"provider_tokens":3},"output_tokens_details":{"reasoning_tokens":5},"provider_tokens":3}}`
	resp := &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{"Content-Type": []string{"application/json"}}}

	usage, apiErr := OaiResponsesHandler(c, info, resp)
	require.Nil(t, apiErr)
	require.NotNil(t, usage)
	assert.Equal(t, 100, usage.PromptTokens)
	assert.Equal(t, 25, usage.PromptTokensDetails.CacheWriteTokens)
	assert.Zero(t, usage.PromptTokensDetails.CachedCreationTokens)
	require.NotNil(t, usage.InputTokensDetails)
	assert.Zero(t, usage.InputTokensDetails.CachedCreationTokens)
	assert.False(t, gjson.GetBytes(recorder.Body.Bytes(), "usage.prompt_tokens").Exists())
	assert.False(t, gjson.GetBytes(recorder.Body.Bytes(), "usage.completion_tokens").Exists())
	assert.False(t, gjson.GetBytes(recorder.Body.Bytes(), "usage.prompt_tokens_details").Exists())
	assert.False(t, gjson.GetBytes(recorder.Body.Bytes(), "usage.completion_tokens_details").Exists())
	assert.False(t, gjson.GetBytes(recorder.Body.Bytes(), "usage.input_tokens_details.cached_creation_tokens").Exists())
	assert.Equal(t, int64(100), gjson.GetBytes(recorder.Body.Bytes(), "usage.input_tokens").Int())
	assert.Equal(t, int64(20), gjson.GetBytes(recorder.Body.Bytes(), "usage.output_tokens").Int())
	assert.Equal(t, int64(40), gjson.GetBytes(recorder.Body.Bytes(), "usage.input_tokens_details.cached_tokens").Int())
	assert.Equal(t, int64(25), gjson.GetBytes(recorder.Body.Bytes(), "usage.input_tokens_details.cache_write_tokens").Int())
	assert.Equal(t, int64(3), gjson.GetBytes(recorder.Body.Bytes(), "usage.input_tokens_details.provider_tokens").Int())
	assert.Equal(t, int64(5), gjson.GetBytes(recorder.Body.Bytes(), "usage.output_tokens_details.reasoning_tokens").Int())
	assert.Equal(t, int64(120), gjson.GetBytes(recorder.Body.Bytes(), "usage.total_tokens").Int())
	assert.Equal(t, int64(3), gjson.GetBytes(recorder.Body.Bytes(), "usage.provider_tokens").Int())
}

func TestForceFormattedResponsesStreamUsageOnlyExposesResponsesUsage(t *testing.T) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	c.Set(common.RequestIdKey, common.NewRequestId())
	info := &relaycommon.RelayInfo{DisablePing: true, ChannelMeta: &relaycommon.ChannelMeta{ChannelSetting: dto.ChannelSettings{ForceFormat: true}}}
	event := `{"type":"response.completed","response":{"id":"resp_usage","object":"response","created_at":1710000000,"status":"completed","model":"gpt-test","output":[],"usage":{"input_tokens":100,"output_tokens":20,"total_tokens":120,"input_tokens_details":{"cached_tokens":40,"cache_write_tokens":25,"provider_tokens":3},"output_tokens_details":{"reasoning_tokens":5}}}}`
	resp := &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("data: " + event + "\n\ndata: [DONE]\n\n")), Header: http.Header{"Content-Type": []string{"text/event-stream"}}}

	usage, apiErr := OaiResponsesStreamHandler(c, info, resp)
	require.Nil(t, apiErr)
	require.NotNil(t, usage)
	assert.Equal(t, 100, usage.PromptTokens)
	assert.Equal(t, 25, usage.PromptTokensDetails.CacheWriteTokens)
	assert.Zero(t, usage.PromptTokensDetails.CachedCreationTokens)
	require.NotNil(t, usage.InputTokensDetails)
	assert.Zero(t, usage.InputTokensDetails.CachedCreationTokens)
	assert.Contains(t, recorder.Body.String(), `"input_tokens":100`)
	assert.Contains(t, recorder.Body.String(), `"output_tokens":20`)
	assert.Contains(t, recorder.Body.String(), `"input_tokens_details":{"cached_tokens":40`)
	assert.Contains(t, recorder.Body.String(), `"output_tokens_details":{"reasoning_tokens":5}`)
	for line := range strings.SplitSeq(recorder.Body.String(), "\n") {
		payload, ok := strings.CutPrefix(line, "data: ")
		if !ok || !gjson.Get(payload, "response.usage").Exists() {
			continue
		}
		assert.False(t, gjson.Get(payload, "response.usage.prompt_tokens").Exists())
		assert.False(t, gjson.Get(payload, "response.usage.completion_tokens").Exists())
		assert.False(t, gjson.Get(payload, "response.usage.prompt_tokens_details").Exists())
		assert.False(t, gjson.Get(payload, "response.usage.completion_tokens_details").Exists())
		assert.False(t, gjson.Get(payload, "response.usage.input_tokens_details.cached_creation_tokens").Exists())
		assert.Equal(t, int64(25), gjson.Get(payload, "response.usage.input_tokens_details.cache_write_tokens").Int())
		assert.Equal(t, int64(3), gjson.Get(payload, "response.usage.input_tokens_details.provider_tokens").Int())
	}
}

func TestCacheCreationCompatibilityAliasesStayInternal(t *testing.T) {
	gin.SetMode(gin.TestMode)

	for _, format := range []types.RelayFormat{types.RelayFormatOpenAI, types.RelayFormatOpenAIResponses} {
		for _, tc := range []struct {
			name        string
			details     string
			forceFormat bool
		}{
			{name: "native cache write", details: `{"cache_write_tokens":5888}`, forceFormat: true},
			{name: "reported compatibility value", details: `{"cache_write_tokens":5888,"cached_creation_tokens":123}`, forceFormat: true},
			{name: "compatibility value only", details: `{"cached_creation_tokens":123}`, forceFormat: true},
			{name: "no cache write", details: `{}`, forceFormat: true},
			{name: "zero cache write", details: `{"cache_write_tokens":0}`, forceFormat: true},
			{name: "negative cache write", details: `{"cache_write_tokens":-1}`, forceFormat: true},
			{name: "force format disabled", details: `{"cache_write_tokens":5888}`},
		} {
			t.Run(string(format)+"/"+tc.name, func(t *testing.T) {
				// Client usage stays protocol-specific while settlement retains
				// the reported cache-write and compatibility values.
				usageJSON := `{"prompt_tokens":6011,"completion_tokens":5,"input_tokens":6011,"output_tokens":5,"total_tokens":6016,"prompt_tokens_details":` + tc.details + `,"input_tokens_details":` + tc.details + `}`
				body := `{"id":"chatcmpl-cache-write","object":"chat.completion","model":"kimi-k3","choices":[],"usage":` + usageJSON + `}`
				if format == types.RelayFormatOpenAIResponses {
					body = `{"id":"resp_cache_write","object":"response","status":"completed","model":"kimi-k3","output":[],"usage":` + usageJSON + `}`
				}
				c, recorder, resp, info := newChatCompletionResponseIDTestContext(t, body, false)
				info.RelayFormat = format
				info.ChannelSetting.ForceFormat = tc.forceFormat

				handler := OpenaiHandler
				if format == types.RelayFormatOpenAIResponses {
					handler = OaiResponsesHandler
				}
				usage, apiErr := handler(c, info, resp)
				require.Nil(t, apiErr)
				require.NotNil(t, usage)
				assert.Equal(t, int(gjson.Get(tc.details, "cached_creation_tokens").Int()), usage.PromptTokensDetails.CachedCreationTokens)
				wantCacheWrite := int(gjson.Get(tc.details, "cache_write_tokens").Int())
				if format == types.RelayFormatOpenAIResponses {
					wantCacheWrite = max(wantCacheWrite, 0)
				}
				assert.Equal(t, wantCacheWrite, usage.PromptTokensDetails.CacheWriteTokens)
				if usage.InputTokensDetails != nil {
					assert.Equal(t, int(gjson.Get(tc.details, "cached_creation_tokens").Int()), usage.InputTokensDetails.CachedCreationTokens)
					assert.Equal(t, int(gjson.Get(tc.details, "cache_write_tokens").Int()), usage.InputTokensDetails.CacheWriteTokens)
				}

				inputField, outputField := "prompt_tokens", "completion_tokens"
				detailName, foreignDetailName := "prompt_tokens_details", "input_tokens_details"
				if format == types.RelayFormatOpenAIResponses {
					inputField, outputField = "input_tokens", "output_tokens"
					detailName, foreignDetailName = foreignDetailName, detailName
				}
				assert.False(t, gjson.GetBytes(recorder.Body.Bytes(), "usage."+detailName+".cached_creation_tokens").Exists())
				assert.False(t, gjson.GetBytes(recorder.Body.Bytes(), "usage."+foreignDetailName).Exists())
				assert.Equal(t, gjson.Get(tc.details, "cache_write_tokens").Int(), gjson.GetBytes(recorder.Body.Bytes(), "usage."+detailName+".cache_write_tokens").Int())
				assert.Equal(t, int64(6011), gjson.GetBytes(recorder.Body.Bytes(), "usage."+inputField).Int())
				assert.Equal(t, int64(5), gjson.GetBytes(recorder.Body.Bytes(), "usage."+outputField).Int())
				assert.Equal(t, int64(6016), gjson.GetBytes(recorder.Body.Bytes(), "usage.total_tokens").Int())
			})
		}
	}
}

func TestConvertedUsageIncludesBothDetailFamilies(t *testing.T) {
	chatUsage := relayconvert.UsageFromChatUsage(&dto.Usage{
		PromptTokens: 100, CompletionTokens: 20, TotalTokens: 120,
		PromptTokensDetails:    dto.InputTokenDetails{CachedTokens: 40},
		CompletionTokenDetails: dto.OutputTokenDetails{ReasoningTokens: 5},
	})
	require.NotNil(t, chatUsage.InputTokensDetails)
	require.NotNil(t, chatUsage.OutputTokensDetails)
	assert.Equal(t, 40, chatUsage.InputTokensDetails.CachedTokens)
	assert.Equal(t, 5, chatUsage.OutputTokensDetails.ReasoningTokens)
	assert.Equal(t, 120, chatUsage.TotalTokens)

	responsesUsage := relayconvert.UsageFromResponsesUsage(&dto.Usage{
		InputTokens: 100, OutputTokens: 20, TotalTokens: 120,
		InputTokensDetails:  &dto.InputTokenDetails{CachedTokens: 40},
		OutputTokensDetails: &dto.OutputTokenDetails{ReasoningTokens: 5},
	})
	assert.Equal(t, 100, responsesUsage.PromptTokens)
	assert.Equal(t, 20, responsesUsage.CompletionTokens)
	assert.Equal(t, 40, responsesUsage.PromptTokensDetails.CachedTokens)
	assert.Equal(t, 5, responsesUsage.CompletionTokenDetails.ReasoningTokens)
	assert.Equal(t, 120, responsesUsage.TotalTokens)
	zero := 0
	pointerOnlyDetails := relayconvert.UsageFromChatUsage(&dto.Usage{
		PromptTokensDetails: dto.InputTokenDetails{CachedTokensDetails: &dto.CachedTokenDetails{TextTokens: &zero}},
	})
	require.NotNil(t, pointerOnlyDetails.InputTokensDetails)
	require.NotNil(t, pointerOnlyDetails.InputTokensDetails.CachedTokensDetails)
	require.NotNil(t, pointerOnlyDetails.InputTokensDetails.CachedTokensDetails.TextTokens)
	assert.Equal(t, 0, *pointerOnlyDetails.InputTokensDetails.CachedTokensDetails.TextTokens)

	alreadyReported := &dto.Usage{PromptTokens: 100, InputTokens: 90, CompletionTokens: 20, OutputTokens: 19}
	alreadyReported.FillOpenAIUsageAliases(types.RelayFormatOpenAI)
	assert.Equal(t, 90, alreadyReported.InputTokens)
	assert.Equal(t, 19, alreadyReported.OutputTokens)
}

func TestOpenaiHandlerAddsTopLevelCachedTokensWithoutForceFormat(t *testing.T) {
	body := `{"id":"chatcmpl-cache","object":"chat.completion","created":1710000000,"model":"kimi-k3","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":100,"completion_tokens":20,"total_tokens":120,"prompt_tokens_details":{"cached_tokens":86}}}`
	c, recorder, resp, info := newChatCompletionResponseIDTestContext(t, body, false)
	info.ChannelType = constant.ChannelTypeOpenAI
	info.ChannelSetting.ForceFormat = false

	usage, apiErr := OpenaiHandler(c, info, resp)
	require.Nil(t, apiErr)
	require.NotNil(t, usage)

	assert.Equal(t, 86, usage.CachedTokens)
	assert.Equal(t, int64(86), gjson.GetBytes(recorder.Body.Bytes(), "usage.cached_tokens").Int())
	assert.Equal(t, int64(86), gjson.GetBytes(recorder.Body.Bytes(), "usage.prompt_tokens_details.cached_tokens").Int())
}

func TestOaiStreamHandlerAddsTopLevelCachedTokensWithoutForceFormat(t *testing.T) {
	body := strings.Join([]string{
		`data: {"id":"chatcmpl-cache","object":"chat.completion.chunk","created":1710000000,"model":"kimi-k3","choices":[{"index":0,"delta":{"content":"ok"},"finish_reason":null}]}`,
		`data: {"id":"chatcmpl-cache","object":"chat.completion.chunk","created":1710000000,"model":"kimi-k3","choices":[],"usage":{"prompt_tokens":100,"completion_tokens":20,"total_tokens":120,"prompt_tokens_details":{"cached_tokens":86}}}`,
		`data: [DONE]`,
		``,
	}, "\n")
	c, recorder, resp, info := newChatCompletionResponseIDTestContext(t, body, true)
	info.ChannelType = constant.ChannelTypeOpenAI
	info.ChannelSetting.ForceFormat = false

	usage, apiErr := OaiStreamHandler(c, info, resp)
	require.Nil(t, apiErr)
	require.NotNil(t, usage)
	assert.Equal(t, 86, usage.CachedTokens)

	foundUsage := false
	for _, line := range strings.Split(recorder.Body.String(), "\n") {
		if !strings.HasPrefix(line, "data: {") {
			continue
		}
		payload := strings.TrimPrefix(line, "data: ")
		if !gjson.Get(payload, "usage").Exists() {
			continue
		}
		foundUsage = true
		assert.Equal(t, int64(86), gjson.Get(payload, "usage.cached_tokens").Int())
		assert.Equal(t, int64(86), gjson.Get(payload, "usage.prompt_tokens_details.cached_tokens").Int())
	}
	assert.True(t, foundUsage)
}
