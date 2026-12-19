package service

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/channelcapacity"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFinalChannelCapacityReusesUnchangedTextCounts(t *testing.T) {
	const modelName = "gpt-4o"
	callsByText := make(map[string]int)
	newRequest := func() *gin.Context {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Set(requestTextTokenCacheKey, &requestTextTokenCache{
			counts: make(map[requestTextTokenKey]int),
			count: func(text, model string) int {
				callsByText[text]++
				return CountTextToken(text, model)
			},
		})
		return c
	}

	for _, tc := range []struct {
		name, body string
		format     types.RelayFormat
	}{
		{"unchanged", `{"messages":[{"role":"user","content":"hello world"}],"max_tokens":0}`, types.RelayFormatOpenAI},
		{"system injection", `{"messages":[{"role":"system","content":"follow these instructions"},{"role":"user","content":"hello world"}],"max_tokens":0}`, types.RelayFormatOpenAI},
		{"changed content", `{"messages":[{"role":"user","content":"other words"}],"max_tokens":0}`, types.RelayFormatOpenAI},
		{"output limit and choices", `{"messages":[{"role":"user","content":"hello world"}],"max_tokens":10,"n":2}`, types.RelayFormatOpenAI},
		{"provider output limit", `{"messages":[{"role":"user","content":"hello world"}],"options":{"num_predict":20}}`, types.RelayFormatOpenAI},
		{"opaque input", `{"messages":[{"role":"user","content":"hello world"}],"prefix":"additional context","max_tokens":0}`, types.RelayFormatOpenAI},
		{"protocol conversion", `{"messages":[{"role":"user","content":"hello world"}],"max_tokens":0}`, types.RelayFormatClaude},
	} {
		t.Run(tc.name, func(t *testing.T) {
			clear(callsByText)
			c := newRequest()
			common.SetContextKey(c, constant.ContextKeyOriginalModel, modelName)
			info := &relaycommon.RelayInfo{
				RelayFormat: types.RelayFormatOpenAI, RelayMode: relayconstant.RelayModeChatCompletions,
				OriginModelName: modelName,
			}
			initial := &dto.GeneralOpenAIRequest{}
			require.NoError(t, common.Unmarshal([]byte(`{"messages":[{"role":"user","content":"hello world"}]}`), initial))
			initialText := initial.GetTokenCountMeta().CombineText
			tokens, err := CountRequestToken(c, initial.GetTokenCountMeta(), info)
			require.NoError(t, err)
			info.SetEstimatePromptTokens(tokens)
			info.RelayFormat = tc.format
			body, closer, err := relaycommon.NewOutboundJSONBody([]byte(tc.body))
			require.NoError(t, err)
			defer closer.Close()
			reserved, err := EstimateFinalChannelModelCapacityTokens(c, info, body, 0)
			require.NoError(t, err)
			assert.Equal(t, 1, callsByText[initialText], "final admission must not recount unchanged billing text")
			for text, calls := range callsByText {
				assert.Equal(t, 1, calls, "each distinct text is counted once: %q", text)
			}
			billingTokens := common.GetContextKeyInt(c, constant.ContextKeyPromptTokens)
			assert.Equal(t, tokens, billingTokens, "capacity must not overwrite the billing estimate")

			// A retry of the same outbound body reuses counts without reusing
			// the reservation itself (output and opaque fields are still checked).
			callCount := len(callsByText)
			retried, err := EstimateFinalChannelModelCapacityTokens(c, info, body, 0)
			require.NoError(t, err)
			assert.Equal(t, reserved, retried)
			assert.Len(t, callsByText, callCount)
			for _, calls := range callsByText {
				assert.Equal(t, 1, calls)
			}

			fresh := newRequest()
			common.SetContextKey(fresh, constant.ContextKeyOriginalModel, modelName)
			expected, err := EstimateFinalChannelModelCapacityTokens(fresh, info, body, 0)
			require.NoError(t, err)
			assert.Equal(t, expected, reserved, "reuse must preserve final capacity semantics")
			switch tc.name {
			case "unchanged":
				assert.Equal(t, int64(tokens), reserved)
				assert.Equal(t, 2, callsByText[initialText], "counts must not be shared across requests")
			case "output limit and choices":
				assert.Equal(t, int64(tokens+20), reserved)
			case "protocol conversion":
				assert.Equal(t, int64(tokens), reserved, "retain the conservative initial-prompt floor")
			case "system injection", "opaque input":
				assert.Greater(t, reserved, int64(tokens))
			}
		})
	}
	t.Run("model change", func(t *testing.T) {
		const otherModel = "gpt-4"
		clear(callsByText)
		c := newRequest()
		meta := &types.TokenCountMeta{CombineText: "same text"}
		info := &relaycommon.RelayInfo{RelayFormat: types.RelayFormatOpenAI}
		for _, name := range []string{modelName, otherModel, modelName} {
			common.SetContextKey(c, constant.ContextKeyOriginalModel, name)
			_, err := CountRequestToken(c, meta, info)
			require.NoError(t, err)
		}
		assert.Equal(t, 2, callsByText[meta.CombineText], "each model must use its own text count")
	})
}

func TestRequestTextTokenReusePreservesCountingInputs(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	const text = "hello world"
	for _, modelName := range []string{"gpt-4o", "claude-sonnet-4"} {
		common.SetContextKey(c, constant.ContextKeyOriginalModel, modelName)
		info := &relaycommon.RelayInfo{RelayFormat: types.RelayFormatOpenAI}
		base := CountTextToken(text, modelName)
		for _, tc := range []struct {
			name string
			meta types.TokenCountMeta
			want int
		}{
			{"text", types.TokenCountMeta{CombineText: text}, base + 3},
			{"message overhead", types.TokenCountMeta{CombineText: text, MessagesCount: 2, NameCount: 1, ToolsCount: 1}, base + 20},
			{"numeric input", types.TokenCountMeta{CombineText: text, TokenType: types.TokenTypeTextNumber}, len(text) + 3},
			{"audio", types.TokenCountMeta{CombineText: text, Files: []*types.FileMeta{
				types.NewFileMeta(types.FileTypeAudio, types.NewBase64FileSource("AA==", "audio/wav")),
			}}, base + 259},
		} {
			t.Run(modelName+"/"+tc.name, func(t *testing.T) {
				got, err := CountRequestToken(c, &tc.meta, info)
				require.NoError(t, err)
				assert.Equal(t, tc.want, got)
			})
		}
		converted, err := estimateRequestTokenForCapacityFormat(c, &types.TokenCountMeta{CombineText: text}, info, types.RelayFormatClaude)
		require.NoError(t, err)
		assert.Equal(t, base, converted, "reuse text without carrying OpenAI framing into Claude")
	}
}

func BenchmarkRepeatedRequestTextCount(b *testing.B) {
	text := strings.Repeat("A gateway forwards requests and accounts for token usage.\n", 2048)
	// Warm the codec so both cases measure request work, not initialization.
	CountTextToken(text, "gpt-4o")
	for _, cached := range []bool{false, true} {
		b.Run(fmt.Sprintf("reuse=%t", cached), func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(len(text)))
			for b.Loop() {
				c, _ := gin.CreateTestContext(httptest.NewRecorder())
				for range 2 {
					if cached {
						countRequestTextTokens(c, text, "gpt-4o")
					} else {
						CountTextToken(text, "gpt-4o")
					}
				}
			}
		})
	}
}

func TestChannelCapacitySpilloverPreservesAutoGroupAndParameterFilters(t *testing.T) {
	for _, tc := range []struct{ cache, dynamic bool }{{false, false}, {true, false}, {false, true}, {true, true}} {
		t.Run(fmt.Sprintf("cache=%t/dynamic=%t", tc.cache, tc.dynamic), func(t *testing.T) {
			db := setupChannelSelectAutoGroupsTest(t)
			configureDynamicRoutingForTest(t, tc.dynamic)
			previousRedis, previousLimiter, previousClock := common.RedisEnabled, channelCapacityMemoryLimiter, channelCapacityNow
			common.RedisEnabled = false
			channelCapacityMemoryLimiter = channelcapacity.NewMemoryLimiter()
			channelCapacityNow = func() time.Time { return time.Unix(120, 0) }
			t.Cleanup(func() {
				common.RedisEnabled = previousRedis
				channelCapacityMemoryLimiter = previousLimiter
				channelCapacityNow = previousClock
			})
			for _, id := range []int{8201, 8202, 8203, 8204} {
				group := "vip"
				if id == 8204 {
					group = "default"
				}
				createChannelSelectAutoGroupsChannel(t, db, id, group, "capacity-model")
				var channel model.Channel
				require.NoError(t, db.First(&channel, id).Error)
				channel.RPM = common.GetPointer(int64(1))
				channel.Priority = common.GetPointer(int64(100 - id%100))
				require.NoError(t, channel.Update())
			}
			setChannelSelectResolutionParameters(t, db, 8202, "720p")
			setChannelSelectResolutionParameters(t, db, 8204, "720p")
			model.InitChannelCache()
			common.MemoryCacheEnabled = tc.cache
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest("POST", "/v1/chat/completions", nil)
			common.SetContextKey(c, constant.ContextKeyUserGroup, "default")
			common.SetContextKey(c, constant.ContextKeyTokenAutoGroups, []string{"vip", "default"})
			common.SetContextKey(c, constant.ContextKeyTokenCrossGroupRetry, true)
			param := &RetryParam{DynamicRoutingEligible: true, Ctx: c, TokenGroup: "auto", ModelName: "capacity-model", RequestPath: c.Request.URL.Path, RequestBody: []byte(`{"metadata":{"resolution":"1080p"}}`)}
			info := &relaycommon.RelayInfo{RelayFormat: types.RelayFormatOpenAI, RelayMode: relayconstant.RelayModeChatCompletions, OriginModelName: param.ModelName, ChannelMeta: &relaycommon.ChannelMeta{}}
			needsTokens, err := ConfigureChannelModelCapacity(param, info)
			require.NoError(t, err)
			assert.False(t, needsTokens)
			first, group, err := CacheGetRandomSatisfiedChannel(param)
			require.NoError(t, err)
			require.NotNil(t, first)
			assert.Equal(t, 8201, first.Id)
			assert.Equal(t, "vip", group)
			info.ChannelId = first.Id
			require.NoError(t, AdmitFinalChannelModelCapacity(c, info, strings.NewReader(`{}`)))
			var denied *ChannelModelCapacityError
			require.ErrorAs(t, AdmitFinalChannelModelCapacity(c, info, strings.NewReader(`{}`)), &denied)
			param.RetryAfterCapacityDenial()
			param.IncreaseRetry()
			second, group, err := CacheGetRandomSatisfiedChannel(param)
			require.NoError(t, err)
			require.NotNil(t, second)
			assert.Equal(t, 8203, second.Id, "skip incompatible channel, retain the current group even with RetryTimes=0")
			assert.Equal(t, "vip", group)
			info.ChannelId = second.Id
			require.NoError(t, AdmitFinalChannelModelCapacity(c, info, strings.NewReader(`{}`)))
			require.ErrorAs(t, AdmitFinalChannelModelCapacity(c, info, strings.NewReader(`{}`)), &denied)
			param.RetryAfterCapacityDenial()
			param.IncreaseRetry()
			selected, _, err := CacheGetRandomSatisfiedChannel(param)
			assert.Nil(t, selected)
			require.ErrorAs(t, err, &denied, "a later incompatible group cannot mask capacity exhaustion")
			assert.Equal(t, time.Minute, denied.RetryAfter)
		})
	}
}

func TestFinalChannelCapacityCountsReplayedToolsOnce(t *testing.T) {
	const modelName = "deepseek-v4.1-flash-1214"
	payload := strings.Repeat("tool result 1234. ", 80)
	for _, tc := range []struct {
		name    string
		format  types.RelayFormat
		request dto.Request
		body    string
	}{
		{"responses", types.RelayFormatOpenAIResponses, &dto.OpenAIResponsesRequest{},
			`{"input":[
				{"type":"function_call","name":"lookup","arguments":"%[1]s"},
				{"type":"function_call_output","output":"%[1]s"},
				{"type":"custom_tool_call_output","output":[{"type":"input_text","text":"%[1]s"}]},
				{"type":"local_shell_call_output","output":"%[1]s"}
			],"max_output_tokens":512}`},
		{"compaction", types.RelayFormatOpenAIResponsesCompaction, &dto.OpenAIResponsesCompactionRequest{},
			`{"input":[{"type":"function_call_output","output":"%[1]s"}]}`},
		{"chat", types.RelayFormatOpenAI, &dto.GeneralOpenAIRequest{},
			`{"messages":[{"role":"assistant","tool_calls":[
				{"type":"function","function":{"name":"lookup","arguments":"%[1]s"}},
				{"type":"custom","custom":{"name":"run","input":"%[1]s"}}
			]}],"max_tokens":512}`},
		{"gemini", types.RelayFormatGemini, &dto.GeminiChatRequest{},
			`{"systemInstruction":{"parts":[{"text":"%[1]s"}]},
			  "tools":[{"functionDeclarations":[{"name":"lookup","description":"%[1]s"}]}],
			  "contents":[{"parts":[
				{"functionCall":{"name":"lookup","args":{"q":"%[1]s"}}},
				{"functionResponse":{"name":"lookup","response":{"result":"%[1]s"}}}
			  ]}],"generationConfig":{"maxOutputTokens":512}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			common.SetContextKey(c, constant.ContextKeyOriginalModel, modelName)
			info := &relaycommon.RelayInfo{
				OriginModelName: modelName, RelayMode: relayconstant.RelayModeChatCompletions,
				RelayFormat: types.RelayFormatOpenAI, FinalRequestRelayFormat: tc.format,
			}
			data := []byte(fmt.Sprintf(tc.body, payload))
			require.NoError(t, common.Unmarshal(data, tc.request))
			prompt, err := CountRequestToken(c, tc.request.GetTokenCountMeta(), &relaycommon.RelayInfo{RelayFormat: tc.format})
			require.NoError(t, err)
			require.Greater(t, prompt, CountTextToken(payload, modelName))
			info.SetEstimatePromptTokens(prompt)
			body, closer, err := relaycommon.NewOutboundJSONBody(data)
			require.NoError(t, err)
			defer closer.Close()
			reserved, err := EstimateFinalChannelModelCapacityTokens(c, info, body, 0)
			require.NoError(t, err)
			switch tc.format {
			case types.RelayFormatOpenAIResponsesCompaction:
				assert.Equal(t, int64(prompt+8192), reserved)
			case types.RelayFormatGemini:
				// Gemini also takes the larger JSON estimate plus maxOutputTokens.
				assert.GreaterOrEqual(t, reserved, int64(prompt+512))
				assert.LessOrEqual(t, reserved, int64(CountTextToken(string(data), modelName)+512))
			default:
				assert.Equal(t, int64(prompt+512), reserved)
			}
		})
	}
}

func TestFinalChannelCapacityReservesOutputAndPreservesExplicitZero(t *testing.T) {
	db := setupChannelSelectAutoGroupsTest(t)
	createChannelSelectAutoGroupsChannel(t, db, 8301, "default", "capacity-model")
	var channel model.Channel
	require.NoError(t, db.First(&channel, 8301).Error)
	channel.TPM = common.GetPointer(int64(100))
	require.NoError(t, channel.Update())
	model.InitChannelCache()
	previousRedis, previousCount, previousLimiter := common.RedisEnabled, constant.CountToken, channelCapacityMemoryLimiter
	common.RedisEnabled = false
	constant.CountToken = false
	t.Cleanup(func() {
		common.RedisEnabled = previousRedis
		constant.CountToken = previousCount
		channelCapacityMemoryLimiter = previousLimiter
	})
	for _, tc := range []struct {
		name, body string
		allowed    bool
	}{
		{"explicit zero", `{"messages":[{"role":"user","content":"hi"}],"max_tokens":0}`, true},
		{"missing output", `{"messages":[{"role":"user","content":"hi"}]}`, false},
		{"explicit maximum", `{"messages":[],"max_tokens":101}`, false},
		{"multiple choices", `{"messages":[],"max_tokens":60,"n":2}`, false},
		{"replayed tool fits", `{"messages":[{"role":"assistant","tool_calls":[{"type":"function","function":{"name":"run","arguments":"` + strings.Repeat("abc ", 40) + `"}}]}],"max_tokens":20}`, true},
		{"replayed tool over budget", `{"messages":[{"role":"assistant","tool_calls":[{"type":"function","function":{"name":"run","arguments":"` + strings.Repeat("abc ", 40) + `"}}]}],"max_tokens":60}`, false},
		{"vendor tool still counts", `{"messages":[{"role":"assistant","tool_calls":[{"type":"vendor","data":"` + strings.Repeat("abc ", 40) + `"}]}],"max_tokens":60}`, false},
		{"mixed tools fit", `{"messages":[{"role":"assistant","tool_calls":[{"function":{"name":"run","arguments":"` + strings.Repeat("abc ", 30) + `"}},{"type":"vendor","data":"extra"}]}],"max_tokens":20}`, true},
		{"transformed prompt", `{"messages":[{"role":"system","content":"` + strings.Repeat("hello ", 120) + `"}],"max_tokens":0}`, false},
		{"unsigned overflow", `{"messages":[],"max_tokens":18446744073709551615}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			channelCapacityMemoryLimiter = channelcapacity.NewMemoryLimiter()
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest("POST", "/v1/chat/completions", nil)
			c.Set("specific_channel_id", 8301)
			common.SetContextKey(c, constant.ContextKeyChannelId, 8301)
			param := &RetryParam{Ctx: c, TokenGroup: "default", ModelName: "capacity-model", RequestPath: c.Request.URL.Path}
			info := &relaycommon.RelayInfo{RelayFormat: types.RelayFormatOpenAI, RelayMode: relayconstant.RelayModeChatCompletions, OriginModelName: param.ModelName, ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 8301}}
			needed, err := ConfigureChannelModelCapacity(param, info)
			require.NoError(t, err)
			assert.True(t, needed)
			body, closer, err := relaycommon.NewOutboundJSONBody([]byte(tc.body))
			require.NoError(t, err)
			defer closer.Close()
			err = AdmitFinalChannelModelCapacity(c, info, body)
			if tc.allowed {
				require.NoError(t, err)
			} else {
				var denied *ChannelModelCapacityError
				require.ErrorAs(t, err, &denied)
			}
			bytes, readErr := body.NewReader()
			require.NoError(t, readErr)
			require.NoError(t, bytes.Close())
		})
	}
}

func TestChannelCapacityModifierVariantsShareBaseModelOverride(t *testing.T) {
	for _, cache := range []bool{false, true} {
		t.Run(fmt.Sprint(cache), func(t *testing.T) {
			db := setupChannelSelectAutoGroupsTest(t)
			createChannelSelectAutoGroupsChannel(t, db, 8302, "default", "capacity-model")
			require.NoError(t, model.PatchChannelModelOverrides([]model.ChannelModelOverridePatch{{
				ChannelId: 8302, Model: "capacity-model", RPM: common.GetPointer(int64(1)),
			}}))
			model.InitChannelCache()
			common.MemoryCacheEnabled = cache
			previousRedis, previousLimiter, previousClock := common.RedisEnabled, channelCapacityMemoryLimiter, channelCapacityNow
			common.RedisEnabled = false
			channelCapacityMemoryLimiter = channelcapacity.NewMemoryLimiter()
			channelCapacityNow = func() time.Time { return time.Unix(120, 0) }
			t.Cleanup(func() {
				common.RedisEnabled, channelCapacityMemoryLimiter, channelCapacityNow = previousRedis, previousLimiter, previousClock
			})
			for index, requested := range []string{"capacity-model@temperature:0.2", "capacity-model@temperature:0.3"} {
				c, _ := gin.CreateTestContext(httptest.NewRecorder())
				c.Request = httptest.NewRequest("POST", "/v1/chat/completions", nil)
				param := &RetryParam{Ctx: c, TokenGroup: "default", ModelName: requested, RequestPath: c.Request.URL.Path}
				info := &relaycommon.RelayInfo{RelayFormat: types.RelayFormatOpenAI, RelayMode: relayconstant.RelayModeChatCompletions, OriginModelName: requested, ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 8302}}
				_, err := ConfigureChannelModelCapacity(param, info)
				require.NoError(t, err)
				err = AdmitFinalChannelModelCapacity(c, info, strings.NewReader(`{}`))
				if index == 0 {
					require.NoError(t, err)
				} else {
					var denied *ChannelModelCapacityError
					require.ErrorAs(t, err, &denied)
					assert.Equal(t, requested, denied.Model)
				}
			}
		})
	}
}

func TestUndispatchedCleanupDoesNotCancelEarlierDispatch(t *testing.T) {
	now := time.Now()
	limiter := channelcapacity.NewMemoryLimiter()
	limits := channelcapacity.Limits{RPM: 1, TPM: 100}
	key := channelcapacity.Key{ChannelID: 16, Model: "first"}
	initial, err := limiter.Acquire(t.Context(), key, limits, 70, now)
	require.NoError(t, err)
	require.True(t, initial.Allowed)
	c := newModelRequestTPMTestContext()
	param := &RetryParam{Ctx: c, Capacity: &ChannelCapacityState{reservation: initial.Reservation}}
	c.Set(channelCapacityContextKey, param)
	info := &relaycommon.RelayInfo{}
	info.MarkAttemptUpstreamStarted()
	param.RecordCapacitySelection("default", 1)
	info.UpstreamRequestStarted = false
	ReleaseUndispatchedCapacity(c, info, true)
	next, err := limiter.Acquire(t.Context(), key, limits, 40, now)
	require.NoError(t, err)
	assert.True(t, next.RPMLimited)
	assert.True(t, next.TPMLimited)
	second := channelcapacity.Key{ChannelID: 17, Model: "first"}
	local, err := limiter.Acquire(t.Context(), second, limits, 70, now)
	require.NoError(t, err)
	require.True(t, local.Allowed)
	param.Capacity.reservation = local.Reservation
	ReleaseUndispatchedCapacity(c, info, false)
	next, err = limiter.Acquire(t.Context(), second, limits, 100, now)
	require.NoError(t, err)
	assert.True(t, next.Allowed)
}
