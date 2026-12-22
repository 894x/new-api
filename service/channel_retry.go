package service

import (
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/gin-gonic/gin"
)

const channelRetryPolicyContextKey = "user_channel_retry_times"

type channelRetry struct {
	group string
	id    int
	limit *int
	used  int
}

// Reapplying the policy during channel setup must not refill the same budget.
func (p *RetryParam) ApplyChannelRetryPolicy(group string, channelID int) error {
	if p.MediaRetry != nil {
		p.channelRetry = channelRetry{group: group, id: channelID}
		return nil
	}
	if p.Ctx != nil && common.GetContextKeyInt(p.Ctx, constant.ContextKeyTokenBoundChannelId) > 0 {
		// The binding already enforces a single attempt independently of pool settings.
		return nil
	}
	if group == "auto" {
		group = common.GetContextKeyString(p.Ctx, constant.ContextKeyAutoGroup)
	}
	routing, err := p.UserChannelRoutingForGroup(group)
	if err != nil {
		return err
	}
	// A user pool replaces shared membership. A blank limit in the active
	// pool always inherits the global budget, even after switching channels.
	limit := routing[channelID].RetryTimes
	if len(routing) == 0 {
		pool, err := p.ModelRoutingPool(group)
		if err != nil {
			return err
		}
		entry, _ := pool.ChannelByID(channelID)
		limit = entry.RetryTimes
	}
	if p.channelRetry.group != group || p.channelRetry.id != channelID {
		p.channelRetry = channelRetry{group: group, id: channelID}
	}
	p.channelRetry.limit = limit
	if p.Ctx != nil {
		p.Ctx.Set(channelRetryPolicyContextKey, limit)
	}
	return nil
}

func (p *RetryParam) MaxRetries() int {
	if p.MediaRetry != nil {
		return p.MediaRetry.MaxRetries
	}
	if p.channelRetry.limit != nil {
		return *p.channelRetry.limit
	}
	return common.RetryTimes
}

// RemainingRetries keeps the current channel's retries independent of the
// group's fallback budget. Zero explicitly disables retries, including failover.
func (p *RetryParam) RemainingRetries() int {
	if p.MediaRetry != nil {
		return p.MediaRetry.MaxRetries - p.AttemptIndex
	}
	if limit := p.channelRetry.limit; limit != nil {
		remaining := *limit - p.channelRetry.used
		if remaining > 0 || *limit == 0 {
			return remaining
		}
		if _, pinned, _ := GetChannelConstraints(p.Ctx).ResolvedPin(); pinned {
			return 0
		}
	}
	return common.RetryTimes - p.GetRetry()
}

// ChannelRetryOverride distinguishes inheritance from explicitly disabling
// retries with zero. A channel switch must replace even a previous override.
func ChannelRetryOverride(c *gin.Context) (int, bool) {
	if c == nil {
		return 0, false
	}
	value, ok := c.Get(channelRetryPolicyContextKey)
	limit, typed := value.(*int)
	if !ok || !typed || limit == nil {
		return 0, false
	}
	return *limit, true
}
