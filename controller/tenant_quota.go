package controller

import (
	"errors"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

type tenantQuotaTopupRequest struct {
	Amount int64  `json:"amount"`
	Remark string `json:"remark"`
}

type tenantQuotaAllocateRequest struct {
	TargetType string `json:"target_type"`
	TargetId   int    `json:"target_id"`
	Amount     int64  `json:"amount"`
	Remark     string `json:"remark"`
}

type tenantQuotaReclaimRequest struct {
	GrantId int    `json:"grant_id"`
	Amount  int64  `json:"amount"`
	Remark  string `json:"remark"`
}

// tenantQuotaSummary reports an account's available pool together with both
// sides of its grant ledger: quota received by the account and allocations
// issued by it.
type tenantQuotaSummary struct {
	TargetType string                    `json:"target_type"`
	TargetId   int                       `json:"target_id"`
	Quota      int64                     `json:"quota"`
	QuotaOut   int64                     `json:"quota_out"`
	Grants     []*model.TenantQuotaGrant `json:"grants"`
	OutGrants  []*model.TenantQuotaGrant `json:"out_grants"`
}

// respondTenantQuotaError maps model quota errors onto HTTP responses.
func respondTenantQuotaError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, model.ErrTenantQuotaInvalidAmount):
		respondTenantError(c, http.StatusBadRequest, "Quota amount must be greater than 0")
	case errors.Is(err, model.ErrTenantQuotaOverflow):
		respondTenantError(c, http.StatusBadRequest, "Quota amount is too large")
	case errors.Is(err, model.ErrTenantQuotaAccountNotFound):
		respondTenantError(c, http.StatusNotFound, "Quota account not found")
	case errors.Is(err, model.ErrTenantQuotaInvalidTarget):
		respondTenantError(c, http.StatusBadRequest, "Invalid quota target type")
	case errors.Is(err, model.ErrTenantQuotaInvalidSource):
		respondTenantError(c, http.StatusBadRequest, "Invalid quota source")
	case errors.Is(err, model.ErrTenantQuotaInvalidAllocation):
		respondTenantError(c, http.StatusBadRequest, "Quota can only be allocated within the current scope")
	case errors.Is(err, model.ErrTenantQuotaInsufficient):
		respondTenantError(c, http.StatusBadRequest, "Insufficient available quota")
	case errors.Is(err, model.ErrTenantQuotaGrantNotFound):
		respondTenantError(c, http.StatusNotFound, "Quota grant not found")
	case errors.Is(err, model.ErrTenantQuotaReclaimNotAllowed):
		respondTenantError(c, http.StatusBadRequest, "Only allocated quota can be reclaimed")
	case errors.Is(err, model.ErrTenantQuotaReclaimExceedsLimit):
		respondTenantError(c, http.StatusBadRequest, "Reclaim amount exceeds the remaining allocated quota")
	default:
		common.ApiError(c, err)
	}
}

// tenantQuotaTargetAllowed reports whether a container scope may allocate
// quota to the given target type: organization → team/member, team →
// project/member, project → member.
func tenantQuotaTargetAllowed(sourceType, targetType string) bool {
	switch sourceType {
	case model.TenantQuotaTargetOrganization:
		return targetType == model.TenantQuotaTargetTeam || targetType == model.TenantQuotaTargetOrganizationMember
	case model.TenantQuotaTargetTeam:
		return targetType == model.TenantQuotaTargetProject || targetType == model.TenantQuotaTargetTeamMember
	case model.TenantQuotaTargetProject:
		return targetType == model.TenantQuotaTargetProjectMember
	}
	return false
}

func tenantQuotaBalanceResponse(sourceType string, sourceId int, grant *model.TenantQuotaGrant) (gin.H, error) {
	quota, quotaOut, err := model.GetTenantQuotaBalance(sourceType, sourceId)
	if err != nil {
		return nil, err
	}
	return gin.H{
		"grant":     grant,
		"quota":     quota,
		"quota_out": quotaOut,
	}, nil
}

func topupTenantQuota(c *gin.Context, targetType string, targetId int) {
	var request tenantQuotaTopupRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		common.ApiError(c, err)
		return
	}
	grant, err := model.TopupTenantQuota(targetType, targetId, request.Amount, c.GetInt("id"), request.Remark)
	if err != nil {
		respondTenantQuotaError(c, err)
		return
	}
	params := map[string]any{
		"target_type": targetType,
		"target_id":   targetId,
		"amount":      grant.Amount,
		"grant_id":    grant.Id,
	}
	if grant.Remark != "" {
		params["remark"] = grant.Remark
	}
	recordManageAudit(c, "tenant.quota_topup", params)
	response, err := tenantQuotaBalanceResponse(targetType, targetId, grant)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, response)
}

func allocateTenantQuota(c *gin.Context, sourceType string, sourceId int) {
	var request tenantQuotaAllocateRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		common.ApiError(c, err)
		return
	}
	request.TargetType = strings.TrimSpace(request.TargetType)
	if !tenantQuotaTargetAllowed(sourceType, request.TargetType) {
		respondTenantError(c, http.StatusBadRequest, "Invalid quota target type")
		return
	}
	if request.TargetId <= 0 {
		respondTenantError(c, http.StatusBadRequest, "Invalid parameters")
		return
	}
	grant, err := model.AllocateTenantQuota(sourceType, sourceId, request.TargetType, request.TargetId, request.Amount, c.GetInt("id"), request.Remark)
	if err != nil {
		respondTenantQuotaError(c, err)
		return
	}
	params := map[string]any{
		"source_type": sourceType,
		"source_id":   sourceId,
		"target_type": grant.TargetType,
		"target_id":   grant.TargetId,
		"amount":      grant.Amount,
		"grant_id":    grant.Id,
	}
	if grant.Remark != "" {
		params["remark"] = grant.Remark
	}
	recordManageAudit(c, "tenant.quota_allocate", params)
	response, err := tenantQuotaBalanceResponse(sourceType, sourceId, grant)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, response)
}

func reclaimTenantQuota(c *gin.Context, sourceType string, sourceId int) {
	var request tenantQuotaReclaimRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		common.ApiError(c, err)
		return
	}
	grant, err := model.ReclaimTenantQuota(sourceType, sourceId, request.GrantId, request.Amount, c.GetInt("id"), request.Remark)
	if err != nil {
		respondTenantQuotaError(c, err)
		return
	}
	params := map[string]any{
		"source_type": sourceType,
		"source_id":   sourceId,
		"target_type": grant.TargetType,
		"target_id":   grant.TargetId,
		"amount":      request.Amount,
		"grant_id":    grant.Id,
	}
	if remark := strings.TrimSpace(request.Remark); remark != "" {
		params["remark"] = remark
	}
	recordManageAudit(c, "tenant.quota_reclaim", params)
	response, err := tenantQuotaBalanceResponse(sourceType, sourceId, grant)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, response)
}

func respondTenantQuotaGrants(c *gin.Context, targetType string, targetId int) {
	quota, quotaOut, err := model.GetTenantQuotaBalance(targetType, targetId)
	if err != nil {
		respondTenantQuotaError(c, err)
		return
	}
	grants, err := model.ListTenantQuotaGrants(model.TenantQuotaGrantQuery{TargetType: targetType, TargetId: targetId})
	if err != nil {
		common.ApiError(c, err)
		return
	}
	outGrants, err := model.ListTenantQuotaGrants(model.TenantQuotaGrantQuery{SourceType: targetType, SourceId: targetId})
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, tenantQuotaSummary{
		TargetType: targetType,
		TargetId:   targetId,
		Quota:      quota,
		QuotaOut:   quotaOut,
		Grants:     grants,
		OutGrants:  outGrants,
	})
}

func GetOrganizationQuotaGrants(c *gin.Context) {
	org, ok := loadOrganizationForAdmin(c)
	if !ok {
		return
	}
	respondTenantQuotaGrants(c, model.TenantQuotaTargetOrganization, org.Id)
}

func TopupOrganizationQuota(c *gin.Context) {
	org, ok := loadOrganizationForAdmin(c)
	if !ok {
		return
	}
	topupTenantQuota(c, model.TenantQuotaTargetOrganization, org.Id)
}

func AllocateOrganizationQuota(c *gin.Context) {
	org, ok := loadOrganizationForAdmin(c)
	if !ok {
		return
	}
	allocateTenantQuota(c, model.TenantQuotaTargetOrganization, org.Id)
}

func ReclaimOrganizationQuota(c *gin.Context) {
	org, ok := loadOrganizationForAdmin(c)
	if !ok {
		return
	}
	reclaimTenantQuota(c, model.TenantQuotaTargetOrganization, org.Id)
}

func GetTeamQuotaGrants(c *gin.Context) {
	team, ok := loadTeamForAdmin(c)
	if !ok {
		return
	}
	respondTenantQuotaGrants(c, model.TenantQuotaTargetTeam, team.Id)
}

func TopupTeamQuota(c *gin.Context) {
	team, ok := loadTeamForAdmin(c)
	if !ok {
		return
	}
	topupTenantQuota(c, model.TenantQuotaTargetTeam, team.Id)
}

func AllocateTeamQuota(c *gin.Context) {
	team, ok := loadTeamForAdmin(c)
	if !ok {
		return
	}
	allocateTenantQuota(c, model.TenantQuotaTargetTeam, team.Id)
}

func ReclaimTeamQuota(c *gin.Context) {
	team, ok := loadTeamForAdmin(c)
	if !ok {
		return
	}
	reclaimTenantQuota(c, model.TenantQuotaTargetTeam, team.Id)
}

func GetProjectQuotaGrants(c *gin.Context) {
	project, ok := loadProjectForAdmin(c)
	if !ok {
		return
	}
	respondTenantQuotaGrants(c, model.TenantQuotaTargetProject, project.Id)
}

func AllocateProjectQuota(c *gin.Context) {
	project, ok := loadProjectForAdmin(c)
	if !ok {
		return
	}
	allocateTenantQuota(c, model.TenantQuotaTargetProject, project.Id)
}

func ReclaimProjectQuota(c *gin.Context) {
	project, ok := loadProjectForAdmin(c)
	if !ok {
		return
	}
	reclaimTenantQuota(c, model.TenantQuotaTargetProject, project.Id)
}
