package relayparam

import (
	"strings"

	"github.com/MoeForge/moego/ojson"
	"github.com/QuantumNous/new-api/relaykit/dto"
)

// mediaInputs records presence only. Nothing in this pass fetches a URL,
// decodes a data URI, or depends on a candidate's overrides.
type mediaInputs struct {
	image bool
	video bool
}

func (checker *SelectionCapabilityChecker) hasMediaInput(path string) bool {
	if checker.media == nil {
		r := &checker.resolver
		if !r.root.Exists() {
			r.root = ojson.GetBytesNoCopy(r.data, "@this")
		}
		checker.media = &mediaInputs{}
		checker.media.observe(r.root, "", 0)
	}
	return (path == dto.ParameterCapabilityImageInput && checker.media.image) ||
		(path == dto.ParameterCapabilityVideoInput && checker.media.video)
}

// isMediaInput is deliberately scoped to the resolved field. A declaration
// about one protocol's source must not disable unrelated inputs elsewhere.
func (checker *SelectionCapabilityChecker) isMediaInput(path string, value ojson.Result) bool {
	if present, ok := checker.mediaFields[path]; ok {
		return present
	}
	present := hasMediaReference(value)
	fieldPath := strings.TrimSuffix(path, ".url")
	if end := strings.LastIndexByte(fieldPath, '.'); present && end >= 0 {
		block, field := fieldPath[:end], fieldPath[end+1:]
		if parent := strings.LastIndex(block, ".content."); parent >= 0 {
			owner := checker.resolver.get(block[:parent])
			present = isInputBlock(owner) || owner.Get("type").String() == "tool_result" &&
				dto.ParameterMediaInputField(checker.resolver.get(block+".type").String()) != ""
		}
		if strings.HasPrefix(block, "content.") || strings.Contains(block, ".content.") {
			content := checker.resolver.get(block)
			present = present && isInputBlock(content)
			if field == "source" {
				present = present && sharedMediaKind(field, content.Get("type").String(), value) != ""
			}
		}
		switch field {
		case "inlineData", "inline_data", "fileData", "file_data":
			present = present && sharedMediaKind(field, "", value) != ""
		}
	}
	if checker.mediaFields == nil {
		checker.mediaFields = make(map[string]bool)
	}
	checker.mediaFields[path] = present
	return present
}

func isInputBlock(node ojson.Result) bool {
	switch node.Get("role").String() {
	case "tool", "function":
		return false
	}
	kind := node.Get("type").String()
	switch kind {
	case "", "message", "first_frame", "last_frame":
		return true
	}
	return dto.ParameterMediaInputField(kind) != ""
}

func sharedMediaKind(field, blockType string, value ojson.Result) string {
	first, fallback := "mimeType", "mime_type"
	switch field {
	case "source":
		if blockType != "" {
			return dto.ParameterMediaInputField(blockType)
		}
		first, fallback = "media_type", "mediaType"
	case "inlineData", "inline_data":
		// Match GeminiInlineData.UnmarshalJSON's alias precedence.
		first, fallback = "mime_type", "mimeType"
	}
	mime := value.Get(first).String()
	if mime == "" {
		mime = value.Get(fallback).String()
	}
	kind, _, ok := strings.Cut(strings.TrimSpace(mime), "/")
	if !ok {
		return ""
	}
	switch strings.ToLower(kind) {
	case "image":
		return dto.ParameterCapabilityImageInput
	case "video":
		return dto.ParameterCapabilityVideoInput
	}
	return ""
}

// An empty array, a boolean output toggle, or an object containing only
// generation options is not an input. Files are represented by "[file]".
func hasMediaReference(value ojson.Result) bool {
	if value.Type == ojson.String {
		return strings.TrimSpace(value.Str) != ""
	}
	found := false
	if value.IsArray() {
		value.ForEach(func(_, item ojson.Result) bool {
			found = !item.IsArray() && hasMediaReference(item)
			return !found
		})
	} else if value.IsObject() {
		value.ForEach(func(key, field ojson.Result) bool {
			switch key.Str {
			case "url", "uri", "fileUri", "file_uri", "file_id", "fileId", "asset_id", "data", "__fileRef",
				"image_url", "video_url", "image", "video", "b64_json", "gcsUri", "bytesBase64Encoded":
				found = field.Type == ojson.String && strings.TrimSpace(field.Str) != ""
			}
			return !found
		})
	}
	return found
}

// Follow only protocol input containers. Tool definitions, arbitrary tool
// data, output options and URL-like text are opaque.
func (inputs *mediaInputs) observe(node ojson.Result, container string, depth int) {
	if depth > 8 || !node.IsObject() {
		return
	}
	kind := node.Get("type").String()
	// The Responses and Messages converters forward typed media in a tool
	// result as actual model input. Never interpret arbitrary result objects
	// or JSON strings returned by the tool as protocol content.
	var result ojson.Result
	if container == "input" && (kind == "function_call_output" || kind == "custom_tool_call_output") {
		result = node.Get("output")
	} else if container == "content" && kind == "tool_result" {
		result = node.Get("content")
	}
	if result.IsArray() {
		result.ForEach(func(_, part ojson.Result) bool {
			if dto.ParameterMediaInputField(part.Get("type").String()) != "" {
				inputs.observe(part, "content", depth+1)
			}
			return !inputs.image || !inputs.video
		})
		return
	}
	switch container {
	case "messages", "contents", "input", "media", "content", "parts":
		if !isInputBlock(node) {
			return
		}
	}
	node.ForEach(func(key, value ojson.Result) bool {
		var input string
		switch key.Str {
		case "messages", "contents", "input", "content", "parts", "media", "subject_reference":
			if value.IsArray() {
				value.ForEach(func(_, item ojson.Result) bool {
					inputs.observe(item, key.Str, depth+1)
					return !inputs.image || !inputs.video
				})
			} else {
				inputs.observe(value, key.Str, depth+1)
			}
		case "response":
			if kind == "response.create" {
				inputs.observe(value, key.Str, depth+1)
			}
		case "metadata", "payload":
			// Task submissions retain native provider fields in metadata.
			// User-defined metadata in conversational protocols is opaque.
			if (depth == 0 || (container == "metadata" && key.Str == "payload")) &&
				!node.Get("messages").Exists() && !node.Get("contents").Exists() && !node.Get("input").Exists() {
				if value.Type == ojson.String && ojson.Valid(value.Str) {
					value = ojson.Parse(value.Str)
				}
				inputs.observe(value, key.Str, depth+1)
			}
		case "source":
			if container == "content" {
				input = sharedMediaKind(key.Str, kind, value)
			}
		case "inlineData", "inline_data", "fileData", "file_data":
			if container == "parts" {
				input = sharedMediaKind(key.Str, "", value)
			}
		case "url", "file_id", "fileId", "data":
			if container == "content" || container == "input" || container == "media" {
				switch kind {
				case "first_frame", "last_frame":
					input = dto.ParameterCapabilityImageInput
				default:
					input = dto.ParameterMediaInputField(kind)
				}
			}
		case "mask":
			if depth == 0 {
				input = dto.ParameterCapabilityImageInput
			}
		default:
			input = dto.ParameterMediaInputField(key.Str)
			if depth == 0 && strings.HasPrefix(key.Str, "image[") && strings.HasSuffix(key.Str, "]") {
				input = dto.ParameterCapabilityImageInput
			}
		}
		if input != "" && hasMediaReference(value) {
			switch input {
			case dto.ParameterCapabilityImageInput:
				inputs.image = true
			case dto.ParameterCapabilityVideoInput:
				inputs.video = true
			}
		}
		return !inputs.image || !inputs.video
	})
}
