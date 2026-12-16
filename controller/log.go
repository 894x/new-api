package controller

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"

	"github.com/gin-gonic/gin"
)

// GetTaskBillingHistory is a dashboard read. Ordinary users are always scoped
// to their own account, regardless of any supplied user_id.
func GetTaskBillingHistory(c *gin.Context) {
	taskID, requestID := strings.TrimSpace(c.Query("task_id")), strings.TrimSpace(c.Query("request_id"))
	if (taskID == "") == (requestID == "") || len(taskID) > 191 || len(requestID) > 64 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Provide one task ID or request ID"})
		return
	}
	userID := c.GetInt("id")
	if userID <= 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": "Unauthorized"})
		return
	}
	if c.GetInt("role") >= common.RoleAdminUser {
		userID = 0
		if value := c.Query("user_id"); value != "" {
			var err error
			userID, err = strconv.Atoi(value)
			if err != nil || userID <= 0 {
				c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Invalid user ID"})
				return
			}
		}
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()
	history, err := model.GetTaskBillingHistory(ctx, taskID, requestID, userID)
	if err != nil {
		common.SysError("failed to query task billing history: " + err.Error())
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "Failed to load related billing"})
		return
	}
	if history == nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "Task billing history not found or ambiguous"})
		return
	}
	common.ApiSuccess(c, history)
}

func GetLogStatusCodes(c *gin.Context) {
	common.OptionMapRWMutex.RLock()
	raw, configured := common.OptionMap[model.LogFilterStatusCodesKey]
	common.OptionMapRWMutex.RUnlock()
	if !configured {
		raw = model.DefaultLogFilterStatusCodes
	}
	ranges, err := operation_setting.ParseHTTPStatusCodeRanges(raw)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	codes := []int{}
	for _, r := range ranges {
		for code := r.Start; code <= r.End; code++ {
			codes = append(codes, code)
		}
	}
	common.ApiSuccess(c, codes)
}

func GetLogStatusCodeStats(c *gin.Context) {
	start, startErr := strconv.ParseInt(c.Query("start_timestamp"), 10, 64)
	end, endErr := strconv.ParseInt(c.Query("end_timestamp"), 10, 64)
	if startErr != nil || endErr != nil || start <= 0 || end < start {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Invalid time range"})
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()
	stats, err := model.GetLogStatusCodeStats(ctx, start, end, c.Query("username"))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, stats)
}

// A zero limit lets log queries stop after counting the same filtered rows.
func logPageLimit(c *gin.Context, page *common.PageInfo) int {
	if c.Query("count_only") == "true" {
		return 0
	}
	return page.GetPageSize()
}

// logFilterFromQuery reads the log search shared by the log list and the log
// export. Username and channel are read only for administrators.
func logFilterFromQuery(c *gin.Context, admin bool) (model.LogFilter, bool) {
	logType, _ := strconv.Atoi(c.Query("type"))
	startTimestamp, _ := strconv.ParseInt(c.Query("start_timestamp"), 10, 64)
	endTimestamp, _ := strconv.ParseInt(c.Query("end_timestamp"), 10, 64)
	filter := model.LogFilter{
		Type:           logType,
		StartTimestamp: startTimestamp,
		EndTimestamp:   endTimestamp,
		ModelName:      c.Query("model_name"),
		TokenName:      c.Query("token_name"),
		Group:          c.Query("group"),
		RequestId:      c.Query("request_id"),
	}
	if admin {
		filter.UpstreamRequestId = c.Query("upstream_request_id")
		if value := c.Query("status_code"); value != "" {
			status, err := strconv.Atoi(value)
			if err != nil || (status != 0 && (status < 100 || status > 599)) {
				c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Invalid HTTP status code"})
				return model.LogFilter{}, false
			}
			filter.StatusCode = status
		}
		filter.Username = c.Query("username")
		filter.Channel, _ = strconv.Atoi(c.Query("channel"))
	}
	return filter, true
}

// limitLogTimeRange returns the start of a log or dashboard search kept within
// the longest log time range. A missing start reaches back the whole range, and
// time after now does not count toward it.
func limitLogTimeRange(startTimestamp int64, endTimestamp int64) (int64, error) {
	maxRange := operation_setting.GetLogSetting().MaxRangeSeconds()
	end := common.GetTimestamp()
	if endTimestamp != 0 {
		end = min(end, endTimestamp)
	}
	if startTimestamp == 0 {
		return end - maxRange, nil
	}
	if end-startTimestamp > maxRange {
		return 0, common.NewMessage("The time range cannot exceed {{days}} days", map[string]any{"days": maxRange / (24 * 60 * 60)})
	}
	return startTimestamp, nil
}

func GetAllLogs(c *gin.Context) {
	pageInfo := common.GetPageQuery(c)
	filter, ok := logFilterFromQuery(c, true)
	if !ok {
		return
	}
	limit := logPageLimit(c, pageInfo)
	logs, total, err := model.GetAllLogs(filter, pageInfo.GetStartIdx(), limit)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if limit == 0 {
		common.ApiSuccess(c, gin.H{"total": total})
		return
	}
	if c.GetInt("role") < common.RoleRootUser {
		model.FormatAdminLogs(logs)
	} else {
		model.FormatRootLogs(logs)
	}
	enrichTaskUsageLogs(logs)
	pageInfo.SetTotal(int(total))
	pageInfo.SetItems(logs)
	common.ApiSuccess(c, pageInfo)
	return
}

func GetUserLogs(c *gin.Context) {
	pageInfo := common.GetPageQuery(c)
	filter, ok := logFilterFromQuery(c, false)
	if !ok {
		return
	}
	limit := logPageLimit(c, pageInfo)
	if c.GetInt("role") < common.RoleAdminUser {
		startTimestamp, err := limitLogTimeRange(filter.StartTimestamp, filter.EndTimestamp)
		if err != nil {
			common.ApiError(c, err)
			return
		}
		filter.StartTimestamp = startTimestamp
	}
	logs, total, err := model.GetUserLogs(c.GetInt("id"), filter, pageInfo.GetStartIdx(), limit)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if limit == 0 {
		common.ApiSuccess(c, gin.H{"total": total})
		return
	}
	sanitizeUserErrorLogs(c, logs)
	enrichTaskUsageLogs(logs)
	pageInfo.SetTotal(int(total))
	pageInfo.SetItems(logs)
	common.ApiSuccess(c, pageInfo)
	return
}

// ExportAllLogs streams every user's logs matching the search.
func ExportAllLogs(c *gin.Context) {
	exportLogs(c, true)
}

// ExportUserLogs streams the caller's own logs matching the search.
func ExportUserLogs(c *gin.Context) {
	exportLogs(c, false)
}

// exportLogs writes one JSON log per line, newest first, and ends with an API
// response object: success with the log count, or the failure. Each user runs
// one export at a time, and every export stays within the longest log time
// range.
func exportLogs(c *gin.Context, all bool) {
	filter, valid := logFilterFromQuery(c, all)
	if !valid {
		return
	}
	release := beginLogExport(c, &filter.StartTimestamp, filter.EndTimestamp)
	if release == nil {
		return
	}
	defer release()
	userId := c.GetInt("id")
	var err error
	c.Header("Content-Type", "application/x-ndjson; charset=utf-8")
	c.Header("Cache-Control", "no-store")
	c.Header("X-Accel-Buffering", "no")
	c.Status(http.StatusOK)

	limit := min(quickExportMaxRows, model.GetLogExportMaxRows())
	count, bytesWritten := 0, 0
	tooLarge := common.NewMessage("Too many logs for quick export. Narrow your filters or use the background export.")
	writeLog := func(log *model.Log) error {
		if count >= limit {
			return tooLarge
		}
		if !all && log.Type == model.LogTypeError {
			sanitizeUserErrorLogs(c, []*model.Log{log})
		}
		line, err := common.Marshal(log)
		if err != nil {
			return err
		}
		bytesWritten += len(line) + 1
		if bytesWritten > 32<<20 {
			return tooLarge
		}
		if _, err := c.Writer.Write(append(line, '\n')); err != nil {
			return err
		}
		count++
		return nil
	}
	ctx := c.Request.Context()
	if all {
		err = model.StreamAllLogs(ctx, filter, c.GetInt("role"), writeLog)
	} else {
		err = model.StreamUserLogs(ctx, userId, filter, writeLog)
	}
	if ctx.Err() != nil {
		return
	}
	// The status is already sent, so the result object becomes the last line.
	if errors.Is(err, tooLarge) {
		common.ApiError(c, tooLarge)
		return
	}
	if err != nil {
		common.SysError(common.LogText("failed to export logs: %s", err.Error()))
		common.ApiErrorT(c, "Failed to export logs")
		return
	}
	common.ApiSuccess(c, gin.H{"count": count})
}

// Deprecated: SearchAllLogs 已废弃，前端未使用该接口。
func SearchAllLogs(c *gin.Context) {
	common.ApiErrorT(c, "This API is deprecated")
}

// Deprecated: SearchUserLogs 已废弃，前端未使用该接口。
func SearchUserLogs(c *gin.Context) {
	common.ApiErrorT(c, "This API is deprecated")
}

func GetLogByKey(c *gin.Context) {
	tokenId := c.GetInt("token_id")
	if tokenId == 0 {
		common.ApiErrorI18n(c, i18n.MsgTokenInvalid)
		return
	}
	logs, err := model.GetLogByTokenId(tokenId)
	if err != nil {
		c.JSON(200, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	sanitizeUserErrorLogs(c, logs)
	enrichTaskUsageLogs(logs)
	c.JSON(200, gin.H{
		"success": true,
		"message": "",
		"data":    logs,
	})
}

func enrichTaskUsageLogs(logs []*model.Log) {
	if err := service.EnrichTaskUsageLogs(logs); err != nil {
		common.SysError("failed to enrich task usage logs: " + err.Error())
	}
}

func sanitizeUserErrorLogs(c *gin.Context, logs []*model.Log) {
	if !service.ShouldHideErrorDetails(c) {
		return
	}
	for _, logItem := range logs {
		if logItem.Type != model.LogTypeError {
			continue
		}
		logItem.Content = service.PublicErrorMessage(logItem.RequestId)
		logItem.UpstreamRequestId = ""
		other, _ := common.StrToMap(logItem.Other)
		delete(other, "content_parts")
		delete(other, "error_type")
		delete(other, "error_code")
		delete(other, "channel_id")
		delete(other, "channel_name")
		delete(other, "channel_type")
		logItem.Other = common.MapToJsonStr(other)
	}
}

func GetUserChannelStats(c *gin.Context) {
	username := strings.TrimSpace(c.Query("username"))
	if username == "" {
		common.ApiError(c, errors.New("username is required"))
		return
	}
	startTimestamp, _ := strconv.ParseInt(c.Query("start_timestamp"), 10, 64)
	endTimestamp, _ := strconv.ParseInt(c.Query("end_timestamp"), 10, 64)
	stats, err := model.GetUserChannelStats(username, startTimestamp, endTimestamp)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    stats,
	})
}

func GetLogsStat(c *gin.Context) {
	logType, _ := strconv.Atoi(c.Query("type"))
	startTimestamp, _ := strconv.ParseInt(c.Query("start_timestamp"), 10, 64)
	endTimestamp, _ := strconv.ParseInt(c.Query("end_timestamp"), 10, 64)
	tokenName := c.Query("token_name")
	username := c.Query("username")
	modelName := c.Query("model_name")
	channel, _ := strconv.Atoi(c.Query("channel"))
	group := c.Query("group")
	stat, err := model.SumUsedQuota(logType, startTimestamp, endTimestamp, modelName, username, tokenName, channel, group)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	//tokenNum := model.SumUsedToken(logType, startTimestamp, endTimestamp, modelName, username, "")
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data": gin.H{
			"quota": stat.Quota,
			"rpm":   stat.Rpm,
			"tpm":   stat.Tpm,
		},
	})
	return
}

func GetLogsSelfStat(c *gin.Context) {
	username := c.GetString("username")
	logType, _ := strconv.Atoi(c.Query("type"))
	startTimestamp, _ := strconv.ParseInt(c.Query("start_timestamp"), 10, 64)
	endTimestamp, _ := strconv.ParseInt(c.Query("end_timestamp"), 10, 64)
	if c.GetInt("role") < common.RoleAdminUser {
		var err error
		if startTimestamp, err = limitLogTimeRange(startTimestamp, endTimestamp); err != nil {
			common.ApiError(c, err)
			return
		}
	}
	tokenName := c.Query("token_name")
	modelName := c.Query("model_name")
	channel, _ := strconv.Atoi(c.Query("channel"))
	group := c.Query("group")
	quotaNum, err := model.SumUsedQuota(logType, startTimestamp, endTimestamp, modelName, username, tokenName, channel, group)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	//tokenNum := model.SumUsedToken(logType, startTimestamp, endTimestamp, modelName, username, tokenName)
	c.JSON(200, gin.H{
		"success": true,
		"message": "",
		"data": gin.H{
			"quota": quotaNum.Quota,
			"rpm":   quotaNum.Rpm,
			"tpm":   quotaNum.Tpm,
			//"token": tokenNum,
		},
	})
	return
}
