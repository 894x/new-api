package common

import (
	"bytes"
	"io"
	"iter"
	"strings"
	"unicode/utf8"

	"github.com/MoeForge/moego/ojson"
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/relayparam"
	"github.com/gin-gonic/gin"
)

const chatMediaKey = "relay_shared_chat_media"

// A slot identifies a JSON string by its position, never by a token that
// could collide with user text. Only the payload after the prefix is elided.
type chatMediaSlot struct {
	chatLocation
	field, child  string
	value, prefix string
	start, end    int
}

// ChatMedia is an immutable index over one complete chat JSON snapshot.
type ChatMedia struct {
	raw      []byte
	storage  common.BodyStorage
	metadata []byte
	slots    []chatMediaSlot
}

// Bind associates a validated index with its exact storage, independently
// for each Gin context. Binding a different group invalidates the old index.
func (m *ChatMedia) Bind(c *gin.Context, storage common.BodyStorage) {
	if m == nil || storage == nil || storage.Size() != int64(len(m.raw)) || m.storage != nil && m.storage != storage {
		ClearChatMedia(c)
		return
	}
	// Memory storage lends the same byte slice. Disk storage has a separate
	// buffer, read by the owner when it creates the snapshot.
	if !storage.IsDisk() {
		data, err := storage.Bytes()
		if err != nil || !m.owns(data) {
			ClearChatMedia(c)
			return
		}
	}
	bound := *m
	bound.storage = storage
	c.Set(chatMediaKey, &bound)
}

func ClearChatMedia(c *gin.Context) {
	if _, ok := c.Get(chatMediaKey); ok {
		c.Set(chatMediaKey, nil)
	}
}

func (m *ChatMedia) owns(data []byte) bool {
	return m != nil && len(data) > 0 && len(data) == len(m.raw) && &data[0] == &m.raw[0]
}

func ChatMediaFor(c *gin.Context) *ChatMedia {
	value, _ := c.Get(chatMediaKey)
	media, _ := value.(*ChatMedia)
	if media == nil {
		return nil
	}
	storage, _ := c.Get(common.KeyBodyStorage)
	if media.storage != storage {
		return nil
	}
	return media
}

// ValidationJSON is only for structural checks and non-media fields. Media
// consumers, routing, billing and policy conditions use the original values.
func (m *ChatMedia) ValidationJSON(data []byte) []byte {
	if !m.owns(data) {
		return data
	}
	return m.metadata
}

// NewChatMedia checks the complete JSON before borrowing any string. All
// elided bytes lie inside unescaped values, so duplicate keys, typed field
// aliases and nesting can be validated on the smaller document.
func NewChatMedia(c *gin.Context, data []byte) *ChatMedia {
	if len(data) < 64<<10 || c == nil || c.Request == nil || c.Request.URL == nil || c.Request.URL.Path != "/v1/chat/completions" ||
		!strings.HasPrefix(c.GetHeader("Content-Type"), gin.MIMEJSON) ||
		(!bytes.Contains(data, []byte(";base64,")) && !bytes.Contains(data, []byte(`"input_audio"`))) ||
		!ojson.ValidBytes(data) {
		return nil
	}
	media := &ChatMedia{raw: data}
	omitted := 0
	for location, block := range chatContentBlocks(data) {
		slot, ok := inlineChatMedia(block)
		if !ok {
			continue
		}
		slot.chatLocation = location
		omitted += slot.end - slot.start
		media.slots = append(media.slots, slot)
	}
	// Avoid duplicating a large prompt just to share a small attachment.
	if omitted < len(data)/2 {
		return nil
	}
	media.metadata = make([]byte, 0, len(data)-omitted)
	last := 0
	for _, slot := range media.slots {
		if slot.start < last || slot.end > len(data) {
			return nil
		}
		media.metadata = append(media.metadata, data[last:slot.start]...)
		last = slot.end
	}
	media.metadata = append(media.metadata, data[last:]...)
	if relayparam.ValidatePolicyRequestJSON(media.metadata, &dto.GeneralOpenAIRequest{}) != nil {
		return nil
	}
	return media
}

type chatLocation struct{ message, block int }

// Walk in wire order so binding an output with many attachments takes one
// traversal even when many of them share a single message.
func chatContentBlocks(data []byte) iter.Seq2[chatLocation, ojson.Result] {
	return func(yield func(chatLocation, ojson.Result) bool) {
		messages := ojson.GetBytesNoCopy(data, "messages")
		if !messages.IsArray() {
			return
		}
		messages.ForEach(func(i, msg ojson.Result) bool {
			content := msg.Get("content")
			if !content.IsArray() {
				return true
			}
			more := true
			content.ForEach(func(j, block ojson.Result) bool {
				more = yield(chatLocation{message: int(i.Num), block: int(j.Num)}, block)
				return more
			})
			return more
		})
	}
}

func inlineChatMedia(block ojson.Result) (chatMediaSlot, bool) {
	field := block.Get("type").Str
	child := ""
	switch field {
	case "image_url", "video_url":
		child = "url"
	case "input_audio":
		child = "data"
	case "file":
		child = "file_data"
	default:
		return chatMediaSlot{}, false
	}
	v := block.Get(field)
	if v.IsObject() {
		v = v.Get(child)
	} else if child == "url" {
		child = ""
	} else {
		return chatMediaSlot{}, false
	}
	if v.Type != ojson.String || len(v.Str) < 4096 || len(v.Raw) != len(v.Str)+2 {
		return chatMediaSlot{}, false
	}
	prefix := ""
	if strings.HasPrefix(v.Str, "data:") {
		header, _, found := strings.Cut(v.Str[:min(256, len(v.Str))], ",")
		if !found || !strings.HasSuffix(header, ";base64") {
			return chatMediaSlot{}, false
		}
		prefix = v.Str[:len(header)+1]
	} else if field != "input_audio" {
		return chatMediaSlot{}, false
	}
	// JSON validity and the lengths above exclude control bytes, quotes
	// and escapes. The encoder would rewrite these remaining characters.
	if !utf8.ValidString(v.Str) || strings.Contains(v.Str, "<") || strings.Contains(v.Str, ">") ||
		strings.Contains(v.Str, "&") || strings.Contains(v.Str, "\u2028") || strings.Contains(v.Str, "\u2029") {
		return chatMediaSlot{}, false
	}
	return chatMediaSlot{field: field, child: child, value: v.Str, prefix: prefix,
		start: v.Index + 1 + len(prefix), end: v.Index + 1 + len(v.Str)}, true
}

// DecodeSharedChatRequest returns an independent DTO for each validation or
// attempt. All consumers, including token counting, see the complete strings.
func DecodeSharedChatRequest(c *gin.Context) (*dto.GeneralOpenAIRequest, bool) {
	media := ChatMediaFor(c)
	if media == nil {
		return nil, false
	}
	req := &dto.GeneralOpenAIRequest{}
	if err := common.Unmarshal(media.metadata, req); err != nil {
		return nil, false
	}
	for _, slot := range media.slots {
		if slot.message >= len(req.Messages) {
			return nil, false
		}
		blocks, _ := req.Messages[slot.message].Content.([]any)
		if slot.block >= len(blocks) {
			return nil, false
		}
		target, _ := blocks[slot.block].(map[string]any)
		key := slot.field
		if slot.child != "" {
			target, _ = target[key].(map[string]any)
			key = slot.child
		}
		current, ok := target[key].(string)
		if !ok || current != slot.prefix {
			return nil, false
		}
		target[key] = slot.value
	}
	storage, err := common.GetBodyStorage(c)
	if err != nil {
		return nil, false
	}
	c.Request.Body = io.NopCloser(storage)
	return req, true
}
