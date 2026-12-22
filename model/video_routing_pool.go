package model

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/setting/dynamic_routing_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Resolution pools are complete replacements within their owner's routing layer.
// A saved empty list is an explicit denial. Deleting the row restores inheritance.
type VideoPoolScope struct {
	UserID        int    `json:"user_id,omitempty" gorm:"not null;uniqueIndex:uidx_video_pool,priority:1"`
	ServiceTypeID int    `json:"service_type_id,omitempty" gorm:"not null;uniqueIndex:uidx_video_pool,priority:2"`
	RoutingGroup  string `json:"routing_group" gorm:"type:varchar(64);not null;uniqueIndex:uidx_video_pool,priority:3"`
	Model         string `json:"model" gorm:"type:varchar(255);not null;uniqueIndex:uidx_video_pool,priority:4"`
}

type VideoRoutingPool struct {
	MediaRetry             *dynamic_routing_setting.MediaRetry `json:"media_retry,omitempty" gorm:"serializer:json;type:text"`
	ID                     int64                               `json:"-" gorm:"primaryKey"`
	VideoPoolScope         `gorm:"embedded"`
	Resolution             string                    `json:"resolution" gorm:"type:varchar(16);not null;uniqueIndex:uidx_video_pool,priority:5"`
	Revision               string                    `json:"revision" gorm:"type:varchar(64);not null"`
	ChannelsJSON           string                    `json:"-" gorm:"type:text;not null"`
	Channels               []ModelRoutingPoolChannel `json:"channels" gorm:"-"`
	Mode                   string                    `json:"mode" gorm:"type:varchar(16);not null"`
	MaxConcurrent          int                       `json:"max_concurrent"`
	WindowMinutes          int                       `json:"window_minutes"`
	MinSamples             int                       `json:"min_samples"`
	TargetSecondsPerSecond float64                   `json:"target_seconds_per_second"`
	FailureThreshold       int                       `json:"failure_threshold"`
	CooldownSeconds        int                       `json:"cooldown_seconds"`
	ExcludeQueue           bool                      `json:"exclude_queue"`
	AllowEstimates         bool                      `json:"allow_estimates"`
}

const DefaultVideoWindowMinutes = 240

// DefaultVideoRoutingPool is a draft, never an implicit routing override.
// For tiers with sufficient data, use the 90th percentile of the preceding
// four-hour channel means at request arrival, rounded up to the next 5 s/s.
// Other tiers rank by observed performance without a fixed target.
func DefaultVideoRoutingPool(scope VideoPoolScope, resolution string, channels []ModelRoutingPoolChannel) VideoRoutingPool {
	pool := VideoRoutingPool{
		VideoPoolScope: scope, Resolution: resolution, Channels: channels,
		Mode: RoutingModePriority, WindowMinutes: DefaultVideoWindowMinutes, MinSamples: 3,
		FailureThreshold: 3, CooldownSeconds: 120,
	}
	switch ratio_setting.RoutingMatchModelName(scope.Model) {
	case "wan3.0-video":
		if resolution == "480p" {
			pool.TargetSecondsPerSecond = 45
		}
	case "doubao-seedance-2-5-260628":
		switch resolution {
		case "480p":
			pool.TargetSecondsPerSecond = 25
		case "720p":
			pool.TargetSecondsPerSecond = 30
		}
	}
	return pool
}

func (row *VideoRoutingPool) SampleWindowMinutes() int {
	if row == nil {
		return DefaultVideoWindowMinutes
	}
	return row.WindowMinutes
}

func VideoResolutions() []string { return constant.VideoResolutions() }

func ValidVideoResolution(value string) bool { return constant.ValidVideoResolution(value) }

func (scope VideoPoolScope) Valid() bool {
	return scope.UserID >= 0 && scope.ServiceTypeID >= 0 && (scope.UserID == 0 || scope.ServiceTypeID == 0) &&
		scope.RoutingGroup != "" && scope.RoutingGroup != "auto" && len(scope.RoutingGroup) <= 64 && strings.TrimSpace(scope.RoutingGroup) == scope.RoutingGroup &&
		!strings.ContainsAny(scope.RoutingGroup, ",\x00\r\n") && scope.Model != "" && len(scope.Model) <= 255 && strings.TrimSpace(scope.Model) == scope.Model &&
		!strings.ContainsAny(scope.Model, "\x00\r\n")
}

func (scope VideoPoolScope) query(tx *gorm.DB) *gorm.DB {
	return tx.Where("user_id = ? AND service_type_id = ? AND routing_group = ? AND model = ?", scope.UserID, scope.ServiceTypeID, scope.RoutingGroup, scope.Model)
}

func (row *VideoRoutingPool) decode() error {
	if err := common.UnmarshalJsonStr(row.ChannelsJSON, &row.Channels); err != nil {
		return fmt.Errorf("decode video routing pool: %w", err)
	}
	return nil
}

func ListVideoRoutingPools(scope VideoPoolScope) ([]VideoRoutingPool, error) {
	if !scope.Valid() {
		return nil, ErrInvalidRoutingPool
	}
	rows := make([]VideoRoutingPool, 0)
	if err := scope.query(DB).Order("resolution").Find(&rows).Error; err != nil {
		return nil, err
	}
	for i := range rows {
		if err := rows[i].decode(); err != nil {
			return nil, err
		}
	}
	return rows, nil
}

// Fetch only matching owners and model identities, in one round trip even for auto groups.
func VideoPoolsForRoute(group, name, resolution string, userID, typeID int) (map[VideoPoolScope]*VideoRoutingPool, error) {
	names := []string{name}
	if base := ratio_setting.RoutingMatchModelName(name); base != "" && base != name {
		names = append(names, base)
	}
	var rows []VideoRoutingPool
	if err := DB.Where("routing_group = ? AND model IN ? AND resolution = ? AND user_id IN ? AND service_type_id IN ?", group, names, resolution, []int{0, userID}, []int{0, typeID}).Find(&rows).Error; err != nil {
		return nil, err
	}
	found := make(map[VideoPoolScope]*VideoRoutingPool, len(rows))
	for i := range rows {
		if err := rows[i].decode(); err != nil {
			return nil, err
		}
		found[rows[i].VideoPoolScope] = &rows[i]
	}
	return found, nil
}

func (row *VideoRoutingPool) normalize() error {
	if row == nil || row.MediaRetry.Validate() != nil || !row.Valid() || !ValidVideoResolution(row.Resolution) || (row.Mode != RoutingModePriority && row.Mode != RoutingModeSmart) ||
		row.MaxConcurrent < 0 || row.MaxConcurrent > 100000 || row.WindowMinutes < 1 || row.WindowMinutes > 1440 ||
		row.MinSamples < 1 || row.MinSamples > 100 || !(row.TargetSecondsPerSecond >= 0 && row.TargetSecondsPerSecond <= 86400) ||
		row.FailureThreshold < 0 || row.FailureThreshold > 100 || row.CooldownSeconds < 0 || row.CooldownSeconds > 86400 ||
		(row.FailureThreshold > 0 && (row.CooldownSeconds == 0 || row.CooldownSeconds > row.WindowMinutes*60)) {
		return ErrInvalidRoutingPool
	}
	// Reuse group membership, priority, weight, retry and duplicate validation.
	pool := ModelRoutingPool{RoutingGroup: row.RoutingGroup, Model: row.Model, Mode: RoutingModePriority, Channels: row.Channels}
	if err := normalizeModelRoutingPool(&pool); err != nil {
		return err
	}
	if len(pool.ChannelsJSON) > 65535 {
		return ErrInvalidRoutingPool
	}
	row.Channels, row.ChannelsJSON = pool.Channels, pool.ChannelsJSON
	return nil
}

// Batch copies are optimistic and atomic. An omitted revision can only create a new row.
func SaveVideoRoutingPools(rows []VideoRoutingPool) error {
	if len(rows) == 0 || len(rows) > len(VideoResolutions()) {
		return ErrInvalidRoutingPool
	}
	seen := make(map[string]bool, len(rows))
	for i := range rows {
		row := &rows[i]
		if row.VideoPoolScope != rows[0].VideoPoolScope || seen[row.Resolution] {
			return ErrInvalidRoutingPool
		}
		seen[row.Resolution] = true
		if err := row.normalize(); err != nil {
			return err
		}
	}
	slices.SortFunc(rows, func(a, b VideoRoutingPool) int { return strings.Compare(a.Resolution, b.Resolution) })
	return DB.Transaction(func(tx *gorm.DB) error {
		scope := rows[0].VideoPoolScope
		if scope.ServiceTypeID > 0 {
			if err := lockForUpdate(tx).Select("id").First(&RoutingServiceType{}, scope.ServiceTypeID).Error; err != nil {
				return err
			}
		}
		if scope.UserID > 0 {
			if err := lockForUpdate(tx).Select("id").First(&User{}, scope.UserID).Error; err != nil {
				return err
			}
		}
		for i := range rows {
			row := &rows[i]
			expected := row.Revision
			row.ID, row.Revision = 0, common.GetUUID()
			if expected == "" {
				result := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(row)
				if result.Error != nil {
					return result.Error
				}
				if result.RowsAffected != 1 {
					return ErrRoutingPoolConflict
				}
				var saved VideoRoutingPool
				if err := scope.query(tx).Select("revision").Where("resolution = ?", row.Resolution).Take(&saved).Error; err != nil {
					return err
				}
				if saved.Revision != row.Revision {
					return ErrRoutingPoolConflict
				}
				continue
			}
			result := scope.query(tx.Model(&VideoRoutingPool{})).Where("resolution = ? AND revision = ?", row.Resolution, expected).Select("*").Omit("id").Updates(row)
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return ErrRoutingPoolConflict
			}
		}
		if scope.ServiceTypeID > 0 {
			return tx.Model(&RoutingServiceType{}).Where("id = ?", scope.ServiceTypeID).Update("revision", common.GetUUID()).Error
		}
		return nil
	})
}

func DeleteVideoRoutingPool(scope VideoPoolScope, resolution, revision string) error {
	if !scope.Valid() || !ValidVideoResolution(resolution) || revision == "" {
		return ErrInvalidRoutingPool
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		if scope.ServiceTypeID > 0 {
			if err := lockForUpdate(tx).Select("id").First(&RoutingServiceType{}, scope.ServiceTypeID).Error; err != nil {
				return err
			}
		}
		result := scope.query(tx).Where("resolution = ? AND revision = ?", resolution, revision).Delete(&VideoRoutingPool{})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrRoutingPoolConflict
		}
		if scope.ServiceTypeID > 0 {
			return tx.Model(&RoutingServiceType{}).Where("id = ?", scope.ServiceTypeID).Update("revision", common.GetUUID()).Error
		}
		return nil
	})
}

var ErrVideoPoolBusy = errors.New("video routing pool concurrency limit reached")
