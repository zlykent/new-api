package model

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"

	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/setting/billing_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"gorm.io/gorm"
)

// tenantPricingValues 从租户保存的 ModelPricing 中取出指定模型的定价配置。
// 键名既支持模型原名，也兼容与公共定价一致的别名键。
func tenantPricingValues(pricing JSONObject, name string) (PricingValues, bool) {
	if len(pricing) == 0 {
		return nil, false
	}
	raw, exists := pricing[name]
	if !exists {
		alias := ratio_setting.FormatMatchingModelName(name)
		if alias == name {
			return nil, false
		}
		raw, exists = pricing[alias]
		if !exists {
			return nil, false
		}
	}
	var value map[string]any
	switch typed := raw.(type) {
	case PricingValues:
		value = typed
	case JSONObject:
		value = typed
	case map[string]any:
		value = typed
	default:
		return nil, false
	}
	if value == nil {
		return nil, false
	}
	result := make(PricingValues, len(value))
	maps.Copy(result, value)
	return result, true
}

// TenantModelPricing 返回请求租户上下文中最近一层为该模型保存的定价配置。
// 项目覆盖团队，团队覆盖组织；命中一层后不再继承其他层的配置。
func TenantModelPricing(tenant *TenantContext, name string) (PricingValues, bool) {
	if tenant == nil {
		return nil, false
	}
	var layers []*TenantPolicy
	if tenant.Project != nil {
		layers = append(layers, &tenant.Project.TenantPolicy)
	}
	if tenant.Team != nil {
		layers = append(layers, &tenant.Team.TenantPolicy)
	}
	if tenant.Organization != nil {
		layers = append(layers, &tenant.Organization.TenantPolicy)
	}
	for _, policy := range layers {
		if values, ok := tenantPricingValues(policy.ModelPricing, name); ok {
			return values, true
		}
	}
	return nil, false
}

// TenantEffectiveModelPricing 返回租户配置展开后的生效定价。
// 租户未配置该模型时返回 false，由调用方回退到公共定价。
func TenantEffectiveModelPricing(tenant *TenantContext, name string) (PricingValues, bool) {
	configured, ok := TenantModelPricing(tenant, name)
	if !ok {
		return nil, false
	}
	return effectiveModelPricingFromConfig(name, configured), true
}

// TenantHasPriceOrRatioEntry 判断租户是否为该模型配置了固定价格、倍率或表达式计费。
func TenantHasPriceOrRatioEntry(tenant *TenantContext, name string) bool {
	configured, ok := TenantModelPricing(tenant, name)
	if !ok {
		return false
	}
	if _, hasPrice := configured["ModelPrice"]; hasPrice {
		return true
	}
	if _, hasRatio := configured["ModelRatio"]; hasRatio {
		return true
	}
	effective := effectiveModelPricingFromConfig(name, configured)
	return effective["billing_setting.billing_mode"] == billing_setting.BillingModeTieredExpr
}

func normalizeTenantPricingScope(scope string, ownerId int) (string, error) {
	normalized := strings.ToLower(strings.TrimSpace(scope))
	switch normalized {
	case ResourceScopeOrganization, ResourceScopeTeam, ResourceScopeProject:
	default:
		return "", fmt.Errorf("model pricing scope %q is not supported", scope)
	}
	if ownerId <= 0 {
		return "", fmt.Errorf("%s id is required", normalized)
	}
	return normalized, nil
}

func tenantPricingEntity(scope string) any {
	switch scope {
	case ResourceScopeOrganization:
		return &Organization{}
	case ResourceScopeTeam:
		return &Team{}
	case ResourceScopeProject:
		return &Project{}
	default:
		return nil
	}
}

func readTenantModelPricing(db *gorm.DB, scope string, ownerId int, forUpdate bool) (JSONObject, error) {
	entity := tenantPricingEntity(scope)
	if entity == nil {
		return nil, fmt.Errorf("model pricing scope %q is not supported", scope)
	}
	query := db.Model(entity).Select("model_pricing").Where("id = ?", ownerId)
	if forUpdate {
		query = lockForUpdate(query)
	}
	var row struct {
		ModelPricing JSONObject `gorm:"column:model_pricing"`
	}
	if err := query.Take(&row).Error; err != nil {
		return nil, err
	}
	if row.ModelPricing == nil {
		return JSONObject{}, nil
	}
	return row.ModelPricing, nil
}

func writeTenantModelPricing(tx *gorm.DB, scope string, ownerId int, pricing JSONObject) error {
	entity := tenantPricingEntity(scope)
	if entity == nil {
		return fmt.Errorf("model pricing scope %q is not supported", scope)
	}
	if len(pricing) == 0 {
		pricing = nil
	}
	result := tx.Model(entity).Where("id = ?", ownerId).Update("model_pricing", pricing)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

// GetTenantModelPricingSnapshot 返回指定租户实体的模型定价快照。
// 未在租户保存过配置的模型会返回公共定价作为编辑基线，但版本号取空配置，
// 这样首次保存仍走版本校验；租户覆盖保存后版本号对应租户自身配置。
func GetTenantModelPricingSnapshot(scope string, ownerId int, names []string) (*ModelPricingSnapshot, error) {
	scope, err := normalizeTenantPricingScope(scope, ownerId)
	if err != nil {
		return nil, err
	}
	stored, err := readTenantModelPricing(DB, scope, ownerId, false)
	if err != nil {
		return nil, err
	}
	values, _, _, err := readModelPricingMaps(DB)
	if err != nil {
		return nil, err
	}
	names = slices.Clone(names)
	if len(names) == 0 {
		for name := range stored {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	result := &ModelPricingSnapshot{Entries: make([]ModelPricingEntry, 0, len(names)), Options: make(map[string]string), EmptyVersion: ModelPricingVersion(PricingValues{})}
	generation := jsplugin.DefaultRegistry.Generation()
	for _, name := range names {
		if configured, hasStored := tenantPricingValues(stored, name); hasStored {
			result.Entries = append(result.Entries, buildModelPricingEntry(generation, name, configured, effectiveModelPricingFromConfig(name, configured)))
			continue
		}
		configured := modelPricingValues(values, name)
		entry := buildModelPricingEntry(generation, name, configured, effectiveModelPricing(values, name))
		entry.Version = result.EmptyVersion
		result.Entries = append(result.Entries, entry)
	}
	return result, nil
}

// PreviewTenantModelPricing 校验租户定价草稿并返回展开后的生效定价。
func PreviewTenantModelPricing(scope string, ownerId int, name string, draft PricingValues) (PricingValues, error) {
	if draft == nil {
		return nil, errors.New("pricing draft is required")
	}
	scope, err := normalizeTenantPricingScope(scope, ownerId)
	if err != nil {
		return nil, err
	}
	stored, err := readTenantModelPricing(DB, scope, ownerId, false)
	if err != nil {
		return nil, err
	}
	previous, ok := tenantPricingValues(stored, name)
	if !ok {
		previous = PricingValues{}
	}
	if err := validateModelPricing(name, draft, previous); err != nil {
		return nil, err
	}
	return effectiveModelPricingFromConfig(name, draft), nil
}

// UpdateTenantModelPricing 保存租户级模型定价，Reset 会移除租户覆盖并回退公共定价。
func UpdateTenantModelPricing(scope string, ownerId int, changes []ModelPricingChange) error {
	if len(changes) == 0 {
		return errors.New("select model pricing changes before saving")
	}
	seen := make(map[string]bool)
	for _, change := range changes {
		if seen[change.ModelName] {
			return errors.New("duplicate model pricing change")
		}
		seen[change.ModelName] = true
		if change.ExpectedVersion == "" {
			return ErrModelPricingConflict
		}
	}
	scope, err := normalizeTenantPricingScope(scope, ownerId)
	if err != nil {
		return err
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		stored, err := readTenantModelPricing(tx, scope, ownerId, true)
		if err != nil {
			return err
		}
		updated := make(JSONObject, len(stored)+len(changes))
		maps.Copy(updated, stored)
		for _, change := range changes {
			previous, ok := tenantPricingValues(updated, change.ModelName)
			if !ok {
				previous = PricingValues{}
			}
			if ModelPricingVersion(previous) != change.ExpectedVersion {
				return fmt.Errorf("%w: %s", ErrModelPricingConflict, change.ModelName)
			}
			alias := ratio_setting.FormatMatchingModelName(change.ModelName)
			delete(updated, change.ModelName)
			if alias != change.ModelName {
				delete(updated, alias)
			}
			if change.Reset || len(change.Pricing) == 0 {
				continue
			}
			if err := validateModelPricing(change.ModelName, change.Pricing, previous); err != nil {
				return err
			}
			updated[change.ModelName] = map[string]any(change.Pricing)
		}
		return writeTenantModelPricing(tx, scope, ownerId, updated)
	})
}

// removeTenantModelPricing 在事务中删除租户实体上指定模型名的定价覆盖，供模型删除联动使用。
func removeTenantModelPricing(tx *gorm.DB, scope string, ownerId int, names map[string]struct{}) error {
	stored, err := readTenantModelPricing(tx, scope, ownerId, true)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		return err
	}
	changed := false
	for name := range names {
		if _, exists := stored[name]; exists {
			delete(stored, name)
			changed = true
		}
		alias := ratio_setting.FormatMatchingModelName(name)
		if alias != name {
			if _, exists := stored[alias]; exists {
				delete(stored, alias)
				changed = true
			}
		}
	}
	if !changed {
		return nil
	}
	return writeTenantModelPricing(tx, scope, ownerId, stored)
}

// PreviewTenantModelPricingConversion 为租户定价草稿生成表达式计费转换预览。
func PreviewTenantModelPricingConversion(scope string, ownerId int, name string, draft PricingValues) (*ModelPricingConversion, error) {
	if draft == nil {
		return nil, errors.New("pricing draft is required")
	}
	scope, err := normalizeTenantPricingScope(scope, ownerId)
	if err != nil {
		return nil, err
	}
	stored, err := readTenantModelPricing(DB, scope, ownerId, false)
	if err != nil {
		return nil, err
	}
	previous, ok := tenantPricingValues(stored, name)
	if !ok {
		previous = PricingValues{}
	}
	validate := func(values PricingValues) error {
		return validateModelPricing(name, values, previous)
	}
	previewLegacy := func(values PricingValues) (PricingValues, error) {
		if err := validateModelPricing(name, values, previous); err != nil {
			return nil, err
		}
		return effectiveModelPricingFromConfig(name, values), nil
	}
	return previewModelPricingConversion(name, draft, validate, previewLegacy)
}
