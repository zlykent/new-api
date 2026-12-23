package middleware

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// RequireChannelScope 校验路径参数 :id 指向的渠道是否在当前用户的租户范围内。
// manageOnly 为 true 时要求具备管理权限，否则允许查看公共渠道及可管理范围内的渠道。
func RequireChannelScope(manageOnly bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, err := strconv.Atoi(c.Param("id"))
		if err != nil || id <= 0 {
			c.Next()
			return
		}
		membership, err := service.LoadTenantScopeMembershipCached(c, c.GetInt("id"))
		if err != nil {
			abortWithWebMessage(c, http.StatusInternalServerError, "", common.NewMessage("Failed to check tenant scope"))
			return
		}
		if membership.All {
			c.Next()
			return
		}
		channel, err := model.GetChannelById(id, false)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				// 渠道不存在时保留后续处理器的原始错误响应。
				c.Next()
				return
			}
			abortWithWebMessage(c, http.StatusInternalServerError, "", common.NewMessage("Failed to check tenant scope"))
			return
		}
		allowed := membership.CanManage(channel.OwnerScope, channel.OwnerId)
		if !allowed && !manageOnly {
			allowed = membership.CanViewManaged(channel.OwnerScope, channel.OwnerId)
		}
		if !allowed {
			abortWithWebMessage(c, http.StatusForbidden, "TENANT_SCOPE_FORBIDDEN", common.NewMessage("Permission denied"))
			return
		}
		c.Next()
	}
}
