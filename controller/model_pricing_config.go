package controller

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

func GetModelPricingConfig(c *gin.Context) {
	snapshot, err := model.GetModelPricingSnapshot(c.QueryArray("model"))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, snapshot)
}

func GetModelPricingIssues(c *gin.Context) {
	issues, err := model.GetModelPricingIssues("")
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, issues)
}

func PreviewModelPricingConversion(c *gin.Context) {
	var request struct {
		ModelName string              `json:"model_name"`
		Pricing   model.PricingValues `json:"pricing"`
	}
	if err := common.DecodeJson(c.Request.Body, &request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
		return
	}
	preview, err := model.PreviewModelPricingConversion(request.ModelName, request.Pricing)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, preview)
}

func PreviewModelPricing(c *gin.Context) {
	var request struct {
		ModelName string              `json:"model_name"`
		Pricing   model.PricingValues `json:"pricing"`
	}
	if err := common.DecodeJson(c.Request.Body, &request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
		return
	}
	preview, err := model.PreviewModelPricing(request.ModelName, request.Pricing)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, model.ModelPricingDescription{
		Effective:      preview,
		CacheWriteMode: model.ResolveCacheWriteMode(request.ModelName, request.Pricing),
		BillingDetails: model.ResolveLegacyBillingDetails(request.ModelName, preview, request.Pricing),
	})
}

func UpdateModelPricingConfig(c *gin.Context) {
	var request struct {
		Changes []model.ModelPricingChange `json:"changes"`
	}
	if err := common.DecodeJson(c.Request.Body, &request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
		return
	}
	if err := model.UpdateModelPricing(request.Changes); err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, model.ErrModelPricingConflict) {
			status = http.StatusConflict
		}
		c.JSON(status, gin.H{"success": false, "message": err.Error()})
		return
	}
	names := make([]string, 0, len(request.Changes))
	for _, change := range request.Changes {
		names = append(names, change.ModelName)
	}
	recordManageAudit(c, "model.pricing.update", map[string]any{"models": names})
	common.ApiSuccess(c, gin.H{"updated_models": names})
}

// authorizeModelPricingScope 校验当前用户能否读取或修改指定归属范围的模型定价。
// 公共定价仅超级管理员可操作；组织/团队/项目定价由对应归属的管理者操作。
func authorizeModelPricingScope(c *gin.Context, scope string, ownerId int) (string, int, bool) {
	normalized, normalizedId, err := service.NormalizeResourceScopeInput(scope, ownerId)
	if err != nil {
		common.ApiError(c, err)
		return "", 0, false
	}
	if normalized == model.ResourceScopePublic {
		if c.GetInt("role") < common.RoleRootUser {
			c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "Model pricing is managed by a super administrator."})
			return "", 0, false
		}
		return normalized, normalizedId, true
	}
	membership, ok := loadRequestTenantScope(c)
	if !ok {
		return "", 0, false
	}
	if !membership.CanManage(normalized, normalizedId) {
		denyTenantScope(c)
		return "", 0, false
	}
	return normalized, normalizedId, true
}

// GetScopedModelPricingConfig 按资源归属返回模型定价快照，供模型页按归属查询。
func GetScopedModelPricingConfig(c *gin.Context) {
	ownerId := 0
	if raw := strings.TrimSpace(c.Query("owner_id")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil {
			common.ApiError(c, err)
			return
		}
		ownerId = parsed
	}
	scope, normalizedId, ok := authorizeModelPricingScope(c, c.Query("owner_scope"), ownerId)
	if !ok {
		return
	}
	var (
		snapshot *model.ModelPricingSnapshot
		err      error
	)
	if scope == model.ResourceScopePublic {
		snapshot, err = model.GetModelPricingSnapshot(c.QueryArray("model"))
	} else {
		snapshot, err = model.GetTenantModelPricingSnapshot(scope, normalizedId, c.QueryArray("model"))
	}
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, snapshot)
}

// PreviewScopedModelPricing 按资源归属校验定价草稿并返回生效描述。
func PreviewScopedModelPricing(c *gin.Context) {
	var request struct {
		OwnerScope string              `json:"owner_scope"`
		OwnerId    int                 `json:"owner_id"`
		ModelName  string              `json:"model_name"`
		Pricing    model.PricingValues `json:"pricing"`
	}
	if err := common.DecodeJson(c.Request.Body, &request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
		return
	}
	scope, ownerId, ok := authorizeModelPricingScope(c, request.OwnerScope, request.OwnerId)
	if !ok {
		return
	}
	var (
		preview model.PricingValues
		err     error
	)
	if scope == model.ResourceScopePublic {
		preview, err = model.PreviewModelPricing(request.ModelName, request.Pricing)
	} else {
		preview, err = model.PreviewTenantModelPricing(scope, ownerId, request.ModelName, request.Pricing)
	}
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, model.ModelPricingDescription{
		Effective:      preview,
		CacheWriteMode: model.ResolveCacheWriteMode(request.ModelName, request.Pricing),
		BillingDetails: model.ResolveLegacyBillingDetails(request.ModelName, preview, request.Pricing),
	})
}

// PreviewScopedModelPricingConversion 按资源归属生成表达式计费转换预览。
func PreviewScopedModelPricingConversion(c *gin.Context) {
	var request struct {
		OwnerScope string              `json:"owner_scope"`
		OwnerId    int                 `json:"owner_id"`
		ModelName  string              `json:"model_name"`
		Pricing    model.PricingValues `json:"pricing"`
	}
	if err := common.DecodeJson(c.Request.Body, &request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
		return
	}
	scope, ownerId, ok := authorizeModelPricingScope(c, request.OwnerScope, request.OwnerId)
	if !ok {
		return
	}
	var (
		preview *model.ModelPricingConversion
		err     error
	)
	if scope == model.ResourceScopePublic {
		preview, err = model.PreviewModelPricingConversion(request.ModelName, request.Pricing)
	} else {
		preview, err = model.PreviewTenantModelPricingConversion(scope, ownerId, request.ModelName, request.Pricing)
	}
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, preview)
}

// UpdateScopedModelPricingConfig 按资源归属保存模型定价，公共定价仍限超级管理员。
func UpdateScopedModelPricingConfig(c *gin.Context) {
	var request struct {
		OwnerScope string                     `json:"owner_scope"`
		OwnerId    int                        `json:"owner_id"`
		Changes    []model.ModelPricingChange `json:"changes"`
	}
	if err := common.DecodeJson(c.Request.Body, &request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
		return
	}
	scope, ownerId, ok := authorizeModelPricingScope(c, request.OwnerScope, request.OwnerId)
	if !ok {
		return
	}
	var err error
	if scope == model.ResourceScopePublic {
		err = model.UpdateModelPricing(request.Changes)
	} else {
		err = model.UpdateTenantModelPricing(scope, ownerId, request.Changes)
	}
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, model.ErrModelPricingConflict) {
			status = http.StatusConflict
		}
		c.JSON(status, gin.H{"success": false, "message": err.Error()})
		return
	}
	names := make([]string, 0, len(request.Changes))
	for _, change := range request.Changes {
		names = append(names, change.ModelName)
	}
	recordManageAudit(c, "model.pricing.update", map[string]any{
		"models":      names,
		"owner_scope": scope,
		"owner_id":    ownerId,
	})
	common.ApiSuccess(c, gin.H{"updated_models": names})
}
