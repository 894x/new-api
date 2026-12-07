package helper

import (
	"encoding/json"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

const (
	responsesUsageEventSentKey = "responses_usage_event_sent"
	messageStreamUsageKey      = "message_stream_terminal_usage"
)

type terminalUsageEvent struct {
	Type           string          `json:"type"`
	Usage          json.RawMessage `json:"usage"`
	ResponseID     string          `json:"response_id,omitempty"`
	SequenceNumber int64           `json:"sequence_number,omitempty"`
}

func (event terminalUsageEvent) write(c *gin.Context) error {
	data, err := common.Marshal(event)
	if err != nil {
		return err
	}
	return writeNamedStreamEvent(c, event.Type, data)
}

func terminalUsageEnabled(c *gin.Context, path string) bool {
	if c.Request == nil || c.Request.URL.Path != path {
		return false
	}
	settings, _ := common.GetContextKeyType[dto.UserSetting](c, constant.ContextKeyUserSetting)
	return settings.StreamUsage.MergeStreamUsageWithFinishReason
}

// WriteResponsesStreamUsage sends an opt-in copy after the native terminal event.
func WriteResponsesStreamUsage(c *gin.Context, eventType string, data []byte) error {
	switch eventType {
	case "response.completed", "response.incomplete", "response.done":
	default:
		return nil
	}
	if !terminalUsageEnabled(c, "/v1/responses") || c.GetBool(responsesUsageEventSentKey) {
		return nil
	}
	status := gjson.GetBytes(data, "response.status").String()
	if status == "failed" || status == "cancelled" {
		return nil
	}
	sanitized, err := SanitizeResponseBody(data, types.RelayFormatOpenAIResponses, c)
	if err != nil {
		return err
	}
	usage := gjson.GetBytes(sanitized, "response.usage")
	if !usage.IsObject() || len(usage.Map()) == 0 {
		return nil
	}
	event := terminalUsageEvent{
		Type:       "response.usage",
		Usage:      json.RawMessage(usage.Raw),
		ResponseID: gjson.GetBytes(sanitized, "response.id").String(),
	}
	sequence := gjson.GetBytes(sanitized, "sequence_number")
	if n := sequence.Int(); sequence.Type == gjson.Number && n >= 0 && n < (1<<53)-1 {
		event.SequenceNumber = n + 1
	}
	if err := event.write(c); err != nil {
		// Some clients close as soon as they receive the native terminal event.
		if IsDownstreamWriteError(err) {
			return nil
		}
		return err
	}
	c.Set(responsesUsageEventSentKey, true)
	return nil
}

func writeMessagesStreamEvent(c *gin.Context, eventType string, data []byte) error {
	if terminalUsageEnabled(c, "/v1/messages") {
		switch eventType {
		case "message_start":
			c.Set(messageStreamUsageKey, "")
		case "message_delta":
			usage := gjson.GetBytes(data, "usage")
			if usage.IsObject() && len(usage.Map()) != 0 {
				c.Set(messageStreamUsageKey, usage.Raw)
			}
		case "message_usage":
			if c.GetString(messageStreamUsageKey) != "" {
				// A chained gateway may already have sent its copy before message_stop.
				return nil
			}
		case "message_stop":
			if usage := c.GetString(messageStreamUsageKey); usage != "" {
				c.Set(messageStreamUsageKey, "")
				event := terminalUsageEvent{Type: "message_usage", Usage: json.RawMessage(usage)}
				if err := event.write(c); err != nil {
					return err
				}
			}
		}
	}
	return writeNamedStreamEvent(c, eventType, data)
}
