package service

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"io"
	"math"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBuildUpstreamLogExportKeepsEveryChannelAttempt(t *testing.T) {
	previousExchangeRate := operation_setting.USDExchangeRate
	operation_setting.USDExchangeRate = 7.3
	t.Cleanup(func() { operation_setting.USDExchangeRate = previousExchangeRate })

	logs := []*model.Log{
		{
			Id:               1,
			CreatedAt:        1_700_000_001,
			Type:             model.LogTypeError,
			RequestId:        "req-1",
			ChannelId:        10,
			ChannelName:      "supplier-a",
			ModelName:        "client-model",
			PromptTokens:     999,
			CompletionTokens: 888,
			Quota:            777,
			Other: common.MapToJsonStr(map[string]any{
				"upstream_model_name":      "provider-model",
				"cache_tokens":             666,
				"cache_creation_tokens":    555,
				"cache_creation_tokens_5m": 444,
				"cache_creation_tokens_1h": 111,
				"group_ratio":              2.0,
				"model_ratio":              3.0,
			}),
		},
		{
			Id:                2,
			CreatedAt:         1_700_000_002,
			Type:              model.LogTypeConsume,
			RequestId:         "req-1",
			UpstreamRequestId: "upstream-2",
			ChannelId:         12,
			ChannelName:       "supplier-b",
			ModelName:         "client-model",
			PromptTokens:      120,
			CompletionTokens:  30,
			Quota:             1500,
			Other: common.MapToJsonStr(map[string]any{
				"cache_tokens":             20,
				"cache_creation_tokens":    35,
				"cache_creation_tokens_5m": 15,
				"cache_creation_tokens_1h": 20,
				"model_ratio":              2.0,
				"completion_ratio":         3.0,
				"cache_ratio":              0.5,
				"group_ratio":              1.5,
				"quota_per_unit":           500000.0,
				"upstream_model_name":      "provider-model",
			}),
		},
	}

	rows := BuildLogExportRows(LogExportViewUpstream, logs)

	require.Len(t, rows, 2)
	assert.Equal(t, "failed", rows[0].Status)
	assert.Equal(t, 10, rows[0].ChannelID)
	assert.Nil(t, rows[0].OriginalAmountUSD)
	assert.Nil(t, rows[0].ActualAmountCNY)
	assert.Zero(t, rows[0].InputTokens)
	assert.Zero(t, rows[0].CachedInputTokens)
	assert.Zero(t, rows[0].CacheCreationTokens)
	assert.Zero(t, rows[0].CacheCreationTokens5m)
	assert.Zero(t, rows[0].CacheCreationTokens1h)
	assert.Zero(t, rows[0].OutputTokens)
	assert.Nil(t, rows[0].GroupRatio)
	assert.Nil(t, rows[0].ModelRatio)
	assert.Equal(t, "success", rows[1].Status)
	assert.Equal(t, 12, rows[1].ChannelID)
	assert.Equal(t, 20, rows[1].CachedInputTokens)
	assert.Equal(t, 35, rows[1].CacheCreationTokens)
	assert.Equal(t, 15, rows[1].CacheCreationTokens5m)
	assert.Equal(t, 20, rows[1].CacheCreationTokens1h)
	require.NotNil(t, rows[1].OriginalAmountUSD)
	assert.InDelta(t, 0.002, *rows[1].OriginalAmountUSD, 0.0000001)
	require.NotNil(t, rows[1].ActualAmountCNY)
	assert.InDelta(t, 0.0219, *rows[1].ActualAmountCNY, 0.0000001)
}

func TestBuildLogExportRowsDoesNotUseCurrentQuotaPerUnitForHistoricalPrice(t *testing.T) {
	previousQuotaPerUnit := common.QuotaPerUnit
	common.QuotaPerUnit = 1
	t.Cleanup(func() { common.QuotaPerUnit = previousQuotaPerUnit })

	withoutSnapshot := &model.Log{
		Id:        1,
		Type:      model.LogTypeConsume,
		Quota:     1000,
		RequestId: "missing-snapshot",
		Other: common.MapToJsonStr(map[string]interface{}{
			"group_ratio": 1.0,
		}),
	}
	withSnapshot := &model.Log{
		Id:        2,
		Type:      model.LogTypeConsume,
		Quota:     1000,
		RequestId: "stored-snapshot",
		Other: common.MapToJsonStr(map[string]interface{}{
			"group_ratio":    1.0,
			"quota_per_unit": 500000.0,
		}),
	}

	rows := BuildLogExportRows(LogExportViewUpstream, []*model.Log{withoutSnapshot, withSnapshot})

	require.Len(t, rows, 2)
	assert.Nil(t, rows[0].OriginalAmountUSD)
	require.NotNil(t, rows[1].OriginalAmountUSD)
	assert.InDelta(t, 0.002, *rows[1].OriginalAmountUSD, 0.0000001)
}

func TestBuildUpstreamLogExportUsesActualUpstreamModelForSummary(t *testing.T) {
	logs := []*model.Log{
		{Id: 1, Type: model.LogTypeConsume, ChannelId: 10, ModelName: "client-model"},
		{Id: 2, Type: model.LogTypeConsume, ChannelId: 10, ModelName: "client-model", Other: common.MapToJsonStr(map[string]interface{}{"upstream_model_name": "mapped-model"})},
	}

	rows := BuildLogExportRows(LogExportViewUpstream, logs)
	summary := BuildLogExportSummary(LogExportViewUpstream, rows)

	require.Len(t, rows, 2)
	assert.Equal(t, "client-model", rows[0].UpstreamModelName)
	require.Len(t, summary, 2)
	assert.Equal(t, "client-model", summary[0].ModelName)
	assert.Equal(t, "mapped-model", summary[1].ModelName)
}

func TestBuildUpstreamLogExportDoesNotInventMissingErrorModel(t *testing.T) {
	logs := []*model.Log{
		{Id: 1, Type: model.LogTypeError, ChannelId: 10, ModelName: "client-model"},
		{Id: 2, Type: model.LogTypeError, ChannelId: 10, ModelName: "client-model", Other: common.MapToJsonStr(map[string]interface{}{"upstream_model_name": "mapped-model"})},
	}

	rows := BuildLogExportRows(LogExportViewUpstream, logs)

	require.Len(t, rows, 2)
	assert.Empty(t, rows[0].UpstreamModelName)
	assert.Equal(t, "mapped-model", rows[1].UpstreamModelName)
}

func TestBuildDownstreamLogExportKeepsOnlyTheFinalRequestResult(t *testing.T) {
	logs := []*model.Log{
		{Id: 1, CreatedAt: 10, Type: model.LogTypeError, RequestId: "req-success", ChannelId: 10, UpstreamRequestId: "hidden-1"},
		{Id: 2, CreatedAt: 11, Type: model.LogTypeConsume, RequestId: "req-success", UserId: 7, Username: "alice", ModelName: "gpt-x", PromptTokens: 10, CompletionTokens: 2},
		{Id: 3, CreatedAt: 12, Type: model.LogTypeError, RequestId: "req-failed", UserId: 8, Username: "bob", ChannelId: 12, UpstreamRequestId: "hidden-2", Content: "provider-secret-error"},
	}

	rows := BuildLogExportRows(LogExportViewDownstream, logs)

	require.Len(t, rows, 2)
	assert.Equal(t, "req-success", rows[0].RequestID)
	assert.Equal(t, "success", rows[0].Status)
	assert.Zero(t, rows[0].ChannelID)
	assert.Empty(t, rows[0].ChannelName)
	assert.Empty(t, rows[0].UpstreamRequestID)
	assert.Empty(t, rows[0].UpstreamModelName)
	assert.Equal(t, "req-failed", rows[1].RequestID)
	assert.Equal(t, "failed", rows[1].Status)
	assert.Zero(t, rows[1].ChannelID)
	assert.Empty(t, rows[1].ErrorMessage)
}

func TestBuildDownstreamLogExportDoesNotTreatViolationFeeAsSuccess(t *testing.T) {
	logs := []*model.Log{
		{Id: 1, CreatedAt: 10, Type: model.LogTypeError, RequestId: "req-1", UserId: 7, Username: "alice"},
		{
			Id:        2,
			CreatedAt: 11,
			Type:      model.LogTypeConsume,
			RequestId: "req-1",
			Quota:     500,
			Other: common.MapToJsonStr(map[string]interface{}{
				"violation_fee": true,
			}),
		},
	}

	rows := BuildLogExportRows(LogExportViewDownstream, logs)

	require.Len(t, rows, 1)
	assert.Equal(t, "failed", rows[0].Status)
}

func TestBuildDownstreamLogExportPrefersSuccessfulTerminalRecordWithinSameSecond(t *testing.T) {
	logs := []*model.Log{
		{Id: 1, CreatedAt: 10, Type: model.LogTypeConsume, RequestId: "req-1"},
		{Id: 2, CreatedAt: 10, Type: model.LogTypeError, RequestId: "req-1"},
	}

	rows := BuildLogExportRows(LogExportViewDownstream, logs)

	require.Len(t, rows, 1)
	assert.Equal(t, "success", rows[0].Status)
}

func TestBuildLogExportSummaryTotalsUsageAndKnownOriginalPrice(t *testing.T) {
	knownAmount := 0.12
	rows := []LogExportRow{
		{
			UserID: 7, Username: "alice", ChannelID: 10, ChannelName: "supplier-a",
			ModelName: "gpt-x", UpstreamModelName: "gpt-x", Status: "success",
			InputTokens: 100, CachedInputTokens: 40,
			CacheCreationTokens: 35, CacheCreationTokens5m: 15, CacheCreationTokens1h: 20,
			OutputTokens: 20, OriginalAmountUSD: &knownAmount,
		},
		{
			UserID: 7, Username: "alice", ChannelID: 10, ChannelName: "supplier-a",
			ModelName: "gpt-x", UpstreamModelName: "gpt-x", Status: "success",
			InputTokens: 10, CacheCreationTokens: 10, CacheCreationTokens5m: 10,
		},
		{
			UserID: 7, Username: "alice", ChannelID: 10, ChannelName: "supplier-a",
			ModelName: "gpt-x", UpstreamModelName: "gpt-x", Status: "failed",
			CacheCreationTokens: 99, CacheCreationTokens5m: 99, CacheCreationTokens1h: 99,
		},
	}

	summary := BuildLogExportSummary(LogExportViewUpstream, rows)

	require.Len(t, summary, 1)
	assert.Equal(t, 3, summary[0].RequestCount)
	assert.Equal(t, 2, summary[0].SuccessCount)
	assert.Equal(t, 1, summary[0].FailureCount)
	assert.Equal(t, 110, summary[0].InputTokens)
	assert.Equal(t, 40, summary[0].CachedInputTokens)
	assert.Equal(t, 45, summary[0].CacheCreationTokens)
	assert.Equal(t, 25, summary[0].CacheCreationTokens5m)
	assert.Equal(t, 20, summary[0].CacheCreationTokens1h)
	assert.Equal(t, 20, summary[0].OutputTokens)
	assert.Equal(t, 1, summary[0].PricedRequestCount)
	assert.Equal(t, 1, summary[0].UnpricedRequestCount)
	assert.InDelta(t, 0.12, summary[0].KnownOriginalAmountUSD, 0.0000001)

	for _, tc := range []struct {
		view   LogExportView
		header []string
		row    []string
	}{
		{
			view: LogExportViewUpstream,
			header: []string{
				"channel_id", "channel_name", "model_name", "request_count", "success_count", "failure_count",
				"input_tokens", "cached_input_tokens", "cache_creation_tokens", "cache_creation_tokens_5m", "cache_creation_tokens_1h",
				"output_tokens", "priced_success_count", "unpriced_success_count", "known_original_amount_usd",
			},
			row: []string{"10", "supplier-a", "gpt-x", "3", "2", "1", "110", "40", "45", "25", "20", "20", "1", "1", "0.12"},
		},
		{
			view: LogExportViewDownstream,
			header: []string{
				"user_id", "username", "model_name", "request_count", "success_count", "failure_count",
				"input_tokens", "cached_input_tokens", "cache_creation_tokens", "cache_creation_tokens_5m", "cache_creation_tokens_1h",
				"output_tokens", "priced_success_count", "unpriced_success_count", "known_original_amount_usd",
			},
			row: []string{"7", "alice", "gpt-x", "3", "2", "1", "110", "40", "45", "25", "20", "20", "1", "1", "0.12"},
		},
	} {
		var output bytes.Buffer
		require.NoError(t, WriteLogExportArchive(&output, tc.view, []string{"request_id"}, rows, BuildLogExportSummary(tc.view, rows)))
		archive, err := zip.NewReader(bytes.NewReader(output.Bytes()), int64(output.Len()))
		require.NoError(t, err)
		summaryFile, err := archive.Open(string(tc.view) + "-summary.csv")
		require.NoError(t, err)
		data, err := io.ReadAll(summaryFile)
		require.NoError(t, err)
		require.NoError(t, summaryFile.Close())
		records, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(string(data), "\uFEFF"))).ReadAll()
		require.NoError(t, err)
		assert.Equal(t, [][]string{tc.header, tc.row}, records)
	}
}

func TestWriteLogExportArchiveUsesSelectedFieldsAndSafeCSVCells(t *testing.T) {
	rows := []LogExportRow{
		{
			CreatedAt:   1_700_000_000,
			RequestID:   "=formula",
			ChannelID:   10,
			ChannelName: "supplier-a",
			Status:      "success",
		},
		{
			CreatedAt: 1_700_000_001,
			RequestID: "\t=hidden-formula",
			ChannelID: 11,
			Status:    "failed",
		},
	}
	summary := BuildLogExportSummary(LogExportViewUpstream, rows)
	var output bytes.Buffer

	err := WriteLogExportArchive(&output, LogExportViewUpstream, []string{"request_id", "channel_id", "status"}, rows, summary)

	require.NoError(t, err)
	reader, err := zip.NewReader(bytes.NewReader(output.Bytes()), int64(output.Len()))
	require.NoError(t, err)
	require.Len(t, reader.File, 2)
	detail, err := reader.File[0].Open()
	require.NoError(t, err)
	defer detail.Close()
	detailBytes, err := io.ReadAll(detail)
	require.NoError(t, err)
	assert.Equal(t, []byte{0xEF, 0xBB, 0xBF}, detailBytes[:3])
	assert.Contains(t, string(detailBytes), "request_id,channel_id,status")
	assert.Contains(t, string(detailBytes), "'=formula,10,success")
	assert.Contains(t, string(detailBytes), "'\t=hidden-formula,11,failed")
}

func TestValidateLogExportFieldsRejectsUpstreamDataInDownstreamExport(t *testing.T) {
	err := ValidateLogExportFields(LogExportViewDownstream, []string{"request_id", "channel_id"})

	require.Error(t, err)
	assert.Contains(t, err.Error(), "channel_id")

	err = ValidateLogExportFields(LogExportViewDownstream, []string{"request_id", "error_message"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "error_message")

	for _, view := range []LogExportView{LogExportViewUpstream, LogExportViewDownstream} {
		defaults := DefaultLogExportFields(view)
		require.NoError(t, ValidateLogExportFields(view, defaults))
		assert.Contains(t, defaults, "actual_amount_cny")
		assert.NotContains(t, defaults, "actual_amount_usd")
		cachedIdx := -1
		for i, field := range defaults {
			if field == "cached_input_tokens" {
				cachedIdx = i
				break
			}
		}
		require.NotEqual(t, -1, cachedIdx)
		require.GreaterOrEqual(t, len(defaults), cachedIdx+5)
		assert.Equal(t, []string{
			"cached_input_tokens",
			"cache_creation_tokens",
			"cache_creation_tokens_5m",
			"cache_creation_tokens_1h",
			"output_tokens",
		}, defaults[cachedIdx:cachedIdx+5])
	}

	downstreamDefaults := DefaultLogExportFields(LogExportViewDownstream)
	for _, forbidden := range []string{"channel_id", "channel_name", "upstream_request_id", "upstream_model_name", "error_message"} {
		assert.NotContains(t, downstreamDefaults, forbidden)
	}

	selfDefaults := DefaultLogExportFields(LogExportViewSelf)
	assert.Contains(t, selfDefaults, "actual_amount_cny")
	for _, forbidden := range []string{"actual_amount_usd", "cache_creation_tokens", "cache_creation_tokens_5m", "cache_creation_tokens_1h"} {
		assert.NotContains(t, selfDefaults, forbidden)
		require.Error(t, ValidateLogExportFields(LogExportViewSelf, []string{"request_id", forbidden}))
	}
	for _, view := range []LogExportView{LogExportViewUpstream, LogExportViewDownstream} {
		require.Error(t, ValidateLogExportFields(view, []string{"request_id", "actual_amount_usd"}))
	}
}

func TestLogExportActualAmountUsesRecordedChargeWithoutRemovingGroupRatio(t *testing.T) {
	previousQuotaPerUnit := common.QuotaPerUnit
	previousExchangeRate := operation_setting.USDExchangeRate
	generalSetting := operation_setting.GetGeneralSetting()
	previousGeneralSetting := *generalSetting
	common.QuotaPerUnit = 1
	operation_setting.USDExchangeRate = 7.3
	generalSetting.QuotaDisplayType = operation_setting.QuotaDisplayTypeUSD
	generalSetting.CustomCurrencyExchangeRate = 99
	t.Cleanup(func() {
		common.QuotaPerUnit = previousQuotaPerUnit
		operation_setting.USDExchangeRate = previousExchangeRate
		*generalSetting = previousGeneralSetting
	})

	tests := []struct {
		name         string
		kind         int
		quota        int
		exchangeRate float64
		displayType  string
		other        map[string]any
		originalUSD  string
		actualCNY    string
	}{
		{
			name: "direct USDExchangeRate when display currency is USD",
			kind: model.LogTypeConsume, quota: 100, exchangeRate: 7.3, displayType: operation_setting.QuotaDisplayTypeUSD,
			other: map[string]any{"quota_per_unit": 10, "group_ratio": 2}, originalUSD: "5", actualCNY: "73",
		},
		{
			name: "direct USDExchangeRate when display currency is custom",
			kind: model.LogTypeConsume, quota: 100, exchangeRate: 7.3, displayType: operation_setting.QuotaDisplayTypeCustom,
			other: map[string]any{"quota_per_unit": 10, "group_ratio": 2}, originalUSD: "5", actualCNY: "73",
		},
		{
			name: "discounted charge",
			kind: model.LogTypeConsume, quota: 1500, exchangeRate: 7.3, displayType: operation_setting.QuotaDisplayTypeUSD,
			other: map[string]any{"quota_per_unit": 500000, "group_ratio": 0.5}, originalUSD: "0.006", actualCNY: "0.0219",
		},
		{
			name: "missing group ratio",
			kind: model.LogTypeConsume, quota: 1000, exchangeRate: 7.3, displayType: operation_setting.QuotaDisplayTypeUSD,
			other: map[string]any{"quota_per_unit": 500000}, actualCNY: "0.0146",
		},
		{
			name: "free request",
			kind: model.LogTypeConsume, quota: 0, exchangeRate: 7.3, displayType: operation_setting.QuotaDisplayTypeUSD,
			other: map[string]any{"quota_per_unit": 500000, "group_ratio": 0}, actualCNY: "0",
		},
		{
			name: "different historical conversion",
			kind: model.LogTypeConsume, quota: 1250, exchangeRate: 7.3, displayType: operation_setting.QuotaDisplayTypeUSD,
			other: map[string]any{"quota_per_unit": 250000}, actualCNY: "0.0365",
		},
		{
			name: "small charge",
			kind: model.LogTypeConsume, quota: 1, exchangeRate: 7.3, displayType: operation_setting.QuotaDisplayTypeUSD,
			other: map[string]any{"quota_per_unit": 500000}, actualCNY: "0.0000146",
		},
		{
			name: "missing conversion snapshot",
			kind: model.LogTypeConsume, quota: 1000, exchangeRate: 7.3, displayType: operation_setting.QuotaDisplayTypeUSD,
			other: map[string]any{"group_ratio": 1},
		},
		{
			name: "zero conversion snapshot",
			kind: model.LogTypeConsume, quota: 1000, exchangeRate: 7.3, displayType: operation_setting.QuotaDisplayTypeUSD,
			other: map[string]any{"quota_per_unit": 0},
		},
		{
			name: "negative conversion snapshot",
			kind: model.LogTypeConsume, quota: 1000, exchangeRate: 7.3, displayType: operation_setting.QuotaDisplayTypeUSD,
			other: map[string]any{"quota_per_unit": -1},
		},
		{
			name: "invalid conversion snapshot",
			kind: model.LogTypeConsume, quota: 1000, exchangeRate: 7.3, displayType: operation_setting.QuotaDisplayTypeUSD,
			other: map[string]any{"quota_per_unit": "invalid"},
		},
		{
			name: "zero exchange rate leaves CNY blank while original USD remains",
			kind: model.LogTypeConsume, quota: 100, exchangeRate: 0, displayType: operation_setting.QuotaDisplayTypeCNY,
			other: map[string]any{"quota_per_unit": 10, "group_ratio": 2}, originalUSD: "5", actualCNY: "",
		},
		{
			name: "negative exchange rate leaves CNY blank while original USD remains",
			kind: model.LogTypeConsume, quota: 100, exchangeRate: -7.3, displayType: operation_setting.QuotaDisplayTypeCNY,
			other: map[string]any{"quota_per_unit": 10, "group_ratio": 2}, originalUSD: "5", actualCNY: "",
		},
		{
			name: "NaN exchange rate leaves CNY blank",
			kind: model.LogTypeConsume, quota: 100, exchangeRate: math.NaN(), displayType: operation_setting.QuotaDisplayTypeCNY,
			other: map[string]any{"quota_per_unit": 10, "group_ratio": 2}, originalUSD: "5", actualCNY: "",
		},
		{
			name: "Inf exchange rate leaves CNY blank",
			kind: model.LogTypeConsume, quota: 100, exchangeRate: math.Inf(1), displayType: operation_setting.QuotaDisplayTypeCNY,
			other: map[string]any{"quota_per_unit": 10, "group_ratio": 2}, originalUSD: "5", actualCNY: "",
		},
		{
			name: "failed attempt has no charge",
			kind: model.LogTypeError, quota: 1000, exchangeRate: 7.3, displayType: operation_setting.QuotaDisplayTypeUSD,
			other: map[string]any{"quota_per_unit": 500000},
		},
	}
	for _, view := range []LogExportView{LogExportViewUpstream, LogExportViewDownstream} {
		t.Run(string(view), func(t *testing.T) {
			for _, tc := range tests {
				t.Run(tc.name, func(t *testing.T) {
					operation_setting.USDExchangeRate = tc.exchangeRate
					generalSetting.QuotaDisplayType = tc.displayType
					logs := []*model.Log{{Id: 1, RequestId: "req-1", Type: tc.kind, Quota: tc.quota, Other: common.MapToJsonStr(tc.other)}}
					rows := BuildLogExportRows(view, logs)
					require.Len(t, rows, 1)
					var output bytes.Buffer
					err := WriteLogExportArchive(&output, view, []string{"request_id", "original_amount_usd", "actual_amount_cny"}, rows, BuildLogExportSummary(view, rows))
					require.NoError(t, err)
					archive, err := zip.NewReader(bytes.NewReader(output.Bytes()), int64(output.Len()))
					require.NoError(t, err)
					detail, err := archive.Open(string(view) + "-details.csv")
					require.NoError(t, err)
					defer detail.Close()
					data, err := io.ReadAll(detail)
					require.NoError(t, err)
					records, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(string(data), "\uFEFF"))).ReadAll()
					require.NoError(t, err)
					assert.Equal(t, [][]string{
						{"request_id", "original_amount_usd", "actual_amount_cny"},
						{"req-1", tc.originalUSD, tc.actualCNY},
					}, records)
				})
			}
		})
	}

	t.Run("self refund negative CNY and summary header", func(t *testing.T) {
		operation_setting.USDExchangeRate = 7.3
		generalSetting.QuotaDisplayType = operation_setting.QuotaDisplayTypeUSD
		selfLogs := []*model.Log{
			{Id: 1, CreatedAt: 1, RequestId: "req-1", Type: model.LogTypeConsume, ModelName: "gpt-x", Quota: 100, Other: `{"quota_per_unit":10}`},
			{Id: 2, CreatedAt: 2, RequestId: "req-1", Type: model.LogTypeRefund, ModelName: "gpt-x", Quota: 40, Other: `{"quota_per_unit":10}`},
		}
		rows := BuildLogExportRows(LogExportViewSelf, selfLogs)
		var output bytes.Buffer
		require.NoError(t, WriteLogExportArchive(&output, LogExportViewSelf, []string{"request_id", "consumption_type", "actual_amount_cny"}, rows, BuildLogExportSummary(LogExportViewSelf, rows)))
		archive, err := zip.NewReader(bytes.NewReader(output.Bytes()), int64(output.Len()))
		require.NoError(t, err)

		detailFile, err := archive.Open("self-details.csv")
		require.NoError(t, err)
		detailData, err := io.ReadAll(detailFile)
		require.NoError(t, err)
		require.NoError(t, detailFile.Close())
		detailRecords, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(string(detailData), "\uFEFF"))).ReadAll()
		require.NoError(t, err)
		assert.Equal(t, [][]string{
			{"request_id", "consumption_type", "actual_amount_cny"},
			{"req-1", "consumption", "73"},
			{"req-1", "refund", "-29.2"},
		}, detailRecords)

		summaryFile, err := archive.Open("self-summary.csv")
		require.NoError(t, err)
		summaryData, err := io.ReadAll(summaryFile)
		require.NoError(t, err)
		require.NoError(t, summaryFile.Close())
		summaryRecords, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(string(summaryData), "\uFEFF"))).ReadAll()
		require.NoError(t, err)
		assert.Equal(t, [][]string{
			{"model_name", "entry_count", "consumption_count", "violation_fee_count", "refund_count", "input_tokens", "cached_input_tokens", "output_tokens", "charged_quota", "known_actual_amount_cny", "unknown_amount_count"},
			{"gpt-x", "2", "1", "0", "1", "0", "0", "0", "60", "43.8", "0"},
		}, summaryRecords)
	})
}
