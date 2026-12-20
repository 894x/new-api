package controller

import (
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/relay"
	"github.com/QuantumNous/new-api/relay/channel"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
)

type parameterTemplateSource struct {
	Name         string                              `json:"name"`
	ChannelTypes []int                               `json:"channelTypes,omitempty"`
	PluginKey    string                              `json:"pluginKey,omitempty"`
	Templates    []types.ParameterCapabilityTemplate `json:"templates"`
}

func GetParameterCapabilityTemplates(c *gin.Context) {
	sources, err := parameterCapabilityTemplateCatalog(relay.GetAdaptor, jsplugin.DefaultRegistry.Generation())
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, sources)
}

func parameterCapabilityTemplateCatalog(adaptor func(int) channel.Adaptor, generation *jsplugin.RoutingGeneration) ([]parameterTemplateSource, error) {
	sources := make([]parameterTemplateSource, 0)
	for channelType := 1; channelType < constant.ChannelTypeDummy; channelType++ {
		apiType, ok := common.ChannelType2APIType(channelType)
		if !ok || apiType == constant.APITypeAIProxyLibrary {
			continue
		}
		provider, ok := adaptor(apiType).(channel.ParameterCapabilityTemplateProvider)
		if !ok {
			continue
		}
		templates := provider.ParameterCapabilityTemplates(channelType)
		if len(templates) == 0 {
			continue
		}
		if err := types.ValidateParameterCapabilityTemplates(templates); err != nil {
			return nil, err
		}
		sources = append(sources, parameterTemplateSource{
			Name: constant.GetChannelTypeName(channelType), ChannelTypes: []int{channelType}, Templates: templates,
		})
	}
	// Read one published generation. Disabled drivers and shadowed factory
	// versions must never contribute stale templates.
	for _, plugin := range generation.Plugins() {
		meta := plugin.Meta
		if len(meta.ParameterCapabilityTemplates) > 0 {
			sources = append(sources, parameterTemplateSource{
				Name: meta.Name, ChannelTypes: meta.ChannelTypes, PluginKey: meta.Key,
				Templates: meta.ParameterCapabilityTemplates,
			})
		}
	}
	return sources, nil
}
