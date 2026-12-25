package controller

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const (
	// maxOrganizationInvitationUses 限制单个邀请链接可设置的最大邀请人数。
	maxOrganizationInvitationUses = 100000
	// maxOrganizationInvitationExpiryMinutes 限制单个邀请链接最长有效期为 10 年。
	maxOrganizationInvitationExpiryMinutes = 10 * 365 * 24 * 60
)

type organizationInvitationRequest struct {
	MaxUses          int `json:"max_uses"`
	ExpiresInMinutes int `json:"expires_in_minutes"`
}

type organizationInvitationPreview struct {
	Valid               bool   `json:"valid"`
	OrganizationName    string `json:"organization_name,omitempty"`
	OrganizationDisplay string `json:"organization_display_name,omitempty"`
	ExpiresAt           int64  `json:"expires_at"`
	MaxUses             int    `json:"max_uses"`
	UsedCount           int    `json:"used_count"`
}

// respondOrganizationInvitationError 将邀请链接业务错误转换为注册流程可见的提示，返回是否已处理。
func respondOrganizationInvitationError(c *gin.Context, err error) bool {
	switch {
	case errors.Is(err, model.ErrOrganizationInvitationInvalid):
		common.ApiErrorT(c, "Invitation link is invalid or has been revoked")
	case errors.Is(err, model.ErrOrganizationInvitationExpired):
		common.ApiErrorT(c, "Invitation link has expired")
	case errors.Is(err, model.ErrOrganizationInvitationExhausted):
		common.ApiErrorT(c, "Invitation link has reached its usage limit")
	case errors.Is(err, model.ErrOrganizationMemberAlreadyExists):
		common.ApiErrorT(c, "User is already a member")
	case errors.Is(err, model.ErrUserBelongsToAnotherOrganization):
		common.ApiErrorT(c, "User already belongs to another organization")
	default:
		return false
	}
	return true
}

func GetOrganizationInvitations(c *gin.Context) {
	org, ok := loadOrganizationForAdmin(c)
	if !ok {
		return
	}
	invitations, err := model.ListOrganizationInvitations(org.Id)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, invitations)
}

func CreateOrganizationInvitation(c *gin.Context) {
	org, ok := loadOrganizationForAdmin(c)
	if !ok {
		return
	}
	var request organizationInvitationRequest
	if err := common.DecodeJson(c.Request.Body, &request); err != nil {
		common.ApiErrorT(c, "Invalid invitation settings")
		return
	}
	if request.MaxUses < 0 || request.MaxUses > maxOrganizationInvitationUses ||
		request.ExpiresInMinutes < 0 || request.ExpiresInMinutes > maxOrganizationInvitationExpiryMinutes {
		common.ApiErrorT(c, "Invalid invitation settings")
		return
	}
	now := common.GetTimestamp()
	invitation := model.OrganizationInvitation{
		OrganizationId: org.Id,
		MaxUses:        request.MaxUses,
		CreatedBy:      c.GetInt("id"),
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	if request.ExpiresInMinutes > 0 {
		invitation.ExpiresAt = now + int64(request.ExpiresInMinutes)*60
	}
	if err := invitation.Insert(); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, invitation)
}

func RevokeOrganizationInvitation(c *gin.Context) {
	org, ok := loadOrganizationForAdmin(c)
	if !ok {
		return
	}
	invitationId, err := strconv.Atoi(c.Param("invitation_id"))
	if err != nil || invitationId <= 0 {
		respondTenantError(c, http.StatusBadRequest, "Invalid parameters")
		return
	}
	invitation, err := model.RevokeOrganizationInvitation(org.Id, invitationId)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		respondTenantError(c, http.StatusNotFound, "Invitation link not found")
		return
	}
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, invitation)
}

// GetOrganizationInvitationPreview 是注册页使用的匿名公开接口。
// 无效、过期、撤销、次数用尽或组织不可用时统一返回 valid=false，避免泄露链接状态。
func GetOrganizationInvitationPreview(c *gin.Context) {
	token := strings.TrimSpace(c.Param("token"))
	invitation, org, err := model.GetOrganizationInvitationPreview(token)
	if err != nil {
		if errors.Is(err, model.ErrOrganizationInvitationInvalid) ||
			errors.Is(err, model.ErrOrganizationInvitationExpired) ||
			errors.Is(err, model.ErrOrganizationInvitationExhausted) {
			common.ApiSuccess(c, organizationInvitationPreview{Valid: false})
			return
		}
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, organizationInvitationPreview{
		Valid:               true,
		OrganizationName:    org.Name,
		OrganizationDisplay: org.DisplayName,
		ExpiresAt:           invitation.ExpiresAt,
		MaxUses:             invitation.MaxUses,
		UsedCount:           invitation.UsedCount,
	})
}
