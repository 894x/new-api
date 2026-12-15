package service

import (
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
)

func TestBuildTaskPluginViewRewritesOnlyStructuredTaskIDFields(t *testing.T) {
	const (
		privateTaskID = "upstream-task-123"
		publicTaskID  = "task_public_123"
		resultURL     = "https://cdn.example.com/results/upstream-task-123/video.mp4"
	)

	taskData, err := common.Marshal(map[string]any{
		"task_id": privateTaskID,
		"id":      privateTaskID,
		"taskId":  privateTaskID,
		"url":     resultURL,
		"message": "completed upstream-task-123",
		"nested": []any{
			map[string]any{
				"task_id": privateTaskID,
				"url":     resultURL,
			},
			privateTaskID,
		},
		privateTaskID: "opaque map key",
	})
	require.NoError(t, err)
	task := &model.Task{
		TaskID: publicTaskID,
		PrivateData: model.TaskPrivateData{
			UpstreamTaskID: privateTaskID,
		},
		Data: taskData,
	}

	view, err := BuildTaskPluginView(task)
	require.NoError(t, err)

	data, ok := view.Data.(map[string]any)
	require.True(t, ok)
	assert.Equal(t, publicTaskID, data["task_id"])
	assert.Equal(t, publicTaskID, data["id"])
	assert.Equal(t, publicTaskID, data["taskId"])
	assert.Equal(t, resultURL, data["url"])
	assert.Equal(t, "completed upstream-task-123", data["message"])
	assert.Equal(t, "opaque map key", data[privateTaskID])

	nested, ok := data["nested"].([]any)
	require.True(t, ok)
	nestedData, ok := nested[0].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, publicTaskID, nestedData["task_id"])
	assert.Equal(t, resultURL, nestedData["url"])
	assert.Equal(t, privateTaskID, nested[1])

}

func TestTaskPluginClientViewPreservesDiagnosticsOnlyForAllowedViewers(t *testing.T) {
	previous := operation_setting.GetErrorSetting().HideErrorDetails
	t.Cleanup(func() { operation_setting.UpdateHideErrorDetails(previous) })
	task := &model.Task{TaskID: "task_public", UserId: 123, ChannelId: 456, Quota: 789,
		Status: model.TaskStatusFailure, FailReason: "provider secret request id: upstream-private",
		Properties:  model.Properties{OriginModelName: "public-model", UpstreamModelName: "private-model"},
		PrivateData: model.TaskPrivateData{UpstreamTaskID: "private-task", ResultURL: "https://private.example/result"},
	}
	task.SetData(map[string]any{"error": map[string]any{"message": "provider secret"}, "arbitrary_debug": "provider secret"})
	original, err := common.Marshal(task)
	require.NoError(t, err)
	for _, tc := range []struct {
		name     string
		role     int
		hide     bool
		redacted bool
	}{
		{"customer hidden", common.RoleCommonUser, true, true},
		{"admin visible", common.RoleAdminUser, true, false},
		{"customer visible", common.RoleCommonUser, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			operation_setting.UpdateHideErrorDetails(tc.hide)
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Set("role", tc.role)
			c.Set(common.RequestIdKey, "local-query-id")
			view, err := BuildTaskPluginViewForClient(c, task)
			require.NoError(t, err)
			assert.Equal(t, "public-model", view.Model)
			assert.Empty(t, view.ResultURL, "a failed task cannot expose an old success URL")
			if tc.redacted {
				assert.Nil(t, view.Data)
				assert.Equal(t, PublicErrorMessage("local-query-id"), view.FailReason)
			} else {
				assert.NotNil(t, view.Data)
				assert.Equal(t, "provider secret request id: local-query-id", view.FailReason)
			}
			encoded, err := common.Marshal(view)
			require.NoError(t, err)
			var fields map[string]any
			require.NoError(t, common.Unmarshal(encoded, &fields))
			for _, field := range []string{"user_id", "channel_id", "quota", "properties", "private_data"} {
				assert.NotContains(t, fields, field)
			}
			assert.NotContains(t, string(encoded), "private-model")
			current, err := common.Marshal(task)
			require.NoError(t, err)
			assert.Equal(t, original, current, "viewer filtering must not mutate stored diagnostics")
		})
	}
	legacy := &model.Task{Status: model.TaskStatusSuccess, FailReason: "https://cdn.example/legacy.mp4"}
	view, err := BuildTaskPluginView(legacy)
	require.NoError(t, err)
	assert.Equal(t, legacy.FailReason, view.ResultURL)
}

func TestBuildTaskPluginViewOmitsPrivatePollState(t *testing.T) {
	task := &model.Task{
		TaskID: "task_public_view",
		Data:   []byte(`{"ok":true}`),
		PrivateData: model.TaskPrivateData{
			PluginState:  []byte(`{"req_key":"secret"}`),
			PollFailures: 7,
		},
	}

	view, err := BuildTaskPluginView(task)
	require.NoError(t, err)
	encoded, err := common.Marshal(view)
	require.NoError(t, err)
	var payload map[string]any
	require.NoError(t, common.Unmarshal(encoded, &payload))
	assert.NotContains(t, payload, "plugin_state")
	assert.NotContains(t, payload, "poll_failures")
	assert.NotContains(t, payload, "private_data")
}

func TestAddWanTaskIDOnlyExposesWan3ProviderIDs(t *testing.T) {
	for _, tc := range []struct {
		name, plugin, originModel, upstreamModel string
		wantWanTaskID                            bool
	}{
		{name: "Alibaba Wan3", plugin: "alibaba", upstreamModel: "wan3.0-video", wantWanTaskID: true},
		{name: "Alibaba Wan3 Prime alias", plugin: "alibaba", originModel: "customer-prime", upstreamModel: "wan3.0-video-prime", wantWanTaskID: true},
		{name: "Moyu Wan3", plugin: "moyu-wan3", wantWanTaskID: true},
		{name: "Alibaba Wan2 public Wan3 alias", plugin: "alibaba", originModel: "wan3.0-video", upstreamModel: "wan2.7-t2v"},
		{name: "SLS", plugin: "seedance-sls", upstreamModel: "doubao-seedance-2-0-260128"},
		{name: "other plugin with Wan3 model name", plugin: "hailuo", upstreamModel: "wan3.0-video"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			task := &model.Task{
				TaskID: "task_public",
				Properties: model.Properties{
					OriginModelName: tc.originModel, UpstreamModelName: tc.upstreamModel,
				},
				PrivateData: model.TaskPrivateData{UpstreamTaskID: "provider-task"},
			}
			body := AddWanTaskID(map[string]any{"task_id": task.TaskID}, tc.plugin, task)
			fields, ok := body.(map[string]any)
			require.True(t, ok)
			assert.Equal(t, task.TaskID, fields["task_id"])
			if tc.wantWanTaskID {
				assert.Equal(t, task.PrivateData.UpstreamTaskID, fields["wan_task_id"])
			} else {
				assert.NotContains(t, fields, "wan_task_id")
			}

			view, err := BuildTaskPluginView(task)
			require.NoError(t, err)
			encoded, err := common.Marshal(view)
			require.NoError(t, err)
			var viewFields map[string]any
			require.NoError(t, common.Unmarshal(encoded, &viewFields))
			assert.NotContains(t, viewFields, "wan_task_id", "generic task views must not expose the native Wan3 field")
		})
	}
}

func TestBuildTaskPluginViewEncodesKeysInMapOrder(t *testing.T) {
	task := &model.Task{
		TaskID:      "task_public_order",
		Platform:    "fixture",
		Status:      model.TaskStatusSuccess,
		Progress:    "100%",
		Properties:  model.Properties{OriginModelName: "example"},
		PrivateData: model.TaskPrivateData{ResultURL: "https://example.org/output"},
		CreatedAt:   1700000000,
		UpdatedAt:   1700000100,
		FinishTime:  1700000200,
		Data:        []byte(`{"b":1,"a":{"10":true,"2":false}}`),
	}

	view, err := BuildTaskPluginView(task)
	require.NoError(t, err)
	encoded, err := common.Marshal(view)
	require.NoError(t, err)
	var payload map[string]any
	require.NoError(t, common.Unmarshal(encoded, &payload))
	require.Len(t, payload, 11)
	assert.Equal(t, "example", payload["model"])
	assert.Equal(t, "https://example.org/output", payload["result_url"])
	reencoded, err := common.Marshal(payload)
	require.NoError(t, err)
	assert.Equal(t, string(reencoded), string(encoded))
}
