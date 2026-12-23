package service

import (
	"net/http"
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
)

// TenantAccessError describes a tenant access denial that TokenAuth translates
// into the AI-client error shape.
type TenantAccessError struct {
	StatusCode int
	MessageKey string
	Params     map[string]any
}

func (e *TenantAccessError) Error() string {
	return e.MessageKey
}

// LoadTenantContextForRequest loads the organization, team and project attached
// to a token, resets due budgets and checks blocking and budget rules.
// It returns (nil, nil) when the token has no tenant attachment.
func LoadTenantContextForRequest(token *model.Token) (*model.TenantContext, *TenantAccessError) {
	if token != nil && token.UserId == 0 && token.TeamId <= 0 && token.OrganizationId <= 0 {
		return nil, &TenantAccessError{StatusCode: http.StatusUnauthorized, MessageKey: i18n.MsgAuthServiceAccountInvalid}
	}
	if token == nil || (token.TeamId <= 0 && token.ProjectId <= 0 && token.OrganizationId <= 0) {
		return nil, nil
	}
	if token.ProjectId > 0 && token.TeamId <= 0 {
		return nil, &TenantAccessError{StatusCode: http.StatusUnauthorized, MessageKey: i18n.MsgAuthServiceAccountInvalid}
	}
	tenant := model.BuildTenantContextForToken(token)
	if tenant == nil {
		return nil, &TenantAccessError{StatusCode: http.StatusUnauthorized, MessageKey: i18n.MsgAuthServiceAccountInvalid}
	}
	if token.TeamId > 0 && tenant.Team == nil {
		return nil, &TenantAccessError{StatusCode: http.StatusForbidden, MessageKey: i18n.MsgAuthTeamBlocked}
	}
	if token.ProjectId > 0 {
		if tenant.Project == nil || tenant.Project.TeamId != token.TeamId {
			return nil, &TenantAccessError{StatusCode: http.StatusForbidden, MessageKey: i18n.MsgAuthProjectBlocked}
		}
	}
	if tenant.OrganizationId > 0 && tenant.Organization == nil {
		return nil, &TenantAccessError{StatusCode: http.StatusForbidden, MessageKey: i18n.MsgAuthOrganizationBlocked}
	}

	if tenant.IsServiceAccount {
		if token.TeamId <= 0 && token.OrganizationId <= 0 {
			return nil, &TenantAccessError{StatusCode: http.StatusUnauthorized, MessageKey: i18n.MsgAuthServiceAccountInvalid}
		}
	} else {
		if token.TeamId > 0 {
			member, err := model.GetTeamMember(token.TeamId, token.UserId)
			if err != nil {
				return nil, &TenantAccessError{StatusCode: http.StatusForbidden, MessageKey: i18n.MsgAuthTenantMembershipRequired}
			}
			tenant.Member = member
		}
		if tenant.OrganizationId > 0 {
			orgMember, orgErr := model.GetOrganizationMember(tenant.OrganizationId, token.UserId)
			if orgErr == nil {
				tenant.OrganizationMember = orgMember
			} else if token.TeamId <= 0 {
				// 组织级成员密钥必须属于该组织
				return nil, &TenantAccessError{StatusCode: http.StatusForbidden, MessageKey: i18n.MsgAuthTenantMembershipRequired}
			}
		}
		if tenant.ProjectId > 0 {
			if projectMember, projectErr := model.GetProjectMember(tenant.ProjectId, token.UserId); projectErr == nil {
				tenant.ProjectMember = projectMember
			}
		}
	}

	if tenant.Organization != nil && tenant.Organization.IsBlocked() {
		return nil, &TenantAccessError{StatusCode: http.StatusForbidden, MessageKey: i18n.MsgAuthOrganizationBlocked}
	}
	if tenant.Team != nil && tenant.Team.IsBlocked() {
		return nil, &TenantAccessError{StatusCode: http.StatusForbidden, MessageKey: i18n.MsgAuthTeamBlocked}
	}
	if tenant.Project != nil && tenant.Project.IsBlocked() {
		return nil, &TenantAccessError{StatusCode: http.StatusForbidden, MessageKey: i18n.MsgAuthProjectBlocked}
	}

	applyTenantBudgetResets(tenant, common.GetTimestamp())

	if tenant.Organization != nil && tenant.Organization.BudgetExceeded() {
		return nil, &TenantAccessError{StatusCode: http.StatusForbidden, MessageKey: i18n.MsgAuthOrganizationBudgetExceeded}
	}
	if tenant.Team != nil && tenant.Team.BudgetExceeded() {
		return nil, &TenantAccessError{StatusCode: http.StatusForbidden, MessageKey: i18n.MsgAuthTeamBudgetExceeded}
	}
	if tenant.Project != nil && tenant.Project.BudgetExceeded() {
		return nil, &TenantAccessError{StatusCode: http.StatusForbidden, MessageKey: i18n.MsgAuthProjectBudgetExceeded}
	}
	if budgetKey := memberBudgetExceededMessage(tenant); budgetKey != "" {
		return nil, &TenantAccessError{StatusCode: http.StatusForbidden, MessageKey: budgetKey}
	}
	return tenant, nil
}

// memberBudgetExceededMessage 返回各层级成员预算超限时对应的 i18n 消息 key。
func memberBudgetExceededMessage(tenant *model.TenantContext) string {
	if tenant == nil {
		return ""
	}
	if tenant.Member != nil {
		limit := tenant.Member.MaxBudgetInTeam
		if limit < 0 && tenant.Team != nil {
			limit = tenant.Team.TeamMemberBudget
		}
		if limit >= 0 && tenant.Member.Spend >= limit {
			return i18n.MsgAuthTeamMemberBudgetExceeded
		}
	}
	if tenant.OrganizationMember != nil && tenant.OrganizationMember.MaxBudget >= 0 && tenant.OrganizationMember.Spend >= tenant.OrganizationMember.MaxBudget {
		return i18n.MsgAuthOrganizationMemberBudgetExceeded
	}
	if tenant.ProjectMember != nil && tenant.ProjectMember.MaxBudget >= 0 && tenant.ProjectMember.Spend >= tenant.ProjectMember.MaxBudget {
		return i18n.MsgAuthProjectMemberBudgetExceeded
	}
	return ""
}

// applyTenantBudgetResets lazily starts or rolls over budgets that have a
// budget_duration, persisting the reset state so other nodes see it too.
func applyTenantBudgetResets(tenant *model.TenantContext, now int64) {
	if org := tenant.Organization; org != nil {
		switch org.RefreshBudgetReset(now) {
		case model.BudgetResetInitialized:
			if err := model.DB.Model(&model.Organization{}).Where("id = ?", org.Id).
				Update("budget_reset_at", org.BudgetResetAt).Error; err != nil {
				common.SysLog(common.LogText("failed to initialize organization %d budget reset: %s", org.Id, err.Error()))
			}
		case model.BudgetResetApplied:
			if err := model.DB.Model(&model.Organization{}).Where("id = ?", org.Id).
				Updates(map[string]any{"spend": 0, "budget_reset_at": org.BudgetResetAt}).Error; err != nil {
				common.SysLog(common.LogText("failed to reset organization %d budget: %s", org.Id, err.Error()))
				org.Spend = -1 // keep the budget check conservative when reset persistence failed
			} else {
				if err := model.DB.Model(&model.OrganizationMember{}).Where("organization_id = ?", org.Id).Update("spend", 0).Error; err != nil {
					common.SysLog(common.LogText("failed to reset organization %d member spend: %s", org.Id, err.Error()))
				}
				if tenant.OrganizationMember != nil {
					tenant.OrganizationMember.Spend = 0
				}
			}
		}
	}
	if team := tenant.Team; team != nil {
		switch team.RefreshBudgetReset(now) {
		case model.BudgetResetInitialized:
			if err := model.DB.Model(&model.Team{}).Where("id = ?", team.Id).
				Update("budget_reset_at", team.BudgetResetAt).Error; err != nil {
				common.SysLog(common.LogText("failed to initialize team %d budget reset: %s", team.Id, err.Error()))
			}
		case model.BudgetResetApplied:
			if err := model.DB.Model(&model.Team{}).Where("id = ?", team.Id).
				Updates(map[string]any{"spend": 0, "budget_reset_at": team.BudgetResetAt}).Error; err != nil {
				common.SysLog(common.LogText("failed to reset team %d budget: %s", team.Id, err.Error()))
				team.Spend = -1
			} else {
				if err := model.DB.Model(&model.TeamMember{}).Where("team_id = ?", team.Id).Update("spend", 0).Error; err != nil {
					common.SysLog(common.LogText("failed to reset team %d member spend: %s", team.Id, err.Error()))
				}
				if tenant.Member != nil {
					tenant.Member.Spend = 0
				}
			}
		}
	}
	if project := tenant.Project; project != nil {
		switch project.RefreshBudgetReset(now) {
		case model.BudgetResetInitialized:
			if err := model.DB.Model(&model.Project{}).Where("id = ?", project.Id).
				Update("budget_reset_at", project.BudgetResetAt).Error; err != nil {
				common.SysLog(common.LogText("failed to initialize project %d budget reset: %s", project.Id, err.Error()))
			}
		case model.BudgetResetApplied:
			if err := model.DB.Model(&model.Project{}).Where("id = ?", project.Id).
				Updates(map[string]any{"spend": 0, "budget_reset_at": project.BudgetResetAt}).Error; err != nil {
				common.SysLog(common.LogText("failed to reset project %d budget: %s", project.Id, err.Error()))
				project.Spend = -1
			} else {
				if err := model.DB.Model(&model.ProjectMember{}).Where("project_id = ?", project.Id).Update("spend", 0).Error; err != nil {
					common.SysLog(common.LogText("failed to reset project %d member spend: %s", project.Id, err.Error()))
				}
				if tenant.ProjectMember != nil {
					tenant.ProjectMember.Spend = 0
				}
			}
		}
	}
}

// EffectiveModelLimits merges the token's own model limit with the
// organization, team and project model whitelists by intersection. An empty
// whitelist means the entity does not restrict models.
func EffectiveModelLimits(token *model.Token, tenant *model.TenantContext) (bool, map[string]bool) {
	enabled := token != nil && token.ModelLimitsEnabled
	var limits map[string]bool
	if enabled {
		limits = token.GetModelLimitsMap()
	}
	if tenant == nil {
		return enabled, limits
	}
	var lists []model.StringList
	if tenant.Organization != nil {
		lists = append(lists, tenant.Organization.Models)
	}
	if tenant.Team != nil {
		lists = append(lists, tenant.Team.Models)
	}
	if tenant.Project != nil {
		lists = append(lists, tenant.Project.Models)
	}
	for _, list := range lists {
		if len(list) == 0 {
			continue
		}
		allowed := make(map[string]bool, len(list))
		for _, name := range list {
			allowed[name] = true
		}
		if !enabled {
			enabled = true
			limits = allowed
			continue
		}
		intersected := make(map[string]bool)
		for name := range limits {
			if allowed[name] {
				intersected[name] = true
			}
		}
		limits = intersected
	}
	if limits == nil {
		limits = make(map[string]bool)
	}
	return enabled, limits
}

// TenantRateLimitError describes a reached organization/team/project RPM or
// TPM limit.
type TenantRateLimitError struct {
	Scope string
	Limit int64
	IsTPM bool
}

// CheckTenantRateLimits enforces RPM/TPM limits for the layer that owns the
// API key: project keys use the project policy, team keys the team policy and
// organization keys the organization policy. Parent layer limits are not
// inherited. TPM limits are checked before an RPM slot is taken so a TPM
// rejection does not consume the request allowance.
func CheckTenantRateLimits(tenant *model.TenantContext, modelName string) *TenantRateLimitError {
	layer, id, policy := tenant.RateLimitScope()
	if policy == nil || id <= 0 {
		return nil
	}
	if policy.TpmLimit > 0 && model.TenantTPMExceeded(layer, id, "", policy.TpmLimit) {
		return &TenantRateLimitError{Scope: layer, Limit: policy.TpmLimit, IsTPM: true}
	}
	if modelName != "" {
		if limit := policy.ModelTpmLimits[modelName]; limit > 0 && model.TenantTPMExceeded(layer+"-model", id, modelName, limit) {
			return &TenantRateLimitError{Scope: layer + ":" + modelName, Limit: limit, IsTPM: true}
		}
	}
	if policy.RpmLimit > 0 && !model.TakeTenantRPM(layer, id, "", policy.RpmLimit) {
		return &TenantRateLimitError{Scope: layer, Limit: int64(policy.RpmLimit)}
	}
	if modelName != "" {
		if limit := policy.ModelRpmLimits[modelName]; limit > 0 && !model.TakeTenantRPM(layer+"-model", id, modelName, int(limit)) {
			return &TenantRateLimitError{Scope: layer + ":" + modelName, Limit: limit}
		}
	}
	return nil
}

// FormatTenantRateLimitMessage renders the localized rate limit error text.
func FormatTenantRateLimitMessage(lang string, err *TenantRateLimitError) string {
	if err == nil {
		return ""
	}
	params := map[string]any{"Scope": err.Scope, "Limit": strconv.FormatInt(err.Limit, 10)}
	if err.IsTPM {
		return i18n.Translate(lang, i18n.MsgRateLimitTenantTPMExceeded, params)
	}
	return i18n.Translate(lang, i18n.MsgRateLimitTenantRPMExceeded, params)
}
