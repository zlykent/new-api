package service

import (
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

// LoadTenantScopeMembershipCached 加载并缓存当前请求用户的租户管理范围。
func LoadTenantScopeMembershipCached(c *gin.Context, userId int) (*model.TenantScopeMembership, error) {
	if existing, ok := common.GetContextKeyType[*model.TenantScopeMembership](c, constant.ContextKeyTenantScopeMembership); ok && existing != nil {
		return existing, nil
	}
	var membership *model.TenantScopeMembership
	// 全局管理员角色由认证中间件写入上下文，与数据库角色一致；
	// 直接将其视为全部范围，无需查询租户成员表。
	if c.GetInt("role") >= common.RoleAdminUser {
		membership = &model.TenantScopeMembership{All: true}
	} else {
		loaded, err := model.LoadTenantScopeMembership(userId)
		if err != nil {
			return nil, err
		}
		membership = loaded
	}
	common.SetContextKey(c, constant.ContextKeyTenantScopeMembership, membership)
	return membership, nil
}

// NormalizeResourceScopeInput 校验并归一化请求中的资源归属，scope 为空时视为 public。
func NormalizeResourceScopeInput(scope string, ownerId int) (string, int, error) {
	normalized := strings.ToLower(strings.TrimSpace(scope))
	if normalized == "" {
		normalized = model.ResourceScopePublic
	}
	if !model.IsValidResourceScope(normalized) {
		return "", 0, common.NewMessage("Invalid resource scope")
	}
	if normalized == model.ResourceScopePublic {
		return normalized, 0, nil
	}
	if ownerId <= 0 {
		return "", 0, common.NewMessage("Resource scope owner is required")
	}
	return normalized, ownerId, nil
}
