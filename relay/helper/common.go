package helper

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

type DownstreamWriteError struct {
	Err error
}

func (e *DownstreamWriteError) Error() string { return e.Err.Error() }
func (e *DownstreamWriteError) Unwrap() error { return e.Err }

func IsDownstreamWriteError(err error) bool {
	var writeErr *DownstreamWriteError
	return errors.As(err, &writeErr)
}

func downstreamWriteError(err error) error {
	if err == nil || IsDownstreamWriteError(err) {
		return err
	}
	return &DownstreamWriteError{Err: err}
}

func writeSSESegment(c *gin.Context, data string) error {
	if c == nil || c.Writer == nil {
		return downstreamWriteError(errors.New("context or writer is nil"))
	}
	if payload, ok := strings.CutPrefix(data, "data: "); ok {
		normalized, err := common.RewriteResponseModel(c, common.StringToByteSlice(payload))
		if err != nil {
			return fmt.Errorf("error normalizing response model: %w", err)
		}
		normalized, err = common.RewriteResponseCacheWrite(c, normalized)
		if err != nil {
			return fmt.Errorf("error applying cache-write policy: %w", err)
		}
		data = "data: " + string(normalized)
	}
	common.CustomEvent{}.WriteContentType(c.Writer)
	encoded := strings.ReplaceAll(data, "\r", "\\r")
	if strings.HasPrefix(data, "data") {
		encoded += "\n\n"
	}
	if _, err := c.Writer.Write([]byte(encoded)); err != nil {
		return downstreamWriteError(fmt.Errorf("write stream data failed: %w", err))
	}
	return nil
}

// streamKeepAliveWriter 在业务写入前保活，写入开始时等待心跳退出。
type streamKeepAliveWriter struct {
	gin.ResponseWriter
	mutex       sync.Mutex
	cancel      context.CancelFunc
	done        chan struct{}
	pingContext *gin.Context
	pingBytes   int
}

func (writer *streamKeepAliveWriter) stop() {
	writer.cancel()
	<-writer.done
}

// OnlyKeepAlive distinguishes harmless SSE comments from a real response.
func (writer *streamKeepAliveWriter) OnlyKeepAlive() bool {
	writer.mutex.Lock()
	defer writer.mutex.Unlock()
	return writer.pingBytes > 0 && writer.ResponseWriter.Size() == writer.pingBytes
}

// StreamKeepAliveActive lets the transport reuse the request-level pinger.
func StreamKeepAliveActive(c *gin.Context) bool {
	_, ok := c.Writer.(*streamKeepAliveWriter)
	return ok
}

func (writer *streamKeepAliveWriter) Unwrap() http.ResponseWriter {
	return writer.ResponseWriter
}

func (writer *streamKeepAliveWriter) Write(data []byte) (int, error) {
	writer.stop()
	return writer.ResponseWriter.Write(data)
}

func (writer *streamKeepAliveWriter) WriteString(data string) (int, error) {
	writer.stop()
	return writer.ResponseWriter.WriteString(data)
}

func (writer *streamKeepAliveWriter) WriteHeader(status int) {
	writer.stop()
	writer.ResponseWriter.WriteHeader(status)
}

func (writer *streamKeepAliveWriter) WriteHeaderNow() {
	writer.stop()
	writer.ResponseWriter.WriteHeaderNow()
}

func (writer *streamKeepAliveWriter) Flush() {
	writer.stop()
	writer.ResponseWriter.Flush()
}

func (writer *streamKeepAliveWriter) Status() int {
	writer.mutex.Lock()
	defer writer.mutex.Unlock()
	return writer.ResponseWriter.Status()
}

func (writer *streamKeepAliveWriter) Size() int {
	writer.mutex.Lock()
	defer writer.mutex.Unlock()
	return writer.ResponseWriter.Size()
}

func (writer *streamKeepAliveWriter) Written() bool {
	writer.mutex.Lock()
	defer writer.mutex.Unlock()
	return writer.ResponseWriter.Written()
}

func (writer *streamKeepAliveWriter) ping() error {
	writer.mutex.Lock()
	defer writer.mutex.Unlock()
	ExtendWriteDeadline(writer.pingContext)
	if err := PingData(writer.pingContext); err != nil {
		return err
	}
	writer.pingBytes += len(": PING\n\n")
	return nil
}

// StartStreamKeepAlive 按 interval 发送心跳，覆盖请求准备和重试；业务写入开始后交给流处理器。
// 内层请求复用外层的保活，内层清理不会提前结束它。
func StartStreamKeepAlive(c *gin.Context, interval time.Duration) func() {
	if previous, ok := c.Writer.(*streamKeepAliveWriter); ok {
		select {
		case <-previous.done:
			c.Writer = previous.ResponseWriter
		default:
			return func() {}
		}
	}
	if requestContextDone(c) {
		return func() {}
	}
	if interval <= 0 {
		interval = DefaultPingInterval
	}
	SetEventStreamHeaders(c)
	ctx, cancel := context.WithTimeout(c.Request.Context(), 120*time.Minute)
	pingContext := c.Copy()
	// 心跳使用原 writer，业务写入才会触发交接。
	pingContext.Writer = c.Writer
	writer := &streamKeepAliveWriter{ResponseWriter: c.Writer, cancel: cancel, done: make(chan struct{}), pingContext: pingContext}
	c.Writer = writer
	go writer.keepAlive(ctx, interval)
	return writer.stop
}

func (writer *streamKeepAliveWriter) keepAlive(ctx context.Context, interval time.Duration) {
	defer close(writer.done)
	defer writer.cancel()
	defer func() {
		if recovered := recover(); recovered != nil {
			logger.LogDebug(writer.pingContext, "SSE ping goroutine panic recovered: %v", recovered)
		}
	}()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if ctx.Err() != nil || writer.ping() != nil {
				return
			}
		}
	}
}

func FlushWriter(c *gin.Context) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = downstreamWriteError(fmt.Errorf("flush panic recovered: %v", r))
		}
	}()

	if c == nil || c.Writer == nil {
		return nil
	}

	if requestContextDone(c) {
		return downstreamWriteError(fmt.Errorf("request context done: %w", c.Request.Context().Err()))
	}

	flusher, ok := c.Writer.(http.Flusher)
	if !ok {
		return downstreamWriteError(errors.New("streaming error: flusher not found"))
	}

	flusher.Flush()
	// Gin's http.Flusher wrapper discards the underlying FlushError result.
	// Flush wrappers first so their buffers are preserved, then surface any
	// stored write error from an error-aware writer underneath them.
	var writer http.ResponseWriter = c.Writer
	for {
		if flusher, ok := writer.(interface{ FlushError() error }); ok {
			return downstreamWriteError(flusher.FlushError())
		}
		unwrapper, ok := writer.(interface{ Unwrap() http.ResponseWriter })
		if !ok {
			break
		}
		writer = unwrapper.Unwrap()
	}
	return nil
}

func requestContextDone(c *gin.Context) bool {
	return c != nil && c.Request != nil && c.Request.Context().Err() != nil
}

func SetEventStreamHeaders(c *gin.Context) {
	// 检查是否已经设置过头部
	if _, exists := c.Get("event_stream_headers_set"); exists {
		return
	}

	// 设置标志，表示头部已经设置过
	c.Set("event_stream_headers_set", true)

	c.Writer.Header().Set("Content-Type", "text/event-stream")
	c.Writer.Header().Set("Cache-Control", "no-cache")
	c.Writer.Header().Set("Connection", "keep-alive")
	c.Writer.Header().Set("Transfer-Encoding", "chunked")
	c.Writer.Header().Set("X-Accel-Buffering", "no")
	c.Writer = &streamResponseWriter{ResponseWriter: c.Writer}
}

func ClaudeData(c *gin.Context, resp dto.ClaudeResponse) error {
	if requestContextDone(c) {
		return downstreamWriteError(fmt.Errorf("request context done: %w", c.Request.Context().Err()))
	}

	jsonData, err := common.Marshal(resp)
	if err != nil {
		return fmt.Errorf("error marshalling stream response: %w", err)
	}
	jsonData, err = SanitizeResponseBody(jsonData, types.RelayFormatClaude, c)
	if err != nil {
		return fmt.Errorf("error sanitizing stream response: %w", err)
	}
	return writeMessagesStreamEvent(c, resp.Type, jsonData)
}

func ClaudeChunkData(c *gin.Context, resp dto.ClaudeResponse, data string) error {
	if requestContextDone(c) {
		return downstreamWriteError(fmt.Errorf("request context done: %w", c.Request.Context().Err()))
	}

	jsonData, err := SanitizeResponseBody(common.StringToByteSlice(data), types.RelayFormatClaude, c)
	if err != nil {
		return fmt.Errorf("error sanitizing stream response: %w", err)
	}
	return writeMessagesStreamEvent(c, resp.Type, jsonData)
}

func ResponseChunkData(c *gin.Context, resp dto.ResponsesStreamResponse, data string) error {
	if requestContextDone(c) {
		return downstreamWriteError(fmt.Errorf("request context done: %w", c.Request.Context().Err()))
	}

	jsonData, err := SanitizeResponseBody(common.StringToByteSlice(data), types.RelayFormatOpenAIResponses, c)
	if err != nil {
		return fmt.Errorf("error sanitizing stream response: %w", err)
	}
	if err := writeNamedStreamEvent(c, resp.Type, jsonData); err != nil {
		return err
	}
	return WriteResponsesStreamUsage(c, resp.Type, jsonData)
}

func writeNamedStreamEvent(c *gin.Context, eventType string, data []byte) error {
	if err := writeSSESegment(c, "event: "+eventType+"\n"); err != nil {
		return err
	}
	if err := writeSSESegment(c, "data: "+string(data)); err != nil {
		return err
	}
	return FlushWriter(c)
}

func StringData(c *gin.Context, str string) error {
	if c == nil || c.Writer == nil {
		return downstreamWriteError(errors.New("context or writer is nil"))
	}

	if requestContextDone(c) {
		return downstreamWriteError(fmt.Errorf("request context done: %w", c.Request.Context().Err()))
	}
	if str == "[DONE]" {
		if err := service.ChatEarlyChunkStreamError(c); err != nil {
			return err
		}
	}

	responseId := common.GetContextKeyString(c, constant.ContextKeyResponseId)
	common.CaptureUpstreamResponseID(c, common.StringToByteSlice(str), responseId)
	normalized, err := common.ReplaceTopLevelJSONID(common.StringToByteSlice(str), responseId)
	if err != nil {
		return fmt.Errorf("error normalizing response id: %w", err)
	}
	str = string(normalized)
	str, err = service.NormalizeChatEarlyChunkData(c, str)
	if err != nil {
		return err
	}

	frames := []string{str}
	if format := chatStreamUsageFor(c); format != nil {
		if format.includeUsage && format.mergeFinish && format.usageInFirstChoice {
			// Apply the usage policy before the formatter moves the merged copy into choices.
			data, err := common.RewriteResponseCacheWrite(c, common.StringToByteSlice(str))
			if err != nil {
				return fmt.Errorf("error applying cache-write policy: %w", err)
			}
			str = string(data)
		}
		frames, err = format.frames(str)
		if err != nil {
			return err
		}
	}
	for _, frame := range frames {
		if err := writeSSESegment(c, "data: "+frame); err != nil {
			return err
		}
		if err := FlushWriter(c); err != nil {
			return err
		}
		service.ObserveChatEarlyChunkData(c, frame, time.Now())
	}
	return nil
}

func PingData(c *gin.Context) error {
	if c == nil || c.Writer == nil {
		return downstreamWriteError(errors.New("context or writer is nil"))
	}

	if requestContextDone(c) {
		return downstreamWriteError(fmt.Errorf("request context done: %w", c.Request.Context().Err()))
	}

	if _, err := c.Writer.Write([]byte(": PING\n\n")); err != nil {
		return downstreamWriteError(fmt.Errorf("write ping data failed: %w", err))
	}
	return FlushWriter(c)
}

func ObjectData(c *gin.Context, object any) error {
	if object == nil {
		return errors.New("object is nil")
	}
	jsonData, err := common.Marshal(object)
	if err != nil {
		return fmt.Errorf("error marshalling object: %w", err)
	}
	var relayFormat types.RelayFormat
	switch object.(type) {
	case dto.OpenAITextResponse, *dto.OpenAITextResponse,
		dto.ChatCompletionsStreamResponse, *dto.ChatCompletionsStreamResponse,
		dto.ChatCompletionsStreamResponseSimple, *dto.ChatCompletionsStreamResponseSimple:
		relayFormat = types.RelayFormatOpenAI
	case dto.OpenAIResponsesResponse, *dto.OpenAIResponsesResponse:
		relayFormat = types.RelayFormatOpenAIResponses
	case dto.ClaudeResponse, *dto.ClaudeResponse:
		relayFormat = types.RelayFormatClaude
	default:
		return StringData(c, string(jsonData))
	}
	jsonData, err = SanitizeResponseBody(jsonData, relayFormat, c)
	if err != nil {
		return fmt.Errorf("error sanitizing object: %w", err)
	}
	return StringData(c, string(jsonData))
}

// WriteJSON applies the public response ID and requested model before delivery.
func WriteJSON(c *gin.Context, data []byte) (int, error) {
	responseId := common.GetContextKeyString(c, constant.ContextKeyResponseId)
	common.CaptureUpstreamResponseID(c, data, responseId)
	normalized, err := common.ReplaceTopLevelJSONID(data, responseId)
	if err != nil {
		return 0, fmt.Errorf("error normalizing response id: %w", err)
	}
	normalized, err = common.RewriteResponseModel(c, normalized)
	if err != nil {
		return 0, fmt.Errorf("error normalizing response model: %w", err)
	}
	normalized, err = common.RewriteResponseCacheWrite(c, normalized)
	if err != nil {
		return 0, fmt.Errorf("error applying cache-write policy: %w", err)
	}
	return c.Writer.Write(normalized)
}

func Done(c *gin.Context) error {
	return StringData(c, "[DONE]")
}

// WriteChatEarlyChunkError terminates a gateway-prestarted Chat stream once.
// It uses the normal public-error policy and cannot change committed HTTP 200.
func WriteChatEarlyChunkError(c *gin.Context, apiErr *types.NewAPIError) error {
	if apiErr == nil || !service.ClaimChatEarlyChunkError(c) {
		return nil
	}
	ExtendWriteDeadline(c)
	if err := ObjectData(c, gin.H{"error": service.OpenAIErrorForClient(c, apiErr)}); err != nil {
		return err
	}
	return Done(c)
}

func WssString(c *gin.Context, ws *websocket.Conn, str string) error {
	if ws == nil {
		logger.LogError(c, common.LogText("websocket connection is nil"))
		return errors.New("websocket connection is nil")
	}
	//common.LogInfo(c, fmt.Sprintf("sending message: %s", str))
	return ws.WriteMessage(1, []byte(str))
}

func WssObject(c *gin.Context, ws *websocket.Conn, object any) error {
	jsonData, err := common.Marshal(object)
	if err != nil {
		return fmt.Errorf("error marshalling object: %w", err)
	}
	if ws == nil {
		logger.LogError(c, common.LogText("websocket connection is nil"))
		return errors.New("websocket connection is nil")
	}
	//common.LogInfo(c, fmt.Sprintf("sending message: %s", jsonData))
	return ws.WriteMessage(1, jsonData)
}

func WssError(c *gin.Context, ws *websocket.Conn, openaiError types.OpenAIError) {
	if ws == nil {
		return
	}
	errorObj := &dto.RealtimeEvent{
		Type:    "error",
		EventId: GetLocalRealtimeID(c),
		Error:   &openaiError,
	}
	_ = WssObject(c, ws, errorObj)
}

func GetResponseID(c *gin.Context) string {
	if responseId := common.GetContextKeyString(c, constant.ContextKeyResponseId); responseId != "" {
		return responseId
	}
	return GetDefaultUpstreamUserID(c)
}

// GetDefaultUpstreamUserID returns the legacy per-request identity used when a
// provider requires a user value and the client omitted one.
func GetDefaultUpstreamUserID(c *gin.Context) string {
	logID := c.GetString(common.RequestIdKey)
	return fmt.Sprintf("chatcmpl-%s", logID)
}

func GetLocalRealtimeID(c *gin.Context) string {
	logID := c.GetString(common.RequestIdKey)
	return fmt.Sprintf("evt_%s", logID)
}

func GenerateStartEmptyResponse(id string, createAt int64, model string, systemFingerprint *string) *dto.ChatCompletionsStreamResponse {
	return &dto.ChatCompletionsStreamResponse{
		Id:                id,
		Object:            "chat.completion.chunk",
		Created:           createAt,
		Model:             model,
		SystemFingerprint: systemFingerprint,
		Choices: []dto.ChatCompletionsStreamResponseChoice{
			{
				Delta: dto.ChatCompletionsStreamResponseChoiceDelta{
					Role:    "assistant",
					Content: common.GetPointer(""),
				},
			},
		},
	}
}

func GenerateStopResponse(id string, createAt int64, model string, finishReason string) *dto.ChatCompletionsStreamResponse {
	return &dto.ChatCompletionsStreamResponse{
		Id:                id,
		Object:            "chat.completion.chunk",
		Created:           createAt,
		Model:             model,
		SystemFingerprint: nil,
		Choices: []dto.ChatCompletionsStreamResponseChoice{
			{
				FinishReason: &finishReason,
			},
		},
	}
}

func GenerateFinalUsageResponse(id string, createAt int64, model string, usage dto.Usage) *dto.ChatCompletionsStreamResponse {
	return &dto.ChatCompletionsStreamResponse{
		Id:                id,
		Object:            "chat.completion.chunk",
		Created:           createAt,
		Model:             model,
		SystemFingerprint: nil,
		Choices:           make([]dto.ChatCompletionsStreamResponseChoice, 0),
		Usage:             &usage,
	}
}
