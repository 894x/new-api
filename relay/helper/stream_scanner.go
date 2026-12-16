package helper

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/logger"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"

	"github.com/bytedance/gopkg/util/gopool"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

const (
	InitialScannerBufferSize    = 64 << 10  // 64KB (64*1024)
	DefaultMaxScannerBufferSize = 128 << 20 // 128 MiB default maximum SSE event size
	DefaultPingInterval         = 10 * time.Second
	// streamWriteTimeout bounds a write blocked on a client that stopped
	// reading so the unconditional wg.Wait() in cleanup can always finish.
	// Without it, a connected client with a full TCP buffer (no server
	// WriteTimeout) could hang the handler forever. StreamWriteBudget adds the
	// time a client reading at streamMinClientRate needs for the data.
	streamWriteTimeout  = 30 * time.Second
	streamMinClientRate = 8 << 10 // bytes per second
)

func getScannerBufferSize() int {
	if constant.StreamScannerMaxBufferMB > 0 {
		return constant.StreamScannerMaxBufferMB << 20
	}
	return DefaultMaxScannerBufferSize
}

// NewStreamScanner shares relay scanner configuration. Callers buffering bounded
// task state may additionally cap a line without increasing the configured limit.
func NewStreamScanner(reader io.Reader, maxBytes ...int) *bufio.Scanner {
	limit := getScannerBufferSize()
	if len(maxBytes) > 0 && maxBytes[0] > 0 {
		limit = min(limit, maxBytes[0])
	}
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, min(InitialScannerBufferSize, limit)), limit)
	return scanner
}

// StreamChunkVisibleText extracts only well-known user-visible text deltas.
// Unknown provider payloads stay unmeasured instead of treating metadata,
// tools, media, or reasoning traces as user output.
func StreamChunkVisibleText(data string) string {
	if !gjson.Valid(data) {
		return ""
	}

	var visible strings.Builder
	for _, choice := range gjson.Get(data, "choices").Array() {
		text := choice.Get("text")
		if text.Type == gjson.String && text.String() != "" {
			visible.WriteString(text.String())
		}
		content := choice.Get("delta.content")
		if content.Type == gjson.String && content.String() != "" {
			visible.WriteString(content.String())
		}
		if content.IsArray() {
			for _, part := range content.Array() {
				partType := strings.ToLower(strings.TrimSpace(part.Get("type").String()))
				if partType != "" && partType != "text" && partType != "output_text" && partType != "refusal" {
					continue
				}
				if text := part.Get("text"); text.Type == gjson.String && text.String() != "" {
					visible.WriteString(text.String())
				}
			}
		}
		refusal := choice.Get("delta.refusal")
		if refusal.Type == gjson.String && refusal.String() != "" {
			visible.WriteString(refusal.String())
		}
	}
	if visible.Len() > 0 {
		return visible.String()
	}

	eventType := gjson.Get(data, "type").String()
	if eventType == "response.output_text.delta" || eventType == "response.refusal.delta" {
		delta := gjson.Get(data, "delta")
		if delta.Type == gjson.String {
			return delta.String()
		}
		return ""
	}
	if eventType == "content_block_delta" && gjson.Get(data, "delta.type").String() == "text_delta" {
		text := gjson.Get(data, "delta.text")
		if text.Type == gjson.String {
			return text.String()
		}
		return ""
	}

	for _, candidate := range gjson.Get(data, "candidates").Array() {
		for _, part := range candidate.Get("content.parts").Array() {
			if part.Get("thought").Bool() {
				continue
			}
			text := part.Get("text")
			if text.Type == gjson.String && text.String() != "" {
				visible.WriteString(text.String())
			}
		}
	}

	return visible.String()
}

func StreamChunkHasVisibleText(data string) bool {
	return StreamChunkVisibleText(data) != ""
}

type attemptVisibleContentRecorder interface {
	RecordAttemptVisibleText(string)
}

type AttemptBackpressureMarker interface {
	MarkDynamicRoutingAttemptBackpressure()
}

func recordAttemptVisibleStreamChunk(recorder attemptVisibleContentRecorder, data string) {
	if text := StreamChunkVisibleText(data); text != "" {
		recorder.RecordAttemptVisibleText(text)
	}
}

// EnqueueStreamDataWithBackpressure preserves the bounded stream queue while
// marking timing as unreliable before waiting for a slow downstream consumer.
func EnqueueStreamItemWithBackpressure[T any](ctx context.Context, dataChan chan<- T, data T, marker AttemptBackpressureMarker) bool {
	select {
	case <-ctx.Done():
		return false
	default:
	}

	select {
	case dataChan <- data:
		return true
	default:
		marker.MarkDynamicRoutingAttemptBackpressure()
	}

	select {
	case dataChan <- data:
		return true
	case <-ctx.Done():
		return false
	}
}

func EnqueueStreamDataWithBackpressure(ctx context.Context, dataChan chan<- string, data string, marker AttemptBackpressureMarker) bool {
	return EnqueueStreamItemWithBackpressure(ctx, dataChan, data, marker)
}

// CloseUpstreamOnContext actively interrupts a provider read when the client
// context ends. completed must close when the producer exits, which also
// stops this watcher without touching a normally completed upstream.
func CloseUpstreamOnContext(ctx context.Context, upstream io.Closer, completed <-chan struct{}) <-chan struct{} {
	done := make(chan struct{})
	go func() {
		defer close(done)
		select {
		case <-ctx.Done():
			_ = upstream.Close()
		case <-completed:
		}
	}()
	return done
}

func copyStreamResponseHeaders(c *gin.Context, resp *http.Response, info *relaycommon.RelayInfo) {
	if c == nil || c.Writer == nil || resp == nil {
		return
	}
	names := []string{"X-Reasoning-Included", "X-Codex-Turn-State"}
	if info != nil && info.ChannelMeta != nil {
		names = append(names, info.ChannelSetting.StreamResponseHeaders...)
	}
	// Connection can nominate additional hop-by-hop headers on this response.
	excluded := make(map[string]bool)
	for _, connection := range resp.Header.Values("Connection") {
		for name := range strings.SplitSeq(connection, ",") {
			excluded[http.CanonicalHeaderKey(strings.TrimSpace(name))] = true
		}
	}
	for _, name := range names {
		name = http.CanonicalHeaderKey(strings.TrimSpace(name))
		if excluded[name] || !dto.CanForwardStreamResponseHeader(name) {
			continue
		}
		excluded[name] = true
		values := resp.Header.Values(name)
		if !service.ShouldCopyUpstreamHeader(c, name, values) {
			continue
		}
		for _, value := range values {
			if value != "" {
				c.Writer.Header().Add(name, value)
			}
		}
	}
}

// StreamWriteBudget gives the writes of one stream a deadline of
// streamWriteTimeout past the time a client reading at streamMinClientRate
// needs for everything written so far. A fixed deadline per write cut slow
// clients off in the middle of a multi-megabyte image event, and the timeout
// looked like a client disconnect. The budget carries over between writes
// because the kernel can still hold megabytes of earlier writes and wakes a
// blocked writer only after a large part of them drains. A client that stops
// reading is still cut off once the budget runs out. Callers serialize writes.
type StreamWriteBudget struct {
	drainBy time.Time
}

// Deadline returns the write deadline for n more bytes written at now.
func (b *StreamWriteBudget) Deadline(now time.Time, n int) time.Time {
	if b.drainBy.Before(now) {
		b.drainBy = now
	}
	b.drainBy = b.drainBy.Add(time.Duration(n) * time.Second / streamMinClientRate)
	return b.drainBy.Add(streamWriteTimeout)
}

// streamResponseWriter sets the connection write deadline from its budget
// before every write. Writers that don't support deadlines (e.g. httptest
// recorders) are silently ignored.
type streamResponseWriter struct {
	gin.ResponseWriter
	budget StreamWriteBudget
}

func (w *streamResponseWriter) Write(p []byte) (int, error) {
	_ = http.NewResponseController(w.ResponseWriter).SetWriteDeadline(w.budget.Deadline(time.Now(), len(p)))
	return w.ResponseWriter.Write(p)
}

func (w *streamResponseWriter) WriteString(s string) (int, error) {
	_ = http.NewResponseController(w.ResponseWriter).SetWriteDeadline(w.budget.Deadline(time.Now(), len(s)))
	return w.ResponseWriter.WriteString(s)
}

// Unwrap lets http.ResponseController reach the connection.
func (w *streamResponseWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

// ExtendWriteDeadline pushes the connection write deadline forward before each
// stream write. Best-effort: writers that don't support deadlines (e.g.
// httptest recorders) are silently ignored.
func ExtendWriteDeadline(c *gin.Context) {
	if c == nil || c.Writer == nil {
		return
	}
	// SSE writes already carry a cumulative, size-aware budget.
	if _, ok := c.Writer.(*streamResponseWriter); ok {
		return
	}
	_ = http.NewResponseController(c.Writer).SetWriteDeadline(time.Now().Add(streamWriteTimeout))
}

// StreamWriteMutex serializes keepalives and gateway-owned events across the
// pending-headers and response-body phases. Initialize it before spawning writers.
func StreamWriteMutex(c *gin.Context) *sync.Mutex {
	if value, exists := c.Get("stream_write_mutex"); exists {
		if mutex, ok := value.(*sync.Mutex); ok {
			return mutex
		}
	}
	mutex := &sync.Mutex{}
	c.Set("stream_write_mutex", mutex)
	return mutex
}

// StartChatEarlyChunkSender can run while the upstream HTTP request is still
// awaiting headers. Stop and join it before handing writes to the next phase.
func StartChatEarlyChunkSender(c *gin.Context, info *relaycommon.RelayInfo, onError func(error)) func() error {
	attempt := service.ChatEarlyChunk(c)
	if !attempt.ShouldPredict() {
		return func() error { return nil }
	}
	ctx, cancel := context.WithCancel(c.Request.Context())
	writeMutex := StreamWriteMutex(c)
	done := make(chan struct{})
	var senderErr error
	gopool.Go(func() {
		defer close(done)
		defer func() {
			if recovered := recover(); recovered != nil {
				senderErr = fmt.Errorf("early chunk panic: %v", recovered)
			}
			if senderErr != nil && onError != nil {
				onError(senderErr)
			}
		}()
		attempt.Load(c, info.UpstreamModelName, time.Now())
		timer := time.NewTimer(attempt.NextCheck(time.Now()))
		defer timer.Stop()
		for {
			select {
			case <-timer.C:
				finished, err := func() (bool, error) {
					writeMutex.Lock()
					defer writeMutex.Unlock()
					if ctx.Err() != nil {
						return true, nil
					}
					return attempt.Try(time.Now(), func() error {
						modelName, created := attempt.Metadata()
						payload, err := common.Marshal(GenerateStartEmptyResponse(info.ResponseId, created, modelName, nil))
						if err != nil {
							return err
						}
						payload, err = sjson.DeleteBytes(payload, "usage")
						if err != nil {
							return err
						}
						SetEventStreamHeaders(c)
						ExtendWriteDeadline(c)
						// This gateway event must not become upstream usage, an ID,
						// or a first-content performance observation.
						if err := writeSSESegment(c, "data: "+string(payload)); err != nil {
							return err
						}
						return FlushWriter(c)
					})
				}()
				if err != nil {
					senderErr = err
					return
				}
				if finished {
					return
				}
				timer.Reset(attempt.NextCheck(time.Now()))
			case <-ctx.Done():
				return
			}
		}
	})
	return func() error {
		cancel()
		<-done
		return senderErr
	}
}

func StreamScannerHandler(c *gin.Context, resp *http.Response, info *relaycommon.RelayInfo, dataHandler func(data string, sr *StreamResult)) {
	StreamScannerHandlerWithVisibleText(c, resp, info, StreamChunkVisibleText, dataHandler)
}

// StreamScannerHandlerWithVisibleText lets provider-specific SSE dialects
// identify their public text while retaining the shared bounded ingress,
// cancellation, and stream lifecycle handling.
func StreamScannerHandlerWithVisibleText(c *gin.Context, resp *http.Response, info *relaycommon.RelayInfo, visibleText func(string) string, dataHandler func(data string, sr *StreamResult)) {

	if resp == nil || dataHandler == nil {
		return
	}

	// Finish the request keepalive before changing headers. The scanner owns
	// subsequent ping and data writes through its shared write mutex.
	if writer, ok := c.Writer.(*streamKeepAliveWriter); ok {
		if writer.mutex.TryLock() {
			writer.mutex.Unlock()
		} else {
			info.MarkDynamicRoutingAttemptBackpressure()
		}
		writer.stop()
	}

	// 无条件新建 StreamStatus
	info.StreamStatus = relaycommon.NewStreamStatus()

	ctx, cancel := context.WithCancel(context.Background())

	idleWatchdog := NewConfiguredStreamIdleWatchdog()

	var (
		stopChan    = make(chan bool, 3) // 增加缓冲区避免阻塞
		scanner     = NewStreamScanner(resp.Body)
		pingTicker  *time.Ticker
		writeMutex  = StreamWriteMutex(c)
		wg          sync.WaitGroup // 用于等待所有 goroutine 退出
		cleanupOnce sync.Once
		stopOnce    sync.Once
		scannerEnd  = relaycommon.StreamEndReasonEOF
		scannerErr  error
	)

	stop := func() {
		stopOnce.Do(func() {
			close(stopChan)
		})
	}

	generalSettings := operation_setting.GetGeneralSetting()
	pingEnabled := generalSettings.PingIntervalEnabled && !info.DisablePing
	pingInterval := time.Duration(generalSettings.PingIntervalSeconds) * time.Second
	if pingInterval <= 0 {
		pingInterval = DefaultPingInterval
	}

	if pingEnabled {
		pingTicker = time.NewTicker(pingInterval)
	}

	logger.LogDebug(c, "relay timeout seconds: %d", common.RelayTimeout)
	logger.LogDebug(c, "relay max idle conns: %d", common.RelayMaxIdleConns)
	logger.LogDebug(c, "relay max idle conns per host: %d", common.RelayMaxIdleConnsPerHost)
	logger.LogDebug(c, "streaming timeout seconds: %d", constant.StreamingTimeout)
	logger.LogDebug(c, "ping interval seconds: %d", int64(pingInterval.Seconds()))

	cleanup := func() {
		cleanupOnce.Do(func() {
			cancel()
			stop()
			if resp.Body != nil {
				_ = resp.Body.Close()
			}

			idleWatchdog.Stop()
			if pingTicker != nil {
				pingTicker.Stop()
			}

			wg.Wait()
		})
	}
	// Ensure gin.Context is not returned to Gin's pool while any stream goroutine can still use it.
	defer cleanup()

	scanner.Split(bufio.ScanLines)
	copyStreamResponseHeaders(c, resp, info)
	SetEventStreamHeaders(c)
	ctx = context.WithValue(ctx, "stop_chan", stopChan)
	earlyChunk := service.ChatEarlyChunk(c)
	if resp.StatusCode >= 200 && resp.StatusCode < 300 && earlyChunk != nil {
		stopEarlyChunk := StartChatEarlyChunkSender(c, info, func(err error) {
			if IsDownstreamWriteError(err) {
				info.StreamStatus.SetClientGone(err)
			} else {
				info.StreamStatus.SetEndReason(relaycommon.StreamEndReasonScannerErr, err)
			}
			stop()
		})
		defer stopEarlyChunk()
	}

	// Handle ping data sending with improved error handling
	if pingEnabled && pingTicker != nil {
		wg.Add(1)
		gopool.Go(func() {
			defer func() {
				if r := recover(); r != nil {
					logger.LogError(c, common.LogText("ping goroutine panic: %v", r))
					info.StreamStatus.SetEndReason(relaycommon.StreamEndReasonPanic, fmt.Errorf("ping panic: %v", r))
					stop()
				}
				logger.LogDebug(c, "ping goroutine exited")
				wg.Done()
			}()

			// 添加超时保护，防止 goroutine 无限运行
			maxPingDuration := 30 * time.Minute // 最大 ping 持续时间
			pingTimeout := time.NewTimer(maxPingDuration)
			defer pingTimeout.Stop()

			for {
				select {
				case <-pingTicker.C:
					var err error
					func() {
						writeMutex.Lock()
						defer writeMutex.Unlock()
						err = PingData(c)
					}()
					if err != nil {
						logger.LogError(c, common.LogText("ping data error: %s", err.Error()))
						info.StreamStatus.SetEndReason(relaycommon.StreamEndReasonPingFail, err)
						return
					}
					logger.LogDebug(c, "ping data sent")
				case <-ctx.Done():
					return
				case <-stopChan:
					return
				case <-c.Request.Context().Done():
					// 监听客户端断开连接
					return
				case <-pingTimeout.C:
					logger.LogError(c, common.LogText("ping goroutine max duration reached"))
					return
				}
			}
		})
	}

	dataChan := make(chan string, 10)
	sr := newStreamResult(info.StreamStatus)

	wg.Add(1)
	gopool.Go(func() {
		defer func() {
			if r := recover(); r != nil {
				logger.LogError(c, common.LogText("data handler goroutine panic: %v", r))
				info.StreamStatus.SetEndReason(relaycommon.StreamEndReasonPanic, fmt.Errorf("handler panic: %v", r))
			}
			stop()
			wg.Done()
		}()
		for data := range dataChan {
			sr.reset()
			func() {
				writeMutex.Lock()
				defer writeMutex.Unlock()
				dataHandler(data, sr)
			}()
			if sr.IsStopped() {
				return
			}
		}
		// Apply the transport terminal only after every queued upstream event
		// has been handled. Otherwise a fast scanner can publish EOF/[DONE]
		// before a buffered event reports a protocol or decode failure.
		info.StreamStatus.SetEndReason(scannerEnd, scannerErr)
	})

	// Scanner goroutine with improved error handling
	wg.Add(1)
	common.RelayCtxGo(ctx, func() {
		defer func() {
			if r := recover(); r != nil {
				logger.LogError(c, common.LogText("scanner goroutine panic: %v", r))
				info.StreamStatus.SetEndReason(relaycommon.StreamEndReasonPanic, fmt.Errorf("scanner panic: %v", r))
			}
			close(dataChan)
			stop()
			logger.LogDebug(c, "scanner goroutine exited")
			wg.Done()
		}()

		firstResponseRecorded := false
		for scanner.Scan() {
			// 检查是否需要停止
			select {
			case <-stopChan:
				return
			case <-ctx.Done():
				return
			default:
			}

			idleWatchdog.Reset()
			data := scanner.Text()
			logger.LogDebug(c, "stream scanner data: %s", data)

			if len(data) < 6 {
				continue
			}
			if data[:5] != "data:" && data[:6] != "[DONE]" {
				continue
			}
			data = data[5:]
			data = strings.TrimSpace(data)
			if data == "" {
				continue
			}
			if !strings.HasPrefix(data, "[DONE]") {
				earlyChunk.UpstreamArrived()
				if IsNullJSONStreamEvent(data) {
					scannerEnd = relaycommon.StreamEndReasonScannerErr
					scannerErr = ErrNullJSONStreamEvent
					return
				}
				if !firstResponseRecorded {
					info.SetFirstResponseTime()
					firstResponseRecorded = true
				}
				if visibleText != nil {
					if text := visibleText(data); text != "" {
						info.RecordAttemptVisibleText(text)
					}
				}
				info.ReceivedResponseCount++

				if !EnqueueStreamDataWithBackpressure(ctx, dataChan, data, info) {
					return
				}
			} else {
				scannerEnd = relaycommon.StreamEndReasonDone
				logger.LogDebug(c, "received [DONE], stopping scanner")
				return
			}
		}

		// Closing the upstream body is part of stopping the scanner. Its EOF or
		// read error must not replace the actual stop reason or add a false error.
		if ctx.Err() != nil {
			return
		}
		if err := scanner.Err(); err != nil {
			if err != io.EOF {
				logger.LogError(c, common.LogText("scanner error: %s", err.Error()))
				scannerEnd = relaycommon.StreamEndReasonScannerErr
				scannerErr = err
				info.StreamStatus.SetEndReason(scannerEnd, scannerErr)
			}
		}
	})

	// 主循环等待完成或超时
	select {
	case <-idleWatchdog.C():
		info.StreamStatus.SetEndReason(relaycommon.StreamEndReasonTimeout, nil)
	case <-stopChan:
		// EndReason already set by the goroutine that triggered stopChan
	case <-c.Request.Context().Done():
		// 客户端断开：立即 cleanup 关闭上游 resp.Body，解除 scanner 阻塞并让上游停止生成，
		// 避免为已放弃的请求继续消费上游 token。
		info.StreamStatus.SetEndReason(relaycommon.StreamEndReasonClientGone, c.Request.Context().Err())
	}

	cleanup()
	if requestErr := c.Request.Context().Err(); requestErr != nil {
		// Cancellation during cleanup cannot undo a processed terminal. An
		// explicit failed write already overrides done through SetClientGone.
		if reason, _ := info.StreamStatus.End(); reason != relaycommon.StreamEndReasonDone {
			info.StreamStatus.SetClientGone(requestErr)
		}
	}
	// All stream goroutines have joined. Done from a successfully delivered
	// protocol completion can now correct a cancellation that won while its
	// callback was still running. Bare EOF and failed writes never qualify.
	if sr.done {
		info.StreamStatus.ConfirmDeliveredCompletion()
	}
	if info.StreamStatus.IsNormalEnd() && !info.StreamStatus.HasErrors() {
		logger.LogInfo(c, common.LogText("stream ended: %s", info.StreamStatus.Summary()))
	} else {
		logger.LogError(c, common.LogText("stream ended: %s, received=%d", info.StreamStatus.Summary(), info.ReceivedResponseCount))
	}
}
