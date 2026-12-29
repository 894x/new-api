package service

import (
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	hosttypes "github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEnrichTaskUsageLogsAddsFinalInputAndOutputUsage(t *testing.T) {
	truncate(t)
	task := &model.Task{
		TaskID: "task_usage_log",
		UserId: 1,
		PrivateData: model.TaskPrivateData{Usage: &hosttypes.TaskUsage{
			Kind:   hosttypes.TaskUsageKindVideoDuration,
			Unit:   hosttypes.TaskUsageUnitSecond,
			Input:  2.5,
			Output: 5,
			Total:  7.5,
		}},
	}
	require.NoError(t, model.DB.Create(task).Error)
	logs := []*model.Log{{
		UserId: 1,
		Other:  `{"is_task":true,"task_id":"task_usage_log"}`,
	}, {
		UserId: 2,
		Other:  `{"is_task":true,"task_id":"task_usage_log"}`,
	}}

	require.NoError(t, EnrichTaskUsageLogs(logs))

	var other struct {
		TaskUsage *hosttypes.TaskUsage `json:"task_usage"`
	}
	require.NoError(t, common.UnmarshalJsonStr(logs[0].Other, &other))
	require.NotNil(t, other.TaskUsage)
	assert.Equal(t, 2.5, other.TaskUsage.Input)
	assert.Equal(t, 5.0, other.TaskUsage.Output)

	var otherUser struct {
		TaskUsage *hosttypes.TaskUsage `json:"task_usage"`
	}
	require.NoError(t, common.UnmarshalJsonStr(logs[1].Other, &otherUser))
	assert.Nil(t, otherUser.TaskUsage)
}

func TestEnrichTaskUsageLogsResolvesPendingDebitOnlyForMatchingAdminRow(t *testing.T) {
	truncate(t)
	require.NoError(t, model.DB.AutoMigrate(&model.MultiKeyLedgerEntry{}))
	id := common.GetUUID()
	task := &model.Task{
		TaskID: "task_no_quota_adjustment", ChannelId: 8, UserId: 7, Status: model.TaskStatusSuccess,
		PrivateData: model.TaskPrivateData{MultiKeyLeaseID: id, Key: "private-provider-key"},
	}
	require.NoError(t, model.DB.Create(task).Error)
	entry := model.MultiKeyLedgerEntry{
		OperationID: "consume:" + id, ChannelID: 8, KeyID: "wallet-a", DiscountBPS: 8000,
		BeforeNano: 1_000_000_000, AfterNano: 800_000_000, AmountNano: -200_000_000, CostNano: 200_000_000,
	}
	require.NoError(t, model.DB.Create(&entry).Error)
	t.Cleanup(func() { require.NoError(t, model.DB.Delete(&entry).Error) })
	const pending = `{"is_task":true,"task_id":"task_no_quota_adjustment","admin_info":{"multi_key":{"key_id":"wallet-a","route":"prefix","state":"pending"}}}`
	logs := []*model.Log{
		{UserId: 7, ChannelId: 8, Other: pending},
		{UserId: 7, ChannelId: 8, Other: `{"is_task":true,"task_id":"task_no_quota_adjustment"}`},
		{UserId: 9, ChannelId: 8, Other: pending},
		{UserId: 7, ChannelId: 2, Other: pending},
	}
	require.NoError(t, EnrichTaskUsageLogs(logs))
	assert.Contains(t, logs[0].Other, `"charged_usd":"0.2"`)
	assert.Contains(t, logs[0].Other, `"after_usd":"0.8"`)
	assert.Contains(t, logs[0].Other, `"state":"settled"`)
	assert.Contains(t, logs[0].Other, `"route":"prefix"`)
	assert.NotContains(t, logs[0].Other, id)
	assert.NotContains(t, logs[0].Other, "private-provider-key")
	assert.NotContains(t, logs[1].Other, "admin_info")
	assert.Equal(t, pending, logs[2].Other)
	assert.Equal(t, pending, logs[3].Other)
}

func TestLogTaskConsumptionLinksTheConsumeLogToItsTask(t *testing.T) {
	truncate(t)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/api/v1/services/aigc/video-generation/video-synthesis", nil)
	info := &relaycommon.RelayInfo{
		TaskRelayInfo: &relaycommon.TaskRelayInfo{
			PublicTaskID: "task_linked_usage",
		},
		ChannelMeta:     &relaycommon.ChannelMeta{},
		OriginModelName: "wan3.0-video",
		UserId:          1,
		PriceData: hosttypes.PriceData{
			Quota: 10,
			GroupRatioInfo: hosttypes.GroupRatioInfo{
				GroupRatio: 1,
			},
		},
	}

	LogTaskConsumption(c, info, nil)

	var log model.Log
	require.NoError(t, model.LOG_DB.Order("id DESC").First(&log).Error)
	var other struct {
		TaskID string `json:"task_id"`
	}
	require.NoError(t, common.UnmarshalJsonStr(log.Other, &other))
	assert.Equal(t, "task_linked_usage", other.TaskID)
}
