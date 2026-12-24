package middleware

import (
	"bytes"
	"io"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"golang.org/x/net/http/httpguts"
)

type responseOverrideWriter struct {
	gin.ResponseWriter
	ctx             *gin.Context
	rules           *relaycommon.ResponseOverride
	overrideBody    bool
	originalHeaders map[string]string
	warned          bool
}

// Build a fresh response policy for each selected channel. Header references
// and body operations still see the same original response, even across layers.
func effectiveResponseSettings(c *gin.Context, setting dto.ChannelSettings, defaults, user *model.ModelRequestPolicy) dto.ChannelSettings {
	if defaults == nil {
		defaults = &model.ModelRequestPolicy{}
	}
	if user == nil {
		user = &model.ModelRequestPolicy{}
	}
	if len(defaults.ResponseHeaderOverride)+len(user.ResponseHeaderOverride)+len(defaults.ResponseBodyOverride)+len(user.ResponseBodyOverride) == 0 {
		return setting
	}
	if _, err := relaycommon.CompileResponseOverride(setting); err != nil {
		logger.LogWarn(c, "ignoring invalid channel response override")
		setting.ResponseHeaderOverride, setting.ResponseBodyOverride = nil, nil
	}
	setting.ResponseBodyOverride = model.MergeOverrideLayers(defaults.ResponseBodyOverride, setting.ResponseBodyOverride, user.ResponseBodyOverride)
	// Reserve the bounded header budget for the most specific rules first.
	headers := make(map[string]any)
	for _, layer := range []map[string]any{user.ResponseHeaderOverride, setting.ResponseHeaderOverride, defaults.ResponseHeaderOverride} {
		for _, name := range slices.Sorted(maps.Keys(layer)) {
			key := http.CanonicalHeaderKey(name)
			if _, exists := headers[key]; exists {
				continue
			}
			if len(headers) == dto.MaxStreamResponseHeaders {
				logger.LogWarn(c, "merged response override reached the header limit")
				setting.ResponseHeaderOverride = headers
				return setting
			}
			headers[key] = layer[name]
		}
	}
	setting.ResponseHeaderOverride = headers
	return setting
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

func (w *responseOverrideWriter) applyHeaders(body []byte) {
	if w.Written() || w.Status() < 200 || w.Status() >= 300 {
		return
	}
	headers := w.Header()
	if len(w.rules.BodyHeaderNames) > 0 {
		w.originalHeaders = make(map[string]string, len(w.rules.BodyHeaderNames))
		for _, name := range w.rules.BodyHeaderNames {
			values := headers.Values(name)
			if len(values) > 0 && !operation_setting.ShouldBlockUpstreamResponseHeader(name) {
				w.originalHeaders[name] = values[0]
			}
		}
	}
	for name, value := range w.rules.Headers {
		if value == nil || operation_setting.ShouldBlockUpstreamResponseHeader(name) {
			headers.Del(name)
		} else {
			headers.Set(name, *value)
		}
	}
	if len(body) == 0 {
		return
	}
	for name, path := range w.rules.HeadersFromBody {
		if operation_setting.ShouldBlockUpstreamResponseHeader(name) {
			headers.Del(name)
			continue
		}
		result := gjson.GetBytes(body, path)
		switch result.Type {
		case gjson.String, gjson.Number, gjson.True, gjson.False:
			value := result.Raw
			if result.Type == gjson.String {
				value = result.Str
			}
			if httpguts.ValidHeaderFieldValue(value) {
				headers.Set(name, value)
			}
		}
	}
}

func (w *responseOverrideWriter) WriteHeaderNow() {
	w.applyHeaders(nil)
	w.ResponseWriter.WriteHeaderNow()
}

func (w *responseOverrideWriter) Flush() {
	w.applyHeaders(nil)
	w.ResponseWriter.Flush()
}

func (w *responseOverrideWriter) WriteString(s string) (int, error) {
	return w.Write([]byte(s))
}

func (w *responseOverrideWriter) Write(data []byte) (int, error) {
	canReadBody := w.overrideBody || (len(w.rules.HeadersFromBody) > 0 && !w.Written())
	if !canReadBody || w.Status() < 200 || w.Status() >= 300 || w.Header().Get("Content-Encoding") != "" {
		w.applyHeaders(nil)
		return w.ResponseWriter.Write(data)
	}

	payload, stream := responseOverridePayload(data, w.Header().Get("Content-Type"))
	var headerSource []byte
	if !stream && !common.GetContextKeyBool(w.ctx, constant.ContextKeyIsStream) {
		headerSource = payload
	}
	w.applyHeaders(headerSource)
	if !w.overrideBody || len(payload) == 0 {
		return w.ResponseWriter.Write(data)
	}
	updated, err := w.rules.ApplyBody(payload, w.originalHeaders)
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

func responseOverridePayload(data []byte, contentType string) ([]byte, bool) {
	// The relay emits one complete JSON document or SSE segment per write.
	// Never accumulate a stream, modify framing, or inspect binary media.
	media, _, _ := strings.Cut(contentType, ";")
	media = strings.ToLower(strings.TrimSpace(media))
	payload := bytes.TrimSpace(data)
	stream := media == "text/event-stream"
	switch {
	case stream:
		line, ok := bytes.CutPrefix(data, []byte("data:"))
		if !ok {
			return nil, true
		}
		payload = bytes.TrimSpace(line)
	case media == "", media == "application/json", strings.HasSuffix(media, "+json"):
	default:
		return nil, false
	}
	if len(payload) == 0 || (payload[0] != '{' && payload[0] != '[') || !gjson.ValidBytes(payload) {
		return nil, stream
	}
	return payload, stream
}
