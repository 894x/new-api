package controller

import (
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestChannelCapabilityFilter(t *testing.T) {
	registry := jsplugin.DefaultRegistry
	enabled, disabled := registry.Enabled(), registry.Snapshot().DisabledFactory
	t.Cleanup(func() {
		registry.SetDisabledFactoryKeys(disabled)
		registry.SetEnabled(enabled)
	})

	for _, dialect := range []struct{ kind, env string }{{"sqlite", ""}, {"mysql", "TEST_MYSQL_DSN"}, {"postgres", "TEST_POSTGRES_DSN"}} {
		t.Run(dialect.kind, func(t *testing.T) {
			if dialect.env != "" && os.Getenv(dialect.env) == "" {
				t.Skip("set " + dialect.env + " to run this database")
			}
			db := modelManagementDB(t, dialect.kind, os.Getenv(dialect.env))
			registry.SetEnabled(true)
			registry.SetDisabledFactoryKeys(nil)
			tag := "studio"
			channels := []model.Channel{
				{Id: 1, Name: "prod-chat", Type: constant.ChannelTypeAnthropic, Models: "claude", Tag: &tag},
				{Id: 2, Name: "prod-mixed", Type: constant.ChannelTypeOpenAI, Models: "gpt-4o", Tag: &tag},
				{Id: 3, Name: "prod-video", Type: constant.ChannelTypeSeedanceSLS, Models: "private-deployment", Tag: &tag},
				{Id: 4, Name: "prod-voice", Type: constant.ChannelTypeMiniMax, Models: "speech-02-hd", Group: "vip"},
				{Id: 5, Name: "mixed-plugin", Type: constant.ChannelTypeTaskPlugin, Models: "canvas", Setting: common.GetPointer(`{"task_plugin_key":"doubao"}`)},
				{Id: 6, Name: "gateway", Type: constant.ChannelTypeNewAPI, Models: "chat", Setting: common.GetPointer(`{"task_extend_plugin_keys":["sunoapi","sora"]}`), Status: common.ChannelStatusManuallyDisabled},
				{Id: 7, Name: "retrieval", Type: constant.ChannelTypeJina, Models: "embed"},
				{Id: 8, Name: "music-plugin", Type: constant.ChannelTypeTaskPlugin, Setting: common.GetPointer(`{"task_plugin_key":"sunoapi"}`)},
				{Id: 9, Name: "unbound", Type: constant.ChannelTypeNewAPI},
				{Id: 10, Name: "ali", Type: constant.ChannelTypeAli, Group: "vip"},
				{Id: 11, Name: "music", Type: constant.ChannelTypeSunoAPI},
				{Id: 12, Name: "audio-gateway", Type: constant.ChannelTypeNewAPI, Setting: common.GetPointer(`{"task_plugin_key":"sunoapi"}`)},
			}
			for i := range channels {
				channels[i].Key = "test-key"
				require.NoError(t, db.Create(&channels[i]).Error)
			}
			type filterCase struct {
				query   string
				handler gin.HandlerFunc
				ids     []int
				total   int
			}
			check := func(tc filterCase) {
				t.Helper()
				t.Run(tc.query, func(t *testing.T) {
					var response struct {
						Success bool
						Data    struct {
							Items  []*model.Channel
							Total  int
							Counts map[int]int `json:"type_counts"`
						}
					}
					recorder := modelManagementRequest(t, tc.handler, http.MethodGet, "/api/channel?"+tc.query, nil, &response)
					require.True(t, response.Success, recorder.Body.String())
					assert.Equal(t, tc.ids, channelIDsFromChannels(response.Data.Items))
					assert.Equal(t, tc.total, response.Data.Total)
					assert.NotContains(t, recorder.Body.String(), "test-key")
					if tc.query == "capability=video&status=enabled&type=1&group=default" {
						assert.Equal(t, map[int]int{1: 1, 104: 1, 105: 1}, response.Data.Counts)
					}
					if tc.query == "capability=video&status=enabled&type=1&group=default&keyword=prod" {
						assert.Equal(t, map[int]int{1: 1, 104: 1}, response.Data.Counts)
					}
				})
			}
			for _, tc := range []filterCase{
				{"capability=text", GetAllChannels, []int{12, 11, 10, 9, 8, 7, 6, 4, 2, 1}, 10},
				{"capability=image&type=35", GetAllChannels, []int{4}, 1},
				{"capability=video&type=35", GetAllChannels, []int{4}, 1},
				{"capability=image&type=105", GetAllChannels, []int{5}, 1},
				{"capability=image&type=17", GetAllChannels, []int{10}, 1},
				{"capability=audio", GetAllChannels, []int{12, 11, 8, 6, 4, 2}, 6},
				{"capability=video&type=105", GetAllChannels, []int{5}, 1},
				{"capability=video&type=105&keyword=plugin", SearchChannels, []int{5}, 1},
				{"capability=video&page_size=1&p=2", GetAllChannels, []int{6}, 6},
				{"capability=video&tag_mode=true", GetAllChannels, []int{3, 2}, 1},
				{"capability=audio&group=vip", GetAllChannels, []int{4}, 1},
				{"capability=image&type=104", GetAllChannels, []int{}, 0},
				{"capability=video&status=enabled&type=1&group=default", GetAllChannels, []int{2}, 1},
				{"capability=video&status=enabled&type=1&group=default&keyword=prod", SearchChannels, []int{2}, 1},
				{"capability=text,video&keyword=prod", SearchChannels, []int{4, 3, 2, 1}, 4},
				{"capability=video&status=disabled", SearchChannels, []int{6}, 1},
				{"type=1", GetAllChannels, []int{2}, 1},
			} {
				check(tc)
			}
			registry.SetDisabledFactoryKeys([]string{"sora", "doubao", "alibaba", "sunoapi", "seedance-sls"})
			check(filterCase{"capability=video", GetAllChannels, []int{4}, 1})
			check(filterCase{"capability=video&keyword=prod", SearchChannels, []int{4}, 1})
			check(filterCase{"capability=audio", GetAllChannels, []int{4, 2}, 2})
			check(filterCase{"capability=image", SearchChannels, []int{12, 9, 6, 4, 2}, 5})
			registry.SetEnabled(false)
			check(filterCase{"capability=video", GetAllChannels, []int{}, 0})
			check(filterCase{"capability=video", SearchChannels, []int{}, 0})
			check(filterCase{"capability=image,audio", GetAllChannels, []int{12, 9, 6, 4, 2}, 5})
			registry.SetDisabledFactoryKeys(nil)
			registry.SetEnabled(true)
			check(filterCase{"capability=video", SearchChannels, []int{10, 6, 5, 4, 3, 2}, 6})

			// A legacy override does not inherit capabilities from its protocol or the factory.
			source := taskPluginControllerTestSource("filter-probe", "1.0.0")
			_, err := registry.Register(source+`
meta.protocols = ["video_generations"];
export const protocols = { video_generations: { decodeRequest() {} } };
`, jsplugin.Options{})
			require.NoError(t, err)
			t.Cleanup(func() { registry.Unregister("filter-probe") })
			probe := model.Channel{Id: 13, Type: constant.ChannelTypeTaskPlugin, Setting: common.GetPointer(`{"task_plugin_key":"filter-probe"}`)}
			require.NoError(t, db.Create(&probe).Error)
			check(filterCase{"capability=video&type=105", GetAllChannels, []int{5}, 1})
			_, err = registry.Register(source+`meta.capabilities = ["text", "audio"];`, jsplugin.Options{})
			require.NoError(t, err)
			check(filterCase{"capability=audio&type=105", GetAllChannels, []int{13, 8}, 2})
			check(filterCase{"capability=text&type=105", SearchChannels, []int{13, 8}, 2})
		})
	}
}

func TestGetModelChannelCapabilitiesReturnsReadOnlyAggregate(t *testing.T) {
	db := setupModelListControllerTestDB(t)
	priority := int64(4)
	weight := uint(8)
	paramOverride := `{"operations":[{"mode":"set","path":"max_tokens","value":null}]}`
	channel := model.Channel{
		Id:            6203,
		Type:          1,
		Key:           "key",
		Status:        common.ChannelStatusEnabled,
		Name:          "capability-test",
		Models:        "model-a",
		Group:         "default",
		Priority:      &priority,
		Weight:        &weight,
		ParamOverride: &paramOverride,
	}
	require.NoError(t, db.Create(&channel).Error)
	require.NoError(t, channel.AddAbilities(nil))

	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/api/channel/model-capabilities?model=model-a", nil)

	GetModelChannelCapabilities(ctx)

	require.Equal(t, http.StatusOK, recorder.Code)
	assert.Contains(t, recorder.Body.String(), `"value":null`)
	var response struct {
		Success bool                           `json:"success"`
		Data    model.ModelChannelCapabilities `json:"data"`
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
	assert.True(t, response.Success)
	assert.Equal(t, "model-a", response.Data.Model)
	require.Len(t, response.Data.Channels, 1)
	capability := response.Data.Channels[0]
	assert.Equal(t, channel.Id, capability.ChannelId)
	assert.True(t, capability.ParameterOverrideConfigured)
	assert.Equal(t, "operations", capability.ParameterOverrideMode)
	require.Len(t, capability.ParameterOverrideOperations, 1)
	assert.Equal(t, "max_tokens", capability.ParameterOverrideOperations[0].Path)
	assert.True(t, capability.ParameterOverrideOperations[0].ValueConfigured)
}
