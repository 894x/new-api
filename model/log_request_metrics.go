package model

import (
	"database/sql"
	"maps"
	"math"
	"slices"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// Counts are attempts, including retries, just like the log status breakdown.
// Cache totals only include records with measured reads and usable input totals.
type LogRequestMetrics struct {
	RequestCount     int64    `json:"request_count"`
	FailureCount     int64    `json:"failure_count"`
	HTTP429          int64    `json:"http_429"`
	HTTP5xx          int64    `json:"http_5xx"`
	InputTokens      int64    `json:"input_tokens"`
	CacheReadTokens  int64    `json:"cache_read_tokens"`
	CacheWriteTokens int64    `json:"cache_write_tokens"`
	TTFTSamples      int64    `json:"ttft_samples"`
	SpeedSamples     int64    `json:"speed_samples"`
	AvgTTFTMs        *float64 `json:"avg_ttft_ms"`
	AvgOutputTPS     *float64 `json:"avg_output_tps"`
	P50Ms            *int64   `json:"p50_ms"`
	P90Ms            *int64   `json:"p90_ms"`
	P95Ms            *int64   `json:"p95_ms"`
	P99Ms            *int64   `json:"p99_ms"`
}

type requestMetricData struct {
	CacheRead       *int64 `json:"cache_tokens"`
	CacheWrite      int64  `json:"cache_write_tokens"`
	Creation        int64  `json:"cache_creation_tokens"`
	Creation5m      int64  `json:"cache_creation_tokens_5m"`
	Creation1h      int64  `json:"cache_creation_tokens_1h"`
	Creation12h     int64  `json:"cache_creation_tokens_12h"`
	InputTotal      int64  `json:"input_tokens_total"`
	Claude          bool   `json:"claude"`
	Semantic        string `json:"usage_semantic"`
	FirstResponseMs int64  `json:"frt"`
	Stream          struct {
		Status string `json:"status"`
	} `json:"stream_status"`
	Admin struct {
		Timing common.RequestTimingSnapshot `json:"request_timing"`
	} `json:"admin_info"`
}

func (m *LogRequestMetrics) addCacheUsage(prompt int64, data *requestMetricData) {
	if data.CacheRead == nil {
		return
	}
	// Reject corrupt historical counters before adding TTL splits or totals.
	for _, tokens := range [...]int64{prompt, *data.CacheRead, data.CacheWrite, data.Creation, data.Creation5m, data.Creation1h, data.Creation12h, data.InputTotal} {
		if tokens < 0 || tokens > math.MaxInt32 {
			return
		}
	}
	read := *data.CacheRead
	write := max(data.CacheWrite, data.Creation, data.Creation5m+data.Creation1h+data.Creation12h)
	input := data.InputTotal
	if input == 0 {
		input = prompt
		// Native Anthropic prompt tokens exclude cache reads and writes.
		if data.Semantic == "anthropic" || (data.Semantic == "" && data.Claude) {
			input += read + write
		}
	}
	if input <= 0 || read > input || write > input-read {
		return
	}
	m.InputTokens += input
	m.CacheReadTokens += read
	m.CacheWriteTokens += write
}

// Stream the selected fields instead of retaining log payloads or sampling a
// page. A frequency table gives exact nearest-rank percentiles in milliseconds.
func queryLogRequestMetrics(query *gorm.DB) (*LogRequestMetrics, error) {
	rows, err := query.Where("logs.type IN ?", []int{LogTypeConsume, LogTypeError}).
		Select("logs.type, status_code, prompt_tokens, completion_tokens, is_stream, use_time, other").Rows()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	m := &LogRequestMetrics{}
	latencies := make(map[int64]int64)
	var totalTTFT, totalSpeed float64
	for rows.Next() {
		var kind int
		var status, prompt, completion, seconds sql.NullInt64
		var stream sql.NullBool
		var other sql.RawBytes
		if err := rows.Scan(&kind, &status, &prompt, &completion, &stream, &seconds, &other); err != nil {
			return nil, err
		}
		m.RequestCount++
		if status.Int64 == 429 {
			m.HTTP429++
		}
		if status.Int64 >= 500 && status.Int64 < 600 {
			m.HTTP5xx++
		}
		if kind == LogTypeError || status.Int64 >= 400 {
			m.FailureCount++
			continue
		}
		var data requestMetricData
		if len(other) == 0 || common.Unmarshal(other, &data) != nil {
			continue
		}
		if data.Stream.Status == "error" {
			m.FailureCount++
			continue
		}
		m.addCacheUsage(prompt.Int64, &data)
		if !stream.Bool || data.FirstResponseMs <= 0 {
			continue
		}
		m.TTFTSamples++
		totalTTFT += float64(data.FirstResponseMs)
		latencies[data.FirstResponseMs]++
		timing := data.Admin.Timing
		generationMs := seconds.Int64*1000 - data.FirstResponseMs
		if timing.FirstResponseAtMs > 0 && timing.RequestCompletedAtMs > 0 {
			generationMs = timing.RequestCompletedAtMs - timing.FirstResponseAtMs
		}
		if completion.Int64 > 1 && generationMs > 0 {
			totalSpeed += float64(completion.Int64-1) * 1000 / float64(generationMs)
			m.SpeedSamples++
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if m.SpeedSamples > 0 {
		m.AvgOutputTPS = new(totalSpeed / float64(m.SpeedSamples))
	}
	if m.TTFTSamples > 0 {
		m.AvgTTFTMs = new(totalTTFT / float64(m.TTFTSamples))
		var seen int64
		for _, ms := range slices.Sorted(maps.Keys(latencies)) {
			seen += latencies[ms]
			if m.P50Ms == nil && seen*100 >= m.TTFTSamples*50 {
				m.P50Ms = &ms
			}
			if m.P90Ms == nil && seen*100 >= m.TTFTSamples*90 {
				m.P90Ms = &ms
			}
			if m.P95Ms == nil && seen*100 >= m.TTFTSamples*95 {
				m.P95Ms = &ms
			}
			if seen*100 >= m.TTFTSamples*99 {
				m.P99Ms = &ms
				break
			}
		}
	}
	return m, nil
}
