package model

import (
	"fmt"
	"math"
	"strings"
	"time"

	"gorm.io/gorm"
)

const logDaySeconds int64 = 86400

// The SQLite cache contains only complete UTC days. Invalidation is part of
// the writer's transaction, including imports, retention and older API nodes.
// Other engines use the covering index directly.
type logQuotaDay struct {
	Day   int64 `gorm:"primaryKey;autoIncrement:false"`
	Quota int64
}

func migrateLogQuotaDays(db *gorm.DB, logs string) error {
	if err := db.AutoMigrate(&logQuotaDay{}); err != nil {
		return err
	}
	stmt := &gorm.Statement{DB: db}
	if err := stmt.Parse(&logQuotaDay{}); err != nil {
		return err
	}
	var days strings.Builder
	db.Dialector.QuoteTo(&days, stmt.Schema.Table)
	// A SQLite table rebuild can remove its triggers. Never trust rollups
	// across an interval in which invalidation may have been absent.
	var triggers int64
	if err := db.Table("sqlite_master").Where("type = 'trigger' AND name IN ?", []string{
		stmt.Schema.Table + "_insert", stmt.Schema.Table + "_delete", stmt.Schema.Table + "_update",
	}).Count(&triggers).Error; err != nil {
		return err
	}
	if triggers != 3 {
		if err := db.Where("1 = 1").Delete(&logQuotaDay{}).Error; err != nil {
			return err
		}
	}
	for _, event := range []struct{ name, action, changed string }{
		{"insert", "INSERT", "NEW.created_at / 86400"},
		{"delete", "DELETE", "OLD.created_at / 86400"},
		{"update", "UPDATE OF created_at, type, quota", "OLD.created_at / 86400, NEW.created_at / 86400"},
	} {
		var trigger strings.Builder
		db.Dialector.QuoteTo(&trigger, stmt.Schema.Table+"_"+event.name)
		sql := fmt.Sprintf("CREATE TRIGGER IF NOT EXISTS %s AFTER %s ON %s BEGIN DELETE FROM %s WHERE day IN (%s); END",
			trigger.String(), event.action, logs, days.String(), event.changed)
		if err := db.Exec(sql).Error; err != nil {
			return err
		}
	}
	return nil
}

// Read cached days and both partial edges from one SQLite snapshot. On a
// cold range, aggregate missing days using index-only scans. Publish only
// after reading: a concurrent writer can cause the upgrade to fail, in
// which case the caller retries the ordinary exact sum without caching.
func sumLogQuotaDays(db *gorm.DB, start, end int64) (int64, error) {
	first := (start + logDaySeconds - 1) / logDaySeconds
	last := min((end+1)/logDaySeconds, time.Now().Unix()/logDaySeconds) - 1
	var total int64
	err := db.Transaction(func(tx *gorm.DB) error {
		var days []logQuotaDay
		if err := tx.Session(&gorm.Session{NewDB: true}).Where("day BETWEEN ? AND ?", first, last).Find(&days).Error; err != nil {
			return err
		}
		cached := make(map[int64]bool, len(days))
		for _, d := range days {
			cached[d.Day] = true
			if d.Quota < 0 || d.Quota > math.MaxInt-total {
				return fmt.Errorf("invalid historical quota for day %d", d.Day)
			}
			total += d.Quota
		}
		var pending []logQuotaDay
		for day := start / logDaySeconds; day <= end/logDaySeconds; day++ {
			if cached[day] {
				continue
			}
			lo := max(start, day*logDaySeconds)
			hi := min(end, (day+1)*logDaySeconds-1)
			var quota int64
			if err := tx.Model(&Log{}).Select("COALESCE(SUM(quota), 0)").
				Where("type = ? AND created_at BETWEEN ? AND ?", LogTypeConsume, lo, hi).Scan(&quota).Error; err != nil {
				return err
			}
			if quota < 0 || quota > math.MaxInt-total {
				return fmt.Errorf("invalid historical quota for day %d", day)
			}
			total += quota
			if day >= first && day <= last {
				pending = append(pending, logQuotaDay{Day: day, Quota: quota})
			}
		}
		if len(pending) == 0 {
			return nil
		}
		return tx.Session(&gorm.Session{NewDB: true}).Create(&pending).Error
	})
	return total, err
}
