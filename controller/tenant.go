package controller

import (
	"errors"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// teamAccessLevel orders the cascading roles a user holds over a team:
// direct team membership < team admin < organization admin < global admin.
type teamAccessLevel int

const (
	teamAccessNone teamAccessLevel = iota
	teamAccessMember
	teamAccessTeamAdmin
	teamAccessOrganizationAdmin
)

func isOrganizationAdmin(organizationId, userId int) bool {
	if model.IsAdmin(userId) {
		return true
	}
	member, err := model.GetOrganizationMember(organizationId, userId)
	return err == nil && member.Role == model.OrganizationRoleAdmin
}

func resolveTeamAccess(team *model.Team, userId int) teamAccessLevel {
	if team == nil || userId == 0 {
		return teamAccessNone
	}
	if model.IsAdmin(userId) {
		return teamAccessOrganizationAdmin
	}
	if team.OrganizationId > 0 && isOrganizationAdmin(team.OrganizationId, userId) {
		return teamAccessOrganizationAdmin
	}
	// 团队拥有者相当于团队管理员。
	if team.OwnerId == userId {
		return teamAccessTeamAdmin
	}
	member, err := model.GetTeamMember(team.Id, userId)
	if err != nil {
		return teamAccessNone
	}
	if member.Role == model.TeamRoleAdmin {
		return teamAccessTeamAdmin
	}
	return teamAccessMember
}

func respondTenantError(c *gin.Context, status int, message string) {
	common.ApiErrorStatus(c, status, common.NewMessage(message))
}

func parseTenantId(c *gin.Context) (int, bool) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		respondTenantError(c, http.StatusBadRequest, "Invalid parameters")
		return 0, false
	}
	return id, true
}

// tenantPolicyInput carries the optional tenant policy fields shared by
// organization, team and project requests. Pointers distinguish "absent" from
// explicit zero values, and empty objects clear the stored JSON columns.
type tenantPolicyInput struct {
	Status               *int                 `json:"status"`
	Models               *model.StringList    `json:"models"`
	MaxBudget            *int64               `json:"max_budget"`
	BudgetDuration       *string              `json:"budget_duration"`
	RpmLimit             *int                 `json:"rpm_limit"`
	TpmLimit             *int64               `json:"tpm_limit"`
	ModelRpmLimits       *model.ModelLimitMap `json:"model_rpm_limits"`
	ModelTpmLimits       *model.ModelLimitMap `json:"model_tpm_limits"`
	CustomParams         *model.JSONObject    `json:"custom_params"`
	ModelCustomParams    *model.JSONObject    `json:"model_custom_params"`
	OwnModelCustomParams *model.JSONObject    `json:"own_model_custom_params"`
	Remark               *string              `json:"remark"`
}

func (input tenantPolicyInput) applyToPolicy(policy *model.TenantPolicy, creating bool) error {
	if creating {
		policy.Status = model.TenantStatusEnabled
		policy.MaxBudget = -1
	}
	if input.Status != nil {
		if *input.Status != model.TenantStatusEnabled && *input.Status != model.TenantStatusBlocked {
			return common.NewMessage("Invalid status")
		}
		policy.Status = *input.Status
	}
	if input.Models != nil {
		policy.Models = *input.Models
	}
	if input.MaxBudget != nil {
		if *input.MaxBudget < -1 {
			return common.NewMessage("Budget must be -1 or greater")
		}
		policy.MaxBudget = *input.MaxBudget
	}
	if input.BudgetDuration != nil {
		normalized, err := model.NormalizeBudgetDuration(*input.BudgetDuration)
		if err != nil {
			return common.NewMessage("Invalid budget duration")
		}
		if normalized != policy.BudgetDuration {
			policy.BudgetResetAt = 0
		}
		policy.BudgetDuration = normalized
	}
	if input.RpmLimit != nil {
		if *input.RpmLimit < 0 {
			return common.NewMessage("Rate limits cannot be negative")
		}
		policy.RpmLimit = *input.RpmLimit
	}
	if input.TpmLimit != nil {
		if *input.TpmLimit < 0 {
			return common.NewMessage("Rate limits cannot be negative")
		}
		policy.TpmLimit = *input.TpmLimit
	}
	if input.ModelRpmLimits != nil {
		limits := *input.ModelRpmLimits
		if len(limits) == 0 {
			policy.ModelRpmLimits = nil
		} else {
			if err := model.ValidateModelLimitMap(limits); err != nil {
				return common.NewMessage("Model limits cannot be negative")
			}
			policy.ModelRpmLimits = limits
		}
	}
	if input.ModelTpmLimits != nil {
		limits := *input.ModelTpmLimits
		if len(limits) == 0 {
			policy.ModelTpmLimits = nil
		} else {
			if err := model.ValidateModelLimitMap(limits); err != nil {
				return common.NewMessage("Model limits cannot be negative")
			}
			policy.ModelTpmLimits = limits
		}
	}
	if input.CustomParams != nil {
		if len(*input.CustomParams) == 0 {
			policy.CustomParams = nil
		} else {
			policy.CustomParams = *input.CustomParams
		}
	}
	if input.ModelCustomParams != nil {
		params := *input.ModelCustomParams
		if len(params) == 0 {
			policy.ModelCustomParams = nil
		} else {
			if err := model.ValidateModelCustomParams(params); err != nil {
				return common.NewMessage("Model custom params must be JSON objects keyed by model name")
			}
			policy.ModelCustomParams = params
		}
	}
	if input.OwnModelCustomParams != nil {
		params := *input.OwnModelCustomParams
		if len(params) == 0 {
			policy.OwnModelCustomParams = nil
		} else {
			if err := model.ValidateModelCustomParams(params); err != nil {
				return common.NewMessage("Model custom params must be JSON objects keyed by model name")
			}
			policy.OwnModelCustomParams = params
		}
	}
	if input.Remark != nil {
		policy.Remark = *input.Remark
	}
	return nil
}

// policyChangesOutside reports whether the request tries to change a policy
// field that is not in the allowed set. Restricted editors (organization and
// team admins) may only change the fields their role grants.
func (input tenantPolicyInput) policyChangesOutside(policy *model.TenantPolicy, allowed map[string]bool) bool {
	if input.Status != nil && !allowed["status"] && *input.Status != policy.Status {
		return true
	}
	if input.Models != nil && !allowed["models"] && !slices.Equal([]string(*input.Models), []string(policy.Models)) {
		return true
	}
	if input.MaxBudget != nil && !allowed["max_budget"] && *input.MaxBudget != policy.MaxBudget {
		return true
	}
	if input.BudgetDuration != nil && !allowed["budget_duration"] &&
		strings.ToLower(strings.TrimSpace(*input.BudgetDuration)) != policy.BudgetDuration {
		return true
	}
	if input.RpmLimit != nil && !allowed["rpm_limit"] && *input.RpmLimit != policy.RpmLimit {
		return true
	}
	if input.TpmLimit != nil && !allowed["tpm_limit"] && *input.TpmLimit != policy.TpmLimit {
		return true
	}
	if input.ModelRpmLimits != nil && !allowed["model_rpm_limits"] && !maps.Equal(*input.ModelRpmLimits, policy.ModelRpmLimits) {
		return true
	}
	if input.ModelTpmLimits != nil && !allowed["model_tpm_limits"] && !maps.Equal(*input.ModelTpmLimits, policy.ModelTpmLimits) {
		return true
	}
	if input.CustomParams != nil && !allowed["custom_params"] && !jsonObjectEqual(*input.CustomParams, policy.CustomParams) {
		return true
	}
	if input.ModelCustomParams != nil && !allowed["model_custom_params"] && !jsonObjectEqual(*input.ModelCustomParams, policy.ModelCustomParams) {
		return true
	}
	if input.OwnModelCustomParams != nil && !allowed["own_model_custom_params"] && !jsonObjectEqual(*input.OwnModelCustomParams, policy.OwnModelCustomParams) {
		return true
	}
	if input.Remark != nil && !allowed["remark"] && *input.Remark != policy.Remark {
		return true
	}
	return false
}

func jsonObjectEqual(a, b model.JSONObject) bool {
	if len(a) == 0 && len(b) == 0 {
		return true
	}
	return reflect.DeepEqual(map[string]any(a), map[string]any(b))
}

func validatePolicyWithinParent(child, parent *model.TenantPolicy) error {
	if parent == nil {
		return nil
	}
	if len(parent.Models) > 0 && len(child.Models) > 0 {
		for _, name := range child.Models {
			if !slices.Contains(parent.Models, name) {
				return common.NewMessage("Models must be a subset of the parent model whitelist")
			}
		}
	}
	if parent.MaxBudget >= 0 && child.MaxBudget >= 0 && child.MaxBudget > parent.MaxBudget {
		return common.NewMessage("Budget cannot exceed the parent budget")
	}
	return nil
}

func normalizeTenantName(name string, displayName *string) (string, string, error) {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return "", "", common.NewMessage("Name is required")
	}
	if utf8.RuneCountInString(trimmed) > 64 {
		return "", "", common.NewMessage("Name is too long")
	}
	display := ""
	if displayName != nil {
		display = strings.TrimSpace(*displayName)
	}
	if utf8.RuneCountInString(display) > 128 {
		return "", "", common.NewMessage("Display name is too long")
	}
	return trimmed, display, nil
}

func ensureTenantUserExists(userId int) error {
	if userId <= 0 {
		return common.NewMessage("User not found")
	}
	var user model.User
	if err := model.DB.Select("id").First(&user, userId).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return common.NewMessage("User not found")
		}
		return err
	}
	return nil
}

// teamParentOrganization returns the organization that contains a team, or nil
// when the team is not attached to one.
func teamParentOrganization(team *model.Team) (*model.Organization, error) {
	if team == nil || team.OrganizationId <= 0 {
		return nil, nil
	}
	org, err := model.GetOrganizationById(team.OrganizationId)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return org, nil
}

func validateTeamMemberBudget(team *model.Team, budget int64, org *model.Organization) error {
	if budget < -1 {
		return common.NewMessage("Budget must be -1 or greater")
	}
	if budget < 0 {
		return nil
	}
	if team.MaxBudget >= 0 && budget > team.MaxBudget {
		return common.NewMessage("Team member budget cannot exceed the team budget")
	}
	if org != nil && org.MaxBudget >= 0 && budget > org.MaxBudget {
		return common.NewMessage("Budget cannot exceed the parent budget")
	}
	return nil
}

// validateOrganizationMemberBudget 校验组织成员预算上限不超过组织预算。
func validateOrganizationMemberBudget(org *model.Organization, budget int64) error {
	if budget < -1 {
		return common.NewMessage("Budget must be -1 or greater")
	}
	if budget < 0 {
		return nil
	}
	if org != nil && org.MaxBudget >= 0 && budget > org.MaxBudget {
		return common.NewMessage("Budget cannot exceed the parent budget")
	}
	return nil
}

// validateProjectMemberBudget 校验项目成员预算上限不超过项目、团队及组织预算。
func validateProjectMemberBudget(project *model.Project, team *model.Team, org *model.Organization, budget int64) error {
	if budget < -1 {
		return common.NewMessage("Budget must be -1 or greater")
	}
	if budget < 0 {
		return nil
	}
	if project != nil && project.MaxBudget >= 0 && budget > project.MaxBudget {
		return common.NewMessage("Project member budget cannot exceed the project budget")
	}
	if team != nil && team.MaxBudget >= 0 && budget > team.MaxBudget {
		return common.NewMessage("Team member budget cannot exceed the team budget")
	}
	if org != nil && org.MaxBudget >= 0 && budget > org.MaxBudget {
		return common.NewMessage("Budget cannot exceed the parent budget")
	}
	return nil
}

type tenantUserBrief struct {
	Id          int    `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	Email       string `json:"email"`
}

type organizationMemberResponse struct {
	*model.OrganizationMember
	User *tenantUserBrief `json:"user,omitempty"`
}

type teamMemberResponse struct {
	*model.TeamMember
	User *tenantUserBrief `json:"user,omitempty"`
}

// tenantUserCandidateLimit 限制添加成员时可搜索的候选用户数量。
const tenantUserCandidateLimit = 20

// respondTenantUserCandidates 返回添加成员时可供选择的启用用户简要信息。
// excludeUserIds 中的用户不会出现在候选中，用于排除该范围已有成员。
// 仅暴露成员选择所需的字段，避免向租户管理员泄露配额等敏感信息。
func respondTenantUserCandidates(c *gin.Context, excludeUserIds []int) {
	keyword := strings.TrimSpace(c.Query("keyword"))
	users, err := model.SearchTenantUserCandidates(keyword, excludeUserIds, tenantUserCandidateLimit)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	candidates := make([]tenantUserBrief, 0, len(users))
	for _, user := range users {
		candidates = append(candidates, tenantUserBrief{
			Id:          user.Id,
			Username:    user.Username,
			DisplayName: user.DisplayName,
			Email:       user.Email,
		})
	}
	common.ApiSuccess(c, candidates)
}

func loadTenantUserBriefs(userIds []int) (map[int]*tenantUserBrief, error) {
	briefs := make(map[int]*tenantUserBrief, len(userIds))
	if len(userIds) == 0 {
		return briefs, nil
	}
	var users []model.User
	if err := model.DB.Select("id", "username", "display_name", "email").Where("id IN ?", userIds).Find(&users).Error; err != nil {
		return nil, err
	}
	for _, user := range users {
		briefs[user.Id] = &tenantUserBrief{
			Id:          user.Id,
			Username:    user.Username,
			DisplayName: user.DisplayName,
			Email:       user.Email,
		}
	}
	return briefs, nil
}

type organizationRequest struct {
	Name        string  `json:"name"`
	DisplayName *string `json:"display_name"`
	tenantPolicyInput
}

type organizationMemberRequest struct {
	UserId    int    `json:"user_id"`
	Role      string `json:"role"`
	MaxBudget *int64 `json:"max_budget"`
}

func GetOrganizations(c *gin.Context) {
	userId := c.GetInt("id")
	ids, all, err := model.VisibleOrganizationIds(userId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	pageInfo := common.GetPageQuery(c)
	organizations, total, err := model.ListOrganizations(ids, all, c.Query("keyword"), pageInfo.GetStartIdx(), pageInfo.GetPageSize())
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if !all && len(organizations) > 0 {
		organizationIds := make([]int, 0, len(organizations))
		for _, organization := range organizations {
			organizationIds = append(organizationIds, organization.Id)
		}
		roles, err := model.GetOrganizationRolesForUser(userId, organizationIds)
		if err != nil {
			common.ApiError(c, err)
			return
		}
		for _, organization := range organizations {
			organization.MyRole = roles[organization.Id]
		}
	}
	pageInfo.SetTotal(int(total))
	pageInfo.SetItems(organizations)
	common.ApiSuccess(c, pageInfo)
}

func GetOrganization(c *gin.Context) {
	id, ok := parseTenantId(c)
	if !ok {
		return
	}
	org, err := model.GetOrganizationById(id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		respondTenantError(c, http.StatusNotFound, "Organization not found")
		return
	}
	if err != nil {
		common.ApiError(c, err)
		return
	}
	userId := c.GetInt("id")
	if !model.IsAdmin(userId) {
		member, err := model.GetOrganizationMember(org.Id, userId)
		if err != nil {
			respondTenantError(c, http.StatusNotFound, "Organization not found")
			return
		}
		org.MyRole = member.Role
	}
	common.ApiSuccess(c, org)
}

func CreateOrganization(c *gin.Context) {
	userId := c.GetInt("id")
	if !model.IsRoot(userId) {
		respondTenantError(c, http.StatusForbidden, "Permission denied")
		return
	}
	var request organizationRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		common.ApiError(c, err)
		return
	}
	name, displayName, err := normalizeTenantName(request.Name, request.DisplayName)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	taken, err := model.OrganizationNameTaken(name, 0)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if taken {
		common.ApiError(c, common.NewMessage("Organization identifier already exists"))
		return
	}
	org := model.Organization{
		Name:        name,
		DisplayName: displayName,
		CreatedBy:   userId,
	}
	if err := request.applyToPolicy(&org.TenantPolicy, true); err != nil {
		common.ApiError(c, err)
		return
	}
	now := common.GetTimestamp()
	org.CreatedAt, org.UpdatedAt = now, now
	// GORM replaces zero values that carry default tags, so remember the
	// requested values and write them back inside the same transaction.
	status, maxBudget, budgetResetAt := org.Status, org.MaxBudget, org.BudgetResetAt
	err = model.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&org).Error; err != nil {
			return err
		}
		org.Status, org.MaxBudget, org.BudgetResetAt = status, maxBudget, budgetResetAt
		if err := tx.Model(&model.Organization{}).Where("id = ?", org.Id).Updates(map[string]any{
			"status":          status,
			"max_budget":      maxBudget,
			"budget_reset_at": budgetResetAt,
		}).Error; err != nil {
			return err
		}
		return model.SyncOrganizationBudgetQuota(tx, &org, userId)
	})
	if err != nil {
		respondTenantQuotaError(c, err)
		return
	}
	common.ApiSuccess(c, org)
}

func UpdateOrganization(c *gin.Context) {
	id, ok := parseTenantId(c)
	if !ok {
		return
	}
	userId := c.GetInt("id")
	org, err := model.GetOrganizationById(id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		respondTenantError(c, http.StatusNotFound, "Organization not found")
		return
	}
	if err != nil {
		common.ApiError(c, err)
		return
	}
	// 组织设置（含名称、预算、限流、模型白名单与分配参数）仅 root 可修改；
	// 组织管理员只能维护本组织自有模型自定义参数，其他管理员与组织成员只能做成员管理。
	isRoot := model.IsRoot(userId)
	if !isRoot {
		if model.IsAdmin(userId) {
			respondTenantError(c, http.StatusForbidden, "Permission denied")
			return
		}
		member, err := model.GetOrganizationMember(org.Id, userId)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			respondTenantError(c, http.StatusNotFound, "Organization not found")
			return
		}
		if err != nil {
			common.ApiError(c, err)
			return
		}
		if member.Role != model.OrganizationRoleAdmin {
			respondTenantError(c, http.StatusForbidden, "Permission denied")
			return
		}
	}
	var request organizationRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		common.ApiError(c, err)
		return
	}
	if isRoot {
		if trimmed := strings.TrimSpace(request.Name); trimmed != "" {
			if utf8.RuneCountInString(trimmed) > 64 {
				common.ApiError(c, common.NewMessage("Name is too long"))
				return
			}
			taken, err := model.OrganizationNameTaken(trimmed, org.Id)
			if err != nil {
				common.ApiError(c, err)
				return
			}
			if taken {
				common.ApiError(c, common.NewMessage("Organization identifier already exists"))
				return
			}
			org.Name = trimmed
		}
		if request.DisplayName != nil {
			display := strings.TrimSpace(*request.DisplayName)
			if utf8.RuneCountInString(display) > 128 {
				common.ApiError(c, common.NewMessage("Display name is too long"))
				return
			}
			org.DisplayName = display
		}
		if err := request.applyToPolicy(&org.TenantPolicy, false); err != nil {
			common.ApiError(c, err)
			return
		}
	} else {
		if trimmed := strings.TrimSpace(request.Name); trimmed != "" && trimmed != org.Name {
			respondTenantError(c, http.StatusForbidden, "Permission denied")
			return
		}
		if request.DisplayName != nil && strings.TrimSpace(*request.DisplayName) != org.DisplayName {
			respondTenantError(c, http.StatusForbidden, "Permission denied")
			return
		}
		if request.policyChangesOutside(&org.TenantPolicy, map[string]bool{
			"own_model_custom_params": true,
		}) {
			respondTenantError(c, http.StatusForbidden, "Permission denied")
			return
		}
		restricted := tenantPolicyInput{OwnModelCustomParams: request.OwnModelCustomParams}
		if err := restricted.applyToPolicy(&org.TenantPolicy, false); err != nil {
			common.ApiError(c, err)
			return
		}
	}
	org.UpdatedAt = common.GetTimestamp()
	err = model.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&model.Organization{}).Where("id = ?", org.Id).
			Select("name", "display_name", "status", "models", "max_budget", "budget_duration", "budget_reset_at",
				"rpm_limit", "tpm_limit", "model_rpm_limits", "model_tpm_limits", "custom_params", "model_custom_params",
				"own_model_custom_params", "remark", "updated_at").
			Updates(org).Error; err != nil {
			return err
		}
		if !isRoot {
			return nil
		}
		return model.SyncOrganizationBudgetQuota(tx, org, userId)
	})
	if err != nil {
		respondTenantQuotaError(c, err)
		return
	}
	common.ApiSuccess(c, org)
}

func DeleteOrganization(c *gin.Context) {
	if !model.IsRoot(c.GetInt("id")) {
		respondTenantError(c, http.StatusForbidden, "Permission denied")
		return
	}
	id, ok := parseTenantId(c)
	if !ok {
		return
	}
	if err := model.DeleteOrganization(id); err != nil {
		switch {
		case errors.Is(err, gorm.ErrRecordNotFound):
			respondTenantError(c, http.StatusNotFound, "Organization not found")
		case errors.Is(err, model.ErrOrganizationHasTeams):
			common.ApiError(c, common.NewMessage("Organization has teams and cannot be deleted"))
		case errors.Is(err, model.ErrOrganizationHasBoundTokens):
			common.ApiError(c, common.NewMessage("Organization has API keys and cannot be deleted"))
		default:
			common.ApiError(c, err)
		}
		return
	}
	common.ApiSuccess(c, nil)
}

// loadOrganizationForAdmin 加载 :id 对应的组织，并要求当前用户为全局管理员或该组织的组织管理员。
// 非组织成员返回 404，普通组织成员返回 403。
func loadOrganizationForAdmin(c *gin.Context) (*model.Organization, bool) {
	id, ok := parseTenantId(c)
	if !ok {
		return nil, false
	}
	org, err := model.GetOrganizationById(id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		respondTenantError(c, http.StatusNotFound, "Organization not found")
		return nil, false
	}
	if err != nil {
		common.ApiError(c, err)
		return nil, false
	}
	userId := c.GetInt("id")
	if model.IsAdmin(userId) {
		return org, true
	}
	member, err := model.GetOrganizationMember(org.Id, userId)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		respondTenantError(c, http.StatusNotFound, "Organization not found")
		return nil, false
	}
	if err != nil {
		common.ApiError(c, err)
		return nil, false
	}
	if member.Role != model.OrganizationRoleAdmin {
		respondTenantError(c, http.StatusForbidden, "Permission denied")
		return nil, false
	}
	return org, true
}

// GetOrganizationUserCandidates 供全局管理员或组织管理员在添加组织成员时搜索候选用户。
// 传入 exclude_members=true 时排除已归属任意组织的用户，因为一个用户只能归属一个组织。
func GetOrganizationUserCandidates(c *gin.Context) {
	_, ok := loadOrganizationForAdmin(c)
	if !ok {
		return
	}
	var excludeUserIds []int
	if c.Query("exclude_members") == "true" {
		ids, err := model.ListAllOrganizationMemberUserIds()
		if err != nil {
			common.ApiError(c, err)
			return
		}
		excludeUserIds = ids
	}
	respondTenantUserCandidates(c, excludeUserIds)
}

func GetOrganizationMembers(c *gin.Context) {
	org, ok := loadOrganizationForAdmin(c)
	if !ok {
		return
	}
	members, err := model.ListOrganizationMembers(org.Id)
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
	responses := make([]organizationMemberResponse, 0, len(members))
	for _, member := range members {
		responses = append(responses, organizationMemberResponse{
			OrganizationMember: member,
			User:               briefs[member.UserId],
		})
	}
	common.ApiSuccess(c, responses)
}

func GetOrganizationTokens(c *gin.Context) {
	org, ok := loadOrganizationForAdmin(c)
	if !ok {
		return
	}
	pageInfo := common.GetPageQuery(c)
	tokens, err := model.GetOrganizationTokens(org.Id, pageInfo.GetStartIdx(), pageInfo.GetPageSize())
	if err != nil {
		common.ApiError(c, err)
		return
	}
	total, err := model.CountOrganizationTokens(org.Id)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	pageInfo.SetTotal(int(total))
	pageInfo.SetItems(buildMaskedTokenResponses(tokens))
	common.ApiSuccess(c, pageInfo)
}

func AddOrganizationMember(c *gin.Context) {
	org, ok := loadOrganizationForAdmin(c)
	if !ok {
		return
	}
	var request organizationMemberRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		common.ApiError(c, err)
		return
	}
	role := strings.TrimSpace(request.Role)
	if role == "" {
		role = model.OrganizationRoleMember
	}
	if role != model.OrganizationRoleMember && role != model.OrganizationRoleAdmin {
		common.ApiError(c, common.NewMessage("Invalid role"))
		return
	}
	if err := ensureTenantUserExists(request.UserId); err != nil {
		common.ApiError(c, err)
		return
	}
	budget := int64(-1)
	if request.MaxBudget != nil {
		budget = *request.MaxBudget
	}
	if err := validateOrganizationMemberBudget(org, budget); err != nil {
		common.ApiError(c, err)
		return
	}
	member := model.OrganizationMember{
		OrganizationId: org.Id,
		UserId:         request.UserId,
		Role:           role,
		CreatedAt:      common.GetTimestamp(),
	}
	if err := model.CreateOrganizationMember(&member, budget); err != nil {
		switch {
		case errors.Is(err, model.ErrOrganizationMemberAlreadyExists):
			common.ApiError(c, common.NewMessage("User is already a member"))
		case errors.Is(err, model.ErrUserBelongsToAnotherOrganization):
			common.ApiError(c, common.NewMessage("User already belongs to another organization"))
		case errors.Is(err, gorm.ErrRecordNotFound):
			respondTenantError(c, http.StatusNotFound, "Organization not found")
		default:
			common.ApiError(c, err)
		}
		return
	}
	common.ApiSuccess(c, member)
}

func UpdateOrganizationMember(c *gin.Context) {
	org, ok := loadOrganizationForAdmin(c)
	if !ok {
		return
	}
	targetUserId, err := strconv.Atoi(c.Param("user_id"))
	if err != nil || targetUserId <= 0 {
		respondTenantError(c, http.StatusBadRequest, "Invalid parameters")
		return
	}
	member, err := model.GetOrganizationMember(org.Id, targetUserId)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		respondTenantError(c, http.StatusNotFound, "Member not found")
		return
	}
	if err != nil {
		common.ApiError(c, err)
		return
	}
	var request organizationMemberRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		common.ApiError(c, err)
		return
	}
	updates := map[string]any{}
	if role := strings.TrimSpace(request.Role); role != "" {
		if role != model.OrganizationRoleMember && role != model.OrganizationRoleAdmin {
			common.ApiError(c, common.NewMessage("Invalid role"))
			return
		}
		updates["role"] = role
		member.Role = role
	}
	if request.MaxBudget != nil {
		if err := validateOrganizationMemberBudget(org, *request.MaxBudget); err != nil {
			common.ApiError(c, err)
			return
		}
		updates["max_budget"] = *request.MaxBudget
		member.MaxBudget = *request.MaxBudget
	}
	if len(updates) == 0 {
		common.ApiError(c, common.NewMessage("Invalid role"))
		return
	}
	if err := model.DB.Model(&model.OrganizationMember{}).Where("id = ?", member.Id).Updates(updates).Error; err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, member)
}

func DeleteOrganizationMember(c *gin.Context) {
	org, ok := loadOrganizationForAdmin(c)
	if !ok {
		return
	}
	targetUserId, err := strconv.Atoi(c.Param("user_id"))
	if err != nil || targetUserId <= 0 {
		respondTenantError(c, http.StatusBadRequest, "Invalid parameters")
		return
	}
	removedTokens, err := model.RemoveOrganizationMember(org.Id, targetUserId)
	if err != nil {
		switch {
		case errors.Is(err, gorm.ErrRecordNotFound):
			respondTenantError(c, http.StatusNotFound, "Member not found")
		case errors.Is(err, model.ErrOrganizationMemberOwnsTeams):
			common.ApiError(c, common.NewMessage("User owns teams in this organization, transfer ownership first"))
		case errors.Is(err, model.ErrOrganizationMemberOwnsProjects):
			common.ApiError(c, common.NewMessage("User owns projects in this organization, transfer ownership first"))
		default:
			common.ApiError(c, err)
		}
		return
	}
	common.ApiSuccess(c, gin.H{"removed_tokens": removedTokens})
}
