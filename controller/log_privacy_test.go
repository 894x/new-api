package controller

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/clickhouse"
	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

func TestSanitizeUserErrorLogsHidesProviderDetails(t *testing.T) {
	original := operation_setting.GetErrorSetting().HideErrorDetails
	operation_setting.UpdateHideErrorDetails(true)
	t.Cleanup(func() {
		operation_setting.UpdateHideErrorDetails(original)
	})

	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Set("role", common.RoleCommonUser)
	logs := []*model.Log{
		{
			Type:              model.LogTypeError,
			Content:           "status_code=500, xunfei response error",
			RequestId:         "request-log",
			UpstreamRequestId: "upstream-secret",
			Other: common.MapToJsonStr(map[string]any{
				"error_code":   "11200",
				"channel_name": "from xunfei",
				"status_code":  500,
			}),
		},
	}

	sanitizeUserErrorLogs(c, logs)

	assert.Contains(t, logs[0].Content, "request-log")
	assert.NotContains(t, logs[0].Content, "xunfei")
	assert.Empty(t, logs[0].UpstreamRequestId)
	other, err := common.StrToMap(logs[0].Other)
	require.NoError(t, err)
	assert.NotContains(t, other, "error_code")
	assert.NotContains(t, other, "channel_name")
	assert.EqualValues(t, 500, other["status_code"])
}

func TestSanitizeUserErrorLogsKeepsAdministratorDetails(t *testing.T) {
	original := operation_setting.GetErrorSetting().HideErrorDetails
	operation_setting.UpdateHideErrorDetails(true)
	t.Cleanup(func() {
		operation_setting.UpdateHideErrorDetails(original)
	})

	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Set("role", common.RoleAdminUser)
	logs := []*model.Log{{
		Type:              model.LogTypeError,
		Content:           "full upstream error",
		UpstreamRequestId: "upstream-request",
	}}

	sanitizeUserErrorLogs(c, logs)

	assert.Equal(t, "full upstream error", logs[0].Content)
	assert.Equal(t, "upstream-request", logs[0].UpstreamRequestId)
}

func openUsageLogDatabase(t *testing.T) (*gorm.DB, common.DatabaseType) {
	t.Helper()
	logDB, logDialect := openTaskDialectDatabase(t, &model.Log{})
	if dsn := os.Getenv("TEST_TASK_LOG_CLICKHOUSE_DSN"); dsn != "" {
		var err error
		logDB, err = gorm.Open(clickhouse.Open(dsn), &gorm.Config{NamingStrategy: schema.NamingStrategy{TablePrefix: fmt.Sprintf("statusfilter_%d_", time.Now().UnixNano())}})
		require.NoError(t, err)
		sqlDB, err := logDB.DB()
		require.NoError(t, err)
		t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
		require.NoError(t, logDB.Set("gorm:table_options", "ENGINE=MergeTree() ORDER BY (created_at, request_id)").AutoMigrate(&model.Log{}))
		t.Cleanup(func() { require.NoError(t, logDB.Migrator().DropTable(&model.Log{})) })
		logDialect = common.DatabaseTypeClickHouse
		var version string
		require.NoError(t, logDB.Raw("SELECT version()").Scan(&version).Error)
		t.Logf("log database: clickhouse %s", version)
	}
	return logDB, logDialect
}

func TestGetAllLogsStatusCodeFilter(t *testing.T) {
	logDB, logDialect := openUsageLogDatabase(t)
	// Keep the primary database on SQLite to verify log-database dialect selection.
	mainDB, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	mainSQLDB, err := mainDB.DB()
	require.NoError(t, err)
	mainSQLDB.SetMaxOpenConns(1)
	t.Cleanup(func() { require.NoError(t, mainSQLDB.Close()) })
	require.NoError(t, mainDB.Exec("CREATE TABLE channels (id INTEGER PRIMARY KEY, name TEXT)").Error)
	require.NoError(t, mainDB.Exec("INSERT INTO channels (id, name) VALUES (7, 'test-channel')").Error)
	statement := &gorm.Statement{DB: logDB}
	require.NoError(t, statement.Parse(&model.Log{}))
	previousDB, previousLogDB := model.DB, model.LOG_DB
	previousMain, previousLog := common.MainDatabaseType(), common.LogDatabaseType()
	previousMemoryCache := common.MemoryCacheEnabled
	model.DB, model.LOG_DB = mainDB, logDB.Table(statement.Schema.Table+" AS logs").Session(&gorm.Session{})
	common.SetDatabaseTypes(common.DatabaseTypeSQLite, logDialect)
	common.MemoryCacheEnabled = false
	t.Cleanup(func() {
		model.DB, model.LOG_DB = previousDB, previousLogDB
		common.SetDatabaseTypes(previousMain, previousLog)
		common.MemoryCacheEnabled = previousMemoryCache
	})

	rows := []model.Log{
		{RequestId: "numeric", Other: `{"status_code":429,"client_status_code":200}`},
		{RequestId: "string", Other: `{ "status_code" : "429" }`},
		{RequestId: "other-status", Other: `{"status_code":500,"admin_info":{"status_code":429}}`},
		{RequestId: "missing", Other: `{"client_status_code":429,"admin_info":{"status_code":429}}`},
		{RequestId: "empty", Type: model.LogTypeConsume},
		{RequestId: "whitespace", Other: " "},
		{RequestId: "null", Other: `{"status_code":null}`},
		{RequestId: "longer", Other: `{"status_code":4290}`},
		{RequestId: "recorded-ok", Type: model.LogTypeConsume, Other: `{"status_code":200}`},
		{RequestId: "other-user", Username: "bob", Other: `{"status_code":429}`},
		{RequestId: "other-model", ModelName: "model-b", Other: `{"status_code":429}`},
		{RequestId: "non-error", Type: model.LogTypeConsume, Other: `{"status_code":429}`},
		{RequestId: "nested-string", Other: `{"detail":"{\"status_code\":429}"}`},
		{RequestId: "boolean", Other: `{"status_code":true}`},
	}
	allRequestIDs := make([]string, len(rows))
	for i := range rows {
		rows[i].CreatedAt = int64(100 + i)
		rows[i].ChannelId = 7
		rows[i].TokenName = "key"
		rows[i].UpstreamRequestId = "up-" + rows[i].RequestId
		if rows[i].Type == 0 {
			rows[i].Type = model.LogTypeError
		}
		if rows[i].Username == "" {
			rows[i].Username = "alice"
		}
		if rows[i].ModelName == "" {
			rows[i].ModelName = "model-a"
		}
		allRequestIDs[len(rows)-1-i] = rows[i].RequestId
	}
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(func(c *gin.Context) { c.Set("role", common.RoleAdminUser) })
	router.GET("/api/log/", GetAllLogs)
	router.GET("/api/log/status_codes", GetLogStatusCodes)
	router.GET("/api/log/status_code_stats", GetLogStatusCodeStats)
	t.Run("default choices work without any history", func(t *testing.T) {
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/log/status_codes", nil))
		require.Equal(t, http.StatusOK, recorder.Code)
		var response struct {
			Success bool  `json:"success"`
			Data    []int `json:"data"`
		}
		require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
		assert.True(t, response.Success, recorder.Body.String())
		assert.Contains(t, response.Data, 200)
		assert.Contains(t, response.Data, 429)
	})
	require.NoError(t, logDB.Create(&rows).Error)
	const filters = "username=alice&model_name=model-a&token_name=key&channel=7&start_timestamp=100&end_timestamp=200"
	for _, tc := range []struct {
		name  string
		query string
		total int
		want  []string
	}{
		{name: "omitted", query: "page_size=100", total: len(rows), want: allRequestIDs},
		{name: "zero", query: "status_code=0&page_size=100", total: len(rows), want: allRequestIDs},
		{name: "empty", query: "status_code=&page_size=100", total: len(rows), want: allRequestIDs},
		{name: "first page", query: "status_code=429&page_size=2", total: 5, want: []string{"non-error", "other-model"}},
		{name: "second page", query: "status_code=429&page_size=2&p=2", total: 5, want: []string{"other-user", "string"}},
		{name: "last page", query: "status_code=429&page_size=2&p=3", total: 5, want: []string{"numeric"}},
		{name: "combined filters", query: filters + "&status_code=429", total: 3, want: []string{"non-error", "string", "numeric"}},
		{name: "error type", query: filters + "&status_code=429&type=5", total: 2, want: []string{"string", "numeric"}},
		{name: "explicit wildcard", query: "status_code=429&username=alice&model_name=model-%25", total: 4, want: []string{"non-error", "other-model", "string", "numeric"}},
		{name: "request IDs", query: "status_code=429&request_id=numeric&upstream_request_id=up-numeric", total: 1, want: []string{"numeric"}},
		{name: "recorded success only", query: "status_code=200", total: 1, want: []string{"recorded-ok"}},
		{name: "other status", query: "status_code=500", total: 1, want: []string{"other-status"}},
		{name: "no matches", query: "status_code=499", total: 0, want: []string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/log/?"+tc.query, nil))
			require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
			var response struct {
				Success bool   `json:"success"`
				Message string `json:"message"`
				Data    struct {
					Total int         `json:"total"`
					Items []model.Log `json:"items"`
				} `json:"data"`
			}
			require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
			require.True(t, response.Success, response.Message)
			assert.Equal(t, tc.total, response.Data.Total)
			requestIDs := make([]string, len(response.Data.Items))
			for i, item := range response.Data.Items {
				requestIDs[i] = item.RequestId
				assert.Equal(t, "test-channel", item.ChannelName)
			}
			assert.Equal(t, tc.want, requestIDs)
		})
	}
	for _, value := range []string{"abc", "99", "600", "-1", "4xx", "429,500", "9999999999999999999999"} {
		t.Run("invalid/"+value, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/log/?status_code="+value, nil))
			assert.Equal(t, http.StatusBadRequest, recorder.Code)
			assert.JSONEq(t, `{"success":false,"message":"Invalid HTTP status code"}`, recorder.Body.String())
		})
	}
	t.Run("configured choices are independent of recorded status and dashboard totals", func(t *testing.T) {
		require.NoError(t, mainDB.AutoMigrate(&model.Option{}))
		common.OptionMapRWMutex.Lock()
		previous := common.OptionMap
		common.OptionMap = make(map[string]string)
		common.OptionMapRWMutex.Unlock()
		t.Cleanup(func() {
			common.OptionMapRWMutex.Lock()
			common.OptionMap = previous
			common.OptionMapRWMutex.Unlock()
		})
		for _, tc := range []struct {
			rules string
			want  []int
		}{
			{"429，200,418-419,429", []int{200, 418, 419, 429}},
			{"", []int{}},
		} {
			require.NoError(t, model.UpdateOption(model.LogFilterStatusCodesKey, tc.rules))
			require.Error(t, model.UpdateOption(model.LogFilterStatusCodesKey, "600"))

			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/log/status_codes?status_code=429&type=5&page_size=1&username=nobody", nil))
			require.Equal(t, http.StatusOK, recorder.Code)
			var response struct {
				Success bool  `json:"success"`
				Data    []int `json:"data"`
			}
			require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
			require.True(t, response.Success, recorder.Body.String())
			assert.Equal(t, tc.want, response.Data)
		}
	})
	require.NoError(t, logDB.Create(&model.Log{CreatedAt: 200, RequestId: "new-status", Type: model.LogTypeError, Other: `{"status_code":503}`}).Error)
	t.Run("dashboard distribution counts log records within the requested scope", func(t *testing.T) {
		// Non-HTTP activity must not turn into missing HTTP responses.
		require.NoError(t, logDB.Create(&[]model.Log{
			{CreatedAt: 110, RequestId: "system-activity", Type: model.LogTypeSystem, Other: `{"status_code":429}`},
			{CreatedAt: 110, RequestId: "topup-activity", Type: model.LogTypeTopup},
		}).Error)
		for _, tc := range []struct {
			name  string
			query string
			want  model.LogStatusCodeStats
		}{
			{name: "all recorded and unrecorded statuses", query: "start_timestamp=100&end_timestamp=113", want: model.LogStatusCodeStats{Items: []model.LogStatusCodeCount{{StatusCode: 200, Count: 1}, {StatusCode: 429, Count: 5}, {StatusCode: 500, Count: 1}}, Total: 14, Recorded: 7, Unrecorded: 7}},
			{name: "exact user", query: "start_timestamp=100&end_timestamp=113&username=alice", want: model.LogStatusCodeStats{Items: []model.LogStatusCodeCount{{StatusCode: 200, Count: 1}, {StatusCode: 429, Count: 4}, {StatusCode: 500, Count: 1}}, Total: 13, Recorded: 6, Unrecorded: 7}},
			{name: "explicit user wildcard", query: "start_timestamp=100&end_timestamp=101&username=al%25", want: model.LogStatusCodeStats{Items: []model.LogStatusCodeCount{{StatusCode: 429, Count: 2}}, Total: 2, Recorded: 2}},
			{name: "inclusive time bounds", query: "start_timestamp=108&end_timestamp=108", want: model.LogStatusCodeStats{Items: []model.LogStatusCodeCount{{StatusCode: 200, Count: 1}}, Total: 1, Recorded: 1}},
			{name: "empty user scope", query: "start_timestamp=100&end_timestamp=113&username=ali", want: model.LogStatusCodeStats{Items: []model.LogStatusCodeCount{}}},
			{name: "new records enter the distribution", query: "start_timestamp=200&end_timestamp=200", want: model.LogStatusCodeStats{Items: []model.LogStatusCodeCount{{StatusCode: 503, Count: 1}}, Total: 1, Recorded: 1}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				recorder := httptest.NewRecorder()
				router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/log/status_code_stats?"+tc.query, nil))
				require.Equal(t, http.StatusOK, recorder.Code)
				var response struct {
					Success bool                     `json:"success"`
					Data    model.LogStatusCodeStats `json:"data"`
				}
				require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
				require.True(t, response.Success, recorder.Body.String())
				assert.Equal(t, tc.want, response.Data)
			})
		}
		for _, query := range []string{"", "start_timestamp=abc&end_timestamp=200", "start_timestamp=0&end_timestamp=200", "start_timestamp=200&end_timestamp=100", "start_timestamp=100&end_timestamp=9999999999999999999999"} {
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/log/status_code_stats?"+query, nil))
			assert.Equal(t, http.StatusBadRequest, recorder.Code, query)
		}
	})
}

func TestUsageLogPaginationAndTotals(t *testing.T) {
	db, dialect := openTaskDialectDatabase(t)
	t.Cleanup(func() { require.NoError(t, db.Migrator().DropTable(&model.Log{}, &model.LogStatusBackfillState{})) })
	for range 2 {
		require.NoError(t, model.MigrateLogStatus(db))
	}
	statement := &gorm.Statement{DB: db}
	require.NoError(t, statement.Parse(&model.Log{}))
	oldLogs, oldDialect := model.LOG_DB, common.LogDatabaseType()
	model.LOG_DB = db.Table(statement.Schema.Table + " AS logs").Session(&gorm.Session{})
	common.SetLogDatabaseType(dialect)
	t.Cleanup(func() { model.LOG_DB = oldLogs; common.SetLogDatabaseType(oldDialect) })

	require.NoError(t, db.Create(&[]model.Log{
		{UserId: 1, Username: "alice", CreatedAt: 102, Type: model.LogTypeConsume, RequestId: "late", Quota: 7},
		{UserId: 1, Username: "alice", CreatedAt: 100, Type: model.LogTypeConsume, RequestId: "early", Quota: 5},
		{UserId: 2, Username: "bob", CreatedAt: 101, Type: model.LogTypeConsume, RequestId: "other", Quota: 11},
		{UserId: 1, Username: "alice", CreatedAt: 102, Type: model.LogTypeError, RequestId: "error", Quota: 17},
		{UserId: 1, Username: "alice", CreatedAt: 103, Type: model.LogTypeConsume, RequestId: "outside", Quota: 23},
	}).Error)
	for offset, want := range []string{"error", "early", "late"} {
		rows, total, err := model.GetUserLogs(1, model.LogFilter{StartTimestamp: 100, EndTimestamp: 102}, offset, 1)
		require.NoError(t, err)
		require.Len(t, rows, 1)
		assert.Equal(t, int64(3), total)
		assert.Equal(t, want, rows[0].RequestId)
		assert.Equal(t, offset+1, rows[0].Id)
	}
	rows, total, err := model.GetAllLogs(model.LogFilter{StartTimestamp: 100, EndTimestamp: 102, Username: "alice"}, 1, 1)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, int64(3), total)
	assert.Equal(t, "late", rows[0].RequestId)
	stats, err := model.SumUsedQuota(0, 100, 102, "", "alice", "", 0, "")
	require.NoError(t, err)
	assert.Equal(t, model.Stat{Quota: 12}, stats)

	const day = int64(86400)
	entries := []model.Log{
		{CreatedAt: day - 1, Type: model.LogTypeConsume, Quota: 3},
		{CreatedAt: day, Type: model.LogTypeConsume, Quota: 5},
		{CreatedAt: day + 1, Type: model.LogTypeError, Quota: 99},
		{CreatedAt: 3 * day, Type: model.LogTypeConsume, Quota: 11},
		{CreatedAt: 3*day + 1, Type: model.LogTypeConsume, Quota: 99},
	}
	require.NoError(t, db.Create(&entries).Error)
	checkQuota := func(want int) {
		t.Helper()
		stats, err := model.SumUsedQuota(0, day-1, 3*day, "", "", "", 0, "")
		require.NoError(t, err)
		assert.Equal(t, model.Stat{Quota: want}, stats)
	}
	checkQuota(19)
	checkQuota(19)
	if dialect == common.DatabaseTypeSQLite {
		var cached int64
		require.NoError(t, db.Table(db.NamingStrategy.TableName("LogQuotaDay")).Count(&cached).Error)
		assert.Equal(t, int64(2), cached)
	}
	require.NoError(t, db.Create(&model.Log{CreatedAt: 2 * day, Type: model.LogTypeConsume, Quota: 13}).Error)
	checkQuota(32)
	require.NoError(t, db.Model(&entries[1]).Updates(map[string]any{"created_at": 2*day + 1, "quota": 7}).Error)
	checkQuota(34)
	require.NoError(t, db.Delete(&entries[1]).Error)
	checkQuota(27)
	stats, err = model.SumUsedQuota(0, day-1, 3*day, "", "alice", "", 0, "")
	require.NoError(t, err)
	assert.Zero(t, stats.Quota)

	// Live rates use the current minute even when viewing historical costs.
	now := time.Now().Unix()
	require.NoError(t, db.Create(&[]model.Log{
		{CreatedAt: now, Username: "alice", Type: model.LogTypeConsume, PromptTokens: 11, CompletionTokens: 7},
		{CreatedAt: now + 3600, Username: "alice", Type: model.LogTypeConsume, PromptTokens: 999},
		{CreatedAt: now, Username: "bob", Type: model.LogTypeConsume, PromptTokens: 999},
	}).Error)
	stats, err = model.SumUsedQuota(0, 100, 102, "", "alice", "", 0, "")
	require.NoError(t, err)
	assert.Equal(t, model.Stat{Quota: 12, Rpm: 1, Tpm: 18}, stats)
}

func TestLogStatusUpgradeAndBackfill(t *testing.T) {
	db, dialect := openTaskDialectDatabase(t)
	statement := &gorm.Statement{DB: db}
	require.NoError(t, statement.Parse(&model.Log{}))
	// The released schema has no numeric status column. Use the log database's
	// actual table name so this exercises the same migration as a separate DB.
	legacyDB := db.Table(statement.Schema.Table)
	require.NoError(t, legacyDB.AutoMigrate(&releasedGrossProfitLog{}))
	t.Cleanup(func() { require.NoError(t, db.Migrator().DropTable(&model.Log{}, &model.LogStatusBackfillState{})) })
	legacy := []releasedGrossProfitLog{
		{Id: 1, CreatedAt: 100, Type: model.LogTypeError, Username: "alice", Quota: 123, Other: `{"status_code":429,"client_status_code":200}`},
		{Id: 2, CreatedAt: 100, Type: model.LogTypeConsume, Username: "alice", Other: `{"quota_per_unit":500000}`},
		{Id: 3, CreatedAt: 101, Type: model.LogTypeError, Username: "bob", Other: `{"status_code":"503"}`},
		{Id: 4, CreatedAt: 101, Type: model.LogTypeError, Other: `{"status_code":429.0}`},
		{Id: 5, CreatedAt: 101, Type: model.LogTypeError, Other: `not-json`},
	}
	require.NoError(t, legacyDB.Create(&legacy).Error)
	previousDB, previousLogDB := model.DB, model.LOG_DB
	previousMain, previousLog := common.MainDatabaseType(), common.LogDatabaseType()
	model.DB, model.LOG_DB = db, db
	common.SetDatabaseTypes(dialect, dialect)
	t.Cleanup(func() {
		model.DB, model.LOG_DB = previousDB, previousLogDB
		common.SetDatabaseTypes(previousMain, previousLog)
	})
	require.NoError(t, model.MigrateLogStatus(db))
	require.NoError(t, model.MigrateLogStatus(db))
	for _, index := range []string{"idx_created_at_id", "idx_user_id_id", "idx_logs_request_id", "idx_log_status_time", "idx_log_name_time_id", "idx_log_user_time", "idx_log_type_time_quota"} {
		assert.True(t, db.Migrator().HasIndex(&model.Log{}, index), index)
	}
	require.Error(t, db.Create(&model.Log{Id: 1, RequestId: "duplicate"}).Error)
	model.LOG_DB = db.Table(statement.Schema.Table + " AS logs").Session(&gorm.Session{})

	t.Run("failed batch leaves both statuses and cursor retryable", func(t *testing.T) {
		require.NoError(t, db.Callback().Update().Before("gorm:update").Register("status-backfill-failure", func(tx *gorm.DB) {
			if tx.Statement.Table == statement.Schema.Table {
				tx.AddError(errors.New("status index unavailable"))
			}
		}))
		err := model.ReconcileLogStatusCodes(context.Background(), 2)
		require.NoError(t, db.Callback().Update().Remove("status-backfill-failure"))
		require.ErrorContains(t, err, "status index unavailable")
		var state model.LogStatusBackfillState
		require.NoError(t, db.First(&state).Error)
		assert.Zero(t, state.CursorID)
		var entry model.Log
		require.NoError(t, db.First(&entry, 1).Error)
		assert.Zero(t, entry.StatusCode)
	})

	for range 4 {
		require.NoError(t, model.ReconcileLogStatusCodes(context.Background(), 2))
	}
	var upgraded []model.Log
	require.NoError(t, db.Order("id ASC").Find(&upgraded).Error)
	require.Len(t, upgraded, len(legacy))
	assert.Equal(t, []int{429, 0, 503, 0, 0}, []int{upgraded[0].StatusCode, upgraded[1].StatusCode, upgraded[2].StatusCode, upgraded[3].StatusCode, upgraded[4].StatusCode})
	for i := range legacy {
		assert.Equal(t, legacy[i].Other, upgraded[i].Other)
		assert.Equal(t, legacy[i].Quota, upgraded[i].Quota)
	}
	stats, err := model.GetLogStatusCodeStats(context.Background(), 100, 101, "")
	require.NoError(t, err)
	assert.Equal(t, model.LogStatusCodeStats{Items: []model.LogStatusCodeCount{{StatusCode: 429, Count: 1}, {StatusCode: 503, Count: 1}}, Total: 5, Recorded: 2, Unrecorded: 3}, stats)

	// An old peer can still insert after the migration cursor. Only its explicit
	// status is copied; new statuses already written by this release stay intact.
	require.NoError(t, legacyDB.Create(&releasedGrossProfitLog{Id: 6, CreatedAt: 102, Type: model.LogTypeError, Other: `{"status_code":502}`}).Error)
	require.NoError(t, db.Create(&model.Log{Id: 7, CreatedAt: 102, Type: model.LogTypeConsume, StatusCode: 201}).Error)
	require.NoError(t, model.ReconcileLogStatusCodes(context.Background(), 2))
	require.NoError(t, model.ReconcileLogStatusCodes(context.Background(), 2))
	codes, err := model.GetLogStatusCodes(context.Background())
	require.NoError(t, err)
	assert.Equal(t, []int{201, 429, 502, 503}, codes)
	stats, err = model.GetLogStatusCodeStats(context.Background(), 102, 102, "")
	require.NoError(t, err)
	assert.Equal(t, model.LogStatusCodeStats{Items: []model.LogStatusCodeCount{{StatusCode: 201, Count: 1}, {StatusCode: 502, Count: 1}}, Total: 2, Recorded: 2}, stats)
}

func TestLogStatusClickHouseUpgrade(t *testing.T) {
	dsn := os.Getenv("TEST_TASK_LOG_CLICKHOUSE_DSN")
	if dsn == "" {
		t.Skip("TEST_TASK_LOG_CLICKHOUSE_DSN is not configured")
	}
	db, err := gorm.Open(clickhouse.Open(dsn), &gorm.Config{NamingStrategy: schema.NamingStrategy{TablePrefix: fmt.Sprintf("statusupgrade_%d_", time.Now().UnixNano())}})
	require.NoError(t, err)
	connection, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, connection.Close()) })
	statement := &gorm.Statement{DB: db}
	require.NoError(t, statement.Parse(&model.Log{}))
	legacy := db.Table(statement.Schema.Table)
	require.NoError(t, legacy.Set("gorm:table_options", "ENGINE=MergeTree() ORDER BY (created_at, request_id)").AutoMigrate(&releasedGrossProfitLog{}))
	t.Cleanup(func() { require.NoError(t, db.Migrator().DropTable(&model.Log{})) })
	require.NoError(t, legacy.Create(&[]releasedGrossProfitLog{
		{CreatedAt: 100, Type: model.LogTypeConsume, Other: `{"status_code":200}`},
		{CreatedAt: 101, Type: model.LogTypeError, Other: `{"status_code":"429"}`},
		{CreatedAt: 102, Type: model.LogTypeConsume},
		{CreatedAt: 103, Type: model.LogTypeError, Other: `not-json`},
		{CreatedAt: 104, Type: model.LogTypeError, Other: `{"status_code":429.0}`},
	}).Error)
	previousDB, previousType := model.LOG_DB, common.LogDatabaseType()
	model.LOG_DB = db.Table(statement.Schema.Table + " AS logs").Session(&gorm.Session{})
	common.SetLogDatabaseType(common.DatabaseTypeClickHouse)
	t.Cleanup(func() { model.LOG_DB = previousDB; common.SetLogDatabaseType(previousType) })
	require.NoError(t, model.MigrateLogStatus(db))
	require.NoError(t, model.MigrateLogStatus(db))
	var version string
	require.NoError(t, db.Raw("SELECT version()").Scan(&version).Error)
	t.Logf("log database: clickhouse %s", version)
	codes, err := model.GetLogStatusCodes(context.Background())
	require.NoError(t, err)
	assert.Equal(t, []int{200, 429}, codes)
	stats, err := model.GetLogStatusCodeStats(context.Background(), 100, 104, "")
	require.NoError(t, err)
	assert.Equal(t, model.LogStatusCodeStats{Items: []model.LogStatusCodeCount{{StatusCode: 200, Count: 1}, {StatusCode: 429, Count: 1}}, Total: 5, Recorded: 2, Unrecorded: 3}, stats)
	require.NoError(t, db.Create(&model.Log{CreatedAt: 105, Type: model.LogTypeError, Other: `{"status_code":503}`}).Error)
	codes, err = model.GetLogStatusCodes(context.Background())
	require.NoError(t, err)
	assert.Equal(t, []int{200, 429, 503}, codes)
}

func TestFilteredRequestMetrics(t *testing.T) {
	db, dialect := openUsageLogDatabase(t)
	oldDB, oldDialect := model.LOG_DB, common.LogDatabaseType()
	model.LOG_DB = db.Table(db.NamingStrategy.TableName("Log") + " AS logs").Session(&gorm.Session{})
	common.SetLogDatabaseType(dialect)
	t.Cleanup(func() { model.LOG_DB = oldDB; common.SetLogDatabaseType(oldDialect) })

	rows := []model.Log{
		{Type: model.LogTypeConsume, RequestId: "a", StatusCode: 200, PromptTokens: 100, CompletionTokens: 21, Quota: 40, IsStream: true, UseTime: 2, Other: `{"frt":1000,"cache_tokens":50,"admin_info":{"request_timing":{"first_response_at_ms":1000,"request_completed_at_ms":1500}}}`},
		{Type: model.LogTypeConsume, RequestId: "b", StatusCode: 200, PromptTokens: 20, CompletionTokens: 31, Quota: 60, IsStream: true, UseTime: 2, Other: `{"frt":500,"usage_semantic":"anthropic","cache_tokens":10,"cache_creation_tokens":8,"cache_creation_tokens_5m":3,"cache_creation_tokens_12h":5}`},
		{Type: model.LogTypeConsume, RequestId: "c", PromptTokens: 10, Other: `{"frt":200,"cache_tokens":0,"input_tokens_total":62,"cache_write_tokens":2}`},
		{Type: model.LogTypeError, RequestId: "a", StatusCode: 429, Quota: 200, Other: "bad JSON"},
		{Type: model.LogTypeError, StatusCode: 503},
		{Type: model.LogTypeTopup, Quota: 500},
		{Type: model.LogTypeConsume, UserId: 2, Quota: 99, ChannelId: 9, Other: `{"frt":-1}`},
		{Type: model.LogTypeConsume, CreatedAt: 103, Quota: 1000},
		{Type: model.LogTypeConsume, UserId: 2, ChannelId: 9, StatusCode: 200, IsStream: true, Other: `{"frt":100,"stream_status":{"status":"error"}}`},
		{Type: model.LogTypeConsume, UserId: 2, ChannelId: 9, StatusCode: 502, Other: `{"cache_tokens":200}`},
	}
	for i := range rows {
		if rows[i].CreatedAt == 0 {
			rows[i].CreatedAt = 100 + int64(i%3)
		}
		if rows[i].UserId == 0 {
			rows[i].UserId = 1
		}
		if rows[i].ChannelId == 0 {
			rows[i].ChannelId = 7
		}
		rows[i].Username = "alice"
		rows[i].Group = "team"
		rows[i].TokenName = "key"
		rows[i].ModelName = "model-a"
		rows[i].UpstreamRequestId = fmt.Sprintf("up-%d", i)
	}
	require.NoError(t, db.Create(&rows).Error)
	query := func(self bool, params string) map[string]any {
		t.Helper()
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodGet, "/stat?metrics=true&start_timestamp=100&end_timestamp=102&page_size=1"+params, nil)
		c.Set("id", 1)
		c.Set("username", "alice")
		if self {
			c.Set("role", common.RoleCommonUser)
			GetLogsSelfStat(c)
		} else {
			c.Set("role", common.RoleAdminUser)
			GetLogsStat(c)
		}
		require.Equal(t, http.StatusOK, rec.Code)
		var response struct {
			Success bool
			Data    map[string]any
		}
		require.NoError(t, common.Unmarshal(rec.Body.Bytes(), &response))
		require.True(t, response.Success, rec.Body.String())
		return response.Data
	}
	admin := query(false, "&username=ali%25&channel=7&group=team&token_name=key&model_name=model-a")
	assert.EqualValues(t, 100, admin["quota"])
	require.Contains(t, admin, "metrics")
	assert.Equal(t, admin, query(true, "&channel=9&username=bob&status_code=503&upstream_request_id=up-4"))
	metrics := admin["metrics"].(map[string]any)
	for key, want := range map[string]int{
		"request_count": 5, "failure_count": 2, "http_429": 1, "http_5xx": 1,
		"cache_read_tokens": 60, "cache_write_tokens": 10, "input_tokens": 200,
		"avg_ttft_ms": 750, "p50_ms": 500, "p90_ms": 1000, "p95_ms": 1000, "p99_ms": 1000,
		"avg_output_tps": 30, "ttft_samples": 2, "speed_samples": 2,
	} {
		assert.EqualValues(t, want, metrics[key], key)
	}
	for _, tc := range []struct {
		params                 string
		count, failures, quota int
	}{
		{"&type=5", 2, 2, 0},
		{"&type=1", 0, 0, 0},
		{"&status_code=429", 1, 1, 0},
		{"&request_id=a", 2, 1, 40},
		{"&upstream_request_id=up-1", 1, 0, 60},
		{"&group=other", 0, 0, 0},
		{"&channel=9", 3, 2, 99},
	} {
		data := query(false, tc.params)
		assert.EqualValues(t, tc.quota, data["quota"], tc.params)
		require.Contains(t, data, "metrics")
		m := data["metrics"].(map[string]any)
		assert.EqualValues(t, tc.count, m["request_count"], tc.params)
		assert.EqualValues(t, tc.failures, m["failure_count"], tc.params)
		if tc.params == "&channel=9" {
			assert.Nil(t, m["avg_ttft_ms"])
			assert.Nil(t, m["avg_output_tps"])
			assert.Zero(t, m["input_tokens"])
		}
	}
}
