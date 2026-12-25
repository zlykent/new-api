package helper

import (
	"errors"
	"fmt"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/relayconvert/reasoning"
	"github.com/QuantumNous/new-api/relaykit/types"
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
	userGroupRatio, ok := ratio_setting.GetGroupGroupRatio(relayInfo.UserGroup, relayInfo.UsingGroup)
	if ok {
		// user group special ratio
		groupRatioInfo.GroupSpecialRatio = userGroupRatio
		groupRatioInfo.GroupRatio = userGroupRatio
		groupRatioInfo.HasSpecialRatio = true
	} else {
		// normal group ratio
		groupRatioInfo.GroupRatio = ratio_setting.GetGroupRatio(relayInfo.UsingGroup)
	}

	return groupRatioInfo
}

// TenantContextFromGin 返回请求上下文携带的租户信息，无租户上下文的请求返回 nil。
func TenantContextFromGin(c *gin.Context) *model.TenantContext {
	if c == nil {
		return nil
	}
	tenant, _ := common.GetContextKeyType[*model.TenantContext](c, constant.ContextKeyTenantInfo)
	return tenant
}

// pricingNumber 读取定价配置中的数值项。
func pricingNumber(values model.PricingValues, key string) (float64, bool) {
	switch number := values[key].(type) {
	case float64:
		return number, true
	case float32:
		return float64(number), true
	case int:
		return float64(number), true
	case int64:
		return float64(number), true
	default:
		return 0, false
	}
}

// pricingNumberOr 读取定价配置中的数值项，缺失或类型不符时返回回退值。
func pricingNumberOr(values model.PricingValues, key string, fallback float64) float64 {
	if number, ok := pricingNumber(values, key); ok {
		return number
	}
	return fallback
}

func pricingString(values model.PricingValues, key string) string {
	expression, _ := values[key].(string)
	return expression
}

func pricingPluginExpression(values model.PricingValues, pluginKey string) (string, bool) {
	var expression string
	var exists bool
	switch variants := values[billing_setting.PluginBillingExprOption].(type) {
	case map[string]any:
		var expressionValue any
		expressionValue, exists = variants[pluginKey]
		expression, _ = expressionValue.(string)
	case map[string]string:
		expression, exists = variants[pluginKey]
	default:
		return "", false
	}
	return expression, exists && strings.TrimSpace(expression) != ""
}

// TenantBillingMode 返回租户上下文对模型生效的计费模式；租户未配置该模型时回退公共配置。
func TenantBillingMode(tenant *model.TenantContext, modelName string) string {
	if effective, ok := model.TenantEffectiveModelPricing(tenant, modelName); ok {
		if pricingString(effective, "billing_setting.billing_mode") == billing_setting.BillingModeTieredExpr {
			return billing_setting.BillingModeTieredExpr
		}
		return billing_setting.BillingModeRatio
	}
	return billing_setting.GetBillingMode(modelName)
}

// TenantBillingExpr 返回租户上下文对模型生效的计费表达式；租户未配置该模型时回退公共配置。
func TenantBillingExpr(tenant *model.TenantContext, modelName string) (string, bool) {
	if effective, ok := model.TenantEffectiveModelPricing(tenant, modelName); ok {
		if pricingString(effective, "billing_setting.billing_mode") != billing_setting.BillingModeTieredExpr {
			return "", false
		}
		expression := pricingString(effective, "billing_setting.billing_expr")
		return expression, strings.TrimSpace(expression) != ""
	}
	return billing_setting.GetBillingExpr(modelName)
}

// TenantPluginBillingExpr 返回租户上下文对模型生效的插件计费表达式。
// 模型在租户层存在定价配置时仅使用租户配置的插件覆盖，不再继承公共插件表达式。
func TenantPluginBillingExpr(tenant *model.TenantContext, pluginKey, modelName string) (string, bool) {
	if effective, ok := model.TenantEffectiveModelPricing(tenant, modelName); ok {
		return pricingPluginExpression(effective, pluginKey)
	}
	return billing_setting.GetPluginBillingExpr(pluginKey, modelName)
}

// TenantTaskBillingExpr 是 ResolveTaskBillingExpr 的租户定价版本：
// 租户为模型保存了定价时按租户配置解析插件覆盖与模型表达式，否则回退公共配置。
func TenantTaskBillingExpr(tenant *model.TenantContext, pluginKey, modelName, mappedModel string) (expression string, overridden, ok bool) {
	if pluginKey != "" {
		if expr, found := TenantPluginBillingExpr(tenant, pluginKey, modelName); found {
			return expr, true, true
		}
		if mappedModel != "" && mappedModel != modelName {
			if expr, found := TenantPluginBillingExpr(tenant, pluginKey, mappedModel); found {
				return expr, true, true
			}
		}
	}
	if TenantBillingMode(tenant, modelName) == billing_setting.BillingModeTieredExpr {
		expression, ok = TenantBillingExpr(tenant, modelName)
		return expression, false, ok
	}
	if mappedModel != "" && mappedModel != modelName && TenantBillingMode(tenant, mappedModel) == billing_setting.BillingModeTieredExpr {
		expression, ok = TenantBillingExpr(tenant, mappedModel)
		return expression, false, ok && strings.TrimSpace(expression) != ""
	}
	return "", false, false
}

func ModelPriceHelper(c *gin.Context, info *relaycommon.RelayInfo, promptTokens int, meta *types.TokenCountMeta) (hosttypes.PriceData, error) {
	tenant := TenantContextFromGin(c)
	if info != nil {
		if matched := resolveBillingModelName(tenant, info.GetOriginModelName()); matched != "" && matched != info.OriginModelName {
			info.BillingModelName = matched
		}
	}
	billingModelName := info.GetBillingModelName()
	tenantPricing, hasTenantPricing := model.TenantEffectiveModelPricing(tenant, billingModelName)
	var modelPrice float64
	var usePrice bool
	if hasTenantPricing {
		modelPrice, usePrice = pricingNumber(tenantPricing, "ModelPrice")
	} else {
		modelPrice, usePrice = ratio_setting.GetModelPrice(billingModelName, false)
	}

	groupRatioInfo := HandleGroupRatio(c, info)

	billingMode := billing_setting.GetBillingMode(billingModelName)
	if hasTenantPricing {
		billingMode = pricingString(tenantPricing, "billing_setting.billing_mode")
		if billingMode == "" {
			billingMode = billing_setting.BillingModeRatio
		}
	}
	// Check if this model uses tiered_expr billing
	if billingMode == billing_setting.BillingModeTieredExpr {
		return modelPriceHelperTiered(c, info, billingModelName, promptTokens, groupRatioInfo, tenant)
	}

	var preConsumedQuota int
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
		if hasTenantPricing {
			modelRatio, success = pricingNumber(tenantPricing, "ModelRatio")
			matchName = ratio_setting.FormatMatchingModelName(billingModelName)
		} else {
			modelRatio, success, matchName = ratio_setting.GetModelRatio(billingModelName)
		}
		if !success {
			acceptUnsetRatio := false
			if info.UserSetting.AcceptUnsetRatioModel {
				acceptUnsetRatio = true
			}
			if !acceptUnsetRatio {
				return hosttypes.PriceData{}, modelPriceNotConfiguredError(c, matchName, info.UserId)
			}
		}
		if hasTenantPricing {
			completionRatio = pricingNumberOr(tenantPricing, "CompletionRatio", ratio_setting.GetCompletionRatio(billingModelName))
			cacheRatio = pricingNumberOr(tenantPricing, "CacheRatio", ratio_setting.DefaultCacheRatio)
			cacheCreationRatio = pricingNumberOr(tenantPricing, "CreateCacheRatio", ratio_setting.DefaultCreateCacheRatio)
			imageRatio = pricingNumberOr(tenantPricing, "ImageRatio", ratio_setting.DefaultImageRatio)
			audioRatio = pricingNumberOr(tenantPricing, "AudioRatio", 1)
			audioCompletionRatio = pricingNumberOr(tenantPricing, "AudioCompletionRatio", 1)
		} else {
			completionRatio = ratio_setting.GetCompletionRatio(billingModelName)
			cacheRatio, _ = ratio_setting.GetCacheRatio(billingModelName)
			cacheCreationRatio, _ = ratio_setting.GetCreateCacheRatio(billingModelName)
			imageRatio, _ = ratio_setting.GetImageRatio(billingModelName)
			audioRatio = ratio_setting.GetAudioRatio(billingModelName)
			audioCompletionRatio = ratio_setting.GetAudioCompletionRatio(billingModelName)
		}
		cacheCreationRatio5m = cacheCreationRatio
		// 固定1h和5min缓存写入价格的比例
		cacheCreationRatio1h = cacheCreationRatio * hosttypes.ClaudeCacheCreation1hMultiplier
		cacheCreationRatio12h = cacheCreationRatio * hosttypes.OpenAICacheCreation12hMultiplier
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
		FreeModel:             freeModel,
		ModelPrice:            modelPrice,
		ModelRatio:            modelRatio,
		CompletionRatio:       completionRatio,
		GroupRatioInfo:        groupRatioInfo,
		UsePrice:              usePrice,
		CacheRatio:            cacheRatio,
		ImageRatio:            imageRatio,
		AudioRatio:            audioRatio,
		AudioCompletionRatio:  audioCompletionRatio,
		CacheCreationRatio:    cacheCreationRatio,
		CacheCreation5mRatio:  cacheCreationRatio5m,
		CacheCreation1hRatio:  cacheCreationRatio1h,
		CacheCreation12hRatio: cacheCreationRatio12h,
		QuotaToPreConsume:     preConsumedQuota,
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
		}
	}
	if usePrice {
		quotaToPreConsume := priceData.ApplyOtherRatiosToFloat(modelPrice * common.QuotaPerUnit * groupRatioInfo.GroupRatio)
		quota, err := common.QuotaFromFloatStrict(quotaToPreConsume)
		if err != nil {
			return hosttypes.PriceData{}, err
		}
		priceData.QuotaToPreConsume = quota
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
	tenant := TenantContextFromGin(c)

	var modelPrice float64
	var usePrice bool
	var modelRatio float64
	if tenantPricing, hasTenantPricing := model.TenantEffectiveModelPricing(tenant, info.OriginModelName); hasTenantPricing {
		if price, ok := pricingNumber(tenantPricing, "ModelPrice"); ok {
			modelPrice, usePrice = price, true
		} else {
			var ratioSuccess bool
			modelRatio, ratioSuccess = pricingNumber(tenantPricing, "ModelRatio")
			matchName := ratio_setting.FormatMatchingModelName(info.OriginModelName)
			acceptUnsetRatio := false
			if info.UserSetting.AcceptUnsetRatioModel {
				acceptUnsetRatio = true
			}
			if !ratioSuccess && !acceptUnsetRatio {
				return hosttypes.PriceData{}, modelPriceNotConfiguredError(c, matchName, info.UserId)
			}
		}
	} else {
		var success bool
		modelPrice, success = ratio_setting.GetModelPrice(info.OriginModelName, true)
		usePrice = success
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
	}

	var quota int
	freeModel := false

	if usePrice {
		var err error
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
		var err error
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
		GroupRatioInfo: groupRatioInfo,
	}
	return priceData, nil
}

func HasModelBillingConfig(modelName string) bool {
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

// HasModelBillingConfigForTenant 判断租户上下文下模型是否存在可计费配置。
// 租户为模型保存了定价时只看租户生效配置，未配置时回退公共配置。
func HasModelBillingConfigForTenant(tenant *model.TenantContext, modelName string) bool {
	if effective, ok := model.TenantEffectiveModelPricing(tenant, modelName); ok {
		if _, hasPrice := pricingNumber(effective, "ModelPrice"); hasPrice {
			return true
		}
		if _, hasRatio := pricingNumber(effective, "ModelRatio"); hasRatio {
			return true
		}
		if pricingString(effective, "billing_setting.billing_mode") != billing_setting.BillingModeTieredExpr {
			return false
		}
		return strings.TrimSpace(pricingString(effective, "billing_setting.billing_expr")) != ""
	}
	return HasModelBillingConfig(modelName)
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

func resolveBillingModelName(tenant *model.TenantContext, origin string) string {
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
		_, tenantConfigured := model.TenantModelPricing(tenant, name)
		if tenantConfigured || HasPriceOrRatioEntry(name) {
			matched = name
			break
		}
	}
	if matched == "" {
		matched = base
	}
	return matched
}

func modelPriceHelperTiered(c *gin.Context, info *relaycommon.RelayInfo, billingModelName string, promptTokens int, groupRatioInfo hosttypes.GroupRatioInfo, tenant *model.TenantContext) (hosttypes.PriceData, error) {
	exprStr, ok := TenantBillingExpr(tenant, billingModelName)
	if !ok {
		return hosttypes.PriceData{}, fmt.Errorf("model %s is configured as tiered_expr but has no billing expression", billingModelName)
	}
	exprHash := billingexpr.ExprHashString(exprStr)
	usedVars := billingexpr.UsedVarsByHash(exprStr, exprHash)
	if usedVars["u"] {
		return hosttypes.PriceData{}, errors.New(i18n.T(c, i18n.MsgRelayTaskUsagePriceUnsupported, map[string]any{"Model": billingModelName}))
	}
	fixedPricing := billingexpr.UsesFixedPricingByHash(exprStr, exprHash)
	value, _ := c.Get(jsplugin.ContextKeyRelayEndpoint)
	if endpoint, ok := value.(jsplugin.PinnedEndpoint); ok && !fixedPricing {
		for _, candidate := range endpoint.Candidates {
			pluginKey := candidate.Plugin.Meta.Key
			if _, overridden := TenantPluginBillingExpr(tenant, pluginKey, endpoint.Model); overridden {
				continue
			}
			if _, overridden := TenantPluginBillingExpr(tenant, pluginKey, endpoint.MappedModel); endpoint.MappedModel != "" && overridden {
				continue
			}
			taskBillingModel := endpoint.Model
			if TenantBillingMode(tenant, taskBillingModel) != billing_setting.BillingModeTieredExpr {
				taskBillingModel = endpoint.MappedModel
			}
			// Task expressions return USD; ordinary expressions return USD *
			// 1M. Even a constant without u() cannot safely serve both contracts.
			if taskBillingModel == billingModelName {
				return hosttypes.PriceData{}, errors.New(i18n.T(c, i18n.MsgRelaySharedTaskPriceNeedsOverride, map[string]any{"Model": billingModelName, "Plugin": pluginKey}))
			}
		}
	}
	if info.RelayFormat == types.RelayFormatOpenAIRealtime && fixedPricing {
		return hosttypes.PriceData{}, fmt.Errorf("fixed pricing is not supported for Realtime requests")
	}

	preConsumeMultiplier, err := operation_setting.InputPreConsumeMultiplier()
	if err != nil {
		return hosttypes.PriceData{}, err
	}

	requestInput, err := ResolveIncomingBillingExprRequestInput(c, info, usedVars["param"])
	if err != nil {
		return hosttypes.PriceData{}, err
	}
	if usedVars["image_count"] {
		requestInput, err = ResolveImageBillingRequestInput(c, info, requestInput)
		if err != nil {
			return hosttypes.PriceData{}, err
		}
	}

	rawCost, trace, err := billingexpr.RunExprByHashWithRequest(exprStr, exprHash, billingexpr.TokenParams{
		P:   float64(promptTokens),
		C:   0,
		Len: float64(promptTokens),
	}, requestInput)
	if err != nil {
		return hosttypes.PriceData{}, fmt.Errorf("model %s tiered expr run failed: %w", billingModelName, err)
	}

	// Expression coefficients are $/1M tokens prices; convert to quota the same way per-call billing does.
	quotaBeforeGroup := rawCost / 1_000_000 * common.QuotaPerUnit
	// Scale the reservation, preserving the expression's context-length tier
	// and leaving actual settlement and fixed request prices unchanged.
	if trace.BillingUnit != billingexpr.BillingUnitRequest {
		quotaBeforeGroup *= preConsumeMultiplier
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
		FreeModel:         freeModel,
		GroupRatioInfo:    groupRatioInfo,
		QuotaToPreConsume: preConsumedQuota,
	}

	logger.LogDebug(c, "model_price_helper_tiered result: model=%s preConsume=%d quotaBeforeGroup=%.2f groupRatio=%.2f tier=%s", billingModelName, preConsumedQuota, quotaBeforeGroup, groupRatioInfo.GroupRatio, trace.MatchedTier)

	info.PriceData = priceData
	return priceData, nil
}
