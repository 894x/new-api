package system_setting

import "github.com/QuantumNous/new-api/setting/config"

const SeedanceMegabyte = int64(1_000_000)
const MaxSeedanceMediaMB = int64(1_000_000)

type SeedanceMediaSetting struct {
	SeedanceVideoMaxMB int64 `json:"seedance_video_max_mb"`
	SeedanceMediaMaxMB int64 `json:"seedance_media_max_mb"`
}

var seedanceMediaSetting = SeedanceMediaSetting{SeedanceVideoMaxMB: 1024, SeedanceMediaMaxMB: 2000}

// Keep the existing option keys for deployed Seedance limits.
func init() { config.GlobalConfig.Register("asset_storage_setting", &seedanceMediaSetting) }

func GetSeedanceMediaSetting() *SeedanceMediaSetting { return &seedanceMediaSetting }
