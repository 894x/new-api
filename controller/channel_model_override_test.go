package controller

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestChannelAndModelEditorsShareCostOverridesDatabaseMatrix(t *testing.T) {
	for _, dialect := range []struct{ kind, env string }{{"sqlite", ""}, {"mysql", "TEST_MYSQL_DSN"}, {"postgres", "TEST_POSTGRES_DSN"}} {
		t.Run(dialect.kind, func(t *testing.T) {
			if dialect.env != "" && os.Getenv(dialect.env) == "" {
				t.Skip("set " + dialect.env)
			}
			db := modelManagementDB(t, dialect.kind, os.Getenv(dialect.env))
			for _, id := range []int{6101, 6102} {
				channel := model.Channel{Id: id, Type: 1, Key: "test", Status: common.ChannelStatusEnabled, Name: "provider", Models: "shared,other", Group: "default"}
				require.NoError(t, db.Create(&channel).Error)
				require.NoError(t, channel.AddAbilities(nil))
			}
			const byModel = "/api/channel/model-routing-overrides?model=shared"
			const byChannel = "/api/channel/6101/model-routing-overrides"
			engine := gin.New()
			engine.Use(func(c *gin.Context) { c.Set("role", common.RoleRootUser) })
			engine.GET("/api/channel/:id/model-routing-overrides", GetChannelModelRoutingOverrides)
			engine.PATCH("/api/channel/:id/model-routing-overrides", PatchChannelModelRoutingOverrides)
			engine.GET("/api/channel/model-routing-overrides", GetModelChannelRoutingOverrides)
			engine.PATCH("/api/channel/model-routing-overrides", PatchModelChannelRoutingOverrides)
			request := func(method, path, body string) []model.ChannelModelRouting {
				t.Helper()
				rec := httptest.NewRecorder()
				req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
				req.Header.Set("Content-Type", gin.MIMEJSON)
				engine.ServeHTTP(rec, req)
				require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
				var response struct {
					Success bool                        `json:"success"`
					Data    []model.ChannelModelRouting `json:"data"`
				}
				require.NoError(t, common.Unmarshal(rec.Body.Bytes(), &response))
				require.True(t, response.Success, rec.Body.String())
				require.Len(t, response.Data, 2)
				return response.Data
			}
			request(http.MethodPatch, byChannel, `{"overrides":[{"model":"shared","priority_override":7,"weight_override":23,"rpm_override":40,"tpm_override":800,"cost_unit_override":"per_second","cost_price_override":0.08}]}`)
			channels := request(http.MethodGet, byModel+"&include_plugin_costs=true", "")
			require.Equal(t, 6101, channels[0].ChannelId)
			assert.Equal(t, model.CostPerSecond, channels[0].CostUnit)
			assert.Equal(t, common.GetPointer(0.08), channels[0].CostPrice)
			assert.Nil(t, channels[1].CostPrice)
			request(http.MethodPatch, byModel, `{"overrides":[{"channel_id":6101,"model":"shared","preserve_routing":true,"cost_unit_override":"per_request","cost_price_override":0}]}`)
			models := request(http.MethodGet, byChannel, "")
			require.ElementsMatch(t, []string{"shared", "other"}, []string{models[0].Model, models[1].Model})
			for _, row := range models {
				if row.Model == "other" {
					assert.Nil(t, row.CostPrice)
					continue
				}
				require.Equal(t, "shared", row.Model)
				assert.Equal(t, model.CostPerRequest, row.CostUnit)
				assert.Equal(t, common.GetPointer(0.0), row.CostPrice)
				assert.EqualValues(t, 7, row.EffectivePriority)
				assert.EqualValues(t, 23, row.EffectiveWeight)
				assert.EqualValues(t, 40, row.EffectiveRPM)
				assert.EqualValues(t, 800, row.EffectiveTPM)
			}
		})
	}
}

func TestPatchChannelModelRoutingOverridesAcceptsExplicitZeroAndNull(t *testing.T) {
	db := setupModelListControllerTestDB(t)
	priority := int64(4)
	weight := uint(8)
	channel := model.Channel{
		Id:       6101,
		Type:     1,
		Key:      "key",
		Status:   common.ChannelStatusEnabled,
		Name:     "routing-test",
		Models:   "model-a",
		Group:    "default",
		Priority: &priority,
		Weight:   &weight,
	}
	require.NoError(t, db.Create(&channel).Error)
	require.NoError(t, channel.AddAbilities(nil))

	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Params = gin.Params{{Key: "id", Value: "6101"}}
	ctx.Request = httptest.NewRequest(
		http.MethodPatch,
		"/api/channel/6101/model-routing-overrides",
		bytes.NewBufferString(`{"overrides":[{"model":"model-a","priority_override":0,"weight_override":null}]}`),
	)
	ctx.Request.Header.Set("Content-Type", "application/json")

	PatchChannelModelRoutingOverrides(ctx)

	require.Equal(t, http.StatusOK, recorder.Code)
	var response struct {
		Success bool                        `json:"success"`
		Data    []model.ChannelModelRouting `json:"data"`
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
	assert.True(t, response.Success)
	require.Len(t, response.Data, 1)
	require.NotNil(t, response.Data[0].PriorityOverride)
	assert.Equal(t, int64(0), *response.Data[0].PriorityOverride)
	assert.Nil(t, response.Data[0].WeightOverride)
	assert.Equal(t, int64(0), response.Data[0].EffectivePriority)
	assert.Equal(t, uint(8), response.Data[0].EffectiveWeight)
	var auditLog model.AuditLog
	require.NoError(t, db.Order("id DESC").First(&auditLog).Error)
	assert.Equal(t, "channel.model_routing_override", auditLog.Action)
}

func TestPatchModelChannelRoutingOverridesAppliesExactModelAcrossChannels(t *testing.T) {
	db := setupModelListControllerTestDB(t)
	priority := int64(4)
	weight := uint(8)
	for _, channelId := range []int{6102, 6103} {
		channel := model.Channel{
			Id:       channelId,
			Type:     1,
			Key:      "key",
			Status:   common.ChannelStatusEnabled,
			Name:     "routing-test",
			Models:   "model-a,model-b",
			Group:    "default",
			Priority: &priority,
			Weight:   &weight,
		}
		require.NoError(t, db.Create(&channel).Error)
		require.NoError(t, channel.AddAbilities(nil))
	}

	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(
		http.MethodPatch,
		"/api/channel/model-routing-overrides?model=model-a",
		bytes.NewBufferString(`{"overrides":[{"channel_id":6102,"priority_override":0,"weight_override":null},{"channel_id":6103,"model":"model-a","priority_override":null,"weight_override":0}]}`),
	)
	ctx.Request.Header.Set("Content-Type", "application/json")
	PatchModelChannelRoutingOverrides(ctx)

	require.Equal(t, http.StatusOK, recorder.Code)
	var response struct {
		Success bool                        `json:"success"`
		Data    []model.ChannelModelRouting `json:"data"`
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
	assert.True(t, response.Success)
	require.Len(t, response.Data, 2)
	for _, routing := range response.Data {
		assert.Equal(t, "model-a", routing.Model)
	}
	var modelBOverrideCount int64
	require.NoError(t, db.Model(&model.ChannelModelOverride{}).Where("model = ?", "model-b").Count(&modelBOverrideCount).Error)
	assert.Zero(t, modelBOverrideCount)
	var auditCount int64
	require.NoError(t, db.Model(&model.AuditLog{}).Where("action = ?", "model.channel_routing_override").Count(&auditCount).Error)
	assert.Equal(t, int64(1), auditCount)
}

func TestPatchModelChannelRoutingOverridesRejectsMismatchedModelWithoutWrites(t *testing.T) {
	db := setupModelListControllerTestDB(t)
	priority := int64(4)
	weight := uint(8)
	channel := model.Channel{
		Id:       6104,
		Type:     1,
		Key:      "key",
		Status:   common.ChannelStatusEnabled,
		Name:     "routing-test",
		Models:   "model-a,model-b",
		Group:    "default",
		Priority: &priority,
		Weight:   &weight,
	}
	require.NoError(t, db.Create(&channel).Error)
	require.NoError(t, channel.AddAbilities(nil))

	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(
		http.MethodPatch,
		"/api/channel/model-routing-overrides?model=model-a",
		bytes.NewBufferString(`{"overrides":[{"channel_id":6104,"model":"model-b","priority_override":0,"weight_override":null}]}`),
	)
	ctx.Request.Header.Set("Content-Type", "application/json")
	PatchModelChannelRoutingOverrides(ctx)

	var response struct {
		Success bool `json:"success"`
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
	assert.False(t, response.Success)
	var count int64
	require.NoError(t, db.Model(&model.ChannelModelOverride{}).Count(&count).Error)
	assert.Zero(t, count)
	require.NoError(t, db.Model(&model.Log{}).Count(&count).Error)
	assert.Zero(t, count)
}
