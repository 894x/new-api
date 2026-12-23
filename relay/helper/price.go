package helper

import (
	"cmp"
	"errors"
	"fmt"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/relayconvert/reasoning"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/billing_setting"
	"github.com/QuantumNous/new-api/setting/model_setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	hostreasoning "github.com/QuantumNous/new-api/setting/reasoning"
	hosttypes "github.com/QuantumNous/new-api/types"

	"github.com/gin-gonic/gin"
)

func modelPriceNotConfiguredError(c *gin.Context, modelName string, userId int) error {
	key := i18n.MsgRelayModelPriceNotConfigured
	if model.IsAdmin(userId) {
		key = i18n.MsgRelayModelPriceNotConfiguredAdmin
	}
	return errors.New(i18n.T(c, key, map[string]any{"Model": modelName}))
}

// HandleGroupRatio checks for "auto_group" in the context and updates the group ratio and relayInfo.UsingGroup if present
func HandleGroupRatio(ctx *gin.Context, relayInfo *relaycommon.RelayInfo) hosttypes.GroupRatioInfo {
	groupRatioInfo := hosttypes.GroupRatioInfo{
		GroupRatio:        1.0, // default ratio
		GroupSpecialRatio: -1,
	}

	// check auto group
	autoGroup, exists := ctx.Get("auto_group")
	if exists {
		logger.LogDebug(ctx, "final group: %s", autoGroup)
		relayInfo.UsingGroup = autoGroup.(string)
	}

	// check user group special ratio
	userGroupRatio, ok := relayInfo.ResolveModelGroupSpecialRatio()
	if !ok {
		userGroupRatio, ok = ratio_setting.GetGroupGroupRatio(relayInfo.UserGroup, relayInfo.UsingGroup)
	}
	if ok {
		// user group special ratio
		groupRatioInfo.GroupSpecialRatio = userGroupRatio
		groupRatioInfo.GroupRatio = userGroupRatio
		groupRatioInfo.HasSpecialRatio = true
	} else if len(relayInfo.CaptureGroupModelPrices()[relayInfo.UsingGroup]) == 0 {
		// normal group ratio
		groupRatioInfo.GroupRatio = ratio_setting.GetGroupRatio(relayInfo.UsingGroup)
	}

	return groupRatioInfo
}

func captureGroupModelDiscountSnapshot(info *relaycommon.RelayInfo) (bool, error) {
	snapshot, active, err := info.ResolveGroupModelDiscount()
	if err != nil {
		return false, err
	}
	if !active {
		info.GroupModelDiscountSnapshot = nil
		return false, nil
	}
	info.GroupModelDiscountSnapshot = &snapshot
	return true, nil
}

func keepPositiveOriginalQuotaLedgerEligible(rawOriginal float64, originalQuota int) int {
	if rawOriginal > 0 && originalQuota == 0 {
		return 1
	}
	return originalQuota
}

func originalQuotaBeforeGroup(rawOriginal float64, monthlyDiscountActive bool) (int, error) {
	originalQuota, clamp := common.QuotaFromFloatChecked(rawOriginal)
	if clamp != nil {
		// The pre-group value is only a billing input when the monthly policy is
		// active. Legacy billing must continue to validate its representable net
		// charge, while an unsafe informational original is discarded.
		if monthlyDiscountActive {
			return 0, clamp
		}
		return 0, nil
	}
	if monthlyDiscountActive {
		originalQuota = keepPositiveOriginalQuotaLedgerEligible(rawOriginal, originalQuota)
	}
	return originalQuota, nil
}

// ImagePriceConditions uses the client-facing Images API tier on both relays.
func ImagePriceConditions(image *dto.ImageRequest) map[string]any {
	return map[string]any{"size": cmp.Or(image.Size, "auto"), "quality": cmp.Or(image.Quality, "auto")}
}

func ModelPriceHelper(c *gin.Context, info *relaycommon.RelayInfo, promptTokens int, meta *types.TokenCountMeta) (hosttypes.PriceData, error) {
	if info != nil {
		if matched := resolveBillingModelName(info.GetOriginModelName()); matched != "" && matched != info.OriginModelName {
			info.BillingModelName = matched
		}
	}
	billingModelName := info.GetBillingModelName()
	modelPrice, usePrice := ratio_setting.GetModelPrice(billingModelName, false)

	groupRatioInfo := HandleGroupRatio(c, info)
	prices := info.CaptureGroupModelPrices()
	if len(prices) != 0 {
		info.GroupPriceGroup = info.UsingGroup
	}
	groupModelDiscountActive, err := captureGroupModelDiscountSnapshot(info)
	if err != nil {
		return hosttypes.PriceData{}, err
	}

	if len(prices[info.UsingGroup]) != 0 {
		price, found := prices.Resolve(info.UsingGroup, "")
		if !found {
			return hosttypes.PriceData{}, errors.New(i18n.T(c, i18n.MsgRelayGroupPriceVideoRequired))
		}
		image, isImage := info.Request.(*dto.ImageRequest)
		var conditions map[string]any
		if isImage && image != nil && len(price.Tiers) > 0 {
			conditions = ImagePriceConditions(image)
		}
		price, found = price.ResolveTier(conditions)
		if !found {
			return hosttypes.PriceData{}, modelPriceNotConfiguredError(c, billingModelName, info.UserId)
		}
		if price.Unit == ratio_setting.GroupModelPricePerSecond {
			return hosttypes.PriceData{}, errors.New(i18n.T(c, i18n.MsgRelayGroupPriceVideoRequired))
		}
		if price.Unit == ratio_setting.GroupModelPricePerImage && (!isImage || image == nil) {
			return hosttypes.PriceData{}, errors.New(i18n.T(c, i18n.MsgRelayGroupPriceImageRequired))
		}
		unitPrice := price.Price
		expr := fmt.Sprintf(`tier("request", fixed(%g))`, unitPrice)
		if price.Unit == ratio_setting.GroupModelPricePerImage {
			expr = fmt.Sprintf(`tier("image", fixed(%g)) * image_count`, unitPrice)
		}
		return modelPriceHelperTiered(c, info, billingModelName, promptTokens, groupRatioInfo, expr)
	}
	// Check if this model uses tiered_expr billing
	if billing_setting.GetBillingMode(billingModelName) == billing_setting.BillingModeTieredExpr {
		expr, found := billing_setting.GetBillingExpr(billingModelName)
		if !found {
			return hosttypes.PriceData{}, fmt.Errorf("model %s is configured as tiered_expr but has no billing expression", billingModelName)
		}
		return modelPriceHelperTiered(c, info, billingModelName, promptTokens, groupRatioInfo, expr)
	}

	var preConsumedQuota int
	var originalPreConsumedQuota int
	var quotaToPreConsumeBeforeGroup float64
	var modelRatio float64
	var completionRatio float64
	var cacheRatio float64
	var imageRatio float64
	var cacheCreationRatio float64
	var cacheCreationRatio5m float64
	var cacheCreationRatio1h float64
	var cacheCreationRatio12h float64
	var audioRatio float64
	var audioCompletionRatio float64
	var freeModel bool
	if !usePrice {
		preConsumeMultiplier, err := operation_setting.InputPreConsumeMultiplier()
		if err != nil {
			return hosttypes.PriceData{}, err
		}
		preConsumedTokens := float64(promptTokens) * preConsumeMultiplier
		var success bool
		var matchName string
		modelRatio, success, matchName = ratio_setting.GetModelRatio(billingModelName)
		if !success {
			acceptUnsetRatio := false
			if info.UserSetting.AcceptUnsetRatioModel {
				acceptUnsetRatio = true
			}
			if !acceptUnsetRatio {
				return hosttypes.PriceData{}, modelPriceNotConfiguredError(c, matchName, info.UserId)
			}
		}
		completionRatio = ratio_setting.GetCompletionRatio(billingModelName)
		cacheRatio, _ = ratio_setting.GetCacheRatio(billingModelName)
		cacheCreationRatio, _ = ratio_setting.GetCreateCacheRatio(billingModelName)
		cacheCreationRatio5m = cacheCreationRatio
		// 固定1h和5min缓存写入价格的比例
		cacheCreationRatio1h = cacheCreationRatio * hosttypes.ClaudeCacheCreation1hMultiplier
		cacheCreationRatio12h = cacheCreationRatio * hosttypes.OpenAICacheCreation12hMultiplier
		if common.CacheWriteSimulationApplies(c) && info.ChannelMeta != nil {
			policy := info.ChannelOtherSettings.CacheWriteSimulation
			_, simulated := common.ApplyCacheWriteSimulation(&dto.Usage{PromptTokens: promptTokens}, policy, false)
			if simulated > 0 {
				writeRatio := cacheCreationRatio5m
				if policy.TTL == "1h" {
					writeRatio = cacheCreationRatio1h
				}
				preConsumedTokens += float64(simulated) * max(writeRatio-1, 0) * preConsumeMultiplier
			}
		}
		imageRatio, _ = ratio_setting.GetImageRatio(billingModelName)
		audioRatio = ratio_setting.GetAudioRatio(billingModelName)
		audioCompletionRatio = ratio_setting.GetAudioCompletionRatio(billingModelName)
		rawOriginalPreConsumedQuota := float64(preConsumedTokens) * modelRatio
		quotaToPreConsumeBeforeGroup = rawOriginalPreConsumedQuota
		originalPreConsumedQuota, err = originalQuotaBeforeGroup(rawOriginalPreConsumedQuota, groupModelDiscountActive)
		if err != nil {
			return hosttypes.PriceData{}, err
		}
		ratio := modelRatio * groupRatioInfo.GroupRatio
		quota, err := common.QuotaFromFloatStrict(preConsumedTokens * ratio)
		if err != nil {
			return hosttypes.PriceData{}, err
		}
		preConsumedQuota = quota
		if _, image := info.Request.(*dto.ImageRequest); image {
			info.ImageQuotaBeforeGroup = preConsumedTokens * modelRatio
		}
	} else {
		if meta.ImagePriceRatio != 0 {
			modelPrice = modelPrice * meta.ImagePriceRatio
		}
		if _, image := info.Request.(*dto.ImageRequest); image {
			info.ImageQuotaBeforeGroup = modelPrice * common.QuotaPerUnit
		}
	}

	// check if free model pre-consume is disabled
	if !operation_setting.GetQuotaSetting().EnableFreeModelPreConsume {
		// if model price or ratio is 0, do not pre-consume quota
		if groupRatioInfo.GroupRatio == 0 {
			preConsumedQuota = 0
			freeModel = true
		} else if usePrice {
			if modelPrice == 0 {
				preConsumedQuota = 0
				freeModel = true
			}
		} else {
			if modelRatio == 0 {
				preConsumedQuota = 0
				freeModel = true
			}
		}
	}

	priceData := hosttypes.PriceData{
		FreeModel:                    freeModel,
		ModelPrice:                   modelPrice,
		ModelRatio:                   modelRatio,
		CompletionRatio:              completionRatio,
		GroupRatioInfo:               groupRatioInfo,
		UsePrice:                     usePrice,
		CacheRatio:                   cacheRatio,
		ImageRatio:                   imageRatio,
		AudioRatio:                   audioRatio,
		AudioCompletionRatio:         audioCompletionRatio,
		CacheCreationRatio:           cacheCreationRatio,
		CacheCreation5mRatio:         cacheCreationRatio5m,
		CacheCreation1hRatio:         cacheCreationRatio1h,
		CacheCreation12hRatio:        cacheCreationRatio12h,
		QuotaToPreConsume:            preConsumedQuota,
		OriginalQuotaToPreConsume:    originalPreConsumedQuota,
		QuotaToPreConsumeBeforeGroup: quotaToPreConsumeBeforeGroup,
	}
	if usePrice {
		for name, ratio := range meta.BillingRatios {
			priceData.AddOtherRatio(name, ratio)
		}
	}
	if request, image := info.Request.(*dto.ImageRequest); image {
		count, err := request.ImageCount(false)
		if err != nil {
			return hosttypes.PriceData{}, err
		}
		if usePrice {
			priceData.AddOtherRatio("n", float64(count))
		}
		if !usePrice {
			quota, err := common.QuotaFromFloatStrict(priceData.ApplyOtherRatiosToFloat(info.ImageQuotaBeforeGroup * groupRatioInfo.GroupRatio))
			if err != nil {
				return hosttypes.PriceData{}, err
			}
			priceData.QuotaToPreConsume = quota
			originalQuota, err := originalQuotaBeforeGroup(priceData.ApplyOtherRatiosToFloat(info.ImageQuotaBeforeGroup), groupModelDiscountActive)
			if err != nil {
				return hosttypes.PriceData{}, err
			}
			priceData.OriginalQuotaToPreConsume = originalQuota
			priceData.QuotaToPreConsumeBeforeGroup = priceData.ApplyOtherRatiosToFloat(info.ImageQuotaBeforeGroup)
		}
	}
	if usePrice {
		quotaToPreConsume := priceData.ApplyOtherRatiosToFloat(modelPrice * common.QuotaPerUnit * groupRatioInfo.GroupRatio)
		originalQuotaToPreConsume := priceData.ApplyOtherRatiosToFloat(modelPrice * common.QuotaPerUnit)
		originalQuota, err := originalQuotaBeforeGroup(originalQuotaToPreConsume, groupModelDiscountActive)
		if err != nil {
			return hosttypes.PriceData{}, err
		}
		quota, err := common.QuotaFromFloatStrict(quotaToPreConsume)
		if err != nil {
			return hosttypes.PriceData{}, err
		}
		priceData.QuotaToPreConsume = quota
		priceData.OriginalQuotaToPreConsume = originalQuota
		priceData.QuotaToPreConsumeBeforeGroup = originalQuotaToPreConsume
	}
	if groupModelDiscountActive {
		priceData.QuotaToPreConsume = priceData.OriginalQuotaToPreConsume
		priceData.FreeModel = priceData.OriginalQuotaToPreConsume == 0
	}

	if common.DebugEnabled {
		logger.LogDebug(c, "model_price_helper result: %s", priceData.ToSetting())
	}
	info.PriceData = priceData
	return priceData, nil
}

// ModelPriceHelperPerCall 按次/按量计费的 PriceHelper (MJ、Task)
func ModelPriceHelperPerCall(c *gin.Context, info *relaycommon.RelayInfo) (hosttypes.PriceData, error) {
	groupRatioInfo := HandleGroupRatio(c, info)
	groupModelDiscountActive, err := captureGroupModelDiscountSnapshot(info)
	if err != nil {
		return hosttypes.PriceData{}, err
	}

	var modelPrice float64
	var success bool
	if prices := info.CaptureGroupModelPrices(); len(prices[info.UsingGroup]) != 0 {
		price, found := prices.Resolve(info.UsingGroup, "")
		if !found || price.PriceUnset || price.Unit != ratio_setting.GroupModelPricePerRequest {
			return hosttypes.PriceData{}, modelPriceNotConfiguredError(c, info.OriginModelName, info.UserId)
		}
		modelPrice, success = price.Price, true
	} else {
		modelPrice, success = ratio_setting.GetModelPrice(info.OriginModelName, true)
	}
	usePrice := success
	var modelRatio float64

	if !success {
		defaultPrice, ok := ratio_setting.GetDefaultModelPriceMap()[info.OriginModelName]
		if ok {
			modelPrice = defaultPrice
			usePrice = true
		} else {
			var ratioSuccess bool
			var matchName string
			modelRatio, ratioSuccess, matchName = ratio_setting.GetModelRatio(info.OriginModelName)
			acceptUnsetRatio := false
			if info.UserSetting.AcceptUnsetRatioModel {
				acceptUnsetRatio = true
			}
			if !ratioSuccess && !acceptUnsetRatio {
				return hosttypes.PriceData{}, modelPriceNotConfiguredError(c, matchName, info.UserId)
			}
		}
	}

	var quota int
	var originalQuota int
	freeModel := false

	if usePrice {
		rawOriginalQuota := modelPrice * common.QuotaPerUnit
		originalQuota, err = originalQuotaBeforeGroup(rawOriginalQuota, groupModelDiscountActive)
		if err != nil {
			return hosttypes.PriceData{}, err
		}
		quota, err = common.QuotaFromFloatStrict(modelPrice * common.QuotaPerUnit * groupRatioInfo.GroupRatio)
		if err != nil {
			return hosttypes.PriceData{}, err
		}
		if !operation_setting.GetQuotaSetting().EnableFreeModelPreConsume {
			if groupRatioInfo.GroupRatio == 0 || modelPrice == 0 {
				quota = 0
				freeModel = true
			}
		}
	} else {
		// 按量计费：以模型倍率的一半作为预扣额度
		rawOriginalQuota := modelRatio / 2 * common.QuotaPerUnit
		originalQuota, err = originalQuotaBeforeGroup(rawOriginalQuota, groupModelDiscountActive)
		if err != nil {
			return hosttypes.PriceData{}, err
		}
		quota, err = common.QuotaFromFloatStrict(modelRatio / 2 * common.QuotaPerUnit * groupRatioInfo.GroupRatio)
		if err != nil {
			return hosttypes.PriceData{}, err
		}
		modelPrice = -1
		if !operation_setting.GetQuotaSetting().EnableFreeModelPreConsume {
			if groupRatioInfo.GroupRatio == 0 || modelRatio == 0 {
				quota = 0
				freeModel = true
			}
		}
	}

	priceData := hosttypes.PriceData{
		FreeModel:      freeModel,
		ModelPrice:     modelPrice,
		ModelRatio:     modelRatio,
		UsePrice:       usePrice,
		Quota:          quota,
		OriginalQuota:  originalQuota,
		GroupRatioInfo: groupRatioInfo,
	}
	return priceData, nil
}

func HasModelBillingConfig(modelName string, billingGroups ...string) bool {
	prices := ratio_setting.CaptureGroupModelPrices(modelName)
	for _, group := range billingGroups {
		if len(prices[group]) != 0 {
			return true
		}
	}
	if _, ok := ratio_setting.GetModelPrice(modelName, false); ok {
		return true
	}
	if _, ok, _ := ratio_setting.GetModelRatio(modelName); ok {
		return true
	}
	if billing_setting.GetBillingMode(modelName) != billing_setting.BillingModeTieredExpr {
		return false
	}
	expr, ok := billing_setting.GetBillingExpr(modelName)
	return ok && strings.TrimSpace(expr) != ""
}

// HasPriceOrRatioEntry reports whether name has a configured price, ratio, or
// tiered billing-mode entry after a single wildcard normalization. Self-use
// fallback does not count as a configured ratio.
func HasPriceOrRatioEntry(name string) bool {
	formatted := ratio_setting.FormatMatchingModelName(name)
	if _, ok := ratio_setting.GetModelPrice(formatted, false); ok {
		return true
	}
	if ratio_setting.HasConfiguredModelRatio(formatted) {
		return true
	}
	return billing_setting.GetBillingMode(formatted) == billing_setting.BillingModeTieredExpr
}

func resolveBillingModelName(origin string) string {
	var candidates []string
	if !reasoning.ParseModelModifiers(origin).HasModifiers() {
		candidates = append(candidates, origin)
	}
	candidates = append(candidates, hostreasoning.CanonicalBillingModelNames(origin)...)
	base := hostreasoning.BaseModelName(origin)
	// DeepSeek thinking tails (-none/-low/-max) bill at the base model's price,
	// with or without @ modifiers after them.
	if deepSeekBase, _, _, ok := reasoning.ParseDeepSeekV4ThinkingSuffix(base); ok && !model_setting.ShouldPreserveThinkingSuffix(base) {
		candidates = append(candidates, deepSeekBase)
	}
	candidates = append(candidates, base)

	seen := make(map[string]struct{}, len(candidates))
	matched := ""
	for _, name := range candidates {
		if name == "" {
			continue
		}
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		if HasPriceOrRatioEntry(name) {
			matched = name
			break
		}
	}
	if matched == "" {
		matched = base
	}
	return matched
}

func modelPriceHelperTiered(c *gin.Context, info *relaycommon.RelayInfo, billingModelName string, promptTokens int, groupRatioInfo hosttypes.GroupRatioInfo, exprStr string) (hosttypes.PriceData, error) {
	if info.RelayFormat == types.RelayFormatOpenAIImage {
		if imageExpr, ok := billing_setting.ImageRelayExpression(exprStr); ok {
			exprStr = imageExpr
		}
	}
	exprHash := billingexpr.ExprHashString(exprStr)
	usedVars := billingexpr.UsedVarsByHash(exprStr, exprHash)
	if usedVars["u"] {
		return hosttypes.PriceData{}, errors.New(i18n.T(c, i18n.MsgRelayTaskUsagePriceUnsupported, map[string]any{"Model": billingModelName}))
	}
	fixedPricing := billingexpr.UsesFixedPricingByHash(exprStr, exprHash)
	value, _ := c.Get(jsplugin.ContextKeyRelayEndpoint)
	// Plain task prices are USD, whereas ordinary relay expressions are per
	// million. A cost configuration must never change this safety check.
	if endpoint, ok := value.(jsplugin.PinnedEndpoint); ok && !fixedPricing && endpoint.Model == billingModelName &&
		len(endpoint.Candidates) > 0 && !billing_setting.UsesTokenMeter(exprStr) {
		return hosttypes.PriceData{}, errors.New(i18n.T(c, i18n.MsgRelaySharedTaskPriceNeedsOverride, map[string]any{"Model": billingModelName}))
	}
	if info.RelayFormat == types.RelayFormatOpenAIRealtime && fixedPricing {
		return hosttypes.PriceData{}, fmt.Errorf("fixed pricing is not supported for Realtime requests")
	}

	preConsumeMultiplier, err := operation_setting.InputPreConsumeMultiplier()
	if err != nil {
		return hosttypes.PriceData{}, err
	}

	requestInput, err := ResolveIncomingBillingExprRequestInput(c, info)
	if err != nil {
		return hosttypes.PriceData{}, err
	}
	if usedVars["image_count"] {
		requestInput, err = ResolveImageBillingRequestInput(c, info, requestInput)
		if err != nil {
			return hosttypes.PriceData{}, err
		}
	}

	estimatedParams := billingexpr.TokenParams{
		P:   float64(promptTokens),
		C:   0,
		Len: float64(promptTokens),
	}
	rawCost, trace, err := billingexpr.RunExprWithRequest(exprStr, estimatedParams, requestInput)
	if err != nil {
		return hosttypes.PriceData{}, fmt.Errorf("model %s tiered expr run failed: %w", billingModelName, err)
	}
	if common.CacheWriteSimulationApplies(c) && info.ChannelMeta != nil {
		usage, simulated := common.ApplyCacheWriteSimulation(&dto.Usage{PromptTokens: promptTokens}, info.ChannelOtherSettings.CacheWriteSimulation, false)
		if simulated > 0 {
			params := service.BuildTieredTokenParams(usage, false, billingexpr.UsedVarsByHash(exprStr, exprHash))
			cost, simulatedTrace, err := billingexpr.RunExprWithRequest(exprStr, params, requestInput)
			if err != nil {
				return hosttypes.PriceData{}, fmt.Errorf("model %s cache-write reservation failed: %w", billingModelName, err)
			}
			if cost > rawCost {
				rawCost, trace = cost, simulatedTrace
			}
		}
	}

	// Expression coefficients are $/1M tokens prices; convert to quota the same way per-call billing does.
	quotaBeforeGroup := rawCost / 1_000_000 * common.QuotaPerUnit
	// Scale the reservation, preserving the expression's context-length tier
	// and leaving actual settlement and fixed request prices unchanged.
	if trace.BillingUnit != billingexpr.BillingUnitRequest {
		quotaBeforeGroup *= preConsumeMultiplier
	}
	originalPreConsumedQuota, originalClamp := common.QuotaRoundChecked(quotaBeforeGroup)
	if originalClamp != nil {
		if info.GroupModelDiscountSnapshot != nil {
			return hosttypes.PriceData{}, originalClamp
		}
		originalPreConsumedQuota = 0
	} else if info.GroupModelDiscountSnapshot != nil {
		originalPreConsumedQuota = keepPositiveOriginalQuotaLedgerEligible(quotaBeforeGroup, originalPreConsumedQuota)
	}
	preConsumedQuota, err := billingexpr.QuotaRoundStrict(quotaBeforeGroup * groupRatioInfo.GroupRatio)
	if err != nil {
		return hosttypes.PriceData{}, err
	}

	freeModel := false
	if !operation_setting.GetQuotaSetting().EnableFreeModelPreConsume {
		if groupRatioInfo.GroupRatio == 0 {
			preConsumedQuota = 0
			freeModel = true
		}
	}

	snapshot := &billingexpr.BillingSnapshot{
		EstimatedImageCount:       trace.ImageCount,
		BillingMode:               billing_setting.BillingModeTieredExpr,
		ModelName:                 billingModelName,
		ExprString:                exprStr,
		ExprHash:                  exprHash,
		GroupRatio:                groupRatioInfo.GroupRatio,
		EstimatedPromptTokens:     promptTokens,
		EstimatedCompletionTokens: 0,
		PreConsumeMultiplier:      preConsumeMultiplier,
		EstimatedQuotaBeforeGroup: quotaBeforeGroup,
		EstimatedQuotaAfterGroup:  preConsumedQuota,
		EstimatedTier:             trace.MatchedTier,
		EstimatedBillingUnit:      trace.BillingUnit,
		EstimatedFixedPrice:       trace.FixedPrice,
		QuotaPerUnit:              common.QuotaPerUnit,
		ExprVersion:               billingexpr.ExprVersion(exprStr),
	}
	info.TieredBillingSnapshot = snapshot
	info.BillingRequestInput = &requestInput

	priceData := hosttypes.PriceData{
		FreeModel:                 freeModel,
		GroupRatioInfo:            groupRatioInfo,
		QuotaToPreConsume:         preConsumedQuota,
		OriginalQuotaToPreConsume: originalPreConsumedQuota,
	}
	if info.GroupModelDiscountSnapshot != nil {
		priceData.QuotaToPreConsume = originalPreConsumedQuota
		priceData.FreeModel = originalPreConsumedQuota == 0
	}

	logger.LogDebug(c, "model_price_helper_tiered result: model=%s preConsume=%d quotaBeforeGroup=%.2f groupRatio=%.2f tier=%s", billingModelName, preConsumedQuota, quotaBeforeGroup, groupRatioInfo.GroupRatio, trace.MatchedTier)

	info.PriceData = priceData
	return priceData, nil
}
