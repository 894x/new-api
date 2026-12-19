package model

import (
	"os"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

func TestChannelSearchIgnoresCase(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			var driver gorm.Dialector
			switch dialect {
			case "sqlite":
				// Exercise case-sensitive LIKE even when no server database is configured.
				driver = sqlite.Open(":memory:?_pragma=case_sensitive_like(1)")
			case "mysql":
				dsn := os.Getenv("TEST_MYSQL_DSN")
				if dsn == "" {
					t.Skip("TEST_MYSQL_DSN not configured")
				}
				driver = mysql.Open(dsn)
			case "postgres":
				dsn := os.Getenv("TEST_POSTGRES_DSN")
				if dsn == "" {
					t.Skip("TEST_POSTGRES_DSN not configured")
				}
				driver = postgres.Open(dsn)
			}
			db, err := gorm.Open(driver, &gorm.Config{NamingStrategy: schema.NamingStrategy{TablePrefix: "search_test_"}})
			require.NoError(t, err)
			sqlDB, err := db.DB()
			require.NoError(t, err)
			sqlDB.SetMaxOpenConns(1)
			t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
			versionQuery := "SELECT version()"
			if dialect == "sqlite" {
				versionQuery = "SELECT sqlite_version()"
			}
			var version string
			require.NoError(t, db.Raw(versionQuery).Scan(&version).Error)
			t.Logf("database version: %s", version)

			previousDB, previousType := DB, common.MainDatabaseType()
			DB = db
			common.SetMainDatabaseType(common.DatabaseType(dialect))
			initCol()
			t.Cleanup(func() {
				DB = previousDB
				common.SetMainDatabaseType(previousType)
				initCol()
			})
			require.NoError(t, db.Migrator().CreateTable(&Channel{}))
			t.Cleanup(func() { require.NoError(t, db.Migrator().DropTable(&Channel{})) })

			target := Channel{
				Name:    "North Gateway",
				BaseURL: common.GetPointer("https://Edge.example"),
				Key:     "fixture-key",
				Models:  "other,minimax-M2",
				Tag:     common.GetPointer("primary"),
			}
			require.NoError(t, db.Create(&target).Error)
			require.NoError(t, db.Create(&Channel{Name: "North Backup", Models: "other", Tag: common.GetPointer("backup")}).Error)
			for _, tc := range []struct{ name, keyword, model string }{
				{"model only", "", "MiniMax"},
				{"lowercase model", "", "minimax-m2"},
				{"name and model", "NORTH", "MINIMAX"},
				{"URL and model", "eDgE", "mInImAx"},
				{"full key", "fixture-key", ""},
			} {
				t.Run(tc.name, func(t *testing.T) {
					channels, err := SearchChannels(tc.keyword, "", tc.model, false)
					require.NoError(t, err)
					require.Len(t, channels, 1)
					assert.Equal(t, target.Id, channels[0].Id)
					assert.Empty(t, channels[0].Key)
					tags, err := SearchTags(tc.keyword, "", tc.model, false)
					require.NoError(t, err)
					assert.Equal(t, []*string{target.Tag}, tags)
				})
			}
		})
	}
}
