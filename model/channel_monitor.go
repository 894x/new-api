package model

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"gorm.io/gorm/clause"
)

const ChannelMonitorRetention = 7 * 24 * time.Hour

type ChannelMonitorTarget struct {
	Model        string `json:"model"`
	EndpointType string `json:"endpoint_type"`
}

type ChannelMonitorConfig struct {
	Enabled            *bool                  `json:"enabled,omitempty"`
	ActiveProbeEnabled bool                   `json:"active_probe_enabled,omitempty"`
	Targets            []ChannelMonitorTarget `json:"targets,omitempty"`
}

func (channel *Channel) AllowsActiveProbesFor(name string) bool {
	config, err := channel.GetMonitorConfig()
	return err == nil && config.ActiveProbeEnabled && !channel.IsVideoProbeTarget(name)
}

func (channel *Channel) GetMonitorConfig() (ChannelMonitorConfig, error) {
	var config ChannelMonitorConfig
	if strings.TrimSpace(channel.MonitorConfig) != "" {
		if err := common.UnmarshalJsonStr(channel.MonitorConfig, &config); err != nil {
			return config, fmt.Errorf("invalid channel monitoring configuration")
		}
	}
	if len(config.Targets) > 16 {
		return config, fmt.Errorf("channel monitoring supports at most 16 targets")
	}
	seen := make(map[ChannelMonitorTarget]bool)
	models := channel.GetModels()
	for i := range config.Targets {
		target := &config.Targets[i]
		target.Model = strings.TrimSpace(target.Model)
		target.EndpointType = strings.TrimSpace(target.EndpointType)
		if target.Model == "" || len(target.Model) > 128 || !slices.Contains(models, target.Model) {
			return config, fmt.Errorf("monitoring model must be a configured channel model of at most 128 bytes")
		}
		switch constant.EndpointType(target.EndpointType) {
		case "", constant.EndpointTypeOpenAI, constant.EndpointTypeOpenAIResponse, constant.EndpointTypeAnthropic, constant.EndpointTypeGemini, constant.EndpointTypeEmbeddings, constant.EndpointTypeJinaRerank:
		default:
			return config, fmt.Errorf("unsupported channel monitoring protocol")
		}
		if seen[*target] {
			return config, fmt.Errorf("duplicate channel monitoring target")
		}
		seen[*target] = true
	}
	return config, nil
}

// Plugin endpoints are authoritative, with a name fallback for generic
// OpenAI-compatible channels that do not register generation endpoints.
var videoGenerationName = regexp.MustCompile(`(?i)(?:^|[/_.-])(?:seedance|sora|veo|kling|hailuo|viduq?|happywan|pixverse|t2v|i2v|kf2v|v2v|s2v|minimax-h3|video)(?:[0-9]|[./_-]|$)`)

func (channel *Channel) IsVideoProbeTarget(name string) bool {
	switch channel.Type {
	case constant.ChannelTypeSora, constant.ChannelTypeSeedanceSLS:
		return true
	}
	upstream, mapped, err := channel.ResolveUpstreamModelName(name)
	if err != nil {
		// The actual destination cannot be determined safely.
		return true
	}
	generation := jsplugin.DefaultRegistry.Generation()
	for _, path := range []string{"/v1/videos", "/v1/video/generations", "/api/v1/services/aigc/video-generation/video-synthesis"} {
		if _, found := generation.LookupEndpoint("POST", path, upstream); found {
			return true
		}
	}
	if _, image := generation.LookupEndpoint("POST", "/v1/images/generations", upstream); image || common.IsImageGenerationModel(upstream) {
		return false
	}
	switch channel.Type {
	case constant.ChannelTypeDoubaoVideo, constant.ChannelTypeKling, constant.ChannelTypeVidu:
		return true
	}
	return videoGenerationName.MatchString(upstream) || mapped && videoGenerationName.MatchString(name)
}

func (channel *Channel) DefaultProbeModel() string {
	if channel.TestModel != nil && strings.TrimSpace(*channel.TestModel) != "" {
		return strings.TrimSpace(*channel.TestModel)
	}
	if models := channel.GetModels(); len(models) > 0 {
		return strings.TrimSpace(models[0])
	}
	return ""
}

func (channel *Channel) MonitorTargets() (bool, []ChannelMonitorTarget, error) {
	config, err := channel.GetMonitorConfig()
	if err != nil {
		return false, nil, err
	}
	if config.Enabled != nil && !*config.Enabled {
		return false, nil, nil
	}
	if !config.ActiveProbeEnabled {
		// Live traffic still contributes when active probes are disabled.
		return true, nil, nil
	}
	return true, channel.probeTargets(config), nil
}

func (channel *Channel) probeTargets(config ChannelMonitorConfig) []ChannelMonitorTarget {
	if len(config.Targets) > 0 {
		return slices.DeleteFunc(config.Targets, func(target ChannelMonitorTarget) bool {
			return channel.IsVideoProbeTarget(target.Model)
		})
	}
	modelName := channel.DefaultProbeModel()
	if modelName == "" || len(modelName) > 128 || channel.IsVideoProbeTarget(modelName) {
		return nil
	}
	return []ChannelMonitorTarget{{Model: modelName}}
}

type channelMonitorRegistration struct {
	enabled   bool
	active    bool
	invalid   bool
	protocols map[string]bool
}

// Keep matching probe history when collection stops. Only active probes and
// live traffic can establish the current status of a channel.
func (channel *Channel) monitorRegistration(modelName string) channelMonitorRegistration {
	config, err := channel.GetMonitorConfig()
	if err != nil {
		return channelMonitorRegistration{invalid: true}
	}
	enabled := config.Enabled == nil || *config.Enabled
	protocols := make(map[string]bool)
	for _, target := range channel.probeTargets(config) {
		if target.Model == modelName {
			protocols[channel.MonitoringEndpoint(target)] = true
		}
	}
	return channelMonitorRegistration{
		enabled:   enabled,
		active:    enabled && config.ActiveProbeEnabled && len(protocols) > 0,
		protocols: protocols,
	}
}

// MonitoringEndpoint resolves automatic targets consistently for probes and traffic.
func (channel *Channel) MonitoringEndpoint(target ChannelMonitorTarget) string {
	if target.EndpointType != "" {
		return target.EndpointType
	}
	name := strings.ToLower(target.Model)
	switch {
	case channel.Type == constant.ChannelTypeCodex || strings.Contains(name, "codex"):
		return string(constant.EndpointTypeOpenAIResponse)
	case channel.Type == constant.ChannelTypeAstraFlowImage || channel.Type == constant.ChannelTypeAstraFlowGemini:
		return string(constant.EndpointTypeImageGeneration)
	case strings.Contains(name, "rerank"):
		return string(constant.EndpointTypeJinaRerank)
	case channel.Type == constant.ChannelTypeMokaAI || strings.Contains(name, "embed") || strings.HasPrefix(name, "bge-") || strings.HasPrefix(name, "m3e"):
		return string(constant.EndpointTypeEmbeddings)
	default:
		return string(constant.EndpointTypeOpenAI)
	}
}

// ChannelMonitorRecord stores observations independently of consume-log settings.
// SampleKey makes a retried system-task write idempotent. Error summaries never
// contain upstream response bodies, credentials, or request headers.
type ChannelMonitorRecord struct {
	Source          string   `json:"source" gorm:"size:16"`
	Count           int      `json:"count"`
	BucketAt        int64    `json:"bucket_at"`
	ObservedAtMs    int64    `json:"-"`
	ID              int64    `json:"id" gorm:"primaryKey"`
	SampleKey       string   `json:"-" gorm:"size:64;uniqueIndex"`
	ChannelID       int      `json:"channel_id" gorm:"index:idx_channel_monitor_window,priority:1"`
	Model           string   `json:"model" gorm:"size:128;index:idx_channel_monitor_window,priority:2"`
	EndpointType    string   `json:"endpoint_type" gorm:"size:32"`
	CreatedAt       int64    `json:"created_at" gorm:"index:idx_channel_monitor_window,priority:3;index"`
	State           string   `json:"state" gorm:"size:24"`
	LatencyMs       int64    `json:"latency_ms"`
	TTFTMs          *int64   `json:"ttft_ms"`
	TokensPerSecond *float64 `json:"tokens_per_second"`
	StatusCode      int      `json:"status_code"`
	ErrorCode       string   `json:"error_code" gorm:"size:64"`
	TimingHistogram string   `json:"-" gorm:"type:text"`
	WindowRevision  int64    `json:"-" gorm:"default:0"`
}

func SaveChannelMonitorRecord(ctx context.Context, record *ChannelMonitorRecord) error {
	record.WindowRevision = 1
	return DB.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(record).Error
}

// SaveChannelTrafficRecords writes cumulative counts, so retrying a flush is
// idempotent even if the previous database response was lost.
func SaveChannelTrafficRecords(ctx context.Context, records []ChannelMonitorRecord) error {
	if len(records) == 0 {
		return nil
	}
	records = slices.Clone(records)
	for i := range records {
		records[i].WindowRevision = 1
	}
	updates := clause.AssignmentColumns([]string{"count", "created_at", "observed_at_ms", "latency_ms", "ttft_ms", "tokens_per_second", "error_code", "timing_histogram"})
	updates = append(updates, clause.Assignment{
		Column: clause.Column{Name: "window_revision"},
		Value: clause.Expr{SQL: "COALESCE(?, 0) + 1", Vars: []any{
			clause.Column{Table: clause.CurrentTable, Name: "window_revision"},
		}},
	})
	return DB.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "sample_key"}},
		DoUpdates: updates,
	}).CreateInBatches(records, 100).Error
}

func PruneChannelMonitorRecords(ctx context.Context, now time.Time) error {
	var ids []int64
	if err := DB.WithContext(ctx).Model(&ChannelMonitorRecord{}).Where("created_at < ?", now.Add(-ChannelMonitorRetention).Unix()).Order("id").Limit(2000).Pluck("id", &ids).Error; err != nil {
		return err
	}
	if len(ids) == 0 {
		return nil
	}
	return DB.WithContext(ctx).Where("id IN ?", ids).Delete(&ChannelMonitorRecord{}).Error
}

type ChannelMonitorBucket struct {
	Timestamp    int64                      `json:"timestamp"`
	State        string                     `json:"state"`
	Count        int                        `json:"count"`
	SuccessCount int                        `json:"success_count"`
	StateCounts  map[string]int             `json:"state_counts"`
	SourceCounts map[string]int             `json:"source_counts"`
	LatencyMs    *int64                     `json:"latency_ms"`
	ErrorCode    string                     `json:"error_code,omitempty"`
	Performance  *ChannelMonitorPerformance `json:"performance"`
}

type ChannelMonitorSummary struct {
	ChannelID    int                    `json:"channel_id"`
	Enabled      bool                   `json:"enabled"`
	Registered   bool                   `json:"registered"`
	State        string                 `json:"state"`
	Latest       *ChannelMonitorRecord  `json:"latest"`
	SuccessRate  *float64               `json:"success_rate"`
	SampleCount  int                    `json:"sample_count"`
	SourceCounts map[string]int         `json:"source_counts"`
	Buckets      []ChannelMonitorBucket `json:"buckets"`
	Truncated    bool                   `json:"truncated"`
	Cache        *ChannelCacheStats     `json:"cache"`
}

func ChannelMonitorSummaries(ctx context.Context, channels []*Channel, modelName string, enabled bool, interval time.Duration, excludedStatusCodes []operation_setting.StatusCodeRange, now time.Time) ([]ChannelMonitorSummary, error) {
	return channelMonitorWindows.summaries(ctx, channels, modelName, enabled, interval, excludedStatusCodes, now)
}

// Retain the bounded database calculation for oversized windows and as the
// reference path when a window cannot be retained in the incremental cache.
func channelMonitorSummariesUncached(ctx context.Context, channels []*Channel, modelName string, enabled bool, interval time.Duration, excludedStatusCodes []operation_setting.StatusCodeRange, now time.Time) ([]ChannelMonitorSummary, error) {
	const bucketSeconds = int64(15 * 60)
	end := now.Unix()
	start := end/bucketSeconds*bucketSeconds + bucketSeconds - 24*60*60
	ids := make([]int, 0, len(channels))
	for _, channel := range channels {
		ids = append(ids, channel.Id)
	}
	var records []ChannelMonitorRecord
	if len(ids) > 0 {
		if err := DB.WithContext(ctx).Where("channel_id IN ? AND model = ? AND created_at >= ? AND created_at <= ?", ids, modelName, start, end).Order("created_at DESC, observed_at_ms DESC, id DESC").Limit(100001).Find(&records).Error; err != nil {
			return nil, err
		}
	}
	var gaps int64
	if err := DB.WithContext(ctx).Model(&ChannelMonitorRecord{}).Where("source = ? AND created_at >= ? AND created_at <= ?", "gap", start, end).Limit(1).Count(&gaps).Error; err != nil {
		return nil, err
	}
	truncated := len(records) > 100000 || gaps > 0
	if len(records) > 100000 {
		records = records[:100000]
	}
	byChannel := make(map[int][]ChannelMonitorRecord)
	for _, record := range records {
		if record.Model != modelName {
			continue
		}
		byChannel[record.ChannelID] = append(byChannel[record.ChannelID], record)
	}
	summaries := make([]ChannelMonitorSummary, 0, len(channels))
	for _, channel := range channels {
		summary := ChannelMonitorSummary{ChannelID: channel.Id, State: "pending", Buckets: make([]ChannelMonitorBucket, 96), Truncated: truncated, SourceCounts: make(map[string]int)}
		timings := make([]ChannelMonitorTimings, 96)
		incompleteTimings := make([]bool, 96)
		for i := range summary.Buckets {
			summary.Buckets[i] = ChannelMonitorBucket{Timestamp: start + int64(i)*bucketSeconds, State: "empty", StateCounts: make(map[string]int), SourceCounts: make(map[string]int)}
		}
		registration := channel.monitorRegistration(modelName)
		summary.Enabled = registration.enabled
		summary.Registered = registration.active
		latestProtocols := make(map[string]bool)
		freshProtocol := false
		latestRank := -1
		succeeded, measured := 0, 0
		for _, record := range byChannel[channel.Id] {
			if record.Source == "" {
				record.Source = "probe"
			}
			if record.Source == "probe" {
				record.EndpointType = channel.MonitoringEndpoint(ChannelMonitorTarget{Model: record.Model, EndpointType: record.EndpointType})
				if !registration.protocols[record.EndpointType] {
					continue
				}
			} else if record.Source == "traffic" {
				summary.Registered = true
			} else {
				continue
			}
			count := max(1, record.Count)
			record.Count = count
			// Apply the current policy while reading; changing exclusions must
			// recalculate the existing window without rewriting observations.
			if slices.ContainsFunc(excludedStatusCodes, func(code operation_setting.StatusCodeRange) bool {
				return record.StatusCode >= code.Start && record.StatusCode <= code.End
			}) {
				record.State = "excluded"
				record.ErrorCode = "excluded_http_status"
				record.TTFTMs = nil
				record.TokensPerSecond = nil
			}
			if record.State == "healthy" || record.State == "slow" || record.State == "very_slow" {
				latency := record.LatencyMs
				if record.TTFTMs != nil {
					latency = *record.TTFTMs
				}
				record.State = ChannelMonitorLatencyState(latency)
			}
			if (record.Source == "traffic" || registration.active) && !latestProtocols[record.EndpointType] {
				latestProtocols[record.EndpointType] = true
				if summary.Latest == nil {
					copy := record
					summary.Latest = &copy
				}
				fresh := end-record.CreatedAt <= int64(interval.Seconds()*2)+60
				freshProtocol = freshProtocol || fresh
				if rank := channelMonitorStateRank(record.State); fresh && rank > latestRank {
					summary.State = record.State
					latestRank = rank
					copy := record
					summary.Latest = &copy
				}
			}
			bucketAt := record.CreatedAt
			if record.Source == "traffic" {
				bucketAt = record.BucketAt
			}
			if bucketAt < start || bucketAt > end {
				continue
			}
			index := min(95, int((bucketAt-start)/bucketSeconds))
			bucket := &summary.Buckets[index]
			if bucket.Count == 0 || channelMonitorStateRank(record.State) > channelMonitorStateRank(bucket.State) {
				bucket.State = record.State
				bucket.ErrorCode = record.ErrorCode
			}
			bucket.Count += count
			bucket.SourceCounts[record.Source] += count
			summary.SourceCounts[record.Source] += count
			bucket.StateCounts[record.State] += count
			summary.SampleCount += count
			if record.State == "healthy" || record.State == "slow" || record.State == "very_slow" {
				var distribution ChannelMonitorTimings
				if record.TimingHistogram != "" {
					if common.UnmarshalJsonStr(record.TimingHistogram, &distribution) != nil || distribution.Performance().DurationCount != count {
						incompleteTimings[index] = true
					} else {
						timings[index].Merge(distribution)
					}
				} else if count == 1 {
					timings[index].Add(record)
				} else {
					// Legacy traffic aggregates retain only the last latency. Never
					// repeat it Count times and present that as a request percentile.
					incompleteTimings[index] = true
				}
				succeeded += count
				measured += count
				bucket.SuccessCount += count
				if bucket.LatencyMs == nil {
					latency := record.LatencyMs
					bucket.LatencyMs = &latency
				}
			} else if record.State == "unavailable" {
				measured += count
			}
		}
		for i := range summary.Buckets {
			if !truncated && !incompleteTimings[i] {
				performance := timings[i].Performance()
				summary.Buckets[i].Performance = &performance
			}
		}
		if measured > 0 && !truncated {
			rate := float64(succeeded) * 100 / float64(measured)
			summary.SuccessRate = &rate
		}
		switch {
		case registration.invalid:
			summary.State = "configuration"
		case !summary.Enabled:
			summary.State = "disabled"
		case !summary.Registered:
			summary.State = "unregistered"
		case !enabled || channel.Status == common.ChannelStatusManuallyDisabled:
			summary.State = "paused"
		case summary.Latest != nil && !freshProtocol:
			summary.State = "stale"
		case summary.Latest == nil:
			summary.State = "pending"
		}
		summaries = append(summaries, summary)
	}
	return summaries, nil
}

func channelMonitorStateRank(state string) int {
	switch state {
	case "unavailable":
		return 6
	case "configuration", "unsupported":
		return 5
	case "very_slow":
		return 4
	case "slow":
		return 3
	case "healthy":
		return 2
	case "excluded":
		return 1
	default:
		return 0
	}
}
