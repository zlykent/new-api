package model

import (
	"slices"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

const (
	ResourceScopePublic       = "public"
	ResourceScopeOrganization = "organization"
	ResourceScopeTeam         = "team"
	ResourceScopeProject      = "project"
)

// ResourceScope 描述渠道、模型、订阅计划、兑换码等资源的归属范围。
// OwnerScope 为空或 public 表示公共资源，OwnerId 为 0。
type ResourceScope struct {
	OwnerScope string `json:"owner_scope" gorm:"type:varchar(16);not null;default:'public';index"`
	OwnerId    int    `json:"owner_id" gorm:"not null;default:0;index"`
}

// NormalizeResourceScope 返回归一化后的归属范围与归属 ID。
func (s ResourceScope) NormalizeResourceScope() (string, int) {
	scope := strings.ToLower(strings.TrimSpace(s.OwnerScope))
	id := s.OwnerId
	if scope == "" {
		scope = ResourceScopePublic
	}
	if scope == ResourceScopePublic {
		id = 0
	}
	return scope, id
}

// IsPublicResourceScope 判断是否公共归属。
func (s ResourceScope) IsPublicResourceScope() bool {
	scope := strings.ToLower(strings.TrimSpace(s.OwnerScope))
	return scope == "" || scope == ResourceScopePublic
}

// IsValidResourceScope 判断归属范围名称是否合法。
func IsValidResourceScope(scope string) bool {
	switch scope {
	case ResourceScopePublic, ResourceScopeOrganization, ResourceScopeTeam, ResourceScopeProject:
		return true
	default:
		return false
	}
}

// TenantScopeMembership 汇总用户的租户成员与可管理范围。
// All 为 true 表示全局管理员。
type TenantScopeMembership struct {
	All                    bool
	OrganizationIds        []int
	TeamIds                []int
	ProjectIds             []int
	ManagedOrganizationIds []int
	ManagedTeamIds         []int
	ManagedProjectIds      []int
}

// LoadTenantScopeMembership 加载用户的租户成员与可管理范围。
func LoadTenantScopeMembership(userId int) (*TenantScopeMembership, error) {
	membership := &TenantScopeMembership{All: IsAdmin(userId)}
	if membership.All || userId <= 0 {
		return membership, nil
	}

	// 组织：成员身份与组织管理员身份
	var organizationMembers []OrganizationMember
	if err := DB.Where("user_id = ?", userId).Find(&organizationMembers).Error; err != nil {
		return nil, err
	}
	for _, member := range organizationMembers {
		membership.OrganizationIds = append(membership.OrganizationIds, member.OrganizationId)
		if member.Role == OrganizationRoleAdmin {
			membership.ManagedOrganizationIds = append(membership.ManagedOrganizationIds, member.OrganizationId)
		}
	}
	membership.OrganizationIds = sortUniqueIds(membership.OrganizationIds)
	membership.ManagedOrganizationIds = sortUniqueIds(membership.ManagedOrganizationIds)

	// 团队：成员身份、拥有者、管理员以及管理组织下的团队
	teamIdSet := make([]int, 0)
	var teamMembers []TeamMember
	if err := DB.Where("user_id = ?", userId).Find(&teamMembers).Error; err != nil {
		return nil, err
	}
	for _, member := range teamMembers {
		teamIdSet = append(teamIdSet, member.TeamId)
		if member.Role == TeamRoleAdmin {
			membership.ManagedTeamIds = append(membership.ManagedTeamIds, member.TeamId)
		}
	}
	var ownedTeamIds []int
	if err := DB.Model(&Team{}).Where("owner_id = ?", userId).Pluck("id", &ownedTeamIds).Error; err != nil {
		return nil, err
	}
	teamIdSet = append(teamIdSet, ownedTeamIds...)
	membership.ManagedTeamIds = append(membership.ManagedTeamIds, ownedTeamIds...)
	if len(membership.ManagedOrganizationIds) > 0 {
		var organizationTeamIds []int
		if err := DB.Model(&Team{}).
			Where("organization_id IN ?", membership.ManagedOrganizationIds).
			Pluck("id", &organizationTeamIds).Error; err != nil {
			return nil, err
		}
		teamIdSet = append(teamIdSet, organizationTeamIds...)
		membership.ManagedTeamIds = append(membership.ManagedTeamIds, organizationTeamIds...)
	}
	membership.TeamIds = sortUniqueIds(teamIdSet)
	membership.ManagedTeamIds = sortUniqueIds(membership.ManagedTeamIds)

	// 项目：成员身份、拥有者、管理员以及管理团队下的项目
	projectIdSet := make([]int, 0)
	var projectMembers []ProjectMember
	if err := DB.Where("user_id = ?", userId).Find(&projectMembers).Error; err != nil {
		return nil, err
	}
	for _, member := range projectMembers {
		projectIdSet = append(projectIdSet, member.ProjectId)
		if member.Role == ProjectRoleAdmin {
			membership.ManagedProjectIds = append(membership.ManagedProjectIds, member.ProjectId)
		}
	}
	var ownedProjectIds []int
	if err := DB.Model(&Project{}).Where("owner_id = ?", userId).Pluck("id", &ownedProjectIds).Error; err != nil {
		return nil, err
	}
	projectIdSet = append(projectIdSet, ownedProjectIds...)
	membership.ManagedProjectIds = append(membership.ManagedProjectIds, ownedProjectIds...)
	if len(membership.ManagedTeamIds) > 0 {
		var teamProjectIds []int
		if err := DB.Model(&Project{}).
			Where("team_id IN ?", membership.ManagedTeamIds).
			Pluck("id", &teamProjectIds).Error; err != nil {
			return nil, err
		}
		projectIdSet = append(projectIdSet, teamProjectIds...)
		membership.ManagedProjectIds = append(membership.ManagedProjectIds, teamProjectIds...)
	}
	membership.ProjectIds = sortUniqueIds(projectIdSet)
	membership.ManagedProjectIds = sortUniqueIds(membership.ManagedProjectIds)

	return membership, nil
}

func sortUniqueIds(ids []int) []int {
	if len(ids) == 0 {
		return nil
	}
	slices.Sort(ids)
	return slices.Compact(ids)
}

// CanUse 判断用户是否可以使用指定归属范围的资源。
func (m *TenantScopeMembership) CanUse(scope string, scopeId int) bool {
	if m == nil {
		return false
	}
	if m.All {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(scope)) {
	case "", ResourceScopePublic:
		return true
	case ResourceScopeOrganization:
		return slices.Contains(m.OrganizationIds, scopeId)
	case ResourceScopeTeam:
		return slices.Contains(m.TeamIds, scopeId)
	case ResourceScopeProject:
		return slices.Contains(m.ProjectIds, scopeId)
	default:
		return false
	}
}

// CanManage 判断用户是否可以管理指定归属范围的资源。全局管理员管理公共与组织归属；
// 团队、项目归属属于组织内部资源，由对应组织内的管理者管理。
func (m *TenantScopeMembership) CanManage(scope string, scopeId int) bool {
	if m == nil {
		return false
	}
	normalized := strings.ToLower(strings.TrimSpace(scope))
	if m.All {
		return normalized == "" || normalized == ResourceScopePublic || normalized == ResourceScopeOrganization
	}
	switch normalized {
	case ResourceScopeOrganization:
		return slices.Contains(m.ManagedOrganizationIds, scopeId)
	case ResourceScopeTeam:
		return slices.Contains(m.ManagedTeamIds, scopeId)
	case ResourceScopeProject:
		return slices.Contains(m.ManagedProjectIds, scopeId)
	default:
		return false
	}
}

// CanViewManaged 判断用户能否在管理界面查看资源：公共资源或可管理范围内的租户资源。
func (m *TenantScopeMembership) CanViewManaged(scope string, scopeId int) bool {
	if m == nil {
		return false
	}
	if m.All {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(scope)) {
	case "", ResourceScopePublic:
		return true
	default:
		return m.CanManage(scope, scopeId)
	}
}

// ApplyVisibleScope 过滤用户可使用的资源（公共 + 所属租户范围）。
func (m *TenantScopeMembership) ApplyVisibleScope(query *gorm.DB) *gorm.DB {
	if m == nil || m.All {
		return query
	}
	return m.applyScopeFilter(query, m.OrganizationIds, m.TeamIds, m.ProjectIds)
}

// ApplyManagedScope 过滤用户可管理的资源（公共只读 + 可管理租户范围）。
func (m *TenantScopeMembership) ApplyManagedScope(query *gorm.DB) *gorm.DB {
	if m == nil || m.All {
		return query
	}
	return m.applyScopeFilter(query, m.ManagedOrganizationIds, m.ManagedTeamIds, m.ManagedProjectIds)
}

// scopeFilterSQL 是固定 SQL 模板，范围列表通过占位参数传入，空列表会被 GORM 展开为不匹配任何行。
const scopeFilterSQL = "(COALESCE(owner_scope, '') IN ('', 'public') OR (owner_scope = ? AND owner_id IN ?) OR (owner_scope = ? AND owner_id IN ?) OR (owner_scope = ? AND owner_id IN ?))"

// publicResourceScopeSQL 匹配公共归属资源，兼容历史空归属记录。
const publicResourceScopeSQL = "COALESCE(owner_scope, '') IN ('', 'public') AND COALESCE(owner_id, 0) = 0"

// ApplyPublicResourceScope 过滤公共归属的资源记录。
func ApplyPublicResourceScope(query *gorm.DB) *gorm.DB {
	return query.Where(publicResourceScopeSQL)
}

func (m *TenantScopeMembership) applyScopeFilter(query *gorm.DB, organizationIds, teamIds, projectIds []int) *gorm.DB {
	return query.Where(scopeFilterSQL,
		ResourceScopeOrganization, organizationIds,
		ResourceScopeTeam, teamIds,
		ResourceScopeProject, projectIds)
}

// UserInResourceScope 判断用户是否属于指定资源归属范围（全局管理员视为属于所有范围）。
func UserInResourceScope(userId int, scope string, scopeId int) bool {
	return userInResourceScopeWithDB(DB, userId, scope, scopeId)
}

// userInResourceScopeWithDB 使用给定数据库句柄判断用户归属。
// 事务内调用时必须传入事务句柄，避免 SQLite 单连接场景下事务再次从连接池取连接而阻塞。
func userInResourceScopeWithDB(db *gorm.DB, userId int, scope string, scopeId int) bool {
	if userId <= 0 || db == nil {
		return false
	}
	var user User
	// 用户查询失败时按普通用户继续判断，与 IsAdmin 的行为保持一致。
	if err := db.Select("role").Where("id = ?", userId).First(&user).Error; err == nil && user.Role >= common.RoleAdminUser {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(scope)) {
	case "", ResourceScopePublic:
		return true
	case ResourceScopeOrganization:
		if scopeId <= 0 {
			return false
		}
		var count int64
		if err := db.Model(&OrganizationMember{}).Where("organization_id = ? AND user_id = ?", scopeId, userId).Count(&count).Error; err != nil {
			return false
		}
		return count > 0
	case ResourceScopeTeam:
		if scopeId <= 0 {
			return false
		}
		var team Team
		if err := db.Select("id", "owner_id", "organization_id").First(&team, scopeId).Error; err != nil {
			return false
		}
		if team.OwnerId == userId {
			return true
		}
		var memberCount int64
		if err := db.Model(&TeamMember{}).Where("team_id = ? AND user_id = ?", scopeId, userId).Count(&memberCount).Error; err == nil && memberCount > 0 {
			return true
		}
		if team.OrganizationId <= 0 {
			return false
		}
		var adminCount int64
		err := db.Model(&OrganizationMember{}).
			Where("organization_id = ? AND user_id = ? AND role = ?", team.OrganizationId, userId, OrganizationRoleAdmin).
			Count(&adminCount).Error
		return err == nil && adminCount > 0
	case ResourceScopeProject:
		if scopeId <= 0 {
			return false
		}
		var project Project
		if err := db.Select("id", "owner_id", "team_id").First(&project, scopeId).Error; err != nil {
			return false
		}
		if project.OwnerId == userId {
			return true
		}
		var memberCount int64
		if err := db.Model(&ProjectMember{}).Where("project_id = ? AND user_id = ?", scopeId, userId).Count(&memberCount).Error; err == nil && memberCount > 0 {
			return true
		}
		return userInResourceScopeWithDB(db, userId, ResourceScopeTeam, project.TeamId)
	default:
		return false
	}
}

// IsAnyTenantManager 判断用户是否为任意组织管理员、团队拥有者/管理员或项目拥有者/管理员。
func IsAnyTenantManager(userId int) bool {
	if userId <= 0 {
		return false
	}
	if IsAdmin(userId) {
		return true
	}
	var count int64
	if err := DB.Model(&OrganizationMember{}).
		Where("user_id = ? AND role = ?", userId, OrganizationRoleAdmin).
		Count(&count).Error; err == nil && count > 0 {
		return true
	}
	if err := DB.Model(&Team{}).Where("owner_id = ?", userId).Count(&count).Error; err == nil && count > 0 {
		return true
	}
	if err := DB.Model(&TeamMember{}).
		Where("user_id = ? AND role = ?", userId, TeamRoleAdmin).
		Count(&count).Error; err == nil && count > 0 {
		return true
	}
	if err := DB.Model(&Project{}).Where("owner_id = ?", userId).Count(&count).Error; err == nil && count > 0 {
		return true
	}
	if err := DB.Model(&ProjectMember{}).
		Where("user_id = ? AND role = ?", userId, ProjectRoleAdmin).
		Count(&count).Error; err == nil && count > 0 {
		return true
	}
	return false
}
