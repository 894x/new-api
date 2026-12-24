package model

import (
	"errors"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/relayparam"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUserParameterCapabilitiesReplaceWholePathsWithoutChangingChannel(t *testing.T) {
	const name = "scoped-limits"
	const video = "messages.*.content.*.video_url"
	channel := &dto.ParameterCapabilityConfig{Defaults: map[string]dto.ParameterCapability{
		"speed":   {Min: new(1.0), Max: new(3.0)},
		"style":   {AllowedValues: []string{"plain", "detailed"}},
		"enabled": {NonEmpty: new(true), Required: new(true)},
		"seed":    {Supported: new(false)},
		dto.ParameterCapabilityRequestBodySizeBytes: {Min: new(100.0), ParticipateInSelection: new(true)},
		video: {Media: &dto.MediaCapability{
			Formats: map[string]dto.MediaFormatCapability{
				"url":    {Supported: new(false)},
				"base64": {Supported: new(true), MaxMediaBytes: new(int64(1024))},
			},
			Conversions: dto.MediaConversions{URLToBase64: new(true)},
		}},
	}}
	user := map[string]dto.ParameterCapability{
		"speed":       {Max: new(0.0)},
		"style":       {AllowedValues: []string{"other"}},
		"enabled":     {NonEmpty: new(false)},
		"temperature": {Max: new(0.0)},
		dto.ParameterCapabilityRequestBodySizeBytes: {Max: new(99.0), ParticipateInSelection: new(true)},
		video: {Media: &dto.MediaCapability{
			Formats: map[string]dto.MediaFormatCapability{
				"url":    {Supported: new(true)},
				"base64": {MaxMediaBytes: new(int64(512))},
			},
			Conversions: dto.MediaConversions{URLToBase64: new(false)},
		}},
	}
	effective := EffectiveParameterCapabilities(name, name, channel, user)
	for _, body := range []string{`{"speed":1}`, `{"style":"plain"}`, `{"seed":0}`, `{"temperature":0.001}`} {
		_, _, err := relayparam.ApplyCapabilities([]byte(body), effective, name)
		require.Error(t, err, body)
	}
	input := `{"speed":0,"style":"other","enabled":null,"temperature":0}`
	result, _, err := relayparam.ApplyCapabilities([]byte(input), effective, name)
	require.NoError(t, err)
	assert.JSONEq(t, input, string(result))
	assert.NoError(t, relayparam.CheckSelectionCapabilitiesWithBodySize(nil, new(int64(99)), effective, name))
	assert.Error(t, relayparam.CheckSelectionCapabilitiesWithBodySize(nil, new(int64(100)), effective, name))
	user[dto.ParameterCapabilityRequestBodySizeBytes] = dto.ParameterCapability{Max: new(99.0)}
	withoutSelection := EffectiveParameterCapabilities(name, name, channel, user)
	assert.NoError(t, relayparam.CheckSelectionCapabilitiesWithBodySize(nil, new(int64(100)), withoutSelection, name))
	assert.Nil(t, withoutSelection.Defaults[dto.ParameterCapabilityRequestBodySizeBytes].ParticipateInSelection)
	assert.Nil(t, effective.Defaults["enabled"].Required)
	media := effective.Defaults[video].Media
	require.NotNil(t, media)
	assert.Equal(t, new(true), media.Formats["url"].Supported)
	assert.Nil(t, media.Formats["base64"].Supported)
	assert.Equal(t, new(int64(512)), media.Formats["base64"].MaxMediaBytes)
	assert.Equal(t, new(false), media.Conversions.URLToBase64)
	assert.Equal(t, []string{"plain", "detailed"}, channel.Defaults["style"].AllowedValues)
	assert.Equal(t, new(int64(1024)), channel.Defaults[video].Media.Formats["base64"].MaxMediaBytes)
	assert.Equal(t, new(true), channel.Defaults[video].Media.Conversions.URLToBase64)
}

func TestGetRandomSatisfiedChannelFiltersParameterCapabilitiesBeforePriority(t *testing.T) {
	originalMemoryCacheEnabled := common.MemoryCacheEnabled
	common.MemoryCacheEnabled = true
	disabled := false
	participates := true

	highPriority := &Channel{Id: 731, Status: common.ChannelStatusEnabled}
	highPriority.SetOtherSettings(dto.ChannelOtherSettings{ParameterCapabilities: &dto.ParameterCapabilityConfig{
		Defaults: map[string]dto.ParameterCapability{
			"messages.*.content.*.image_url": {
				Supported:              &disabled,
				ParticipateInSelection: &participates,
			},
		},
	}})
	lowPriority := &Channel{Id: 732, Status: common.ChannelStatusEnabled}

	channelSyncLock.Lock()
	originalGroups := group2model2channels
	originalChannels := channelsIDM
	originalAdvanced := channel2advancedCustomConfig
	originalParameter := channel2parameterCapabilityConfig
	group2model2channels = map[string]map[string][]cachedChannelRouting{
		"default": {"vision-model": {
			{ChannelId: 731, Priority: 100},
			{ChannelId: 732, Priority: 10},
		}},
	}
	channelsIDM = map[int]*Channel{731: highPriority, 732: lowPriority}
	channel2advancedCustomConfig = map[int]*dto.AdvancedCustomConfig{}
	channel2parameterCapabilityConfig = map[int]*dto.ParameterCapabilityConfig{
		731: highPriority.GetOtherSettings().ParameterCapabilities,
	}
	channelSyncLock.Unlock()
	t.Cleanup(func() {
		channelSyncLock.Lock()
		group2model2channels = originalGroups
		channelsIDM = originalChannels
		channel2advancedCustomConfig = originalAdvanced
		channel2parameterCapabilityConfig = originalParameter
		channelSyncLock.Unlock()
		common.MemoryCacheEnabled = originalMemoryCacheEnabled
	})

	request := []byte(`{"model":"vision-model","messages":[{"role":"user","content":[{"type":"image_url","image_url":{"url":"https://example.com/a.png"}}]}]}`)
	selected, err := GetRandomSatisfiedChannelWithSelectionFilters("default", "vision-model", 0, ChannelSelectionFilters{
		RequestPath: "/v1/chat/completions",
		RequestBody: request,
	})

	require.NoError(t, err)
	require.NotNil(t, selected)
	assert.Equal(t, 732, selected.Id)
}

func TestGetRandomSatisfiedChannelReportsUnsupportedParameterCapability(t *testing.T) {
	originalMemoryCacheEnabled := common.MemoryCacheEnabled
	common.MemoryCacheEnabled = true
	disabled := false
	participates := true
	channel := &Channel{Id: 733, Status: common.ChannelStatusEnabled}
	channel.SetOtherSettings(dto.ChannelOtherSettings{ParameterCapabilities: &dto.ParameterCapabilityConfig{
		Defaults: map[string]dto.ParameterCapability{
			"messages.*.content.*.image_url": {Supported: &disabled, ParticipateInSelection: &participates},
		},
	}})

	channelSyncLock.Lock()
	originalGroups := group2model2channels
	originalChannels := channelsIDM
	originalAdvanced := channel2advancedCustomConfig
	originalParameter := channel2parameterCapabilityConfig
	group2model2channels = map[string]map[string][]cachedChannelRouting{
		"default": {"vision-model": {{ChannelId: 733}}},
	}
	channelsIDM = map[int]*Channel{733: channel}
	channel2advancedCustomConfig = map[int]*dto.AdvancedCustomConfig{}
	channel2parameterCapabilityConfig = map[int]*dto.ParameterCapabilityConfig{733: channel.GetOtherSettings().ParameterCapabilities}
	channelSyncLock.Unlock()
	t.Cleanup(func() {
		channelSyncLock.Lock()
		group2model2channels = originalGroups
		channelsIDM = originalChannels
		channel2advancedCustomConfig = originalAdvanced
		channel2parameterCapabilityConfig = originalParameter
		channelSyncLock.Unlock()
		common.MemoryCacheEnabled = originalMemoryCacheEnabled
	})

	request := []byte(`{"messages":[{"role":"user","content":[{"type":"image_url","image_url":{"url":"https://example.com/a.png"}}]}]}`)
	selected, err := GetRandomSatisfiedChannelWithSelectionFilters("default", "vision-model", 0, ChannelSelectionFilters{RequestBody: request})

	assert.Nil(t, selected)
	assert.ErrorIs(t, err, ErrParameterCapabilityUnsupported)
	assert.True(t, errors.Is(err, ErrParameterCapabilityUnsupported))
}

func TestGetChannelFiltersParameterCapabilitiesBeforePriorityWithoutMemoryCache(t *testing.T) {
	resetPricingEndpointTestTables(t)
	common.MemoryCacheEnabled = false
	disabled := false
	participates := true
	priorityHigh := int64(100)
	priorityLow := int64(10)
	channels := []*Channel{
		{Id: 741, Name: "no-vision", Key: "key-741", Status: common.ChannelStatusEnabled, Group: "default", Models: "vision-model", Priority: &priorityHigh},
		{Id: 742, Name: "vision", Key: "key-742", Status: common.ChannelStatusEnabled, Group: "default", Models: "vision-model", Priority: &priorityLow},
	}
	channels[0].SetOtherSettings(dto.ChannelOtherSettings{ParameterCapabilities: &dto.ParameterCapabilityConfig{
		Defaults: map[string]dto.ParameterCapability{
			"messages.*.content.*.image_url": {Supported: &disabled, ParticipateInSelection: &participates},
		},
	}})
	for _, channel := range channels {
		require.NoError(t, DB.Create(channel).Error)
		require.NoError(t, channel.AddAbilities(nil))
	}

	request := []byte(`{"messages":[{"role":"user","content":[{"type":"image_url","image_url":{"url":"https://example.com/a.png"}}]}]}`)
	selected, err := GetChannelWithSelectionFilters("default", "vision-model", 0, ChannelSelectionFilters{RequestBody: request})

	require.NoError(t, err)
	require.NotNil(t, selected)
	assert.Equal(t, 742, selected.Id)
}

func TestGetChannelFiltersRequestBodySizeWithoutMemoryCache(t *testing.T) {
	resetPricingEndpointTestTables(t)
	common.MemoryCacheEnabled = false
	max := 32.0
	participates := true
	priorityHigh := int64(100)
	priorityLow := int64(10)
	channels := []*Channel{
		{Id: 743, Name: "small-body-only", Key: "key-743", Status: common.ChannelStatusEnabled, Group: "default", Models: "body-model", Priority: &priorityHigh},
		{Id: 744, Name: "large-body-compatible", Key: "key-744", Status: common.ChannelStatusEnabled, Group: "default", Models: "body-model", Priority: &priorityLow},
	}
	channels[0].SetOtherSettings(dto.ChannelOtherSettings{ParameterCapabilities: &dto.ParameterCapabilityConfig{
		Defaults: map[string]dto.ParameterCapability{
			dto.ParameterCapabilityRequestBodySizeBytes: {
				Max:                    &max,
				ParticipateInSelection: &participates,
			},
		},
	}})
	for _, channel := range channels {
		require.NoError(t, DB.Create(channel).Error)
		require.NoError(t, channel.AddAbilities(nil))
	}

	selected, err := GetChannelWithSelectionFilters("default", "body-model", 0, ChannelSelectionFilters{
		RequestBodySize: common.GetPointer(int64(33)),
	})

	require.NoError(t, err)
	require.NotNil(t, selected)
	assert.Equal(t, 744, selected.Id)
}

func TestChannelSelectionParametersResolveCapabilitiesAgainstMappedUpstreamModel(t *testing.T) {
	disabled := false
	participates := true
	mapping := `{"vision-model":"upstream-text-only"}`
	channel := &Channel{Id: 751, ModelMapping: &mapping}
	channel.SetOtherSettings(dto.ChannelOtherSettings{ParameterCapabilities: &dto.ParameterCapabilityConfig{
		Rules: []dto.ModelParameterCapabilityRule{{
			Selector: dto.ParameterCapabilitySelector{Type: dto.ParameterCapabilitySelectorExact, Value: "upstream-text-only"},
			Parameters: map[string]dto.ParameterCapability{
				"messages.*.content.*.image_url": {Supported: &disabled, ParticipateInSelection: &participates},
			},
		}},
	}})
	request := []byte(`{"messages":[{"role":"user","content":[{"type":"image_url","image_url":{"url":"https://example.com/a.png"}}]}]}`)

	for _, requested := range []string{"vision-model", "vision-model@temperature:0.2"} {
		supported, err := channel.SupportsSelectionParameters(requested, request)
		assert.False(t, supported, requested)
		assert.Error(t, err, requested)
	}
}

func TestNilChannelSupportsUnknownSelectionRequest(t *testing.T) {
	var channel *Channel

	supported, err := channel.SupportsSelectionRequest("model-a", nil, nil)

	require.NoError(t, err)
	assert.True(t, supported)
}

func TestCacheUpdateChannelRefreshesParameterCapabilities(t *testing.T) {
	resetPricingEndpointTestTables(t)
	disabled := false
	participates := true
	channel := &Channel{Id: 752, Status: common.ChannelStatusEnabled}
	channel.SetOtherSettings(dto.ChannelOtherSettings{ParameterCapabilities: &dto.ParameterCapabilityConfig{
		Defaults: map[string]dto.ParameterCapability{
			"tools": {Supported: &disabled, ParticipateInSelection: &participates},
		},
	}})

	CacheUpdateChannel(channel)
	require.NotNil(t, channel2parameterCapabilityConfig[752])

	channel.SetOtherSettings(dto.ChannelOtherSettings{})
	CacheUpdateChannel(channel)
	assert.Nil(t, channel2parameterCapabilityConfig[752])
}

func TestCachedParameterFilteringKeepsValidCandidatesWhenAnotherChannelIsMisconfigured(t *testing.T) {
	participates := true
	invalidMapping := "{"
	misconfigured := &Channel{Id: 761, ModelMapping: &invalidMapping}
	valid := &Channel{Id: 762}
	config := &dto.ParameterCapabilityConfig{Defaults: map[string]dto.ParameterCapability{
		"tools": {ParticipateInSelection: &participates},
	}}

	filtered, violation, configurationErr := filterChannelRoutingsBySelectionParameters(
		[]cachedChannelRouting{{ChannelId: 761}, {ChannelId: 762}},
		map[int]*dto.ParameterCapabilityConfig{761: config},
		map[int]*Channel{761: misconfigured, 762: valid},
		"model-a",
		ChannelSelectionFilters{ParameterChecker: relayparam.NewSelectionCapabilityChecker([]byte(`{"tools":[]}`), nil)},
	)

	require.Len(t, filtered, 1)
	assert.Equal(t, 762, filtered[0].ChannelId)
	assert.NoError(t, violation)
	assert.Error(t, configurationErr)
}

func TestGetRandomSatisfiedChannelFiltersRequestBodySizeBeforePriority(t *testing.T) {
	originalMemoryCacheEnabled := common.MemoryCacheEnabled
	common.MemoryCacheEnabled = true
	max := 32.0
	participates := true

	highPriority := &Channel{Id: 771, Status: common.ChannelStatusEnabled}
	highPriority.SetOtherSettings(dto.ChannelOtherSettings{ParameterCapabilities: &dto.ParameterCapabilityConfig{
		Defaults: map[string]dto.ParameterCapability{
			dto.ParameterCapabilityRequestBodySizeBytes: {
				Max:                    &max,
				ParticipateInSelection: &participates,
			},
		},
	}})
	lowPriority := &Channel{Id: 772, Status: common.ChannelStatusEnabled}

	channelSyncLock.Lock()
	originalGroups := group2model2channels
	originalChannels := channelsIDM
	originalAdvanced := channel2advancedCustomConfig
	originalParameter := channel2parameterCapabilityConfig
	group2model2channels = map[string]map[string][]cachedChannelRouting{
		"default": {"body-model": {
			{ChannelId: 771, Priority: 100},
			{ChannelId: 772, Priority: 10},
		}},
	}
	channelsIDM = map[int]*Channel{771: highPriority, 772: lowPriority}
	channel2advancedCustomConfig = map[int]*dto.AdvancedCustomConfig{}
	channel2parameterCapabilityConfig = map[int]*dto.ParameterCapabilityConfig{
		771: highPriority.GetOtherSettings().ParameterCapabilities,
	}
	channelSyncLock.Unlock()
	t.Cleanup(func() {
		channelSyncLock.Lock()
		group2model2channels = originalGroups
		channelsIDM = originalChannels
		channel2advancedCustomConfig = originalAdvanced
		channel2parameterCapabilityConfig = originalParameter
		channelSyncLock.Unlock()
		common.MemoryCacheEnabled = originalMemoryCacheEnabled
	})

	selected, err := GetRandomSatisfiedChannelWithSelectionFilters("default", "body-model", 0, ChannelSelectionFilters{})
	require.NoError(t, err)
	require.NotNil(t, selected)
	assert.Equal(t, 771, selected.Id)

	request := []byte(`{"model":"body-model"}`)
	selected, err = GetRandomSatisfiedChannelWithSelectionFilters("default", "body-model", 0, ChannelSelectionFilters{
		RequestBody:     request,
		RequestBodySize: common.GetPointer(int64(33)),
	})

	require.NoError(t, err)
	require.NotNil(t, selected)
	assert.Equal(t, 772, selected.Id)
}
