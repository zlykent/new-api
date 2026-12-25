package model

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

const (
	TenantStatusEnabled = 1
	TenantStatusBlocked = 0

	OrganizationRoleAdmin  = "org_admin"
	OrganizationRoleMember = "member"

	TeamRoleAdmin = "admin"
	TeamRoleUser  = "user"

	ProjectRoleAdmin  = "admin"
	ProjectRoleMember = "member"

	// TenantRole* are the cross-scope role names reported by ListUserTenantRoles.
	TenantRoleOrganizationAdmin = "organization_admin"
	TenantRoleTeamOwner         = "team_owner"
	TenantRoleTeamAdmin         = "team_admin"
	TenantRoleProjectOwner      = "project_owner"
	TenantRoleProjectAdmin      = "project_admin"

	TenantRoleScopeOrganization = "organization"
	TenantRoleScopeTeam         = "team"
	TenantRoleScopeProject      = "project"
)

// ErrTeamMemberOwnsProjects 表示团队成员仍拥有团队内的项目，需先转移项目拥有者。
var ErrTeamMemberOwnsProjects = errors.New("team member owns projects in this team")

// 单组织约束、组织成员移除与组织删除相关的错误定义。
var (
	ErrOrganizationMemberAlreadyExists  = errors.New("user is already a member of this organization")
	ErrUserBelongsToAnotherOrganization = errors.New("user already belongs to another organization")
	ErrOrganizationMemberOwnsTeams      = errors.New("organization member owns teams in this organization")
	ErrOrganizationMemberOwnsProjects   = errors.New("organization member owns projects in this organization")
	ErrOrganizationHasTeams             = errors.New("organization has teams and cannot be deleted")
	ErrOrganizationHasBoundTokens       = errors.New("organization has API keys and cannot be deleted")
)

// TenantPolicy carries the budget, rate limit, model whitelist and custom
// parameter settings shared by organizations, teams and projects.
type TenantPolicy struct {
	Status            int           `json:"status" gorm:"default:1"`
	Models            StringList    `json:"models" gorm:"type:text"`
	MaxBudget         int64         `json:"max_budget" gorm:"bigint;default:-1"`
	BudgetDuration    string        `json:"budget_duration" gorm:"type:varchar(32)"`
	Spend             int64         `json:"spend" gorm:"bigint;default:0"`
	BudgetResetAt     int64         `json:"budget_reset_at" gorm:"bigint;default:0"`
	RpmLimit          int           `json:"rpm_limit" gorm:"default:0"`
	TpmLimit          int64         `json:"tpm_limit" gorm:"bigint;default:0"`
	ModelRpmLimits    ModelLimitMap `json:"model_rpm_limits" gorm:"type:text"`
	ModelTpmLimits    ModelLimitMap `json:"model_tpm_limits" gorm:"type:text"`
	CustomParams      JSONObject    `json:"custom_params" gorm:"type:text"`
	ModelCustomParams JSONObject    `json:"model_custom_params" gorm:"type:text"`
	// OwnModelCustomParams 记录组织/团队/项目管理员在模型页为公共模型保存的自定义参数，与父级分配的 ModelCustomParams 相互独立。
	OwnModelCustomParams JSONObject `json:"own_model_custom_params" gorm:"type:text"`
	// ModelPricing 按模型名保存归属本组织/团队/项目自身的计费配置，命中时覆盖公共定价。
	ModelPricing JSONObject `json:"model_pricing,omitempty" gorm:"type:text"`
	Remark       string     `json:"remark" gorm:"type:text"`
}

func (p *TenantPolicy) IsBlocked() bool {
	return p.Status == TenantStatusBlocked
}

// BudgetExceeded reports whether the policy has a finite budget that has been
// fully spent. A negative MaxBudget means unlimited.
func (p *TenantPolicy) BudgetExceeded() bool {
	return p.MaxBudget >= 0 && p.Spend >= p.MaxBudget
}

type BudgetResetResult int

const (
	BudgetResetNone BudgetResetResult = iota
	BudgetResetInitialized
	BudgetResetApplied
)

// RefreshBudgetReset lazily starts or resets a rolling budget window. It only
// mutates the in-memory policy; callers persist the changed fields.
func (p *TenantPolicy) RefreshBudgetReset(now int64) BudgetResetResult {
	if strings.TrimSpace(p.BudgetDuration) == "" {
		return BudgetResetNone
	}
	duration, err := ParseBudgetDuration(p.BudgetDuration)
	if err != nil || duration <= 0 {
		return BudgetResetNone
	}
	seconds := int64(duration / time.Second)
	if seconds <= 0 {
		return BudgetResetNone
	}
	if p.BudgetResetAt == 0 {
		p.BudgetResetAt = now + seconds
		return BudgetResetInitialized
	}
	if now < p.BudgetResetAt {
		return BudgetResetNone
	}
	p.Spend = 0
	next := p.BudgetResetAt
	for next <= now {
		next += seconds
	}
	p.BudgetResetAt = next
	return BudgetResetApplied
}

var budgetDurationPattern = regexp.MustCompile(`^(\d+)(mo|w|d|h|m|s)$`)

// ParseBudgetDuration parses durations such as "30d", "12h" or "1mo".
// A month is treated as 30 days.
func ParseBudgetDuration(value string) (time.Duration, error) {
	trimmed := strings.ToLower(strings.TrimSpace(value))
	if trimmed == "" {
		return 0, nil
	}
	matches := budgetDurationPattern.FindStringSubmatch(trimmed)
	if matches == nil {
		return 0, fmt.Errorf("invalid budget duration %q: use a positive number followed by s, m, h, d, w or mo", value)
	}
	amount, err := strconv.Atoi(matches[1])
	if err != nil || amount <= 0 {
		return 0, fmt.Errorf("invalid budget duration %q: the amount must be a positive integer", value)
	}
	var unit time.Duration
	switch matches[2] {
	case "s":
		unit = time.Second
	case "m":
		unit = time.Minute
	case "h":
		unit = time.Hour
	case "d":
		unit = 24 * time.Hour
	case "w":
		unit = 7 * 24 * time.Hour
	case "mo":
		unit = 30 * 24 * time.Hour
	}
	return time.Duration(amount) * unit, nil
}

// NormalizeBudgetDuration canonicalizes the stored budget duration and rejects
// values that cannot be parsed.
func NormalizeBudgetDuration(value string) (string, error) {
	trimmed := strings.ToLower(strings.TrimSpace(value))
	if trimmed == "" {
		return "", nil
	}
	if _, err := ParseBudgetDuration(trimmed); err != nil {
		return "", err
	}
	return trimmed, nil
}

// ValidateModelCustomParams requires every entry to be a JSON object keyed by
// the model name it applies to.
func ValidateModelCustomParams(params JSONObject) error {
	for modelName, value := range params {
		if strings.TrimSpace(modelName) == "" {
			return errors.New("model custom params require a model name key")
		}
		if _, ok := value.(map[string]any); !ok {
			return fmt.Errorf("model custom params for %q must be a JSON object", modelName)
		}
	}
	return nil
}

// ValidateModelLimitMap rejects negative limits and empty model names.
func ValidateModelLimitMap(limits ModelLimitMap) error {
	for modelName, value := range limits {
		if strings.TrimSpace(modelName) == "" {
			return errors.New("model limit requires a model name key")
		}
		if value < 0 {
			return fmt.Errorf("model limit for %q cannot be negative", modelName)
		}
	}
	return nil
}

type Organization struct {
	Id          int    `json:"id" gorm:"primaryKey"`
	Name        string `json:"name" gorm:"type:varchar(64);not null;index"`
	DisplayName string `json:"display_name" gorm:"type:varchar(128)"`
	TenantPolicy
	Quota     int64          `json:"quota" gorm:"bigint;default:0"`
	QuotaOut  int64          `json:"quota_out" gorm:"bigint;default:0"`
	CreatedBy int            `json:"created_by"`
	CreatedAt int64          `json:"created_at" gorm:"bigint"`
	UpdatedAt int64          `json:"updated_at" gorm:"bigint"`
	DeletedAt gorm.DeletedAt `json:"-" gorm:"index"`
	// MyRole 是当前用户在该组织中的成员角色，仅用于接口返回，不落库。
	MyRole string `json:"my_role,omitempty" gorm:"-"`
}

type OrganizationMember struct {
	Id             int    `json:"id" gorm:"primaryKey"`
	OrganizationId int    `json:"organization_id" gorm:"not null;uniqueIndex:uk_organization_member,priority:1"`
	UserId         int    `json:"user_id" gorm:"not null;uniqueIndex:uk_organization_member,priority:2"`
	Role           string `json:"role" gorm:"type:varchar(16);not null"`
	MaxBudget      int64  `json:"max_budget" gorm:"bigint;default:-1"`
	Spend          int64  `json:"spend" gorm:"bigint;default:0"`
	Quota          int64  `json:"quota" gorm:"bigint;default:0"`
	QuotaOut       int64  `json:"quota_out" gorm:"bigint;default:0"`
	CreatedAt      int64  `json:"created_at" gorm:"bigint"`
}

type Team struct {
	Id               int    `json:"id" gorm:"primaryKey"`
	OrganizationId   int    `json:"organization_id" gorm:"index;default:0"`
	Name             string `json:"name" gorm:"type:varchar(64);not null;index"`
	DisplayName      string `json:"display_name" gorm:"type:varchar(128)"`
	OwnerId          int    `json:"owner_id" gorm:"index;default:0"`
	TeamMemberBudget int64  `json:"team_member_budget" gorm:"bigint;default:-1"`
	TenantPolicy
	Quota     int64          `json:"quota" gorm:"bigint;default:0"`
	QuotaOut  int64          `json:"quota_out" gorm:"bigint;default:0"`
	CreatedBy int            `json:"created_by"`
	CreatedAt int64          `json:"created_at" gorm:"bigint"`
	UpdatedAt int64          `json:"updated_at" gorm:"bigint"`
	DeletedAt gorm.DeletedAt `json:"-" gorm:"index"`
	// MyRole 是当前用户在该团队中的角色，仅用于接口返回，不落库。
	MyRole string `json:"my_role,omitempty" gorm:"-"`
}

type TeamMember struct {
	Id              int    `json:"id" gorm:"primaryKey"`
	TeamId          int    `json:"team_id" gorm:"not null;uniqueIndex:uk_team_member,priority:1"`
	UserId          int    `json:"user_id" gorm:"not null;uniqueIndex:uk_team_member,priority:2"`
	Role            string `json:"role" gorm:"type:varchar(16);not null"`
	MaxBudgetInTeam int64  `json:"max_budget_in_team" gorm:"bigint;default:-1"`
	Spend           int64  `json:"spend" gorm:"bigint;default:0"`
	Quota           int64  `json:"quota" gorm:"bigint;default:0"`
	QuotaOut        int64  `json:"quota_out" gorm:"bigint;default:0"`
	CreatedAt       int64  `json:"created_at" gorm:"bigint"`
}

type Project struct {
	Id          int    `json:"id" gorm:"primaryKey"`
	TeamId      int    `json:"team_id" gorm:"not null;index"`
	Name        string `json:"name" gorm:"type:varchar(64);not null;index"`
	DisplayName string `json:"display_name" gorm:"type:varchar(128)"`
	OwnerId     int    `json:"owner_id" gorm:"index;default:0"`
	TenantPolicy
	Quota     int64          `json:"quota" gorm:"bigint;default:0"`
	QuotaOut  int64          `json:"quota_out" gorm:"bigint;default:0"`
	CreatedBy int            `json:"created_by"`
	CreatedAt int64          `json:"created_at" gorm:"bigint"`
	UpdatedAt int64          `json:"updated_at" gorm:"bigint"`
	DeletedAt gorm.DeletedAt `json:"-" gorm:"index"`
	// MyRole 是当前用户在该项目中的角色，仅用于接口返回，不落库。
	MyRole string `json:"my_role,omitempty" gorm:"-"`
}

// ProjectMember 记录项目成员及其在项目内的预算上限。
type ProjectMember struct {
	Id        int    `json:"id" gorm:"primaryKey"`
	ProjectId int    `json:"project_id" gorm:"not null;uniqueIndex:uk_project_member,priority:1"`
	UserId    int    `json:"user_id" gorm:"not null;uniqueIndex:uk_project_member,priority:2"`
	Role      string `json:"role" gorm:"type:varchar(16);not null"`
	MaxBudget int64  `json:"max_budget" gorm:"bigint;default:-1"`
	Spend     int64  `json:"spend" gorm:"bigint;default:0"`
	Quota     int64  `json:"quota" gorm:"bigint;default:0"`
	QuotaOut  int64  `json:"quota_out" gorm:"bigint;default:0"`
	CreatedAt int64  `json:"created_at" gorm:"bigint"`
}

// UserTenantRole describes an organization, team or project management role
// held by a user. Scope and ResourceId identify the resource the role applies to.
type UserTenantRole struct {
	Role        string `json:"role"`
	Scope       string `json:"scope"`
	ResourceId  int    `json:"resource_id"`
	Name        string `json:"name"`
	DisplayName string `json:"display_name"`
}

// TenantContext carries the organization, team and project attached to a relay
// request. TokenAuth stores it in the gin context for rate limiting, billing
// and log attribution.
type TenantContext struct {
	OrganizationId     int
	TeamId             int
	ProjectId          int
	IsServiceAccount   bool
	Organization       *Organization
	Team               *Team
	Project            *Project
	Member             *TeamMember
	OrganizationMember *OrganizationMember
	ProjectMember      *ProjectMember
}

// RateLimitScope returns the rate limit layer, entity id and policy that own
// the API key. Project keys use the project policy, team keys the team policy
// and organization keys the organization policy; parent layer rate limits are
// not inherited.
func (t *TenantContext) RateLimitScope() (layer string, id int, policy *TenantPolicy) {
	if t == nil {
		return "", 0, nil
	}
	if t.ProjectId > 0 {
		if t.Project == nil {
			return "project", 0, nil
		}
		return "project", t.Project.Id, &t.Project.TenantPolicy
	}
	if t.TeamId > 0 {
		if t.Team == nil {
			return "team", 0, nil
		}
		return "team", t.Team.Id, &t.Team.TenantPolicy
	}
	if t.OrganizationId > 0 {
		if t.Organization == nil {
			return "organization", 0, nil
		}
		return "organization", t.Organization.Id, &t.Organization.TenantPolicy
	}
	return "", 0, nil
}

// OrganizationIdOf returns the organization id or zero when no tenant is set.
func (t *TenantContext) OrganizationIdOf() int {
	if t == nil {
		return 0
	}
	return t.OrganizationId
}

func (t *TenantContext) TeamIdOf() int {
	if t == nil {
		return 0
	}
	return t.TeamId
}

func (t *TenantContext) ProjectIdOf() int {
	if t == nil {
		return 0
	}
	return t.ProjectId
}

func GetOrganizationById(id int) (*Organization, error) {
	if id <= 0 {
		return nil, gorm.ErrRecordNotFound
	}
	var org Organization
	if err := DB.First(&org, id).Error; err != nil {
		return nil, err
	}
	return &org, nil
}

func GetTeamById(id int) (*Team, error) {
	if id <= 0 {
		return nil, gorm.ErrRecordNotFound
	}
	var team Team
	if err := DB.First(&team, id).Error; err != nil {
		return nil, err
	}
	return &team, nil
}

func GetProjectById(id int) (*Project, error) {
	if id <= 0 {
		return nil, gorm.ErrRecordNotFound
	}
	var project Project
	if err := DB.First(&project, id).Error; err != nil {
		return nil, err
	}
	return &project, nil
}

func GetOrganizationMember(organizationId, userId int) (*OrganizationMember, error) {
	var member OrganizationMember
	err := DB.Where("organization_id = ? AND user_id = ?", organizationId, userId).First(&member).Error
	if err != nil {
		return nil, err
	}
	return &member, nil
}

// GetUserOrganizationMembership 返回用户唯一归属的组织成员记录，一个用户只能归属一个组织。
func GetUserOrganizationMembership(userId int) (*OrganizationMember, error) {
	var member OrganizationMember
	err := DB.Where("user_id = ?", userId).Order("id asc").First(&member).Error
	if err != nil {
		return nil, err
	}
	return &member, nil
}

// UserOrganizationBrief 是管理员用户列表展示的组织简要信息。
type UserOrganizationBrief struct {
	Id          int    `json:"id"`
	Name        string `json:"name"`
	DisplayName string `json:"display_name"`
	Role        string `json:"role"`
}

// GetUserOrganizationBriefs 批量返回用户所属组织的简要信息，不存在的用户或已删除的组织会被忽略。
func GetUserOrganizationBriefs(userIds []int) (map[int]*UserOrganizationBrief, error) {
	briefs := make(map[int]*UserOrganizationBrief)
	if len(userIds) == 0 {
		return briefs, nil
	}
	var members []OrganizationMember
	if err := DB.Where("user_id IN ?", userIds).Order("id asc").Find(&members).Error; err != nil {
		return nil, err
	}
	if len(members) == 0 {
		return briefs, nil
	}
	orgIds := make([]int, 0, len(members))
	for i := range members {
		orgIds = append(orgIds, members[i].OrganizationId)
	}
	var orgs []Organization
	if err := DB.Where("id IN ?", orgIds).Find(&orgs).Error; err != nil {
		return nil, err
	}
	orgById := make(map[int]*Organization, len(orgs))
	for i := range orgs {
		orgById[orgs[i].Id] = &orgs[i]
	}
	for i := range members {
		member := &members[i]
		if _, exists := briefs[member.UserId]; exists {
			continue
		}
		org, ok := orgById[member.OrganizationId]
		if !ok {
			continue
		}
		briefs[member.UserId] = &UserOrganizationBrief{
			Id:          org.Id,
			Name:        org.Name,
			DisplayName: org.DisplayName,
			Role:        member.Role,
		}
	}
	return briefs, nil
}

// CreateOrganizationMember 在事务内锁定用户行后创建组织成员，保证并发添加时一个用户最多只归属一个组织。
// 用户已是同一组织成员返回 ErrOrganizationMemberAlreadyExists，已归属其他组织返回 ErrUserBelongsToAnotherOrganization。
func CreateOrganizationMember(member *OrganizationMember, budget int64) error {
	if member == nil {
		return errors.New("organization member is required")
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		var userRow User
		err := lockForUpdate(tx).Select("id").Where("id = ?", member.UserId).Take(&userRow).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return gorm.ErrRecordNotFound
		}
		if err != nil {
			return err
		}
		// 锁定组织行，与 DeleteOrganization 串行化，避免向已删除的组织写入成员。
		var orgRow Organization
		if err := lockForUpdate(tx).Select("id").Where("id = ?", member.OrganizationId).Take(&orgRow).Error; err != nil {
			return err
		}
		var existing OrganizationMember
		err = tx.Where("user_id = ?", member.UserId).Order("id asc").Take(&existing).Error
		if err == nil {
			if existing.OrganizationId == member.OrganizationId {
				return ErrOrganizationMemberAlreadyExists
			}
			return ErrUserBelongsToAnotherOrganization
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if err := tx.Create(member).Error; err != nil {
			return err
		}
		// GORM 在 Create 时会用列默认值覆盖零值预算，需要显式回写。
		if err := tx.Model(&OrganizationMember{}).Where("id = ?", member.Id).Update("max_budget", budget).Error; err != nil {
			return err
		}
		member.MaxBudget = budget
		return nil
	})
}

// DeleteOrganization 回收组织及其成员额度、删除组织成员并软删除组织。
// 存在团队或绑定 API Key 的组织不能删除。事务内锁定组织行，
// 避免与 CreateOrganizationMember 并发时留下指向已删除组织的成员记录。
func DeleteOrganization(organizationId int) error {
	if organizationId <= 0 {
		return gorm.ErrRecordNotFound
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		var org Organization
		if err := lockForUpdate(tx).Where("id = ?", organizationId).Take(&org).Error; err != nil {
			return err
		}
		var teamCount int64
		if err := tx.Model(&Team{}).Where("organization_id = ?", org.Id).Count(&teamCount).Error; err != nil {
			return err
		}
		if teamCount > 0 {
			return ErrOrganizationHasTeams
		}
		var tokenCount int64
		if err := tx.Model(&Token{}).Where("organization_id = ? AND team_id = 0", org.Id).Count(&tokenCount).Error; err != nil {
			return err
		}
		if tokenCount > 0 {
			return ErrOrganizationHasBoundTokens
		}
		var members []OrganizationMember
		if err := tx.Where("organization_id = ?", org.Id).Find(&members).Error; err != nil {
			return err
		}
		for i := range members {
			if _, err := ReclaimAllTenantQuotaForAccountTx(tx, TenantQuotaTargetOrganizationMember, members[i].Id); err != nil {
				return err
			}
		}
		if _, err := ReclaimAllTenantQuotaForAccountTx(tx, TenantQuotaTargetOrganization, org.Id); err != nil {
			return err
		}
		if err := tx.Where("organization_id = ?", org.Id).Delete(&OrganizationMember{}).Error; err != nil {
			return err
		}
		if err := tx.Where("organization_id = ?", org.Id).Delete(&OrganizationInvitation{}).Error; err != nil {
			return err
		}
		return tx.Delete(&org).Error
	})
}

// OrganizationNameTaken 判断组织唯一标识是否已被其他未删除组织占用（忽略大小写）。
func OrganizationNameTaken(name string, excludeId int) (bool, error) {
	query := DB.Model(&Organization{}).Where("LOWER(name) = LOWER(?)", name)
	if excludeId > 0 {
		query = query.Where("id <> ?", excludeId)
	}
	var count int64
	if err := query.Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

// GetOrganizationRolesForUser 返回用户在指定组织中的角色映射，用于接口标记当前用户权限。
func GetOrganizationRolesForUser(userId int, organizationIds []int) (map[int]string, error) {
	roles := make(map[int]string, len(organizationIds))
	if userId == 0 || len(organizationIds) == 0 {
		return roles, nil
	}
	var members []*OrganizationMember
	if err := DB.Where("user_id = ? AND organization_id IN ?", userId, organizationIds).Find(&members).Error; err != nil {
		return nil, err
	}
	for _, member := range members {
		roles[member.OrganizationId] = member.Role
	}
	return roles, nil
}

// ListUserTenantRoles 返回用户持有的组织、团队与项目管理角色。
// 同一资源上拥有者只报告拥有者角色（拥有者必然也是管理员），
// 非拥有者的管理员报告为对应 scope 的管理员角色。
func ListUserTenantRoles(userId int) ([]UserTenantRole, error) {
	roles := make([]UserTenantRole, 0)
	if userId <= 0 {
		return roles, nil
	}
	member, err := GetUserOrganizationMembership(userId)
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	if member != nil && member.Role == OrganizationRoleAdmin {
		org, err := GetOrganizationById(member.OrganizationId)
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, err
		}
		if org != nil {
			roles = append(roles, UserTenantRole{
				Role:        TenantRoleOrganizationAdmin,
				Scope:       TenantRoleScopeOrganization,
				ResourceId:  org.Id,
				Name:        org.Name,
				DisplayName: org.DisplayName,
			})
		}
	}

	ownedTeams := make([]Team, 0)
	if err := DB.Where("owner_id = ?", userId).Order("id asc").Find(&ownedTeams).Error; err != nil {
		return nil, err
	}
	ownedTeamIds := make(map[int]struct{}, len(ownedTeams))
	for i := range ownedTeams {
		team := &ownedTeams[i]
		ownedTeamIds[team.Id] = struct{}{}
		roles = append(roles, UserTenantRole{
			Role:        TenantRoleTeamOwner,
			Scope:       TenantRoleScopeTeam,
			ResourceId:  team.Id,
			Name:        team.Name,
			DisplayName: team.DisplayName,
		})
	}
	adminTeamIds := make([]int, 0)
	if err := DB.Model(&TeamMember{}).
		Where("user_id = ? AND role = ?", userId, TeamRoleAdmin).
		Order("team_id asc").
		Pluck("team_id", &adminTeamIds).Error; err != nil {
		return nil, err
	}
	if len(adminTeamIds) > 0 {
		adminTeams := make([]Team, 0, len(adminTeamIds))
		if err := DB.Where("id IN ?", adminTeamIds).Order("id asc").Find(&adminTeams).Error; err != nil {
			return nil, err
		}
		for i := range adminTeams {
			team := &adminTeams[i]
			if _, owned := ownedTeamIds[team.Id]; owned {
				continue
			}
			roles = append(roles, UserTenantRole{
				Role:        TenantRoleTeamAdmin,
				Scope:       TenantRoleScopeTeam,
				ResourceId:  team.Id,
				Name:        team.Name,
				DisplayName: team.DisplayName,
			})
		}
	}

	ownedProjects := make([]Project, 0)
	if err := DB.Where("owner_id = ?", userId).Order("id asc").Find(&ownedProjects).Error; err != nil {
		return nil, err
	}
	ownedProjectIds := make(map[int]struct{}, len(ownedProjects))
	for i := range ownedProjects {
		project := &ownedProjects[i]
		ownedProjectIds[project.Id] = struct{}{}
		roles = append(roles, UserTenantRole{
			Role:        TenantRoleProjectOwner,
			Scope:       TenantRoleScopeProject,
			ResourceId:  project.Id,
			Name:        project.Name,
			DisplayName: project.DisplayName,
		})
	}
	adminProjectIds := make([]int, 0)
	if err := DB.Model(&ProjectMember{}).
		Where("user_id = ? AND role = ?", userId, ProjectRoleAdmin).
		Order("project_id asc").
		Pluck("project_id", &adminProjectIds).Error; err != nil {
		return nil, err
	}
	if len(adminProjectIds) > 0 {
		adminProjects := make([]Project, 0, len(adminProjectIds))
		if err := DB.Where("id IN ?", adminProjectIds).Order("id asc").Find(&adminProjects).Error; err != nil {
			return nil, err
		}
		for i := range adminProjects {
			project := &adminProjects[i]
			if _, owned := ownedProjectIds[project.Id]; owned {
				continue
			}
			roles = append(roles, UserTenantRole{
				Role:        TenantRoleProjectAdmin,
				Scope:       TenantRoleScopeProject,
				ResourceId:  project.Id,
				Name:        project.Name,
				DisplayName: project.DisplayName,
			})
		}
	}
	return roles, nil
}

func GetTeamMember(teamId, userId int) (*TeamMember, error) {
	var member TeamMember
	err := DB.Where("team_id = ? AND user_id = ?", teamId, userId).First(&member).Error
	if err != nil {
		return nil, err
	}
	return &member, nil
}

func GetProjectMember(projectId, userId int) (*ProjectMember, error) {
	var member ProjectMember
	err := DB.Where("project_id = ? AND user_id = ?", projectId, userId).First(&member).Error
	if err != nil {
		return nil, err
	}
	return &member, nil
}

func CountOrganizationTeams(organizationId int) (int64, error) {
	var count int64
	err := DB.Model(&Team{}).Where("organization_id = ?", organizationId).Count(&count).Error
	return count, err
}

func CountTeamProjects(teamId int) (int64, error) {
	var count int64
	err := DB.Model(&Project{}).Where("team_id = ?", teamId).Count(&count).Error
	return count, err
}

func CountTeamTokens(teamId int) (int64, error) {
	var count int64
	err := DB.Model(&Token{}).Where("team_id = ?", teamId).Count(&count).Error
	return count, err
}

func CountProjectTokens(projectId int) (int64, error) {
	var count int64
	err := DB.Model(&Token{}).Where("project_id = ?", projectId).Count(&count).Error
	return count, err
}

// GetTeamTokens lists the service account keys attached to a team, optionally
// limited to one project. Member-created keys are personal and are not listed
// here. projectId 0 lists every service account key of the team.
func GetTeamTokens(teamId int, projectId int, startIdx int, num int) ([]*Token, error) {
	var tokens []*Token
	query := DB.Where("team_id = ? AND user_id = 0", teamId)
	if projectId > 0 {
		query = query.Where("project_id = ?", projectId)
	}
	if startIdx > 0 {
		query = query.Offset(startIdx)
	}
	if num > 0 {
		query = query.Limit(num)
	}
	err := query.Order("id desc").Find(&tokens).Error
	return tokens, err
}

func CountTeamTokensByProject(teamId int, projectId int) (int64, error) {
	var count int64
	query := DB.Model(&Token{}).Where("team_id = ? AND user_id = 0", teamId)
	if projectId > 0 {
		query = query.Where("project_id = ?", projectId)
	}
	err := query.Count(&count).Error
	return count, err
}

// GetOrganizationTokens lists the organization-level service account keys.
func GetOrganizationTokens(organizationId int, startIdx int, num int) ([]*Token, error) {
	var tokens []*Token
	query := DB.Where("organization_id = ? AND team_id = 0 AND user_id = 0", organizationId)
	if startIdx > 0 {
		query = query.Offset(startIdx)
	}
	if num > 0 {
		query = query.Limit(num)
	}
	err := query.Order("id desc").Find(&tokens).Error
	return tokens, err
}

func CountOrganizationTokens(organizationId int) (int64, error) {
	var count int64
	err := DB.Model(&Token{}).Where("organization_id = ? AND team_id = 0 AND user_id = 0", organizationId).Count(&count).Error
	return count, err
}

// CountOrganizationBoundTokens counts every token bound to an organization
// without a team, covering organization service account keys and member-created
// organization-level keys.
func CountOrganizationBoundTokens(organizationId int) (int64, error) {
	var count int64
	err := DB.Model(&Token{}).Where("organization_id = ? AND team_id = 0", organizationId).Count(&count).Error
	return count, err
}

// RemoveOrganizationMember removes a user from an organization and cleans up the
// memberships and personal keys tied to that organization. Users who still own
// teams or projects in the organization must transfer ownership first. Service
// account keys (user_id = 0) are kept. It returns the number of keys removed.
func RemoveOrganizationMember(organizationId int, userId int) (int64, error) {
	var tokens []Token
	err := DB.Transaction(func(tx *gorm.DB) error {
		// 与 CreateOrganizationMember 保持相同的加锁顺序，串行化同一用户的组织成员变更。
		var userRow User
		userErr := lockForUpdate(tx).Select("id").Where("id = ?", userId).Take(&userRow).Error
		if userErr != nil && !errors.Is(userErr, gorm.ErrRecordNotFound) {
			return userErr
		}
		var member OrganizationMember
		if err := tx.Where("organization_id = ? AND user_id = ?", organizationId, userId).Take(&member).Error; err != nil {
			return err
		}
		var ownedTeams int64
		if err := tx.Model(&Team{}).Where("organization_id = ? AND owner_id = ?", organizationId, userId).Count(&ownedTeams).Error; err != nil {
			return err
		}
		if ownedTeams > 0 {
			return ErrOrganizationMemberOwnsTeams
		}
		var teamIds []int
		if err := tx.Model(&Team{}).Where("organization_id = ?", organizationId).Pluck("id", &teamIds).Error; err != nil {
			return err
		}
		var projectIds []int
		if len(teamIds) > 0 {
			var ownedProjects int64
			if err := tx.Model(&Project{}).Where("owner_id = ? AND team_id IN ?", userId, teamIds).Count(&ownedProjects).Error; err != nil {
				return err
			}
			if ownedProjects > 0 {
				return ErrOrganizationMemberOwnsProjects
			}
			if err := tx.Model(&Project{}).Where("team_id IN ?", teamIds).Pluck("id", &projectIds).Error; err != nil {
				return err
			}
		}
		if len(teamIds) > 0 {
			var teamMembers []TeamMember
			if err := tx.Where("user_id = ? AND team_id IN ?", userId, teamIds).Find(&teamMembers).Error; err != nil {
				return err
			}
			for i := range teamMembers {
				if _, err := ReclaimAllTenantQuotaForAccountTx(tx, TenantQuotaTargetTeamMember, teamMembers[i].Id); err != nil {
					return err
				}
			}
			if err := tx.Where("user_id = ? AND team_id IN ?", userId, teamIds).Delete(&TeamMember{}).Error; err != nil {
				return err
			}
		}
		if len(projectIds) > 0 {
			var projectMembers []ProjectMember
			if err := tx.Where("user_id = ? AND project_id IN ?", userId, projectIds).Find(&projectMembers).Error; err != nil {
				return err
			}
			for i := range projectMembers {
				if _, err := ReclaimAllTenantQuotaForAccountTx(tx, TenantQuotaTargetProjectMember, projectMembers[i].Id); err != nil {
					return err
				}
			}
			if err := tx.Where("user_id = ? AND project_id IN ?", userId, projectIds).Delete(&ProjectMember{}).Error; err != nil {
				return err
			}
		}
		tokenQuery := tx.Where("user_id = ?", userId)
		if len(teamIds) > 0 {
			tokenQuery = tokenQuery.Where("(team_id IN ? OR (organization_id = ? AND team_id = 0))", teamIds, organizationId)
		} else {
			tokenQuery = tokenQuery.Where("organization_id = ? AND team_id = 0", organizationId)
		}
		if err := tokenQuery.Find(&tokens).Error; err != nil {
			return err
		}
		if len(tokens) > 0 {
			tokenIds := make([]int, 0, len(tokens))
			for i := range tokens {
				tokenIds = append(tokenIds, tokens[i].Id)
			}
			if err := tx.Where("id IN ?", tokenIds).Delete(&Token{}).Error; err != nil {
				return err
			}
		}
		if _, err := ReclaimAllTenantQuotaForAccountTx(tx, TenantQuotaTargetOrganizationMember, member.Id); err != nil {
			return err
		}
		return tx.Where("id = ?", member.Id).Delete(&OrganizationMember{}).Error
	})
	if err != nil {
		return 0, err
	}
	if len(tokens) > 0 {
		if cacheErr := invalidateTokensCache(tokens); cacheErr != nil {
			common.SysLog(common.LogText("failed to invalidate token cache after removing organization member %d: %s", userId, cacheErr.Error()))
		}
	}
	return int64(len(tokens)), nil
}

// deleteUserTenantMembershipsTx 删除用户在所有组织、团队和项目中的成员关系，
// 并回收分配给这些成员账户的租户额度。用户拥有的团队和项目保持不变。
func deleteUserTenantMembershipsTx(tx *gorm.DB, userId int) error {
	var orgMembers []OrganizationMember
	if err := tx.Where("user_id = ?", userId).Find(&orgMembers).Error; err != nil {
		return err
	}
	for i := range orgMembers {
		if _, err := ReclaimAllTenantQuotaForAccountTx(tx, TenantQuotaTargetOrganizationMember, orgMembers[i].Id); err != nil {
			return err
		}
	}
	if err := tx.Where("user_id = ?", userId).Delete(&OrganizationMember{}).Error; err != nil {
		return err
	}
	var teamMembers []TeamMember
	if err := tx.Where("user_id = ?", userId).Find(&teamMembers).Error; err != nil {
		return err
	}
	for i := range teamMembers {
		if _, err := ReclaimAllTenantQuotaForAccountTx(tx, TenantQuotaTargetTeamMember, teamMembers[i].Id); err != nil {
			return err
		}
	}
	if err := tx.Where("user_id = ?", userId).Delete(&TeamMember{}).Error; err != nil {
		return err
	}
	var projectMembers []ProjectMember
	if err := tx.Where("user_id = ?", userId).Find(&projectMembers).Error; err != nil {
		return err
	}
	for i := range projectMembers {
		if _, err := ReclaimAllTenantQuotaForAccountTx(tx, TenantQuotaTargetProjectMember, projectMembers[i].Id); err != nil {
			return err
		}
	}
	return tx.Where("user_id = ?", userId).Delete(&ProjectMember{}).Error
}

// RemoveTeamMember deletes the membership and soft-deletes the keys the member
// created in the team. Service account keys (user_id = 0) are kept.
func RemoveTeamMember(teamId int, userId int) (int64, error) {
	var tokens []Token
	if err := DB.Where("user_id = ? AND team_id = ?", userId, teamId).Find(&tokens).Error; err != nil {
		return 0, err
	}
	var projectIds []int
	if err := DB.Model(&Project{}).Where("team_id = ?", teamId).Pluck("id", &projectIds).Error; err != nil {
		return 0, err
	}
	err := DB.Transaction(func(tx *gorm.DB) error {
		var ownedProjects int64
		if err := tx.Model(&Project{}).Where("team_id = ? AND owner_id = ?", teamId, userId).Count(&ownedProjects).Error; err != nil {
			return err
		}
		if ownedProjects > 0 {
			return ErrTeamMemberOwnsProjects
		}
		var member TeamMember
		memberErr := tx.Where("team_id = ? AND user_id = ?", teamId, userId).Take(&member).Error
		if memberErr != nil && !errors.Is(memberErr, gorm.ErrRecordNotFound) {
			return memberErr
		}
		if memberErr == nil {
			if _, err := ReclaimAllTenantQuotaForAccountTx(tx, TenantQuotaTargetTeamMember, member.Id); err != nil {
				return err
			}
		}
		if len(projectIds) > 0 {
			var projectMembers []ProjectMember
			if err := tx.Where("user_id = ? AND project_id IN ?", userId, projectIds).Find(&projectMembers).Error; err != nil {
				return err
			}
			for i := range projectMembers {
				if _, err := ReclaimAllTenantQuotaForAccountTx(tx, TenantQuotaTargetProjectMember, projectMembers[i].Id); err != nil {
					return err
				}
			}
		}
		if err := tx.Where("team_id = ? AND user_id = ?", teamId, userId).Delete(&TeamMember{}).Error; err != nil {
			return err
		}
		if len(projectIds) > 0 {
			if err := tx.Where("user_id = ? AND project_id IN ?", userId, projectIds).Delete(&ProjectMember{}).Error; err != nil {
				return err
			}
		}
		if len(tokens) == 0 {
			return nil
		}
		return tx.Where("user_id = ? AND team_id = ?", userId, teamId).Delete(&Token{}).Error
	})
	if err != nil {
		return 0, err
	}
	if len(tokens) > 0 {
		if cacheErr := invalidateTokensCache(tokens); cacheErr != nil {
			common.SysLog(common.LogText("failed to invalidate token cache after removing team member %d: %s", userId, cacheErr.Error()))
		}
	}
	return int64(len(tokens)), nil
}

// AddTenantSpend accumulates settled quota into the tenant hierarchy.
// memberUserId > 0 also accumulates the team member's own spend, together with
// the organization member and project member spend when those records exist.
func AddTenantSpend(organizationId, teamId, projectId, memberUserId int, quota int64) {
	if quota <= 0 {
		return
	}
	if projectId > 0 {
		if err := DB.Model(&Project{}).Where("id = ?", projectId).Update("spend", gorm.Expr("spend + ?", quota)).Error; err != nil {
			common.SysLog(common.LogText("failed to accumulate spend for project %d: %s", projectId, err.Error()))
		}
		if memberUserId > 0 {
			if err := DB.Model(&ProjectMember{}).Where("project_id = ? AND user_id = ?", projectId, memberUserId).Update("spend", gorm.Expr("spend + ?", quota)).Error; err != nil {
				common.SysLog(common.LogText("failed to accumulate spend for project %d member %d: %s", projectId, memberUserId, err.Error()))
			}
		}
	}
	if teamId > 0 {
		if err := DB.Model(&Team{}).Where("id = ?", teamId).Update("spend", gorm.Expr("spend + ?", quota)).Error; err != nil {
			common.SysLog(common.LogText("failed to accumulate spend for team %d: %s", teamId, err.Error()))
		}
		if memberUserId > 0 {
			if err := DB.Model(&TeamMember{}).Where("team_id = ? AND user_id = ?", teamId, memberUserId).Update("spend", gorm.Expr("spend + ?", quota)).Error; err != nil {
				common.SysLog(common.LogText("failed to accumulate spend for team %d member %d: %s", teamId, memberUserId, err.Error()))
			}
		}
	}
	if organizationId > 0 {
		if err := DB.Model(&Organization{}).Where("id = ?", organizationId).Update("spend", gorm.Expr("spend + ?", quota)).Error; err != nil {
			common.SysLog(common.LogText("failed to accumulate spend for organization %d: %s", organizationId, err.Error()))
		}
		if memberUserId > 0 {
			if err := DB.Model(&OrganizationMember{}).Where("organization_id = ? AND user_id = ?", organizationId, memberUserId).Update("spend", gorm.Expr("spend + ?", quota)).Error; err != nil {
				common.SysLog(common.LogText("failed to accumulate spend for organization %d member %d: %s", organizationId, memberUserId, err.Error()))
			}
		}
	}
}

// ResolveTenantIdsForToken returns the organization and team ids attached to a
// token. It is used when a log is written without a request context, such as
// asynchronous task billing.
func ResolveTenantIdsForToken(token *Token) (organizationId int, teamId int, projectId int) {
	if token == nil {
		return 0, 0, 0
	}
	teamId = token.TeamId
	projectId = token.ProjectId
	organizationId = token.OrganizationId
	if teamId > 0 {
		var team Team
		if err := DB.Select("id", "organization_id").First(&team, teamId).Error; err == nil {
			organizationId = team.OrganizationId
		}
	}
	return organizationId, teamId, projectId
}

// VisibleOrganizationIds returns the organization ids a user may see. A user
// belongs to at most one organization. The boolean reports whether every
// organization is visible (global admins).
func VisibleOrganizationIds(userId int) ([]int, bool, error) {
	if IsAdmin(userId) {
		return nil, true, nil
	}
	member, err := GetUserOrganizationMembership(userId)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return []int{member.OrganizationId}, false, nil
}

// VisibleTeamIds returns the team ids a user may see: teams they belong to,
// teams they own, teams containing projects they own, and teams of
// organizations they administer. The boolean reports whether every team is
// visible (global admins).
func VisibleTeamIds(userId int) ([]int, bool, error) {
	if IsAdmin(userId) {
		return nil, true, nil
	}
	var ids []int
	if err := DB.Model(&TeamMember{}).
		Where("user_id = ?", userId).
		Pluck("team_id", &ids).Error; err != nil {
		return nil, false, err
	}
	var ownedTeamIds []int
	if err := DB.Model(&Team{}).
		Where("owner_id = ?", userId).
		Pluck("id", &ownedTeamIds).Error; err != nil {
		return nil, false, err
	}
	ids = append(ids, ownedTeamIds...)
	var ownedProjectTeamIds []int
	if err := DB.Model(&Project{}).
		Where("owner_id = ?", userId).
		Distinct("team_id").
		Pluck("team_id", &ownedProjectTeamIds).Error; err != nil {
		return nil, false, err
	}
	ids = append(ids, ownedProjectTeamIds...)
	var organizationIds []int
	if err := DB.Model(&OrganizationMember{}).
		Where("user_id = ? AND role = ?", userId, OrganizationRoleAdmin).
		Pluck("organization_id", &organizationIds).Error; err != nil {
		return nil, false, err
	}
	if len(organizationIds) > 0 {
		var organizationTeamIds []int
		if err := DB.Model(&Team{}).
			Where("organization_id IN ?", organizationIds).
			Pluck("id", &organizationTeamIds).Error; err != nil {
			return nil, false, err
		}
		ids = append(ids, organizationTeamIds...)
	}
	slices.Sort(ids)
	ids = slices.Compact(ids)
	return ids, false, nil
}

func ListOrganizations(ids []int, all bool, keyword string, startIdx, num int) ([]*Organization, int64, error) {
	if !all && len(ids) == 0 {
		return []*Organization{}, 0, nil
	}
	query := DB.Model(&Organization{})
	if !all {
		query = query.Where("id IN ?", ids)
	}
	if trimmed := strings.TrimSpace(keyword); trimmed != "" {
		like := "%" + trimmed + "%"
		query = query.Where("name LIKE ? OR display_name LIKE ?", like, like)
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	organizations := make([]*Organization, 0)
	if err := query.Order("id desc").Offset(startIdx).Limit(num).Find(&organizations).Error; err != nil {
		return nil, 0, err
	}
	return organizations, total, nil
}

func ListTeams(ids []int, all bool, organizationId int, keyword string, startIdx, num int) ([]*Team, int64, error) {
	if !all && len(ids) == 0 {
		return []*Team{}, 0, nil
	}
	query := DB.Model(&Team{})
	if !all {
		query = query.Where("id IN ?", ids)
	}
	if organizationId > 0 {
		query = query.Where("organization_id = ?", organizationId)
	}
	if trimmed := strings.TrimSpace(keyword); trimmed != "" {
		like := "%" + trimmed + "%"
		query = query.Where("name LIKE ? OR display_name LIKE ?", like, like)
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	teams := make([]*Team, 0)
	if err := query.Order("id desc").Offset(startIdx).Limit(num).Find(&teams).Error; err != nil {
		return nil, 0, err
	}
	return teams, total, nil
}

func ListProjects(ids []int, all bool, teamId int, keyword string, startIdx, num int) ([]*Project, int64, error) {
	if !all && len(ids) == 0 {
		return []*Project{}, 0, nil
	}
	query := DB.Model(&Project{})
	if !all {
		query = query.Where("team_id IN ?", ids)
	}
	if teamId > 0 {
		query = query.Where("team_id = ?", teamId)
	}
	if trimmed := strings.TrimSpace(keyword); trimmed != "" {
		like := "%" + trimmed + "%"
		query = query.Where("name LIKE ? OR display_name LIKE ?", like, like)
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	projects := make([]*Project, 0)
	if err := query.Order("id desc").Offset(startIdx).Limit(num).Find(&projects).Error; err != nil {
		return nil, 0, err
	}
	return projects, total, nil
}

func ListOrganizationMembers(organizationId int) ([]*OrganizationMember, error) {
	members := make([]*OrganizationMember, 0)
	err := DB.Where("organization_id = ?", organizationId).Order("id asc").Find(&members).Error
	return members, err
}

func ListTeamMembers(teamId int) ([]*TeamMember, error) {
	members := make([]*TeamMember, 0)
	err := DB.Where("team_id = ?", teamId).Order("id asc").Find(&members).Error
	return members, err
}

func ListProjectMembers(projectId int) ([]*ProjectMember, error) {
	members := make([]*ProjectMember, 0)
	err := DB.Where("project_id = ?", projectId).Order("id asc").Find(&members).Error
	return members, err
}

// SearchTenantUserCandidates 搜索可添加为租户成员的启用用户，排除已有成员后按 ID 倒序返回。
func SearchTenantUserCandidates(keyword string, excludeUserIds []int, limit int) ([]*User, error) {
	query := DB.Model(&User{}).Where("status = ?", common.UserStatusEnabled)
	if trimmed := strings.TrimSpace(keyword); trimmed != "" {
		like := "%" + trimmed + "%"
		likeCondition := "username LIKE ? OR email LIKE ? OR display_name LIKE ?"
		likeArgs := []any{like, like, like}
		if id, err := strconv.Atoi(trimmed); err == nil {
			likeCondition = "id = ? OR " + likeCondition
			likeArgs = append([]any{id}, likeArgs...)
		}
		query = query.Where("("+likeCondition+")", likeArgs...)
	}
	if len(excludeUserIds) > 0 {
		query = query.Where("id NOT IN ?", excludeUserIds)
	}
	users := make([]*User, 0, limit)
	if err := query.Select("id", "username", "display_name", "email").Order("id desc").Limit(limit).Find(&users).Error; err != nil {
		return nil, err
	}
	return users, nil
}

// ListAllOrganizationMemberUserIds 返回所有已归属任意组织的用户 ID。
func ListAllOrganizationMemberUserIds() ([]int, error) {
	ids := make([]int, 0)
	err := DB.Model(&OrganizationMember{}).Distinct("user_id").Pluck("user_id", &ids).Error
	return ids, err
}

func ListTeamMemberUserIds(teamId int) ([]int, error) {
	ids := make([]int, 0)
	err := DB.Model(&TeamMember{}).Where("team_id = ?", teamId).Pluck("user_id", &ids).Error
	return ids, err
}

func ListProjectMemberUserIds(projectId int) ([]int, error) {
	ids := make([]int, 0)
	err := DB.Model(&ProjectMember{}).Where("project_id = ?", projectId).Pluck("user_id", &ids).Error
	return ids, err
}
