package service

import (
	"cmp"
	"crypto/sha256"
	"errors"
	"math/rand/v2"
	"net/http"
	"slices"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/gin-gonic/gin"
)

const multiKeyPrefixEnabled = "multi_key_prefix_enabled"

// Missing procurement pricing can be fixed on the channel. It still allows
// the normal capacity fallback to consider another eligible provider.
type multiKeyCostRequired string

func (e multiKeyCostRequired) Error() string { return string(e) }
func (multiKeyCostRequired) Unwrap() error   { return model.ErrMultiKeyUnavailable }

// The channel's credential list may be reordered or extended independently of
// the actual upstream configuration. Only the selected wallet participates in
// this version, and neither the credential nor the public ID is stored in Redis.
func chatPrefixKeyIdentity(upstream [sha256.Size]byte, walletID int64, keyID string) chatPrefixChannel {
	return chatPrefixChannel{ID: int(walletID), Version: sha256.Sum256(append(upstream[:], keyID...))}
}

func multiKeyPrefixMatches(c *gin.Context, channel *model.Channel, modelName string, wallets []model.MultiKeyWallet) map[int]ChatPrefixMatch {
	group := common.GetContextKeyString(c, constant.ContextKeyUsingGroup)
	if group == "auto" {
		group = common.GetContextKeyString(c, constant.ContextKeyAutoGroup)
	}
	if group == "" || group == "auto" {
		return nil
	}
	body, _ := common.GetContextKeyType[[]byte](c, constant.ContextKeySelectionRequestBody)
	param := RetryParam{
		Ctx: c, ModelName: modelName, TokenGroup: group, RequestBody: body,
		DynamicRoutingEligible: common.GetContextKeyBool(c, constant.ContextKeyDynamicRoutingEligible),
	}
	request := param.chatPrefixRequest()
	if request == nil || !param.chatPrefixRoutingEnabled(group) {
		return nil
	}
	scope := chatPrefixScope{
		UserID: common.GetContextKeyInt(c, constant.ContextKeyUserId), Group: group, Model: modelName, KeyPool: channel.Id,
	}
	ids := make([]int, len(wallets))
	for i := range wallets {
		ids[i] = int(wallets[i].ID)
	}
	stored, _ := lookupChatPrefixes(c, scope, request, ids)
	if len(stored) == 0 {
		return nil
	}
	upstream := chatPrefixUpstreamVersion(channel, "")
	matches := make(map[int]ChatPrefixMatch)
	for i, wallet := range wallets {
		identity := chatPrefixKeyIdentity(upstream, wallet.ID, wallet.KeyID)
		if match, found := stored[identity]; found && match.MatchedBytes >= min(1024, match.HistoryBytes, request.Bytes) {
			matches[i] = match
		}
	}
	return matches
}

// AcquireMultiKey selects and admits one upstream attempt. The caller owns the
// resulting lease until settlement, release or transfer to an asynchronous task.
func AcquireMultiKey(c *gin.Context, channel *model.Channel, modelName string) (string, int, *types.NewAPIError) {
	return acquireMultiKey(c, channel, modelName, "")
}

// AcquirePinnedMultiKey never substitutes a different account for an existing
// provider task, even when that account's concurrency or balance is exhausted.
func AcquirePinnedMultiKey(c *gin.Context, channel *model.Channel, modelName, key string) (string, int, *types.NewAPIError) {
	if key == "" {
		return "", 0, types.NewErrorWithStatusCode(model.ErrMultiKeyUnavailable, types.ErrorCodeChannelNoAvailableKey, http.StatusServiceUnavailable)
	}
	return acquireMultiKey(c, channel, modelName, key)
}

func acquireMultiKey(c *gin.Context, channel *model.Channel, modelName, pinned string) (string, int, *types.NewAPIError) {
	wallets, err := model.ListMultiKeyWallets(model.DB, channel)
	if err != nil {
		return "", 0, types.NewError(err, types.ErrorCodeGetChannelFailed, types.ErrOptionWithSkipRetry())
	}
	snapshot := model.CaptureMultiKeyCost(channel.Id, modelName)
	model.SetMultiKeyCost(c, snapshot)
	var matches map[int]ChatPrefixMatch
	if channel.ChannelInfo.MultiKeyPrefix && pinned == "" {
		matches = multiKeyPrefixMatches(c, channel, modelName, wallets)
	}
	lock := model.GetChannelPollingLock(channel.Id)
	lock.Lock()
	// Another node can disable or remove a credential while the replicated
	// channel cache still holds its old slots. Do not pair a new list with an
	// old provider configuration or a wallet from a different position.
	current, err := model.GetChannelById(channel.Id, true)
	if err != nil {
		lock.Unlock()
		return "", 0, types.NewError(err, types.ErrorCodeGetChannelFailed, types.ErrOptionWithSkipRetry())
	}
	info := &current.ChannelInfo
	if !info.IsMultiKey || !info.MultiKeyManaged || current.Status != common.ChannelStatusEnabled || current.Key != channel.Key {
		lock.Unlock()
		return "", 0, types.NewErrorWithStatusCode(model.ErrMultiKeyUnavailable, types.ErrorCodeChannelNoAvailableKey, http.StatusServiceUnavailable)
	}
	if !info.MultiKeyPrefix {
		matches = nil
	}
	keys := channel.GetKeys()
	start := 0
	var cursor *int
	if info.MultiKeyMode == constant.MultiKeyModePolling && pinned == "" {
		defer lock.Unlock()
		cursor = &info.MultiKeyPollingIndex
		if common.MemoryCacheEnabled {
			cursor = model.ManagedPollingCursor(channel.Id, *cursor)
		}
		if *cursor >= 0 && *cursor < len(keys) {
			start = *cursor
		}
	} else {
		lock.Unlock()
	}
	missingCost := false
	candidates := make([]int, 0, len(keys))
	for offset := range keys {
		i := (start + offset) % len(keys)
		if keys[i] == "" || pinned != "" && keys[i] != pinned {
			continue
		}
		if status, found := info.MultiKeyStatusList[i]; found && status != common.ChannelStatusEnabled {
			continue
		}
		wallet := &wallets[i]
		if MultiKeyRejected(c, wallet.KeyID) || wallet.BalanceEnabled && wallet.BalanceNano <= wallet.ReservedNano ||
			wallet.MaxConcurrency > 0 && wallet.InFlight >= wallet.MaxConcurrency {
			continue
		}
		if wallet.BalanceEnabled && snapshot == nil {
			missingCost = true
			continue
		}
		candidates = append(candidates, i)
	}
	// Stable sorting retains the legacy mode within every prefix tier. If a
	// competing replica wins the final slot, try the next best tier as well.
	if info.MultiKeyMode == constant.MultiKeyModeRandom && pinned == "" {
		rand.Shuffle(len(candidates), func(i, j int) { candidates[i], candidates[j] = candidates[j], candidates[i] })
	}
	if len(matches) > 0 {
		slices.SortStableFunc(candidates, func(i, j int) int {
			return cmp.Compare(matches[j].MatchedBytes, matches[i].MatchedBytes)
		})
	}
	for _, i := range candidates {
		lease, err := model.AcquireMultiKeyLease(&wallets[i])
		if errors.Is(err, model.ErrMultiKeyUnavailable) {
			continue
		}
		if err != nil {
			return "", 0, types.NewError(err, types.ErrorCodeGetChannelFailed, types.ErrOptionWithSkipRetry())
		}
		if lease.BalanceEnabled && snapshot == nil {
			// Balance tracking was enabled between listing and admission.
			missingCost = true
			if err := model.ReleaseMultiKeyLease(lease); err != nil {
				return "", 0, types.NewError(err, types.ErrorCodeGetChannelFailed, types.ErrOptionWithSkipRetry())
			}
			continue
		}
		lease.ReleaseOnSubmit = info.MultiKeyReleaseOnSubmit
		model.SetMultiKeyLease(c, lease)
		c.Set(multiKeyPrefixEnabled, info.MultiKeyPrefix)
		if cursor != nil {
			*cursor = (i + 1) % len(keys)
			if !common.MemoryCacheEnabled {
				if err := current.SaveChannelInfo(); err != nil {
					common.SysError("failed to persist multi-key polling position: " + err.Error())
				}
			}
		}
		reason := string(info.MultiKeyMode)
		if pinned != "" {
			reason = "pinned"
		} else if matches[i].MatchedBytes > 0 {
			reason = "prefix"
		}
		c.Set("multi_key_route", reason)
		return keys[i], i, nil
	}
	reason := model.ErrMultiKeyUnavailable
	if missingCost {
		reason = multiKeyCostRequired(i18n.T(c, i18n.MsgMultiKeyCostRequired))
	}
	return "", 0, types.NewErrorWithStatusCode(reason, types.ErrorCodeChannelNoAvailableKey, http.StatusServiceUnavailable)
}
