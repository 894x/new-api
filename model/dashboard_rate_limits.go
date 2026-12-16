package model

import (
	"fmt"

	"github.com/QuantumNous/new-api/common"
)

const DashboardRateLimitsOptionKey = "DashboardRateLimits"

// Publish a complete set together with its serialized option under OptionMapRWMutex.
// The request path reads a value copy and never parses JSON or queries the DB.
type DashboardRateLimitSettings struct {
	Login      common.RateLimitConfig `json:"login"`
	Refresh    common.RateLimitConfig `json:"refresh"`
	API        common.RateLimitConfig `json:"api"`
	Search     common.RateLimitConfig `json:"search"`
	LogQuery   common.RateLimitConfig `json:"log_query"`
	CriticalIP common.RateLimitConfig `json:"critical_ip"`
	RefreshIP  common.RateLimitConfig `json:"refresh_ip"`
	APIIP      common.RateLimitConfig `json:"api_ip"`
}

var dashboardRateLimits DashboardRateLimitSettings

func defaultDashboardRateLimits() DashboardRateLimitSettings {
	return DashboardRateLimitSettings{
		Login:      common.LoginRateLimit,
		Refresh:    common.RefreshRateLimit,
		API:        common.DashboardAPIRateLimit,
		Search:     common.RateLimitConfig{Enabled: common.SearchRateLimitEnable, Limit: common.SearchRateLimitNum, Duration: common.SearchRateLimitDuration},
		LogQuery:   common.RateLimitConfig{Enabled: common.LogQueryRateLimitEnable, Limit: common.LogQueryRateLimitNum, Duration: common.LogQueryRateLimitDuration},
		CriticalIP: common.RateLimitConfig{Enabled: common.CriticalRateLimitEnable, Limit: common.CriticalRateLimitNum, Duration: common.CriticalRateLimitDuration},
		RefreshIP:  common.RefreshIPRateLimit,
		APIIP:      common.RateLimitConfig{Enabled: common.GlobalApiRateLimitEnable, Limit: common.GlobalApiRateLimitNum, Duration: common.GlobalApiRateLimitDuration},
	}
}

func GetDashboardRateLimits() DashboardRateLimitSettings {
	common.OptionMapRWMutex.RLock()
	defer common.OptionMapRWMutex.RUnlock()
	if common.OptionMap[DashboardRateLimitsOptionKey] == "" {
		return defaultDashboardRateLimits()
	}
	return dashboardRateLimits
}

func parseDashboardRateLimits(value string) (DashboardRateLimitSettings, error) {
	var raw map[string]struct {
		Enabled  *bool `json:"enabled"`
		Limit    int   `json:"limit"`
		Duration int64 `json:"window_seconds"`
	}
	var settings DashboardRateLimitSettings
	if err := common.UnmarshalJsonStr(value, &raw); err != nil {
		return settings, fmt.Errorf("invalid dashboard rate limits")
	}
	fields := map[string]*common.RateLimitConfig{
		"login": &settings.Login, "refresh": &settings.Refresh, "api": &settings.API, "search": &settings.Search,
		"log_query": &settings.LogQuery, "critical_ip": &settings.CriticalIP, "refresh_ip": &settings.RefreshIP, "api_ip": &settings.APIIP,
	}
	if len(raw) != len(fields) {
		return settings, fmt.Errorf("incomplete dashboard rate limits")
	}
	for key, dest := range fields {
		r := raw[key]
		if r.Enabled == nil || r.Limit < 1 || r.Limit > common.MaxUserRateLimit || r.Duration < 1 || r.Duration > 1200 {
			return settings, fmt.Errorf("invalid %s rate limit: expected enabled, 1–60000 requests and 1–1200 seconds", key)
		}
		*dest = common.RateLimitConfig{Enabled: *r.Enabled, Limit: r.Limit, Duration: r.Duration}
	}
	if common.CriticalRateLimitEnable && !settings.CriticalIP.Enabled {
		return settings, fmt.Errorf("sensitive operation IP protection must remain enabled")
	}
	return settings, nil
}
