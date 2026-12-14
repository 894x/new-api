package middleware

import (
	"bytes"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/logger"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

type responseOverrideWriter struct {
	gin.ResponseWriter
	ctx          *gin.Context
	rules        *relaycommon.ResponseOverride
	overrideBody bool
	warned       bool
}

func bindResponseOverride(c *gin.Context, setting dto.ChannelSettings) {
	// Retries replace the previous channel's rules, even on an unconfigured channel.
	if previous, ok := c.Writer.(*responseOverrideWriter); ok {
		c.Writer = previous.ResponseWriter
	}
	rules, err := relaycommon.CompileResponseOverride(setting)
	if err != nil {
		logger.LogWarn(c, "ignoring invalid channel response override")
		return
	}
	if rules != nil {
		c.Writer = &responseOverrideWriter{ResponseWriter: c.Writer, ctx: c, rules: rules, overrideBody: len(setting.ResponseBodyOverride) > 0}
	}
}

func (w *responseOverrideWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *responseOverrideWriter) applyHeaders() {
	if w.Written() || w.Status() < 200 || w.Status() >= 300 {
		return
	}
	for name, value := range w.rules.Headers {
		if value == nil || operation_setting.ShouldBlockUpstreamResponseHeader(name) {
			w.Header().Del(name)
		} else {
			w.Header().Set(name, *value)
		}
	}
}

func (w *responseOverrideWriter) WriteHeaderNow() {
	w.applyHeaders()
	w.ResponseWriter.WriteHeaderNow()
}

func (w *responseOverrideWriter) Flush() {
	w.applyHeaders()
	w.ResponseWriter.Flush()
}

func (w *responseOverrideWriter) WriteString(s string) (int, error) {
	return w.Write([]byte(s))
}

func (w *responseOverrideWriter) Write(data []byte) (int, error) {
	w.applyHeaders()
	if !w.overrideBody || w.Status() < 200 || w.Status() >= 300 || w.Header().Get("Content-Encoding") != "" {
		return w.ResponseWriter.Write(data)
	}

	// The relay emits one complete JSON document or SSE segment per write.
	// Never accumulate a stream, modify framing, or inspect binary media.
	media, _, _ := strings.Cut(w.Header().Get("Content-Type"), ";")
	media = strings.ToLower(strings.TrimSpace(media))
	payload := bytes.TrimSpace(data)
	stream := media == "text/event-stream"
	switch {
	case stream:
		line, ok := bytes.CutPrefix(data, []byte("data:"))
		if !ok {
			return w.ResponseWriter.Write(data)
		}
		payload = bytes.TrimSpace(line)
	case media == "", media == "application/json", strings.HasSuffix(media, "+json"):
	default:
		return w.ResponseWriter.Write(data)
	}
	if len(payload) == 0 || (payload[0] != '{' && payload[0] != '[') || !gjson.ValidBytes(payload) {
		return w.ResponseWriter.Write(data)
	}
	updated, err := w.rules.ApplyBody(payload)
	if err != nil || !gjson.ValidBytes(updated) {
		if !w.warned {
			logger.LogWarn(w.ctx, "response override did not match the payload shape, keeping original output")
			w.warned = true
		}
		return w.ResponseWriter.Write(data)
	}
	if bytes.Equal(payload, updated) {
		return w.ResponseWriter.Write(data)
	}
	if stream {
		start := bytes.Index(data, payload)
		framed := make([]byte, 0, len(data)-len(payload)+len(updated))
		framed = append(framed, data[:start]...)
		framed = append(framed, updated...)
		updated = append(framed, data[start+len(payload):]...)
	}
	if !w.Written() {
		for _, name := range []string{"ETag", "Content-MD5", "Digest", "Content-Digest", "Repr-Digest"} {
			w.Header().Del(name)
		}
		if w.Header().Get("Content-Length") != "" {
			w.Header().Set("Content-Length", strconv.Itoa(len(updated)))
		}
	}
	// io.Copy expects the number of input bytes consumed, even after a rewrite.
	n, err := w.ResponseWriter.Write(updated)
	if err != nil {
		return 0, err
	}
	if n != len(updated) {
		return 0, io.ErrShortWrite
	}
	return len(data), nil
}
