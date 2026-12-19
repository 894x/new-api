package controller

import (
	"slices"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/relaykit/dto"
)

type channelCapability uint8

const (
	channelText channelCapability = 1 << iota
	channelImage
	channelVideo
	channelAudio
)

var channelCapabilityNames = map[string]channelCapability{
	jsplugin.TaskCapabilityText:  channelText,
	jsplugin.TaskCapabilityImage: channelImage,
	jsplugin.TaskCapabilityVideo: channelVideo,
	jsplugin.TaskCapabilityAudio: channelAudio,
}

// Only capabilities served without a task plugin belong here. Text includes
// embeddings and reranking. Plugin-only types come from the active registry.
var nativeChannelCapabilities = map[int]channelCapability{
	constant.ChannelTypeOpenAI:          channelText | channelImage | channelAudio,
	constant.ChannelTypeMidjourney:      channelImage,
	constant.ChannelTypeAzure:           channelText | channelImage | channelAudio,
	constant.ChannelTypeOllama:          channelText,
	constant.ChannelTypeMidjourneyPlus:  channelImage,
	constant.ChannelTypeOpenAIMax:       channelText,
	constant.ChannelTypeOhMyGPT:         channelText,
	constant.ChannelTypeCustom:          channelText | channelImage | channelAudio,
	constant.ChannelTypeAILS:            channelText,
	constant.ChannelTypeAIProxy:         channelText,
	constant.ChannelTypePaLM:            channelText,
	constant.ChannelTypeAPI2GPT:         channelText,
	constant.ChannelTypeAIGC2D:          channelImage,
	constant.ChannelTypeAnthropic:       channelText,
	constant.ChannelTypeBaidu:           channelText,
	constant.ChannelTypeZhipu:           channelText,
	constant.ChannelTypeAli:             channelText,
	constant.ChannelTypeXunfei:          channelText,
	constant.ChannelType360:             channelText,
	constant.ChannelTypeOpenRouter:      channelText | channelImage | channelAudio,
	constant.ChannelTypeAIProxyLibrary:  channelText,
	constant.ChannelTypeFastGPT:         channelText,
	constant.ChannelTypeTencent:         channelText,
	constant.ChannelTypeGemini:          channelText | channelImage,
	constant.ChannelTypeMoonshot:        channelText | channelImage,
	constant.ChannelTypeZhipu_v4:        channelText | channelImage,
	constant.ChannelTypePerplexity:      channelText,
	constant.ChannelTypeLingYiWanWu:     channelText,
	constant.ChannelTypeAws:             channelText,
	constant.ChannelTypeCohere:          channelText,
	constant.ChannelTypeMiniMax:         channelText | channelImage | channelAudio,
	constant.ChannelTypeDify:            channelText,
	constant.ChannelTypeJina:            channelText,
	constant.ChannelCloudflare:          channelText | channelAudio,
	constant.ChannelTypeSiliconFlow:     channelText | channelImage | channelAudio,
	constant.ChannelTypeVertexAi:        channelText | channelImage,
	constant.ChannelTypeMistral:         channelText,
	constant.ChannelTypeDeepSeek:        channelText,
	constant.ChannelTypeMokaAI:          channelText,
	constant.ChannelTypeVolcEngine:      channelText | channelImage | channelAudio,
	constant.ChannelTypeBaiduV2:         channelText,
	constant.ChannelTypeXinference:      channelText | channelImage | channelAudio,
	constant.ChannelTypeXai:             channelText | channelImage,
	constant.ChannelTypeCoze:            channelText,
	constant.ChannelTypeJimeng:          channelImage,
	constant.ChannelTypeSubmodel:        channelText,
	constant.ChannelTypeReplicate:       channelImage,
	constant.ChannelTypeCodex:           channelText,
	constant.ChannelTypeAdvancedCustom:  channelText | channelImage | channelAudio,
	constant.ChannelTypeSub2API:         channelText | channelImage,
	constant.ChannelTypeNewAPI:          channelText | channelImage,
	constant.ChannelTypeTokenHub:        channelImage,
	constant.ChannelTypeXunfeiMaaS:      channelText,
	constant.ChannelTypeAstraFlowImage:  channelImage,
	constant.ChannelTypeAstraFlowGemini: channelText | channelImage,
	constant.ChannelTypeVLLM:            channelText,
	constant.ChannelTypeSGLang:          channelText,
}

type channelCapabilityFilter struct {
	types         []int
	plugins       map[string]bool
	newAPIPlugins []string
}

func parseChannelCapabilityFilter(raw string) (*channelCapabilityFilter, bool) {
	if raw == "" {
		return nil, true
	}
	var selected channelCapability
	for value := range strings.SplitSeq(raw, ",") {
		capability, ok := channelCapabilityNames[value]
		if !ok {
			return nil, false
		}
		selected |= capability
	}

	filter := &channelCapabilityFilter{plugins: make(map[string]bool)}
	for id, capabilities := range nativeChannelCapabilities {
		if capabilities&selected != 0 {
			filter.types = append(filter.types, id)
		}
	}
	// Use one published routing generation for the whole request. It already
	// accounts for the master switch, disabled plugins and active overrides.
	for _, plugin := range jsplugin.DefaultRegistry.Generation().Plugins() {
		if !slices.ContainsFunc(plugin.Meta.Capabilities, func(name string) bool {
			return channelCapabilityNames[name]&selected != 0
		}) {
			continue
		}
		for _, id := range plugin.Meta.ChannelTypes {
			if nativeChannelCapabilities[id]&selected == 0 {
				filter.types = append(filter.types, id)
			}
		}
		filter.plugins[plugin.Meta.Key] = true
		if plugin.Meta.SupportsUpstream(jsplugin.UpstreamKindNewAPI) {
			filter.newAPIPlugins = append(filter.newAPIPlugins, plugin.Meta.Key)
		}
	}
	return filter, true
}

func (filter *channelCapabilityFilter) matches(channel *model.Channel) bool {
	if filter == nil || slices.Contains(filter.types, channel.Type) {
		return true
	}
	if channel.Type != constant.ChannelTypeTaskPlugin && channel.Type != constant.ChannelTypeNewAPI {
		return false
	}
	// GetSetting can persist repairs. Listing channels must stay read-only.
	var settings dto.ChannelSettings
	if channel.Setting == nil || common.UnmarshalJsonStr(*channel.Setting, &settings) != nil {
		return false
	}
	if channel.Type == constant.ChannelTypeNewAPI {
		return slices.ContainsFunc(filter.newAPIPlugins, settings.BindsTaskPlugin)
	}
	return filter.plugins[settings.TaskPluginKey]
}
