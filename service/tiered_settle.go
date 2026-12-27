package service

import (
	"fmt"
	"net/http"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	hosttypes "github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
)

// Resolve procurement inputs lazily, with token categories chosen by the
// upstream expression independently of the categories used for retail pricing.
func relayCostInput(info *relaycommon.RelayInfo, usage *dto.Usage, realtime *dto.RealtimeUsage, claude bool) func(map[string]bool) (billingexpr.TokenParams, billingexpr.RequestInput, error) {
	return func(vars map[string]bool) (billingexpr.TokenParams, billingexpr.RequestInput, error) {
		var input billingexpr.RequestInput
		if info.BillingRequestInput != nil {
			input = *info.BillingRequestInput
		} else {
			input.Headers = info.RequestHeaders
			if vars["param"] {
				if info.Request == nil {
					return billingexpr.TokenParams{}, input, fmt.Errorf("missing pricing request")
				}
				var err error
				if image, ok := info.Request.(*dto.ImageRequest); ok {
					input.Body, err = common.Marshal(map[string]any{"model": image.Model, "n": info.RequestedImageCount(), "size": image.Size, "quality": image.Quality, "parameters": image.BillingParameters})
				} else {
					input.Body, err = common.Marshal(info.Request)
				}
				if err != nil {
					return billingexpr.TokenParams{}, input, err
				}
			}
		}
		if vars["image_count"] {
			count := info.UpstreamImageCount
			if count < 1 || count > dto.MaxImageN {
				return billingexpr.TokenParams{}, input, fmt.Errorf("missing pricing image count")
			}
			input.ImageCount = &count
		}
		if realtime != nil {
			return buildRealtimeTieredTokenParams(realtime, vars), input, nil
		}
		if usage == nil {
			return billingexpr.TokenParams{}, input, fmt.Errorf("missing pricing usage")
		}
		return BuildTieredTokenParams(usage, claude, vars), input, nil
	}
}

// TieredResultWrapper wraps billingexpr.TieredResult for use at the service layer.
type TieredResultWrapper = billingexpr.TieredResult

// BuildTieredTokenParams constructs billingexpr.TokenParams from a dto.Usage,
// normalizing P and C so they mean "tokens not separately priced by the
// expression". Sub-categories (cache, image, audio) are only subtracted
// when the expression references them via their own variable.
//
// GPT-format APIs report prompt_tokens / completion_tokens as totals that
// include all sub-categories (cache, image, audio). Claude-format APIs
// report them as text-only. This function normalizes to text-only when
// sub-categories are separately priced.
//
// Unpriced Claude writes retain the original input quantity when neither
// cache-write variable is used. Explicit short-write prices inherit TTL factors.
func BuildTieredTokenParams(usage *dto.Usage, isClaudeUsageSemantic bool, usedVars map[string]bool) billingexpr.TokenParams {
	p := float64(usage.PromptTokens)
	c := float64(usage.CompletionTokens)
	cr := float64(usage.PromptTokensDetails.CachedTokens)
	cacheCreationTotal, cacheCreation5m, cacheCreation1h := usage.CacheCreationTokenCounts()
	cc := float64(cacheCreationTotal - cacheCreation1h)
	cc1h := float64(cacheCreation1h)
	cc12h := float64(0)

	img := float64(usage.PromptTokensDetails.ImageTokens)
	imgCR := float64(0)
	if usedVars["img_cr"] && !isClaudeUsageSemantic {
		details := usage.PromptTokensDetails.CachedTokensDetails
		if details != nil && details.ImageTokens != nil {
			cachedImage := *details.ImageTokens
			cached := usage.PromptTokensDetails.CachedTokens
			image := usage.PromptTokensDetails.ImageTokens
			valid := cachedImage >= 0 && cached >= cachedImage && image >= cachedImage &&
				cached <= usage.PromptTokens && image <= usage.PromptTokens-(cached-cachedImage)
			if valid {
				remaining := cached - cachedImage
				for _, count := range []*int{details.TextTokens, details.AudioTokens} {
					if count == nil {
						continue
					}
					if *count < 0 || *count > remaining {
						valid = false
						break
					}
					remaining -= *count
				}
			}
			if valid {
				imgCR = float64(cachedImage)
				cr -= imgCR
				img -= imgCR
			} else {
				common.SysError(common.LogText("invalid image cache token breakdown; using aggregate cache billing"))
			}
		}
	}
	ai := float64(usage.PromptTokensDetails.AudioTokens)
	imgO := float64(usage.CompletionTokenDetails.ImageTokens)
	ao := float64(usage.CompletionTokenDetails.AudioTokens)

	// len = total input context length for tier condition evaluation.
	// Non-Claude: prompt_tokens already includes everything.
	// Claude: input_tokens is text-only, so add cache read + cache creation.
	inputLen := p
	if isClaudeUsageSemantic {
		inputLen = p + cr + cc + cc1h
	}

	if isClaudeUsageSemantic {
		// Anthropic input excludes cache reads and writes. When they have no
		// separate price, merge those tokens into the input category instead.
		if !usedVars["cr"] {
			p += cr
		}
		if !usedVars["cc1h"] {
			// Only measured Claude writes inherit the short-write multiplier.
			// Simulation is opt-in per TTL, just as in the admission estimate.
			if usedVars["cc"] && !usage.CacheWriteSimulated {
				cc += cc1h * hosttypes.ClaudeCacheCreation1hMultiplier
			} else {
				p += cc1h
			}
			cc1h = 0
		}
		if !usedVars["cc"] {
			p += cc
			cc = 0
		}
	} else {
		if usedVars["cr"] {
			p -= cr
		}
		// prompt_tokens counts every cache write once. A 12h write without
		// its own price joins cc at twice its count; ccTokens keeps the real
		// count that cc takes out of p, and an unpriced cc leaves p the extra.
		cc12h = float64(min(usage.PromptTokensDetails.CacheWrite12hTokens(), cacheCreationTotal-cacheCreation5m-cacheCreation1h))
		cc -= cc12h
		ccTokens := cc
		if usedVars["cc12h"] {
			p -= cc12h
		} else {
			ccTokens += cc12h
			cc += cc12h * hosttypes.OpenAICacheCreation12hMultiplier
			cc12h = 0
		}
		if usedVars["cc"] {
			p -= ccTokens
		} else {
			p += cc - ccTokens
			cc = 0
		}
		if usedVars["cc1h"] {
			p -= cc1h
		}
		if usedVars["img"] {
			p -= img
		}
		if usedVars["img_cr"] {
			p -= imgCR
		}
		if usedVars["ai"] {
			p -= ai
		}
		if usedVars["img_o"] {
			c -= imgO
		}
		if usedVars["ao"] {
			c -= ao
		}
	}

	// OpenAI cache-write usage reports unadjusted prefix counts, so cr + cc can
	// exceed the prompt and drive the remainder negative. Clamp at zero.
	if p < 0 {
		p = 0
	}
	if c < 0 {
		c = 0
	}

	return billingexpr.TokenParams{
		P:     p,
		C:     c,
		Len:   inputLen,
		CR:    cr,
		CC:    cc,
		CC1h:  cc1h,
		CC12h: cc12h,
		Img:   img,
		ImgCR: imgCR,
		ImgO:  imgO,
		AI:    ai,
		AO:    ao,
	}
}

func refreshTieredBillingGroup(relayInfo *relaycommon.RelayInfo) (*billingexpr.BillingSnapshot, error) {
	if relayInfo == nil {
		return nil, nil
	}
	snap := relayInfo.TieredBillingSnapshot
	if snap == nil || snap.BillingMode != "tiered_expr" {
		return nil, nil
	}

	groupRatio := relayInfo.PriceData.GroupRatioInfo.GroupRatio
	if snap.GroupRatio == groupRatio {
		return snap, nil
	}

	estimatedQuotaAfterGroup := snap.EstimatedQuotaBeforeGroup * groupRatio
	estimatedQuota, err := billingexpr.QuotaRoundStrict(estimatedQuotaAfterGroup)
	if err != nil {
		return nil, err
	}
	snap.GroupRatio = groupRatio
	snap.EstimatedQuotaAfterGroup = estimatedQuota
	return snap, nil
}

// PrepareTieredBillingForSelectedGroup refreshes routing-dependent billing
// state before an upstream attempt. An existing session reserves any higher
// estimate before sending. If the initial group was free and skipped
// pre-consume, switching to a paid group creates the session at that point.
func PrepareTieredBillingForSelectedGroup(c *gin.Context, relayInfo *relaycommon.RelayInfo) *types.NewAPIError {
	groupModelSnapshot, groupModelDiscountActive, groupModelErr := relayInfo.ResolveGroupModelDiscount()
	if groupModelErr != nil {
		return types.NewErrorWithStatusCode(
			groupModelErr,
			types.ErrorCodeModelPriceError,
			http.StatusBadRequest,
			types.ErrOptionWithSkipRetry(),
		)
	}
	if groupModelDiscountActive {
		relayInfo.GroupModelDiscountSnapshot = &groupModelSnapshot
	} else {
		relayInfo.GroupModelDiscountSnapshot = nil
	}

	snap, err := refreshTieredBillingGroup(relayInfo)
	if err != nil {
		return types.NewErrorWithStatusCode(
			err,
			types.ErrorCodeModelPriceError,
			http.StatusBadRequest,
			types.ErrOptionWithSkipRetry(),
		)
	}
	if snap != nil && snap.GroupRatio == 0 && !groupModelDiscountActive {
		// Paid-to-free keeps FreeModel as-is: FreeModel means "pre-consume was
		// skipped", which is not true once a session exists, and settlement
		// already yields 0 for a zero group ratio.
		return nil
	}

	targetQuota := 0
	if groupModelDiscountActive {
		// Monthly tier selection is based on the true pre-GroupRatio amount.
		// Reserving that amount is conservative because configured discount
		// ratios cannot exceed 1.
		targetQuota = relayInfo.PriceData.OriginalQuotaToPreConsume
		relayInfo.PriceData.QuotaToPreConsume = targetQuota
	} else if snap != nil {
		targetQuota = snap.EstimatedQuotaAfterGroup
	} else {
		// Legacy prices freeze their unrounded admission estimate too. Reprice
		// only the group factor, without rereading mutable model prices or
		// dividing an already-rounded (possibly zero) initial reservation.
		targetQuota, err = common.QuotaFromFloatStrict(relayInfo.PriceData.QuotaToPreConsumeBeforeGroup * relayInfo.PriceData.GroupRatioInfo.GroupRatio)
		if err != nil {
			return types.NewErrorWithStatusCode(err, types.ErrorCodeModelPriceError, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
		}
		relayInfo.PriceData.QuotaToPreConsume = targetQuota
	}
	// Input-only estimates can be zero for output-priced models. Monthly
	// settlement still needs a session, including after a free-group retry.
	if targetQuota <= 0 && !groupModelDiscountActive {
		return nil
	}

	// The selected group is paid; clear a FreeModel flag frozen when the
	// initial group was free so downstream state stays consistent.
	relayInfo.PriceData.FreeModel = false

	if relayInfo.Billing == nil {
		return PreConsumeBilling(c, targetQuota, relayInfo)
	}
	if _, modelContract := relayInfo.ResolveModelGroupSpecialRatio(); modelContract || ParameterPolicy(c) != nil || len(relayInfo.CaptureGroupModelPrices()[relayInfo.UsingGroup]) != 0 {
		err = relayInfo.Billing.ReserveForAdmission(targetQuota)
	} else {
		err = relayInfo.Billing.Reserve(targetQuota)
	}
	if err != nil {
		return types.NewError(err, types.ErrorCodeUpdateDataError, types.ErrOptionWithSkipRetry())
	}
	relayInfo.FinalPreConsumedQuota = relayInfo.Billing.GetPreConsumedQuota()
	return nil
}

// TryTieredSettle checks if the request uses tiered_expr billing and, if so,
// computes the actual quota using the captured BillingSnapshot. Returns:
//   - ok=true, quota, result  when tiered billing applies
//   - ok=false, 0, nil        when it doesn't (caller should fall through to existing logic)
func TryTieredSettle(relayInfo *relaycommon.RelayInfo, params billingexpr.TokenParams) (ok bool, quota int, result *billingexpr.TieredResult) {
	snap := relayInfo.TieredBillingSnapshot
	if snap == nil || snap.BillingMode != "tiered_expr" {
		return false, 0, nil
	}

	requestInput := billingexpr.RequestInput{}
	if relayInfo.BillingRequestInput != nil {
		requestInput = *relayInfo.BillingRequestInput
	}
	if relayInfo.BillingImageCount != nil {
		requestInput.ImageCount = relayInfo.BillingImageCount
	} else if snap.EstimatedImageCount != nil {
		requestInput.ImageCount = snap.EstimatedImageCount
	}

	tr, err := billingexpr.ComputeTieredQuotaWithRequest(snap, params, requestInput)
	if err != nil {
		quota = relayInfo.FinalPreConsumedQuota
		if quota <= 0 {
			quota = snap.EstimatedQuotaAfterGroup
		}
		return true, quota, nil
	}

	// Surface any single-request saturation from settlement onto RelayInfo so the
	// consume log records it under admin_info, regardless of which caller
	// (text, audio, WSS) consumes the returned quota. First non-nil wins.
	noteQuotaClamp(relayInfo, tr.Clamp)

	return true, tr.ActualQuotaAfterGroup, &tr
}

// A failed evaluation retains the reservation and its estimated billing unit.
// Successful evaluations always use the actual branch, including zero prices.
func isFixedPriceSettlement(info *relaycommon.RelayInfo, result *billingexpr.TieredResult) bool {
	if result != nil {
		return result.BillingUnit == billingexpr.BillingUnitRequest
	}
	snap := info.TieredBillingSnapshot
	return snap != nil && snap.BillingMode == "tiered_expr" && snap.EstimatedBillingUnit == billingexpr.BillingUnitRequest
}
