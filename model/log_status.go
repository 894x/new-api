package model

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/tidwall/gjson"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Missing historical HTTP statuses are unknown, never inferred from billing.
func recordedLogStatusCode(other string) int {
	if !gjson.Valid(other) {
		return 0
	}
	value := gjson.Get(other, "status_code")
	raw := value.Raw
	if value.Type == gjson.String {
		raw = value.Str
	}
	code, err := strconv.Atoi(raw)
	if err != nil || code < 100 || code > 599 || strconv.Itoa(code) != raw {
		return 0
	}
	return code
}

// Imports and batch inserts use the same interpretation as live log writers.
func (log *Log) BeforeCreate(tx *gorm.DB) error {
	if log.StatusCode < 100 || log.StatusCode > 599 {
		log.StatusCode = recordedLogStatusCode(log.Other)
	}
	return nil
}

type LogStatusBackfillState struct {
	Name     string `gorm:"type:varchar(32);primaryKey"`
	CursorID int    `gorm:"bigint;not null"`
}

// ClickHouse can evaluate this default for old parts without rewriting them.
// JSONType is needed because JSONExtractRaw normalizes 429.0 to 429. Missing,
// bool and fractional/float representations must remain unknown like other DBs.
const clickHouseLogStatusDefault = "if(JSONType(other, 'status_code') IN ('Int64', 'UInt64', 'String') AND " +
	"match(COALESCE(NULLIF(JSONExtractString(other, 'status_code'), ''), JSONExtractRaw(other, 'status_code')), '^[1-5][0-9]{2}$'), " +
	"toInt32OrZero(COALESCE(NULLIF(JSONExtractString(other, 'status_code'), ''), JSONExtractRaw(other, 'status_code'))), 0)"

func MigrateLogStatus(db *gorm.DB) error {
	statement := &gorm.Statement{DB: db}
	if err := statement.Parse(&Log{}); err != nil {
		return err
	}
	var table strings.Builder
	db.Dialector.QuoteTo(&table, statement.Schema.Table)
	if db.Dialector.Name() == "clickhouse" {
		return db.Exec("ALTER TABLE " + table.String() + " ADD COLUMN IF NOT EXISTS status_code Int32 DEFAULT " + clickHouseLogStatusDefault).Error
	}
	if db.Migrator().HasTable(&Log{}) {
		if !db.Migrator().HasColumn(&Log{}, "StatusCode") {
			if db.Dialector.Name() == "mysql" {
				if err := db.Exec("ALTER TABLE " + table.String() + " ADD COLUMN status_code bigint NULL, ALGORITHM=INPLACE, LOCK=NONE").Error; err != nil {
					return err
				}
			} else if err := db.Migrator().AddColumn(&Log{}, "StatusCode"); err != nil {
				return err
			}
		}
		for _, spec := range []struct{ name, columns string }{
			{"idx_log_status_time", "(status_code, created_at, type, username)"},
			{"idx_log_name_time_id", "(username, created_at, id)"},
			{"idx_log_user_time", "(user_id, created_at)"},
			{"idx_log_type_time_quota", "(type, created_at, quota)"},
		} {
			if db.Migrator().HasIndex(&Log{}, spec.name) {
				continue
			}
			var index strings.Builder
			db.Dialector.QuoteTo(&index, spec.name)
			query := "CREATE INDEX " + index.String() + " ON " + table.String() + " " + spec.columns
			switch db.Dialector.Name() {
			case "postgres":
				// Existing writers keep serving while the new index is built.
				query = "CREATE INDEX CONCURRENTLY " + index.String() + " ON " + table.String() + " " + spec.columns
			case "mysql":
				query = "ALTER TABLE " + table.String() + " ADD INDEX " + index.String() + " " + spec.columns + ", ALGORITHM=INPLACE, LOCK=NONE"
			}
			if err := db.Exec(query).Error; err != nil {
				return err
			}
		}
	}
	if err := db.AutoMigrate(&Log{}, &LogStatusBackfillState{}); err != nil {
		return err
	}
	if db.Dialector.Name() == "sqlite" {
		if err := migrateLogQuotaDays(db, table.String()); err != nil {
			return err
		}
	}
	return db.Clauses(clause.OnConflict{DoNothing: true}).Create(&LogStatusBackfillState{Name: "http_status_v1"}).Error
}

// ReconcileLogStatusCodes copies only explicitly recorded legacy statuses in
// bounded primary-key pages. The cursor commits with the updates, so failures
// and restarts cannot skip rows. It also catches writes from older live peers.
func ReconcileLogStatusCodes(ctx context.Context, batchSize int) error {
	if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		return nil
	}
	if batchSize <= 0 || batchSize > 1000 {
		return errors.New("invalid status backfill batch size")
	}
	db := LOG_DB.Session(&gorm.Session{NewDB: true, Context: ctx})
	var state LogStatusBackfillState
	if err := db.First(&state, "name = ?", "http_status_v1").Error; err != nil {
		return err
	}
	var logs []Log
	if err := db.Select("id", "other", "status_code").Where("id > ?", state.CursorID).
		Order("id ASC").Limit(batchSize).Find(&logs).Error; err != nil {
		return err
	}
	if len(logs) == 0 {
		return nil
	}
	byCode := map[int][]int{}
	for _, entry := range logs {
		if entry.StatusCode != 0 {
			continue
		}
		if code := recordedLogStatusCode(entry.Other); code != 0 {
			byCode[code] = append(byCode[code], entry.Id)
		}
	}
	return db.Transaction(func(tx *gorm.DB) error {
		for code, ids := range byCode {
			if err := tx.Model(&Log{}).Where("id IN ? AND (status_code IS NULL OR status_code = ?)", ids, 0).Update("status_code", code).Error; err != nil {
				return err
			}
		}
		return tx.Model(&LogStatusBackfillState{}).Where("name = ? AND cursor_id = ?", state.Name, state.CursorID).
			Update("cursor_id", logs[len(logs)-1].Id).Error
	})
}
