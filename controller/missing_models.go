package controller

import (
	"net/http"

	"github.com/QuantumNous/new-api/model"

	"github.com/gin-gonic/gin"
)

// GetMissingModels 返回当前用户可管理渠道引用、但尚未在当前范围内配置元数据的模型名，
// 帮助管理员快速发现需要配置的模型。
func GetMissingModels(c *gin.Context) {
	membership, ok := loadRequestTenantScope(c)
	if !ok {
		return
	}
	missing, err := model.GetMissingModels(membership)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    missing,
	})
}
