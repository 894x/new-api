package helper

import (
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

const chatStreamUsageKey = "chat_stream_usage_format"

type chatStreamUsageFormat struct {
	includeUsage       bool
	mergeFinish        bool
	usageInFirstChoice bool
	finish             string
	standalone         string
}

// ConfigureChatStreamUsage scopes the buffered frame to one relay attempt.
func ConfigureChatStreamUsage(c *gin.Context, includeUsage bool, setting dto.UserSetting) func() {
	c.Set(chatStreamUsageKey, &chatStreamUsageFormat{
		includeUsage:       includeUsage,
		mergeFinish:        setting.StreamUsage.MergeStreamUsageWithFinishReason,
		usageInFirstChoice: setting.StreamUsage.StreamUsageInFirstChoice,
	})
	return func() { c.Set(chatStreamUsageKey, nil) }
}

func ChatStreamUsageConfigured(c *gin.Context) bool {
	return chatStreamUsageFor(c) != nil
}

// ChatStreamUsageReady reports when the next frame completes a buffered finish frame.
func ChatStreamUsageReady(c *gin.Context, data string) bool {
	if format := chatStreamUsageFor(c); format == nil || format.finish == "" {
		return false
	}
	chunk := gjson.Parse(data)
	return isChatUsageOnly(chunk.Get("choices"), chunk.Get("usage"))
}

func chatStreamUsageFor(c *gin.Context) *chatStreamUsageFormat {
	value, _ := c.Get(chatStreamUsageKey)
	format, _ := value.(*chatStreamUsageFormat)
	return format
}

// FinishBufferedChatStream handles adaptors that close the stream without writing [DONE].
func FinishBufferedChatStream(c *gin.Context) error {
	if format := chatStreamUsageFor(c); format != nil && (format.finish != "" || format.standalone != "") {
		return Done(c)
	}
	return nil
}

func isChatUsageOnly(choices, usage gjson.Result) bool {
	return usage.IsObject() && (choices.Type == gjson.Null || choices.IsArray() && choices.Get("#").Int() == 0)
}

func (f *chatStreamUsageFormat) withMergedUsage(finish, usage string) (string, error) {
	path, oldPath := "usage", "choices.0.usage"
	if f.usageInFirstChoice {
		path, oldPath = oldPath, path
	}
	finish, err := sjson.Delete(finish, oldPath)
	if err != nil {
		return "", err
	}
	return sjson.SetRaw(finish, path, usage)
}

func (f *chatStreamUsageFormat) frames(data string) ([]string, error) {
	chunk := gjson.Parse(data)
	choices := chunk.Get("choices")
	usage := chunk.Get("usage")
	usageOnly := isChatUsageOnly(choices, usage)
	if !f.includeUsage {
		if usageOnly {
			return nil, nil
		}
		if choices.IsArray() && usage.IsObject() {
			var err error
			data, err = sjson.Delete(data, "usage")
			if err != nil {
				return nil, err
			}
		}
		if f.usageInFirstChoice && choices.Get("0.usage").Exists() {
			var err error
			data, err = sjson.Delete(data, "choices.0.usage")
			if err != nil {
				return nil, err
			}
		}
		return []string{data}, nil
	}
	if usageOnly && !choices.IsArray() {
		var err error
		data, err = sjson.SetRaw(data, "choices", "[]")
		if err != nil {
			return nil, err
		}
	}

	hasFinish := false
	if choices.IsArray() && (f.mergeFinish || usage.IsObject()) {
		for _, choice := range choices.Array() {
			if choice.Get("finish_reason").String() != "" {
				hasFinish = true
				break
			}
		}
	}
	if !f.mergeFinish {
		if data == "[DONE]" && f.standalone != "" {
			standalone := f.standalone
			f.standalone = ""
			return []string{standalone, data}, nil
		}
		if usageOnly {
			f.standalone = ""
		}
		if hasFinish && usage.IsObject() {
			var err error
			f.standalone, err = sjson.SetRaw(data, "choices", "[]")
			if err != nil {
				return nil, err
			}
			data, err = sjson.SetRaw(data, "usage", "null")
			if err != nil {
				return nil, err
			}
		}
		return []string{data}, nil
	}

	var frames []string
	finish := f.finish
	f.finish = ""
	if finish != "" {
		if usageOnly {
			merged, err := f.withMergedUsage(finish, usage.Raw)
			if err != nil {
				return nil, err
			}
			return []string{merged, data}, nil
		}
		frames = append(frames, finish)
		inlineUsage := gjson.Get(finish, "usage")
		if data == "[DONE]" && inlineUsage.IsObject() {
			// Some providers include usage on their finish chunk and go straight to [DONE].
			standalone, err := sjson.SetRaw(finish, "choices", "[]")
			if err != nil {
				return nil, err
			}
			frames = append(frames, standalone)
		}
		if f.usageInFirstChoice && inlineUsage.IsObject() {
			merged, err := f.withMergedUsage(finish, inlineUsage.Raw)
			if err != nil {
				return nil, err
			}
			frames[0] = merged
		}
	}
	if hasFinish {
		f.finish = data
		return frames, nil
	}
	return append(frames, data), nil
}
