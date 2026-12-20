package service

import (
	"math"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
)

func (p *RetryParam) isImageRequest() bool {
	return p.RequestPath == "/v1/images/generations" || p.RequestPath == "/v1/images/edits"
}

func (p *RetryParam) selectImageChannel(group string, allowed map[int]struct{}) (*model.Channel, bool, error) {
	for id := range allowed {
		if p.HasAttempted(id) {
			delete(allowed, id)
			continue
		}
		if p.Capacity != nil {
			p.Capacity.eligible[id] = struct{}{}
			if _, blocked := p.Capacity.blocked[id]; blocked {
				delete(allowed, id)
			}
		}
	}
	if len(allowed) == 0 {
		return nil, len(p.AttemptedChannelIds) > 0, nil
	}
	policy, err := p.RoutingPolicyKey(group)
	if err != nil {
		return nil, false, err
	}
	scope := model.ImageHistoryScope{Group: group, Model: p.ModelName, Path: p.RequestPath}
	if policy != "" {
		scope.UserID = common.GetContextKeyInt(p.Ctx, constant.ContextKeyUserId)
	}
	metrics, err := model.ImageMetrics(scope)
	if err != nil {
		common.SysError(common.LogText("load image routing history: %s", err.Error()))
	} else {
		allowed = bestImageChannels(allowed, metrics, time.Now().UnixMilli())
	}
	selected := *p
	selected.AllowedChannelIds = allowed
	channel, err := selectChannelWithCapacity(&selected, group, 0)
	return channel, false, err
}

// Only measured channels compete on speed. With insufficient history the
// ordinary priority and weight rules break ties without sending any probes.
func bestImageChannels(allowed map[int]struct{}, metrics map[int]*model.VideoChannelMetrics, now int64) map[int]struct{} {
	const minAttempts = 3
	best := make(map[int]struct{})
	bestScore := math.Inf(1)
	for id := range allowed {
		m := metrics[id]
		if m == nil {
			continue
		}
		if m.ConsecutiveFailures >= 3 && now-m.LastFailureMS < (2*time.Minute).Milliseconds() {
			delete(allowed, id)
			continue
		}
		if m.Successes+m.Failures < minAttempts || m.TimedSuccesses == 0 {
			continue
		}
		score := successAdjustedTime(m.AverageSeconds, m.Successes, m.Failures)
		if score < bestScore {
			clear(best)
			bestScore = score
		}
		if score == bestScore {
			best[id] = struct{}{}
		}
	}
	if len(best) == 0 {
		return allowed
	}
	return best
}
