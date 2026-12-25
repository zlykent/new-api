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

type projectRequest struct {
	Name        string  `json:"name"`
	DisplayName *string `json:"display_name"`
	TeamId      int     `json:"team_id"`
	tenantPolicyInput
}

// projectAccessLevel resolves the cascading access a user holds over a project.
// 项目拥有者与项目管理员相当于团队管理员，项目成员至少为团队普通成员。
func projectAccessLevel(project *model.Project, userId int) teamAccessLevel {
	if project == nil || userId == 0 {
		return teamAccessNone
	}
	team, err := model.GetTeamById(project.TeamId)
	if err != nil {
		return teamAccessNone
	}
	access := resolveTeamAccess(team, userId)
	if model.IsAdmin(userId) {
		return access
	}
	if project.OwnerId == userId {
		if access < teamAccessTeamAdmin {
			return teamAccessTeamAdmin
		}
		return access
	}
	if member, memberErr := model.GetProjectMember(project.Id, userId); memberErr == nil && member != nil {
		if member.Role == model.ProjectRoleAdmin {
			if access < teamAccessTeamAdmin {
				return teamAccessTeamAdmin
			}
			return access
		}
		if access < teamAccessMember {
			return teamAccessMember
		}
	}
	return access
}

type projectResponse struct {
	*model.Project
	Owner *tenantUserBrief `json:"owner,omitempty"`
}

// projectRoleForUser 返回用户在项目中的可管理角色，与 projectAccessLevel 的权限层级一致。
func projectRoleForUser(project *model.Project, userId int, team *model.Team, organizationRoles map[int]string, teamMembers map[int]*model.TeamMember, projectMembers map[int]*model.ProjectMember) string {
	if project == nil || team == nil {
		return ""
	}
	if project.OwnerId != 0 && project.OwnerId == userId {
		return model.TenantRoleProjectOwner
	}
	if team.OrganizationId > 0 && organizationRoles[team.OrganizationId] == model.OrganizationRoleAdmin {
		return model.TenantRoleOrganizationAdmin
	}
	if team.OwnerId != 0 && team.OwnerId == userId {
		return model.TenantRoleTeamOwner
	}
	if member := projectMembers[project.Id]; member != nil && member.Role == model.ProjectRoleAdmin {
		return model.TenantRoleProjectAdmin
	}
	if member := teamMembers[team.Id]; member != nil {
		if member.Role == model.TeamRoleAdmin {
			return model.TenantRoleTeamAdmin
		}
		return model.ProjectRoleMember
	}
	if projectMembers[project.Id] != nil {
		return model.ProjectRoleMember
	}
	return ""
}

// applyProjectRoles 为项目列表填充当前用户在各项目中的角色，用于前端判断可执行的管理操作。
func applyProjectRoles(projects []*model.Project, userId int) error {
	if userId <= 0 || len(projects) == 0 {
		return nil
	}
	if model.IsAdmin(userId) {
		for _, project := range projects {
			project.MyRole = model.TenantRoleOrganizationAdmin
		}
		return nil
	}
	projectIds := make([]int, 0, len(projects))
	seenProjects := make(map[int]bool, len(projects))
	teamIds := make([]int, 0, len(projects))
	seenTeams := make(map[int]bool, len(projects))
	for _, project := range projects {
		if !seenProjects[project.Id] {
			seenProjects[project.Id] = true
			projectIds = append(projectIds, project.Id)
		}
		if project.TeamId > 0 && !seenTeams[project.TeamId] {
			seenTeams[project.TeamId] = true
			teamIds = append(teamIds, project.TeamId)
		}
	}
	teams := make(map[int]*model.Team, len(teamIds))
	organizationIds := make([]int, 0)
	seenOrganizations := make(map[int]bool, len(teamIds))
	var loadedTeams []model.Team
	if err := model.DB.Where("id IN ?", teamIds).Find(&loadedTeams).Error; err != nil {
		return err
	}
	for i := range loadedTeams {
		team := &loadedTeams[i]
		teams[team.Id] = team
		if team.OrganizationId > 0 && !seenOrganizations[team.OrganizationId] {
			seenOrganizations[team.OrganizationId] = true
			organizationIds = append(organizationIds, team.OrganizationId)
		}
	}
	organizationRoles, err := model.GetOrganizationRolesForUser(userId, organizationIds)
	if err != nil {
		return err
	}
	teamMembers := make(map[int]*model.TeamMember, len(teamIds))
	var members []model.TeamMember
	if err := model.DB.Where("user_id = ? AND team_id IN ?", userId, teamIds).Find(&members).Error; err != nil {
		return err
	}
	for i := range members {
		teamMembers[members[i].TeamId] = &members[i]
	}
	projectMembers := make(map[int]*model.ProjectMember, len(projectIds))
	var projectMemberList []model.ProjectMember
	if err := model.DB.Where("user_id = ? AND project_id IN ?", userId, projectIds).Find(&projectMemberList).Error; err != nil {
		return err
	}
	for i := range projectMemberList {
		projectMembers[projectMemberList[i].ProjectId] = &projectMemberList[i]
	}
	for _, project := range projects {
		project.MyRole = projectRoleForUser(project, userId, teams[project.TeamId], organizationRoles, teamMembers, projectMembers)
	}
	return nil
}

func buildProjectResponses(projects []*model.Project, userId int) ([]projectResponse, error) {
	responses := make([]projectResponse, 0, len(projects))
	if len(projects) == 0 {
		return responses, nil
	}
	if err := applyProjectRoles(projects, userId); err != nil {
		return nil, err
	}
	ownerIds := make([]int, 0, len(projects))
	seen := make(map[int]bool, len(projects))
	for _, project := range projects {
		if project.OwnerId > 0 && !seen[project.OwnerId] {
			seen[project.OwnerId] = true
			ownerIds = append(ownerIds, project.OwnerId)
		}
	}
	owners, err := loadTenantUserBriefs(ownerIds)
	if err != nil {
		return nil, err
	}
	for _, project := range projects {
		responses = append(responses, projectResponse{
			Project: project,
			Owner:   owners[project.OwnerId],
		})
	}
	return responses, nil
}

func GetProjects(c *gin.Context) {
	ids, all, err := model.VisibleTeamIds(c.GetInt("id"))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	teamId := 0
	if raw := c.Query("team_id"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 0 {
			respondTenantError(c, http.StatusBadRequest, "Invalid parameters")
			return
		}
		teamId = parsed
	}
	pageInfo := common.GetPageQuery(c)
	projects, total, err := model.ListProjects(ids, all, teamId, c.Query("keyword"), pageInfo.GetStartIdx(), pageInfo.GetPageSize())
	if err != nil {
		common.ApiError(c, err)
		return
	}
	responses, err := buildProjectResponses(projects, c.GetInt("id"))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	pageInfo.SetTotal(int(total))
	pageInfo.SetItems(responses)
	common.ApiSuccess(c, pageInfo)
}

func GetProject(c *gin.Context) {
	id, ok := parseTenantId(c)
	if !ok {
		return
	}
	project, err := model.GetProjectById(id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		respondTenantError(c, http.StatusNotFound, "Project not found")
		return
	}
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if projectAccessLevel(project, c.GetInt("id")) == teamAccessNone {
		respondTenantError(c, http.StatusNotFound, "Project not found")
		return
	}
	responses, err := buildProjectResponses([]*model.Project{project}, c.GetInt("id"))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, responses[0])
}

func validateProjectPolicyHierarchy(project *model.Project, team *model.Team) error {
	if err := validatePolicyWithinParent(&project.TenantPolicy, &team.TenantPolicy); err != nil {
		return err
	}
	organization, err := teamParentOrganization(team)
	if err != nil {
		return err
	}
	if organization != nil {
		return validatePolicyWithinParent(&project.TenantPolicy, &organization.TenantPolicy)
	}
	return nil
}

func CreateProject(c *gin.Context) {
	userId := c.GetInt("id")
	var request projectRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		common.ApiError(c, err)
		return
	}
	if request.TeamId <= 0 {
		common.ApiError(c, common.NewMessage("Team is required"))
		return
	}
	team, err := model.GetTeamById(request.TeamId)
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
	if access < teamAccessTeamAdmin {
		respondTenantError(c, http.StatusForbidden, "Permission denied")
		return
	}
	name, displayName, err := normalizeTenantName(request.Name, request.DisplayName)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	project := model.Project{
		TeamId:      team.Id,
		Name:        name,
		DisplayName: displayName,
		OwnerId:     userId,
		CreatedBy:   userId,
	}
	if err := request.applyToPolicy(&project.TenantPolicy, true); err != nil {
		common.ApiError(c, err)
		return
	}
	if err := validateProjectPolicyHierarchy(&project, team); err != nil {
		common.ApiError(c, err)
		return
	}
	now := common.GetTimestamp()
	project.CreatedAt, project.UpdatedAt = now, now
	// GORM replaces zero values that carry default tags, so remember the
	// requested values and write them back inside the same transaction.
	status, maxBudget, budgetResetAt := project.Status, project.MaxBudget, project.BudgetResetAt
	err = model.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&project).Error; err != nil {
			return err
		}
		project.Status, project.MaxBudget, project.BudgetResetAt = status, maxBudget, budgetResetAt
		if err := tx.Model(&model.Project{}).Where("id = ?", project.Id).Updates(map[string]any{
			"status":          status,
			"max_budget":      maxBudget,
			"budget_reset_at": budgetResetAt,
		}).Error; err != nil {
			return err
		}
		// 创建者即项目拥有者，同时以项目管理员身份出现在项目成员列表中。
		return tx.Create(&model.ProjectMember{
			ProjectId: project.Id,
			UserId:    userId,
			Role:      model.ProjectRoleAdmin,
			MaxBudget: -1,
			CreatedAt: now,
		}).Error
	})
	if err != nil {
		common.ApiError(c, err)
		return
	}
	responses, err := buildProjectResponses([]*model.Project{&project}, userId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, responses[0])
}

func UpdateProject(c *gin.Context) {
	id, ok := parseTenantId(c)
	if !ok {
		return
	}
	project, err := model.GetProjectById(id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		respondTenantError(c, http.StatusNotFound, "Project not found")
		return
	}
	if err != nil {
		common.ApiError(c, err)
		return
	}
	access := projectAccessLevel(project, c.GetInt("id"))
	if access == teamAccessNone {
		respondTenantError(c, http.StatusNotFound, "Project not found")
		return
	}
	if access < teamAccessTeamAdmin {
		respondTenantError(c, http.StatusForbidden, "Permission denied")
		return
	}
	var request projectRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		common.ApiError(c, err)
		return
	}
	if request.TeamId != 0 && request.TeamId != project.TeamId {
		common.ApiError(c, common.NewMessage("Project team cannot be changed"))
		return
	}
	team, err := model.GetTeamById(project.TeamId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if trimmed := strings.TrimSpace(request.Name); trimmed != "" {
		if utf8.RuneCountInString(trimmed) > 64 {
			common.ApiError(c, common.NewMessage("Name is too long"))
			return
		}
		project.Name = trimmed
	}
	if request.DisplayName != nil {
		display := strings.TrimSpace(*request.DisplayName)
		if utf8.RuneCountInString(display) > 128 {
			common.ApiError(c, common.NewMessage("Display name is too long"))
			return
		}
		project.DisplayName = display
	}
	if err := request.applyToPolicy(&project.TenantPolicy, false); err != nil {
		common.ApiError(c, err)
		return
	}
	if err := validateProjectPolicyHierarchy(project, team); err != nil {
		common.ApiError(c, err)
		return
	}
	project.UpdatedAt = common.GetTimestamp()
	if err := model.DB.Model(&model.Project{}).Where("id = ?", project.Id).
		Select("name", "display_name", "model_rpm_limits", "model_tpm_limits", "status", "models", "max_budget",
			"budget_duration", "budget_reset_at", "rpm_limit", "tpm_limit", "custom_params", "model_custom_params",
			"own_model_custom_params", "remark", "updated_at").
		Updates(project).Error; err != nil {
		common.ApiError(c, err)
		return
	}
	responses, err := buildProjectResponses([]*model.Project{project}, c.GetInt("id"))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, responses[0])
}

func DeleteProject(c *gin.Context) {
	id, ok := parseTenantId(c)
	if !ok {
		return
	}
	project, err := model.GetProjectById(id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		respondTenantError(c, http.StatusNotFound, "Project not found")
		return
	}
	if err != nil {
		common.ApiError(c, err)
		return
	}
	access := projectAccessLevel(project, c.GetInt("id"))
	if access == teamAccessNone {
		respondTenantError(c, http.StatusNotFound, "Project not found")
		return
	}
	if access < teamAccessTeamAdmin {
		respondTenantError(c, http.StatusForbidden, "Permission denied")
		return
	}
	tokenCount, err := model.CountProjectTokens(project.Id)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if tokenCount > 0 {
		common.ApiError(c, common.NewMessage("Project has API keys and cannot be deleted"))
		return
	}
	if err := model.DB.Transaction(func(tx *gorm.DB) error {
		var members []model.ProjectMember
		if err := tx.Where("project_id = ?", project.Id).Find(&members).Error; err != nil {
			return err
		}
		for i := range members {
			if _, err := model.ReclaimAllTenantQuotaForAccountTx(tx, model.TenantQuotaTargetProjectMember, members[i].Id); err != nil {
				return err
			}
		}
		if _, err := model.ReclaimAllTenantQuotaForAccountTx(tx, model.TenantQuotaTargetProject, project.Id); err != nil {
			return err
		}
		if err := tx.Where("project_id = ?", project.Id).Delete(&model.ProjectMember{}).Error; err != nil {
			return err
		}
		return tx.Delete(project).Error
	}); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, nil)
}

// loadProjectForAdmin 加载 :id 对应的项目，并要求项目管理员及以上权限。
// 无任何项目访问权限返回 404，普通成员返回 403。
func loadProjectForAdmin(c *gin.Context) (*model.Project, bool) {
	id, ok := parseTenantId(c)
	if !ok {
		return nil, false
	}
	project, err := model.GetProjectById(id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		respondTenantError(c, http.StatusNotFound, "Project not found")
		return nil, false
	}
	if err != nil {
		common.ApiError(c, err)
		return nil, false
	}
	access := projectAccessLevel(project, c.GetInt("id"))
	if access == teamAccessNone {
		respondTenantError(c, http.StatusNotFound, "Project not found")
		return nil, false
	}
	if access < teamAccessTeamAdmin {
		respondTenantError(c, http.StatusForbidden, "Permission denied")
		return nil, false
	}
	return project, true
}

type projectMemberRequest struct {
	UserId    int    `json:"user_id"`
	Role      string `json:"role"`
	MaxBudget *int64 `json:"max_budget"`
}

type projectMemberResponse struct {
	*model.ProjectMember
	User *tenantUserBrief `json:"user,omitempty"`
}

// projectMemberTeamAndOrg 返回项目所属团队及上级组织，用于校验成员预算上限。
func projectMemberTeamAndOrg(project *model.Project) (*model.Team, *model.Organization, error) {
	team, err := model.GetTeamById(project.TeamId)
	if err != nil {
		return nil, nil, err
	}
	org, err := teamParentOrganization(team)
	if err != nil {
		return nil, nil, err
	}
	return team, org, nil
}

// isTeamMemberOrOwner 判断用户是否属于团队成员或拥有者。
func isTeamMemberOrOwner(team *model.Team, userId int) bool {
	if team == nil || userId <= 0 {
		return false
	}
	if team.OwnerId == userId {
		return true
	}
	_, err := model.GetTeamMember(team.Id, userId)
	return err == nil
}

// GetProjectUserCandidates 供项目管理员及以上角色在添加项目成员时搜索候选用户。
// 传入 exclude_members=true 时排除项目中已有的成员。
func GetProjectUserCandidates(c *gin.Context) {
	project, ok := loadProjectForAdmin(c)
	if !ok {
		return
	}
	var excludeUserIds []int
	if c.Query("exclude_members") == "true" {
		ids, err := model.ListProjectMemberUserIds(project.Id)
		if err != nil {
			common.ApiError(c, err)
			return
		}
		excludeUserIds = ids
	}
	respondTenantUserCandidates(c, excludeUserIds)
}

func GetProjectMembers(c *gin.Context) {
	id, ok := parseTenantId(c)
	if !ok {
		return
	}
	project, err := model.GetProjectById(id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		respondTenantError(c, http.StatusNotFound, "Project not found")
		return
	}
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if projectAccessLevel(project, c.GetInt("id")) == teamAccessNone {
		respondTenantError(c, http.StatusNotFound, "Project not found")
		return
	}
	members, err := model.ListProjectMembers(project.Id)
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
	responses := make([]projectMemberResponse, 0, len(members))
	for _, member := range members {
		responses = append(responses, projectMemberResponse{
			ProjectMember: member,
			User:          briefs[member.UserId],
		})
	}
	common.ApiSuccess(c, responses)
}

func AddProjectMember(c *gin.Context) {
	project, ok := loadProjectForAdmin(c)
	if !ok {
		return
	}
	var request projectMemberRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		common.ApiError(c, err)
		return
	}
	if request.UserId <= 0 {
		common.ApiError(c, common.NewMessage("User not found"))
		return
	}
	role := strings.TrimSpace(request.Role)
	if role == "" {
		role = model.ProjectRoleMember
	}
	if role != model.ProjectRoleMember && role != model.ProjectRoleAdmin {
		common.ApiError(c, common.NewMessage("Invalid role"))
		return
	}
	team, org, err := projectMemberTeamAndOrg(project)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	budget := int64(-1)
	if request.MaxBudget != nil {
		budget = *request.MaxBudget
	}
	if err := validateProjectMemberBudget(project, team, org, budget); err != nil {
		common.ApiError(c, err)
		return
	}
	if err := ensureTenantUserExists(request.UserId); err != nil {
		common.ApiError(c, err)
		return
	}
	if !isTeamMemberOrOwner(team, request.UserId) {
		common.ApiError(c, common.NewMessage("User must be a team member"))
		return
	}
	if _, err := model.GetProjectMember(project.Id, request.UserId); err == nil {
		common.ApiError(c, common.NewMessage("User is already a member"))
		return
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		common.ApiError(c, err)
		return
	}
	member := model.ProjectMember{
		ProjectId: project.Id,
		UserId:    request.UserId,
		Role:      role,
		MaxBudget: budget,
		CreatedAt: common.GetTimestamp(),
	}
	if err := model.DB.Create(&member).Error; err != nil {
		common.ApiError(c, err)
		return
	}
	// GORM 在 Create 时会用列默认值覆盖零值预算，需要显式回写。
	if err := model.DB.Model(&model.ProjectMember{}).Where("id = ?", member.Id).Update("max_budget", budget).Error; err != nil {
		common.ApiError(c, err)
		return
	}
	member.MaxBudget = budget
	common.ApiSuccess(c, member)
}

func UpdateProjectMember(c *gin.Context) {
	project, ok := loadProjectForAdmin(c)
	if !ok {
		return
	}
	targetUserId, err := strconv.Atoi(c.Param("user_id"))
	if err != nil || targetUserId <= 0 {
		respondTenantError(c, http.StatusBadRequest, "Invalid parameters")
		return
	}
	member, err := model.GetProjectMember(project.Id, targetUserId)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		respondTenantError(c, http.StatusNotFound, "Member not found")
		return
	}
	if err != nil {
		common.ApiError(c, err)
		return
	}
	var request projectMemberRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		common.ApiError(c, err)
		return
	}
	updates := map[string]any{}
	if role := strings.TrimSpace(request.Role); role != "" {
		if role != model.ProjectRoleMember && role != model.ProjectRoleAdmin {
			common.ApiError(c, common.NewMessage("Invalid role"))
			return
		}
		if project.OwnerId > 0 && project.OwnerId == targetUserId && role != model.ProjectRoleAdmin {
			common.ApiError(c, common.NewMessage("Project owner must remain a project admin"))
			return
		}
		updates["role"] = role
		member.Role = role
	}
	if request.MaxBudget != nil {
		team, org, err := projectMemberTeamAndOrg(project)
		if err != nil {
			common.ApiError(c, err)
			return
		}
		if err := validateProjectMemberBudget(project, team, org, *request.MaxBudget); err != nil {
			common.ApiError(c, err)
			return
		}
		updates["max_budget"] = *request.MaxBudget
		member.MaxBudget = *request.MaxBudget
	}
	if len(updates) > 0 {
		if err := model.DB.Model(&model.ProjectMember{}).Where("id = ?", member.Id).Updates(updates).Error; err != nil {
			common.ApiError(c, err)
			return
		}
	}
	common.ApiSuccess(c, member)
}

func DeleteProjectMember(c *gin.Context) {
	project, ok := loadProjectForAdmin(c)
	if !ok {
		return
	}
	targetUserId, err := strconv.Atoi(c.Param("user_id"))
	if err != nil || targetUserId <= 0 {
		respondTenantError(c, http.StatusBadRequest, "Invalid parameters")
		return
	}
	member, err := model.GetProjectMember(project.Id, targetUserId)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			respondTenantError(c, http.StatusNotFound, "Member not found")
			return
		}
		common.ApiError(c, err)
		return
	}
	if project.OwnerId > 0 && project.OwnerId == targetUserId {
		common.ApiError(c, common.NewMessage("Project owner cannot be removed, transfer ownership first"))
		return
	}
	if err := model.DB.Transaction(func(tx *gorm.DB) error {
		if _, err := model.ReclaimAllTenantQuotaForAccountTx(tx, model.TenantQuotaTargetProjectMember, member.Id); err != nil {
			return err
		}
		return tx.Where("id = ?", member.Id).Delete(&model.ProjectMember{}).Error
	}); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, nil)
}

// TransferProjectOwner 将项目拥有者转移给同一团队的其他成员。
// 仅当前项目拥有者、所属团队拥有者、组织管理员或全局管理员可操作。
func TransferProjectOwner(c *gin.Context) {
	project, ok := loadProjectForAdmin(c)
	if !ok {
		return
	}
	userId := c.GetInt("id")
	team, err := model.GetTeamById(project.TeamId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if !model.IsAdmin(userId) && project.OwnerId != userId && team.OwnerId != userId && !isOrganizationAdmin(team.OrganizationId, userId) {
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
	if request.UserId == project.OwnerId {
		common.ApiError(c, common.NewMessage("User is already the owner"))
		return
	}
	if err := ensureTenantUserExists(request.UserId); err != nil {
		common.ApiError(c, err)
		return
	}
	if !isTeamMemberOrOwner(team, request.UserId) {
		common.ApiError(c, common.NewMessage("User must be a team member"))
		return
	}
	previousOwnerId := project.OwnerId
	now := common.GetTimestamp()
	err = model.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&model.Project{}).Where("id = ?", project.Id).Update("owner_id", request.UserId).Error; err != nil {
			return err
		}
		// 新拥有者补建或提升为项目管理员。
		var newMember model.ProjectMember
		newErr := tx.Where("project_id = ? AND user_id = ?", project.Id, request.UserId).First(&newMember).Error
		if errors.Is(newErr, gorm.ErrRecordNotFound) {
			if err := tx.Create(&model.ProjectMember{
				ProjectId: project.Id,
				UserId:    request.UserId,
				Role:      model.ProjectRoleAdmin,
				MaxBudget: -1,
				CreatedAt: now,
			}).Error; err != nil {
				return err
			}
		} else if newErr != nil {
			return newErr
		} else if newMember.Role != model.ProjectRoleAdmin {
			if err := tx.Model(&model.ProjectMember{}).Where("id = ?", newMember.Id).Update("role", model.ProjectRoleAdmin).Error; err != nil {
				return err
			}
		}
		// 原拥有者若仍非项目成员，补建为普通成员以避免完全失去访问权限。
		if previousOwnerId > 0 && previousOwnerId != request.UserId {
			var oldMember model.ProjectMember
			oldErr := tx.Where("project_id = ? AND user_id = ?", project.Id, previousOwnerId).First(&oldMember).Error
			if errors.Is(oldErr, gorm.ErrRecordNotFound) {
				return tx.Create(&model.ProjectMember{
					ProjectId: project.Id,
					UserId:    previousOwnerId,
					Role:      model.ProjectRoleMember,
					MaxBudget: -1,
					CreatedAt: now,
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
	project.OwnerId = request.UserId
	responses, err := buildProjectResponses([]*model.Project{project}, userId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, responses[0])
}
