package service

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
)

const (
	multiKeyRenewal = "multi_key_renewal"
	multiKeyDenied  = "multi_key_denied"
)

// A different node may have activated wallets since the last channel-cache
// refresh. Never send a legacy request on a stale, unmetered credential.
func ManagedMultiKeyChannel(channel *model.Channel) (bool, error) {
	if !channel.ChannelInfo.IsMultiKey {
		return false, nil
	}
	if channel.ChannelInfo.MultiKeyManaged || !common.MemoryCacheEnabled {
		return channel.ChannelInfo.MultiKeyManaged, nil
	}
	current, err := model.GetChannelById(channel.Id, true)
	if err != nil {
		return false, err
	}
	if !current.ChannelInfo.IsMultiKey || current.Key != channel.Key || current.Status != common.ChannelStatusEnabled {
		return false, model.ErrMultiKeyUnavailable
	}
	return current.ChannelInfo.MultiKeyManaged, nil
}

// Long streams must outlive the abandoned-request timeout. Only copy the
// identity into the renewal worker; Gin reuses its context after the request.
func KeepRequestMultiKey(c *gin.Context) {
	lease := model.GetMultiKeyLease(c)
	if lease == nil {
		return
	}
	ctx, stop := context.WithCancel(context.Background())
	c.Set(multiKeyRenewal, stop)
	go func(identity model.MultiKeyLease) {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if err := model.RenewMultiKeyLease(&identity); err != nil {
					common.SysError("multi-key lease renewal failed: " + err.Error())
				}
			}
		}
	}(model.MultiKeyLease{ID: lease.ID, ChannelID: lease.ChannelID, KeyID: lease.KeyID})
}

// Successful task insertion transfers ownership by clearing the request lease.
// All other exits, including validation failures, retries and panics, release it.
func ReleaseRequestMultiKey(c *gin.Context) {
	if value, ok := c.Get(multiKeyRenewal); ok {
		if stop, ok := value.(context.CancelFunc); ok {
			stop()
			c.Set(multiKeyRenewal, nil)
		}
	}
	lease := model.GetMultiKeyLease(c)
	if lease == nil {
		return
	}
	model.SetMultiKeyLease(c, nil)
	model.SetMultiKeyCost(c, nil)
	if err := model.ReleaseMultiKeyLease(lease); err != nil {
		common.SysError("multi-key lease release failed: " + err.Error())
	}
}

func MultiKeyRejected(c *gin.Context, keyID string) bool {
	rejected, _ := c.Get(multiKeyDenied)
	keys, _ := rejected.(map[string]bool)
	return keys[keyID]
}

// A positive balance can still be smaller than the final request estimate.
// Retry from the beginning of provider preparation, before signing a payload.
func (p *RetryParam) RejectMultiKey(channelID int) bool {
	c := p.Ctx
	lease := model.GetMultiKeyLease(c)
	if lease == nil || lease.ChannelID != channelID || common.GetContextKeyString(c, constant.ContextKeyMultiKeyPinnedTaskKey) != "" || MultiKeyRejected(c, lease.KeyID) {
		return false
	}
	rejected, _ := c.Get(multiKeyDenied)
	keys, _ := rejected.(map[string]bool)
	if keys == nil {
		keys = make(map[string]bool)
		c.Set(multiKeyDenied, keys)
	}
	keys[lease.KeyID] = true
	ReleaseRequestMultiKey(c)
	if trail := c.GetStringSlice("use_channel"); len(trail) > 0 {
		c.Set("use_channel", trail[:len(trail)-1])
	}
	p.MultiKeyRetryChannel = channelID
	return true
}

// Reuse capacity exclusions across static, smart, image and video selection.
// A local skip consumes no upstream attempt or same-channel retry allowance.
func (p *RetryParam) SkipMultiKeyChannel(channelID int) bool {
	if p.Capacity == nil {
		p.Capacity = &ChannelCapacityState{blocked: make(map[int]struct{}), eligible: make(map[int]struct{})}
	}
	state := p.Capacity
	if _, seen := state.blocked[channelID]; seen {
		return false
	}
	state.blocked[channelID] = struct{}{}
	state.eligible[channelID] = struct{}{}
	if state.selectedGroup == "" {
		state.selectedGroup = common.GetContextKeyString(p.Ctx, constant.ContextKeyAutoGroup)
	}
	if !p.RetryAfterCapacityDenial() {
		return false
	}
	p.IncreaseRetry()
	RequestPolicy(p.Ctx).AddEvent(PolicyEvent{ChannelID: channelID, Decision: PolicyDecision{Action: "skip", Reason: "multi_key_unavailable", Source: "local"}})
	return true
}

// Use the same procurement probes as settlement, with estimated input and
// validated outbound image quantity. Never use the customer's net deduction.
func ReserveRelayMultiKey(c *gin.Context, info *relaycommon.RelayInfo) error {
	lease := model.GetMultiKeyLease(c)
	if lease == nil || !lease.BalanceEnabled {
		return nil
	}
	snapshot := model.GetMultiKeyCost(c)
	if snapshot == nil || !info.HasChannelMeta() || info.ChannelId != lease.ChannelID {
		return errors.New("missing multi-key upstream cost snapshot")
	}
	before := info.PriceData.QuotaToPreConsumeBeforeGroup
	if snap := info.TieredBillingSnapshot; snap != nil {
		before = snap.EstimatedQuotaBeforeGroup
	}
	if before < 0 || math.IsNaN(before) || math.IsInf(before, 0) {
		return errors.New("invalid multi-key cost estimate")
	}
	usage := &dto.Usage{PromptTokens: info.GetEstimatePromptTokens()}
	vars := billingexpr.UsedVars(snapshot.Expression)
	// No upstream image count exists before dispatch. Freeze request params,
	// then pass the validated quantity separately, just like actual settlement.
	tokens, input, err := relayCostInput(info, usage, nil, false)(map[string]bool{"param": vars["param"]})
	if err != nil {
		return err
	}
	if _, isImage := info.Request.(*dto.ImageRequest); isImage {
		count := info.RequestedImageCount()
		if count < 1 || count > dto.MaxImageN {
			return errors.New("invalid multi-key image count")
		}
		input.ImageCount = &count
		if snapshot.CostUnit == model.CostPerImage {
			input.Usage = map[string]any{"image_count": float64(count)}
		}
	}
	usd, err := snapshot.EstimateMultiKeyUSD(tokens, input, decimal.NewFromFloat(before))
	if err != nil {
		return err
	}
	return model.ReserveMultiKeyLease(lease, usd)
}
