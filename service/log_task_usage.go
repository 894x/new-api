package service

import (
	"maps"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

type taskUsageLogKey struct {
	UserID int
	TaskID string
}

type taskUsageLogOther struct {
	IsTask    bool   `json:"is_task"`
	TaskID    string `json:"task_id"`
	AdminInfo struct {
		MultiKey struct {
			State string `json:"state"`
		} `json:"multi_key"`
	} `json:"admin_info"`
}

// EnrichTaskUsageLogs attaches safe, normalized task usage to log responses
// without mutating append-oriented log storage.
func EnrichTaskUsageLogs(logs []*model.Log) error {
	pending := make(map[taskUsageLogKey]bool)
	taskIDs := make(map[string]struct{})
	userIDs := make(map[int]struct{})
	for _, log := range logs {
		if log == nil || log.Other == "" {
			continue
		}
		var other taskUsageLogOther
		if err := common.UnmarshalJsonStr(log.Other, &other); err != nil || !other.IsTask || other.TaskID == "" {
			continue
		}
		key := taskUsageLogKey{UserID: log.UserId, TaskID: other.TaskID}
		pending[key] = pending[key] || other.AdminInfo.MultiKey.State == "pending"
		taskIDs[other.TaskID] = struct{}{}
		userIDs[log.UserId] = struct{}{}
	}
	if len(taskIDs) == 0 {
		return nil
	}

	taskIDList := make([]string, 0, len(taskIDs))
	for taskID := range taskIDs {
		taskIDList = append(taskIDList, taskID)
	}
	userIDList := make([]int, 0, len(userIDs))
	for userID := range userIDs {
		userIDList = append(userIDList, userID)
	}
	tasks, err := model.GetTasksByTaskIDsAndUsers(taskIDList, userIDList)
	if err != nil {
		return err
	}
	byKey := make(map[taskUsageLogKey]*model.Task, len(tasks))
	var receiptTasks []*model.Task
	for _, task := range tasks {
		if task == nil {
			continue
		}
		key := taskUsageLogKey{UserID: task.UserId, TaskID: task.TaskID}
		byKey[key] = task
		if pending[key] {
			receiptTasks = append(receiptTasks, task)
		}
	}
	receipts, receiptErr := model.MultiKeyTaskReceipts(receiptTasks)

	for _, log := range logs {
		if log == nil || log.Other == "" {
			continue
		}
		var other map[string]any
		if err := common.UnmarshalJsonStr(log.Other, &other); err != nil {
			continue
		}
		isTask, _ := other["is_task"].(bool)
		if !isTask {
			continue
		}
		taskID, _ := other["task_id"].(string)
		task := byKey[taskUsageLogKey{UserID: log.UserId, TaskID: taskID}]
		if task == nil {
			continue
		}
		changed := false
		if task.Usage != nil {
			other["task_usage"] = task.Usage
			changed = true
		}
		// Role projection already removed admin_info from self/token logs.
		// Never create it, even when a second row for this task is privileged.
		admin, _ := other["admin_info"].(map[string]any)
		key, _ := admin["multi_key"].(map[string]any)
		if id := task.PrivateData.MultiKeyLeaseID; id != "" && key["state"] == "pending" && log.ChannelId == task.ChannelId {
			if task.Status == model.TaskStatusFailure {
				key["state"] = "failed"
				changed = true
			} else if receipt := receipts[id]; receipt != nil && (key["key_id"] == nil || key["key_id"] == receipt["key_id"]) {
				maps.Copy(key, receipt)
				changed = true
			} else if receiptErr == nil && task.Status == model.TaskStatusSuccess {
				key["state"] = "unknown"
				changed = true
			}
		}
		if changed {
			log.Other = common.MapToJsonStr(other)
		}
	}
	return receiptErr
}
