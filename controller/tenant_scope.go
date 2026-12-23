package controller

import (
	"net/http"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

// loadRequestTenantScope 加载当前请求用户的租户管理范围，失败时写出响应。
func loadRequestTenantScope(c *gin.Context) (*model.TenantScopeMembership, bool) {
	membership, err := service.LoadTenantScopeMembershipCached(c, c.GetInt("id"))
	if err != nil {
		common.ApiError(c, err)
		return nil, false
	}
	return membership, true
}

// denyTenantScope 返回租户资源归属权限不足的统一响应。
func denyTenantScope(c *gin.Context) {
	common.ApiErrorStatus(c, http.StatusForbidden, common.NewMessage("Permission denied"))
}

// checkResourceScopeManage 校验当前用户能否管理指定归属范围的资源。
func checkResourceScopeManage(c *gin.Context, membership *model.TenantScopeMembership, scope string, ownerId int) bool {
	if membership.CanManage(scope, ownerId) {
		return true
	}
	denyTenantScope(c)
	return false
}

// checkResourceScopeView 校验当前用户能否在管理界面查看指定归属范围的资源。
func checkResourceScopeView(c *gin.Context, membership *model.TenantScopeMembership, scope string, ownerId int) bool {
	if membership.CanViewManaged(scope, ownerId) {
		return true
	}
	denyTenantScope(c)
	return false
}

// requireGlobalTenantScope 要求当前用户为全局管理员。
func requireGlobalTenantScope(c *gin.Context, membership *model.TenantScopeMembership) bool {
	if membership.All {
		return true
	}
	denyTenantScope(c)
	return false
}

// ensureChannelsManageable 校验给定渠道 ID 中存在的渠道均在当前用户的可管理范围内。
func ensureChannelsManageable(c *gin.Context, membership *model.TenantScopeMembership, ids []int) bool {
	if membership.All || len(ids) == 0 {
		return true
	}
	var channels []model.Channel
	if err := model.DB.Select("id", "owner_scope", "owner_id").Where("id IN ?", ids).Find(&channels).Error; err != nil {
		common.ApiError(c, err)
		return false
	}
	for _, channel := range channels {
		if !membership.CanManage(channel.OwnerScope, channel.OwnerId) {
			denyTenantScope(c)
			return false
		}
	}
	return true
}

// ensureTagChannelsManageable 校验标签下的渠道均在当前用户的可管理范围内，避免跨租户批量修改。
func ensureTagChannelsManageable(c *gin.Context, membership *model.TenantScopeMembership, tag string) bool {
	if membership.All {
		return true
	}
	channels, err := model.GetChannelsByTag(tag, false, false)
	if err != nil {
		common.ApiError(c, err)
		return false
	}
	for _, channel := range channels {
		if !membership.CanManage(channel.OwnerScope, channel.OwnerId) {
			denyTenantScope(c)
			return false
		}
	}
	return true
}

// resolveManagedResourceScope 校验请求指定的资源归属是否合法且当前用户可管理，
// 返回归一化后的归属范围与归属 ID；失败时写出响应。
func resolveManagedResourceScope(c *gin.Context, membership *model.TenantScopeMembership, scope string, ownerId int) (string, int, bool) {
	normalized, normalizedId, err := service.NormalizeResourceScopeInput(scope, ownerId)
	if err != nil {
		common.ApiError(c, err)
		return "", 0, false
	}
	if !membership.CanManage(normalized, normalizedId) {
		denyTenantScope(c)
		return "", 0, false
	}
	return normalized, normalizedId, true
}
