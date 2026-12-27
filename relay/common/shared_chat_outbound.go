package common

import (
	"errors"
	"io"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/MoeForge/moego/ojson"
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/gin-gonic/gin"
)

// OutboundJSONBuilder restores shared bytes after all field edits. Callers
// must send the returned body, never the intermediate JSON.
type OutboundJSONBuilder func([]byte) (common.ReplayableBody, io.Closer, error)

// MarshalChatRequest selects the regular encoder before any policy runs if a
// conversion, rule or billing probe could observe or change a media payload.
func MarshalChatRequest(c *gin.Context, info *RelayInfo, converted any) ([]byte, OutboundJSONBuilder, error) {
	build := OutboundJSONBuilder(NewOutboundJSONBody)
	media := ChatMediaFor(c)
	req, ok := converted.(*dto.GeneralOpenAIRequest)
	if ok && req != nil && media != nil && canShareChatMedia(info) {
		if projection := media.project(req); projection != nil {
			converted = projection
			build = media.outbound
		}
	}
	data, err := common.Marshal(converted)
	return data, build, err
}

// Copy only the containers along the modified paths. The request and all
// nested content observed by other attempts retain their complete values.
func (media *ChatMedia) project(req *dto.GeneralOpenAIRequest) *dto.GeneralOpenAIRequest {
	out := *req
	out.Messages = slices.Clone(req.Messages)
	last := -1
	var blocks []any
	for _, s := range media.slots {
		if s.message >= len(out.Messages) {
			return nil
		}
		if s.message != last {
			original, _ := out.Messages[s.message].Content.([]any)
			blocks = slices.Clone(original)
			out.Messages[s.message].Content = blocks
			last = s.message
		}
		if s.block >= len(blocks) {
			return nil
		}
		block, _ := blocks[s.block].(map[string]any)
		if block["type"] != s.field {
			return nil
		}
		target := maps.Clone(block)
		blocks[s.block] = target
		key := s.field
		if s.child != "" {
			child, _ := target[key].(map[string]any)
			nested := maps.Clone(child)
			target[key] = nested
			target, key = nested, s.child
		}
		if target[key] != s.value {
			return nil
		}
		target[key] = s.prefix
	}
	return &out
}

func (media *ChatMedia) outbound(data []byte) (common.ReplayableBody, io.Closer, error) {
	parts := make([]OutboundBodyPart, 0, 2*len(media.slots)+1)
	last, matched := 0, 0
	for location, block := range chatContentBlocks(data) {
		s := media.slots[matched]
		if location != s.chatLocation {
			continue
		}
		v := block.Get(s.field)
		if s.child != "" {
			v = v.Get(s.child)
		} else if v.IsObject() {
			v = v.Get("url")
		}
		at := v.Index + len(v.Raw) - 1
		if v.Type != ojson.String || v.Str != s.prefix || v.Index < last || at >= len(data) || at <= v.Index || data[at] != '"' {
			return nil, nil, errors.New("shared media field changed during request conversion")
		}
		parts = append(parts, OutboundBodyPart{Text: string(data[last:at])}, OutboundBodyPart{Start: int64(s.start), End: int64(s.end)})
		last = at
		matched++
		if matched == len(media.slots) {
			break
		}
	}
	if matched != len(media.slots) {
		return nil, nil, errors.New("missing shared media field after request conversion")
	}
	parts = append(parts, OutboundBodyPart{Text: string(data[last:])})
	return NewSegmentedOutboundBody(media.storage, parts)
}

// A concrete top-level field outside messages is independent of the slots.
// Read paths may also count or filter arrays under that field. Root queries,
// modifiers, wildcards, and ambiguous keys use the full request instead.
var (
	independentWritePath = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z_0-9]*(\.[a-zA-Z_0-9]+)*$`)
	independentReadPath  = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z_0-9]*(\.(?:[a-zA-Z_0-9]+|#|#\([a-zA-Z_0-9.]+=="[a-zA-Z_0-9]+"\)#))*(\|#)?$`)
	chatTextPath         = regexp.MustCompile(`^messages\.[0-9]+\.content\.[0-9]+\.text$`)
)

func independentChatPath(path string, read bool) bool {
	root, _, _ := strings.Cut(path, ".")
	if strings.EqualFold(root, "messages") {
		return false
	}
	if read {
		return independentReadPath.MatchString(path)
	}
	return independentWritePath.MatchString(path)
}

func canShareChatMedia(info *RelayInfo) bool {
	if !info.HasChannelMeta() || info.ChannelType != constant.ChannelTypeOpenAI || info.ApiType != constant.APITypeOpenAI ||
		info.RelayMode != relayconstant.RelayModeChatCompletions || info.RelayFormat != types.RelayFormatOpenAI ||
		info.ShouldLogRequestBody() || info.ChannelSetting.PassThroughBodyEnabled ||
		info.ChannelOtherSettings.ParameterCapabilities != nil || info.HasUserParameterCapabilities ||
		info.DeferParameterValidation || info.TieredBillingSnapshot != nil {
		return false
	}
	return chatMediaIndependentOperations(info.ParamOverride)
}

func chatMediaIndependentOperations(override map[string]any) bool {
	for key := range override {
		if key != "operations" && !independentChatPath(key, false) {
			return false
		}
	}
	if _, exists := override["operations"]; !exists {
		return true
	}
	ops, ok := tryParseOperations(override)
	if !ok {
		return false
	}
	for _, op := range ops {
		if op.Mode == "move" && (op.From == "messages.*.content.*.image_url" || op.From == "messages.*.content.*.video_url") {
			if op.To != op.From+".url" || len(op.Conditions) == 0 || op.KeepOrigin {
				return false
			}
			// These prefixes remain intact, including when an earlier rule
			// has already wrapped the string inside an object.
			for _, c := range op.Conditions {
				if c.Path != op.From || c.Mode != "prefix" || c.ValuePath != "" || c.Invert || c.PassMissingKey ||
					(c.Value != "data:" && c.Value != "http://" && c.Value != "https://") {
					return false
				}
			}
			continue
		}
		for _, c := range op.Conditions {
			if !independentChatPath(c.Path, true) || c.ValuePath != "" && !independentChatPath(c.ValuePath, true) {
				return false
			}
		}
		switch op.Mode {
		case "return_error":
		case "set", "delete":
			if !independentChatPath(op.Path, false) {
				return false
			}
		case "prepend", "append":
			if !independentChatPath(op.Path, false) && !chatTextPath.MatchString(op.Path) {
				return false
			}
		case "copy", "move":
			if !independentChatPath(op.From, false) || !independentChatPath(op.To, false) {
				return false
			}
		case "prune_objects":
			if !independentChatPath(op.Path, false) {
				return false
			}
			opts, err := parsePruneObjectsOptions(op.Value)
			if err != nil {
				return false
			}
			for _, c := range opts.conditions {
				if c.ValuePath != "" && !independentChatPath(c.ValuePath, true) {
					return false
				}
			}
		default:
			return false
		}
	}
	return true
}
