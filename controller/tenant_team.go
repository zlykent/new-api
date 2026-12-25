package controller

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type teamRequest struct {
	Name             string  `json:"name"`
	DisplayName      *string `json:"display_name"`
	OrganizationId   int     `json:"organization_id"`
	TeamMemberBudget *int64  `json:"team_member_budget"`
	tenantPolicyInput
}

type teamResponse struct {
	*model.Team
	OrganizationName string           `json:"organization_name,omitempty"`
	Owner            *tenantUserBrief `json:"owner,omitempty"`
}

type teamMemberRequest struct {
	UserId          int    `json:"user_id"`
	Role            string `json:"role"`
	MaxBudgetInTeam *int64 `json:"max_budget_in_team"`
}

// teamRoleForUser 返回用户在团队中的可管理角色，与 resolveTeamAccess 的权限层级一致。
func teamRoleForUser(team *model.Team, userId int, organizationRoles map[int]string, teamMembers map[int]*model.TeamMember) string {
	if team == nil {
		return ""
	}
	if team.OrganizationId > 0 && organizationRoles[team.OrganizationId] == model.OrganizationRoleAdmin {
		return model.TenantRoleOrganizationAdmin
	}
	if team.OwnerId != 0 && team.OwnerId == userId {
		return model.TenantRoleTeamOwner
	}
	member := teamMembers[team.Id]
	if member == nil {
		return ""
	}
	if member.Role == model.TeamRoleAdmin {
		return model.TenantRoleTeamAdmin
	}
	return model.TeamRoleUser
}

// applyTeamRoles 为团队列表填充当前用户在各团队中的角色，用于前端判断可执行的管理操作。
func applyTeamRoles(teams []*model.Team, userId int) error {
	if userId <= 0 || len(teams) == 0 {
		return nil
	}
	if model.IsAdmin(userId) {
		for _, team := range teams {
			team.MyRole = model.TenantRoleOrganizationAdmin
		}
		return nil
	}
	teamIds := make([]int, 0, len(teams))
	seenTeams := make(map[int]bool, len(teams))
	organizationIds := make([]int, 0, len(teams))
	seenOrganizations := make(map[int]bool, len(teams))
	for _, team := range teams {
		if !seenTeams[team.Id] {
			seenTeams[team.Id] = true
			teamIds = append(teamIds, team.Id)
		}
		if team.OrganizationId > 0 && !seenOrganizations[team.OrganizationId] {
			seenOrganizations[team.OrganizationId] = true
			organizationIds = append(organizationIds, team.OrganizationId)
		}
	}
	teamMembers := make(map[int]*model.TeamMember, len(teamIds))
	var members []model.TeamMember
	if err := model.DB.Where("user_id = ? AND team_id IN ?", userId, teamIds).Find(&members).Error; err != nil {
		return err
	}
	for i := range members {
		teamMembers[members[i].TeamId] = &members[i]
	}
	organizationRoles, err := model.GetOrganizationRolesForUser(userId, organizationIds)
	if err != nil {
		return err
	}
	for _, team := range teams {
		team.MyRole = teamRoleForUser(team, userId, organizationRoles, teamMembers)
	}
	return nil
}

func buildTeamResponses(teams []*model.Team, userId int) ([]teamResponse, error) {
	responses := make([]teamResponse, 0, len(teams))
	if len(teams) == 0 {
		return responses, nil
	}
	if err := applyTeamRoles(teams, userId); err != nil {
		return nil, err
	}
	organizationIds := make([]int, 0)
	seen := make(map[int]bool)
	for _, team := range teams {
		if team.OrganizationId > 0 && !seen[team.OrganizationId] {
			seen[team.OrganizationId] = true
			organizationIds = append(organizationIds, team.OrganizationId)
		}
	}
	organizationNames := make(map[int]string, len(organizationIds))
	if len(organizationIds) > 0 {
		var organizations []model.Organization
		if err := model.DB.Select("id", "name", "display_name").Where("id IN ?", organizationIds).Find(&organizations).Error; err != nil {
			return nil, err
		}
		for _, organization := range organizations {
			if organization.DisplayName != "" {
				organizationNames[organization.Id] = organization.DisplayName
			} else {
				organizationNames[organization.Id] = organization.Name
			}
		}
	}
	ownerIds := make([]int, 0, len(teams))
	seenOwners := make(map[int]bool, len(teams))
	for _, team := range teams {
		if team.OwnerId > 0 && !seenOwners[team.OwnerId] {
			seenOwners[team.OwnerId] = true
			ownerIds = append(ownerIds, team.OwnerId)
		}
	}
	owners, err := loadTenantUserBriefs(ownerIds)
	if err != nil {
		return nil, err
	}
	for _, team := range teams {
		responses = append(responses, teamResponse{
			Team:             team,
			OrganizationName: organizationNames[team.OrganizationId],
			Owner:            owners[team.OwnerId],
		})
	}
	return responses, nil
}

func GetTeams(c *gin.Context) {
	ids, all, err := model.VisibleTeamIds(c.GetInt("id"))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	organizationId := 0
	if raw := c.Query("organization_id"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 0 {
			respondTenantError(c, http.StatusBadRequest, "Invalid parameters")
			return
		}
		organizationId = parsed
	}
	pageInfo := common.GetPageQuery(c)
	teams, total, err := model.ListTeams(ids, all, organizationId, c.Query("keyword"), pageInfo.GetStartIdx(), pageInfo.GetPageSize())
	if err != nil {
		common.ApiError(c, err)
		return
	}
	responses, err := buildTeamResponses(teams, c.GetInt("id"))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	pageInfo.SetTotal(int(total))
	pageInfo.SetItems(responses)
	common.ApiSuccess(c, pageInfo)
}

func GetTeam(c *gin.Context) {
	id, ok := parseTenantId(c)
	if !ok {
		return
	}
	team, err := model.GetTeamById(id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		respondTenantError(c, http.StatusNotFound, "Team not found")
		return
	}
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if resolveTeamAccess(team, c.GetInt("id")) == teamAccessNone {
		respondTenantError(c, http.StatusNotFound, "Team not found")
		return
	}
	responses, err := buildTeamResponses([]*model.Team{team}, c.GetInt("id"))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, responses[0])
}

func CreateTeam(c *gin.Context) {
	userId := c.GetInt("id")
	var request teamRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		common.ApiError(c, err)
		return
	}
	isAdmin := model.IsAdmin(userId)
	// 非全局管理员未指定组织时自动归属其所属组织；未加入任何组织的用户可以创建不归属任何组织的团队。
	if request.OrganizationId <= 0 && !isAdmin {
		member, err := model.GetUserOrganizationMembership(userId)
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			common.ApiError(c, err)
			return
		}
		if member != nil {
			request.OrganizationId = member.OrganizationId
		}
	}
	var organization *model.Organization
	if request.OrganizationId > 0 {
		org, err := model.GetOrganizationById(request.OrganizationId)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			respondTenantError(c, http.StatusNotFound, "Organization not found")
			return
		}
		if err != nil {
			common.ApiError(c, err)
			return
		}
		// 组织内的任意成员（含组织管理员）都可以在所属组织下创建团队；全局管理员不受限制。
		if !isAdmin {
			if _, err := model.GetOrganizationMember(org.Id, userId); err != nil {
				respondTenantError(c, http.StatusForbidden, "Permission denied")
				return
			}
		}
		organization = org
	}
	name, displayName, err := normalizeTenantName(request.Name, request.DisplayName)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	team := model.Team{
		OrganizationId:   request.OrganizationId,
		Name:             name,
		DisplayName:      displayName,
		OwnerId:          userId,
		TeamMemberBudget: -1,
		CreatedBy:        userId,
	}
	if err := request.applyToPolicy(&team.TenantPolicy, true); err != nil {
		common.ApiError(c, err)
		return
	}
	if organization != nil {
		if err := validatePolicyWithinParent(&team.TenantPolicy, &organization.TenantPolicy); err != nil {
			common.ApiError(c, err)
			return
		}
	}
	if request.TeamMemberBudget != nil {
		if err := validateTeamMemberBudget(&team, *request.TeamMemberBudget, organization); err != nil {
			common.ApiError(c, err)
			return
		}
		team.TeamMemberBudget = *request.TeamMemberBudget
	}
	now := common.GetTimestamp()
	team.CreatedAt, team.UpdatedAt = now, now
	// GORM replaces zero values that carry default tags, so remember the
	// requested values and write them back inside the same transaction.
	status, maxBudget, budgetResetAt, memberBudget := team.Status, team.MaxBudget, team.BudgetResetAt, team.TeamMemberBudget
	err = model.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&team).Error; err != nil {
			return err
		}
		team.Status, team.MaxBudget, team.BudgetResetAt, team.TeamMemberBudget = status, maxBudget, budgetResetAt, memberBudget
		if err := tx.Model(&model.Team{}).Where("id = ?", team.Id).Updates(map[string]any{
			"status":             status,
			"max_budget":         maxBudget,
			"budget_reset_at":    budgetResetAt,
			"team_member_budget": memberBudget,
		}).Error; err != nil {
			return err
		}
		// 创建者即团队拥有者，同时确保拥有者以团队管理员身份出现在成员列表中。
		return tx.Create(&model.TeamMember{
			TeamId:          team.Id,
			UserId:          userId,
			Role:            model.TeamRoleAdmin,
			MaxBudgetInTeam: -1,
			CreatedAt:       now,
		}).Error
	})
	if err != nil {
		common.ApiError(c, err)
		return
	}
	responses, err := buildTeamResponses([]*model.Team{&team}, userId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, responses[0])
}

func UpdateTeam(c *gin.Context) {
	id, ok := parseTenantId(c)
	if !ok {
		return
	}
	userId := c.GetInt("id")
	team, err := model.GetTeamById(id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		respondTenantError(c, http.StatusNotFound, "Team not found")
		return
	}
	if err != nil {
		common.ApiError(c, err)
		return
	}
	access := resolveTeamAccess(team, userId)
	if access == teamAccessNone {
		respondTenantError(c, http.StatusNotFound, "Team not found")
		return
	}
	if access == teamAccessMember {
		respondTenantError(c, http.StatusForbidden, "Permission denied")
		return
	}
	var request teamRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		common.ApiError(c, err)
		return
	}
	organization, err := teamParentOrganization(team)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if access == teamAccessTeamAdmin {
		// 团队管理员可编辑本团队的模型自定义参数与备注，其余字段由组织或全局管理员维护。
		if trimmed := strings.TrimSpace(request.Name); trimmed != "" && trimmed != team.Name {
			respondTenantError(c, http.StatusForbidden, "Permission denied")
			return
		}
		if request.DisplayName != nil && strings.TrimSpace(*request.DisplayName) != team.DisplayName {
			respondTenantError(c, http.StatusForbidden, "Permission denied")
			return
		}
		if request.TeamMemberBudget != nil && *request.TeamMemberBudget != team.TeamMemberBudget {
			respondTenantError(c, http.StatusForbidden, "Permission denied")
			return
		}
		if request.OrganizationId != 0 && request.OrganizationId != team.OrganizationId {
			respondTenantError(c, http.StatusForbidden, "Permission denied")
			return
		}
		if request.policyChangesOutside(&team.TenantPolicy, map[string]bool{
			"custom_params":           true,
			"model_custom_params":     true,
			"own_model_custom_params": true,
			"remark":                  true,
		}) {
			respondTenantError(c, http.StatusForbidden, "Permission denied")
			return
		}
		restricted := tenantPolicyInput{
			CustomParams:         request.CustomParams,
			ModelCustomParams:    request.ModelCustomParams,
			OwnModelCustomParams: request.OwnModelCustomParams,
			Remark:               request.Remark,
		}
		if err := restricted.applyToPolicy(&team.TenantPolicy, false); err != nil {
			common.ApiError(c, err)
			return
		}
	} else {
		if request.OrganizationId != 0 && request.OrganizationId != team.OrganizationId {
			common.ApiError(c, common.NewMessage("Team organization cannot be changed"))
			return
		}
		if trimmed := strings.TrimSpace(request.Name); trimmed != "" {
			if utf8.RuneCountInString(trimmed) > 64 {
				common.ApiError(c, common.NewMessage("Name is too long"))
				return
			}
			team.Name = trimmed
		}
		if request.DisplayName != nil {
			display := strings.TrimSpace(*request.DisplayName)
			if utf8.RuneCountInString(display) > 128 {
				common.ApiError(c, common.NewMessage("Display name is too long"))
				return
			}
			team.DisplayName = display
		}
		if err := request.applyToPolicy(&team.TenantPolicy, false); err != nil {
			common.ApiError(c, err)
			return
		}
		if organization != nil {
			if err := validatePolicyWithinParent(&team.TenantPolicy, &organization.TenantPolicy); err != nil {
				common.ApiError(c, err)
				return
			}
		}
		budget := team.TeamMemberBudget
		if request.TeamMemberBudget != nil {
			budget = *request.TeamMemberBudget
		}
		if err := validateTeamMemberBudget(team, budget, organization); err != nil {
			common.ApiError(c, err)
			return
		}
		team.TeamMemberBudget = budget
	}
	team.UpdatedAt = common.GetTimestamp()
	if err := model.DB.Model(&model.Team{}).Where("id = ?", team.Id).
		Select("name", "display_name", "team_member_budget", "status", "models", "max_budget", "budget_duration",
			"budget_reset_at", "rpm_limit", "tpm_limit", "model_rpm_limits", "model_tpm_limits", "custom_params",
			"model_custom_params", "own_model_custom_params", "remark", "updated_at").
		Updates(team).Error; err != nil {
		common.ApiError(c, err)
		return
	}
	responses, err := buildTeamResponses([]*model.Team{team}, userId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, responses[0])
}

func DeleteTeam(c *gin.Context) {
	id, ok := parseTenantId(c)
	if !ok {
		return
	}
	team, err := model.GetTeamById(id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		respondTenantError(c, http.StatusNotFound, "Team not found")
		return
	}
	if err != nil {
		common.ApiError(c, err)
		return
	}
	access := resolveTeamAccess(team, c.GetInt("id"))
	if access == teamAccessNone {
		respondTenantError(c, http.StatusNotFound, "Team not found")
		return
	}
	if access < teamAccessTeamAdmin {
		respondTenantError(c, http.StatusForbidden, "Permission denied")
		return
	}
	projectCount, err := model.CountTeamProjects(team.Id)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if projectCount > 0 {
		common.ApiError(c, common.NewMessage("Team has projects and cannot be deleted"))
		return
	}
	tokenCount, err := model.CountTeamTokens(team.Id)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if tokenCount > 0 {
		common.ApiError(c, common.NewMessage("Team has API keys and cannot be deleted"))
		return
	}
	err = model.DB.Transaction(func(tx *gorm.DB) error {
		var members []model.TeamMember
		if err := tx.Where("team_id = ?", team.Id).Find(&members).Error; err != nil {
			return err
		}
		for i := range members {
			if _, err := model.ReclaimAllTenantQuotaForAccountTx(tx, model.TenantQuotaTargetTeamMember, members[i].Id); err != nil {
				return err
			}
		}
		if _, err := model.ReclaimAllTenantQuotaForAccountTx(tx, model.TenantQuotaTargetTeam, team.Id); err != nil {
			return err
		}
		if err := tx.Where("team_id = ?", team.Id).Delete(&model.TeamMember{}).Error; err != nil {
			return err
		}
		return tx.Delete(team).Error
	})
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, nil)
}

// loadTeamForAdmin loads the :id team and requires team admin access or higher.
func loadTeamForAdmin(c *gin.Context) (*model.Team, bool) {
	id, ok := parseTenantId(c)
	if !ok {
		return nil, false
	}
	team, err := model.GetTeamById(id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		respondTenantError(c, http.StatusNotFound, "Team not found")
		return nil, false
	}
	if err != nil {
		common.ApiError(c, err)
		return nil, false
	}
	access := resolveTeamAccess(team, c.GetInt("id"))
	if access == teamAccessNone {
		respondTenantError(c, http.StatusNotFound, "Team not found")
		return nil, false
	}
	if access < teamAccessTeamAdmin {
		respondTenantError(c, http.StatusForbidden, "Permission denied")
		return nil, false
	}
	return team, true
}

// GetTeamUserCandidates 供团队管理员及以上角色在添加团队成员时搜索候选用户。
// 传入 exclude_members=true 时排除团队中已有的成员。
func GetTeamUserCandidates(c *gin.Context) {
	team, ok := loadTeamForAdmin(c)
	if !ok {
		return
	}
	var excludeUserIds []int
	if c.Query("exclude_members") == "true" {
		ids, err := model.ListTeamMemberUserIds(team.Id)
		if err != nil {
			common.ApiError(c, err)
			return
		}
		excludeUserIds = ids
	}
	respondTenantUserCandidates(c, excludeUserIds)
}

func GetTeamMembers(c *gin.Context) {
	id, ok := parseTenantId(c)
	if !ok {
		return
	}
	team, err := model.GetTeamById(id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		respondTenantError(c, http.StatusNotFound, "Team not found")
		return
	}
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if resolveTeamAccess(team, c.GetInt("id")) == teamAccessNone {
		respondTenantError(c, http.StatusNotFound, "Team not found")
		return
	}
	members, err := model.ListTeamMembers(team.Id)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	userIds := make([]int, 0, len(members))
	for _, member := range members {
		userIds = append(userIds, member.UserId)
	}
	briefs, err := loadTenantUserBriefs(userIds)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	responses := make([]teamMemberResponse, 0, len(members))
	for _, member := range members {
		responses = append(responses, teamMemberResponse{
			TeamMember: member,
			User:       briefs[member.UserId],
		})
	}
	common.ApiSuccess(c, responses)
}

func AddTeamMember(c *gin.Context) {
	team, ok := loadTeamForAdmin(c)
	if !ok {
		return
	}
	var request teamMemberRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		common.ApiError(c, err)
		return
	}
	role := strings.TrimSpace(request.Role)
	if role == "" {
		role = model.TeamRoleUser
	}
	if role != model.TeamRoleUser && role != model.TeamRoleAdmin {
		common.ApiError(c, common.NewMessage("Invalid role"))
		return
	}
	organization, err := teamParentOrganization(team)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	budget := int64(-1)
	if request.MaxBudgetInTeam != nil {
		budget = *request.MaxBudgetInTeam
	}
	if err := validateTeamMemberBudget(team, budget, organization); err != nil {
		common.ApiError(c, err)
		return
	}
	if err := ensureTenantUserExists(request.UserId); err != nil {
		common.ApiError(c, err)
		return
	}
	if _, err := model.GetTeamMember(team.Id, request.UserId); err == nil {
		common.ApiError(c, common.NewMessage("User is already a member"))
		return
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		common.ApiError(c, err)
		return
	}
	member := model.TeamMember{
		TeamId:          team.Id,
		UserId:          request.UserId,
		Role:            role,
		MaxBudgetInTeam: budget,
		CreatedAt:       common.GetTimestamp(),
	}
	if err := model.DB.Create(&member).Error; err != nil {
		common.ApiError(c, err)
		return
	}
	// GORM writes the column default over a zero budget on Create; persist the
	// requested budget explicitly.
	if err := model.DB.Model(&model.TeamMember{}).Where("id = ?", member.Id).Update("max_budget_in_team", budget).Error; err != nil {
		common.ApiError(c, err)
		return
	}
	member.MaxBudgetInTeam = budget
	common.ApiSuccess(c, member)
}

func UpdateTeamMember(c *gin.Context) {
	team, ok := loadTeamForAdmin(c)
	if !ok {
		return
	}
	targetUserId, err := strconv.Atoi(c.Param("user_id"))
	if err != nil || targetUserId <= 0 {
		respondTenantError(c, http.StatusBadRequest, "Invalid parameters")
		return
	}
	member, err := model.GetTeamMember(team.Id, targetUserId)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		respondTenantError(c, http.StatusNotFound, "Member not found")
		return
	}
	if err != nil {
		common.ApiError(c, err)
		return
	}
	var request teamMemberRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		common.ApiError(c, err)
		return
	}
	updates := map[string]any{}
	if role := strings.TrimSpace(request.Role); role != "" {
		if role != model.TeamRoleUser && role != model.TeamRoleAdmin {
			common.ApiError(c, common.NewMessage("Invalid role"))
			return
		}
		if team.OwnerId > 0 && team.OwnerId == targetUserId && role != model.TeamRoleAdmin {
			common.ApiError(c, common.NewMessage("Team owner must remain a team admin"))
			return
		}
		updates["role"] = role
		member.Role = role
	}
	if request.MaxBudgetInTeam != nil {
		organization, err := teamParentOrganization(team)
		if err != nil {
			common.ApiError(c, err)
			return
		}
		if err := validateTeamMemberBudget(team, *request.MaxBudgetInTeam, organization); err != nil {
			common.ApiError(c, err)
			return
		}
		updates["max_budget_in_team"] = *request.MaxBudgetInTeam
		member.MaxBudgetInTeam = *request.MaxBudgetInTeam
	}
	if len(updates) > 0 {
		if err := model.DB.Model(&model.TeamMember{}).Where("id = ?", member.Id).Updates(updates).Error; err != nil {
			common.ApiError(c, err)
			return
		}
	}
	common.ApiSuccess(c, member)
}

func DeleteTeamMember(c *gin.Context) {
	team, ok := loadTeamForAdmin(c)
	if !ok {
		return
	}
	targetUserId, err := strconv.Atoi(c.Param("user_id"))
	if err != nil || targetUserId <= 0 {
		respondTenantError(c, http.StatusBadRequest, "Invalid parameters")
		return
	}
	if team.OwnerId > 0 && team.OwnerId == targetUserId {
		common.ApiError(c, common.NewMessage("Team owner cannot be removed, transfer ownership first"))
		return
	}
	if _, err := model.GetTeamMember(team.Id, targetUserId); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			respondTenantError(c, http.StatusNotFound, "Member not found")
			return
		}
		common.ApiError(c, err)
		return
	}
	removed, err := model.RemoveTeamMember(team.Id, targetUserId)
	if err != nil {
		if errors.Is(err, model.ErrTeamMemberOwnsProjects) {
			common.ApiError(c, common.NewMessage("User owns projects in this team, transfer ownership first"))
			return
		}
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{"removed_tokens": removed})
}

type transferOwnerRequest struct {
	UserId int `json:"user_id"`
}

// TransferTeamOwner 将团队拥有者转移给其他用户。仅当前拥有者、组织管理员或全局管理员可操作。
func TransferTeamOwner(c *gin.Context) {
	team, ok := loadTeamForAdmin(c)
	if !ok {
		return
	}
	userId := c.GetInt("id")
	if !model.IsAdmin(userId) && team.OwnerId != userId && !isOrganizationAdmin(team.OrganizationId, userId) {
		respondTenantError(c, http.StatusForbidden, "Permission denied")
		return
	}
	var request transferOwnerRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		common.ApiError(c, err)
		return
	}
	if request.UserId <= 0 {
		common.ApiError(c, common.NewMessage("User not found"))
		return
	}
	if request.UserId == team.OwnerId {
		common.ApiError(c, common.NewMessage("User is already the owner"))
		return
	}
	if err := ensureTenantUserExists(request.UserId); err != nil {
		common.ApiError(c, err)
		return
	}
	previousOwnerId := team.OwnerId
	now := common.GetTimestamp()
	err := model.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&model.Team{}).Where("id = ?", team.Id).Update("owner_id", request.UserId).Error; err != nil {
			return err
		}
		// 新拥有者补建或提升为团队管理员。
		var newMember model.TeamMember
		newErr := tx.Where("team_id = ? AND user_id = ?", team.Id, request.UserId).First(&newMember).Error
		if errors.Is(newErr, gorm.ErrRecordNotFound) {
			if err := tx.Create(&model.TeamMember{
				TeamId:          team.Id,
				UserId:          request.UserId,
				Role:            model.TeamRoleAdmin,
				MaxBudgetInTeam: -1,
				CreatedAt:       now,
			}).Error; err != nil {
				return err
			}
		} else if newErr != nil {
			return newErr
		} else if newMember.Role != model.TeamRoleAdmin {
			if err := tx.Model(&model.TeamMember{}).Where("id = ?", newMember.Id).Update("role", model.TeamRoleAdmin).Error; err != nil {
				return err
			}
		}
		// 原拥有者若仍非团队成员，补建为普通成员以避免完全失去访问权限。
		if previousOwnerId > 0 && previousOwnerId != request.UserId {
			var oldMember model.TeamMember
			oldErr := tx.Where("team_id = ? AND user_id = ?", team.Id, previousOwnerId).First(&oldMember).Error
			if errors.Is(oldErr, gorm.ErrRecordNotFound) {
				return tx.Create(&model.TeamMember{
					TeamId:          team.Id,
					UserId:          previousOwnerId,
					Role:            model.TeamRoleUser,
					MaxBudgetInTeam: -1,
					CreatedAt:       now,
				}).Error
			}
			return oldErr
		}
		return nil
	})
	if err != nil {
		common.ApiError(c, err)
		return
	}
	team.OwnerId = request.UserId
	responses, err := buildTeamResponses([]*model.Team{team}, userId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, responses[0])
}

func GetTeamTokens(c *gin.Context) {
	team, ok := loadTeamForAdmin(c)
	if !ok {
		return
	}
	projectId := 0
	if raw := c.Query("project_id"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 0 {
			respondTenantError(c, http.StatusBadRequest, "Invalid parameters")
			return
		}
		projectId = parsed
	}
	pageInfo := common.GetPageQuery(c)
	tokens, err := model.GetTeamTokens(team.Id, projectId, pageInfo.GetStartIdx(), pageInfo.GetPageSize())
	if err != nil {
		common.ApiError(c, err)
		return
	}
	total, err := model.CountTeamTokensByProject(team.Id, projectId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	pageInfo.SetTotal(int(total))
	pageInfo.SetItems(buildMaskedTokenResponses(tokens))
	common.ApiSuccess(c, pageInfo)
}
