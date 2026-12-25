package model

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

const (
	organizationInvitationTokenBytes = 32
	// organizationInvitationTokenLimit 限制链接令牌的最大长度，避免异常输入进入数据库查询。
	organizationInvitationTokenLimit = 64
)

// 组织邀请链接校验相关错误。
var (
	ErrOrganizationInvitationInvalid   = errors.New("invitation link is invalid or has been revoked")
	ErrOrganizationInvitationExpired   = errors.New("invitation link has expired")
	ErrOrganizationInvitationExhausted = errors.New("invitation link has reached its usage limit")
)

// OrganizationInvitation 记录组织邀请链接的使用规则。
// MaxUses 为 0 表示不限人数，为 1 表示一次性；ExpiresAt 为 0 表示永久有效。
type OrganizationInvitation struct {
	Id             int    `json:"id" gorm:"primaryKey"`
	OrganizationId int    `json:"organization_id" gorm:"not null;index"`
	Token          string `json:"token" gorm:"type:varchar(64);not null;uniqueIndex"`
	MaxUses        int    `json:"max_uses" gorm:"not null;default:0"`
	UsedCount      int    `json:"used_count" gorm:"not null;default:0"`
	ExpiresAt      int64  `json:"expires_at" gorm:"bigint;not null;default:0"`
	RevokedAt      int64  `json:"revoked_at" gorm:"bigint;not null;default:0"`
	CreatedBy      int    `json:"created_by" gorm:"not null;default:0"`
	CreatedAt      int64  `json:"created_at" gorm:"bigint;not null;default:0"`
	UpdatedAt      int64  `json:"updated_at" gorm:"bigint;not null;default:0"`
}

func generateOrganizationInvitationToken() (string, error) {
	buf := make([]byte, organizationInvitationTokenBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// Insert 生成高熵随机令牌并保存邀请链接。
func (invitation *OrganizationInvitation) Insert() error {
	if invitation == nil {
		return errors.New("organization invitation is required")
	}
	token, err := generateOrganizationInvitationToken()
	if err != nil {
		return err
	}
	now := common.GetTimestamp()
	invitation.Token = token
	if invitation.CreatedAt == 0 {
		invitation.CreatedAt = now
	}
	invitation.UpdatedAt = now
	return DB.Create(invitation).Error
}

func ListOrganizationInvitations(organizationId int) ([]*OrganizationInvitation, error) {
	invitations := make([]*OrganizationInvitation, 0)
	if organizationId <= 0 {
		return invitations, nil
	}
	if err := DB.Where("organization_id = ?", organizationId).Order("id desc").Find(&invitations).Error; err != nil {
		return nil, err
	}
	return invitations, nil
}

// RevokeOrganizationInvitation 撤销邀请链接并使后续注册无法再消费该链接。
func RevokeOrganizationInvitation(organizationId, invitationId int) (*OrganizationInvitation, error) {
	if organizationId <= 0 || invitationId <= 0 {
		return nil, gorm.ErrRecordNotFound
	}
	var invitation OrganizationInvitation
	err := DB.Transaction(func(tx *gorm.DB) error {
		if err := lockForUpdate(tx).Where("id = ? AND organization_id = ?", invitationId, organizationId).Take(&invitation).Error; err != nil {
			return err
		}
		if invitation.RevokedAt > 0 {
			return nil
		}
		now := common.GetTimestamp()
		if err := tx.Model(&OrganizationInvitation{}).Where("id = ?", invitation.Id).Updates(map[string]any{
			"revoked_at": now,
			"updated_at": now,
		}).Error; err != nil {
			return err
		}
		invitation.RevokedAt = now
		invitation.UpdatedAt = now
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &invitation, nil
}

// ValidateOrganizationInvitation 校验邀请链接当前是否仍可被新注册用户消费。
func ValidateOrganizationInvitation(invitation *OrganizationInvitation, now int64) error {
	if invitation == nil || invitation.RevokedAt > 0 {
		return ErrOrganizationInvitationInvalid
	}
	if invitation.ExpiresAt > 0 && now >= invitation.ExpiresAt {
		return ErrOrganizationInvitationExpired
	}
	if invitation.MaxUses > 0 && invitation.UsedCount >= invitation.MaxUses {
		return ErrOrganizationInvitationExhausted
	}
	return nil
}

func getOrganizationInvitationByToken(token string) (*OrganizationInvitation, error) {
	token = strings.TrimSpace(token)
	if token == "" || len(token) > organizationInvitationTokenLimit {
		return nil, ErrOrganizationInvitationInvalid
	}
	var invitation OrganizationInvitation
	if err := DB.Where("token = ?", token).Take(&invitation).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrOrganizationInvitationInvalid
		}
		return nil, err
	}
	return &invitation, nil
}

// GetOrganizationInvitationPreview 返回有效邀请链接对应的邀请与组织信息。
// 链接无效、已撤销、已过期或次数用尽时返回对应的哨兵错误。
func GetOrganizationInvitationPreview(token string) (*OrganizationInvitation, *Organization, error) {
	invitation, err := getOrganizationInvitationByToken(token)
	if err != nil {
		return nil, nil, err
	}
	if err := ValidateOrganizationInvitation(invitation, common.GetTimestamp()); err != nil {
		return nil, nil, err
	}
	org, err := GetOrganizationById(invitation.OrganizationId)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil, ErrOrganizationInvitationInvalid
	}
	if err != nil {
		return nil, nil, err
	}
	if org.IsBlocked() {
		return nil, nil, ErrOrganizationInvitationInvalid
	}
	return invitation, org, nil
}

// JoinOrganizationByInvitationWithTx 在调用方事务内消费邀请链接并将用户加入组织。
// 先锁组织再锁邀请行，与 DeleteOrganization 的加锁顺序一致；
// 所有规则在加锁后重新校验，确保并发注册不会超过邀请人数上限。
func JoinOrganizationByInvitationWithTx(tx *gorm.DB, token string, userId int) error {
	token = strings.TrimSpace(token)
	if token == "" || len(token) > organizationInvitationTokenLimit || userId <= 0 {
		return ErrOrganizationInvitationInvalid
	}
	var snapshot OrganizationInvitation
	if err := tx.Where("token = ?", token).Take(&snapshot).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrOrganizationInvitationInvalid
		}
		return err
	}
	var org Organization
	if err := lockForUpdate(tx).Where("id = ?", snapshot.OrganizationId).Take(&org).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrOrganizationInvitationInvalid
		}
		return err
	}
	if org.IsBlocked() {
		return ErrOrganizationInvitationInvalid
	}
	var invitation OrganizationInvitation
	if err := lockForUpdate(tx).Where("id = ?", snapshot.Id).Take(&invitation).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrOrganizationInvitationInvalid
		}
		return err
	}
	now := common.GetTimestamp()
	if err := ValidateOrganizationInvitation(&invitation, now); err != nil {
		return err
	}
	var existing OrganizationMember
	err := tx.Where("user_id = ?", userId).Order("id asc").Take(&existing).Error
	if err == nil {
		if existing.OrganizationId == invitation.OrganizationId {
			return ErrOrganizationMemberAlreadyExists
		}
		return ErrUserBelongsToAnotherOrganization
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	member := OrganizationMember{
		OrganizationId: invitation.OrganizationId,
		UserId:         userId,
		Role:           OrganizationRoleMember,
		MaxBudget:      -1,
		CreatedAt:      now,
	}
	if err := tx.Create(&member).Error; err != nil {
		return err
	}
	if err := tx.Model(&OrganizationInvitation{}).Where("id = ?", invitation.Id).Updates(map[string]any{
		"used_count": gorm.Expr("used_count + 1"),
		"updated_at": now,
	}).Error; err != nil {
		return err
	}
	return nil
}
