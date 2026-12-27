package helper

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestChannelStreamResponseHeaders(t *testing.T) {
	originalBlocked := operation_setting.GetErrorSetting().BlockedResponseHeaders
	require.NoError(t, operation_setting.UpdateBlockedResponseHeaders([]string{"X-Blocked", "X-Codex-Turn-State"}))
	t.Cleanup(func() {
		require.NoError(t, operation_setting.UpdateBlockedResponseHeaders(originalBlocked))
	})

	for _, tc := range []struct {
		name    string
		headers []string
		want5m  string
		want1h  string
	}{
		{name: "legacy channel keeps default headers only"},
		{name: "channel forwards configured headers case insensitively", headers: []string{
			" msh-usage-cache-write-tokens-5m ", "Msh-Usage-Cache-Write-Tokens-1h",
			"X-Multi", "x-multi", "X-Blocked", "X-Reasoning-Included",
		}, want5m: "12", want1h: "34"},
		{name: "stored unsafe headers cannot change streaming semantics", headers: []string{
			"Content-Length", "Content-Encoding", "Content-Type", "Connection",
			"Set-Cookie", "X-Hop", "bad header", "X-Invalid\r\nInjected",
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			channel := &model.Channel{}
			channel.SetSetting(dto.ChannelSettings{StreamResponseHeaders: tc.headers})
			recorder := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(recorder)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
			upstream := http.Header{
				"Msh-Usage-Cache-Write-Tokens-5m": {"12"},
				"Msh-Usage-Cache-Write-Tokens-1h": {"34"},
				"X-Reasoning-Included":            {"true"}, "X-Codex-Turn-State": {"blocked"},
				"X-Multi": {"first", "second"}, "X-Blocked": {"private"},
				"X-Unlisted": {"hidden"}, "X-Hop": {"hop-by-hop"},
				"Connection": {"keep-alive, X-Hop"}, "Content-Encoding": {"gzip"},
				"Content-Type": {"application/json"}, "Content-Length": {"999"},
				"Set-Cookie": {"upstream=private"},
			}
			resp := &http.Response{Header: upstream, Body: io.NopCloser(strings.NewReader("data: {\"text\":\"ok\"}\n\ndata: [DONE]\n\n"))}
			info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{ChannelSetting: channel.GetSetting()}}
			var writeErr error
			StreamScannerHandler(c, resp, info, func(data string, sr *StreamResult) {
				writeErr = StringData(c, data)
				if writeErr != nil {
					sr.Stop(writeErr)
				}
			})
			require.NoError(t, writeErr)
			headers := recorder.Result().Header
			assert.Equal(t, tc.want5m, headers.Get("Msh-Usage-Cache-Write-Tokens-5m"))
			assert.Equal(t, tc.want1h, headers.Get("Msh-Usage-Cache-Write-Tokens-1h"))
			assert.Equal(t, "true", headers.Get("X-Reasoning-Included"))
			assert.Empty(t, headers.Get("X-Codex-Turn-State"))
			assert.Empty(t, headers.Get("X-Blocked"))
			assert.Empty(t, headers.Get("X-Unlisted"))
			assert.Empty(t, headers.Get("X-Hop"))
			assert.Empty(t, headers.Get("Content-Encoding"))
			assert.Empty(t, headers.Get("Content-Length"))
			assert.Empty(t, headers.Get("Set-Cookie"))
			assert.Equal(t, "text/event-stream", headers.Get("Content-Type"))
			assert.Equal(t, "keep-alive", headers.Get("Connection"))
			assert.Contains(t, recorder.Body.String(), `"text":"ok"`)
			if tc.want5m != "" {
				assert.Equal(t, []string{"first", "second"}, headers.Values("X-Multi"))
			}
			assert.Equal(t, "12", upstream.Get("Msh-Usage-Cache-Write-Tokens-5m"))
		})
	}
}

type headerCommitWriter struct {
	*httptest.ResponseRecorder
	headerStarted chan struct{}
	once          sync.Once
}

func (w *headerCommitWriter) WriteHeader(code int) {
	// Let the scanner start while the first keepalive snapshots the headers.
	w.once.Do(func() { close(w.headerStarted) })
	w.ResponseRecorder.WriteHeader(code)
}

func TestKeepAliveAllowsRetryUntilTheFirstModelEvent(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
	stop := StartStreamKeepAlive(c, time.Hour)
	defer stop()
	writer := c.Writer.(*streamKeepAliveWriter)
	require.NoError(t, writer.ping())
	apiErr := types.NewErrorWithStatusCode(errors.New("upstream unavailable"), types.ErrorCodeBadResponseStatusCode, http.StatusBadGateway)
	assert.Equal(t, "retry", service.DecideRelayRetry(c, apiErr, 1).Action)
	require.NoError(t, StringData(c, "first event"))
	assert.Equal(t, "response_committed", service.DecideRelayRetry(c, apiErr, 1).Reason)
}

func TestStreamScannerHandler_RequestKeepAliveHandoff(t *testing.T) {
	settings := operation_setting.GetGeneralSetting()
	previousEnabled, previousInterval := settings.PingIntervalEnabled, settings.PingIntervalSeconds
	settings.PingIntervalEnabled, settings.PingIntervalSeconds = true, 60
	t.Cleanup(func() {
		settings.PingIntervalEnabled, settings.PingIntervalSeconds = previousEnabled, previousInterval
	})

	for _, test := range []struct {
		name        string
		interval    time.Duration
		waitForPing bool
	}{
		{name: "before first keepalive", interval: time.Hour},
		{name: "during header commit", interval: time.Millisecond, waitForPing: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			writer := &headerCommitWriter{
				ResponseRecorder: httptest.NewRecorder(),
				headerStarted:    make(chan struct{}),
			}
			c, _ := gin.CreateTestContext(writer)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
			stop := StartStreamKeepAlive(c, test.interval)
			defer stop()
			if test.waitForPing {
				select {
				case <-writer.headerStarted:
				case <-time.After(time.Second):
					t.Fatal("keepalive did not start")
				}
			}

			resp := &http.Response{
				Header: http.Header{
					"X-Reasoning-Included": {"true"},
					"X-Codex-Turn-State":   {"turn-state"},
				},
				Body: io.NopCloser(strings.NewReader("data: chunk\n\ndata: [DONE]\n\n")),
			}
			info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{}}
			var received []string
			StreamScannerHandler(c, resp, info, func(data string, _ *StreamResult) {
				received = append(received, data)
				assert.NoError(t, StringData(c, data))
			})
			stop()

			require.NotNil(t, info.StreamStatus)
			assert.True(t, info.StreamStatus.IsNormalEnd())
			assert.Equal(t, []string{"chunk"}, received)
			assert.True(t, strings.HasSuffix(writer.Body.String(), "data: chunk\n\n"))
			if test.waitForPing {
				assert.True(t, strings.HasPrefix(writer.Body.String(), ": PING\n\n"))
			} else {
				assert.Equal(t, "data: chunk\n\n", writer.Body.String())
				assert.Equal(t, "true", writer.Result().Header.Get("X-Reasoning-Included"))
				assert.Equal(t, "turn-state", writer.Result().Header.Get("X-Codex-Turn-State"))
			}
		})
	}
}

func TestChannelStreamResponseHeadersValidation(t *testing.T) {
	for _, tc := range []struct {
		name    string
		headers []string
		valid   bool
	}{
		{name: "legacy setting", valid: true},
		{name: "custom header names", headers: []string{"Msh-Usage-Cache-Write-Tokens-5m", " x-custom "}, valid: true},
		{name: "invalid name", headers: []string{"X Invalid"}},
		{name: "empty name", headers: []string{" "}},
		{name: "injected name", headers: []string{"X-Trace\r\nSet-Cookie"}},
		{name: "oversized name", headers: []string{strings.Repeat("X", 129)}},
		{name: "too many names", headers: make([]string, 65)},
		{name: "gateway encoding", headers: []string{"Content-Encoding"}},
		{name: "gateway stream type", headers: []string{"content-type"}},
		{name: "upstream session", headers: []string{"Set-Cookie"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			channel := &model.Channel{}
			channel.SetSetting(dto.ChannelSettings{StreamResponseHeaders: tc.headers})
			err := channel.ValidateSettings()
			if tc.valid {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
		})
	}
}

type cancelingErrorReadCloser struct {
	cancel context.CancelFunc
	once   sync.Once
}

func (r *cancelingErrorReadCloser) Read([]byte) (int, error) {
	r.once.Do(r.cancel)
	return 0, errors.New("scanner read failed after cancellation")
}

func (*cancelingErrorReadCloser) Close() error { return nil }

type visibleContentRecorderSpy struct {
	calls int
	texts []string
}

func (s *visibleContentRecorderSpy) RecordAttemptVisibleText(text string) {
	s.calls++
	s.texts = append(s.texts, text)
}

type attemptTPOTInvalidatorSpy struct {
	invalidated chan struct{}
	once        sync.Once
}

func (s *attemptTPOTInvalidatorSpy) MarkDynamicRoutingAttemptBackpressure() {
	s.once.Do(func() { close(s.invalidated) })
}

func init() {
	gin.SetMode(gin.TestMode)
	if constant.StreamingTimeout == 0 {
		constant.StreamingTimeout = 30
	}
}

func setupStreamTest(t *testing.T, body io.Reader) (*gin.Context, *http.Response, *relaycommon.RelayInfo) {
	t.Helper()

	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)

	resp := &http.Response{
		Body: io.NopCloser(body),
	}

	info := &relaycommon.RelayInfo{
		ChannelMeta: &relaycommon.ChannelMeta{},
	}

	return c, resp, info
}

func buildSSEBody(n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "data: {\"id\":%d,\"choices\":[{\"delta\":{\"content\":\"token_%d\"}}]}\n", i, i)
	}
	b.WriteString("data: [DONE]\n")
	return b.String()
}

func TestStreamChunkHasVisibleText(t *testing.T) {
	tests := []struct {
		name    string
		data    string
		visible bool
	}{
		{name: "metadata only", data: `{"id":"chatcmpl_1","choices":[{"delta":{"role":"assistant"}}]}`},
		{name: "openai content", data: `{"choices":[{"delta":{"content":"hello"}}]}`, visible: true},
		{name: "openai refusal", data: `{"choices":[{"delta":{"refusal":"I cannot help with that"}}]}`, visible: true},
		{name: "openai empty content", data: `{"choices":[{"delta":{"content":""}}]}`},
		{name: "openai completions text", data: `{"choices":[{"text":"hello"}]}`, visible: true},
		{name: "openai completions empty text", data: `{"choices":[{"text":""}]}`},
		{name: "responses lifecycle", data: `{"type":"response.created","response":{"id":"resp_1"}}`},
		{name: "responses output text", data: `{"type":"response.output_text.delta","delta":"hello"}`, visible: true},
		{name: "responses refusal", data: `{"type":"response.refusal.delta","delta":"I cannot help with that"}`, visible: true},
		{name: "responses reasoning text", data: `{"type":"response.reasoning_text.delta","delta":"hidden"}`},
		{name: "anthropic message metadata", data: `{"type":"message_start","message":{"id":"msg_1"}}`},
		{name: "anthropic text delta", data: `{"type":"content_block_delta","delta":{"type":"text_delta","text":"hello"}}`, visible: true},
		{name: "anthropic thinking delta", data: `{"type":"content_block_delta","delta":{"type":"thinking_delta","thinking":"hidden"}}`},
		{name: "gemini text", data: `{"candidates":[{"content":{"parts":[{"text":"hello"}]}}]}`, visible: true},
		{name: "gemini thought text", data: `{"candidates":[{"content":{"parts":[{"thought":true,"text":"hidden"}]}}]}`},
		{name: "gemini usage metadata", data: `{"usageMetadata":{"promptTokenCount":5}}`},
		{name: "invalid json", data: `not-json`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.visible, StreamChunkHasVisibleText(tt.data))
		})
	}
}

func TestStreamChunkVisibleTextExcludesNonVisibleModalities(t *testing.T) {
	tests := []struct {
		name string
		data string
		text string
	}{
		{
			name: "chat content excludes reasoning and tools",
			data: `{"choices":[{"delta":{"reasoning_content":"hidden","content":"visible","tool_calls":[{"id":"call_1"}]}}]}`,
			text: "visible",
		},
		{
			name: "chat content array includes only visible text parts",
			data: `{"choices":[{"delta":{"content":[{"type":"reasoning","text":"hidden-r"},{"type":"thinking","text":"hidden-t"},{"type":"analysis","text":"hidden-a"},{"type":"tool_call","text":"hidden-tool"},{"type":"audio","text":"hidden-audio"},{"type":"vendor_unknown","text":"hidden-unknown"},{"type":"text","text":"visible"},{"type":"output_text","text":" output"},{"type":"refusal","text":" refusal"},{"text":" plain"}]}}]}`,
			text: "visible output refusal plain",
		},
		{name: "chat refusal", data: `{"choices":[{"delta":{"refusal":"chat refusal"}}]}`, text: "chat refusal"},
		{name: "completions text", data: `{"choices":[{"text":"completion"}]}`, text: "completion"},
		{name: "responses text", data: `{"type":"response.output_text.delta","delta":"response"}`, text: "response"},
		{name: "responses refusal", data: `{"type":"response.refusal.delta","delta":"responses refusal"}`, text: "responses refusal"},
		{name: "anthropic text", data: `{"type":"content_block_delta","delta":{"type":"text_delta","text":"anthropic"}}`, text: "anthropic"},
		{
			name: "gemini excludes thought and media",
			data: `{"candidates":[{"content":{"parts":[{"thought":true,"text":"hidden"},{"inlineData":{"mimeType":"audio/wav"}},{"text":"gemini"}]}}]}`,
			text: "gemini",
		},
		{name: "tool only", data: `{"choices":[{"delta":{"tool_calls":[{"id":"call_1"}]}}]}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.text, StreamChunkVisibleText(tt.data))
		})
	}
}

func TestRecordAttemptVisibleStreamChunkRecordsEveryVisibleEvent(t *testing.T) {
	recorder := &visibleContentRecorderSpy{}
	for _, data := range []string{
		`{"choices":[{"delta":{"role":"assistant"}}]}`,
		`{"choices":[{"delta":{"content":"hel"}}]}`,
		`{"choices":[{"delta":{"content":"lo"}}]}`,
	} {
		recordAttemptVisibleStreamChunk(recorder, data)
	}

	assert.Equal(t, 2, recorder.calls)
}

func TestRecordAttemptVisibleStreamChunkWaitsForVisibleContentPart(t *testing.T) {
	recorder := &visibleContentRecorderSpy{}
	recordAttemptVisibleStreamChunk(recorder, `{"choices":[{"delta":{"content":[{"type":"reasoning","text":"hidden"}]}}]}`)
	assert.Zero(t, recorder.calls)

	recordAttemptVisibleStreamChunk(recorder, `{"choices":[{"delta":{"content":[{"type":"text","text":"visible"}]}}]}`)

	assert.Equal(t, 1, recorder.calls)
	assert.Equal(t, []string{"visible"}, recorder.texts)
}

func TestRefusalFirstFrameSetsVisibleTimingAndDenominatorText(t *testing.T) {
	tests := []struct {
		name    string
		payload string
		text    string
	}{
		{
			name:    "chat refusal",
			payload: `{"choices":[{"delta":{"refusal":"chat refusal"}}]}`,
			text:    "chat refusal",
		},
		{
			name:    "responses refusal",
			payload: `{"type":"response.refusal.delta","delta":"responses refusal"}`,
			text:    "responses refusal",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			info := &relaycommon.RelayInfo{IsStream: true}
			info.BeginDynamicRoutingAttempt(17, info.GetChannelType(), "public-model", true)
			info.MarkAttemptUpstreamStarted()

			recordAttemptVisibleStreamChunk(info, tt.payload)

			assert.Equal(t, tt.text, info.DynamicRoutingAttemptVisibleText())
			info.StreamStatus = relaycommon.NewStreamStatus()
			info.StreamStatus.SetEndReason(relaycommon.StreamEndReasonDone, nil)
			sample, observed := info.FinishDynamicRoutingAttempt(nil)
			require.True(t, observed)
			assert.True(t, sample.Success)
			assert.False(t, sample.FirstContentAt.IsZero())
		})
	}
}

func TestEnqueueStreamDataInvalidatesTPOTBeforeWaitingForBackpressure(t *testing.T) {
	const queueSize = 10
	dataChan := make(chan string, queueSize)
	for i := 0; i < queueSize; i++ {
		dataChan <- fmt.Sprintf("queued-%d", i)
	}

	invalidator := &attemptTPOTInvalidatorSpy{invalidated: make(chan struct{})}
	returned := make(chan bool, 1)
	go func() {
		returned <- EnqueueStreamDataWithBackpressure(context.Background(), dataChan, "blocked-eleventh-chunk", invalidator)
	}()

	select {
	case <-invalidator.invalidated:
	case <-time.After(time.Second):
		t.Fatal("TPOT was not invalidated when the downstream queue filled")
	}
	select {
	case <-returned:
		t.Fatal("enqueue returned before the blocked downstream queue made room")
	default:
	}

	<-dataChan
	select {
	case enqueued := <-returned:
		assert.True(t, enqueued)
	case <-time.After(time.Second):
		t.Fatal("enqueue did not resume after the downstream queue made room")
	}
	for i := 1; i < queueSize; i++ {
		assert.Equal(t, fmt.Sprintf("queued-%d", i), <-dataChan)
	}
	assert.Equal(t, "blocked-eleventh-chunk", <-dataChan)
}

func TestCloseUpstreamOnContextUnblocksSilentReader(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	reader, writer := io.Pipe()
	t.Cleanup(func() { _ = writer.Close() })
	producerDone := make(chan struct{})
	watcherDone := CloseUpstreamOnContext(ctx, reader, producerDone)
	readDone := make(chan error, 1)
	go func() {
		_, err := reader.Read(make([]byte, 1))
		readDone <- err
	}()

	cancel()
	select {
	case <-watcherDone:
	case <-time.After(time.Second):
		t.Fatal("context watcher did not close the silent upstream")
	}
	select {
	case err := <-readDone:
		require.Error(t, err)
	case <-time.After(time.Second):
		t.Fatal("silent upstream read remained blocked after cancellation")
	}
}

// ---------- Basic correctness ----------

func TestStreamScannerHandler_NilInputs(t *testing.T) {
	t.Parallel()

	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/", nil)

	info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{}}

	StreamScannerHandler(c, nil, info, func(data string, sr *StreamResult) {})
	StreamScannerHandler(c, &http.Response{Body: io.NopCloser(strings.NewReader(""))}, info, nil)
}

func TestNewStreamScanner_AllowsLargeStreamLine(t *testing.T) {
	oldBufferMB := constant.StreamScannerMaxBufferMB
	constant.StreamScannerMaxBufferMB = 1
	t.Cleanup(func() {
		constant.StreamScannerMaxBufferMB = oldBufferMB
	})

	payload := strings.Repeat("x", 128<<10)
	scanner := NewStreamScanner(strings.NewReader("data: " + payload + "\n"))
	scanner.Split(bufio.ScanLines)

	require.True(t, scanner.Scan())
	assert.Equal(t, "data: "+payload, scanner.Text())
	require.NoError(t, scanner.Err())
}

func TestStreamScannerHandler_EmptyBody(t *testing.T) {
	t.Parallel()

	c, resp, info := setupStreamTest(t, strings.NewReader(""))

	var called atomic.Bool
	StreamScannerHandler(c, resp, info, func(data string, sr *StreamResult) {
		called.Store(true)
	})

	assert.False(t, called.Load(), "handler should not be called for empty body")
}

func TestStreamScannerHandler_1000Chunks(t *testing.T) {
	t.Parallel()

	const numChunks = 1000
	body := buildSSEBody(numChunks)
	c, resp, info := setupStreamTest(t, strings.NewReader(body))

	var count atomic.Int64
	StreamScannerHandler(c, resp, info, func(data string, sr *StreamResult) {
		count.Add(1)
	})

	assert.Equal(t, int64(numChunks), count.Load())
	assert.Equal(t, numChunks, info.ReceivedResponseCount)
}

func TestStreamScannerHandler_OrderPreserved(t *testing.T) {
	t.Parallel()

	const numChunks = 500
	body := buildSSEBody(numChunks)
	c, resp, info := setupStreamTest(t, strings.NewReader(body))

	var mu sync.Mutex
	received := make([]string, 0, numChunks)

	StreamScannerHandler(c, resp, info, func(data string, sr *StreamResult) {
		mu.Lock()
		received = append(received, data)
		mu.Unlock()
	})

	require.Equal(t, numChunks, len(received))
	for i := range numChunks {
		expected := fmt.Sprintf("{\"id\":%d,\"choices\":[{\"delta\":{\"content\":\"token_%d\"}}]}", i, i)
		assert.Equal(t, expected, received[i], "chunk %d out of order", i)
	}
}

func TestStreamScannerHandlerRecordsEveryVisibleChunkBeforeDelivery(t *testing.T) {
	body := strings.Join([]string{
		`data: {"id":"chunk-1","choices":[{"delta":{"role":"assistant"}}]}`,
		`data: {"id":"chunk-2","choices":[{"delta":{"content":"hel"}}]}`,
		`data: {"id":"chunk-3","choices":[{"delta":{"content":"lo"}}]}`,
		`data: [DONE]`,
	}, "\n")
	c, resp, info := setupStreamTest(t, strings.NewReader(body))
	info.IsStream = true
	info.BeginDynamicRoutingAttempt(17, info.GetChannelType(), "public-model", true)
	info.MarkAttemptUpstreamStarted()
	var sample relaycommon.DynamicRoutingAttemptSample
	var observed bool

	StreamScannerHandler(c, resp, info, func(data string, _ *StreamResult) {
		if strings.Contains(data, `"content":"lo"`) {
			info.SetAttemptCompletionTokens(3)
			info.StreamStatus.SetEndReason(relaycommon.StreamEndReasonDone, nil)
			sample, observed = info.FinishDynamicRoutingAttempt(nil)
		}
	})

	require.True(t, observed)
	assert.False(t, sample.FirstContentAt.IsZero(), "visible content must be recorded before its downstream callback")
}

func TestStreamScannerHandler_DoneStopsScanner(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name string
		line string
		want []string
	}{
		{name: "bare", line: "[DONE]", want: []string{"before"}},
		{name: "bare with whitespace", line: " \t[DONE] \t\r", want: []string{"before"}},
		{name: "data prefixed", line: "data: [DONE]", want: []string{"before"}},
		{name: "data without space", line: "data:[DONE]", want: []string{"before"}},
		{name: "data with whitespace", line: "data: \t[DONE] \t\r", want: []string{"before"}},
		{name: "bare prefix is not done", line: "[DONE]extra", want: []string{"before", "after"}},
		{name: "data prefix is not done", line: "data: [DONE]extra", want: []string{"before", "[DONE]extra", "after"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			body := "data: before\n" + test.line + "\ndata: after\ndata: [DONE]\n"
			c, resp, info := setupStreamTest(t, strings.NewReader(body))
			info.DisablePing = true

			var received []string
			StreamScannerHandler(c, resp, info, func(data string, _ *StreamResult) {
				received = append(received, data)
			})

			assert.Equal(t, test.want, received)
			require.NotNil(t, info.StreamStatus)
			assert.Equal(t, relaycommon.StreamEndReasonDone, info.StreamStatus.EndReason)
			assert.NoError(t, info.StreamStatus.EndError)
			assert.Equal(t, len(test.want), info.ReceivedResponseCount)
		})
	}
}

func TestStreamScannerHandler_StopStopsStream(t *testing.T) {
	t.Parallel()

	const numChunks = 200
	body := buildSSEBody(numChunks)
	c, resp, info := setupStreamTest(t, strings.NewReader(body))

	const stopAt int64 = 50
	var count atomic.Int64
	StreamScannerHandler(c, resp, info, func(data string, sr *StreamResult) {
		n := count.Add(1)
		if n >= stopAt {
			sr.Stop(fmt.Errorf("fatal at %d", n))
		}
	})

	assert.Equal(t, stopAt, count.Load())
	require.NotNil(t, info.StreamStatus)
	assert.Equal(t, relaycommon.StreamEndReasonHandlerStop, info.StreamStatus.EndReason)
}

func TestStreamScannerHandler_SkipsNonDataLines(t *testing.T) {
	t.Parallel()

	var b strings.Builder
	b.WriteString(": comment line\n")
	b.WriteString("event: message\n")
	b.WriteString("id: 12345\n")
	b.WriteString("retry: 5000\n")
	for i := range 100 {
		fmt.Fprintf(&b, "data: payload_%d\n", i)
		b.WriteString(": interleaved comment\n")
	}
	b.WriteString("data: [DONE]\n")

	c, resp, info := setupStreamTest(t, strings.NewReader(b.String()))

	var count atomic.Int64
	StreamScannerHandler(c, resp, info, func(data string, sr *StreamResult) {
		count.Add(1)
	})

	assert.Equal(t, int64(100), count.Load())
}

func TestStreamScannerHandler_DataWithExtraSpaces(t *testing.T) {
	t.Parallel()

	body := "data:   {\"trimmed\":true}  \ndata: [DONE]\n"
	c, resp, info := setupStreamTest(t, strings.NewReader(body))

	var got string
	StreamScannerHandler(c, resp, info, func(data string, sr *StreamResult) {
		got = data
	})

	assert.Equal(t, "{\"trimmed\":true}", got)
}

// TestStreamScannerHandler_ClientCancelAbortsUpstreamAndReturns pins the
// disconnect contract: when the client goes away, the handler must return
// promptly (all goroutines joined, so the gin.Context can never leak into a
// pooled reuse), the upstream body must be closed to stop token generation,
// and no data received after the disconnect may be processed or written.
func TestStreamScannerHandler_ClientCancelAbortsUpstreamAndReturns(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	pr, pw := io.Pipe()
	t.Cleanup(func() {
		_ = pr.Close()
		_ = pw.Close()
	})

	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil).WithContext(ctx)

	resp := &http.Response{Body: pr}
	info := &relaycommon.RelayInfo{
		DisablePing: true,
		ChannelMeta: &relaycommon.ChannelMeta{},
	}

	var count atomic.Int64
	firstHandled := make(chan struct{})
	done := make(chan struct{})
	go func() {
		StreamScannerHandler(c, resp, info, func(data string, sr *StreamResult) {
			count.Add(1)
			_ = StringData(c, data)
			if data == "first" {
				close(firstHandled)
			}
		})
		close(done)
	}()

	_, err := fmt.Fprint(pw, "data: first\n")
	require.NoError(t, err)

	select {
	case <-firstHandled:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for first chunk")
	}

	cancel()

	// The handler must return without any further upstream input: cleanup
	// closes resp.Body, which unblocks the scanner goroutine.
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("handler did not return after client disconnect")
	}

	// Upstream read side must be closed so the provider stops generating
	// (and billing) for a request nobody is listening to.
	_, err = fmt.Fprint(pw, "data: second\n")
	require.ErrorIs(t, err, io.ErrClosedPipe, "upstream body should be closed after client disconnect")

	assert.Equal(t, int64(1), count.Load(), "no chunk after disconnect should be processed")
	require.NotNil(t, info.StreamStatus)
	assert.Equal(t, relaycommon.StreamEndReasonClientGone, info.StreamStatus.EndReason)

	body := recorder.Body.String()
	assert.Contains(t, body, "first")
	assert.NotContains(t, body, "second")
}

func TestStreamScannerHandlerClientCancellationWinsScannerErrorRace(t *testing.T) {
	requestContext, cancel := context.WithCancel(context.Background())
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil).WithContext(requestContext)
	resp := &http.Response{Body: &cancelingErrorReadCloser{cancel: cancel}}
	info := &relaycommon.RelayInfo{
		DisablePing: true,
		ChannelMeta: &relaycommon.ChannelMeta{},
	}

	StreamScannerHandler(c, resp, info, func(string, *StreamResult) {})

	require.NotNil(t, info.StreamStatus)
	reason, endErr := info.StreamStatus.End()
	assert.Equal(t, relaycommon.StreamEndReasonClientGone, reason)
	assert.ErrorIs(t, endErr, context.Canceled)
}

// ---------- Ping tests ----------

func TestStreamScannerHandler_PingSentDuringSlowUpstream(t *testing.T) {
	setting := operation_setting.GetGeneralSetting()
	oldEnabled := setting.PingIntervalEnabled
	oldSeconds := setting.PingIntervalSeconds
	setting.PingIntervalEnabled = true
	setting.PingIntervalSeconds = 1
	t.Cleanup(func() {
		setting.PingIntervalEnabled = oldEnabled
		setting.PingIntervalSeconds = oldSeconds
	})

	pr, pw := io.Pipe()
	go func() {
		defer pw.Close()
		for i := range 4 {
			fmt.Fprintf(pw, "data: chunk_%d\n", i)
			time.Sleep(400 * time.Millisecond)
		}
		fmt.Fprint(pw, "data: [DONE]\n")
	}()

	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)

	resp := &http.Response{Body: pr}
	info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{}}

	var count atomic.Int64
	done := make(chan struct{})
	go func() {
		StreamScannerHandler(c, resp, info, func(data string, sr *StreamResult) {
			count.Add(1)
		})
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for stream to finish")
	}

	assert.Equal(t, int64(4), count.Load())

	body := recorder.Body.String()
	pingCount := strings.Count(body, ": PING")
	assert.GreaterOrEqual(t, pingCount, 1,
		"expected at least 1 ping during slow stream with 1s interval; got %d", pingCount)
}

func TestStreamScannerHandler_PingDisabledByRelayInfo(t *testing.T) {
	setting := operation_setting.GetGeneralSetting()
	oldEnabled := setting.PingIntervalEnabled
	oldSeconds := setting.PingIntervalSeconds
	setting.PingIntervalEnabled = true
	setting.PingIntervalSeconds = 1
	t.Cleanup(func() {
		setting.PingIntervalEnabled = oldEnabled
		setting.PingIntervalSeconds = oldSeconds
	})

	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)

	resp := &http.Response{Body: io.NopCloser(strings.NewReader(buildSSEBody(5)))}
	info := &relaycommon.RelayInfo{
		DisablePing: true,
		ChannelMeta: &relaycommon.ChannelMeta{},
	}

	var count atomic.Int64
	done := make(chan struct{})
	go func() {
		StreamScannerHandler(c, resp, info, func(data string, sr *StreamResult) {
			count.Add(1)
		})
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out")
	}

	assert.Equal(t, int64(5), count.Load())

	body := recorder.Body.String()
	pingCount := strings.Count(body, ": PING")
	assert.Equal(t, 0, pingCount, "pings should be disabled when DisablePing=true")
}

// ---------- StreamStatus integration ----------

func TestStreamScannerHandler_StreamStatus_DoneReason(t *testing.T) {
	t.Parallel()

	body := buildSSEBody(10)
	c, resp, info := setupStreamTest(t, strings.NewReader(body))

	StreamScannerHandler(c, resp, info, func(data string, sr *StreamResult) {})

	require.NotNil(t, info.StreamStatus)
	assert.Equal(t, relaycommon.StreamEndReasonDone, info.StreamStatus.EndReason)
	assert.Nil(t, info.StreamStatus.EndError)
	assert.True(t, info.StreamStatus.IsNormalEnd())
	assert.False(t, info.StreamStatus.HasErrors())
}

func TestStreamScannerHandlerEmptyTerminalDoesNotPublishHealthSuccess(t *testing.T) {
	tests := []struct {
		name    string
		body    string
		success bool
		hard    bool
	}{
		{name: "empty body", hard: true},
		{name: "DONE only", body: "data: [DONE]\n", hard: true},
		{
			name:    "metadata then DONE",
			body:    "data: {\"choices\":[{\"delta\":{\"role\":\"assistant\"}}]}\ndata: [DONE]\n",
			success: true,
		},
		{
			name:    "tool call then DONE",
			body:    "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"function\":{\"name\":\"lookup\"}}]}}]}\ndata: [DONE]\n",
			success: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, resp, info := setupStreamTest(t, strings.NewReader(tt.body))
			info.IsStream = true
			info.BeginDynamicRoutingAttempt(17, info.GetChannelType(), "public-model", true)
			info.MarkAttemptUpstreamStarted()
			info.SetAttemptHTTPStatus(http.StatusOK)

			StreamScannerHandler(c, resp, info, func(string, *StreamResult) {})
			sample, observed := info.FinishDynamicRoutingAttempt(nil)

			require.True(t, observed)
			assert.Equal(t, tt.success, sample.Success)
			assert.Equal(t, tt.hard, sample.HardFailure)
			assert.False(t, sample.HasTTFT)
			assert.False(t, sample.HasTPOT)
		})
	}
}

func TestStreamScannerHandler_StreamStatus_EOFWithoutDone(t *testing.T) {
	t.Parallel()

	var b strings.Builder
	for i := range 5 {
		fmt.Fprintf(&b, "data: {\"id\":%d}\n", i)
	}
	c, resp, info := setupStreamTest(t, strings.NewReader(b.String()))

	StreamScannerHandler(c, resp, info, func(data string, sr *StreamResult) {})

	require.NotNil(t, info.StreamStatus)
	assert.Equal(t, relaycommon.StreamEndReasonEOF, info.StreamStatus.EndReason)
	assert.True(t, info.StreamStatus.IsNormalEnd())
}

func TestStreamScannerHandler_StreamStatus_HandlerStop(t *testing.T) {
	t.Parallel()

	body := buildSSEBody(100)
	c, resp, info := setupStreamTest(t, strings.NewReader(body))

	var count atomic.Int64
	StreamScannerHandler(c, resp, info, func(data string, sr *StreamResult) {
		n := count.Add(1)
		if n >= 10 {
			sr.Stop(fmt.Errorf("stop at 10"))
		}
	})

	require.NotNil(t, info.StreamStatus)
	assert.Equal(t, relaycommon.StreamEndReasonHandlerStop, info.StreamStatus.EndReason)
	assert.True(t, info.StreamStatus.HasErrors())
}

func TestStreamScannerHandler_StreamStatus_HandlerDone(t *testing.T) {
	t.Parallel()

	body := buildSSEBody(20)
	c, resp, info := setupStreamTest(t, strings.NewReader(body))

	var count atomic.Int64
	StreamScannerHandler(c, resp, info, func(data string, sr *StreamResult) {
		n := count.Add(1)
		if n >= 5 {
			sr.Done()
		}
	})

	assert.Equal(t, int64(5), count.Load())
	require.NotNil(t, info.StreamStatus)
	assert.Equal(t, relaycommon.StreamEndReasonDone, info.StreamStatus.EndReason)
	assert.False(t, info.StreamStatus.HasErrors())
}

func TestStreamScannerHandler_StreamStatus_Timeout(t *testing.T) {
	// Not parallel: modifies global constant.StreamingTimeout
	oldTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 1
	t.Cleanup(func() { constant.StreamingTimeout = oldTimeout })

	pr, pw := io.Pipe()
	go func() {
		fmt.Fprint(pw, "data: {\"id\":1}\n")
		time.Sleep(2 * time.Second)
		pw.Close()
	}()

	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)

	resp := &http.Response{Body: pr}
	info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{}}

	done := make(chan struct{})
	go func() {
		StreamScannerHandler(c, resp, info, func(data string, sr *StreamResult) {})
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for stream timeout")
	}

	require.NotNil(t, info.StreamStatus)
	assert.Equal(t, relaycommon.StreamEndReasonTimeout, info.StreamStatus.EndReason)
	assert.False(t, info.StreamStatus.IsNormalEnd())
}

func TestStreamScannerHandler_ZeroStreamingTimeoutDisablesIdleWatchdog(t *testing.T) {
	oldTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 0
	t.Cleanup(func() { constant.StreamingTimeout = oldTimeout })
	c, resp, info := setupStreamTest(t, strings.NewReader("data: [DONE]\n"))

	StreamScannerHandler(c, resp, info, func(string, *StreamResult) {})

	require.NotNil(t, info.StreamStatus)
	assert.Equal(t, relaycommon.StreamEndReasonDone, info.StreamStatus.EndReason)
}

func TestStreamScannerHandler_StreamStatus_SoftErrors(t *testing.T) {
	t.Parallel()

	body := buildSSEBody(10)
	c, resp, info := setupStreamTest(t, strings.NewReader(body))

	StreamScannerHandler(c, resp, info, func(data string, sr *StreamResult) {
		sr.Error(fmt.Errorf("soft error for chunk"))
	})

	require.NotNil(t, info.StreamStatus)
	assert.Equal(t, relaycommon.StreamEndReasonDone, info.StreamStatus.EndReason)
	assert.True(t, info.StreamStatus.HasErrors())
	assert.Equal(t, 10, info.StreamStatus.TotalErrorCount())
}

func TestStreamScannerHandler_StreamStatus_MultipleErrorsPerChunk(t *testing.T) {
	t.Parallel()

	body := buildSSEBody(5)
	c, resp, info := setupStreamTest(t, strings.NewReader(body))

	StreamScannerHandler(c, resp, info, func(data string, sr *StreamResult) {
		sr.Error(fmt.Errorf("error A"))
		sr.Error(fmt.Errorf("error B"))
	})

	require.NotNil(t, info.StreamStatus)
	assert.Equal(t, relaycommon.StreamEndReasonDone, info.StreamStatus.EndReason)
	assert.Equal(t, 10, info.StreamStatus.TotalErrorCount())
}

func TestStreamScannerHandler_StreamStatus_ErrorThenStop(t *testing.T) {
	t.Parallel()

	// Use a large body without [DONE] to avoid race between scanner's [DONE]
	// and handler's Stop on the sync.Once EndReason.
	var b strings.Builder
	for i := range 100 {
		fmt.Fprintf(&b, "data: {\"id\":%d}\n", i)
	}
	c, resp, info := setupStreamTest(t, strings.NewReader(b.String()))

	var count atomic.Int64
	StreamScannerHandler(c, resp, info, func(data string, sr *StreamResult) {
		count.Add(1)
		sr.Error(fmt.Errorf("soft error"))
		sr.Stop(fmt.Errorf("fatal"))
	})

	assert.Equal(t, int64(1), count.Load())
	require.NotNil(t, info.StreamStatus)
	assert.Equal(t, relaycommon.StreamEndReasonHandlerStop, info.StreamStatus.EndReason)
	assert.Equal(t, 2, info.StreamStatus.TotalErrorCount())
}

func TestStreamScannerHandler_StreamStatus_InitializedIfNil(t *testing.T) {
	t.Parallel()

	body := buildSSEBody(1)
	c, resp, info := setupStreamTest(t, strings.NewReader(body))

	assert.Nil(t, info.StreamStatus)

	StreamScannerHandler(c, resp, info, func(data string, sr *StreamResult) {})

	assert.NotNil(t, info.StreamStatus)
}

func TestStreamScannerHandler_StreamStatus_ReplacesPreInitialized(t *testing.T) {
	t.Parallel()

	body := buildSSEBody(5)
	c, resp, info := setupStreamTest(t, strings.NewReader(body))

	info.StreamStatus = relaycommon.NewStreamStatus()
	info.StreamStatus.RecordError("pre-existing error")

	StreamScannerHandler(c, resp, info, func(data string, sr *StreamResult) {})

	assert.Equal(t, relaycommon.StreamEndReasonDone, info.StreamStatus.EndReason)
	assert.Equal(t, 0, info.StreamStatus.TotalErrorCount())
}

func TestNewStreamScannerCallerLimit(t *testing.T) {
	// The smaller buffer must actually constrain a line; a preallocated 64 KiB
	// buffer would otherwise bypass this caller's 1 KiB limit in bufio.Scanner.
	scanner := NewStreamScanner(strings.NewReader(strings.Repeat("x", 2048)+"\n"), 1024)
	assert.False(t, scanner.Scan())
	require.Error(t, scanner.Err())
	scanner = NewStreamScanner(strings.NewReader("data: ok\n"), 1024)
	require.True(t, scanner.Scan())
	assert.Equal(t, "data: ok", scanner.Text())
	require.NoError(t, scanner.Err())
}

func TestChatEarlyChunkStreamSerialization(t *testing.T) {
	for _, variant := range []string{"enabled", "observe", "truncated", "upstream_first"} {
		t.Run(variant, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				mode := "enabled"
				if variant == "observe" {
					mode = "observe"
				}
				db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
				require.NoError(t, err)
				previousDB, previousRedis, previousCache := model.DB, common.RedisEnabled, common.MemoryCacheEnabled
				model.DB, common.RedisEnabled, common.MemoryCacheEnabled = db, false, false
				t.Cleanup(func() {
					model.DB, common.RedisEnabled, common.MemoryCacheEnabled = previousDB, previousRedis, previousCache
					sqlDB, _ := db.DB()
					_ = sqlDB.Close()
				})
				require.NoError(t, db.AutoMigrate(&model.User{}, &model.Channel{}, &model.ModelRoutingPool{}, &model.UserRoutingStrategy{}, &model.UserGroupChannelRoutingOverride{}, &model.UserRoutingServiceType{}))
				require.NoError(t, db.Create(&model.User{Id: 42, Username: "early-qa", Role: 1, AffCode: "early-qa"}).Error)
				name := "early-stream-" + variant
				channel := model.Channel{Id: 8001, Type: 1, Models: name, Group: "default"}
				require.NoError(t, db.Create(&channel).Error)
				require.NoError(t, db.Create(&model.ModelRoutingPool{RoutingGroup: "default", Model: name, Mode: "priority", ChannelsJSON: "[]", TuningJSON: fmt.Sprintf(`{"chat_early_chunk":{"mode":%q}}`, mode)}).Error)
				body := []byte(`{"model":"` + name + `","messages":[{"role":"user","content":"` + strings.Repeat("prefix ", 500) + `"}],"stream":true}`)
				recorder := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(recorder)
				c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(string(body)))
				common.SetContextKey(c, constant.ContextKeyUserId, 42)
				common.SetContextKey(c, constant.ContextKeyDynamicRoutingEligible, true)
				common.SetContextKey(c, constant.ContextKeyResponseId, "public-id")
				p := &service.RetryParam{Ctx: c, TokenGroup: "default", ModelName: name, RequestBody: body, DynamicRoutingEligible: true}
				service.RequestPolicy(c).Successful = true
				service.BindChatPrefixChannel(c, &channel)
				service.RecordChatPrefixSuccess(p, channel.Id)
				now := time.Now()
				info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: "upstream"}, IsStream: true, RelayFormat: types.RelayFormatOpenAI, UsingGroup: "default", UserId: 42, StartTime: now.Add(-5750 * time.Millisecond), ResponseId: "public-id"}
				info.StreamStatus = relaycommon.NewStreamStatus()
				info.StreamStatus.SetEndReason(relaycommon.StreamEndReasonDone, nil)
				// Deterministic successful history, using the same public recorder
				// used by real requests rather than substituting the predictor.
				for range 100 {
					service.BeginChatEarlyChunkAttempt(p, info, &channel)
					service.ChatEarlyChunk(c).Load(c, info.UpstreamModelName, now)
					service.ObserveChatEarlyChunkData(c, `{"choices":[{"delta":{"content":"history"}}]}`, now)
					service.FinishChatEarlyChunkAttempt(c, info, nil)
				}
				c.Set("chat_early_chunk_stream", nil) // Seed history and the following live request have separate SSE lifetimes.
				info.StartTime = now
				info.FirstResponseTime = now.Add(-time.Second)
				service.BeginChatEarlyChunkAttempt(p, info, &channel)
				reader, writer := io.Pipe()
				defer writer.Close()
				done := make(chan struct{})
				go func() {
					defer close(done)
					StreamScannerHandler(c, &http.Response{StatusCode: 200, Header: make(http.Header), Body: reader}, info, func(data string, sr *StreamResult) {
						if err := StringData(c, data); err != nil {
							sr.ClientGone(err)
						}
					})
				}()
				synctest.Wait()
				if variant == "upstream_first" {
					_, err = io.WriteString(writer, "data: {\"choices\":[{\"delta\":{\"role\":\"assistant\"}}]}\n\n")
					require.NoError(t, err)
					synctest.Wait()
				}
				// synctest advances virtual time: no wall-clock sleeps or timing races.
				time.Sleep(5500 * time.Millisecond)
				synctest.Wait()
				if mode == "enabled" && variant != "upstream_first" {
					assert.Contains(t, recorder.Body.String(), `"content":""`)
					assert.Contains(t, recorder.Body.String(), `"id":"public-id"`)
					assert.Contains(t, recorder.Body.String(), `"finish_reason":null`)
					assert.NotContains(t, recorder.Body.String(), `"usage"`)
				} else if mode == "observe" {
					assert.Empty(t, recorder.Body.String())
				}
				assert.Empty(t, c.GetString(common.UpstreamResponseIdKey), "a synthetic ID is never captured as an upstream ID")
				if variant != "upstream_first" {
					assert.Zero(t, info.ReceivedResponseCount, "synthetic events do not become upstream performance samples")
				}
				if variant == "truncated" {
					require.NoError(t, writer.Close())
					<-done
					require.Error(t, Done(c), "an upstream EOF after pre-emission must not become a successful DONE")
					apiErr := service.ChatEarlyChunkStreamError(c)
					require.NotNil(t, apiErr)
					require.NoError(t, WriteChatEarlyChunkError(c, apiErr))
					require.NoError(t, WriteChatEarlyChunkError(c, apiErr))
					assert.Equal(t, 1, strings.Count(recorder.Body.String(), `"error":`))
					assert.Equal(t, 1, strings.Count(recorder.Body.String(), "[DONE]"))
					assert.Equal(t, 200, recorder.Code)
					return
				}
				_, err = io.WriteString(writer, "data: {\"id\":\"provider-id\",\"model\":\"internal-model\",\"created\":9,\"choices\":[{\"delta\":{\"content\":\"real\"}}]}\n\ndata: [DONE]\n\n")
				require.NoError(t, err)
				<-done
				assert.Contains(t, recorder.Body.String(), `"content":"real"`)
				assert.Equal(t, "provider-id", c.GetString(common.UpstreamResponseIdKey))
				observation := service.ChatEarlyChunk(c).Snapshot(info)
				if variant == "upstream_first" {
					assert.Nil(t, observation.DecisionMS)
					assert.False(t, observation.Sent)
					assert.NotContains(t, recorder.Body.String(), `"content":""`)
					return
				}
				require.NotNil(t, observation.DecisionMS)
				assert.True(t, observation.MetTarget)
				assert.Equal(t, mode == "enabled", observation.Sent)
				if mode == "enabled" {
					assert.Contains(t, recorder.Body.String(), `"model":"`+name+`"`)
				}
			})
		})
	}
}

// ---------- Write deadlines ----------

type deadlineRecorder struct {
	*httptest.ResponseRecorder
	deadlines []time.Time
}

func (r *deadlineRecorder) SetWriteDeadline(deadline time.Time) error {
	r.deadlines = append(r.deadlines, deadline)
	return nil
}

func TestStreamWriteBudget(t *testing.T) {
	start := time.Unix(1_800_000_000, 0)
	var budget StreamWriteBudget
	steps := []struct {
		name  string
		at    time.Duration
		bytes int
		want  time.Duration
	}{
		{"small event", 0, 8 << 10, 31 * time.Second},
		{"image event gets the time a slow client needs", 0, 3600 << 10, 481 * time.Second},
		{"next write keeps the image budget", 60 * time.Second, 8 << 10, 482 * time.Second},
		{"budget starts over once it ran out", 600 * time.Second, 8 << 10, 631 * time.Second},
	}
	for _, step := range steps {
		assert.Equal(t, start.Add(step.want), budget.Deadline(start.Add(step.at), step.bytes), step.name)
	}
}

func TestSetEventStreamHeadersBoundsStreamWritesByBudget(t *testing.T) {
	recorder := &deadlineRecorder{ResponseRecorder: httptest.NewRecorder()}
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/images/generations", nil)
	SetEventStreamHeaders(c)

	before := time.Now()
	require.NoError(t, StringData(c, strings.Repeat("A", 3600<<10)))

	require.NotEmpty(t, recorder.deadlines)
	assert.False(t, recorder.deadlines[0].Before(before.Add(streamWriteTimeout+450*time.Second)))
	assert.Contains(t, recorder.Body.String(), "data: AAAA")
}
