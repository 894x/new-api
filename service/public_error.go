package service

import (
	"encoding/json"
	"regexp"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/setting/operation_setting"

	"github.com/gin-gonic/gin"
	"gopkg.in/yaml.v3"
)

const publicErrorMessage = "请求处理失败，请稍后重试。如果多次尝试仍然失败，请联系管理员。"

var upstreamRequestIDPattern = regexp.MustCompile(`(?i)\brequest\s+id\s*:\s*[A-Za-z0-9][A-Za-z0-9._:/-]*`)

func replaceUpstreamRequestID(message, requestID string) string {
	if requestID == "" {
		return message
	}
	return upstreamRequestIDPattern.ReplaceAllStringFunc(message, func(string) string {
		return "request id: " + requestID
	})
}

func messageWithLocalRequestID(message, requestID string) string {
	replaced := replaceUpstreamRequestID(message, requestID)
	if replaced != message {
		return replaced
	}
	return common.MessageWithRequestId(message, requestID)
}

func ShouldHideErrorDetails(c *gin.Context) bool {
	if !operation_setting.ShouldHideErrorDetails() {
		return false
	}
	return !isAdminErrorViewer(c)
}

func isAdminErrorViewer(c *gin.Context) bool {
	if c == nil {
		return false
	}
	if roleValue, exists := c.Get("role"); exists {
		if role, ok := roleValue.(int); ok {
			return role >= common.RoleAdminUser
		}
	}
	return model.IsAdmin(c.GetInt("id"))
}

func errorResponseReplacementForClient(c *gin.Context, statusCode int, message string) (string, bool) {
	if isAdminErrorViewer(c) {
		return "", false
	}
	return operation_setting.MatchErrorResponseReplacement(statusCode, message)
}

func PublicErrorMessage(requestId string) string {
	return common.MessageWithRequestId(publicErrorMessage, requestId)
}

func matchingObjectEnd(message string, start int) (int, bool) {
	depth := 0
	hasTopLevelColon := false
	var quote byte
	escaped := false
	for i := start; i < len(message); i++ {
		ch := message[i]
		if quote != 0 {
			if escaped {
				escaped = false
			} else if ch == '\\' {
				escaped = true
			} else if ch == quote {
				quote = 0
			}
			continue
		}
		switch ch {
		case '\'', '"':
			quote = ch
		case '{':
			depth++
		case ':':
			if depth == 1 {
				hasTopLevelColon = true
			}
		case '}':
			depth--
			if depth == 0 {
				return i, hasTopLevelColon
			}
		}
	}
	return -1, false
}

func hasMissingMappingValue(candidate []byte) bool {
	var quote byte
	escaped := false
	for i, ch := range candidate {
		if quote != 0 {
			if escaped {
				escaped = false
			} else if ch == '\\' {
				escaped = true
			} else if ch == quote {
				quote = 0
			}
			continue
		}
		if ch == '\'' || ch == '"' {
			quote = ch
			continue
		}
		if ch != ':' {
			continue
		}
		for j := i + 1; j < len(candidate); j++ {
			if candidate[j] == ' ' || candidate[j] == '\t' || candidate[j] == '\n' {
				continue
			}
			if candidate[j] == ',' || candidate[j] == '}' {
				return true
			}
			break
		}
	}
	return false
}

func normalizePythonNull(candidate []byte) []byte {
	result := make([]byte, 0, len(candidate))
	var quote byte
	escaped := false
	for i := 0; i < len(candidate); i++ {
		ch := candidate[i]
		if quote != 0 {
			result = append(result, ch)
			if escaped {
				escaped = false
			} else if ch == '\\' {
				escaped = true
			} else if ch == quote {
				quote = 0
			}
			continue
		}
		if ch == '\'' || ch == '"' {
			quote = ch
			result = append(result, ch)
			continue
		}
		if i+4 <= len(candidate) && string(candidate[i:i+4]) == "None" {
			previous := byte(0)
			for j := i - 1; j >= 0; j-- {
				if candidate[j] != ' ' && candidate[j] != '\t' && candidate[j] != '\n' {
					previous = candidate[j]
					break
				}
			}
			next := byte(0)
			for j := i + 4; j < len(candidate); j++ {
				if candidate[j] != ' ' && candidate[j] != '\t' && candidate[j] != '\n' {
					next = candidate[j]
					break
				}
			}
			if (previous == ':' || previous == '[' || previous == ',') &&
				(next == ',' || next == '}' || next == ']') {
				result = append(result, "null"...)
				i += 3
				continue
			}
		}
		result = append(result, ch)
	}
	return result
}

func embeddedMessageDictionary(message string) json.RawMessage {
	for start := strings.IndexByte(message, '{'); start >= 0; {
		end, hasTopLevelColon := matchingObjectEnd(message, start)
		if end < 0 {
			return nil
		}
		candidate := []byte(message[start : end+1])
		var value map[string]any
		if common.Unmarshal(candidate, &value) != nil {
			value = nil
			if hasTopLevelColon && !hasMissingMappingValue(candidate) {
				// Provider validation errors can include Python-style flow maps.
				// YAML parses this notation without evaluating expressions.
				_ = yaml.Unmarshal(normalizePythonNull(candidate), &value)
			}
		}
		if value != nil {
			encoded, err := common.Marshal(value)
			if err == nil {
				return encoded
			}
		}
		next := strings.IndexByte(message[end+1:], '{')
		if next < 0 {
			break
		}
		start = end + next + 1
	}
	return nil
}

func attachEmbeddedMessageDictionary(raw json.RawMessage) json.RawMessage {
	var fields map[string]json.RawMessage
	if common.Unmarshal(raw, &fields) != nil || fields == nil {
		return raw
	}
	if _, exists := fields["message_data"]; exists {
		return raw
	}
	var message string
	if common.Unmarshal(fields["message"], &message) != nil {
		return raw
	}
	if data := embeddedMessageDictionary(message); len(data) > 0 {
		fields["message_data"] = data
		if enriched, err := common.Marshal(fields); err == nil {
			return enriched
		}
	}
	return raw
}

func embeddedJSONObject(message string) json.RawMessage {
	for start := strings.IndexByte(message, '{'); start >= 0; {
		end, _ := matchingObjectEnd(message, start)
		if end < 0 {
			return nil
		}
		candidate := json.RawMessage(message[start : end+1])
		var fields map[string]json.RawMessage
		if common.Unmarshal(candidate, &fields) == nil && fields != nil {
			return candidate
		}
		next := strings.IndexByte(message[end+1:], '{')
		if next < 0 {
			break
		}
		start = end + next + 1
	}
	return nil
}

// Some providers append a JSON object (or a JSON-encoded object string) to
// their error message. Return the decoded object as the entire error payload.
func unwrapEmbeddedUpstreamError(result types.OpenAIError) types.OpenAIError {
	message := result.Message
	if raw := embeddedJSONObject(message); len(raw) > 0 {
		result.RawError = attachEmbeddedMessageDictionary(raw)
		return result
	}
	for start := strings.IndexByte(message, '"'); start >= 0; {
		if afterQuote := strings.TrimLeft(message[start+1:], " \t\r\n"); strings.HasPrefix(afterQuote, "{") {
			var decoded string
			if common.DecodeJson(strings.NewReader(message[start:]), &decoded) == nil {
				if raw := embeddedJSONObject(decoded); len(raw) > 0 {
					result.RawError = attachEmbeddedMessageDictionary(raw)
					return result
				}
			}
		}
		next := strings.IndexByte(message[start+1:], '"')
		if next < 0 {
			break
		}
		start += next + 1
	}
	if start := strings.IndexByte(message, '{'); start >= 0 && strings.Contains(message[start:], `\"`) {
		var decoded string
		if common.Unmarshal([]byte(`"`+message[start:]+`"`), &decoded) == nil {
			if raw := embeddedJSONObject(decoded); len(raw) > 0 {
				result.RawError = attachEmbeddedMessageDictionary(raw)
			}
		}
	}
	return result
}

func OpenAIErrorForClient(c *gin.Context, err *types.NewAPIError) types.OpenAIError {
	if err != nil && err.GetErrorCode() == types.ErrorCodeChannelModelCapacityExhausted {
		return types.OpenAIError{Code: string(types.ErrorCodeChannelModelCapacityExhausted), Type: "rate_limit_error", Message: "The requested model is temporarily at capacity. Retry after the indicated delay."}
	}
	if err != nil {
		result := err.ToOpenAIError(common.UpstreamAddresses(c)...)
		if replacement, matched := errorResponseReplacementForClient(c, err.StatusCode, result.Message); matched {
			result.Message = common.MessageWithRequestId(replacement, c.GetString(common.RequestIdKey))
			if ShouldHideErrorDetails(c) {
				result.Type = "new_api_error"
				result.Param = ""
				result.Code = "request_failed"
			}
			return result
		}
	}
	if ShouldHideErrorDetails(c) {
		return types.OpenAIError{
			Message: PublicErrorMessage(c.GetString(common.RequestIdKey)),
			Type:    "new_api_error",
			Param:   "",
			Code:    "request_failed",
		}
	}
	result := unwrapEmbeddedUpstreamError(err.ToOpenAIError(common.UpstreamAddresses(c)...))
	if len(result.RawError) > 0 {
		return result
	}
	result.Message = common.MessageWithRequestId(result.Message, c.GetString(common.RequestIdKey))
	return result
}

func ClaudeErrorForClient(c *gin.Context, err *types.NewAPIError) types.ClaudeError {
	if err != nil && err.GetErrorCode() == types.ErrorCodeChannelModelCapacityExhausted {
		return types.ClaudeError{Type: "rate_limit_error", Message: "The requested model is temporarily at capacity. Retry after the indicated delay."}
	}
	if err != nil {
		result := err.ToClaudeError(common.UpstreamAddresses(c)...)
		if replacement, matched := errorResponseReplacementForClient(c, err.StatusCode, result.Message); matched {
			result.Message = common.MessageWithRequestId(replacement, c.GetString(common.RequestIdKey))
			if ShouldHideErrorDetails(c) {
				result.Type = "request_failed"
			}
			return result
		}
	}
	if ShouldHideErrorDetails(c) {
		return types.ClaudeError{
			Type:    "request_failed",
			Message: PublicErrorMessage(c.GetString(common.RequestIdKey)),
		}
	}
	result := err.ToClaudeError(common.UpstreamAddresses(c)...)
	result.Message = common.MessageWithRequestId(result.Message, c.GetString(common.RequestIdKey))
	return result
}

func TaskErrorForClient(c *gin.Context, taskErr *dto.TaskError) *dto.TaskError {
	if taskErr == nil {
		return nil
	}
	result := *taskErr
	if replacement, matched := errorResponseReplacementForClient(c, taskErr.StatusCode, taskErr.Message); matched {
		result.Message = common.MessageWithRequestId(replacement, c.GetString(common.RequestIdKey))
		if ShouldHideErrorDetails(c) {
			result.Code = "request_failed"
			result.Data = nil
		}
		return &result
	}
	if ShouldHideErrorDetails(c) {
		result.Code = "request_failed"
		result.Message = PublicErrorMessage(c.GetString(common.RequestIdKey))
		result.Data = nil
		return &result
	}
	result.Message = messageWithLocalRequestID(result.Message, c.GetString(common.RequestIdKey))
	return &result
}

// TaskErrorForClientWithSeparateRequestID prepares an error for protocols that
// carry request_id as a dedicated response field instead of appending it to the
// human-readable message.
func TaskErrorForClientWithSeparateRequestID(c *gin.Context, taskErr *dto.TaskError) *dto.TaskError {
	if taskErr == nil {
		return nil
	}
	result := *taskErr
	if replacement, matched := errorResponseReplacementForClient(c, taskErr.StatusCode, taskErr.Message); matched {
		result.Message = replacement
		if ShouldHideErrorDetails(c) {
			result.Code = "request_failed"
			result.Data = nil
		}
		return &result
	}
	if ShouldHideErrorDetails(c) {
		result.Code = "request_failed"
		result.Message = publicErrorMessage
		result.Data = nil
		return &result
	}
	requestID := c.GetString(common.RequestIdKey)
	if requestID == "" {
		result.Message = upstreamRequestIDPattern.ReplaceAllString(result.Message, "request id: [redacted]")
	} else {
		result.Message = replaceUpstreamRequestID(result.Message, requestID)
	}
	return &result
}

// TaskPluginErrorForClient applies gateway policy before an error crosses the
// plugin boundary. The caller supplies a host-classified fallback: raw 5xx
// details remain private even for administrators, while configured customer
// replacements and role-aware 4xx messages retain their existing behavior.
func TaskPluginErrorForClient(c *gin.Context, fallback dto.TaskPluginError, detail string) dto.TaskPluginError {
	if detail == "" {
		detail = fallback.Message
	}
	clientError := TaskErrorForClientWithSeparateRequestID(c, &dto.TaskError{
		Code: fallback.Code, Message: detail, StatusCode: fallback.HTTPStatus,
	})
	_, replaced := errorResponseReplacementForClient(c, fallback.HTTPStatus, detail)
	if ShouldHideErrorDetails(c) || replaced || fallback.HTTPStatus < 500 {
		fallback.Code = clientError.Code
		fallback.Message = clientError.Message
	}
	return fallback
}

func TaskFailReasonForClient(c *gin.Context, failReason string) string {
	if failReason == "" {
		return failReason
	}
	requestID := c.GetString(common.RequestIdKey)
	if ShouldHideErrorDetails(c) {
		return PublicErrorMessage(requestID)
	}
	return replaceUpstreamRequestID(failReason, requestID)
}

func TaskResponseDataForClient(c *gin.Context, data []byte) []byte {
	if len(data) == 0 || c == nil {
		return data
	}
	requestID := c.GetString(common.RequestIdKey)
	if requestID == "" {
		return data
	}

	sanitized, replaced := replaceUpstreamRequestIDs(json.RawMessage(data), requestID)
	if !replaced {
		return data
	}
	return sanitized
}

func replaceUpstreamRequestIDs(data json.RawMessage, requestID string) (json.RawMessage, bool) {
	switch common.GetJsonType(data) {
	case "object":
		var object map[string]json.RawMessage
		if err := common.Unmarshal(data, &object); err != nil {
			return data, false
		}
		replacedAny := false
		for key, child := range object {
			replaced, changed := replaceUpstreamRequestIDs(child, requestID)
			if changed {
				object[key] = replaced
				replacedAny = true
			}
		}
		if !replacedAny {
			return data, false
		}
		sanitized, err := common.Marshal(object)
		if err != nil {
			return data, false
		}
		return sanitized, true
	case "array":
		var array []json.RawMessage
		if err := common.Unmarshal(data, &array); err != nil {
			return data, false
		}
		replacedAny := false
		for index, child := range array {
			replaced, changed := replaceUpstreamRequestIDs(child, requestID)
			if changed {
				array[index] = replaced
				replacedAny = true
			}
		}
		if !replacedAny {
			return data, false
		}
		sanitized, err := common.Marshal(array)
		if err != nil {
			return data, false
		}
		return sanitized, true
	case "string":
		var text string
		if err := common.Unmarshal(data, &text); err != nil {
			return data, false
		}
		replaced := replaceUpstreamRequestID(text, requestID)
		if replaced == text {
			return data, false
		}
		sanitized, err := common.Marshal(replaced)
		if err != nil {
			return data, false
		}
		return sanitized, true
	default:
		return data, false
	}
}

func StreamErrorDataForClient(c *gin.Context, data string) (string, bool) {
	var payload struct {
		Type  string          `json:"type"`
		Error json.RawMessage `json:"error"`
	}
	if err := common.UnmarshalJsonStr(data, &payload); err != nil {
		return data, false
	}
	payloadType := strings.ToLower(strings.TrimSpace(payload.Type))
	errorText := strings.TrimSpace(string(payload.Error))
	hasError := errorText != "" && errorText != "null" && errorText != "{}"
	isError := payloadType == "error" || payloadType == "upstream_error" ||
		payloadType == "response.error" || payloadType == "response.failed" || hasError
	if !isError || !ShouldHideErrorDetails(c) {
		return data, isError
	}
	publicType := payload.Type
	if strings.TrimSpace(publicType) == "" {
		publicType = "error"
	}
	publicData, err := common.Marshal(map[string]any{
		"type": publicType,
		"error": types.OpenAIError{
			Message: PublicErrorMessage(c.GetString(common.RequestIdKey)),
			Type:    "new_api_error",
			Param:   "",
			Code:    "request_failed",
		},
	})
	if err != nil {
		return data, true
	}
	return string(publicData), true
}
