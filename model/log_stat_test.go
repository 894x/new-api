package model

import (
	"context"
	"crypto/rand"
	"os"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestMySQLChannelAnalyticsCancellationStopsBlockedStatement(t *testing.T) {
	dsn := os.Getenv("TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("TEST_MYSQL_DSN is not configured")
	}
	db, err := gorm.Open(mysql.Open(dsn), &gorm.Config{PrepareStmt: true})
	require.NoError(t, err)
	pool, err := db.DB()
	require.NoError(t, err)
	defer pool.Close()
	// One observer and one query slot. A private named lock avoids blocking
	// any application table or depending on a particular number of log rows.
	pool.SetMaxOpenConns(2)
	observer, err := pool.Conn(t.Context())
	require.NoError(t, err)
	defer observer.Close()
	lock := rand.Text()
	var acquired int
	require.NoError(t, observer.QueryRowContext(t.Context(), "SELECT GET_LOCK(?, 0)", lock).Scan(&acquired))
	require.Equal(t, 1, acquired)
	defer observer.ExecContext(context.Background(), "SELECT RELEASE_LOCK(?)", lock)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		var result []UserChannelStat
		query := db.WithContext(ctx).Table("(SELECT 1) AS fixture")
		done <- scanChannelAnalytics(query, "GET_LOCK('"+lock+"', 20) AS count", &result, true)
	}()
	active := func() int {
		var n int
		err := observer.QueryRowContext(t.Context(),
			"SELECT count(*) FROM information_schema.PROCESSLIST WHERE ID <> CONNECTION_ID() AND INFO LIKE ?",
			"%GET_LOCK('"+lock+"'%").Scan(&n)
		if err != nil {
			return -1
		}
		return n
	}
	require.Eventually(t, func() bool { return active() == 1 }, 3*time.Second, 20*time.Millisecond)
	cancel()
	require.ErrorIs(t, <-done, context.Canceled)
	require.Eventually(t, func() bool { return active() == 0 }, 3*time.Second, 20*time.Millisecond)
}

func TestSumUsedQuotaPreservesTotalsAndRateFilters(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
	previousLogDB, previousType, previousGroup := LOG_DB, common.LogDatabaseType(), logGroupCol
	LOG_DB = db
	common.SetLogDatabaseType(common.DatabaseTypeSQLite)
	logGroupCol = "`group`"
	t.Cleanup(func() {
		LOG_DB, logGroupCol = previousLogDB, previousGroup
		common.SetLogDatabaseType(previousType)
	})
	require.NoError(t, db.AutoMigrate(&Log{}))
	now := time.Now().Unix()
	rows := []Log{
		{CreatedAt: now - 120, Type: LogTypeConsume, Username: "alice", TokenName: "key", ChannelId: 7, Group: "team", ModelName: "custom-one", Quota: 40, PromptTokens: 10, CompletionTokens: 5},
		{CreatedAt: now - 5, Type: LogTypeConsume, Username: "alice", TokenName: "key", ChannelId: 7, Group: "team", ModelName: "custom-one", Quota: 60, PromptTokens: 20, CompletionTokens: 7},
		{CreatedAt: now - 5, Type: LogTypeConsume, Username: "alice", TokenName: "key", ChannelId: 7, Group: "team", ModelName: "custom-two", Quota: 90, PromptTokens: 30, CompletionTokens: 8},
		{CreatedAt: now - 5, Type: LogTypeConsume, Username: "bob", TokenName: "key", ChannelId: 7, Group: "team", ModelName: "custom-one", Quota: 9000, PromptTokens: 9000},
		{CreatedAt: now - 5, Type: LogTypeTopup, Username: "alice", TokenName: "key", ChannelId: 7, Group: "team", ModelName: "custom-one", Quota: 8000, PromptTokens: 8000},
		{CreatedAt: now - 120, Type: LogTypeConsume, Username: "alice", TokenName: "key", ChannelId: 7, Group: "team", ModelName: "archive-model", Quota: 123, PromptTokens: 50},
	}
	require.NoError(t, db.Create(&rows).Error)
	for _, tc := range []struct {
		name  string
		model string
		end   int64
		want  Stat
	}{
		{name: "exact model", model: "custom-one", end: now, want: Stat{Quota: 100, Rpm: 1, Tpm: 27}},
		{name: "explicit wildcard", model: "custom-%", end: now, want: Stat{Quota: 190, Rpm: 2, Tpm: 65}},
		{name: "historical total with live rate", model: "custom-one", end: now - 90, want: Stat{Quota: 40, Rpm: 1, Tpm: 27}},
		{name: "total survives empty rate window", model: "archive-model", end: now, want: Stat{Quota: 123}},
		{name: "no matching usage", model: "missing", end: now, want: Stat{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stat, err := SumUsedQuota(LogTypeConsume, now-300, tc.end, tc.model, "alice", "key", 7, "team")
			require.NoError(t, err)
			assert.Equal(t, tc.want, stat)
		})
	}
}

func TestGetUserChannelStatsAggregatesAndLiveRates(t *testing.T) {
	for _, dialect := range []struct {
		name         string
		databaseType common.DatabaseType
		env          string
		open         func(string) gorm.Dialector
	}{
		{"sqlite", common.DatabaseTypeSQLite, "", func(dsn string) gorm.Dialector { return sqlite.Open(dsn) }},
		{"mysql", common.DatabaseTypeMySQL, "TEST_MYSQL_DSN", func(dsn string) gorm.Dialector { return mysql.Open(dsn) }},
		{"postgres", common.DatabaseTypePostgreSQL, "TEST_POSTGRES_DSN", func(dsn string) gorm.Dialector { return postgres.Open(dsn) }},
	} {
		t.Run(dialect.name, func(t *testing.T) {
			dsn := ":memory:"
			if dialect.env != "" {
				dsn = os.Getenv(dialect.env)
				if dsn == "" {
					t.Skip(dialect.env + " is not configured")
				}
			}
			db, err := gorm.Open(dialect.open(dsn), &gorm.Config{})
			require.NoError(t, err)
			sqlDB, err := db.DB()
			require.NoError(t, err)
			sqlDB.SetMaxOpenConns(1)
			t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
			previousDB, previousLogDB, previousType := DB, LOG_DB, common.LogDatabaseType()
			common.SetLogDatabaseType(dialect.databaseType)
			initCol()
			t.Cleanup(func() { DB, LOG_DB = previousDB, previousLogDB; common.SetLogDatabaseType(previousType); initCol() })
			require.NoError(t, db.AutoMigrate(&Log{}, &Channel{}))
			var version string
			versionQuery := "SELECT VERSION()"
			if dialect.databaseType == common.DatabaseTypeSQLite {
				versionQuery = "SELECT sqlite_version()"
			}
			require.NoError(t, db.Raw(versionQuery).Scan(&version).Error)
			t.Logf("database version: %s", version)
			tx := db.Begin()
			require.NoError(t, tx.Error)
			t.Cleanup(func() { require.NoError(t, tx.Rollback().Error) })
			DB, LOG_DB = tx, tx
			now := time.Now().Unix()
			rows := []Log{
				{CreatedAt: now - 300, Type: LogTypeConsume, Username: "alice", ChannelId: 1, Quota: 10, PromptTokens: 100, CompletionTokens: 20},
				{CreatedAt: now - 5, Type: LogTypeConsume, Username: "alice", ChannelId: 1, Quota: 15, PromptTokens: 30, CompletionTokens: 10},
				{CreatedAt: now - 5, Type: LogTypeConsume, Username: "alice", ChannelId: 2, Quota: 7, PromptTokens: 40, CompletionTokens: 8},
				{CreatedAt: now - 5, Type: LogTypeConsume, Username: "alice", ChannelId: 2, Quota: 3, PromptTokens: 10, CompletionTokens: 2},
				{CreatedAt: now - 200, Type: LogTypeConsume, Username: "alice", ChannelId: 2, Quota: 2, PromptTokens: 5, CompletionTokens: 1},
				{CreatedAt: now - 5, Type: LogTypeConsume, Username: "bob", ChannelId: 1, Quota: 9999, PromptTokens: 9999},
				{CreatedAt: now - 5, Type: LogTypeTopup, Username: "alice", ChannelId: 1, Quota: 8000},
			}
			require.NoError(t, LOG_DB.Create(&rows).Error)

			ctx := t.Context()
			stats, err := GetUserChannelStats(ctx, "alice", now-600, now)
			require.NoError(t, err)
			// 渠道 2 请求更多（3 > 2）仍按渠道 ID 升序输出；RPM/TPM 只统计最近 60 秒
			require.Len(t, stats, 2)
			assert.Equal(t, 1, stats[0].ChannelId)
			assert.Equal(t, int64(2), stats[0].Count)
			assert.Equal(t, int64(25), stats[0].Quota)
			assert.Equal(t, int64(130), stats[0].PromptTokens)
			assert.Equal(t, int64(30), stats[0].CompletionTokens)
			assert.Equal(t, int64(1), stats[0].Rpm)
			assert.Equal(t, int64(40), stats[0].Tpm)
			assert.Equal(t, now-300, stats[0].FirstAt)
			assert.Equal(t, now-5, stats[0].LastAt)
			assert.Equal(t, 2, stats[1].ChannelId)
			assert.Equal(t, int64(3), stats[1].Count)
			assert.Equal(t, int64(2), stats[1].Rpm)
			assert.Equal(t, int64(60), stats[1].Tpm)

			// 时间下界排除旧请求后渠道 1 的窗口聚合随之缩小，实时速率不变
			stats, err = GetUserChannelStats(ctx, "alice", now-100, now)
			require.NoError(t, err)
			require.Len(t, stats, 2)
			assert.Equal(t, int64(1), stats[0].Count)
			assert.Equal(t, int64(1), stats[0].Rpm)

			// 用户名与其他统计接口同口径：默认精确匹配，显式 % 才走模糊匹配
			stats, err = GetUserChannelStats(ctx, "alice", now-600, now-90)
			require.NoError(t, err)
			require.Len(t, stats, 2)
			assert.Equal(t, int64(1), stats[0].Count)
			assert.Equal(t, int64(10), stats[0].Quota)
			assert.Equal(t, int64(1), stats[0].Rpm)
			assert.Equal(t, int64(40), stats[0].Tpm)
			assert.Equal(t, int64(2), stats[1].Rpm)
			assert.Equal(t, int64(60), stats[1].Tpm)

			stats, err = GetUserChannelStats(ctx, "ali", now-600, now)
			require.NoError(t, err)
			assert.Empty(t, stats)

			stats, err = GetUserChannelStats(ctx, "al%", now-600, now)
			require.NoError(t, err)
			require.Len(t, stats, 2)

			stats, err = GetUserChannelStats(ctx, "nobody", now-600, now)
			require.NoError(t, err)
			assert.Empty(t, stats)

			year, month, day := time.Now().Date()
			today := time.Date(year, month, day, 0, 0, 0, 0, time.Local)
			tomorrow := today.AddDate(0, 0, 1)
			require.NoError(t, LOG_DB.Create(&[]Log{
				{Username: "daily", Type: LogTypeConsume, CreatedAt: today.Unix() - 1},
				{Username: "daily", Type: LogTypeConsume, CreatedAt: today.Unix()},
				{Username: "daily", Type: LogTypeConsume, CreatedAt: tomorrow.Unix() - 1},
				{Username: "daily", Type: LogTypeConsume, CreatedAt: tomorrow.Unix()},
			}).Error)
			stats, err = GetUserChannelStats(ctx, "daily", 0, 0)
			require.NoError(t, err)
			require.Len(t, stats, 1)
			assert.Equal(t, int64(2), stats[0].Count)
			assert.Equal(t, today.Unix(), stats[0].FirstAt)
			assert.Equal(t, tomorrow.Unix()-1, stats[0].LastAt)

			cancelled, cancel := context.WithCancel(ctx)
			cancel()
			_, err = GetUserChannelStats(cancelled, "alice", now-600, now)
			require.ErrorIs(t, err, context.Canceled)
			expired, finish := context.WithDeadline(ctx, time.Unix(0, 0))
			defer finish()
			_, err = GetUserChannelStats(expired, "alice", now-600, now)
			require.ErrorIs(t, err, context.DeadlineExceeded)
		})
	}
}
