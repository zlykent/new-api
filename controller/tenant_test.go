package controller

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/oauth"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func tenantPtr[T any](v T) *T {
	return &v
}

func setupTenantTestDB(t *testing.T) *gorm.DB {
	t.Helper()

	initModelListColumnNames(t)
	gin.SetMode(gin.TestMode)
	common.SetDatabaseTypes(common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)
	originalRedis := common.RedisEnabled
	originalMemoryCache := common.MemoryCacheEnabled
	common.RedisEnabled = false
	common.MemoryCacheEnabled = false
	t.Cleanup(func() {
		common.RedisEnabled = originalRedis
		common.MemoryCacheEnabled = originalMemoryCache
	})

	dsn := fmt.Sprintf("file:%s?mode=memory&cache=shared", strings.ReplaceAll(t.Name(), "/", "_"))
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	require.NoError(t, err)
	model.DB = db
	model.LOG_DB = db
	require.NoError(t, db.AutoMigrate(
		&model.User{},
		&model.Token{},
		&model.Channel{},
		&model.Ability{},
		&model.Model{},
		&model.Vendor{},
		&model.Option{},
		&model.SystemTask{},
		&model.Organization{},
		&model.OrganizationMember{},
		&model.OrganizationInvitation{},
		&model.Team{},
		&model.TeamMember{},
		&model.Project{},
		&model.ProjectMember{},
		&model.TenantQuotaGrant{},
		&model.SubscriptionPlan{},
		&model.Redemption{},
		&model.AuditLog{},
		&model.Log{},
		&model.UserSession{},
		&model.UserAccessToken{},
		&model.AuthFlow{},
		&model.TwoFA{},
		&model.TwoFABackupCode{},
		&model.PasskeyCredential{},
		&model.ExternalIdentityClaim{},
		&model.UserOAuthBinding{},
	))
	model.InvalidatePricingCache()
	t.Cleanup(func() {
		model.InvalidatePricingCache()
		sqlDB, err := db.DB()
		if err == nil {
			_ = sqlDB.Close()
		}
	})
	return db
}

func seedTenantUser(t *testing.T, db *gorm.DB, username string, role int) *model.User {
	t.Helper()

	user := &model.User{
		Username:    username,
		Password:    "placeholder",
		DisplayName: username,
		Role:        role,
		Status:      common.UserStatusEnabled,
		Group:       "default",
		AffCode:     username,
		AuthVersion: 1,
		Quota:       1000,
		UsedQuota:   10,
	}
	require.NoError(t, db.Create(user).Error)
	return user
}

func callTenantHandler(t *testing.T, method, target string, body any, userID int, handler gin.HandlerFunc, params ...gin.Param) (*gin.Context, *httptest.ResponseRecorder) {
	t.Helper()

	ctx, recorder := newAuthenticatedContext(t, method, target, body, userID)
	if len(params) > 0 {
		ctx.Params = params
	}
	handler(ctx)
	return ctx, recorder
}

func requireTenantAPIFailure(t *testing.T, recorder *httptest.ResponseRecorder, wantStatus int, wantMessage string) tokenAPIResponse {
	t.Helper()

	require.Equal(t, wantStatus, recorder.Code, recorder.Body.String())
	response := decodeAPIResponse(t, recorder)
	require.False(t, response.Success, recorder.Body.String())
	assert.Equal(t, wantMessage, response.Message)
	return response
}

func requireTenantAPISuccess(t *testing.T, recorder *httptest.ResponseRecorder, target any) tokenAPIResponse {
	t.Helper()

	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	response := decodeAPIResponse(t, recorder)
	require.True(t, response.Success, recorder.Body.String())
	if target != nil {
		require.NoError(t, common.Unmarshal(response.Data, target))
	}
	return response
}

type tenantPage[T any] struct {
	Page     int `json:"page"`
	PageSize int `json:"page_size"`
	Total    int `json:"total"`
	Items    []T `json:"items"`
}

type tenantUserBriefPayload struct {
	Id          int    `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	Email       string `json:"email"`
}

type tenantOrganizationMemberPayload struct {
	model.OrganizationMember
	User *tenantUserBriefPayload `json:"user"`
}

type tenantTeamPayload struct {
	model.Team
	OrganizationName string `json:"organization_name"`
}

type tenantTeamMemberPayload struct {
	model.TeamMember
	User *tenantUserBriefPayload `json:"user"`
}

type tenantTokenPayload struct {
	Id                  int    `json:"id"`
	UserId              int    `json:"user_id"`
	Name                string `json:"name"`
	Key                 string `json:"key"`
	Status              int    `json:"status"`
	TeamId              int    `json:"team_id"`
	ProjectId           int    `json:"project_id"`
	OrganizationId      int    `json:"organization_id"`
	IsServiceAccount    bool   `json:"is_service_account"`
	AllowUserQuotaQuery bool   `json:"allow_user_quota_query"`
}

type tenantModelInfoItemPayload struct {
	ModelName string         `json:"model_name"`
	ModelInfo map[string]any `json:"model_info"`
	Metadata  struct {
		Id          int      `json:"id"`
		Description string   `json:"description"`
		Icon        string   `json:"icon"`
		Tags        []string `json:"tags"`
		VendorID    int      `json:"vendor_id"`
		Endpoints   any      `json:"endpoints"`
		Status      int      `json:"status"`
		NameRule    int      `json:"name_rule"`
	} `json:"metadata"`
}

func TestTenantOrganizationCRUDAndRoles(t *testing.T) {
	db := setupTenantTestDB(t)
	admin := seedTenantUser(t, db, "tenant-org-admin", common.RoleAdminUser)
	root := seedTenantUser(t, db, "tenant-org-root", common.RoleRootUser)
	orgAdmin := seedTenantUser(t, db, "tenant-org-owner", common.RoleCommonUser)
	orgMember := seedTenantUser(t, db, "tenant-org-member", common.RoleCommonUser)
	outsider := seedTenantUser(t, db, "tenant-org-outsider", common.RoleCommonUser)
	tempMember := seedTenantUser(t, db, "tenant-org-temp", common.RoleCommonUser)
	otherOrgMember := seedTenantUser(t, db, "tenant-org-other", common.RoleCommonUser)

	loadOrganization := func(id int) model.Organization {
		t.Helper()
		var org model.Organization
		require.NoError(t, db.First(&org, id).Error)
		return org
	}
	loadAllocationGrants := func(orgID int) []model.TenantQuotaGrant {
		t.Helper()
		var grants []model.TenantQuotaGrant
		require.NoError(t, db.Where("target_type = ? AND target_id = ? AND kind = ? AND source_type = ?",
			model.TenantQuotaTargetOrganization, orgID, model.TenantQuotaGrantKindAllocation, model.TenantQuotaSourceSystem).
			Order("id asc").Find(&grants).Error)
		return grants
	}

	_, recorder := callTenantHandler(t, http.MethodPost, "/api/organization/", map[string]any{"name": "Denied"}, orgAdmin.Id, CreateOrganization)
	requireTenantAPIFailure(t, recorder, http.StatusForbidden, "Permission denied")
	_, recorder = callTenantHandler(t, http.MethodPost, "/api/organization/", map[string]any{"name": "Denied"}, admin.Id, CreateOrganization)
	requireTenantAPIFailure(t, recorder, http.StatusForbidden, "Permission denied")

	_, recorder = callTenantHandler(t, http.MethodPost, "/api/organization/", map[string]any{
		"name":                "  Acme  ",
		"display_name":        " Acme Inc ",
		"max_budget":          1000,
		"budget_duration":     "30D",
		"rpm_limit":           60,
		"tpm_limit":           100000,
		"model_rpm_limits":    map[string]any{"gpt-4o": 30},
		"model_tpm_limits":    map[string]any{"gpt-4o": 30000},
		"models":              []string{"gpt-4o", " gpt-4o-mini ", "gpt-4o"},
		"custom_params":       map[string]any{"tier": "org", "region": "global"},
		"model_custom_params": map[string]any{"gpt-4o": map[string]any{"region": "us"}},
		"remark":              "head org",
	}, root.Id, CreateOrganization)
	var acme model.Organization
	requireTenantAPISuccess(t, recorder, &acme)
	assert.Equal(t, "Acme", acme.Name)
	assert.Equal(t, "Acme Inc", acme.DisplayName)
	assert.Equal(t, model.TenantStatusEnabled, acme.Status)
	assert.Equal(t, int64(1000), acme.MaxBudget)
	assert.Equal(t, int64(1000), acme.Quota)
	assert.Equal(t, "30d", acme.BudgetDuration)
	assert.Equal(t, 60, acme.RpmLimit)
	assert.Equal(t, int64(100000), acme.TpmLimit)
	assert.Equal(t, model.ModelLimitMap{"gpt-4o": 30}, acme.ModelRpmLimits)
	assert.Equal(t, model.ModelLimitMap{"gpt-4o": 30000}, acme.ModelTpmLimits)
	assert.Equal(t, model.StringList{"gpt-4o", "gpt-4o-mini"}, acme.Models)
	assert.Equal(t, root.Id, acme.CreatedBy)
	assert.Equal(t, "head org", acme.Remark)
	assert.Equal(t, "org", acme.CustomParams["tier"])
	assert.Equal(t, "global", acme.CustomParams["region"])
	acmeGpt4o, ok := acme.ModelCustomParams["gpt-4o"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "us", acmeGpt4o["region"])

	stored := loadOrganization(acme.Id)
	assert.Equal(t, "Acme", stored.Name)
	assert.Equal(t, "Acme Inc", stored.DisplayName)
	assert.Equal(t, model.TenantStatusEnabled, stored.Status)
	assert.Equal(t, int64(1000), stored.MaxBudget)
	assert.Equal(t, "30d", stored.BudgetDuration)
	assert.Equal(t, 60, stored.RpmLimit)
	assert.Equal(t, int64(100000), stored.TpmLimit)
	assert.Equal(t, model.ModelLimitMap{"gpt-4o": 30}, stored.ModelRpmLimits)
	assert.Equal(t, model.ModelLimitMap{"gpt-4o": 30000}, stored.ModelTpmLimits)
	assert.Equal(t, model.StringList{"gpt-4o", "gpt-4o-mini"}, stored.Models)
	assert.Equal(t, "head org", stored.Remark)
	assert.Equal(t, "org", stored.CustomParams["tier"])
	storedGpt4o, ok := stored.ModelCustomParams["gpt-4o"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "us", storedGpt4o["region"])
	assert.Equal(t, int64(1000), stored.Quota)
	acmeGrants := loadAllocationGrants(acme.Id)
	require.Len(t, acmeGrants, 1)
	assert.Equal(t, int64(1000), acmeGrants[0].Amount)
	assert.Equal(t, root.Id, acmeGrants[0].CreatedBy)

	_, recorder = callTenantHandler(t, http.MethodPost, "/api/organization/", map[string]any{
		"name":       "ZeroOrg",
		"status":     0,
		"max_budget": 0,
	}, root.Id, CreateOrganization)
	var zeroOrg model.Organization
	requireTenantAPISuccess(t, recorder, &zeroOrg)
	assert.Equal(t, model.TenantStatusBlocked, zeroOrg.Status)
	assert.Equal(t, int64(0), zeroOrg.MaxBudget)
	storedZero := loadOrganization(zeroOrg.Id)
	assert.Equal(t, model.TenantStatusBlocked, storedZero.Status)
	assert.Equal(t, int64(0), storedZero.MaxBudget)
	assert.Equal(t, int64(0), zeroOrg.Quota)
	assert.Equal(t, int64(0), storedZero.Quota)
	assert.Empty(t, loadAllocationGrants(zeroOrg.Id))

	// 另一个组织的成员保留给一用户一组织校验使用。
	zeroOrgParam := gin.Param{Key: "id", Value: strconv.Itoa(zeroOrg.Id)}
	_, recorder = callTenantHandler(t, http.MethodPost, "/api/organization/"+strconv.Itoa(zeroOrg.Id)+"/members", map[string]any{
		"user_id": otherOrgMember.Id,
		"role":    model.OrganizationRoleMember,
	}, admin.Id, AddOrganizationMember, zeroOrgParam)
	var addedOtherOrg model.OrganizationMember
	requireTenantAPISuccess(t, recorder, &addedOtherOrg)
	assert.Equal(t, zeroOrg.Id, addedOtherOrg.OrganizationId)

	for _, tc := range []struct {
		name string
		body map[string]any
		want string
	}{
		{name: "empty name", body: map[string]any{"name": "   "}, want: "Name is required"},
		{name: "name too long", body: map[string]any{"name": strings.Repeat("a", 65)}, want: "Name is too long"},
		{name: "duplicate name", body: map[string]any{"name": " acme "}, want: "Organization identifier already exists"},
		{name: "duplicate name case-insensitive", body: map[string]any{"name": "ZEROORG"}, want: "Organization identifier already exists"},
		{name: "display too long", body: map[string]any{"name": "Valid", "display_name": strings.Repeat("a", 129)}, want: "Display name is too long"},
		{name: "bad status", body: map[string]any{"name": "Valid", "status": 2}, want: "Invalid status"},
		{name: "bad budget", body: map[string]any{"name": "Valid", "max_budget": -2}, want: "Budget must be -1 or greater"},
		{name: "bad duration", body: map[string]any{"name": "Valid", "budget_duration": "1y"}, want: "Invalid budget duration"},
		{name: "negative rpm", body: map[string]any{"name": "Valid", "rpm_limit": -1}, want: "Rate limits cannot be negative"},
		{name: "negative tpm", body: map[string]any{"name": "Valid", "tpm_limit": -1}, want: "Rate limits cannot be negative"},
		{name: "negative model rpm", body: map[string]any{"name": "Valid", "model_rpm_limits": map[string]any{"gpt-4o": -1}}, want: "Model limits cannot be negative"},
		{name: "negative model tpm", body: map[string]any{"name": "Valid", "model_tpm_limits": map[string]any{"gpt-4o": -1}}, want: "Model limits cannot be negative"},
		{name: "bad model custom params", body: map[string]any{"name": "Valid", "model_custom_params": map[string]any{"gpt-4o": "bad"}}, want: "Model custom params must be JSON objects keyed by model name"},
	} {
		t.Run("create validation/"+tc.name, func(t *testing.T) {
			_, rec := callTenantHandler(t, http.MethodPost, "/api/organization/", tc.body, root.Id, CreateOrganization)
			requireTenantAPIFailure(t, rec, http.StatusOK, tc.want)
		})
	}

	acmeParam := gin.Param{Key: "id", Value: strconv.Itoa(acme.Id)}
	_, recorder = callTenantHandler(t, http.MethodPost, "/api/organization/1/members", map[string]any{
		"user_id": orgAdmin.Id,
		"role":    model.OrganizationRoleAdmin,
	}, admin.Id, AddOrganizationMember, acmeParam)
	var addedAdmin model.OrganizationMember
	requireTenantAPISuccess(t, recorder, &addedAdmin)
	assert.Equal(t, model.OrganizationRoleAdmin, addedAdmin.Role)

	// 组织管理员可以查看并管理本组织成员，普通成员与组织外用户则被拒绝。
	_, recorder = callTenantHandler(t, http.MethodGet, "/api/organization/1/members", nil, orgAdmin.Id, GetOrganizationMembers, acmeParam)
	var orgAdminVisibleMembers []tenantOrganizationMemberPayload
	requireTenantAPISuccess(t, recorder, &orgAdminVisibleMembers)
	require.Len(t, orgAdminVisibleMembers, 1)
	assert.Equal(t, orgAdmin.Id, orgAdminVisibleMembers[0].UserId)
	_, recorder = callTenantHandler(t, http.MethodPost, "/api/organization/1/members", map[string]any{"user_id": orgMember.Id}, orgAdmin.Id, AddOrganizationMember, acmeParam)
	var addedMember model.OrganizationMember
	requireTenantAPISuccess(t, recorder, &addedMember)
	assert.Equal(t, model.OrganizationRoleMember, addedMember.Role)

	_, recorder = callTenantHandler(t, http.MethodGet, "/api/organization/1/members", nil, orgMember.Id, GetOrganizationMembers, acmeParam)
	requireTenantAPIFailure(t, recorder, http.StatusForbidden, "Permission denied")
	_, recorder = callTenantHandler(t, http.MethodPost, "/api/organization/1/members", map[string]any{"user_id": outsider.Id}, orgMember.Id, AddOrganizationMember, acmeParam)
	requireTenantAPIFailure(t, recorder, http.StatusForbidden, "Permission denied")
	_, recorder = callTenantHandler(t, http.MethodGet, "/api/organization/1/members", nil, outsider.Id, GetOrganizationMembers, acmeParam)
	requireTenantAPIFailure(t, recorder, http.StatusNotFound, "Organization not found")

	_, recorder = callTenantHandler(t, http.MethodPost, "/api/organization/1/members", map[string]any{
		"user_id": tempMember.Id,
		"role":    model.OrganizationRoleMember,
	}, admin.Id, AddOrganizationMember, acmeParam)
	var addedTemp model.OrganizationMember
	requireTenantAPISuccess(t, recorder, &addedTemp)
	assert.Equal(t, model.OrganizationRoleMember, addedTemp.Role)

	for _, tc := range []struct {
		name string
		body map[string]any
		want string
	}{
		{name: "invalid role", body: map[string]any{"user_id": outsider.Id, "role": "owner"}, want: "Invalid role"},
		{name: "zero user", body: map[string]any{"user_id": 0, "role": model.OrganizationRoleMember}, want: "User not found"},
		{name: "missing user", body: map[string]any{"user_id": 99999, "role": model.OrganizationRoleMember}, want: "User not found"},
		{name: "duplicate member", body: map[string]any{"user_id": orgAdmin.Id, "role": model.OrganizationRoleMember}, want: "User is already a member"},
		{name: "member of another organization", body: map[string]any{"user_id": otherOrgMember.Id, "role": model.OrganizationRoleMember}, want: "User already belongs to another organization"},
	} {
		t.Run("add member validation/"+tc.name, func(t *testing.T) {
			_, rec := callTenantHandler(t, http.MethodPost, "/api/organization/1/members", tc.body, admin.Id, AddOrganizationMember, acmeParam)
			requireTenantAPIFailure(t, rec, http.StatusOK, tc.want)
		})
	}

	_, recorder = callTenantHandler(t, http.MethodGet, "/api/organization/1/members", nil, admin.Id, GetOrganizationMembers, acmeParam)
	var members []tenantOrganizationMemberPayload
	requireTenantAPISuccess(t, recorder, &members)
	require.Len(t, members, 3)
	memberNames := make(map[int]string, len(members))
	memberRoles := make(map[int]string, len(members))
	for _, member := range members {
		require.NotNil(t, member.User)
		memberNames[member.UserId] = member.User.Username
		memberRoles[member.UserId] = member.Role
	}
	assert.Equal(t, orgAdmin.Username, memberNames[orgAdmin.Id])
	assert.Equal(t, orgMember.Username, memberNames[orgMember.Id])
	assert.Equal(t, tempMember.Username, memberNames[tempMember.Id])
	assert.Equal(t, model.OrganizationRoleAdmin, memberRoles[orgAdmin.Id])
	assert.Equal(t, model.OrganizationRoleMember, memberRoles[orgMember.Id])

	_, recorder = callTenantHandler(t, http.MethodPut, "/api/organization/1/members/abc", map[string]any{"role": model.OrganizationRoleAdmin}, admin.Id, UpdateOrganizationMember, acmeParam, gin.Param{Key: "user_id", Value: "abc"})
	requireTenantAPIFailure(t, recorder, http.StatusBadRequest, "Invalid parameters")
	_, recorder = callTenantHandler(t, http.MethodPut, "/api/organization/1/members/99999", map[string]any{"role": model.OrganizationRoleAdmin}, admin.Id, UpdateOrganizationMember, acmeParam, gin.Param{Key: "user_id", Value: "99999"})
	requireTenantAPIFailure(t, recorder, http.StatusNotFound, "Member not found")
	orgAdminUserParam := gin.Param{Key: "user_id", Value: strconv.Itoa(orgMember.Id)}
	_, recorder = callTenantHandler(t, http.MethodPut, "/api/organization/1/members/1", map[string]any{"role": "boss"}, admin.Id, UpdateOrganizationMember, acmeParam, orgAdminUserParam)
	requireTenantAPIFailure(t, recorder, http.StatusOK, "Invalid role")
	_, recorder = callTenantHandler(t, http.MethodPut, "/api/organization/1/members/1", map[string]any{"role": model.OrganizationRoleAdmin}, orgAdmin.Id, UpdateOrganizationMember, acmeParam, orgAdminUserParam)
	var updatedMember model.OrganizationMember
	requireTenantAPISuccess(t, recorder, &updatedMember)
	assert.Equal(t, model.OrganizationRoleAdmin, updatedMember.Role)
	_, recorder = callTenantHandler(t, http.MethodPut, "/api/organization/1/members/1", map[string]any{"role": model.OrganizationRoleMember}, admin.Id, UpdateOrganizationMember, acmeParam, orgAdminUserParam)
	updatedMember = model.OrganizationMember{}
	requireTenantAPISuccess(t, recorder, &updatedMember)
	assert.Equal(t, model.OrganizationRoleMember, updatedMember.Role)
	storedMember, err := model.GetOrganizationMember(acme.Id, orgMember.Id)
	require.NoError(t, err)
	assert.Equal(t, model.OrganizationRoleMember, storedMember.Role)

	_, recorder = callTenantHandler(t, http.MethodDelete, "/api/organization/1/members/abc", nil, admin.Id, DeleteOrganizationMember, acmeParam, gin.Param{Key: "user_id", Value: "abc"})
	requireTenantAPIFailure(t, recorder, http.StatusBadRequest, "Invalid parameters")
	_, recorder = callTenantHandler(t, http.MethodDelete, "/api/organization/1/members/99999", nil, admin.Id, DeleteOrganizationMember, acmeParam, gin.Param{Key: "user_id", Value: "99999"})
	requireTenantAPIFailure(t, recorder, http.StatusNotFound, "Member not found")
	_, recorder = callTenantHandler(t, http.MethodDelete, "/api/organization/1/members/1", nil, orgAdmin.Id, DeleteOrganizationMember, acmeParam, gin.Param{Key: "user_id", Value: strconv.Itoa(tempMember.Id)})
	requireTenantAPISuccess(t, recorder, nil)
	_, err = model.GetOrganizationMember(acme.Id, tempMember.Id)
	assert.ErrorIs(t, err, gorm.ErrRecordNotFound)

	_, recorder = callTenantHandler(t, http.MethodGet, "/api/organization/", nil, admin.Id, GetOrganizations)
	var orgPage tenantPage[model.Organization]
	requireTenantAPISuccess(t, recorder, &orgPage)
	assert.Equal(t, 2, orgPage.Total)
	require.Len(t, orgPage.Items, 2)
	assert.Equal(t, "ZeroOrg", orgPage.Items[0].Name)
	assert.Equal(t, "Acme", orgPage.Items[1].Name)

	_, recorder = callTenantHandler(t, http.MethodGet, "/api/organization/", nil, orgMember.Id, GetOrganizations)
	orgPage = tenantPage[model.Organization]{}
	requireTenantAPISuccess(t, recorder, &orgPage)
	assert.Equal(t, 1, orgPage.Total)
	require.Len(t, orgPage.Items, 1)
	assert.Equal(t, "Acme", orgPage.Items[0].Name)
	assert.Equal(t, model.OrganizationRoleMember, orgPage.Items[0].MyRole)

	_, recorder = callTenantHandler(t, http.MethodGet, "/api/organization/", nil, orgAdmin.Id, GetOrganizations)
	orgPage = tenantPage[model.Organization]{}
	requireTenantAPISuccess(t, recorder, &orgPage)
	require.Len(t, orgPage.Items, 1)
	assert.Equal(t, model.OrganizationRoleAdmin, orgPage.Items[0].MyRole)
	_, recorder = callTenantHandler(t, http.MethodGet, "/api/organization/1", nil, orgAdmin.Id, GetOrganization, acmeParam)
	var orgAdminFetched model.Organization
	requireTenantAPISuccess(t, recorder, &orgAdminFetched)
	assert.Equal(t, model.OrganizationRoleAdmin, orgAdminFetched.MyRole)

	_, recorder = callTenantHandler(t, http.MethodGet, "/api/organization/", nil, outsider.Id, GetOrganizations)
	orgPage = tenantPage[model.Organization]{}
	requireTenantAPISuccess(t, recorder, &orgPage)
	assert.Equal(t, 0, orgPage.Total)
	assert.Empty(t, orgPage.Items)

	_, recorder = callTenantHandler(t, http.MethodGet, "/api/organization/?keyword=Acme", nil, admin.Id, GetOrganizations)
	orgPage = tenantPage[model.Organization]{}
	requireTenantAPISuccess(t, recorder, &orgPage)
	assert.Equal(t, 1, orgPage.Total)
	require.Len(t, orgPage.Items, 1)
	assert.Equal(t, "Acme", orgPage.Items[0].Name)

	_, recorder = callTenantHandler(t, http.MethodGet, "/api/organization/abc", nil, admin.Id, GetOrganization, gin.Param{Key: "id", Value: "abc"})
	requireTenantAPIFailure(t, recorder, http.StatusBadRequest, "Invalid parameters")
	_, recorder = callTenantHandler(t, http.MethodGet, "/api/organization/99999", nil, admin.Id, GetOrganization, gin.Param{Key: "id", Value: "99999"})
	requireTenantAPIFailure(t, recorder, http.StatusNotFound, "Organization not found")
	_, recorder = callTenantHandler(t, http.MethodGet, "/api/organization/1", nil, outsider.Id, GetOrganization, acmeParam)
	requireTenantAPIFailure(t, recorder, http.StatusNotFound, "Organization not found")
	_, recorder = callTenantHandler(t, http.MethodGet, "/api/organization/1", nil, orgMember.Id, GetOrganization, acmeParam)
	var fetchedOrg model.Organization
	requireTenantAPISuccess(t, recorder, &fetchedOrg)
	assert.Equal(t, "Acme", fetchedOrg.Name)

	_, recorder = callTenantHandler(t, http.MethodPut, "/api/organization/1", map[string]any{"display_name": "Nope"}, orgMember.Id, UpdateOrganization, acmeParam)
	requireTenantAPIFailure(t, recorder, http.StatusForbidden, "Permission denied")
	_, recorder = callTenantHandler(t, http.MethodPut, "/api/organization/1", map[string]any{"display_name": "Nope"}, outsider.Id, UpdateOrganization, acmeParam)
	requireTenantAPIFailure(t, recorder, http.StatusNotFound, "Organization not found")

	// 组织设置仅 root 可修改；非 root 全局管理员、组织管理员与成员不能修改组织设置，
	// 组织管理员额外可维护本组织在模型页保存的自有模型自定义参数。
	_, recorder = callTenantHandler(t, http.MethodPut, "/api/organization/1", map[string]any{"display_name": "Nope"}, admin.Id, UpdateOrganization, acmeParam)
	requireTenantAPIFailure(t, recorder, http.StatusForbidden, "Permission denied")
	_, recorder = callTenantHandler(t, http.MethodPut, "/api/organization/1", map[string]any{
		"name":                "Acme",
		"display_name":        "Acme Holdings",
		"status":              1,
		"models":              []string{"gpt-4o", "gpt-4o-mini"},
		"max_budget":          1000,
		"budget_duration":     "30d",
		"rpm_limit":           60,
		"tpm_limit":           100000,
		"model_rpm_limits":    map[string]any{"gpt-4o": 5},
		"model_tpm_limits":    map[string]any{"gpt-4o": 500},
		"custom_params":       map[string]any{"tier": "org-2"},
		"model_custom_params": map[string]any{"gpt-4o": map[string]any{"region": "eu"}},
		"remark":              "org admin remark",
	}, orgAdmin.Id, UpdateOrganization, acmeParam)
	requireTenantAPIFailure(t, recorder, http.StatusForbidden, "Permission denied")
	stored = loadOrganization(acme.Id)
	assert.Equal(t, "Acme", stored.Name)
	assert.Equal(t, "Acme Inc", stored.DisplayName)
	assert.Equal(t, int64(1000), stored.MaxBudget)
	assert.Equal(t, "30d", stored.BudgetDuration)
	assert.Equal(t, 60, stored.RpmLimit)
	assert.Equal(t, "org", stored.CustomParams["tier"])
	assert.Equal(t, "head org", stored.Remark)
	storedGpt4o, ok = stored.ModelCustomParams["gpt-4o"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "us", storedGpt4o["region"])

	for _, tc := range []struct {
		name string
		body map[string]any
	}{
		{name: "name", body: map[string]any{"name": "Acme Two"}},
		{name: "display name", body: map[string]any{"display_name": "Acme Holdings"}},
		{name: "max budget", body: map[string]any{"max_budget": 2000}},
		{name: "rpm limit", body: map[string]any{"rpm_limit": 1}},
		{name: "model rpm limits", body: map[string]any{"model_rpm_limits": map[string]any{"gpt-4o": 5}}},
		{name: "model tpm limits", body: map[string]any{"model_tpm_limits": map[string]any{"gpt-4o": 500}}},
		{name: "models", body: map[string]any{"models": []string{"gpt-4o"}}},
		{name: "status", body: map[string]any{"status": 0}},
		{name: "custom params", body: map[string]any{"custom_params": map[string]any{"tier": "org-2"}}},
		{name: "model custom params", body: map[string]any{"model_custom_params": map[string]any{"gpt-4o": map[string]any{"region": "eu"}}}},
		{name: "remark", body: map[string]any{"remark": "org admin remark"}},
	} {
		t.Run("org admin restricted/"+tc.name, func(t *testing.T) {
			_, rec := callTenantHandler(t, http.MethodPut, "/api/organization/1", tc.body, orgAdmin.Id, UpdateOrganization, acmeParam)
			requireTenantAPIFailure(t, rec, http.StatusForbidden, "Permission denied")
		})
	}

	// 组织管理员可在模型页为公共模型保存本组织自有参数，不修改分配参数，也不新增模型记录。
	var modelsBefore, modelsAfter int64
	require.NoError(t, db.Model(&model.Model{}).Count(&modelsBefore).Error)
	_, recorder = callTenantHandler(t, http.MethodPut, "/api/organization/1", map[string]any{
		"name":                    "Acme",
		"own_model_custom_params": map[string]any{"gpt-4o": map[string]any{"tier": "org-own"}},
	}, orgAdmin.Id, UpdateOrganization, acmeParam)
	requireTenantAPISuccess(t, recorder, nil)
	require.NoError(t, db.Model(&model.Model{}).Count(&modelsAfter).Error)
	assert.Equal(t, modelsBefore, modelsAfter)
	stored = loadOrganization(acme.Id)
	assert.Equal(t, map[string]any{"tier": "org-own"}, stored.OwnModelCustomParams["gpt-4o"])
	storedGpt4o, ok = stored.ModelCustomParams["gpt-4o"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "us", storedGpt4o["region"])
	assert.Equal(t, "org", stored.CustomParams["tier"])
	assert.Equal(t, "head org", stored.Remark)
	assert.Equal(t, 60, stored.RpmLimit)
	assert.Equal(t, int64(1000), stored.Quota)
	assert.Len(t, loadAllocationGrants(acme.Id), 1)

	_, recorder = callTenantHandler(t, http.MethodPut, "/api/organization/1", map[string]any{
		"name":             "Acme2",
		"display_name":     "Acme Two",
		"status":           1,
		"models":           []string{"gpt-4o"},
		"max_budget":       1200,
		"budget_duration":  "12h",
		"rpm_limit":        30,
		"tpm_limit":        50000,
		"model_rpm_limits": map[string]any{"gpt-4o": 20},
		"model_tpm_limits": map[string]any{"gpt-4o": 20000},
		"custom_params":    map[string]any{},
		"remark":           "final",
	}, root.Id, UpdateOrganization, acmeParam)
	updatedOrg := model.Organization{}
	requireTenantAPISuccess(t, recorder, &updatedOrg)
	assert.Equal(t, "Acme2", updatedOrg.Name)
	assert.Equal(t, "Acme Two", updatedOrg.DisplayName)
	assert.Equal(t, model.StringList{"gpt-4o"}, updatedOrg.Models)
	assert.Equal(t, int64(1200), updatedOrg.MaxBudget)
	assert.Equal(t, "12h", updatedOrg.BudgetDuration)
	assert.Equal(t, int64(1200), updatedOrg.Quota)
	assert.Equal(t, model.ModelLimitMap{"gpt-4o": 20}, updatedOrg.ModelRpmLimits)
	assert.Equal(t, model.ModelLimitMap{"gpt-4o": 20000}, updatedOrg.ModelTpmLimits)
	assert.Empty(t, updatedOrg.CustomParams)
	assert.Equal(t, "final", updatedOrg.Remark)
	stored = loadOrganization(acme.Id)
	assert.Equal(t, "Acme2", stored.Name)
	assert.Equal(t, "Acme Two", stored.DisplayName)
	assert.Equal(t, model.StringList{"gpt-4o"}, stored.Models)
	assert.Equal(t, int64(1200), stored.MaxBudget)
	assert.Equal(t, int64(1200), stored.Quota)
	assert.Equal(t, "12h", stored.BudgetDuration)
	assert.Equal(t, int64(0), stored.BudgetResetAt)
	assert.Equal(t, 30, stored.RpmLimit)
	assert.Equal(t, int64(50000), stored.TpmLimit)
	assert.Equal(t, model.ModelLimitMap{"gpt-4o": 20}, stored.ModelRpmLimits)
	assert.Equal(t, model.ModelLimitMap{"gpt-4o": 20000}, stored.ModelTpmLimits)
	assert.Empty(t, stored.CustomParams)
	assert.Equal(t, "final", stored.Remark)
	acmeGrants = loadAllocationGrants(acme.Id)
	require.Len(t, acmeGrants, 2)
	assert.Equal(t, int64(1000), acmeGrants[0].Amount)
	assert.Equal(t, int64(200), acmeGrants[1].Amount)
	assert.Equal(t, root.Id, acmeGrants[1].CreatedBy)

	// 更新时排除自身，大小写不同的本组织标识不会与自身冲突。
	_, recorder = callTenantHandler(t, http.MethodPut, "/api/organization/1", map[string]any{"name": "ACME2"}, root.Id, UpdateOrganization, acmeParam)
	var renamedOrg model.Organization
	requireTenantAPISuccess(t, recorder, &renamedOrg)
	assert.Equal(t, "ACME2", renamedOrg.Name)

	// 空对象清空按模型限额。
	_, recorder = callTenantHandler(t, http.MethodPut, "/api/organization/1", map[string]any{
		"model_rpm_limits": map[string]any{},
		"model_tpm_limits": map[string]any{},
	}, root.Id, UpdateOrganization, acmeParam)
	requireTenantAPISuccess(t, recorder, nil)
	stored = loadOrganization(acme.Id)
	assert.Empty(t, stored.ModelRpmLimits)
	assert.Empty(t, stored.ModelTpmLimits)

	for _, tc := range []struct {
		name string
		body map[string]any
		want string
	}{
		{name: "name too long", body: map[string]any{"name": strings.Repeat("a", 65)}, want: "Name is too long"},
		{name: "duplicate name", body: map[string]any{"name": "zeroorg"}, want: "Organization identifier already exists"},
		{name: "display too long", body: map[string]any{"display_name": strings.Repeat("a", 129)}, want: "Display name is too long"},
		{name: "negative model rpm", body: map[string]any{"model_rpm_limits": map[string]any{"gpt-4o": -1}}, want: "Model limits cannot be negative"},
		{name: "negative model tpm", body: map[string]any{"model_tpm_limits": map[string]any{"gpt-4o": -1}}, want: "Model limits cannot be negative"},
		{name: "bad status", body: map[string]any{"status": 5}, want: "Invalid status"},
		{name: "bad duration", body: map[string]any{"budget_duration": "oops"}, want: "Invalid budget duration"},
		{name: "bad own model custom params", body: map[string]any{"own_model_custom_params": map[string]any{"gpt-4o": "bad"}}, want: "Model custom params must be JSON objects keyed by model name"},
	} {
		t.Run("update validation/"+tc.name, func(t *testing.T) {
			_, rec := callTenantHandler(t, http.MethodPut, "/api/organization/1", tc.body, root.Id, UpdateOrganization, acmeParam)
			requireTenantAPIFailure(t, rec, http.StatusOK, tc.want)
		})
	}

	_, recorder = callTenantHandler(t, http.MethodDelete, "/api/organization/1", nil, orgAdmin.Id, DeleteOrganization, acmeParam)
	requireTenantAPIFailure(t, recorder, http.StatusForbidden, "Permission denied")
	_, recorder = callTenantHandler(t, http.MethodDelete, "/api/organization/1", nil, admin.Id, DeleteOrganization, acmeParam)
	requireTenantAPIFailure(t, recorder, http.StatusForbidden, "Permission denied")
	_, recorder = callTenantHandler(t, http.MethodDelete, "/api/organization/abc", nil, root.Id, DeleteOrganization, gin.Param{Key: "id", Value: "abc"})
	requireTenantAPIFailure(t, recorder, http.StatusBadRequest, "Invalid parameters")
	_, recorder = callTenantHandler(t, http.MethodDelete, "/api/organization/99999", nil, root.Id, DeleteOrganization, gin.Param{Key: "id", Value: "99999"})
	requireTenantAPIFailure(t, recorder, http.StatusNotFound, "Organization not found")

	_, recorder = callTenantHandler(t, http.MethodPost, "/api/team/", map[string]any{
		"organization_id": acme.Id,
		"name":            "Core",
	}, admin.Id, CreateTeam)
	var team tenantTeamPayload
	requireTenantAPISuccess(t, recorder, &team)
	assert.Equal(t, acme.Id, team.OrganizationId)
	assert.Equal(t, "Acme Two", team.OrganizationName)

	_, recorder = callTenantHandler(t, http.MethodDelete, "/api/organization/1", nil, root.Id, DeleteOrganization, acmeParam)
	requireTenantAPIFailure(t, recorder, http.StatusOK, "Organization has teams and cannot be deleted")
	_, recorder = callTenantHandler(t, http.MethodDelete, "/api/team/1", nil, admin.Id, DeleteTeam, gin.Param{Key: "id", Value: strconv.Itoa(team.Id)})
	requireTenantAPISuccess(t, recorder, nil)
	orgToken := seedToken(t, db, orgAdmin.Id, "org-delete-key", "org-delete-key-raw")
	require.NoError(t, db.Model(&model.Token{}).Where("id = ?", orgToken.Id).Updates(map[string]any{"organization_id": acme.Id, "team_id": 0}).Error)
	_, recorder = callTenantHandler(t, http.MethodDelete, "/api/organization/1", nil, root.Id, DeleteOrganization, acmeParam)
	requireTenantAPIFailure(t, recorder, http.StatusOK, "Organization has API keys and cannot be deleted")
	require.NoError(t, db.Delete(orgToken).Error)
	_, recorder = callTenantHandler(t, http.MethodDelete, "/api/organization/1", nil, root.Id, DeleteOrganization, acmeParam)
	requireTenantAPISuccess(t, recorder, nil)

	_, err = model.GetOrganizationById(acme.Id)
	assert.ErrorIs(t, err, gorm.ErrRecordNotFound)
	var remainingMembers int64
	require.NoError(t, db.Model(&model.OrganizationMember{}).Where("organization_id = ?", acme.Id).Count(&remainingMembers).Error)
	assert.Zero(t, remainingMembers)
}

func TestTenantOrganizationMemberRemovalCleansUpRelations(t *testing.T) {
	db := setupTenantTestDB(t)
	admin := seedTenantUser(t, db, "org-remove-admin", common.RoleAdminUser)
	root := seedTenantUser(t, db, "org-remove-root", common.RoleRootUser)
	owner := seedTenantUser(t, db, "org-remove-owner", common.RoleCommonUser)
	target := seedTenantUser(t, db, "org-remove-target", common.RoleCommonUser)

	_, recorder := callTenantHandler(t, http.MethodPost, "/api/organization/", map[string]any{"name": "Cleanup Org"}, root.Id, CreateOrganization)
	var org model.Organization
	requireTenantAPISuccess(t, recorder, &org)
	_, recorder = callTenantHandler(t, http.MethodPost, "/api/organization/", map[string]any{"name": "Another Org"}, root.Id, CreateOrganization)
	var anotherOrg model.Organization
	requireTenantAPISuccess(t, recorder, &anotherOrg)
	orgParam := gin.Param{Key: "id", Value: strconv.Itoa(org.Id)}
	orgMembersTarget := "/api/organization/" + strconv.Itoa(org.Id) + "/members"
	_, recorder = callTenantHandler(t, http.MethodPost, orgMembersTarget, map[string]any{"user_id": owner.Id, "role": model.OrganizationRoleAdmin}, admin.Id, AddOrganizationMember, orgParam)
	requireTenantAPISuccess(t, recorder, nil)
	_, recorder = callTenantHandler(t, http.MethodPost, orgMembersTarget, map[string]any{"user_id": target.Id}, admin.Id, AddOrganizationMember, orgParam)
	requireTenantAPISuccess(t, recorder, nil)

	_, recorder = callTenantHandler(t, http.MethodPost, "/api/team/", map[string]any{"organization_id": org.Id, "name": "Cleanup Team"}, owner.Id, CreateTeam)
	var team tenantTeamPayload
	requireTenantAPISuccess(t, recorder, &team)
	teamParam := gin.Param{Key: "id", Value: strconv.Itoa(team.Id)}
	teamMembersTarget := "/api/team/" + strconv.Itoa(team.Id) + "/members"
	_, recorder = callTenantHandler(t, http.MethodDelete, orgMembersTarget+"/1", nil, admin.Id, DeleteOrganizationMember, orgParam, gin.Param{Key: "user_id", Value: strconv.Itoa(owner.Id)})
	requireTenantAPIFailure(t, recorder, http.StatusOK, "User owns teams in this organization, transfer ownership first")

	_, recorder = callTenantHandler(t, http.MethodPost, teamMembersTarget, map[string]any{"user_id": target.Id, "role": model.TeamRoleUser}, owner.Id, AddTeamMember, teamParam)
	requireTenantAPISuccess(t, recorder, nil)
	_, recorder = callTenantHandler(t, http.MethodPut, teamMembersTarget+"/"+strconv.Itoa(target.Id), map[string]any{"role": model.TeamRoleAdmin}, owner.Id, UpdateTeamMember, teamParam, gin.Param{Key: "user_id", Value: strconv.Itoa(target.Id)})
	requireTenantAPISuccess(t, recorder, nil)

	// target 创建的项目归其所有，移除组织成员前必须先转移项目拥有权。
	_, recorder = callTenantHandler(t, http.MethodPost, "/api/project/", map[string]any{"team_id": team.Id, "name": "Owned Project"}, target.Id, CreateProject)
	var ownedProject model.Project
	requireTenantAPISuccess(t, recorder, &ownedProject)
	targetRemovePath := orgMembersTarget + "/" + strconv.Itoa(target.Id)
	targetParam := gin.Param{Key: "user_id", Value: strconv.Itoa(target.Id)}
	_, recorder = callTenantHandler(t, http.MethodDelete, targetRemovePath, nil, admin.Id, DeleteOrganizationMember, orgParam, targetParam)
	requireTenantAPIFailure(t, recorder, http.StatusOK, "User owns projects in this organization, transfer ownership first")
	_, recorder = callTenantHandler(t, http.MethodDelete, "/api/project/"+strconv.Itoa(ownedProject.Id), nil, target.Id, DeleteProject, gin.Param{Key: "id", Value: strconv.Itoa(ownedProject.Id)})
	requireTenantAPISuccess(t, recorder, nil)

	_, recorder = callTenantHandler(t, http.MethodPost, "/api/project/", map[string]any{"team_id": team.Id, "name": "Cleanup Project"}, owner.Id, CreateProject)
	var project model.Project
	requireTenantAPISuccess(t, recorder, &project)
	projectParam := gin.Param{Key: "id", Value: strconv.Itoa(project.Id)}
	_, recorder = callTenantHandler(t, http.MethodPost, "/api/project/"+strconv.Itoa(project.Id)+"/members", map[string]any{"user_id": target.Id}, owner.Id, AddProjectMember, projectParam)
	requireTenantAPISuccess(t, recorder, nil)

	orgMember, err := model.GetOrganizationMember(org.Id, target.Id)
	require.NoError(t, err)
	teamMember, err := model.GetTeamMember(team.Id, target.Id)
	require.NoError(t, err)
	projectMember, err := model.GetProjectMember(project.Id, target.Id)
	require.NoError(t, err)

	_, err = model.TopupTenantQuota(model.TenantQuotaTargetOrganization, org.Id, 1000, root.Id, "test")
	require.NoError(t, err)
	_, err = model.AllocateTenantQuota(model.TenantQuotaTargetOrganization, org.Id, model.TenantQuotaTargetTeam, team.Id, 400, root.Id, "test")
	require.NoError(t, err)
	_, err = model.AllocateTenantQuota(model.TenantQuotaTargetOrganization, org.Id, model.TenantQuotaTargetOrganizationMember, orgMember.Id, 100, root.Id, "test")
	require.NoError(t, err)
	_, err = model.AllocateTenantQuota(model.TenantQuotaTargetTeam, team.Id, model.TenantQuotaTargetTeamMember, teamMember.Id, 100, owner.Id, "test")
	require.NoError(t, err)
	_, err = model.AllocateTenantQuota(model.TenantQuotaTargetTeam, team.Id, model.TenantQuotaTargetProject, project.Id, 100, owner.Id, "test")
	require.NoError(t, err)
	_, err = model.AllocateTenantQuota(model.TenantQuotaTargetProject, project.Id, model.TenantQuotaTargetProjectMember, projectMember.Id, 50, owner.Id, "test")
	require.NoError(t, err)

	orgToken := seedToken(t, db, target.Id, "remove-org-key", "remove-org-key-raw")
	require.NoError(t, db.Model(&model.Token{}).Where("id = ?", orgToken.Id).Updates(map[string]any{"organization_id": org.Id, "team_id": 0, "project_id": 0}).Error)
	teamToken := seedToken(t, db, target.Id, "remove-team-key", "remove-team-key-raw")
	require.NoError(t, db.Model(&model.Token{}).Where("id = ?", teamToken.Id).Updates(map[string]any{"organization_id": 0, "team_id": team.Id, "project_id": 0}).Error)
	projectToken := seedToken(t, db, target.Id, "remove-project-key", "remove-project-key-raw")
	require.NoError(t, db.Model(&model.Token{}).Where("id = ?", projectToken.Id).Updates(map[string]any{"organization_id": 0, "team_id": team.Id, "project_id": project.Id}).Error)
	serviceAccountToken := seedToken(t, db, 0, "remove-service-key", "remove-service-key-raw")
	require.NoError(t, db.Model(&model.Token{}).Where("id = ?", serviceAccountToken.Id).Updates(map[string]any{"organization_id": 0, "team_id": team.Id, "project_id": 0}).Error)
	ownerToken := seedToken(t, db, owner.Id, "remove-owner-key", "remove-owner-key-raw")
	require.NoError(t, db.Model(&model.Token{}).Where("id = ?", ownerToken.Id).Updates(map[string]any{"organization_id": 0, "team_id": team.Id, "project_id": 0}).Error)

	_, recorder = callTenantHandler(t, http.MethodDelete, targetRemovePath, nil, admin.Id, DeleteOrganizationMember, orgParam, targetParam)
	var removed struct {
		RemovedTokens int64 `json:"removed_tokens"`
	}
	requireTenantAPISuccess(t, recorder, &removed)
	assert.Equal(t, int64(3), removed.RemovedTokens)

	_, err = model.GetOrganizationMember(org.Id, target.Id)
	assert.ErrorIs(t, err, gorm.ErrRecordNotFound)
	_, err = model.GetTeamMember(team.Id, target.Id)
	assert.ErrorIs(t, err, gorm.ErrRecordNotFound)
	_, err = model.GetProjectMember(project.Id, target.Id)
	assert.ErrorIs(t, err, gorm.ErrRecordNotFound)

	for _, token := range []*model.Token{orgToken, teamToken, projectToken} {
		var stored model.Token
		require.NoError(t, db.Unscoped().First(&stored, token.Id).Error)
		assert.True(t, stored.DeletedAt.Valid)
		var active model.Token
		assert.ErrorIs(t, db.First(&active, token.Id).Error, gorm.ErrRecordNotFound)
	}
	for _, token := range []*model.Token{serviceAccountToken, ownerToken} {
		var stored model.Token
		require.NoError(t, db.First(&stored, token.Id).Error)
		assert.False(t, stored.DeletedAt.Valid)
	}

	orgQuota, orgQuotaOut, err := model.GetTenantQuotaBalance(model.TenantQuotaTargetOrganization, org.Id)
	require.NoError(t, err)
	assert.Equal(t, int64(600), orgQuota)
	assert.Equal(t, int64(400), orgQuotaOut)
	teamQuota, teamQuotaOut, err := model.GetTenantQuotaBalance(model.TenantQuotaTargetTeam, team.Id)
	require.NoError(t, err)
	assert.Equal(t, int64(300), teamQuota)
	assert.Equal(t, int64(100), teamQuotaOut)
	projectQuota, projectQuotaOut, err := model.GetTenantQuotaBalance(model.TenantQuotaTargetProject, project.Id)
	require.NoError(t, err)
	assert.Equal(t, int64(100), projectQuota)
	assert.Equal(t, int64(0), projectQuotaOut)

	// 移除后用户不再归属任何组织，可以加入其他组织。
	_, recorder = callTenantHandler(t, http.MethodPost, "/api/organization/"+strconv.Itoa(anotherOrg.Id)+"/members", map[string]any{"user_id": target.Id}, admin.Id, AddOrganizationMember, gin.Param{Key: "id", Value: strconv.Itoa(anotherOrg.Id)})
	requireTenantAPISuccess(t, recorder, nil)
}

func TestTenantSingleOrganizationReadsIgnoreStaleExtraMembership(t *testing.T) {
	db := setupTenantTestDB(t)
	root := seedTenantUser(t, db, "single-root", common.RoleRootUser)
	user := seedTenantUser(t, db, "single-user", common.RoleCommonUser)
	now := common.GetTimestamp()
	firstOrg := model.Organization{Name: "First", TenantPolicy: model.TenantPolicy{Status: model.TenantStatusEnabled, MaxBudget: -1}, CreatedAt: now, UpdatedAt: now}
	require.NoError(t, db.Create(&firstOrg).Error)
	secondOrg := model.Organization{Name: "Second", TenantPolicy: model.TenantPolicy{Status: model.TenantStatusEnabled, MaxBudget: -1}, CreatedAt: now, UpdatedAt: now}
	require.NoError(t, db.Create(&secondOrg).Error)
	require.NoError(t, db.Create(&model.OrganizationMember{OrganizationId: firstOrg.Id, UserId: user.Id, Role: model.OrganizationRoleMember, Quota: 30, QuotaOut: 5, CreatedAt: now}).Error)
	require.NoError(t, db.Create(&model.OrganizationMember{OrganizationId: secondOrg.Id, UserId: user.Id, Role: model.OrganizationRoleAdmin, Quota: 80, QuotaOut: 10, CreatedAt: now}).Error)

	ids, all, err := model.VisibleOrganizationIds(user.Id)
	require.NoError(t, err)
	assert.False(t, all)
	assert.Equal(t, []int{firstOrg.Id}, ids)

	quotas, err := model.ListUserTenantQuotas(user.Id)
	require.NoError(t, err)
	require.Len(t, quotas, 1)
	assert.Equal(t, firstOrg.Id, quotas[0].ResourceId)
	assert.Equal(t, int64(30), quotas[0].Quota)

	ctx, recorder := newAuthenticatedContext(t, http.MethodGet, "/api/user/self", nil, user.Id)
	ctx.Set("role", user.Role)
	GetSelf(ctx)
	var payload struct {
		Organization *tenantSelfOrganizationPayload `json:"organization"`
		TenantQuotas []model.UserTenantQuota        `json:"tenant_quotas"`
	}
	requireTenantAPISuccess(t, recorder, &payload)
	require.NotNil(t, payload.Organization)
	assert.Equal(t, firstOrg.Id, payload.Organization.Id)
	require.Len(t, payload.TenantQuotas, 1)
	assert.Equal(t, firstOrg.Id, payload.TenantQuotas[0].ResourceId)

	err = model.CreateOrganizationMember(&model.OrganizationMember{OrganizationId: secondOrg.Id, UserId: root.Id, Role: model.OrganizationRoleMember, CreatedAt: now}, -1)
	require.NoError(t, err)
	err = model.CreateOrganizationMember(&model.OrganizationMember{OrganizationId: firstOrg.Id, UserId: root.Id, Role: model.OrganizationRoleMember, CreatedAt: now}, -1)
	assert.ErrorIs(t, err, model.ErrUserBelongsToAnotherOrganization)

	// 已删除的组织不能再添加成员，避免留下指向已删除组织的成员记录。
	deletedOrg := model.Organization{Name: "Deleted", TenantPolicy: model.TenantPolicy{Status: model.TenantStatusEnabled, MaxBudget: -1}, CreatedAt: now, UpdatedAt: now}
	require.NoError(t, db.Create(&deletedOrg).Error)
	require.NoError(t, model.DeleteOrganization(deletedOrg.Id))
	newcomer := seedTenantUser(t, db, "single-newcomer", common.RoleCommonUser)
	err = model.CreateOrganizationMember(&model.OrganizationMember{OrganizationId: deletedOrg.Id, UserId: newcomer.Id, Role: model.OrganizationRoleMember, CreatedAt: now}, -1)
	assert.ErrorIs(t, err, gorm.ErrRecordNotFound)
}

type tenantSelfOrganizationPayload struct {
	Id          int    `json:"id"`
	Name        string `json:"name"`
	DisplayName string `json:"display_name"`
	Role        string `json:"role"`
}

func TestTenantSelfOrganizationSummary(t *testing.T) {
	db := setupTenantTestDB(t)
	root := seedTenantUser(t, db, "tenant-self-root", common.RoleRootUser)
	member := seedTenantUser(t, db, "tenant-self-member", common.RoleCommonUser)
	orgAdmin := seedTenantUser(t, db, "tenant-self-org-admin", common.RoleCommonUser)
	outsider := seedTenantUser(t, db, "tenant-self-outsider", common.RoleCommonUser)
	now := common.GetTimestamp()

	org := model.Organization{
		Name:        "acme",
		DisplayName: "Acme Inc",
		TenantPolicy: model.TenantPolicy{
			Status:    model.TenantStatusEnabled,
			MaxBudget: -1,
		},
		CreatedBy: root.Id,
		CreatedAt: now,
		UpdatedAt: now,
	}
	require.NoError(t, db.Create(&org).Error)
	require.NoError(t, db.Create(&model.OrganizationMember{
		OrganizationId: org.Id,
		UserId:         member.Id,
		Role:           model.OrganizationRoleMember,
		CreatedAt:      now,
	}).Error)
	require.NoError(t, db.Create(&model.OrganizationMember{
		OrganizationId: org.Id,
		UserId:         orgAdmin.Id,
		Role:           model.OrganizationRoleAdmin,
		CreatedAt:      now,
	}).Error)

	teamA := model.Team{
		OrganizationId: org.Id,
		Name:           "acme-core",
		DisplayName:    "Acme Core",
		OwnerId:        orgAdmin.Id,
		TenantPolicy:   model.TenantPolicy{Status: model.TenantStatusEnabled, MaxBudget: -1},
		CreatedBy:      orgAdmin.Id,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	require.NoError(t, db.Create(&teamA).Error)
	teamB := model.Team{
		OrganizationId: org.Id,
		Name:           "acme-lab",
		DisplayName:    "Acme Lab",
		OwnerId:        member.Id,
		TenantPolicy:   model.TenantPolicy{Status: model.TenantStatusEnabled, MaxBudget: -1},
		CreatedBy:      member.Id,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	require.NoError(t, db.Create(&teamB).Error)
	require.NoError(t, db.Create(&model.TeamMember{TeamId: teamB.Id, UserId: orgAdmin.Id, Role: model.TeamRoleAdmin, MaxBudgetInTeam: -1, CreatedAt: now}).Error)
	deletedTeam := model.Team{
		OrganizationId: org.Id,
		Name:           "acme-gone",
		OwnerId:        outsider.Id,
		TenantPolicy:   model.TenantPolicy{Status: model.TenantStatusEnabled, MaxBudget: -1},
		CreatedBy:      outsider.Id,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	require.NoError(t, db.Create(&deletedTeam).Error)
	require.NoError(t, db.Delete(&deletedTeam).Error)

	projectA := model.Project{
		TeamId:       teamA.Id,
		Name:         "acme-web",
		DisplayName:  "Acme Web",
		OwnerId:      orgAdmin.Id,
		TenantPolicy: model.TenantPolicy{Status: model.TenantStatusEnabled, MaxBudget: -1},
		CreatedBy:    orgAdmin.Id,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	require.NoError(t, db.Create(&projectA).Error)
	projectB := model.Project{
		TeamId:       teamB.Id,
		Name:         "acme-mobile",
		DisplayName:  "Acme Mobile",
		OwnerId:      member.Id,
		TenantPolicy: model.TenantPolicy{Status: model.TenantStatusEnabled, MaxBudget: -1},
		CreatedBy:    member.Id,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	require.NoError(t, db.Create(&projectB).Error)
	require.NoError(t, db.Create(&model.ProjectMember{ProjectId: projectB.Id, UserId: orgAdmin.Id, Role: model.ProjectRoleAdmin, MaxBudget: -1, CreatedAt: now}).Error)
	deletedProject := model.Project{
		TeamId:       teamA.Id,
		Name:         "acme-gone",
		OwnerId:      outsider.Id,
		TenantPolicy: model.TenantPolicy{Status: model.TenantStatusEnabled, MaxBudget: -1},
		CreatedBy:    outsider.Id,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	require.NoError(t, db.Create(&deletedProject).Error)
	require.NoError(t, db.Delete(&deletedProject).Error)

	loadSelf := func(user *model.User) (*tenantSelfOrganizationPayload, []model.UserTenantRole) {
		t.Helper()
		ctx, recorder := newAuthenticatedContext(t, http.MethodGet, "/api/user/self", nil, user.Id)
		ctx.Set("role", user.Role)
		GetSelf(ctx)
		var payload struct {
			Organization *tenantSelfOrganizationPayload `json:"organization"`
			Roles        []model.UserTenantRole         `json:"roles"`
		}
		requireTenantAPISuccess(t, recorder, &payload)
		return payload.Organization, payload.Roles
	}

	memberOrg, memberRoles := loadSelf(member)
	require.Equal(t, &tenantSelfOrganizationPayload{
		Id:          org.Id,
		Name:        "acme",
		DisplayName: "Acme Inc",
		Role:        model.OrganizationRoleMember,
	}, memberOrg)
	require.Equal(t, []model.UserTenantRole{
		{Role: model.TenantRoleTeamOwner, Scope: model.TenantRoleScopeTeam, ResourceId: teamB.Id, Name: "acme-lab", DisplayName: "Acme Lab"},
		{Role: model.TenantRoleProjectOwner, Scope: model.TenantRoleScopeProject, ResourceId: projectB.Id, Name: "acme-mobile", DisplayName: "Acme Mobile"},
	}, memberRoles)

	orgAdminOrg, orgAdminRoles := loadSelf(orgAdmin)
	require.NotNil(t, orgAdminOrg)
	assert.Equal(t, org.Id, orgAdminOrg.Id)
	assert.Equal(t, model.OrganizationRoleAdmin, orgAdminOrg.Role)
	require.Equal(t, []model.UserTenantRole{
		{Role: model.TenantRoleOrganizationAdmin, Scope: model.TenantRoleScopeOrganization, ResourceId: org.Id, Name: "acme", DisplayName: "Acme Inc"},
		{Role: model.TenantRoleTeamOwner, Scope: model.TenantRoleScopeTeam, ResourceId: teamA.Id, Name: "acme-core", DisplayName: "Acme Core"},
		{Role: model.TenantRoleTeamAdmin, Scope: model.TenantRoleScopeTeam, ResourceId: teamB.Id, Name: "acme-lab", DisplayName: "Acme Lab"},
		{Role: model.TenantRoleProjectOwner, Scope: model.TenantRoleScopeProject, ResourceId: projectA.Id, Name: "acme-web", DisplayName: "Acme Web"},
		{Role: model.TenantRoleProjectAdmin, Scope: model.TenantRoleScopeProject, ResourceId: projectB.Id, Name: "acme-mobile", DisplayName: "Acme Mobile"},
	}, orgAdminRoles)

	outsiderOrg, outsiderRoles := loadSelf(outsider)
	assert.Nil(t, outsiderOrg)
	assert.Empty(t, outsiderRoles)
}

func TestTenantSelfQuotaBalances(t *testing.T) {
	db := setupTenantTestDB(t)
	member := seedTenantUser(t, db, "tenant-quota-self", common.RoleCommonUser)
	outsider := seedTenantUser(t, db, "tenant-quota-outsider", common.RoleCommonUser)
	now := common.GetTimestamp()

	org := model.Organization{
		Name:        "acme",
		DisplayName: "Acme Inc",
		TenantPolicy: model.TenantPolicy{
			Status:    model.TenantStatusEnabled,
			MaxBudget: -1,
		},
		CreatedAt: now,
		UpdatedAt: now,
	}
	require.NoError(t, db.Create(&org).Error)
	orgMember := model.OrganizationMember{
		OrganizationId: org.Id,
		UserId:         member.Id,
		Role:           model.OrganizationRoleMember,
		Quota:          300,
		QuotaOut:       40,
		CreatedAt:      now,
	}
	require.NoError(t, db.Create(&orgMember).Error)

	team := model.Team{
		OrganizationId: org.Id,
		Name:           "acme-core",
		DisplayName:    "Acme Core",
		OwnerId:        member.Id,
		TenantPolicy:   model.TenantPolicy{Status: model.TenantStatusEnabled, MaxBudget: -1},
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	require.NoError(t, db.Create(&team).Error)
	teamMember := model.TeamMember{
		TeamId:          team.Id,
		UserId:          member.Id,
		Role:            model.TeamRoleAdmin,
		MaxBudgetInTeam: -1,
		Quota:           200,
		QuotaOut:        10,
		CreatedAt:       now,
	}
	require.NoError(t, db.Create(&teamMember).Error)

	project := model.Project{
		TeamId:       team.Id,
		Name:         "acme-web",
		DisplayName:  "Acme Web",
		OwnerId:      member.Id,
		TenantPolicy: model.TenantPolicy{Status: model.TenantStatusEnabled, MaxBudget: -1},
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	require.NoError(t, db.Create(&project).Error)
	projectMember := model.ProjectMember{
		ProjectId: project.Id,
		UserId:    member.Id,
		Role:      model.ProjectRoleAdmin,
		MaxBudget: -1,
		Quota:     100,
		QuotaOut:  25,
		CreatedAt: now,
	}
	require.NoError(t, db.Create(&projectMember).Error)

	// A membership left on a soft-deleted team must not be reported.
	deletedTeam := model.Team{
		Name:         "acme-gone",
		TenantPolicy: model.TenantPolicy{Status: model.TenantStatusEnabled, MaxBudget: -1},
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	require.NoError(t, db.Create(&deletedTeam).Error)
	require.NoError(t, db.Create(&model.TeamMember{
		TeamId:    deletedTeam.Id,
		UserId:    member.Id,
		Role:      model.TeamRoleUser,
		Quota:     999,
		CreatedAt: now,
	}).Error)
	require.NoError(t, db.Delete(&deletedTeam).Error)

	loadSelf := func(user *model.User) []model.UserTenantQuota {
		t.Helper()
		ctx, recorder := newAuthenticatedContext(t, http.MethodGet, "/api/user/self", nil, user.Id)
		ctx.Set("role", user.Role)
		GetSelf(ctx)
		var payload struct {
			TenantQuotas []model.UserTenantQuota `json:"tenant_quotas"`
		}
		requireTenantAPISuccess(t, recorder, &payload)
		return payload.TenantQuotas
	}

	require.Equal(t, []model.UserTenantQuota{
		{
			Scope:       model.TenantRoleScopeOrganization,
			ResourceId:  org.Id,
			MemberId:    orgMember.Id,
			Name:        "acme",
			DisplayName: "Acme Inc",
			Role:        model.OrganizationRoleMember,
			Quota:       300,
			QuotaOut:    40,
		},
		{
			Scope:                   model.TenantRoleScopeTeam,
			ResourceId:              team.Id,
			MemberId:                teamMember.Id,
			Name:                    "acme-core",
			DisplayName:             "Acme Core",
			Role:                    model.TeamRoleAdmin,
			Quota:                   200,
			QuotaOut:                10,
			OrganizationId:          org.Id,
			OrganizationName:        "acme",
			OrganizationDisplayName: "Acme Inc",
		},
		{
			Scope:                   model.TenantRoleScopeProject,
			ResourceId:              project.Id,
			MemberId:                projectMember.Id,
			Name:                    "acme-web",
			DisplayName:             "Acme Web",
			Role:                    model.ProjectRoleAdmin,
			Quota:                   100,
			QuotaOut:                25,
			OrganizationId:          org.Id,
			OrganizationName:        "acme",
			OrganizationDisplayName: "Acme Inc",
			TeamId:                  team.Id,
			TeamName:                "acme-core",
			TeamDisplayName:         "Acme Core",
		},
	}, loadSelf(member))

	assert.Empty(t, loadSelf(outsider))
}

func TestTenantTeamHierarchyAndMembers(t *testing.T) {
	db := setupTenantTestDB(t)
	admin := seedTenantUser(t, db, "tenant-team-admin", common.RoleAdminUser)
	root := seedTenantUser(t, db, "tenant-team-root", common.RoleRootUser)
	orgAdmin := seedTenantUser(t, db, "tenant-team-org-owner", common.RoleCommonUser)
	orgMember := seedTenantUser(t, db, "tenant-team-org-member", common.RoleCommonUser)
	teamAdmin := seedTenantUser(t, db, "tenant-team-lead", common.RoleCommonUser)
	teamUser := seedTenantUser(t, db, "tenant-team-user", common.RoleCommonUser)
	outsider := seedTenantUser(t, db, "tenant-team-outsider", common.RoleCommonUser)

	_, recorder := callTenantHandler(t, http.MethodPost, "/api/organization/", map[string]any{
		"name":       "Acme",
		"max_budget": 1000,
		"models":     []string{"gpt-4o", "gpt-4o-mini"},
	}, root.Id, CreateOrganization)
	var org model.Organization
	requireTenantAPISuccess(t, recorder, &org)
	require.NoError(t, db.Create(&model.OrganizationMember{OrganizationId: org.Id, UserId: orgAdmin.Id, Role: model.OrganizationRoleAdmin, CreatedAt: common.GetTimestamp()}).Error)
	require.NoError(t, db.Create(&model.OrganizationMember{OrganizationId: org.Id, UserId: orgMember.Id, Role: model.OrganizationRoleMember, CreatedAt: common.GetTimestamp()}).Error)

	// 组织下的每个成员都可以在所属组织下创建自己的团队，创建者成为团队拥有者与团队管理员。
	_, recorder = callTenantHandler(t, http.MethodPost, "/api/team/", map[string]any{"organization_id": org.Id, "name": "Member Team"}, orgMember.Id, CreateTeam)
	var memberTeam tenantTeamPayload
	requireTenantAPISuccess(t, recorder, &memberTeam)
	assert.Equal(t, org.Id, memberTeam.OrganizationId)
	assert.Equal(t, orgMember.Id, memberTeam.OwnerId)
	assert.Equal(t, orgMember.Id, memberTeam.CreatedBy)
	assert.Equal(t, model.TenantRoleTeamOwner, memberTeam.MyRole)
	storedMemberTeam := model.Team{}
	require.NoError(t, db.First(&storedMemberTeam, memberTeam.Id).Error)
	assert.Equal(t, org.Id, storedMemberTeam.OrganizationId)
	assert.Equal(t, orgMember.Id, storedMemberTeam.OwnerId)
	assert.Equal(t, orgMember.Id, storedMemberTeam.CreatedBy)
	var memberOwner model.TeamMember
	require.NoError(t, db.Where("team_id = ? AND user_id = ?", memberTeam.Id, orgMember.Id).First(&memberOwner).Error)
	assert.Equal(t, model.TeamRoleAdmin, memberOwner.Role)
	_, recorder = callTenantHandler(t, http.MethodPost, "/api/team/", map[string]any{"organization_id": org.Id, "name": "Denied"}, outsider.Id, CreateTeam)
	requireTenantAPIFailure(t, recorder, http.StatusForbidden, "Permission denied")
	_, recorder = callTenantHandler(t, http.MethodPost, "/api/team/", map[string]any{"organization_id": 99999, "name": "Missing"}, admin.Id, CreateTeam)
	requireTenantAPIFailure(t, recorder, http.StatusNotFound, "Organization not found")
	// 未加入任何组织的非全局管理员可以创建不归属任何组织的团队。
	_, recorder = callTenantHandler(t, http.MethodPost, "/api/team/", map[string]any{"name": "Loose"}, outsider.Id, CreateTeam)
	var looseTeam tenantTeamPayload
	requireTenantAPISuccess(t, recorder, &looseTeam)
	assert.Equal(t, 0, looseTeam.OrganizationId)
	assert.Empty(t, looseTeam.OrganizationName)
	assert.Equal(t, outsider.Id, looseTeam.OwnerId)
	assert.Equal(t, outsider.Id, looseTeam.CreatedBy)

	_, recorder = callTenantHandler(t, http.MethodPost, "/api/team/", map[string]any{
		"organization_id":    org.Id,
		"name":               " Core ",
		"display_name":       "Core Team",
		"max_budget":         500,
		"model_rpm_limits":   map[string]any{"gpt-4o": 15},
		"model_tpm_limits":   map[string]any{"gpt-4o": 1500},
		"models":             []string{"gpt-4o"},
		"team_member_budget": 100,
		"custom_params":      map[string]any{"team": "core"},
	}, orgAdmin.Id, CreateTeam)
	var core tenantTeamPayload
	requireTenantAPISuccess(t, recorder, &core)
	assert.Equal(t, org.Id, core.OrganizationId)
	assert.Equal(t, "Acme", core.OrganizationName)
	assert.Equal(t, "Core", core.Name)
	assert.Equal(t, "Core Team", core.DisplayName)
	assert.Equal(t, model.TenantStatusEnabled, core.Status)
	assert.Equal(t, int64(500), core.MaxBudget)
	assert.Equal(t, int64(100), core.TeamMemberBudget)
	assert.Equal(t, model.ModelLimitMap{"gpt-4o": 15}, core.ModelRpmLimits)
	assert.Equal(t, model.ModelLimitMap{"gpt-4o": 1500}, core.ModelTpmLimits)
	assert.Equal(t, model.StringList{"gpt-4o"}, core.Models)
	assert.Equal(t, "core", core.CustomParams["team"])
	assert.Equal(t, orgAdmin.Id, core.CreatedBy)
	assert.Equal(t, model.TenantRoleOrganizationAdmin, core.MyRole)
	var storedTeam model.Team
	require.NoError(t, db.First(&storedTeam, core.Id).Error)
	assert.Equal(t, "Core", storedTeam.Name)
	assert.Equal(t, int64(500), storedTeam.MaxBudget)
	assert.Equal(t, int64(100), storedTeam.TeamMemberBudget)
	assert.Equal(t, model.ModelLimitMap{"gpt-4o": 15}, storedTeam.ModelRpmLimits)
	assert.Equal(t, model.ModelLimitMap{"gpt-4o": 1500}, storedTeam.ModelTpmLimits)
	assert.Equal(t, model.StringList{"gpt-4o"}, storedTeam.Models)
	assert.Equal(t, "core", storedTeam.CustomParams["team"])

	_, recorder = callTenantHandler(t, http.MethodPost, "/api/team/", map[string]any{
		"organization_id":    org.Id,
		"name":               "ZeroTeam",
		"team_member_budget": 0,
		"max_budget":         10,
		"status":             0,
	}, admin.Id, CreateTeam)
	var zeroTeam tenantTeamPayload
	requireTenantAPISuccess(t, recorder, &zeroTeam)
	assert.Equal(t, model.TenantStatusBlocked, zeroTeam.Status)
	assert.Equal(t, int64(10), zeroTeam.MaxBudget)
	assert.Equal(t, int64(0), zeroTeam.TeamMemberBudget)
	storedTeam = model.Team{}
	require.NoError(t, db.First(&storedTeam, zeroTeam.Id).Error)
	assert.Equal(t, model.TenantStatusBlocked, storedTeam.Status)
	assert.Equal(t, int64(10), storedTeam.MaxBudget)
	assert.Equal(t, int64(0), storedTeam.TeamMemberBudget)

	for _, tc := range []struct {
		name string
		body map[string]any
		want string
	}{
		{name: "empty name", body: map[string]any{"organization_id": org.Id, "name": "   "}, want: "Name is required"},
		{name: "models not subset", body: map[string]any{"organization_id": org.Id, "name": "Valid", "models": []string{"claude-3"}}, want: "Models must be a subset of the parent model whitelist"},
		{name: "budget over parent", body: map[string]any{"organization_id": org.Id, "name": "Valid", "max_budget": 1001}, want: "Budget cannot exceed the parent budget"},
		{name: "member budget over team", body: map[string]any{"organization_id": org.Id, "name": "Valid", "max_budget": 500, "team_member_budget": 501}, want: "Team member budget cannot exceed the team budget"},
		{name: "member budget over org", body: map[string]any{"organization_id": org.Id, "name": "Valid", "team_member_budget": 1001}, want: "Budget cannot exceed the parent budget"},
		{name: "negative member budget", body: map[string]any{"organization_id": org.Id, "name": "Valid", "team_member_budget": -2}, want: "Budget must be -1 or greater"},
		{name: "negative model rpm", body: map[string]any{"organization_id": org.Id, "name": "Valid", "model_rpm_limits": map[string]any{"gpt-4o": -1}}, want: "Model limits cannot be negative"},
		{name: "negative model tpm", body: map[string]any{"organization_id": org.Id, "name": "Valid", "model_tpm_limits": map[string]any{"gpt-4o": -1}}, want: "Model limits cannot be negative"},
		{name: "bad status", body: map[string]any{"organization_id": org.Id, "name": "Valid", "status": 3}, want: "Invalid status"},
	} {
		t.Run("create team validation/"+tc.name, func(t *testing.T) {
			_, rec := callTenantHandler(t, http.MethodPost, "/api/team/", tc.body, admin.Id, CreateTeam)
			requireTenantAPIFailure(t, rec, http.StatusOK, tc.want)
		})
	}

	_, recorder = callTenantHandler(t, http.MethodPost, "/api/team/", map[string]any{"name": "  Solo  "}, admin.Id, CreateTeam)
	var solo tenantTeamPayload
	requireTenantAPISuccess(t, recorder, &solo)
	assert.Equal(t, 0, solo.OrganizationId)
	assert.Equal(t, "Solo", solo.Name)
	assert.Equal(t, model.TenantStatusEnabled, solo.Status)
	assert.Equal(t, int64(-1), solo.MaxBudget)
	assert.Equal(t, int64(-1), solo.TeamMemberBudget)
	assert.Empty(t, solo.OrganizationName)
	storedTeam = model.Team{}
	require.NoError(t, db.First(&storedTeam, solo.Id).Error)
	assert.Equal(t, 0, storedTeam.OrganizationId)
	assert.Equal(t, int64(-1), storedTeam.MaxBudget)
	assert.Equal(t, int64(-1), storedTeam.TeamMemberBudget)

	coreParam := gin.Param{Key: "id", Value: strconv.Itoa(core.Id)}
	_, recorder = callTenantHandler(t, http.MethodPost, "/api/team/1/members", map[string]any{"user_id": teamAdmin.Id, "role": model.TeamRoleAdmin}, teamUser.Id, AddTeamMember, coreParam)
	requireTenantAPIFailure(t, recorder, http.StatusNotFound, "Team not found")
	_, recorder = callTenantHandler(t, http.MethodPost, "/api/team/1/members", map[string]any{"user_id": teamAdmin.Id, "role": model.TeamRoleAdmin}, outsider.Id, AddTeamMember, coreParam)
	requireTenantAPIFailure(t, recorder, http.StatusNotFound, "Team not found")

	_, recorder = callTenantHandler(t, http.MethodPost, "/api/team/1/members", map[string]any{
		"user_id": teamAdmin.Id,
		"role":    model.TeamRoleAdmin,
	}, orgAdmin.Id, AddTeamMember, coreParam)
	var addedLead model.TeamMember
	requireTenantAPISuccess(t, recorder, &addedLead)
	assert.Equal(t, model.TeamRoleAdmin, addedLead.Role)
	assert.Equal(t, int64(-1), addedLead.MaxBudgetInTeam)

	for _, tc := range []struct {
		name string
		body map[string]any
		want string
	}{
		{name: "invalid role", body: map[string]any{"user_id": outsider.Id, "role": "owner"}, want: "Invalid role"},
		{name: "missing user", body: map[string]any{"user_id": 99999, "role": model.TeamRoleUser}, want: "User not found"},
		{name: "budget over team", body: map[string]any{"user_id": outsider.Id, "max_budget_in_team": 501}, want: "Team member budget cannot exceed the team budget"},
		{name: "negative budget", body: map[string]any{"user_id": outsider.Id, "max_budget_in_team": -2}, want: "Budget must be -1 or greater"},
	} {
		t.Run("add team member validation/"+tc.name, func(t *testing.T) {
			_, rec := callTenantHandler(t, http.MethodPost, "/api/team/1/members", tc.body, teamAdmin.Id, AddTeamMember, coreParam)
			requireTenantAPIFailure(t, rec, http.StatusOK, tc.want)
		})
	}

	_, recorder = callTenantHandler(t, http.MethodPost, "/api/team/1/members", map[string]any{
		"user_id":            teamUser.Id,
		"max_budget_in_team": 0,
	}, teamAdmin.Id, AddTeamMember, coreParam)
	var addedMember model.TeamMember
	requireTenantAPISuccess(t, recorder, &addedMember)
	assert.Equal(t, model.TeamRoleUser, addedMember.Role)
	assert.Equal(t, int64(0), addedMember.MaxBudgetInTeam)
	var storedMember model.TeamMember
	require.NoError(t, db.First(&storedMember, addedMember.Id).Error)
	assert.Equal(t, model.TeamRoleUser, storedMember.Role)
	assert.Equal(t, int64(0), storedMember.MaxBudgetInTeam)

	_, recorder = callTenantHandler(t, http.MethodPost, "/api/team/1/members", map[string]any{"user_id": teamUser.Id, "role": model.TeamRoleUser}, orgAdmin.Id, AddTeamMember, coreParam)
	requireTenantAPIFailure(t, recorder, http.StatusOK, "User is already a member")

	_, recorder = callTenantHandler(t, http.MethodGet, "/api/team/1/members", nil, outsider.Id, GetTeamMembers, coreParam)
	requireTenantAPIFailure(t, recorder, http.StatusNotFound, "Team not found")
	_, recorder = callTenantHandler(t, http.MethodGet, "/api/team/1/members", nil, teamUser.Id, GetTeamMembers, coreParam)
	var teamMembers []tenantTeamMemberPayload
	requireTenantAPISuccess(t, recorder, &teamMembers)
	// 团队创建者自动成为团队管理员并出现在成员列表中。
	require.Len(t, teamMembers, 3)
	memberByUser := make(map[int]tenantTeamMemberPayload, len(teamMembers))
	for _, member := range teamMembers {
		require.NotNil(t, member.User)
		memberByUser[member.UserId] = member
	}
	require.Contains(t, memberByUser, orgAdmin.Id)
	require.Contains(t, memberByUser, teamAdmin.Id)
	require.Contains(t, memberByUser, teamUser.Id)
	assert.Equal(t, orgAdmin.Username, memberByUser[orgAdmin.Id].User.Username)
	assert.Equal(t, model.TeamRoleAdmin, memberByUser[orgAdmin.Id].Role)
	assert.Equal(t, teamAdmin.Username, memberByUser[teamAdmin.Id].User.Username)
	assert.Equal(t, model.TeamRoleAdmin, memberByUser[teamAdmin.Id].Role)
	assert.Equal(t, model.TeamRoleUser, memberByUser[teamUser.Id].Role)

	updateTarget := "/api/team/" + strconv.Itoa(core.Id) + "/members/" + strconv.Itoa(teamUser.Id)
	_, recorder = callTenantHandler(t, http.MethodPut, updateTarget, map[string]any{"role": model.TeamRoleUser}, teamAdmin.Id, UpdateTeamMember, coreParam, gin.Param{Key: "user_id", Value: "abc"})
	requireTenantAPIFailure(t, recorder, http.StatusBadRequest, "Invalid parameters")
	_, recorder = callTenantHandler(t, http.MethodPut, updateTarget, map[string]any{"role": model.TeamRoleUser}, teamAdmin.Id, UpdateTeamMember, coreParam, gin.Param{Key: "user_id", Value: "99999"})
	requireTenantAPIFailure(t, recorder, http.StatusNotFound, "Member not found")
	teamUserParam := gin.Param{Key: "user_id", Value: strconv.Itoa(teamUser.Id)}
	_, recorder = callTenantHandler(t, http.MethodPut, updateTarget, map[string]any{"role": "boss"}, teamAdmin.Id, UpdateTeamMember, coreParam, teamUserParam)
	requireTenantAPIFailure(t, recorder, http.StatusOK, "Invalid role")
	_, recorder = callTenantHandler(t, http.MethodPut, updateTarget, map[string]any{"max_budget_in_team": 600}, teamAdmin.Id, UpdateTeamMember, coreParam, teamUserParam)
	requireTenantAPIFailure(t, recorder, http.StatusOK, "Team member budget cannot exceed the team budget")
	_, recorder = callTenantHandler(t, http.MethodPut, updateTarget, map[string]any{"max_budget_in_team": -2}, teamAdmin.Id, UpdateTeamMember, coreParam, teamUserParam)
	requireTenantAPIFailure(t, recorder, http.StatusOK, "Budget must be -1 or greater")
	_, recorder = callTenantHandler(t, http.MethodPut, updateTarget, map[string]any{"role": model.TeamRoleAdmin}, teamUser.Id, UpdateTeamMember, coreParam, teamUserParam)
	requireTenantAPIFailure(t, recorder, http.StatusForbidden, "Permission denied")
	_, recorder = callTenantHandler(t, http.MethodPut, updateTarget, map[string]any{
		"role":               model.TeamRoleUser,
		"max_budget_in_team": 60,
	}, teamAdmin.Id, UpdateTeamMember, coreParam, teamUserParam)
	var updatedMember model.TeamMember
	requireTenantAPISuccess(t, recorder, &updatedMember)
	assert.Equal(t, model.TeamRoleUser, updatedMember.Role)
	assert.Equal(t, int64(60), updatedMember.MaxBudgetInTeam)
	storedMember = model.TeamMember{}
	require.NoError(t, db.First(&storedMember, addedMember.Id).Error)
	assert.Equal(t, int64(60), storedMember.MaxBudgetInTeam)

	teamTarget := "/api/team/" + strconv.Itoa(core.Id)
	_, recorder = callTenantHandler(t, http.MethodPut, teamTarget, map[string]any{"remark": "x"}, teamUser.Id, UpdateTeam, coreParam)
	requireTenantAPIFailure(t, recorder, http.StatusForbidden, "Permission denied")
	_, recorder = callTenantHandler(t, http.MethodPut, teamTarget, map[string]any{"remark": "x"}, outsider.Id, UpdateTeam, coreParam)
	requireTenantAPIFailure(t, recorder, http.StatusNotFound, "Team not found")
	for _, tc := range []struct {
		name string
		body map[string]any
	}{
		{name: "name", body: map[string]any{"name": "Core Two"}},
		{name: "display name", body: map[string]any{"display_name": "Other"}},
		{name: "member budget", body: map[string]any{"team_member_budget": 150}},
		{name: "organization", body: map[string]any{"organization_id": solo.Id}},
		{name: "max budget", body: map[string]any{"max_budget": 400}},
		{name: "models", body: map[string]any{"models": []string{"gpt-4o-mini"}}},
		{name: "model rpm limits", body: map[string]any{"model_rpm_limits": map[string]any{"gpt-4o": 5}}},
		{name: "model tpm limits", body: map[string]any{"model_tpm_limits": map[string]any{"gpt-4o": 500}}},
	} {
		t.Run("team admin restricted/"+tc.name, func(t *testing.T) {
			_, rec := callTenantHandler(t, http.MethodPut, teamTarget, tc.body, teamAdmin.Id, UpdateTeam, coreParam)
			requireTenantAPIFailure(t, rec, http.StatusForbidden, "Permission denied")
		})
	}

	_, recorder = callTenantHandler(t, http.MethodPut, teamTarget, map[string]any{
		"name":                    "Core",
		"display_name":            "Core Team",
		"team_member_budget":      100,
		"max_budget":              500,
		"custom_params":           map[string]any{"team": "core-2"},
		"own_model_custom_params": map[string]any{"gpt-4o": map[string]any{"tier": "team-own"}},
		"remark":                  "team admin remark",
	}, teamAdmin.Id, UpdateTeam, coreParam)
	var teamResp tenantTeamPayload
	requireTenantAPISuccess(t, recorder, &teamResp)
	assert.Equal(t, "core-2", teamResp.CustomParams["team"])
	assert.Equal(t, map[string]any{"tier": "team-own"}, teamResp.OwnModelCustomParams["gpt-4o"])
	assert.Equal(t, "team admin remark", teamResp.Remark)
	storedTeam = model.Team{}
	require.NoError(t, db.First(&storedTeam, core.Id).Error)
	assert.Equal(t, "core-2", storedTeam.CustomParams["team"])
	assert.Equal(t, map[string]any{"tier": "team-own"}, storedTeam.OwnModelCustomParams["gpt-4o"])
	assert.Equal(t, "team admin remark", storedTeam.Remark)
	assert.Equal(t, int64(500), storedTeam.MaxBudget)
	assert.Equal(t, model.StringList{"gpt-4o"}, storedTeam.Models)

	_, recorder = callTenantHandler(t, http.MethodPut, teamTarget, map[string]any{"organization_id": solo.Id}, orgAdmin.Id, UpdateTeam, coreParam)
	requireTenantAPIFailure(t, recorder, http.StatusOK, "Team organization cannot be changed")
	for _, tc := range []struct {
		name string
		body map[string]any
		want string
	}{
		{name: "budget over parent", body: map[string]any{"max_budget": 1001}, want: "Budget cannot exceed the parent budget"},
		{name: "models not subset", body: map[string]any{"models": []string{"claude-3"}}, want: "Models must be a subset of the parent model whitelist"},
		{name: "member budget over team", body: map[string]any{"max_budget": 400, "team_member_budget": 450}, want: "Team member budget cannot exceed the team budget"},
		{name: "negative model rpm", body: map[string]any{"model_rpm_limits": map[string]any{"gpt-4o": -1}}, want: "Model limits cannot be negative"},
		{name: "negative model tpm", body: map[string]any{"model_tpm_limits": map[string]any{"gpt-4o": -1}}, want: "Model limits cannot be negative"},
		{name: "name too long", body: map[string]any{"name": strings.Repeat("a", 65)}, want: "Name is too long"},
		{name: "display too long", body: map[string]any{"display_name": strings.Repeat("a", 129)}, want: "Display name is too long"},
	} {
		t.Run("org admin update validation/"+tc.name, func(t *testing.T) {
			_, rec := callTenantHandler(t, http.MethodPut, teamTarget, tc.body, orgAdmin.Id, UpdateTeam, coreParam)
			requireTenantAPIFailure(t, rec, http.StatusOK, tc.want)
		})
	}

	_, recorder = callTenantHandler(t, http.MethodPut, teamTarget, map[string]any{
		"name":               "Core2",
		"display_name":       "Core Two",
		"max_budget":         400,
		"team_member_budget": 150,
		"rpm_limit":          10,
		"tpm_limit":          1000,
		"model_rpm_limits":   map[string]any{"gpt-4o": 10},
		"model_tpm_limits":   map[string]any{"gpt-4o": 1000},
		"models":             []string{"gpt-4o", "gpt-4o-mini"},
		"status":             1,
		"budget_duration":    "1d",
		"remark":             "org admin remark",
	}, orgAdmin.Id, UpdateTeam, coreParam)
	teamResp = tenantTeamPayload{}
	requireTenantAPISuccess(t, recorder, &teamResp)
	assert.Equal(t, "Core2", teamResp.Name)
	assert.Equal(t, "Core Two", teamResp.DisplayName)
	assert.Equal(t, "Acme", teamResp.OrganizationName)
	assert.Equal(t, int64(400), teamResp.MaxBudget)
	assert.Equal(t, int64(150), teamResp.TeamMemberBudget)
	assert.Equal(t, 10, teamResp.RpmLimit)
	assert.Equal(t, int64(1000), teamResp.TpmLimit)
	assert.Equal(t, model.ModelLimitMap{"gpt-4o": 10}, teamResp.ModelRpmLimits)
	assert.Equal(t, model.ModelLimitMap{"gpt-4o": 1000}, teamResp.ModelTpmLimits)
	assert.Equal(t, "1d", teamResp.BudgetDuration)
	assert.Equal(t, model.StringList{"gpt-4o", "gpt-4o-mini"}, teamResp.Models)
	storedTeam = model.Team{}
	require.NoError(t, db.First(&storedTeam, core.Id).Error)
	assert.Equal(t, "Core2", storedTeam.Name)
	assert.Equal(t, "Core Two", storedTeam.DisplayName)
	assert.Equal(t, int64(400), storedTeam.MaxBudget)
	assert.Equal(t, int64(150), storedTeam.TeamMemberBudget)
	assert.Equal(t, 10, storedTeam.RpmLimit)
	assert.Equal(t, int64(1000), storedTeam.TpmLimit)
	assert.Equal(t, model.ModelLimitMap{"gpt-4o": 10}, storedTeam.ModelRpmLimits)
	assert.Equal(t, model.ModelLimitMap{"gpt-4o": 1000}, storedTeam.ModelTpmLimits)
	assert.Equal(t, "1d", storedTeam.BudgetDuration)
	assert.Equal(t, int64(0), storedTeam.BudgetResetAt)
	assert.Equal(t, model.StringList{"gpt-4o", "gpt-4o-mini"}, storedTeam.Models)
	assert.Equal(t, model.TenantStatusEnabled, storedTeam.Status)
	assert.Equal(t, "org admin remark", storedTeam.Remark)

	_, recorder = callTenantHandler(t, http.MethodGet, "/api/team/", nil, orgAdmin.Id, GetTeams)
	var teamPage tenantPage[tenantTeamPayload]
	requireTenantAPISuccess(t, recorder, &teamPage)
	// 组织管理员可以看到本组织下每个人创建的团队。
	assert.Equal(t, 3, teamPage.Total)
	require.Len(t, teamPage.Items, 3)
	assert.Equal(t, "ZeroTeam", teamPage.Items[0].Name)
	assert.Equal(t, "Core2", teamPage.Items[1].Name)
	assert.Equal(t, "Member Team", teamPage.Items[2].Name)
	assert.Equal(t, "Acme", teamPage.Items[0].OrganizationName)
	assert.Equal(t, "Acme", teamPage.Items[1].OrganizationName)
	assert.Equal(t, "Acme", teamPage.Items[2].OrganizationName)
	assert.Equal(t, model.TenantRoleOrganizationAdmin, teamPage.Items[0].MyRole)
	assert.Equal(t, model.TenantRoleOrganizationAdmin, teamPage.Items[1].MyRole)
	assert.Equal(t, model.TenantRoleOrganizationAdmin, teamPage.Items[2].MyRole)

	_, recorder = callTenantHandler(t, http.MethodGet, "/api/team/?organization_id="+strconv.Itoa(org.Id), nil, admin.Id, GetTeams)
	teamPage = tenantPage[tenantTeamPayload]{}
	requireTenantAPISuccess(t, recorder, &teamPage)
	assert.Equal(t, 3, teamPage.Total)
	assert.Len(t, teamPage.Items, 3)
	_, recorder = callTenantHandler(t, http.MethodGet, "/api/team/?organization_id=bad", nil, admin.Id, GetTeams)
	requireTenantAPIFailure(t, recorder, http.StatusBadRequest, "Invalid parameters")

	_, recorder = callTenantHandler(t, http.MethodGet, "/api/team/", nil, teamUser.Id, GetTeams)
	teamPage = tenantPage[tenantTeamPayload]{}
	requireTenantAPISuccess(t, recorder, &teamPage)
	assert.Equal(t, 1, teamPage.Total)
	require.Len(t, teamPage.Items, 1)
	assert.Equal(t, "Core2", teamPage.Items[0].Name)
	assert.Equal(t, model.TeamRoleUser, teamPage.Items[0].MyRole)

	_, recorder = callTenantHandler(t, http.MethodGet, "/api/team/", nil, admin.Id, GetTeams)
	teamPage = tenantPage[tenantTeamPayload]{}
	requireTenantAPISuccess(t, recorder, &teamPage)
	assert.Equal(t, 5, teamPage.Total)
	assert.Len(t, teamPage.Items, 5)

	_, recorder = callTenantHandler(t, http.MethodGet, "/api/team/1", nil, outsider.Id, GetTeam, coreParam)
	requireTenantAPIFailure(t, recorder, http.StatusNotFound, "Team not found")
	_, recorder = callTenantHandler(t, http.MethodGet, "/api/team/1", nil, teamUser.Id, GetTeam, coreParam)
	var fetchedTeam tenantTeamPayload
	requireTenantAPISuccess(t, recorder, &fetchedTeam)
	assert.Equal(t, "Core2", fetchedTeam.Name)
	assert.Equal(t, "Acme", fetchedTeam.OrganizationName)
	assert.Equal(t, model.TeamRoleUser, fetchedTeam.MyRole)
	_, recorder = callTenantHandler(t, http.MethodGet, "/api/team/1", nil, teamAdmin.Id, GetTeam, coreParam)
	var adminFetchedTeam tenantTeamPayload
	requireTenantAPISuccess(t, recorder, &adminFetchedTeam)
	assert.Equal(t, model.TenantRoleTeamAdmin, adminFetchedTeam.MyRole)

	// 非全局管理员只属于一个组织时无需传组织，自动归属该组织。
	_, recorder = callTenantHandler(t, http.MethodPost, "/api/team/", map[string]any{"name": "Auto Org Team"}, orgMember.Id, CreateTeam)
	var autoTeam tenantTeamPayload
	requireTenantAPISuccess(t, recorder, &autoTeam)
	assert.Equal(t, org.Id, autoTeam.OrganizationId)
	assert.Equal(t, "Acme", autoTeam.OrganizationName)
	assert.Equal(t, orgMember.Id, autoTeam.OwnerId)
	assert.Equal(t, model.TenantRoleTeamOwner, autoTeam.MyRole)
	storedAutoTeam := model.Team{}
	require.NoError(t, db.First(&storedAutoTeam, autoTeam.Id).Error)
	assert.Equal(t, org.Id, storedAutoTeam.OrganizationId)

	// 一个用户只能归属一个组织：加入第二个组织会被拒绝，创建团队仍自动归属所属组织。
	_, recorder = callTenantHandler(t, http.MethodPost, "/api/organization/", map[string]any{"name": "Second Org"}, root.Id, CreateOrganization)
	var secondOrg model.Organization
	requireTenantAPISuccess(t, recorder, &secondOrg)
	secondOrgMemberParam := gin.Param{Key: "id", Value: strconv.Itoa(secondOrg.Id)}
	_, recorder = callTenantHandler(t, http.MethodPost, "/api/organization/"+strconv.Itoa(secondOrg.Id)+"/members", map[string]any{"user_id": orgMember.Id}, admin.Id, AddOrganizationMember, secondOrgMemberParam)
	requireTenantAPIFailure(t, recorder, http.StatusOK, "User already belongs to another organization")
	var orgMemberCount int64
	require.NoError(t, db.Model(&model.OrganizationMember{}).Where("user_id = ?", orgMember.Id).Count(&orgMemberCount).Error)
	assert.Equal(t, int64(1), orgMemberCount)
	_, recorder = callTenantHandler(t, http.MethodPost, "/api/team/", map[string]any{"organization_id": secondOrg.Id, "name": "Wrong Org Team"}, orgMember.Id, CreateTeam)
	requireTenantAPIFailure(t, recorder, http.StatusForbidden, "Permission denied")

	_, recorder = callTenantHandler(t, http.MethodDelete, "/api/team/1", nil, teamUser.Id, DeleteTeam, coreParam)
	requireTenantAPIFailure(t, recorder, http.StatusForbidden, "Permission denied")
	_, recorder = callTenantHandler(t, http.MethodDelete, "/api/team/1", nil, outsider.Id, DeleteTeam, coreParam)
	requireTenantAPIFailure(t, recorder, http.StatusNotFound, "Team not found")

	_, recorder = callTenantHandler(t, http.MethodPost, "/api/project/", map[string]any{"team_id": core.Id, "name": "Proj"}, teamAdmin.Id, CreateProject)
	var project model.Project
	requireTenantAPISuccess(t, recorder, &project)
	assert.Equal(t, core.Id, project.TeamId)
	_, recorder = callTenantHandler(t, http.MethodDelete, "/api/team/1", nil, teamAdmin.Id, DeleteTeam, coreParam)
	requireTenantAPIFailure(t, recorder, http.StatusOK, "Team has projects and cannot be deleted")
	_, recorder = callTenantHandler(t, http.MethodDelete, "/api/team/1/members/1", nil, orgAdmin.Id, DeleteTeamMember, coreParam, gin.Param{Key: "user_id", Value: strconv.Itoa(teamAdmin.Id)})
	requireTenantAPIFailure(t, recorder, http.StatusOK, "User owns projects in this team, transfer ownership first")
	projectParam := gin.Param{Key: "id", Value: strconv.Itoa(project.Id)}
	_, recorder = callTenantHandler(t, http.MethodDelete, "/api/project/1", nil, teamAdmin.Id, DeleteProject, projectParam)
	requireTenantAPISuccess(t, recorder, nil)

	token := seedToken(t, db, teamUser.Id, "team-key", "team-key-raw")
	require.NoError(t, db.Model(&model.Token{}).Where("id = ?", token.Id).Update("team_id", core.Id).Error)
	_, recorder = callTenantHandler(t, http.MethodDelete, "/api/team/1", nil, teamAdmin.Id, DeleteTeam, coreParam)
	requireTenantAPIFailure(t, recorder, http.StatusOK, "Team has API keys and cannot be deleted")
	require.NoError(t, db.Delete(token).Error)
	_, recorder = callTenantHandler(t, http.MethodDelete, "/api/team/1", nil, teamAdmin.Id, DeleteTeam, coreParam)
	requireTenantAPISuccess(t, recorder, nil)
	_, err := model.GetTeamById(core.Id)
	assert.ErrorIs(t, err, gorm.ErrRecordNotFound)
	var remainingTeamMembers int64
	require.NoError(t, db.Model(&model.TeamMember{}).Where("team_id = ?", core.Id).Count(&remainingTeamMembers).Error)
	assert.Zero(t, remainingTeamMembers)
}

func TestTenantProjectPermissionsAndHierarchy(t *testing.T) {
	db := setupTenantTestDB(t)
	admin := seedTenantUser(t, db, "tenant-project-admin", common.RoleAdminUser)
	root := seedTenantUser(t, db, "tenant-project-root", common.RoleRootUser)
	orgAdmin := seedTenantUser(t, db, "tenant-project-org-owner", common.RoleCommonUser)
	orgMember := seedTenantUser(t, db, "tenant-project-member", common.RoleCommonUser)
	teamAdmin := seedTenantUser(t, db, "tenant-project-lead", common.RoleCommonUser)
	teamUser := seedTenantUser(t, db, "tenant-project-user", common.RoleCommonUser)
	outsider := seedTenantUser(t, db, "tenant-project-outsider", common.RoleCommonUser)

	_, recorder := callTenantHandler(t, http.MethodPost, "/api/organization/", map[string]any{
		"name":       "Acme",
		"max_budget": 1000,
		"models":     []string{"gpt-4o", "gpt-4o-mini"},
	}, root.Id, CreateOrganization)
	var org model.Organization
	requireTenantAPISuccess(t, recorder, &org)
	require.NoError(t, db.Create(&model.OrganizationMember{OrganizationId: org.Id, UserId: orgAdmin.Id, Role: model.OrganizationRoleAdmin, CreatedAt: common.GetTimestamp()}).Error)
	require.NoError(t, db.Create(&model.OrganizationMember{OrganizationId: org.Id, UserId: orgMember.Id, Role: model.OrganizationRoleMember, CreatedAt: common.GetTimestamp()}).Error)

	_, recorder = callTenantHandler(t, http.MethodPost, "/api/team/", map[string]any{
		"organization_id": org.Id,
		"name":            "Team One",
		"models":          []string{"gpt-4o"},
		"max_budget":      500,
	}, orgAdmin.Id, CreateTeam)
	var team tenantTeamPayload
	requireTenantAPISuccess(t, recorder, &team)
	require.NoError(t, db.Create(&model.TeamMember{TeamId: team.Id, UserId: teamAdmin.Id, Role: model.TeamRoleAdmin, MaxBudgetInTeam: -1, CreatedAt: common.GetTimestamp()}).Error)
	require.NoError(t, db.Create(&model.TeamMember{TeamId: team.Id, UserId: teamUser.Id, Role: model.TeamRoleUser, MaxBudgetInTeam: -1, CreatedAt: common.GetTimestamp()}).Error)

	_, recorder = callTenantHandler(t, http.MethodPost, "/api/project/", map[string]any{"name": "X"}, teamAdmin.Id, CreateProject)
	requireTenantAPIFailure(t, recorder, http.StatusOK, "Team is required")
	_, recorder = callTenantHandler(t, http.MethodPost, "/api/project/", map[string]any{"team_id": 99999, "name": "X"}, teamAdmin.Id, CreateProject)
	requireTenantAPIFailure(t, recorder, http.StatusNotFound, "Team not found")
	_, recorder = callTenantHandler(t, http.MethodPost, "/api/project/", map[string]any{"team_id": team.Id, "name": "X"}, outsider.Id, CreateProject)
	requireTenantAPIFailure(t, recorder, http.StatusNotFound, "Team not found")
	_, recorder = callTenantHandler(t, http.MethodPost, "/api/project/", map[string]any{"team_id": team.Id, "name": "X"}, teamUser.Id, CreateProject)
	requireTenantAPIFailure(t, recorder, http.StatusForbidden, "Permission denied")

	for _, tc := range []struct {
		name string
		body map[string]any
		want string
	}{
		{name: "empty name", body: map[string]any{"team_id": team.Id, "name": "   "}, want: "Name is required"},
		{name: "models not subset", body: map[string]any{"team_id": team.Id, "name": "X", "models": []string{"gpt-4o-mini"}}, want: "Models must be a subset of the parent model whitelist"},
		{name: "budget over parent", body: map[string]any{"team_id": team.Id, "name": "X", "max_budget": 501}, want: "Budget cannot exceed the parent budget"},
		{name: "negative rpm limit", body: map[string]any{"team_id": team.Id, "name": "X", "model_rpm_limits": map[string]any{"gpt-4o": -1}}, want: "Model limits cannot be negative"},
		{name: "negative tpm limit", body: map[string]any{"team_id": team.Id, "name": "X", "model_tpm_limits": map[string]any{"gpt-4o": -1}}, want: "Model limits cannot be negative"},
		{name: "bad status", body: map[string]any{"team_id": team.Id, "name": "X", "status": 7}, want: "Invalid status"},
	} {
		t.Run("create project validation/"+tc.name, func(t *testing.T) {
			_, rec := callTenantHandler(t, http.MethodPost, "/api/project/", tc.body, teamAdmin.Id, CreateProject)
			requireTenantAPIFailure(t, rec, http.StatusOK, tc.want)
		})
	}

	_, recorder = callTenantHandler(t, http.MethodPost, "/api/project/", map[string]any{
		"team_id":          team.Id,
		"name":             " Project One ",
		"display_name":     "One",
		"models":           []string{"gpt-4o"},
		"max_budget":       300,
		"budget_duration":  "7d",
		"rpm_limit":        50,
		"tpm_limit":        50000,
		"custom_params":    map[string]any{"project": "one"},
		"model_rpm_limits": map[string]any{"gpt-4o": 10},
		"model_tpm_limits": map[string]any{"gpt-4o": 1000},
	}, teamAdmin.Id, CreateProject)
	var project model.Project
	requireTenantAPISuccess(t, recorder, &project)
	assert.Equal(t, team.Id, project.TeamId)
	assert.Equal(t, "Project One", project.Name)
	assert.Equal(t, "One", project.DisplayName)
	assert.Equal(t, model.StringList{"gpt-4o"}, project.Models)
	assert.Equal(t, int64(300), project.MaxBudget)
	assert.Equal(t, "7d", project.BudgetDuration)
	assert.Equal(t, 50, project.RpmLimit)
	assert.Equal(t, int64(50000), project.TpmLimit)
	assert.Equal(t, "one", project.CustomParams["project"])
	assert.Equal(t, model.ModelLimitMap{"gpt-4o": 10}, project.ModelRpmLimits)
	assert.Equal(t, model.ModelLimitMap{"gpt-4o": 1000}, project.ModelTpmLimits)
	assert.Equal(t, teamAdmin.Id, project.CreatedBy)
	assert.Equal(t, model.TenantStatusEnabled, project.Status)
	var storedProject model.Project
	require.NoError(t, db.First(&storedProject, project.Id).Error)
	assert.Equal(t, "Project One", storedProject.Name)
	assert.Equal(t, "One", storedProject.DisplayName)
	assert.Equal(t, model.StringList{"gpt-4o"}, storedProject.Models)
	assert.Equal(t, int64(300), storedProject.MaxBudget)
	assert.Equal(t, "7d", storedProject.BudgetDuration)
	assert.Equal(t, int64(0), storedProject.BudgetResetAt)
	assert.Equal(t, 50, storedProject.RpmLimit)
	assert.Equal(t, int64(50000), storedProject.TpmLimit)
	assert.Equal(t, "one", storedProject.CustomParams["project"])
	assert.Equal(t, model.ModelLimitMap{"gpt-4o": 10}, storedProject.ModelRpmLimits)
	assert.Equal(t, model.ModelLimitMap{"gpt-4o": 1000}, storedProject.ModelTpmLimits)

	_, recorder = callTenantHandler(t, http.MethodPost, "/api/project/", map[string]any{
		"team_id":    team.Id,
		"name":       "Zero",
		"status":     0,
		"max_budget": 0,
	}, teamAdmin.Id, CreateProject)
	var zeroProject model.Project
	requireTenantAPISuccess(t, recorder, &zeroProject)
	assert.Equal(t, model.TenantStatusBlocked, zeroProject.Status)
	assert.Equal(t, int64(0), zeroProject.MaxBudget)
	storedProject = model.Project{}
	require.NoError(t, db.First(&storedProject, zeroProject.Id).Error)
	assert.Equal(t, model.TenantStatusBlocked, storedProject.Status)
	assert.Equal(t, int64(0), storedProject.MaxBudget)
	_, recorder = callTenantHandler(t, http.MethodDelete, "/api/project/1", nil, teamAdmin.Id, DeleteProject, gin.Param{Key: "id", Value: strconv.Itoa(zeroProject.Id)})
	requireTenantAPISuccess(t, recorder, nil)
	_, err := model.GetProjectById(zeroProject.Id)
	assert.ErrorIs(t, err, gorm.ErrRecordNotFound)

	_, recorder = callTenantHandler(t, http.MethodPost, "/api/team/", map[string]any{"organization_id": org.Id, "name": "Loose"}, admin.Id, CreateTeam)
	var looseTeam tenantTeamPayload
	requireTenantAPISuccess(t, recorder, &looseTeam)
	_, recorder = callTenantHandler(t, http.MethodPost, "/api/project/", map[string]any{"team_id": looseTeam.Id, "name": "OrgModels", "models": []string{"claude-3"}}, admin.Id, CreateProject)
	requireTenantAPIFailure(t, recorder, http.StatusOK, "Models must be a subset of the parent model whitelist")
	_, recorder = callTenantHandler(t, http.MethodPost, "/api/project/", map[string]any{"team_id": looseTeam.Id, "name": "OrgBudget", "max_budget": 1001}, admin.Id, CreateProject)
	requireTenantAPIFailure(t, recorder, http.StatusOK, "Budget cannot exceed the parent budget")

	// 组织普通成员在所属组织下创建自己的团队与项目，组织管理员可以看到组织下的所有团队与项目。
	_, recorder = callTenantHandler(t, http.MethodPost, "/api/team/", map[string]any{"organization_id": org.Id, "name": "Member Team"}, orgMember.Id, CreateTeam)
	var memberTeam tenantTeamPayload
	requireTenantAPISuccess(t, recorder, &memberTeam)
	_, recorder = callTenantHandler(t, http.MethodPost, "/api/project/", map[string]any{"team_id": memberTeam.Id, "name": "Member Project"}, orgMember.Id, CreateProject)
	var memberProject model.Project
	requireTenantAPISuccess(t, recorder, &memberProject)
	assert.Equal(t, memberTeam.Id, memberProject.TeamId)
	assert.Equal(t, orgMember.Id, memberProject.OwnerId)

	_, recorder = callTenantHandler(t, http.MethodGet, "/api/project/?team_id=bad", nil, admin.Id, GetProjects)
	requireTenantAPIFailure(t, recorder, http.StatusBadRequest, "Invalid parameters")
	_, recorder = callTenantHandler(t, http.MethodGet, "/api/project/?team_id="+strconv.Itoa(team.Id), nil, teamUser.Id, GetProjects)
	var projectPage tenantPage[model.Project]
	requireTenantAPISuccess(t, recorder, &projectPage)
	assert.Equal(t, 1, projectPage.Total)
	require.Len(t, projectPage.Items, 1)
	assert.Equal(t, project.Id, projectPage.Items[0].Id)
	assert.Equal(t, "Project One", projectPage.Items[0].Name)
	_, recorder = callTenantHandler(t, http.MethodGet, "/api/project/", nil, outsider.Id, GetProjects)
	projectPage = tenantPage[model.Project]{}
	requireTenantAPISuccess(t, recorder, &projectPage)
	assert.Equal(t, 0, projectPage.Total)
	assert.Empty(t, projectPage.Items)
	_, recorder = callTenantHandler(t, http.MethodGet, "/api/project/", nil, admin.Id, GetProjects)
	projectPage = tenantPage[model.Project]{}
	requireTenantAPISuccess(t, recorder, &projectPage)
	assert.Equal(t, 2, projectPage.Total)
	assert.Len(t, projectPage.Items, 2)
	_, recorder = callTenantHandler(t, http.MethodGet, "/api/project/", nil, orgAdmin.Id, GetProjects)
	projectPage = tenantPage[model.Project]{}
	requireTenantAPISuccess(t, recorder, &projectPage)
	// 组织管理员可以看到本组织下每个人创建的团队中的项目。
	assert.Equal(t, 2, projectPage.Total)
	require.Len(t, projectPage.Items, 2)
	assert.Equal(t, memberProject.Id, projectPage.Items[0].Id)
	assert.Equal(t, project.Id, projectPage.Items[1].Id)

	projectParam := gin.Param{Key: "id", Value: strconv.Itoa(project.Id)}
	_, recorder = callTenantHandler(t, http.MethodGet, "/api/project/1", nil, teamUser.Id, GetProject, projectParam)
	var fetchedProject model.Project
	requireTenantAPISuccess(t, recorder, &fetchedProject)
	assert.Equal(t, "Project One", fetchedProject.Name)
	assert.Equal(t, model.ProjectRoleMember, fetchedProject.MyRole)
	_, recorder = callTenantHandler(t, http.MethodGet, "/api/project/1", nil, teamAdmin.Id, GetProject, projectParam)
	var ownerFetchedProject model.Project
	requireTenantAPISuccess(t, recorder, &ownerFetchedProject)
	assert.Equal(t, model.TenantRoleProjectOwner, ownerFetchedProject.MyRole)
	_, recorder = callTenantHandler(t, http.MethodGet, "/api/project/1", nil, orgAdmin.Id, GetProject, projectParam)
	var orgFetchedProject model.Project
	requireTenantAPISuccess(t, recorder, &orgFetchedProject)
	assert.Equal(t, model.TenantRoleOrganizationAdmin, orgFetchedProject.MyRole)
	_, recorder = callTenantHandler(t, http.MethodGet, "/api/project/1", nil, outsider.Id, GetProject, projectParam)
	requireTenantAPIFailure(t, recorder, http.StatusNotFound, "Project not found")
	_, recorder = callTenantHandler(t, http.MethodGet, "/api/project/abc", nil, admin.Id, GetProject, gin.Param{Key: "id", Value: "abc"})
	requireTenantAPIFailure(t, recorder, http.StatusBadRequest, "Invalid parameters")
	_, recorder = callTenantHandler(t, http.MethodGet, "/api/project/99999", nil, admin.Id, GetProject, gin.Param{Key: "id", Value: "99999"})
	requireTenantAPIFailure(t, recorder, http.StatusNotFound, "Project not found")

	projectTarget := "/api/project/" + strconv.Itoa(project.Id)
	_, recorder = callTenantHandler(t, http.MethodPut, projectTarget, map[string]any{"remark": "x"}, outsider.Id, UpdateProject, projectParam)
	requireTenantAPIFailure(t, recorder, http.StatusNotFound, "Project not found")
	_, recorder = callTenantHandler(t, http.MethodPut, projectTarget, map[string]any{"remark": "x"}, teamUser.Id, UpdateProject, projectParam)
	requireTenantAPIFailure(t, recorder, http.StatusForbidden, "Permission denied")
	_, recorder = callTenantHandler(t, http.MethodPut, projectTarget, map[string]any{"team_id": looseTeam.Id}, teamAdmin.Id, UpdateProject, projectParam)
	requireTenantAPIFailure(t, recorder, http.StatusOK, "Project team cannot be changed")
	for _, tc := range []struct {
		name string
		body map[string]any
		want string
	}{
		{name: "budget over parent", body: map[string]any{"max_budget": 501}, want: "Budget cannot exceed the parent budget"},
		{name: "models not subset", body: map[string]any{"models": []string{"claude-3"}}, want: "Models must be a subset of the parent model whitelist"},
		{name: "name too long", body: map[string]any{"name": strings.Repeat("a", 65)}, want: "Name is too long"},
		{name: "display too long", body: map[string]any{"display_name": strings.Repeat("a", 129)}, want: "Display name is too long"},
		{name: "negative rpm limit", body: map[string]any{"model_rpm_limits": map[string]any{"gpt-4o": -2}}, want: "Model limits cannot be negative"},
		{name: "bad status", body: map[string]any{"status": 8}, want: "Invalid status"},
	} {
		t.Run("update project validation/"+tc.name, func(t *testing.T) {
			_, rec := callTenantHandler(t, http.MethodPut, projectTarget, tc.body, teamAdmin.Id, UpdateProject, projectParam)
			requireTenantAPIFailure(t, rec, http.StatusOK, tc.want)
		})
	}

	_, recorder = callTenantHandler(t, http.MethodPut, projectTarget, map[string]any{
		"name":             "Project One X",
		"display_name":     "One X",
		"max_budget":       250,
		"budget_duration":  "1d",
		"rpm_limit":        30,
		"tpm_limit":        3000,
		"models":           []string{"gpt-4o"},
		"model_rpm_limits": map[string]any{"gpt-4o": 5},
		"model_tpm_limits": map[string]any{"gpt-4o": 500},
		"custom_params":    map[string]any{"project": "next"},
		"remark":           "updated",
	}, teamAdmin.Id, UpdateProject, projectParam)
	var updatedProject model.Project
	requireTenantAPISuccess(t, recorder, &updatedProject)
	assert.Equal(t, "Project One X", updatedProject.Name)
	assert.Equal(t, "One X", updatedProject.DisplayName)
	assert.Equal(t, int64(250), updatedProject.MaxBudget)
	assert.Equal(t, "1d", updatedProject.BudgetDuration)
	assert.Equal(t, 30, updatedProject.RpmLimit)
	assert.Equal(t, int64(3000), updatedProject.TpmLimit)
	assert.Equal(t, model.ModelLimitMap{"gpt-4o": 5}, updatedProject.ModelRpmLimits)
	assert.Equal(t, model.ModelLimitMap{"gpt-4o": 500}, updatedProject.ModelTpmLimits)
	assert.Equal(t, "next", updatedProject.CustomParams["project"])
	assert.Equal(t, "updated", updatedProject.Remark)
	storedProject = model.Project{}
	require.NoError(t, db.First(&storedProject, project.Id).Error)
	assert.Equal(t, "Project One X", storedProject.Name)
	assert.Equal(t, "One X", storedProject.DisplayName)
	assert.Equal(t, int64(250), storedProject.MaxBudget)
	assert.Equal(t, "1d", storedProject.BudgetDuration)
	assert.Equal(t, int64(0), storedProject.BudgetResetAt)
	assert.Equal(t, 30, storedProject.RpmLimit)
	assert.Equal(t, int64(3000), storedProject.TpmLimit)
	assert.Equal(t, model.StringList{"gpt-4o"}, storedProject.Models)
	assert.Equal(t, model.ModelLimitMap{"gpt-4o": 5}, storedProject.ModelRpmLimits)
	assert.Equal(t, model.ModelLimitMap{"gpt-4o": 500}, storedProject.ModelTpmLimits)
	assert.Equal(t, "next", storedProject.CustomParams["project"])
	assert.Equal(t, "updated", storedProject.Remark)

	_, recorder = callTenantHandler(t, http.MethodDelete, projectTarget, nil, teamUser.Id, DeleteProject, projectParam)
	requireTenantAPIFailure(t, recorder, http.StatusForbidden, "Permission denied")
	_, recorder = callTenantHandler(t, http.MethodDelete, projectTarget, nil, outsider.Id, DeleteProject, projectParam)
	requireTenantAPIFailure(t, recorder, http.StatusNotFound, "Project not found")

	// 仅当前项目拥有者、所属团队拥有者、组织管理员或全局管理员可转移项目拥有者。
	require.NoError(t, db.Create(&model.ProjectMember{
		ProjectId: project.Id,
		UserId:    teamUser.Id,
		Role:      model.ProjectRoleAdmin,
		MaxBudget: -1,
		CreatedAt: common.GetTimestamp(),
	}).Error)
	transferTarget := "/api/project/" + strconv.Itoa(project.Id) + "/owner"
	_, recorder = callTenantHandler(t, http.MethodPost, transferTarget, map[string]any{"user_id": teamAdmin.Id}, teamUser.Id, TransferProjectOwner, projectParam)
	requireTenantAPIFailure(t, recorder, http.StatusForbidden, "Permission denied")
	_, recorder = callTenantHandler(t, http.MethodPost, transferTarget, map[string]any{"user_id": teamUser.Id}, teamAdmin.Id, TransferProjectOwner, projectParam)
	var transferredProject model.Project
	requireTenantAPISuccess(t, recorder, &transferredProject)
	assert.Equal(t, teamUser.Id, transferredProject.OwnerId)
	assert.Equal(t, model.TenantRoleProjectAdmin, transferredProject.MyRole)
	var storedOwner model.Project
	require.NoError(t, db.First(&storedOwner, project.Id).Error)
	assert.Equal(t, teamUser.Id, storedOwner.OwnerId)
	_, recorder = callTenantHandler(t, http.MethodPost, transferTarget, map[string]any{"user_id": orgMember.Id}, teamAdmin.Id, TransferProjectOwner, projectParam)
	requireTenantAPIFailure(t, recorder, http.StatusForbidden, "Permission denied")
	_, recorder = callTenantHandler(t, http.MethodPost, transferTarget, map[string]any{"user_id": teamAdmin.Id}, teamUser.Id, TransferProjectOwner, projectParam)
	var retransferredProject model.Project
	requireTenantAPISuccess(t, recorder, &retransferredProject)
	assert.Equal(t, teamAdmin.Id, retransferredProject.OwnerId)
	assert.Equal(t, model.TenantRoleProjectAdmin, retransferredProject.MyRole)
	storedOwner = model.Project{}
	require.NoError(t, db.First(&storedOwner, project.Id).Error)
	assert.Equal(t, teamAdmin.Id, storedOwner.OwnerId)

	token := seedToken(t, db, teamUser.Id, "project-key", "project-key-raw")
	require.NoError(t, db.Model(&model.Token{}).Where("id = ?", token.Id).Updates(map[string]any{"team_id": team.Id, "project_id": project.Id}).Error)
	_, recorder = callTenantHandler(t, http.MethodDelete, projectTarget, nil, teamAdmin.Id, DeleteProject, projectParam)
	requireTenantAPIFailure(t, recorder, http.StatusOK, "Project has API keys and cannot be deleted")
	require.NoError(t, db.Delete(token).Error)
	_, recorder = callTenantHandler(t, http.MethodDelete, projectTarget, nil, teamAdmin.Id, DeleteProject, projectParam)
	requireTenantAPISuccess(t, recorder, nil)
	_, err = model.GetProjectById(project.Id)
	assert.ErrorIs(t, err, gorm.ErrRecordNotFound)
}

func TestTenantPolicyHelpers(t *testing.T) {
	t.Run("ParseBudgetDuration", func(t *testing.T) {
		for _, tc := range []struct {
			value string
			want  time.Duration
		}{
			{value: "", want: 0},
			{value: "30d", want: 30 * 24 * time.Hour},
			{value: "1mo", want: 30 * 24 * time.Hour},
			{value: "2w", want: 14 * 24 * time.Hour},
			{value: "12h", want: 12 * time.Hour},
			{value: "30m", want: 30 * time.Minute},
			{value: "45s", want: 45 * time.Second},
			{value: " 2D ", want: 48 * time.Hour},
		} {
			got, err := model.ParseBudgetDuration(tc.value)
			require.NoError(t, err, tc.value)
			assert.Equal(t, tc.want, got, tc.value)
		}
		for _, value := range []string{"1y", "0s", "1.5h", "-1d"} {
			_, err := model.ParseBudgetDuration(value)
			assert.Error(t, err, value)
		}
	})

	t.Run("NormalizeBudgetDuration", func(t *testing.T) {
		for _, tc := range []struct {
			value string
			want  string
		}{
			{value: " 2D ", want: "2d"},
			{value: "", want: ""},
			{value: "5mo", want: "5mo"},
		} {
			got, err := model.NormalizeBudgetDuration(tc.value)
			require.NoError(t, err, tc.value)
			assert.Equal(t, tc.want, got, tc.value)
		}
		_, err := model.NormalizeBudgetDuration("nope")
		assert.Error(t, err)
	})

	t.Run("RefreshBudgetReset", func(t *testing.T) {
		empty := model.TenantPolicy{Spend: 50}
		assert.Equal(t, model.BudgetResetNone, empty.RefreshBudgetReset(1000))
		assert.Equal(t, int64(0), empty.BudgetResetAt)
		assert.Equal(t, int64(50), empty.Spend)

		policy := model.TenantPolicy{BudgetDuration: "1h", Spend: 50}
		assert.Equal(t, model.BudgetResetInitialized, policy.RefreshBudgetReset(1000))
		assert.Equal(t, int64(4600), policy.BudgetResetAt)
		assert.Equal(t, int64(50), policy.Spend)
		assert.Equal(t, model.BudgetResetNone, policy.RefreshBudgetReset(2000))
		assert.Equal(t, int64(4600), policy.BudgetResetAt)
		assert.Equal(t, int64(50), policy.Spend)
		assert.Equal(t, model.BudgetResetApplied, policy.RefreshBudgetReset(4600))
		assert.Equal(t, int64(0), policy.Spend)
		assert.Equal(t, int64(8200), policy.BudgetResetAt)
		policy.Spend = 75
		assert.Equal(t, model.BudgetResetApplied, policy.RefreshBudgetReset(20000))
		assert.Equal(t, int64(0), policy.Spend)
		assert.Equal(t, int64(22600), policy.BudgetResetAt)

		invalid := model.TenantPolicy{BudgetDuration: "nope", Spend: 10, BudgetResetAt: 5}
		assert.Equal(t, model.BudgetResetNone, invalid.RefreshBudgetReset(100))
		assert.Equal(t, int64(10), invalid.Spend)
		assert.Equal(t, int64(5), invalid.BudgetResetAt)
	})

	t.Run("BudgetExceededAndIsBlocked", func(t *testing.T) {
		for _, tc := range []struct {
			name    string
			policy  model.TenantPolicy
			blocked bool
			exceed  bool
		}{
			{name: "unlimited", policy: model.TenantPolicy{Status: 1, MaxBudget: -1, Spend: 100}, blocked: false, exceed: false},
			{name: "zero budget", policy: model.TenantPolicy{Status: 1, MaxBudget: 0, Spend: 0}, blocked: false, exceed: true},
			{name: "under budget", policy: model.TenantPolicy{Status: 1, MaxBudget: 100, Spend: 99}, blocked: false, exceed: false},
			{name: "at budget", policy: model.TenantPolicy{Status: 1, MaxBudget: 100, Spend: 100}, blocked: false, exceed: true},
			{name: "blocked", policy: model.TenantPolicy{Status: 0, MaxBudget: -1}, blocked: true, exceed: false},
			{name: "enabled", policy: model.TenantPolicy{Status: 1, MaxBudget: -1}, blocked: false, exceed: false},
		} {
			assert.Equal(t, tc.blocked, tc.policy.IsBlocked(), tc.name)
			assert.Equal(t, tc.exceed, tc.policy.BudgetExceeded(), tc.name)
		}
	})

	t.Run("validatePolicyWithinParent", func(t *testing.T) {
		child := &model.TenantPolicy{Models: model.StringList{"gpt-4o"}, MaxBudget: 100}
		parent := &model.TenantPolicy{Models: model.StringList{"gpt-4o", "gpt-4o-mini"}, MaxBudget: 100}
		assert.NoError(t, validatePolicyWithinParent(child, nil))
		assert.NoError(t, validatePolicyWithinParent(child, parent))
		assert.NoError(t, validatePolicyWithinParent(&model.TenantPolicy{MaxBudget: -1}, parent))
		assert.NoError(t, validatePolicyWithinParent(&model.TenantPolicy{Models: model.StringList{"gpt-4o"}, MaxBudget: 50}, parent))

		err := validatePolicyWithinParent(&model.TenantPolicy{MaxBudget: 500}, parent)
		require.Error(t, err)
		assert.Equal(t, "Budget cannot exceed the parent budget", err.Error())

		err = validatePolicyWithinParent(&model.TenantPolicy{MaxBudget: -1, Models: model.StringList{"other"}}, parent)
		require.Error(t, err)
		assert.Equal(t, "Models must be a subset of the parent model whitelist", err.Error())

		err = validatePolicyWithinParent(&model.TenantPolicy{Models: model.StringList{"claude-3"}}, parent)
		require.Error(t, err)
		assert.Equal(t, "Models must be a subset of the parent model whitelist", err.Error())

		err = validatePolicyWithinParent(&model.TenantPolicy{MaxBudget: 101}, parent)
		require.Error(t, err)
		assert.Equal(t, "Budget cannot exceed the parent budget", err.Error())

		unlimitedParent := &model.TenantPolicy{MaxBudget: -1}
		assert.NoError(t, validatePolicyWithinParent(&model.TenantPolicy{MaxBudget: 101}, unlimitedParent))
		err = validatePolicyWithinParent(&model.TenantPolicy{Models: model.StringList{"anything"}, MaxBudget: -1}, parent)
		require.Error(t, err)
		assert.Equal(t, "Models must be a subset of the parent model whitelist", err.Error())
	})

	t.Run("validateTeamMemberBudget", func(t *testing.T) {
		team := &model.Team{TenantPolicy: model.TenantPolicy{MaxBudget: 100}}
		org := &model.Organization{TenantPolicy: model.TenantPolicy{MaxBudget: 200}}
		err := validateTeamMemberBudget(team, -2, nil)
		require.Error(t, err)
		assert.Equal(t, "Budget must be -1 or greater", err.Error())
		assert.NoError(t, validateTeamMemberBudget(team, -1, org))
		assert.NoError(t, validateTeamMemberBudget(team, 100, org))
		err = validateTeamMemberBudget(team, 101, org)
		require.Error(t, err)
		assert.Equal(t, "Team member budget cannot exceed the team budget", err.Error())

		unlimitedTeam := &model.Team{TenantPolicy: model.TenantPolicy{MaxBudget: -1}}
		err = validateTeamMemberBudget(unlimitedTeam, 201, org)
		require.Error(t, err)
		assert.Equal(t, "Budget cannot exceed the parent budget", err.Error())
		assert.NoError(t, validateTeamMemberBudget(unlimitedTeam, 200, org))
		assert.NoError(t, validateTeamMemberBudget(unlimitedTeam, 500, nil))
	})

	t.Run("jsonObjectEqual", func(t *testing.T) {
		assert.True(t, jsonObjectEqual(nil, model.JSONObject{}))
		assert.True(t, jsonObjectEqual(model.JSONObject{"x": map[string]any{"y": "1"}}, model.JSONObject{"x": map[string]any{"y": "1"}}))
		assert.False(t, jsonObjectEqual(model.JSONObject{"x": "1"}, model.JSONObject{"x": "2"}))
		assert.False(t, jsonObjectEqual(model.JSONObject{"x": "1"}, model.JSONObject{"y": "1"}))
	})

	t.Run("policyChangesOutside", func(t *testing.T) {
		policy := &model.TenantPolicy{
			Status:               1,
			Models:               model.StringList{"a"},
			MaxBudget:            10,
			BudgetDuration:       "30d",
			RpmLimit:             5,
			TpmLimit:             50,
			ModelRpmLimits:       model.ModelLimitMap{"gpt-4o": 5},
			ModelTpmLimits:       model.ModelLimitMap{"gpt-4o": 500},
			CustomParams:         model.JSONObject{"x": "1"},
			ModelCustomParams:    model.JSONObject{"gpt-4o": map[string]any{"tier": "base"}},
			OwnModelCustomParams: model.JSONObject{"gpt-4o": map[string]any{"tier": "own"}},
			Remark:               "r",
		}
		allowed := map[string]bool{"custom_params": true, "model_custom_params": true, "remark": true}
		same := tenantPolicyInput{
			Status:               tenantPtr(1),
			Models:               tenantPtr(model.StringList{"a"}),
			MaxBudget:            tenantPtr(int64(10)),
			BudgetDuration:       tenantPtr(" 30D "),
			RpmLimit:             tenantPtr(5),
			TpmLimit:             tenantPtr(int64(50)),
			ModelRpmLimits:       tenantPtr(model.ModelLimitMap{"gpt-4o": 5}),
			ModelTpmLimits:       tenantPtr(model.ModelLimitMap{"gpt-4o": 500}),
			CustomParams:         tenantPtr(model.JSONObject{"x": "1"}),
			ModelCustomParams:    tenantPtr(model.JSONObject{"gpt-4o": map[string]any{"tier": "base"}}),
			OwnModelCustomParams: tenantPtr(model.JSONObject{"gpt-4o": map[string]any{"tier": "own"}}),
			Remark:               tenantPtr("r"),
		}
		assert.False(t, same.policyChangesOutside(policy, allowed))
		assert.False(t, same.policyChangesOutside(policy, map[string]bool{}))
		// 空对象与未设置等价，避免受限编辑被误判为越权修改。
		assert.False(t, tenantPolicyInput{ModelRpmLimits: tenantPtr(model.ModelLimitMap{})}.policyChangesOutside(&model.TenantPolicy{}, nil))
		assert.False(t, tenantPolicyInput{ModelTpmLimits: tenantPtr(model.ModelLimitMap{})}.policyChangesOutside(&model.TenantPolicy{}, nil))

		for _, tc := range []struct {
			name   string
			input  tenantPolicyInput
			allow  map[string]bool
			expect bool
		}{
			{name: "status", input: tenantPolicyInput{Status: tenantPtr(0)}, expect: true},
			{name: "models", input: tenantPolicyInput{Models: tenantPtr(model.StringList{"b"})}, expect: true},
			{name: "max budget", input: tenantPolicyInput{MaxBudget: tenantPtr(int64(11))}, expect: true},
			{name: "budget duration", input: tenantPolicyInput{BudgetDuration: tenantPtr("31d")}, expect: true},
			{name: "rpm limit", input: tenantPolicyInput{RpmLimit: tenantPtr(6)}, expect: true},
			{name: "tpm limit", input: tenantPolicyInput{TpmLimit: tenantPtr(int64(51))}, expect: true},
			{name: "model rpm limits", input: tenantPolicyInput{ModelRpmLimits: tenantPtr(model.ModelLimitMap{"gpt-4o": 6})}, expect: true},
			{name: "model tpm limits", input: tenantPolicyInput{ModelTpmLimits: tenantPtr(model.ModelLimitMap{"gpt-4o": 600})}, expect: true},
			{name: "model rpm limits allowed", input: tenantPolicyInput{ModelRpmLimits: tenantPtr(model.ModelLimitMap{"gpt-4o": 6})}, allow: map[string]bool{"model_rpm_limits": true}, expect: false},
			{name: "model tpm limits denied", input: tenantPolicyInput{ModelTpmLimits: tenantPtr(model.ModelLimitMap{"gpt-4o": 600})}, allow: map[string]bool{"remark": true}, expect: true},
			{name: "remark allowed", input: tenantPolicyInput{Remark: tenantPtr("r2")}, allow: map[string]bool{"remark": true}, expect: false},
			{name: "remark denied", input: tenantPolicyInput{Remark: tenantPtr("r2")}, expect: true},
			{name: "custom params allowed", input: tenantPolicyInput{CustomParams: tenantPtr(model.JSONObject{"x": "2"})}, allow: map[string]bool{"custom_params": true}, expect: false},
			{name: "custom params denied", input: tenantPolicyInput{CustomParams: tenantPtr(model.JSONObject{"x": "2"})}, allow: map[string]bool{"remark": true}, expect: true},
			{name: "model custom params allowed", input: tenantPolicyInput{ModelCustomParams: tenantPtr(model.JSONObject{"gpt-4o": map[string]any{"tier": "pro"}})}, allow: map[string]bool{"model_custom_params": true}, expect: false},
			{name: "model custom params denied", input: tenantPolicyInput{ModelCustomParams: tenantPtr(model.JSONObject{"gpt-4o": map[string]any{"tier": "pro"}})}, allow: map[string]bool{"remark": true}, expect: true},
			{name: "own model custom params allowed", input: tenantPolicyInput{OwnModelCustomParams: tenantPtr(model.JSONObject{"gpt-4o": map[string]any{"tier": "next"}})}, allow: map[string]bool{"own_model_custom_params": true}, expect: false},
			{name: "own model custom params denied", input: tenantPolicyInput{OwnModelCustomParams: tenantPtr(model.JSONObject{"gpt-4o": map[string]any{"tier": "next"}})}, allow: map[string]bool{"remark": true}, expect: true},
		} {
			assert.Equal(t, tc.expect, tc.input.policyChangesOutside(policy, tc.allow), tc.name)
		}
	})

	t.Run("normalizeTenantName", func(t *testing.T) {
		name, display, err := normalizeTenantName("  Acme  ", tenantPtr(" Acme Inc "))
		require.NoError(t, err)
		assert.Equal(t, "Acme", name)
		assert.Equal(t, "Acme Inc", display)

		_, _, err = normalizeTenantName("   ", nil)
		require.Error(t, err)
		assert.Equal(t, "Name is required", err.Error())

		_, _, err = normalizeTenantName(strings.Repeat("a", 65), nil)
		require.Error(t, err)
		assert.Equal(t, "Name is too long", err.Error())

		_, _, err = normalizeTenantName("Acme", tenantPtr(strings.Repeat("中", 129)))
		require.Error(t, err)
		assert.Equal(t, "Display name is too long", err.Error())

		name, display, err = normalizeTenantName("Acme", nil)
		require.NoError(t, err)
		assert.Equal(t, "Acme", name)
		assert.Equal(t, "", display)
		// Rune count decides the length limit, not byte length.
		name, _, err = normalizeTenantName(strings.Repeat("中", 64), nil)
		require.NoError(t, err)
		assert.Equal(t, strings.Repeat("中", 64), name)
	})

	t.Run("RateLimitScope", func(t *testing.T) {
		layer, id, policy := (*model.TenantContext)(nil).RateLimitScope()
		assert.Equal(t, "", layer)
		assert.Zero(t, id)
		assert.Nil(t, policy)

		org := &model.Organization{Id: 11, TenantPolicy: model.TenantPolicy{RpmLimit: 3}}
		team := &model.Team{Id: 12, TenantPolicy: model.TenantPolicy{RpmLimit: 2}}
		project := &model.Project{Id: 13, TenantPolicy: model.TenantPolicy{RpmLimit: 1}}

		// 按 API Key 所属层选择限流策略，不读取父层。
		layer, id, policy = (&model.TenantContext{OrganizationId: 11, Organization: org}).RateLimitScope()
		assert.Equal(t, "organization", layer)
		assert.Equal(t, 11, id)
		assert.Same(t, &org.TenantPolicy, policy)

		layer, id, policy = (&model.TenantContext{OrganizationId: 11, TeamId: 12, Organization: org, Team: team}).RateLimitScope()
		assert.Equal(t, "team", layer)
		assert.Equal(t, 12, id)
		assert.Same(t, &team.TenantPolicy, policy)

		layer, id, policy = (&model.TenantContext{OrganizationId: 11, TeamId: 12, ProjectId: 13, Organization: org, Team: team, Project: project}).RateLimitScope()
		assert.Equal(t, "project", layer)
		assert.Equal(t, 13, id)
		assert.Same(t, &project.TenantPolicy, policy)

		layer, id, policy = (&model.TenantContext{TeamId: 12, ProjectId: 13}).RateLimitScope()
		assert.Equal(t, "project", layer)
		assert.Zero(t, id)
		assert.Nil(t, policy)
	})

	t.Run("ValidateModelCustomParams", func(t *testing.T) {
		assert.NoError(t, model.ValidateModelCustomParams(model.JSONObject{"gpt-4o": map[string]any{"tier": "pro"}}))
		assert.Error(t, model.ValidateModelCustomParams(model.JSONObject{"": map[string]any{"tier": "pro"}}))
		assert.Error(t, model.ValidateModelCustomParams(model.JSONObject{"gpt-4o": "bad"}))
	})

	t.Run("ValidateModelLimitMap", func(t *testing.T) {
		assert.NoError(t, model.ValidateModelLimitMap(model.ModelLimitMap{"gpt-4o": 0}))
		assert.Error(t, model.ValidateModelLimitMap(model.ModelLimitMap{"gpt-4o": -1}))
		assert.Error(t, model.ValidateModelLimitMap(model.ModelLimitMap{" ": 1}))
	})
}

func TestTenantModelInfoEndpoints(t *testing.T) {
	db := setupTenantTestDB(t)
	withSelfUseModeEnabled(t)
	admin := seedTenantUser(t, db, "tenant-model-admin", common.RoleAdminUser)

	require.NoError(t, db.Create(&model.Channel{
		Id:     1,
		Type:   constant.ChannelTypeOpenAI,
		Key:    "test-key",
		Status: common.ChannelStatusEnabled,
		Name:   "tenant-model-channel",
		Group:  "default",
		Models: "gpt-4o,gpt-4o-mini,extra-model",
	}).Error)
	require.NoError(t, db.Create(&[]model.Ability{
		{Group: "default", Model: "gpt-4o", ChannelId: 1, Enabled: true},
		{Group: "default", Model: "gpt-4o-mini", ChannelId: 1, Enabled: true},
		{Group: "default", Model: "extra-model", ChannelId: 1, Enabled: true},
	}).Error)
	model.InvalidatePricingCache()

	baseInfo := model.JSONObject{"vision": true, "tier": "base", "owner": "base", "shared": "base"}
	gpt4o := model.Model{
		ModelName:    "gpt-4o",
		Description:  "GPT-4o desc",
		Icon:         "OpenAI.Color",
		Tags:         "chat, vision ,",
		Endpoints:    `["openai"]`,
		ModelInfo:    baseInfo,
		Status:       1,
		SyncOfficial: 1,
	}
	require.NoError(t, db.Create(&gpt4o).Error)
	mini := model.Model{ModelName: "gpt-4o-mini", Status: 1, SyncOfficial: 1}
	require.NoError(t, db.Create(&mini).Error)
	require.NotZero(t, gpt4o.Id)
	require.NotZero(t, mini.Id)

	_, rec := callTenantHandler(t, http.MethodGet, "/api/model/info", nil, admin.Id, GetAdminModelInfo)
	var adminItems []tenantModelInfoItemPayload
	requireTenantAPISuccess(t, rec, &adminItems)
	require.Len(t, adminItems, 2)
	adminByName := make(map[string]tenantModelInfoItemPayload, len(adminItems))
	for _, item := range adminItems {
		adminByName[item.ModelName] = item
	}
	admin4o, ok := adminByName["gpt-4o"]
	require.True(t, ok)
	assert.Equal(t, map[string]any{"vision": true, "tier": "base", "owner": "base", "shared": "base"}, admin4o.ModelInfo)
	assert.Equal(t, gpt4o.Id, admin4o.Metadata.Id)
	assert.Equal(t, "GPT-4o desc", admin4o.Metadata.Description)
	assert.Equal(t, "OpenAI.Color", admin4o.Metadata.Icon)
	assert.Equal(t, []string{"chat", "vision"}, admin4o.Metadata.Tags)
	assert.Equal(t, 0, admin4o.Metadata.VendorID)
	assert.Equal(t, []any{"openai"}, admin4o.Metadata.Endpoints)
	assert.Equal(t, 1, admin4o.Metadata.Status)
	assert.Equal(t, 0, admin4o.Metadata.NameRule)
	adminMini, ok := adminByName["gpt-4o-mini"]
	require.True(t, ok)
	assert.Empty(t, adminMini.ModelInfo)
	assert.Equal(t, mini.Id, adminMini.Metadata.Id)
	assert.Equal(t, 1, adminMini.Metadata.Status)
	assert.Equal(t, "", adminMini.Metadata.Description)
	assert.Equal(t, "", adminMini.Metadata.Icon)
	assert.Empty(t, adminMini.Metadata.Tags)
	assert.Nil(t, adminMini.Metadata.Endpoints)
	assert.Equal(t, 0, adminMini.Metadata.NameRule)

	_, rec = callTenantHandler(t, http.MethodGet, "/api/model/info?model=gpt-4o", nil, admin.Id, GetAdminModelInfo)
	var filteredAdminItems []tenantModelInfoItemPayload
	requireTenantAPISuccess(t, rec, &filteredAdminItems)
	require.Len(t, filteredAdminItems, 1)
	assert.Equal(t, "gpt-4o", filteredAdminItems[0].ModelName)

	_, rec = callTenantHandler(t, http.MethodGet, "/api/model/info?model=missing", nil, admin.Id, GetAdminModelInfo)
	var emptyAdminItems []tenantModelInfoItemPayload
	requireTenantAPISuccess(t, rec, &emptyAdminItems)
	assert.Empty(t, emptyAdminItems)

	loadModel := func(id int) model.Model {
		t.Helper()
		var stored model.Model
		require.NoError(t, db.First(&stored, id).Error)
		return stored
	}
	updateMeta := func(target string, body map[string]any) model.Model {
		t.Helper()
		_, recorder := callTenantHandler(t, http.MethodPut, target, body, admin.Id, UpdateModelMeta)
		var updated model.Model
		requireTenantAPISuccess(t, recorder, &updated)
		return updated
	}

	t.Run("UpdateModelMetaPreservesModelInfoWhenOmitted", func(t *testing.T) {
		updateMeta("/api/model/", map[string]any{
			"id":            gpt4o.Id,
			"model_name":    "gpt-4o",
			"description":   "Updated desc",
			"icon":          "OpenAI.Color",
			"tags":          "chat, vision",
			"endpoints":     `["openai"]`,
			"status":        1,
			"name_rule":     0,
			"sync_official": 1,
		})
		stored := loadModel(gpt4o.Id)
		assert.Equal(t, "Updated desc", stored.Description)
		assert.Equal(t, baseInfo, stored.ModelInfo)
		assert.Equal(t, 1, stored.Status)
	})

	t.Run("UpdateModelMetaStatusOnlyKeepsOtherFields", func(t *testing.T) {
		_, recorder := callTenantHandler(t, http.MethodPut, "/api/model/?status_only=true", map[string]any{
			"id":     gpt4o.Id,
			"status": 0,
		}, admin.Id, UpdateModelMeta)
		requireTenantAPISuccess(t, recorder, nil)
		stored := loadModel(gpt4o.Id)
		assert.Equal(t, 0, stored.Status)
		assert.Equal(t, "Updated desc", stored.Description)
		assert.Equal(t, baseInfo, stored.ModelInfo)
	})

	t.Run("UpdateModelMetaReplacesModelInfo", func(t *testing.T) {
		updateMeta("/api/model/", map[string]any{
			"id":            gpt4o.Id,
			"model_name":    "gpt-4o",
			"description":   "GPT-4o desc",
			"icon":          "OpenAI.Color",
			"tags":          "chat, vision",
			"endpoints":     `["openai"]`,
			"model_info":    map[string]any{"vision": false, "tier": "pro", "region": "us"},
			"status":        1,
			"name_rule":     0,
			"sync_official": 1,
		})
		stored := loadModel(gpt4o.Id)
		assert.Equal(t, model.JSONObject{"vision": false, "tier": "pro", "region": "us"}, stored.ModelInfo)
	})

	t.Run("UpdateModelMetaClearsModelInfoWithEmptyObject", func(t *testing.T) {
		updateMeta("/api/model/", map[string]any{
			"id":            gpt4o.Id,
			"model_name":    "gpt-4o",
			"description":   "GPT-4o desc",
			"icon":          "OpenAI.Color",
			"tags":          "chat, vision",
			"endpoints":     `["openai"]`,
			"model_info":    map[string]any{},
			"status":        1,
			"name_rule":     0,
			"sync_official": 1,
		})
		stored := loadModel(gpt4o.Id)
		assert.Empty(t, stored.ModelInfo)
	})

	t.Run("UpdateModelMetaRestoresBaseInfo", func(t *testing.T) {
		updateMeta("/api/model/", map[string]any{
			"id":            gpt4o.Id,
			"model_name":    "gpt-4o",
			"description":   "GPT-4o desc",
			"icon":          "OpenAI.Color",
			"tags":          "chat, vision",
			"endpoints":     `["openai"]`,
			"model_info":    map[string]any{"vision": true, "tier": "base", "owner": "base", "shared": "base"},
			"status":        1,
			"name_rule":     0,
			"sync_official": 1,
		})
		stored := loadModel(gpt4o.Id)
		assert.Equal(t, model.JSONObject{"vision": true, "tier": "base", "owner": "base", "shared": "base"}, stored.ModelInfo)
	})

	getModelInfo := func(target string, configure func(*gin.Context)) *httptest.ResponseRecorder {
		t.Helper()
		recorder := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(recorder)
		ctx.Request = httptest.NewRequest(http.MethodGet, target, nil)
		common.SetContextKey(ctx, constant.ContextKeyUserGroup, "default")
		if configure != nil {
			configure(ctx)
		}
		GetModelInfo(ctx)
		require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
		return recorder
	}
	decodeItems := func(recorder *httptest.ResponseRecorder) []tenantModelInfoItemPayload {
		t.Helper()
		var items []tenantModelInfoItemPayload
		requireTenantAPISuccess(t, recorder, &items)
		return items
	}
	itemsByName := func(items []tenantModelInfoItemPayload) map[string]tenantModelInfoItemPayload {
		byName := make(map[string]tenantModelInfoItemPayload, len(items))
		for _, item := range items {
			byName[item.ModelName] = item
		}
		return byName
	}

	t.Run("GetModelInfoWithoutTenant", func(t *testing.T) {
		items := decodeItems(getModelInfo("/api/model/info", nil))
		require.Len(t, items, 3)
		byName := itemsByName(items)
		base4o, exists := byName["gpt-4o"]
		require.True(t, exists)
		assert.Equal(t, map[string]any{"vision": true, "tier": "base", "owner": "base", "shared": "base"}, base4o.ModelInfo)
		assert.Equal(t, 0, base4o.Metadata.Id)
		assert.Equal(t, 0, base4o.Metadata.NameRule)
		assert.Equal(t, "GPT-4o desc", base4o.Metadata.Description)
		assert.Equal(t, "OpenAI.Color", base4o.Metadata.Icon)
		assert.Equal(t, []string{"chat", "vision"}, base4o.Metadata.Tags)
		assert.Equal(t, []any{"openai"}, base4o.Metadata.Endpoints)
		assert.Equal(t, 1, base4o.Metadata.Status)
		for _, name := range []string{"gpt-4o-mini", "extra-model"} {
			item, found := byName[name]
			require.True(t, found, name)
			assert.Empty(t, item.ModelInfo, name)
			assert.Equal(t, 0, item.Metadata.Id, name)
			assert.Equal(t, 0, item.Metadata.NameRule, name)
			assert.Equal(t, 1, item.Metadata.Status, name)
			assert.Equal(t, "", item.Metadata.Description, name)
			assert.Equal(t, "", item.Metadata.Icon, name)
		}
	})

	t.Run("GetModelInfoFiltersRequestedModel", func(t *testing.T) {
		items := decodeItems(getModelInfo("/api/model/info?model=gpt-4o", nil))
		require.Len(t, items, 1)
		assert.Equal(t, "gpt-4o", items[0].ModelName)
	})

	t.Run("GetModelInfoRejectsUnknownModel", func(t *testing.T) {
		recorder := getModelInfo("/api/model/info?model=missing", nil)
		var payload struct {
			Error struct {
				Message string `json:"message"`
				Type    string `json:"type"`
				Param   string `json:"param"`
				Code    any    `json:"code"`
			} `json:"error"`
		}
		require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &payload))
		assert.Equal(t, "The model 'missing' does not exist", payload.Error.Message)
		assert.Equal(t, "invalid_request_error", payload.Error.Type)
		assert.Equal(t, "model", payload.Error.Param)
		assert.Equal(t, "model_not_found", payload.Error.Code)
	})

	tenantCtx := &model.TenantContext{
		Organization: &model.Organization{TenantPolicy: model.TenantPolicy{
			CustomParams:      model.JSONObject{"tier": "org", "org_global": "org", "shared": "org-global"},
			ModelCustomParams: model.JSONObject{"gpt-4o": map[string]any{"tier": "org-model", "region": "us", "shared": "org-model"}},
		}},
		Team: &model.Team{TenantPolicy: model.TenantPolicy{
			CustomParams:      model.JSONObject{"tier": "team", "team_global": "team", "shared": "team-global"},
			ModelCustomParams: model.JSONObject{"gpt-4o": map[string]any{"tier": "team-model", "region": "eu"}},
		}},
		Project: &model.Project{TenantPolicy: model.TenantPolicy{
			CustomParams:      model.JSONObject{"tier": "project", "project_global": "project"},
			ModelCustomParams: model.JSONObject{"gpt-4o": map[string]any{"region": "ap", "project_model": "p"}},
		}},
	}

	t.Run("GetModelInfoMergesTenantCustomParams", func(t *testing.T) {
		items := decodeItems(getModelInfo("/api/model/info", func(ctx *gin.Context) {
			common.SetContextKey(ctx, constant.ContextKeyTenantInfo, tenantCtx)
		}))
		require.Len(t, items, 3)
		byName := itemsByName(items)
		fourO, exists := byName["gpt-4o"]
		require.True(t, exists)
		assert.Equal(t, map[string]any{
			"vision":         true,
			"owner":          "base",
			"tier":           "project",
			"region":         "ap",
			"shared":         "team-global",
			"org_global":     "org",
			"team_global":    "team",
			"project_global": "project",
			"project_model":  "p",
		}, fourO.ModelInfo)
		for _, name := range []string{"gpt-4o-mini", "extra-model"} {
			item, found := byName[name]
			require.True(t, found, name)
			assert.Equal(t, map[string]any{
				"tier":           "project",
				"org_global":     "org",
				"shared":         "team-global",
				"team_global":    "team",
				"project_global": "project",
			}, item.ModelInfo, name)
		}
		assert.Equal(t, 0, fourO.Metadata.Id)
		assert.Equal(t, 0, fourO.Metadata.NameRule)
	})

	t.Run("GetModelInfoHonorsTokenModelLimits", func(t *testing.T) {
		restrict := func(ctx *gin.Context) {
			common.SetContextKey(ctx, constant.ContextKeyTokenModelLimitEnabled, true)
			common.SetContextKey(ctx, constant.ContextKeyTokenModelLimit, map[string]bool{"gpt-4o": true})
		}
		items := decodeItems(getModelInfo("/api/model/info", restrict))
		require.Len(t, items, 1)
		assert.Equal(t, "gpt-4o", items[0].ModelName)

		recorder := getModelInfo("/api/model/info?model=gpt-4o-mini", restrict)
		var payload struct {
			Error struct {
				Message string `json:"message"`
				Code    any    `json:"code"`
			} `json:"error"`
		}
		require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &payload))
		assert.Equal(t, "The model 'gpt-4o-mini' does not exist", payload.Error.Message)
		assert.Equal(t, "model_not_found", payload.Error.Code)
	})

	t.Run("MergeModelInfoLayersDoesNotMutateLayers", func(t *testing.T) {
		layers := &model.ModelMetadataLayers{
			Public: map[string]*model.Model{
				"gpt-4o": {ModelInfo: model.JSONObject{"tier": "base"}},
			},
		}
		merged := mergeModelInfoLayers(layers, tenantCtx, "gpt-4o")
		assert.Equal(t, "project", merged["tier"])
		assert.Equal(t, "ap", merged["region"])
		assert.Equal(t, model.JSONObject{"tier": "base"}, layers.Public["gpt-4o"].ModelInfo)
	})
}

func TestTenantModelInfoLayeredMergeWithRecords(t *testing.T) {
	db := setupTenantTestDB(t)
	withSelfUseModeEnabled(t)
	root := seedTenantUser(t, db, "layer-root", common.RoleRootUser)

	org := model.Organization{
		Name: "LayerOrg",
		TenantPolicy: model.TenantPolicy{
			Status: model.TenantStatusEnabled,
			CustomParams: model.JSONObject{
				"shared":     "org-global",
				"tier":       "org-global",
				"org_global": "org",
			},
			ModelCustomParams: model.JSONObject{
				"gpt-4o": map[string]any{"shared": "org-model", "org_model": "org"},
			},
		},
		CreatedBy: root.Id,
	}
	require.NoError(t, db.Create(&org).Error)
	team := model.Team{
		OrganizationId: org.Id,
		Name:           "LayerTeam",
		OwnerId:        root.Id,
		TenantPolicy: model.TenantPolicy{
			Status: model.TenantStatusEnabled,
			CustomParams: model.JSONObject{
				"tier":        "team-global",
				"team_order":  "global",
				"team_global": "team",
			},
			ModelCustomParams: model.JSONObject{
				"gpt-4o": map[string]any{"team_order": "model", "team_model": "team"},
			},
		},
		CreatedBy: root.Id,
	}
	require.NoError(t, db.Create(&team).Error)
	project := model.Project{
		TeamId:  team.Id,
		Name:    "LayerProject",
		OwnerId: root.Id,
		TenantPolicy: model.TenantPolicy{
			Status: model.TenantStatusEnabled,
			CustomParams: model.JSONObject{
				"tier":           "project-global",
				"project_global": "project",
			},
			ModelCustomParams: model.JSONObject{
				"gpt-4o": map[string]any{"project_model": "project"},
			},
		},
		CreatedBy: root.Id,
	}
	require.NoError(t, db.Create(&project).Error)

	require.NoError(t, db.Create(&model.Channel{
		Id:     1,
		Type:   constant.ChannelTypeOpenAI,
		Key:    "layer-key",
		Status: common.ChannelStatusEnabled,
		Name:   "layer-channel",
		Group:  "default",
		Models: "gpt-4o",
	}).Error)
	require.NoError(t, db.Create(&model.Ability{
		Group: "default", Model: "gpt-4o", ChannelId: 1, Enabled: true,
	}).Error)
	model.InvalidatePricingCache()

	publicRecord := model.Model{
		ModelName: "gpt-4o", Description: "public desc", Status: 1, SyncOfficial: 1,
		ModelInfo: model.JSONObject{"shared": "public", "public_only": "public", "tier": "public"},
	}
	require.NoError(t, db.Create(&publicRecord).Error)
	orgRecord := model.Model{
		ModelName: "gpt-4o", Description: "org desc", Status: 1, SyncOfficial: 1,
		ModelInfo:     model.JSONObject{"shared": "org-record", "org_record": "org"},
		ResourceScope: model.ResourceScope{OwnerScope: model.ResourceScopeOrganization, OwnerId: org.Id},
	}
	require.NoError(t, db.Create(&orgRecord).Error)
	teamRecord := model.Model{
		ModelName: "gpt-4o", Description: "team desc", Status: 1, SyncOfficial: 1,
		ModelInfo:     model.JSONObject{"shared": "team-record", "team_record": "team", "team_order": "record"},
		ResourceScope: model.ResourceScope{OwnerScope: model.ResourceScopeTeam, OwnerId: team.Id},
	}
	require.NoError(t, db.Create(&teamRecord).Error)

	fetchInfo := func(tenant *model.TenantContext) []tenantModelInfoItemPayload {
		t.Helper()
		recorder := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(recorder)
		ctx.Request = httptest.NewRequest(http.MethodGet, "/api/model/info", nil)
		common.SetContextKey(ctx, constant.ContextKeyUserGroup, "default")
		common.SetContextKey(ctx, constant.ContextKeyTenantInfo, tenant)
		GetModelInfo(ctx)
		require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
		var items []tenantModelInfoItemPayload
		requireTenantAPISuccess(t, recorder, &items)
		return items
	}

	orgOnly := &model.TenantContext{OrganizationId: org.Id, Organization: &org}
	items := fetchInfo(orgOnly)
	require.Len(t, items, 1)
	assert.Equal(t, "gpt-4o", items[0].ModelName)
	// 系统管理员分配给组织的参数低于组织管理员设置的组织模型记录，同键由记录覆盖。
	assert.Equal(t, map[string]any{
		"public_only": "public",
		"org_record":  "org",
		"org_global":  "org",
		"org_model":   "org",
		"shared":      "org-record",
		"tier":        "org-global",
	}, items[0].ModelInfo)
	assert.Equal(t, "org desc", items[0].Metadata.Description)

	full := &model.TenantContext{
		OrganizationId: org.Id,
		TeamId:         team.Id,
		ProjectId:      project.Id,
		Organization:   &org,
		Team:           &team,
		Project:        &project,
	}
	items = fetchInfo(full)
	require.Len(t, items, 1)
	assert.Equal(t, "gpt-4o", items[0].ModelName)
	// 每个层级先合并该层分配参数（按模型参数覆盖该层全局参数），再由该层归属模型记录覆盖；
	// 团队、项目越靠近用户，优先级越高。
	assert.Equal(t, map[string]any{
		"public_only":    "public",
		"org_record":     "org",
		"org_global":     "org",
		"org_model":      "org",
		"team_record":    "team",
		"team_global":    "team",
		"team_model":     "team",
		"project_global": "project",
		"project_model":  "project",
		"shared":         "team-record",
		"team_order":     "record",
		"tier":           "project-global",
	}, items[0].ModelInfo)
	assert.Equal(t, "team desc", items[0].Metadata.Description)
	assert.Equal(t, 0, items[0].Metadata.Id)
}

func TestTenantModelCustomParamsStayIndependent(t *testing.T) {
	t.Run("model record edits keep tenant params untouched", func(t *testing.T) {
		db := setupTenantTestDB(t)
		root := seedTenantUser(t, db, "independent-model-root", common.RoleRootUser)
		assigned := model.JSONObject{
			"gpt-4o":     map[string]any{"tier": "assigned", "shared": "assigned"},
			"keep-model": map[string]any{"keep": "yes"},
		}
		org := model.Organization{
			Name:         "IndependentModelOrg",
			TenantPolicy: model.TenantPolicy{Status: model.TenantStatusEnabled, ModelCustomParams: assigned},
			CreatedBy:    root.Id,
		}
		require.NoError(t, db.Create(&org).Error)
		otherOrg := model.Organization{
			Name:         "IndependentModelOtherOrg",
			TenantPolicy: model.TenantPolicy{Status: model.TenantStatusEnabled},
			CreatedBy:    root.Id,
		}
		require.NoError(t, db.Create(&otherOrg).Error)

		loadOrg := func(id int) model.Organization {
			t.Helper()
			var stored model.Organization
			require.NoError(t, db.First(&stored, id).Error)
			return stored
		}
		requireAssignedUntouched := func() {
			t.Helper()
			assert.Equal(t, assigned, loadOrg(org.Id).ModelCustomParams)
		}
		create := func(payload map[string]any) model.Model {
			t.Helper()
			_, recorder := callTenantHandler(t, http.MethodPost, "/api/models/", payload, root.Id, CreateModelMeta)
			var created model.Model
			requireTenantAPISuccess(t, recorder, &created)
			return created
		}
		update := func(payload map[string]any) model.Model {
			t.Helper()
			_, recorder := callTenantHandler(t, http.MethodPut, "/api/model/", payload, root.Id, UpdateModelMeta)
			var updated model.Model
			requireTenantAPISuccess(t, recorder, &updated)
			return updated
		}

		created := create(map[string]any{
			"model_name": "gpt-4o", "description": "org override", "status": 1, "sync_official": 1,
			"model_info":  map[string]any{"tier": "org", "shared": "record"},
			"owner_scope": model.ResourceScopeOrganization, "owner_id": org.Id,
		})
		assert.Equal(t, model.JSONObject{"tier": "org", "shared": "record"}, created.ModelInfo)
		requireAssignedUntouched()

		// 省略 model_info 的更新保留记录自身参数。
		updated := update(map[string]any{
			"id": created.Id, "model_name": "gpt-4o", "description": "renamed", "status": 1, "sync_official": 1,
		})
		assert.Equal(t, model.JSONObject{"tier": "org", "shared": "record"}, updated.ModelInfo)
		requireAssignedUntouched()

		updated = update(map[string]any{
			"id": created.Id, "model_name": "gpt-4o", "description": "updated", "status": 1, "sync_official": 1,
			"model_info": map[string]any{"tier": "org", "shared": "updated"},
		})
		assert.Equal(t, model.JSONObject{"tier": "org", "shared": "updated"}, updated.ModelInfo)
		requireAssignedUntouched()

		// 显式传空对象只清空记录自身参数，不影响组织分配的参数。
		cleared := update(map[string]any{
			"id": created.Id, "model_name": "gpt-4o", "description": "cleared", "status": 1, "sync_official": 1,
			"model_info": map[string]any{},
		})
		assert.Empty(t, cleared.ModelInfo)
		requireAssignedUntouched()

		// 迁移并改名不修改新旧组织的分配参数。
		moveRecord := create(map[string]any{
			"model_name": "move-model", "description": "move", "status": 1, "sync_official": 1,
			"model_info":  map[string]any{"move": "yes"},
			"owner_scope": model.ResourceScopeOrganization, "owner_id": org.Id,
		})
		moved := update(map[string]any{
			"id": moveRecord.Id, "model_name": "moved-model", "description": "moved", "status": 1, "sync_official": 1,
			"owner_scope": model.ResourceScopeOrganization, "owner_id": otherOrg.Id,
		})
		assert.Equal(t, model.ResourceScopeOrganization, moved.OwnerScope)
		assert.Equal(t, otherOrg.Id, moved.OwnerId)
		var storedMoved model.Model
		require.NoError(t, db.First(&storedMoved, moveRecord.Id).Error)
		assert.Equal(t, "moved-model", storedMoved.ModelName)
		assert.Equal(t, model.JSONObject{"move": "yes"}, storedMoved.ModelInfo)
		requireAssignedUntouched()
		assert.Empty(t, loadOrg(otherOrg.Id).ModelCustomParams)

		_, recorder := callTenantHandler(t, http.MethodDelete, "/api/models/"+strconv.Itoa(created.Id), nil, root.Id, DeleteModelMeta, gin.Param{Key: "id", Value: strconv.Itoa(created.Id)})
		requireTenantAPISuccess(t, recorder, nil)
		requireAssignedUntouched()
	})

	t.Run("entity policy updates keep model records untouched", func(t *testing.T) {
		db := setupTenantTestDB(t)
		root := seedTenantUser(t, db, "independent-entity-root", common.RoleRootUser)
		org := model.Organization{
			Name:         "IndependentPolicyOrg",
			TenantPolicy: model.TenantPolicy{Status: model.TenantStatusEnabled},
			CreatedBy:    root.Id,
		}
		require.NoError(t, db.Create(&org).Error)
		team := model.Team{
			OrganizationId: org.Id, Name: "IndependentPolicyTeam", OwnerId: root.Id,
			TenantPolicy: model.TenantPolicy{Status: model.TenantStatusEnabled}, CreatedBy: root.Id,
		}
		require.NoError(t, db.Create(&team).Error)
		project := model.Project{
			TeamId: team.Id, Name: "IndependentPolicyProject", OwnerId: root.Id,
			TenantPolicy: model.TenantPolicy{Status: model.TenantStatusEnabled}, CreatedBy: root.Id,
		}
		require.NoError(t, db.Create(&project).Error)

		orgRecord := model.Model{
			ModelName: "gpt-4o", Description: "org", ModelInfo: model.JSONObject{"tier": "org-record"}, Status: 1, SyncOfficial: 1,
			ResourceScope: model.ResourceScope{OwnerScope: model.ResourceScopeOrganization, OwnerId: org.Id},
		}
		teamRecord := model.Model{
			ModelName: "gpt-4o-mini", Description: "team", ModelInfo: model.JSONObject{"tier": "team-record"}, Status: 1, SyncOfficial: 1,
			ResourceScope: model.ResourceScope{OwnerScope: model.ResourceScopeTeam, OwnerId: team.Id},
		}
		projectRecord := model.Model{
			ModelName: "claude-3", Description: "project", ModelInfo: model.JSONObject{"tier": "project-record"}, Status: 1, SyncOfficial: 1,
			ResourceScope: model.ResourceScope{OwnerScope: model.ResourceScopeProject, OwnerId: project.Id},
		}
		for _, record := range []*model.Model{&orgRecord, &teamRecord, &projectRecord} {
			require.NoError(t, db.Create(record).Error)
		}
		loadModel := func(id int) model.Model {
			t.Helper()
			var stored model.Model
			require.NoError(t, db.First(&stored, id).Error)
			return stored
		}

		orgParam := gin.Param{Key: "id", Value: strconv.Itoa(org.Id)}
		_, recorder := callTenantHandler(t, http.MethodPut, "/api/organization/"+strconv.Itoa(org.Id), map[string]any{
			"model_custom_params": map[string]any{"gpt-4o": map[string]any{"tier": "org-assigned"}},
		}, root.Id, UpdateOrganization, orgParam)
		requireTenantAPISuccess(t, recorder, nil)
		assert.Equal(t, model.JSONObject{"tier": "org-record"}, loadModel(orgRecord.Id).ModelInfo)
		var storedOrg model.Organization
		require.NoError(t, db.First(&storedOrg, org.Id).Error)
		assert.Equal(t, map[string]any{"tier": "org-assigned"}, storedOrg.ModelCustomParams["gpt-4o"])

		// 组织管理员在模型页保存的自有参数写入组织实体，不新增模型记录或改动组织模型记录。
		orgAdmin := seedTenantUser(t, db, "independent-org-admin", common.RoleCommonUser)
		require.NoError(t, db.Create(&model.OrganizationMember{OrganizationId: org.Id, UserId: orgAdmin.Id, Role: model.OrganizationRoleAdmin}).Error)
		var modelsBefore, modelsAfter int64
		require.NoError(t, db.Model(&model.Model{}).Count(&modelsBefore).Error)
		_, recorder = callTenantHandler(t, http.MethodPut, "/api/organization/"+strconv.Itoa(org.Id), map[string]any{
			"own_model_custom_params": map[string]any{"gpt-4o": map[string]any{"tier": "org-own"}},
		}, orgAdmin.Id, UpdateOrganization, orgParam)
		requireTenantAPISuccess(t, recorder, nil)
		require.NoError(t, db.Model(&model.Model{}).Count(&modelsAfter).Error)
		assert.Equal(t, modelsBefore, modelsAfter)
		var ownOrg model.Organization
		require.NoError(t, db.First(&ownOrg, org.Id).Error)
		assert.Equal(t, map[string]any{"tier": "org-own"}, ownOrg.OwnModelCustomParams["gpt-4o"])
		assert.Equal(t, map[string]any{"tier": "org-assigned"}, ownOrg.ModelCustomParams["gpt-4o"])
		assert.Equal(t, model.JSONObject{"tier": "org-record"}, loadModel(orgRecord.Id).ModelInfo)

		teamParam := gin.Param{Key: "id", Value: strconv.Itoa(team.Id)}
		_, recorder = callTenantHandler(t, http.MethodPut, "/api/team/"+strconv.Itoa(team.Id), map[string]any{
			"model_custom_params": map[string]any{"gpt-4o-mini": map[string]any{"tier": "team-param"}},
		}, root.Id, UpdateTeam, teamParam)
		requireTenantAPISuccess(t, recorder, nil)
		assert.Equal(t, model.JSONObject{"tier": "team-record"}, loadModel(teamRecord.Id).ModelInfo)

		projectParam := gin.Param{Key: "id", Value: strconv.Itoa(project.Id)}
		_, recorder = callTenantHandler(t, http.MethodPut, "/api/project/"+strconv.Itoa(project.Id), map[string]any{
			"model_custom_params": map[string]any{"claude-3": map[string]any{"tier": "project-param"}},
		}, root.Id, UpdateProject, projectParam)
		requireTenantAPISuccess(t, recorder, nil)
		assert.Equal(t, model.JSONObject{"tier": "project-record"}, loadModel(projectRecord.Id).ModelInfo)
		var storedProject model.Project
		require.NoError(t, db.First(&storedProject, project.Id).Error)
		assert.Equal(t, map[string]any{"tier": "project-param"}, storedProject.ModelCustomParams["claude-3"])

		// 清空项目分配参数也不修改项目模型记录。
		_, recorder = callTenantHandler(t, http.MethodPut, "/api/project/"+strconv.Itoa(project.Id), map[string]any{
			"model_custom_params": map[string]any{},
		}, root.Id, UpdateProject, projectParam)
		requireTenantAPISuccess(t, recorder, nil)
		assert.Equal(t, model.JSONObject{"tier": "project-record"}, loadModel(projectRecord.Id).ModelInfo)
	})

	t.Run("stored layers merge by priority at runtime", func(t *testing.T) {
		db := setupTenantTestDB(t)
		withSelfUseModeEnabled(t)
		root := seedTenantUser(t, db, "priority-root", common.RoleRootUser)
		org := model.Organization{
			Name: "PriorityOrg",
			TenantPolicy: model.TenantPolicy{
				Status:               model.TenantStatusEnabled,
				ModelCustomParams:    model.JSONObject{"gpt-4o": map[string]any{"a": 2, "org_assigned": "yes"}},
				OwnModelCustomParams: model.JSONObject{"gpt-4o": map[string]any{"org_assigned": "own", "org_own": "yes"}},
			},
			CreatedBy: root.Id,
		}
		require.NoError(t, db.Create(&org).Error)
		team := model.Team{
			OrganizationId: org.Id, Name: "PriorityTeam", OwnerId: root.Id,
			TenantPolicy: model.TenantPolicy{
				Status:               model.TenantStatusEnabled,
				ModelCustomParams:    model.JSONObject{"gpt-4o": map[string]any{"a": 4, "team_assigned": "yes"}},
				OwnModelCustomParams: model.JSONObject{"gpt-4o": map[string]any{"team_assigned": "own", "team_own": "yes"}},
			},
			CreatedBy: root.Id,
		}
		require.NoError(t, db.Create(&team).Error)
		project := model.Project{
			TeamId: team.Id, Name: "PriorityProject", OwnerId: root.Id,
			TenantPolicy: model.TenantPolicy{
				Status:               model.TenantStatusEnabled,
				ModelCustomParams:    model.JSONObject{"gpt-4o": map[string]any{"a": 6, "project_assigned": "yes"}},
				OwnModelCustomParams: model.JSONObject{"gpt-4o": map[string]any{"project_assigned": "own", "project_own": "yes"}},
			},
			CreatedBy: root.Id,
		}
		require.NoError(t, db.Create(&project).Error)

		require.NoError(t, db.Create(&model.Channel{
			Id:     1,
			Type:   constant.ChannelTypeOpenAI,
			Key:    "priority-key",
			Status: common.ChannelStatusEnabled,
			Name:   "priority-channel",
			Group:  "default",
			Models: "gpt-4o",
		}).Error)
		require.NoError(t, db.Create(&model.Ability{
			Group: "default", Model: "gpt-4o", ChannelId: 1, Enabled: true,
		}).Error)
		model.InvalidatePricingCache()

		records := []model.Model{
			{ModelName: "gpt-4o", Description: "public", Status: 1, SyncOfficial: 1, ModelInfo: model.JSONObject{"a": 1, "b": 6}},
			{ModelName: "gpt-4o", Description: "org", Status: 1, SyncOfficial: 1, ModelInfo: model.JSONObject{"a": 3, "org_record": "yes"},
				ResourceScope: model.ResourceScope{OwnerScope: model.ResourceScopeOrganization, OwnerId: org.Id}},
			{ModelName: "gpt-4o", Description: "team", Status: 1, SyncOfficial: 1, ModelInfo: model.JSONObject{"a": 5},
				ResourceScope: model.ResourceScope{OwnerScope: model.ResourceScopeTeam, OwnerId: team.Id}},
			{ModelName: "gpt-4o", Description: "project", Status: 1, SyncOfficial: 1, ModelInfo: model.JSONObject{"a": 7, "project_record": "yes"},
				ResourceScope: model.ResourceScope{OwnerScope: model.ResourceScopeProject, OwnerId: project.Id}},
		}
		for i := range records {
			require.NoError(t, db.Create(&records[i]).Error)
		}
		// 写入各层记录不会修改实体上分配的参数。
		var storedOrg model.Organization
		require.NoError(t, db.First(&storedOrg, org.Id).Error)
		assert.Equal(t, map[string]any{"a": float64(2), "org_assigned": "yes"}, storedOrg.ModelCustomParams["gpt-4o"])

		recorder := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(recorder)
		ctx.Request = httptest.NewRequest(http.MethodGet, "/api/model/info", nil)
		common.SetContextKey(ctx, constant.ContextKeyUserGroup, "default")
		common.SetContextKey(ctx, constant.ContextKeyTenantInfo, &model.TenantContext{
			OrganizationId: org.Id,
			TeamId:         team.Id,
			ProjectId:      project.Id,
			Organization:   &org,
			Team:           &team,
			Project:        &project,
		})
		GetModelInfo(ctx)
		require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
		var items []tenantModelInfoItemPayload
		requireTenantAPISuccess(t, recorder, &items)
		require.Len(t, items, 1)
		// 每层先应用系统管理员分配参数，再应用该层管理员自有参数，最后应用该层归属模型记录；
		// 后应用的同键覆盖前面的值并保留其余键，团队、项目越靠近用户优先级越高。
		assert.Equal(t, map[string]any{
			"a":                float64(7),
			"b":                float64(6),
			"org_assigned":     "own",
			"org_own":          "yes",
			"org_record":       "yes",
			"team_assigned":    "own",
			"team_own":         "yes",
			"project_assigned": "own",
			"project_own":      "yes",
			"project_record":   "yes",
		}, items[0].ModelInfo)
	})
}

func TestTenantServiceAccountKeysAndTeamTokens(t *testing.T) {
	db := setupTenantTestDB(t)
	admin := seedTenantUser(t, db, "tenant-key-admin", common.RoleAdminUser)
	orgAdmin := seedTenantUser(t, db, "tenant-key-org-owner", common.RoleCommonUser)
	teamAdmin := seedTenantUser(t, db, "tenant-key-lead", common.RoleCommonUser)
	teamUser := seedTenantUser(t, db, "tenant-key-user", common.RoleCommonUser)
	outsider := seedTenantUser(t, db, "tenant-key-outsider", common.RoleCommonUser)
	now := common.GetTimestamp()

	org := model.Organization{
		Name:         "Acme",
		TenantPolicy: model.TenantPolicy{Status: model.TenantStatusEnabled, MaxBudget: -1},
		CreatedBy:    admin.Id,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	require.NoError(t, db.Create(&org).Error)
	require.NoError(t, db.Create(&model.OrganizationMember{OrganizationId: org.Id, UserId: orgAdmin.Id, Role: model.OrganizationRoleAdmin, CreatedAt: now}).Error)

	core := model.Team{
		OrganizationId:   org.Id,
		Name:             "Core",
		TeamMemberBudget: -1,
		TenantPolicy:     model.TenantPolicy{Status: model.TenantStatusEnabled, MaxBudget: -1},
		CreatedBy:        admin.Id,
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	require.NoError(t, db.Create(&core).Error)
	require.NoError(t, db.Create(&model.TeamMember{TeamId: core.Id, UserId: teamAdmin.Id, Role: model.TeamRoleAdmin, MaxBudgetInTeam: -1, CreatedAt: now}).Error)
	require.NoError(t, db.Create(&model.TeamMember{TeamId: core.Id, UserId: teamUser.Id, Role: model.TeamRoleUser, MaxBudgetInTeam: -1, CreatedAt: now}).Error)

	p1 := model.Project{TeamId: core.Id, Name: "P1", TenantPolicy: model.TenantPolicy{Status: model.TenantStatusEnabled, MaxBudget: -1}, CreatedBy: admin.Id, CreatedAt: now, UpdatedAt: now}
	require.NoError(t, db.Create(&p1).Error)
	p2 := model.Project{TeamId: core.Id, Name: "P2", TenantPolicy: model.TenantPolicy{Status: model.TenantStatusEnabled, MaxBudget: -1}, CreatedBy: admin.Id, CreatedAt: now, UpdatedAt: now}
	require.NoError(t, db.Create(&p2).Error)

	otherTeam := model.Team{Name: "Other", TeamMemberBudget: -1, TenantPolicy: model.TenantPolicy{Status: model.TenantStatusEnabled, MaxBudget: -1}, CreatedAt: now, UpdatedAt: now}
	require.NoError(t, db.Create(&otherTeam).Error)
	otherProject := model.Project{TeamId: otherTeam.Id, Name: "OtherP", TenantPolicy: model.TenantPolicy{Status: model.TenantStatusEnabled, MaxBudget: -1}, CreatedAt: now, UpdatedAt: now}
	require.NoError(t, db.Create(&otherProject).Error)

	addToken := func(userID int, body map[string]any) tokenAPIResponse {
		t.Helper()
		_, recorder := callTenantHandler(t, http.MethodPost, "/api/token/", body, userID, AddToken)
		require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
		return decodeAPIResponse(t, recorder)
	}
	updateToken := func(userID int, target string, body map[string]any) tokenAPIResponse {
		t.Helper()
		_, recorder := callTenantHandler(t, http.MethodPut, target, body, userID, UpdateToken)
		require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
		return decodeAPIResponse(t, recorder)
	}
	findToken := func(name string) *model.Token {
		t.Helper()
		var token model.Token
		require.NoError(t, db.Where("name = ?", name).First(&token).Error)
		return &token
	}
	getUsage := func(key string) map[string]any {
		t.Helper()
		recorder := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(recorder)
		ctx.Request = httptest.NewRequest(http.MethodGet, "/api/token/usage", nil)
		ctx.Request.Header.Set("Authorization", "Bearer sk-"+key)
		GetTokenUsage(ctx)
		require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
		var payload struct {
			Code    bool           `json:"code"`
			Message string         `json:"message"`
			Data    map[string]any `json:"data"`
		}
		require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &payload))
		require.True(t, payload.Code, recorder.Body.String())
		return payload.Data
	}

	t.Run("AddTokenValidation", func(t *testing.T) {
		for _, tc := range []struct {
			name    string
			userID  int
			body    map[string]any
			message string
		}{
			{name: "service account needs team", userID: teamAdmin.Id, body: map[string]any{"name": "sa-no-team", "is_service_account": true}, message: "A service account key requires a team or organization"},
			{name: "project needs team", userID: teamAdmin.Id, body: map[string]any{"name": "p-no-team", "project_id": p1.Id}, message: "Project requires a team"},
			{name: "negative team", userID: teamAdmin.Id, body: map[string]any{"name": "neg-team", "team_id": -1}, message: "Invalid parameters"},
			{name: "negative project", userID: teamAdmin.Id, body: map[string]any{"name": "neg-project", "team_id": core.Id, "project_id": -1}, message: "Invalid parameters"},
			{name: "missing team", userID: teamAdmin.Id, body: map[string]any{"name": "no-team", "team_id": 99999}, message: "Team not found"},
			{name: "outsider team", userID: outsider.Id, body: map[string]any{"name": "outsider-key", "team_id": core.Id}, message: "Team not found"},
			{name: "member service account", userID: teamUser.Id, body: map[string]any{"name": "user-sa", "team_id": core.Id, "is_service_account": true}, message: "Only team admins can create service account keys"},
			{name: "project from other team", userID: teamAdmin.Id, body: map[string]any{"name": "wrong-project", "team_id": core.Id, "project_id": otherProject.Id, "is_service_account": true}, message: "Project not found"},
			{name: "org admin not member", userID: orgAdmin.Id, body: map[string]any{"name": "orgadmin-key", "team_id": core.Id}, message: "You are not a member of this team"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				resp := addToken(tc.userID, tc.body)
				require.False(t, resp.Success, resp.Message)
				assert.Equal(t, tc.message, resp.Message)
			})
		}
	})

	saResp := addToken(teamAdmin.Id, map[string]any{
		"name":               "sa-key",
		"expired_time":       -1,
		"unlimited_quota":    true,
		"team_id":            core.Id,
		"project_id":         p1.Id,
		"is_service_account": true,
		"group":              "default",
	})
	require.True(t, saResp.Success, saResp.Message)
	adminResp := addToken(teamAdmin.Id, map[string]any{
		"name":            "admin-key",
		"expired_time":    -1,
		"unlimited_quota": true,
		"team_id":         core.Id,
		"project_id":      p1.Id,
		"group":           "default",
	})
	require.True(t, adminResp.Success, adminResp.Message)
	userResp := addToken(teamUser.Id, map[string]any{
		"name":            "user-key",
		"expired_time":    -1,
		"unlimited_quota": true,
		"team_id":         core.Id,
		"group":           "default",
	})
	require.True(t, userResp.Success, userResp.Message)

	t.Run("AddTokenOwnership", func(t *testing.T) {
		saToken := findToken("sa-key")
		assert.Equal(t, 0, saToken.UserId)
		assert.Equal(t, core.Id, saToken.TeamId)
		assert.Equal(t, p1.Id, saToken.ProjectId)
		assert.False(t, saToken.AllowUserQuotaQuery)
		assert.NotEmpty(t, saToken.Key)
		adminToken := findToken("admin-key")
		assert.Equal(t, teamAdmin.Id, adminToken.UserId)
		assert.Equal(t, core.Id, adminToken.TeamId)
		assert.Equal(t, p1.Id, adminToken.ProjectId)
		assert.True(t, adminToken.AllowUserQuotaQuery)
		userToken := findToken("user-key")
		assert.Equal(t, teamUser.Id, userToken.UserId)
		assert.Equal(t, core.Id, userToken.TeamId)
		assert.Equal(t, 0, userToken.ProjectId)
		assert.True(t, userToken.AllowUserQuotaQuery)
	})

	saKey := findToken("sa-key")
	adminKey := findToken("admin-key")
	userKey := findToken("user-key")

	t.Run("GetTokenUsageRespectsAllowUserQuotaQuery", func(t *testing.T) {
		saData := getUsage(saKey.Key)
		assert.Equal(t, "token_usage", saData["object"])
		assert.Equal(t, "sa-key", saData["name"])
		assert.NotContains(t, saData, "user_quota")
		assert.Equal(t, float64(0), saData["total_used"])

		adminData := getUsage(adminKey.Key)
		assert.Equal(t, "admin-key", adminData["name"])
		require.Contains(t, adminData, "user_quota")
		userQuota, ok := adminData["user_quota"].(map[string]any)
		require.True(t, ok)
		assert.Equal(t, float64(teamAdmin.Quota), userQuota["total_available"])
		assert.Equal(t, float64(teamAdmin.UsedQuota), userQuota["total_used"])
	})

	t.Run("UpdateTokenTeamManagedRules", func(t *testing.T) {
		statusResp := updateToken(teamAdmin.Id, "/api/token/?status_only=true", map[string]any{
			"id":     saKey.Id,
			"status": common.TokenStatusDisabled,
		})
		require.True(t, statusResp.Success, statusResp.Message)
		assert.Equal(t, common.TokenStatusDisabled, findToken("sa-key").Status)

		statusResp = updateToken(teamAdmin.Id, "/api/token/?status_only=true", map[string]any{
			"id":     saKey.Id,
			"status": common.TokenStatusEnabled,
		})
		require.True(t, statusResp.Success, statusResp.Message)
		assert.Equal(t, common.TokenStatusEnabled, findToken("sa-key").Status)

		invalidStatusResp := updateToken(teamAdmin.Id, "/api/token/?status_only=true", map[string]any{
			"id":     saKey.Id,
			"status": 99,
		})
		require.False(t, invalidStatusResp.Success)
		assert.Equal(t, "Invalid token status", invalidStatusResp.Message)

		require.NoError(t, db.Model(&model.Token{}).Where("id = ?", saKey.Id).Updates(map[string]any{
			"status":          common.TokenStatusExhausted,
			"remain_quota":    0,
			"unlimited_quota": false,
		}).Error)
		exhaustedResp := updateToken(teamAdmin.Id, "/api/token/?status_only=true", map[string]any{
			"id":     saKey.Id,
			"status": common.TokenStatusEnabled,
		})
		require.False(t, exhaustedResp.Success)
		assert.Equal(t, "Token quota is exhausted and cannot be enabled. Please modify the remaining quota or set it to unlimited", exhaustedResp.Message)
		assert.Equal(t, common.TokenStatusExhausted, findToken("sa-key").Status)
		require.NoError(t, db.Model(&model.Token{}).Where("id = ?", saKey.Id).Updates(map[string]any{
			"status":          common.TokenStatusEnabled,
			"unlimited_quota": true,
		}).Error)

		memberStatusResp := updateToken(teamUser.Id, "/api/token/?status_only=true", map[string]any{
			"id":     saKey.Id,
			"status": common.TokenStatusDisabled,
		})
		require.False(t, memberStatusResp.Success)
		assert.NotEmpty(t, memberStatusResp.Message)
		assert.Equal(t, common.TokenStatusEnabled, findToken("sa-key").Status)

		// A team admin sending no project change receives the masked token as-is.
		for _, body := range []map[string]any{
			{"id": saKey.Id},
			{"id": saKey.Id, "project_id": p1.Id},
		} {
			resp := updateToken(teamAdmin.Id, "/api/token/", body)
			require.True(t, resp.Success, resp.Message)
			var payload tenantTokenPayload
			require.NoError(t, common.Unmarshal(resp.Data, &payload))
			assert.Equal(t, saKey.Id, payload.Id)
			assert.Equal(t, p1.Id, payload.ProjectId)
			assert.True(t, payload.IsServiceAccount)
			assert.Contains(t, payload.Key, "****")
			assert.NotEqual(t, saKey.Key, payload.Key)
		}

		// Personal member keys stay private to their creator even for team admins.
		ownedMoveResp := updateToken(teamAdmin.Id, "/api/token/", map[string]any{
			"id":         userKey.Id,
			"project_id": p2.Id,
		})
		require.False(t, ownedMoveResp.Success)
		assert.Equal(t, 0, findToken("user-key").ProjectId)

		selfMoveResp := updateToken(teamUser.Id, "/api/token/", map[string]any{
			"id":              userKey.Id,
			"name":            "user-key",
			"expired_time":    -1,
			"unlimited_quota": true,
			"status":          common.TokenStatusEnabled,
			"team_id":         core.Id,
			"project_id":      p2.Id,
			"group":           "default",
		})
		require.True(t, selfMoveResp.Success, selfMoveResp.Message)
		var selfMovePayload tenantTokenPayload
		require.NoError(t, common.Unmarshal(selfMoveResp.Data, &selfMovePayload))
		assert.Equal(t, p2.Id, selfMovePayload.ProjectId)
		userKey = findToken("user-key")
		assert.Equal(t, p2.Id, userKey.ProjectId)
		assert.Equal(t, core.Id, userKey.TeamId)

		for _, tc := range []struct {
			name    string
			project int
			message string
		}{
			{name: "missing project", project: 99999, message: "Project not found"},
			{name: "other team project", project: otherProject.Id, message: "Project not found"},
			{name: "negative project", project: -1, message: "Invalid parameters"},
		} {
			resp := updateToken(teamAdmin.Id, "/api/token/", map[string]any{
				"id":         saKey.Id,
				"project_id": tc.project,
			})
			require.False(t, resp.Success, tc.name)
			assert.Equal(t, tc.message, resp.Message, tc.name)
		}

		deniedResp := updateToken(teamUser.Id, "/api/token/", map[string]any{
			"id":         saKey.Id,
			"project_id": p2.Id,
		})
		require.False(t, deniedResp.Success)
		assert.NotEmpty(t, deniedResp.Message)
		assert.Equal(t, p1.Id, findToken("sa-key").ProjectId)

		moveSAResp := updateToken(teamAdmin.Id, "/api/token/", map[string]any{
			"id":         saKey.Id,
			"project_id": p2.Id,
		})
		require.True(t, moveSAResp.Success, moveSAResp.Message)
		var moveSAPayload tenantTokenPayload
		require.NoError(t, common.Unmarshal(moveSAResp.Data, &moveSAPayload))
		assert.Equal(t, p2.Id, moveSAPayload.ProjectId)
		saKey = findToken("sa-key")
		assert.Equal(t, p2.Id, saKey.ProjectId)
	})

	t.Run("UpdateTokenOwnerRules", func(t *testing.T) {
		teamChangeResp := updateToken(teamAdmin.Id, "/api/token/", map[string]any{
			"id":              adminKey.Id,
			"name":            "admin-key",
			"expired_time":    -1,
			"unlimited_quota": true,
			"team_id":         core.Id + 100,
			"group":           "default",
		})
		require.False(t, teamChangeResp.Success)
		assert.Equal(t, "Team cannot be changed after the token is created", teamChangeResp.Message)

		wrongProjectResp := updateToken(teamAdmin.Id, "/api/token/", map[string]any{
			"id":              adminKey.Id,
			"name":            "admin-key",
			"expired_time":    -1,
			"unlimited_quota": true,
			"team_id":         core.Id,
			"project_id":      otherProject.Id,
			"group":           "default",
		})
		require.False(t, wrongProjectResp.Success)
		assert.Equal(t, "Project not found", wrongProjectResp.Message)

		ownerUpdate := func(projectID int) tokenAPIResponse {
			t.Helper()
			return updateToken(teamAdmin.Id, "/api/token/", map[string]any{
				"id":              adminKey.Id,
				"name":            "admin-key",
				"expired_time":    -1,
				"unlimited_quota": true,
				"status":          common.TokenStatusEnabled,
				"team_id":         core.Id,
				"project_id":      projectID,
				"group":           "default",
			})
		}
		resp := ownerUpdate(p2.Id)
		require.True(t, resp.Success, resp.Message)
		var payload tenantTokenPayload
		require.NoError(t, common.Unmarshal(resp.Data, &payload))
		assert.Equal(t, p2.Id, payload.ProjectId)
		assert.Equal(t, teamAdmin.Id, payload.UserId)
		assert.False(t, payload.IsServiceAccount)
		adminKey = findToken("admin-key")
		assert.Equal(t, p2.Id, adminKey.ProjectId)

		resp = ownerUpdate(p1.Id)
		require.True(t, resp.Success, resp.Message)
		require.NoError(t, common.Unmarshal(resp.Data, &payload))
		assert.Equal(t, p1.Id, payload.ProjectId)
		adminKey = findToken("admin-key")
		assert.Equal(t, p1.Id, adminKey.ProjectId)
	})

	t.Run("GetTokenPermissions", func(t *testing.T) {
		idParam := gin.Param{Key: "id", Value: strconv.Itoa(saKey.Id)}
		_, rec := callTenantHandler(t, http.MethodGet, "/api/token/1", nil, teamAdmin.Id, GetToken, idParam)
		var saPayload tenantTokenPayload
		requireTenantAPISuccess(t, rec, &saPayload)
		assert.Equal(t, saKey.Id, saPayload.Id)
		assert.True(t, saPayload.IsServiceAccount)
		assert.Contains(t, saPayload.Key, "****")
		assert.NotEqual(t, saKey.Key, saPayload.Key)
		assert.NotContains(t, rec.Body.String(), saKey.Key)

		_, rec = callTenantHandler(t, http.MethodGet, "/api/token/1", nil, teamUser.Id, GetToken, idParam)
		resp := decodeAPIResponse(t, rec)
		require.False(t, resp.Success)
		assert.NotContains(t, rec.Body.String(), saKey.Key)

		userIDParam := gin.Param{Key: "id", Value: strconv.Itoa(userKey.Id)}
		_, rec = callTenantHandler(t, http.MethodGet, "/api/token/1", nil, teamUser.Id, GetToken, userIDParam)
		var userPayload tenantTokenPayload
		requireTenantAPISuccess(t, rec, &userPayload)
		assert.Equal(t, userKey.Id, userPayload.Id)
		assert.False(t, userPayload.IsServiceAccount)
		assert.NotEqual(t, userKey.Key, userPayload.Key)

		_, rec = callTenantHandler(t, http.MethodGet, "/api/token/1", nil, teamAdmin.Id, GetToken, userIDParam)
		resp = decodeAPIResponse(t, rec)
		require.False(t, resp.Success)

		// Organization admins can inspect organization-level service account keys.
		orgResp := addToken(orgAdmin.Id, map[string]any{
			"name":               "org-sa-key",
			"expired_time":       -1,
			"unlimited_quota":    true,
			"organization_id":    org.Id,
			"is_service_account": true,
			"group":              "default",
		})
		require.True(t, orgResp.Success, orgResp.Message)
		orgToken := findToken("org-sa-key")
		orgParam := gin.Param{Key: "id", Value: strconv.Itoa(orgToken.Id)}
		_, rec = callTenantHandler(t, http.MethodGet, "/api/token/1", nil, orgAdmin.Id, GetToken, orgParam)
		var orgPayload tenantTokenPayload
		requireTenantAPISuccess(t, rec, &orgPayload)
		assert.Equal(t, orgToken.Id, orgPayload.Id)
		assert.True(t, orgPayload.IsServiceAccount)
		assert.Equal(t, org.Id, orgPayload.OrganizationId)
	})

	t.Run("GetTokenKeyPermissions", func(t *testing.T) {
		idParam := gin.Param{Key: "id", Value: strconv.Itoa(saKey.Id)}
		_, rec := callTenantHandler(t, http.MethodPost, "/api/token/1/key", nil, teamAdmin.Id, GetTokenKey, idParam)
		var keyPayload tokenKeyResponse
		requireTenantAPISuccess(t, rec, &keyPayload)
		assert.Equal(t, saKey.Key, keyPayload.Key)

		_, rec = callTenantHandler(t, http.MethodPost, "/api/token/1/key", nil, teamUser.Id, GetTokenKey, idParam)
		resp := decodeAPIResponse(t, rec)
		require.False(t, resp.Success)
		assert.NotContains(t, rec.Body.String(), saKey.Key)
	})

	t.Run("GetTeamTokensListing", func(t *testing.T) {
		coreParam := gin.Param{Key: "id", Value: strconv.Itoa(core.Id)}
		_, rec := callTenantHandler(t, http.MethodGet, "/api/team/1/tokens", nil, teamAdmin.Id, GetTeamTokens, coreParam)
		var page tenantPage[tenantTokenPayload]
		requireTenantAPISuccess(t, rec, &page)
		assert.Equal(t, 1, page.Total)
		require.Len(t, page.Items, 1)
		saItem := page.Items[0]
		assert.Contains(t, saItem.Key, "****")
		assert.Equal(t, "sa-key", saItem.Name)
		assert.True(t, saItem.IsServiceAccount)
		assert.Equal(t, 0, saItem.UserId)
		assert.Equal(t, p2.Id, saItem.ProjectId)

		_, rec = callTenantHandler(t, http.MethodGet, "/api/team/1/tokens", nil, admin.Id, GetTeamTokens, coreParam)
		var adminPage tenantPage[tenantTokenPayload]
		requireTenantAPISuccess(t, rec, &adminPage)
		assert.Equal(t, 1, adminPage.Total)

		_, rec = callTenantHandler(t, http.MethodGet, "/api/team/1/tokens?project_id="+strconv.Itoa(p1.Id), nil, teamAdmin.Id, GetTeamTokens, coreParam)
		var p1Page tenantPage[tenantTokenPayload]
		requireTenantAPISuccess(t, rec, &p1Page)
		assert.Equal(t, 0, p1Page.Total)
		assert.Empty(t, p1Page.Items)

		_, rec = callTenantHandler(t, http.MethodGet, "/api/team/1/tokens?project_id="+strconv.Itoa(p2.Id), nil, teamAdmin.Id, GetTeamTokens, coreParam)
		var p2Page tenantPage[tenantTokenPayload]
		requireTenantAPISuccess(t, rec, &p2Page)
		assert.Equal(t, 1, p2Page.Total)

		_, rec = callTenantHandler(t, http.MethodGet, "/api/team/1/tokens?project_id=bad", nil, teamAdmin.Id, GetTeamTokens, coreParam)
		requireTenantAPIFailure(t, rec, http.StatusBadRequest, "Invalid parameters")

		_, rec = callTenantHandler(t, http.MethodGet, "/api/team/1/tokens", nil, teamUser.Id, GetTeamTokens, coreParam)
		requireTenantAPIFailure(t, rec, http.StatusForbidden, "Permission denied")

		_, rec = callTenantHandler(t, http.MethodGet, "/api/team/1/tokens", nil, outsider.Id, GetTeamTokens, coreParam)
		requireTenantAPIFailure(t, rec, http.StatusNotFound, "Team not found")
	})

	t.Run("DeleteTokenPermissions", func(t *testing.T) {
		tmpResp := addToken(teamUser.Id, map[string]any{
			"name":            "tmp-key",
			"expired_time":    -1,
			"unlimited_quota": true,
			"team_id":         core.Id,
			"group":           "default",
		})
		require.True(t, tmpResp.Success, tmpResp.Message)
		tmp := findToken("tmp-key")

		// Team admins cannot delete a member's personal key.
		_, rec := callTenantHandler(t, http.MethodDelete, "/api/token/1", nil, teamAdmin.Id, DeleteToken, gin.Param{Key: "id", Value: strconv.Itoa(tmp.Id)})
		resp := decodeAPIResponse(t, rec)
		assert.False(t, resp.Success)
		_, err := model.GetTokenById(tmp.Id)
		assert.NoError(t, err)

		_, rec = callTenantHandler(t, http.MethodDelete, "/api/token/1", nil, teamUser.Id, DeleteToken, gin.Param{Key: "id", Value: strconv.Itoa(tmp.Id)})
		requireTenantAPISuccess(t, rec, nil)
		_, err = model.GetTokenById(tmp.Id)
		assert.ErrorIs(t, err, gorm.ErrRecordNotFound)

		_, rec = callTenantHandler(t, http.MethodDelete, "/api/token/1", nil, teamUser.Id, DeleteToken, gin.Param{Key: "id", Value: strconv.Itoa(saKey.Id)})
		resp = decodeAPIResponse(t, rec)
		assert.False(t, resp.Success)
		_, err = model.GetTokenById(saKey.Id)
		assert.NoError(t, err)
	})

	t.Run("DeleteTeamMemberCleanup", func(t *testing.T) {
		coreParam := gin.Param{Key: "id", Value: strconv.Itoa(core.Id)}
		_, rec := callTenantHandler(t, http.MethodDelete, "/api/team/1/members/abc", nil, teamAdmin.Id, DeleteTeamMember, coreParam, gin.Param{Key: "user_id", Value: "abc"})
		requireTenantAPIFailure(t, rec, http.StatusBadRequest, "Invalid parameters")
		_, rec = callTenantHandler(t, http.MethodDelete, "/api/team/1/members/99999", nil, teamAdmin.Id, DeleteTeamMember, coreParam, gin.Param{Key: "user_id", Value: "99999"})
		requireTenantAPIFailure(t, rec, http.StatusNotFound, "Member not found")
		_, rec = callTenantHandler(t, http.MethodDelete, "/api/team/1/members/1", nil, teamUser.Id, DeleteTeamMember, coreParam, gin.Param{Key: "user_id", Value: strconv.Itoa(teamUser.Id)})
		requireTenantAPIFailure(t, rec, http.StatusForbidden, "Permission denied")
		_, rec = callTenantHandler(t, http.MethodDelete, "/api/team/1/members/1", nil, outsider.Id, DeleteTeamMember, coreParam, gin.Param{Key: "user_id", Value: strconv.Itoa(teamUser.Id)})
		requireTenantAPIFailure(t, rec, http.StatusNotFound, "Team not found")

		_, rec = callTenantHandler(t, http.MethodDelete, "/api/team/1/members/1", nil, teamAdmin.Id, DeleteTeamMember, coreParam, gin.Param{Key: "user_id", Value: strconv.Itoa(teamUser.Id)})
		var removed struct {
			RemovedTokens int `json:"removed_tokens"`
		}
		requireTenantAPISuccess(t, rec, &removed)
		assert.Equal(t, 1, removed.RemovedTokens)

		_, err := model.GetTeamMember(core.Id, teamUser.Id)
		assert.ErrorIs(t, err, gorm.ErrRecordNotFound)
		_, err = model.GetTokenById(userKey.Id)
		assert.ErrorIs(t, err, gorm.ErrRecordNotFound)
		_, err = model.GetTokenById(saKey.Id)
		assert.NoError(t, err)
		_, err = model.GetTokenById(adminKey.Id)
		assert.NoError(t, err)
	})
}

type tenantQuotaBalancePayload struct {
	Grant    model.TenantQuotaGrant `json:"grant"`
	Quota    int64                  `json:"quota"`
	QuotaOut int64                  `json:"quota_out"`
}

type tenantQuotaSummaryPayload struct {
	TargetType       string                             `json:"target_type"`
	TargetId         int                                `json:"target_id"`
	MaxBudget        int64                              `json:"max_budget"`
	Unlimited        bool                               `json:"unlimited"`
	TotalQuota       int64                              `json:"total_quota"`
	Quota            int64                              `json:"quota"`
	QuotaOut         int64                              `json:"quota_out"`
	Grants           []*model.TenantQuotaGrant          `json:"grants"`
	AllocatedTargets []model.TenantQuotaAllocatedTarget `json:"allocated_targets"`
}

func TestTenantQuotaManagement(t *testing.T) {
	db := setupTenantTestDB(t)
	admin := seedTenantUser(t, db, "tenant-quota-admin", common.RoleAdminUser)
	root := seedTenantUser(t, db, "tenant-quota-root", common.RoleRootUser)
	orgAdmin := seedTenantUser(t, db, "tenant-quota-org-owner", common.RoleCommonUser)
	orgMember := seedTenantUser(t, db, "tenant-quota-org-member", common.RoleCommonUser)
	teamAdmin := seedTenantUser(t, db, "tenant-quota-team-lead", common.RoleCommonUser)
	teamUser := seedTenantUser(t, db, "tenant-quota-team-user", common.RoleCommonUser)
	outsider := seedTenantUser(t, db, "tenant-quota-outsider", common.RoleCommonUser)
	now := common.GetTimestamp()

	org := model.Organization{
		Name:         "QuotaOrg",
		TenantPolicy: model.TenantPolicy{Status: model.TenantStatusEnabled, MaxBudget: -1},
		CreatedBy:    admin.Id,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	require.NoError(t, db.Create(&org).Error)
	otherOrg := model.Organization{
		Name:         "OtherQuotaOrg",
		TenantPolicy: model.TenantPolicy{Status: model.TenantStatusEnabled, MaxBudget: -1},
		CreatedBy:    admin.Id,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	require.NoError(t, db.Create(&otherOrg).Error)
	// max_budget defaults to -1 on insert; keep both organizations budget-limited
	// so existing over-allocation assertions keep exercising finite pools.
	require.NoError(t, db.Model(&model.Organization{}).Where("id = ?", org.Id).Update("max_budget", int64(0)).Error)
	require.NoError(t, db.Model(&model.Organization{}).Where("id = ?", otherOrg.Id).Update("max_budget", int64(0)).Error)
	org.MaxBudget = 0
	otherOrg.MaxBudget = 0

	orgAdminMember := model.OrganizationMember{OrganizationId: org.Id, UserId: orgAdmin.Id, Role: model.OrganizationRoleAdmin, MaxBudget: -1, CreatedAt: now}
	require.NoError(t, db.Create(&orgAdminMember).Error)
	orgMemberRecord := model.OrganizationMember{OrganizationId: org.Id, UserId: orgMember.Id, Role: model.OrganizationRoleMember, MaxBudget: -1, CreatedAt: now}
	require.NoError(t, db.Create(&orgMemberRecord).Error)

	team := model.Team{
		OrganizationId:   org.Id,
		Name:             "QuotaTeam",
		TeamMemberBudget: -1,
		TenantPolicy:     model.TenantPolicy{Status: model.TenantStatusEnabled, MaxBudget: -1},
		CreatedBy:        admin.Id,
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	require.NoError(t, db.Create(&team).Error)
	teamAdminMember := model.TeamMember{TeamId: team.Id, UserId: teamAdmin.Id, Role: model.TeamRoleAdmin, MaxBudgetInTeam: -1, CreatedAt: now}
	require.NoError(t, db.Create(&teamAdminMember).Error)
	teamUserMember := model.TeamMember{TeamId: team.Id, UserId: teamUser.Id, Role: model.TeamRoleUser, MaxBudgetInTeam: -1, CreatedAt: now}
	require.NoError(t, db.Create(&teamUserMember).Error)
	otherTeam := model.Team{
		OrganizationId:   otherOrg.Id,
		Name:             "OtherQuotaTeam",
		TeamMemberBudget: -1,
		TenantPolicy:     model.TenantPolicy{Status: model.TenantStatusEnabled, MaxBudget: -1},
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	require.NoError(t, db.Create(&otherTeam).Error)

	project := model.Project{
		TeamId:       team.Id,
		Name:         "QuotaProject",
		TenantPolicy: model.TenantPolicy{Status: model.TenantStatusEnabled, MaxBudget: -1},
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	require.NoError(t, db.Create(&project).Error)
	projectMember := model.ProjectMember{ProjectId: project.Id, UserId: teamUser.Id, Role: model.ProjectRoleMember, MaxBudget: -1, CreatedAt: now}
	require.NoError(t, db.Create(&projectMember).Error)

	addToken := func(userID int, body map[string]any) tokenAPIResponse {
		t.Helper()
		_, recorder := callTenantHandler(t, http.MethodPost, "/api/token/", body, userID, AddToken)
		require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
		return decodeAPIResponse(t, recorder)
	}
	findToken := func(name string) *model.Token {
		t.Helper()
		var token model.Token
		require.NoError(t, db.Where("name = ?", name).First(&token).Error)
		return &token
	}

	t.Run("OrganizationKeys", func(t *testing.T) {
		outsiderResp := addToken(outsider.Id, map[string]any{
			"name":            "org-outsider-key",
			"organization_id": org.Id,
			"group":           "default",
		})
		require.False(t, outsiderResp.Success)
		assert.Equal(t, "You are not a member of this organization", outsiderResp.Message)

		orgMemberSAResp := addToken(orgMember.Id, map[string]any{
			"name":               "org-member-sa",
			"organization_id":    org.Id,
			"is_service_account": true,
			"group":              "default",
		})
		require.False(t, orgMemberSAResp.Success)
		assert.Equal(t, "Only organization admins can create service account keys", orgMemberSAResp.Message)

		mixedOrgResp := addToken(teamAdmin.Id, map[string]any{
			"name":            "mixed-org-key",
			"team_id":         team.Id,
			"organization_id": otherOrg.Id,
			"group":           "default",
		})
		require.False(t, mixedOrgResp.Success)
		assert.Equal(t, "Organization not found", mixedOrgResp.Message)

		missingOrgResp := addToken(orgMember.Id, map[string]any{
			"name":            "org-member-missing",
			"organization_id": org.Id + 100,
			"group":           "default",
		})
		require.False(t, missingOrgResp.Success)
		assert.Equal(t, "Organization not found", missingOrgResp.Message)

		orgSAResp := addToken(orgAdmin.Id, map[string]any{
			"name":               "org-sa-key",
			"expired_time":       -1,
			"unlimited_quota":    true,
			"organization_id":    org.Id,
			"is_service_account": true,
			"group":              "default",
		})
		require.True(t, orgSAResp.Success, orgSAResp.Message)
		orgSAKey := findToken("org-sa-key")
		assert.Equal(t, 0, orgSAKey.UserId)
		assert.Equal(t, 0, orgSAKey.TeamId)
		assert.Equal(t, 0, orgSAKey.ProjectId)
		assert.Equal(t, org.Id, orgSAKey.OrganizationId)
		assert.False(t, orgSAKey.AllowUserQuotaQuery)

		orgMemberResp := addToken(orgMember.Id, map[string]any{
			"name":            "org-member-key",
			"expired_time":    -1,
			"unlimited_quota": true,
			"organization_id": org.Id,
			"group":           "default",
		})
		require.True(t, orgMemberResp.Success, orgMemberResp.Message)
		orgMemberKey := findToken("org-member-key")
		assert.Equal(t, orgMember.Id, orgMemberKey.UserId)
		assert.Equal(t, 0, orgMemberKey.TeamId)
		assert.Equal(t, 0, orgMemberKey.ProjectId)
		assert.Equal(t, org.Id, orgMemberKey.OrganizationId)

		teamWithOrgResp := addToken(teamAdmin.Id, map[string]any{
			"name":            "team-with-org-key",
			"expired_time":    -1,
			"unlimited_quota": true,
			"team_id":         team.Id,
			"organization_id": org.Id,
			"group":           "default",
		})
		require.True(t, teamWithOrgResp.Success, teamWithOrgResp.Message)
		teamWithOrgKey := findToken("team-with-org-key")
		assert.Equal(t, team.Id, teamWithOrgKey.TeamId)
		assert.Equal(t, 0, teamWithOrgKey.OrganizationId)

		orgParam := gin.Param{Key: "id", Value: strconv.Itoa(org.Id)}
		_, rec := callTenantHandler(t, http.MethodGet, "/api/organization/1/tokens", nil, orgAdmin.Id, GetOrganizationTokens, orgParam)
		var page tenantPage[tenantTokenPayload]
		requireTenantAPISuccess(t, rec, &page)
		assert.Equal(t, 1, page.Total)
		require.Len(t, page.Items, 1)
		assert.Equal(t, "org-sa-key", page.Items[0].Name)
		assert.True(t, page.Items[0].IsServiceAccount)
		assert.Contains(t, page.Items[0].Key, "****")

		_, rec = callTenantHandler(t, http.MethodGet, "/api/organization/1/tokens", nil, orgMember.Id, GetOrganizationTokens, orgParam)
		requireTenantAPIFailure(t, rec, http.StatusForbidden, "Permission denied")
		_, rec = callTenantHandler(t, http.MethodGet, "/api/organization/1/tokens", nil, outsider.Id, GetOrganizationTokens, orgParam)
		requireTenantAPIFailure(t, rec, http.StatusNotFound, "Organization not found")

		keyParam := gin.Param{Key: "id", Value: strconv.Itoa(orgSAKey.Id)}
		_, rec = callTenantHandler(t, http.MethodPost, "/api/token/1/key", nil, orgMember.Id, GetTokenKey, keyParam)
		resp := decodeAPIResponse(t, rec)
		require.False(t, resp.Success)
		assert.NotContains(t, rec.Body.String(), orgSAKey.Key)
		_, rec = callTenantHandler(t, http.MethodPost, "/api/token/1/key", nil, orgAdmin.Id, GetTokenKey, keyParam)
		var keyPayload tokenKeyResponse
		requireTenantAPISuccess(t, rec, &keyPayload)
		assert.Equal(t, orgSAKey.Key, keyPayload.Key)

		_, rec = callTenantHandler(t, http.MethodPut, "/api/token/", map[string]any{"id": orgSAKey.Id}, teamAdmin.Id, UpdateToken)
		resp = decodeAPIResponse(t, rec)
		require.False(t, resp.Success)
		_, rec = callTenantHandler(t, http.MethodPut, "/api/token/", map[string]any{"id": orgSAKey.Id}, orgAdmin.Id, UpdateToken)
		requireTenantAPISuccess(t, rec, nil)

		// Personal member keys stay private to their creator; organization admins cannot delete them.
		_, rec = callTenantHandler(t, http.MethodDelete, "/api/token/1", nil, orgAdmin.Id, DeleteToken, gin.Param{Key: "id", Value: strconv.Itoa(orgMemberKey.Id)})
		resp = decodeAPIResponse(t, rec)
		require.False(t, resp.Success)
		_, err := model.GetTokenById(orgMemberKey.Id)
		assert.NoError(t, err)

		_, rec = callTenantHandler(t, http.MethodPut, "/api/token/", map[string]any{
			"id":              orgMemberKey.Id,
			"name":            "org-member-key",
			"expired_time":    -1,
			"unlimited_quota": true,
			"status":          common.TokenStatusEnabled,
			"organization_id": otherOrg.Id,
			"group":           "default",
		}, orgMember.Id, UpdateToken)
		resp = decodeAPIResponse(t, rec)
		require.False(t, resp.Success)
		assert.Equal(t, "Organization cannot be changed after the token is created", resp.Message)
	})

	t.Run("QuotaLedger", func(t *testing.T) {
		var users []model.User
		require.NoError(t, db.Select("id", "quota").Find(&users).Error)
		walletBefore := make(map[int]int, len(users))
		for _, user := range users {
			walletBefore[user.Id] = user.Quota
		}

		orgParam := gin.Param{Key: "id", Value: strconv.Itoa(org.Id)}
		teamParam := gin.Param{Key: "id", Value: strconv.Itoa(team.Id)}
		projectParam := gin.Param{Key: "id", Value: strconv.Itoa(project.Id)}
		postQuota := func(userID int, path string, body map[string]any, handler gin.HandlerFunc, param gin.Param) *httptest.ResponseRecorder {
			t.Helper()
			_, rec := callTenantHandler(t, http.MethodPost, path, body, userID, handler, param)
			return rec
		}
		topupOrg := func(userID int, amount int64) *httptest.ResponseRecorder {
			t.Helper()
			return postQuota(userID, fmt.Sprintf("/api/organization/%d/quota/topup", org.Id),
				map[string]any{"amount": amount, "remark": "ops"}, TopupOrganizationQuota, orgParam)
		}
		allocateOrg := func(userID int, targetType string, targetID int, amount int64) *httptest.ResponseRecorder {
			t.Helper()
			return postQuota(userID, fmt.Sprintf("/api/organization/%d/quota/allocate", org.Id),
				map[string]any{"target_type": targetType, "target_id": targetID, "amount": amount, "remark": "alloc"},
				AllocateOrganizationQuota, orgParam)
		}
		reclaimOrg := func(userID int, targetType string, targetID int, amount int64) *httptest.ResponseRecorder {
			t.Helper()
			return postQuota(userID, fmt.Sprintf("/api/organization/%d/quota/reclaim", org.Id),
				map[string]any{"target_type": targetType, "target_id": targetID, "amount": amount, "remark": "reclaim"},
				ReclaimOrganizationQuota, orgParam)
		}
		allocateTeam := func(userID int, targetType string, targetID int, amount int64) *httptest.ResponseRecorder {
			t.Helper()
			return postQuota(userID, fmt.Sprintf("/api/team/%d/quota/allocate", team.Id),
				map[string]any{"target_type": targetType, "target_id": targetID, "amount": amount, "remark": "alloc"},
				AllocateTeamQuota, teamParam)
		}
		reclaimTeam := func(userID int, targetType string, targetID int, amount int64) *httptest.ResponseRecorder {
			t.Helper()
			return postQuota(userID, fmt.Sprintf("/api/team/%d/quota/reclaim", team.Id),
				map[string]any{"target_type": targetType, "target_id": targetID, "amount": amount, "remark": "reclaim"},
				ReclaimTeamQuota, teamParam)
		}
		allocateProject := func(userID int, targetType string, targetID int, amount int64) *httptest.ResponseRecorder {
			t.Helper()
			return postQuota(userID, fmt.Sprintf("/api/project/%d/quota/allocate", project.Id),
				map[string]any{"target_type": targetType, "target_id": targetID, "amount": amount, "remark": "alloc"},
				AllocateProjectQuota, projectParam)
		}
		reclaimProject := func(userID int, targetType string, targetID int, amount int64) *httptest.ResponseRecorder {
			t.Helper()
			return postQuota(userID, fmt.Sprintf("/api/project/%d/quota/reclaim", project.Id),
				map[string]any{"target_type": targetType, "target_id": targetID, "amount": amount, "remark": "reclaim"},
				ReclaimProjectQuota, projectParam)
		}

		requireTenantAPIFailure(t, topupOrg(outsider.Id, 1000), http.StatusNotFound, "Organization not found")
		requireTenantAPIFailure(t, topupOrg(orgMember.Id, 1000), http.StatusForbidden, "Permission denied")
		requireTenantAPIFailure(t, topupOrg(orgAdmin.Id, 0), http.StatusBadRequest, "Quota amount must be greater than 0")

		var orgTopup tenantQuotaBalancePayload
		requireTenantAPISuccess(t, topupOrg(orgAdmin.Id, 1000), &orgTopup)
		assert.Equal(t, int64(1000), orgTopup.Quota)
		assert.Equal(t, int64(0), orgTopup.QuotaOut)
		assert.Equal(t, model.TenantQuotaGrantKindTopup, orgTopup.Grant.Kind)
		assert.Equal(t, model.TenantQuotaSourceSystem, orgTopup.Grant.SourceType)
		assert.Equal(t, model.TenantQuotaTargetOrganization, orgTopup.Grant.TargetType)
		assert.Equal(t, org.Id, orgTopup.Grant.TargetId)
		assert.Equal(t, int64(1000), orgTopup.Grant.Amount)
		assert.Equal(t, orgAdmin.Id, orgTopup.Grant.CreatedBy)
		assert.Equal(t, "ops", orgTopup.Grant.Remark)
		orgTopupGrantID := orgTopup.Grant.Id

		requireTenantAPIFailure(t, allocateOrg(orgMember.Id, model.TenantQuotaTargetTeam, team.Id, 100), http.StatusForbidden, "Permission denied")
		requireTenantAPIFailure(t, allocateOrg(orgAdmin.Id, model.TenantQuotaTargetProject, project.Id, 100), http.StatusBadRequest, "Invalid quota target type")
		requireTenantAPIFailure(t, allocateOrg(orgAdmin.Id, model.TenantQuotaTargetTeam, 0, 100), http.StatusBadRequest, "Invalid parameters")
		requireTenantAPIFailure(t, allocateOrg(orgAdmin.Id, model.TenantQuotaTargetTeam, team.Id, 1200), http.StatusBadRequest, "Insufficient available quota")
		requireTenantAPIFailure(t, allocateOrg(orgAdmin.Id, model.TenantQuotaTargetTeam, otherTeam.Id, 100), http.StatusBadRequest, "Quota can only be allocated within the current scope")

		var orgToTeam tenantQuotaBalancePayload
		requireTenantAPISuccess(t, allocateOrg(orgAdmin.Id, model.TenantQuotaTargetTeam, team.Id, 400), &orgToTeam)
		assert.Equal(t, int64(600), orgToTeam.Quota)
		assert.Equal(t, int64(400), orgToTeam.QuotaOut)
		assert.Equal(t, model.TenantQuotaGrantKindAllocation, orgToTeam.Grant.Kind)
		assert.Equal(t, orgAdmin.Id, orgToTeam.Grant.CreatedBy)
		orgToTeamGrantID := orgToTeam.Grant.Id

		var orgToMember tenantQuotaBalancePayload
		requireTenantAPISuccess(t, allocateOrg(orgAdmin.Id, model.TenantQuotaTargetOrganizationMember, orgMemberRecord.Id, 100), &orgToMember)
		assert.Equal(t, int64(500), orgToMember.Quota)
		assert.Equal(t, int64(500), orgToMember.QuotaOut)
		orgToMemberGrantID := orgToMember.Grant.Id

		requireTenantAPIFailure(t, allocateTeam(teamUser.Id, model.TenantQuotaTargetProject, project.Id, 150), http.StatusForbidden, "Permission denied")
		requireTenantAPIFailure(t, allocateTeam(outsider.Id, model.TenantQuotaTargetProject, project.Id, 150), http.StatusNotFound, "Team not found")

		var teamToProject tenantQuotaBalancePayload
		requireTenantAPISuccess(t, allocateTeam(teamAdmin.Id, model.TenantQuotaTargetProject, project.Id, 150), &teamToProject)
		assert.Equal(t, int64(250), teamToProject.Quota)
		assert.Equal(t, int64(150), teamToProject.QuotaOut)

		var teamToMember tenantQuotaBalancePayload
		requireTenantAPISuccess(t, allocateTeam(teamAdmin.Id, model.TenantQuotaTargetTeamMember, teamUserMember.Id, 70), &teamToMember)
		assert.Equal(t, int64(180), teamToMember.Quota)
		assert.Equal(t, int64(220), teamToMember.QuotaOut)

		requireTenantAPIFailure(t, allocateProject(teamUser.Id, model.TenantQuotaTargetProjectMember, projectMember.Id, 50), http.StatusForbidden, "Permission denied")
		requireTenantAPIFailure(t, allocateProject(teamAdmin.Id, model.TenantQuotaTargetTeam, team.Id, 50), http.StatusBadRequest, "Invalid quota target type")

		var projectToMember tenantQuotaBalancePayload
		requireTenantAPISuccess(t, allocateProject(teamAdmin.Id, model.TenantQuotaTargetProjectMember, projectMember.Id, 50), &projectToMember)
		assert.Equal(t, int64(100), projectToMember.Quota)
		assert.Equal(t, int64(50), projectToMember.QuotaOut)
		projectToMemberGrantID := projectToMember.Grant.Id

		// Reclaim is a standalone operation targeting a direct child pool; it is
		// bounded by the quota still available on that child.
		requireTenantAPIFailure(t, reclaimOrg(orgAdmin.Id, model.TenantQuotaTargetProject, project.Id, 10), http.StatusBadRequest, "Invalid quota target type")
		requireTenantAPIFailure(t, reclaimTeam(teamAdmin.Id, model.TenantQuotaTargetOrganizationMember, orgMemberRecord.Id, 10), http.StatusBadRequest, "Invalid quota target type")
		requireTenantAPIFailure(t, reclaimOrg(orgAdmin.Id, model.TenantQuotaTargetTeam, 0, 10), http.StatusBadRequest, "Invalid parameters")
		requireTenantAPIFailure(t, reclaimOrg(orgAdmin.Id, model.TenantQuotaTargetTeam, otherTeam.Id, 10), http.StatusBadRequest, "Quota can only be allocated within the current scope")
		requireTenantAPIFailure(t, reclaimProject(teamUser.Id, model.TenantQuotaTargetProjectMember, projectMember.Id, 10), http.StatusForbidden, "Permission denied")
		requireTenantAPIFailure(t, reclaimProject(teamAdmin.Id, model.TenantQuotaTargetProjectMember, projectMember.Id, 51), http.StatusBadRequest, "Reclaim amount exceeds the remaining allocated quota")

		reserved, err := model.TryReserveTenantQuota(model.TenantQuotaTargetProjectMember, projectMember.Id, 20)
		require.NoError(t, err)
		require.True(t, reserved)
		requireTenantAPIFailure(t, reclaimProject(teamAdmin.Id, model.TenantQuotaTargetProjectMember, projectMember.Id, 31), http.StatusBadRequest, "Reclaim amount exceeds the remaining allocated quota")

		var reclaimProjectPayload tenantQuotaBalancePayload
		requireTenantAPISuccess(t, reclaimProject(teamAdmin.Id, model.TenantQuotaTargetProjectMember, projectMember.Id, 30), &reclaimProjectPayload)
		assert.Equal(t, int64(130), reclaimProjectPayload.Quota)
		assert.Equal(t, int64(20), reclaimProjectPayload.QuotaOut)
		assert.Equal(t, model.TenantQuotaGrantKindReclaim, reclaimProjectPayload.Grant.Kind)
		assert.Equal(t, model.TenantQuotaTargetProject, reclaimProjectPayload.Grant.SourceType)
		assert.Equal(t, project.Id, reclaimProjectPayload.Grant.SourceId)
		assert.Equal(t, model.TenantQuotaTargetProjectMember, reclaimProjectPayload.Grant.TargetType)
		assert.Equal(t, projectMember.Id, reclaimProjectPayload.Grant.TargetId)
		assert.Equal(t, int64(30), reclaimProjectPayload.Grant.Amount)
		assert.NotEqual(t, projectToMemberGrantID, reclaimProjectPayload.Grant.Id)
		reclaimProjectGrantID := reclaimProjectPayload.Grant.Id

		var reclaimOrgPayload tenantQuotaBalancePayload
		requireTenantAPISuccess(t, reclaimOrg(orgAdmin.Id, model.TenantQuotaTargetOrganizationMember, orgMemberRecord.Id, 40), &reclaimOrgPayload)
		assert.Equal(t, int64(540), reclaimOrgPayload.Quota)
		assert.Equal(t, int64(460), reclaimOrgPayload.QuotaOut)
		assert.Equal(t, model.TenantQuotaGrantKindReclaim, reclaimOrgPayload.Grant.Kind)
		assert.Equal(t, model.TenantQuotaTargetOrganization, reclaimOrgPayload.Grant.SourceType)
		assert.Equal(t, org.Id, reclaimOrgPayload.Grant.SourceId)
		assert.Equal(t, model.TenantQuotaTargetOrganizationMember, reclaimOrgPayload.Grant.TargetType)
		assert.Equal(t, orgMemberRecord.Id, reclaimOrgPayload.Grant.TargetId)
		assert.Equal(t, int64(40), reclaimOrgPayload.Grant.Amount)

		_, rec := callTenantHandler(t, http.MethodGet, "/api/organization/1/quota/grants", nil, orgAdmin.Id, GetOrganizationQuotaGrants, orgParam)
		var summary tenantQuotaSummaryPayload
		requireTenantAPISuccess(t, rec, &summary)
		assert.Equal(t, model.TenantQuotaTargetOrganization, summary.TargetType)
		assert.Equal(t, org.Id, summary.TargetId)
		assert.Equal(t, int64(0), summary.MaxBudget)
		assert.False(t, summary.Unlimited)
		assert.Equal(t, int64(1000), summary.TotalQuota)
		assert.Equal(t, int64(540), summary.Quota)
		assert.Equal(t, int64(460), summary.QuotaOut)
		require.Len(t, summary.Grants, 1)
		assert.Equal(t, orgTopupGrantID, summary.Grants[0].Id)
		assert.Equal(t, model.TenantQuotaGrantKindTopup, summary.Grants[0].Kind)
		require.Len(t, summary.AllocatedTargets, 2)
		targetsByKey := make(map[string]model.TenantQuotaAllocatedTarget, len(summary.AllocatedTargets))
		for _, target := range summary.AllocatedTargets {
			targetsByKey[fmt.Sprintf("%s:%d", target.TargetType, target.TargetId)] = target
		}
		teamTarget, ok := targetsByKey[fmt.Sprintf("%s:%d", model.TenantQuotaTargetTeam, team.Id)]
		require.True(t, ok)
		assert.Equal(t, int64(400), teamTarget.Allocated)
		assert.Equal(t, int64(0), teamTarget.Reclaimed)
		assert.Equal(t, int64(400), teamTarget.Net)
		require.Len(t, teamTarget.Grants, 1)
		assert.Equal(t, orgToTeamGrantID, teamTarget.Grants[0].Id)
		assert.Equal(t, model.TenantQuotaGrantKindAllocation, teamTarget.Grants[0].Kind)
		memberTarget, ok := targetsByKey[fmt.Sprintf("%s:%d", model.TenantQuotaTargetOrganizationMember, orgMemberRecord.Id)]
		require.True(t, ok)
		assert.Equal(t, int64(100), memberTarget.Allocated)
		assert.Equal(t, int64(40), memberTarget.Reclaimed)
		assert.Equal(t, int64(60), memberTarget.Net)
		require.Len(t, memberTarget.Grants, 2)
		assert.Equal(t, reclaimOrgPayload.Grant.Id, memberTarget.Grants[0].Id)
		assert.Equal(t, model.TenantQuotaGrantKindReclaim, memberTarget.Grants[0].Kind)
		assert.Equal(t, int64(40), memberTarget.Grants[0].Amount)
		assert.Equal(t, orgToMemberGrantID, memberTarget.Grants[1].Id)
		assert.Equal(t, model.TenantQuotaGrantKindAllocation, memberTarget.Grants[1].Kind)
		assert.Equal(t, int64(100), memberTarget.Grants[1].Amount)

		_, rec = callTenantHandler(t, http.MethodGet, "/api/organization/1/quota/grants", nil, orgMember.Id, GetOrganizationQuotaGrants, orgParam)
		requireTenantAPIFailure(t, rec, http.StatusForbidden, "Permission denied")

		_, rec = callTenantHandler(t, http.MethodGet, "/api/project/1/quota/grants", nil, teamAdmin.Id, GetProjectQuotaGrants, projectParam)
		var projectSummary tenantQuotaSummaryPayload
		requireTenantAPISuccess(t, rec, &projectSummary)
		assert.Equal(t, int64(-1), projectSummary.MaxBudget)
		assert.False(t, projectSummary.Unlimited)
		assert.Equal(t, int64(150), projectSummary.TotalQuota)
		assert.Equal(t, int64(130), projectSummary.Quota)
		assert.Equal(t, int64(20), projectSummary.QuotaOut)
		require.Len(t, projectSummary.Grants, 1)
		assert.Equal(t, model.TenantQuotaGrantKindAllocation, projectSummary.Grants[0].Kind)
		assert.Equal(t, int64(150), projectSummary.Grants[0].Amount)
		require.Len(t, projectSummary.AllocatedTargets, 1)
		projectTarget := projectSummary.AllocatedTargets[0]
		assert.Equal(t, model.TenantQuotaTargetProjectMember, projectTarget.TargetType)
		assert.Equal(t, projectMember.Id, projectTarget.TargetId)
		assert.Equal(t, int64(50), projectTarget.Allocated)
		assert.Equal(t, int64(30), projectTarget.Reclaimed)
		assert.Equal(t, int64(20), projectTarget.Net)
		require.Len(t, projectTarget.Grants, 2)
		assert.Equal(t, reclaimProjectGrantID, projectTarget.Grants[0].Id)
		assert.Equal(t, model.TenantQuotaGrantKindReclaim, projectTarget.Grants[0].Kind)
		assert.Equal(t, int64(30), projectTarget.Grants[0].Amount)
		assert.Equal(t, projectToMemberGrantID, projectTarget.Grants[1].Id)
		assert.Equal(t, model.TenantQuotaGrantKindAllocation, projectTarget.Grants[1].Kind)
		assert.Equal(t, int64(50), projectTarget.Grants[1].Amount)

		// Removing an organization member returns their remaining allocation to the organization.
		_, rec = callTenantHandler(t, http.MethodDelete, "/api/organization/1/members/1", nil, orgAdmin.Id, DeleteOrganizationMember,
			orgParam, gin.Param{Key: "user_id", Value: strconv.Itoa(orgMember.Id)})
		requireTenantAPISuccess(t, rec, nil)
		_, err = model.GetOrganizationMember(org.Id, orgMember.Id)
		assert.ErrorIs(t, err, gorm.ErrRecordNotFound)

		_, rec = callTenantHandler(t, http.MethodGet, "/api/organization/1/quota/grants", nil, orgAdmin.Id, GetOrganizationQuotaGrants, orgParam)
		requireTenantAPISuccess(t, rec, &summary)
		assert.Equal(t, int64(600), summary.Quota)
		assert.Equal(t, int64(400), summary.QuotaOut)
		require.Len(t, summary.AllocatedTargets, 2)
		var removedMemberTarget model.TenantQuotaAllocatedTarget
		foundRemovedMember := false
		for _, target := range summary.AllocatedTargets {
			if target.TargetType == model.TenantQuotaTargetOrganizationMember && target.TargetId == orgMemberRecord.Id {
				removedMemberTarget = target
				foundRemovedMember = true
			}
		}
		require.True(t, foundRemovedMember)
		assert.Equal(t, int64(100), removedMemberTarget.Allocated)
		assert.Equal(t, int64(100), removedMemberTarget.Reclaimed)
		assert.Equal(t, int64(0), removedMemberTarget.Net)
		require.Len(t, removedMemberTarget.Grants, 3)
		assert.Equal(t, model.TenantQuotaGrantKindReclaim, removedMemberTarget.Grants[0].Kind)
		assert.Equal(t, int64(60), removedMemberTarget.Grants[0].Amount)
		assert.Equal(t, reclaimOrgPayload.Grant.Id, removedMemberTarget.Grants[1].Id)
		assert.Equal(t, orgToMemberGrantID, removedMemberTarget.Grants[2].Id)
		assert.Equal(t, model.TenantQuotaGrantKindAllocation, removedMemberTarget.Grants[2].Kind)
		assert.Equal(t, int64(100), removedMemberTarget.Grants[2].Amount)

		type quotaAuditParams struct {
			SourceType string `json:"source_type"`
			SourceId   int    `json:"source_id"`
			TargetType string `json:"target_type"`
			TargetId   int    `json:"target_id"`
			Amount     int64  `json:"amount"`
			GrantId    int    `json:"grant_id"`
			Remark     string `json:"remark"`
		}
		decodeParams := func(entry model.AuditLog, target *quotaAuditParams) {
			t.Helper()
			require.NotNil(t, entry.Other.Op)
			encoded, err := common.Marshal(entry.Other.Op.Params)
			require.NoError(t, err)
			require.NoError(t, common.Unmarshal(encoded, target))
		}

		var topups []model.AuditLog
		require.NoError(t, model.LOG_DB.Where("action = ?", "tenant.quota_topup").Order("id asc").Find(&topups).Error)
		require.Len(t, topups, 1)
		assert.Equal(t, orgAdmin.Id, topups[0].UserId)
		assert.True(t, topups[0].Success)
		assert.Equal(t, fmt.Sprintf("Topped up organization %d quota by 1000", org.Id), topups[0].Content)
		var topupParams quotaAuditParams
		decodeParams(topups[0], &topupParams)
		assert.Equal(t, model.TenantQuotaTargetOrganization, topupParams.TargetType)
		assert.Equal(t, org.Id, topupParams.TargetId)
		assert.Equal(t, int64(1000), topupParams.Amount)
		assert.Equal(t, orgTopupGrantID, topupParams.GrantId)
		assert.Equal(t, "ops", topupParams.Remark)

		var allocations []model.AuditLog
		require.NoError(t, model.LOG_DB.Where("action = ?", "tenant.quota_allocate").Order("id asc").Find(&allocations).Error)
		require.Len(t, allocations, 5)
		assert.Equal(t, fmt.Sprintf("Allocated 400 quota from organization %d to team %d", org.Id, team.Id), allocations[0].Content)
		assert.Equal(t, fmt.Sprintf("Allocated 100 quota from organization %d to organization_member %d", org.Id, orgMemberRecord.Id), allocations[1].Content)
		assert.Equal(t, fmt.Sprintf("Allocated 150 quota from team %d to project %d", team.Id, project.Id), allocations[2].Content)
		assert.Equal(t, fmt.Sprintf("Allocated 70 quota from team %d to team_member %d", team.Id, teamUserMember.Id), allocations[3].Content)
		assert.Equal(t, fmt.Sprintf("Allocated 50 quota from project %d to project_member %d", project.Id, projectMember.Id), allocations[4].Content)
		var allocationParams quotaAuditParams
		decodeParams(allocations[0], &allocationParams)
		assert.Equal(t, model.TenantQuotaTargetOrganization, allocationParams.SourceType)
		assert.Equal(t, org.Id, allocationParams.SourceId)
		assert.Equal(t, model.TenantQuotaTargetTeam, allocationParams.TargetType)
		assert.Equal(t, team.Id, allocationParams.TargetId)
		assert.Equal(t, int64(400), allocationParams.Amount)
		assert.Equal(t, orgToTeamGrantID, allocationParams.GrantId)
		assert.Equal(t, "alloc", allocationParams.Remark)

		var reclaims []model.AuditLog
		require.NoError(t, model.LOG_DB.Where("action = ?", "tenant.quota_reclaim").Order("id asc").Find(&reclaims).Error)
		require.Len(t, reclaims, 2)
		assert.Equal(t, fmt.Sprintf("Reclaimed 30 quota from project_member %d back to project %d", projectMember.Id, project.Id), reclaims[0].Content)
		assert.Equal(t, fmt.Sprintf("Reclaimed 40 quota from organization_member %d back to organization %d", orgMemberRecord.Id, org.Id), reclaims[1].Content)
		var reclaimParams quotaAuditParams
		decodeParams(reclaims[0], &reclaimParams)
		assert.Equal(t, model.TenantQuotaTargetProject, reclaimParams.SourceType)
		assert.Equal(t, project.Id, reclaimParams.SourceId)
		assert.Equal(t, model.TenantQuotaTargetProjectMember, reclaimParams.TargetType)
		assert.Equal(t, projectMember.Id, reclaimParams.TargetId)
		assert.Equal(t, int64(30), reclaimParams.Amount)
		assert.Equal(t, reclaimProjectGrantID, reclaimParams.GrantId)
		assert.Equal(t, "reclaim", reclaimParams.Remark)

		var usersAfter []model.User
		require.NoError(t, db.Select("id", "quota").Find(&usersAfter).Error)
		require.Len(t, usersAfter, len(walletBefore))
		for _, user := range usersAfter {
			assert.Equal(t, walletBefore[user.Id], user.Quota, "wallet quota of user %d", user.Id)
		}

		t.Run("UnlimitedOrganizationBudget", func(t *testing.T) {
			_, rec := callTenantHandler(t, http.MethodPut, "/api/organization/1",
				map[string]any{"max_budget": -1}, root.Id, UpdateOrganization, orgParam)
			var updated model.Organization
			requireTenantAPISuccess(t, rec, &updated)
			assert.Equal(t, int64(-1), updated.MaxBudget)
			assert.Equal(t, int64(600), updated.Quota)

			var before tenantQuotaSummaryPayload
			_, rec = callTenantHandler(t, http.MethodGet, "/api/organization/1/quota/grants", nil, orgAdmin.Id, GetOrganizationQuotaGrants, orgParam)
			requireTenantAPISuccess(t, rec, &before)
			assert.Equal(t, int64(-1), before.MaxBudget)
			assert.True(t, before.Unlimited)
			assert.Equal(t, int64(1000), before.TotalQuota)
			assert.Equal(t, int64(600), before.Quota)
			require.Len(t, before.Grants, 1)
			assert.Equal(t, model.TenantQuotaGrantKindTopup, before.Grants[0].Kind)

			// An unlimited organization allocates quota without any top-up.
			var allocation tenantQuotaBalancePayload
			requireTenantAPISuccess(t, allocateOrg(orgAdmin.Id, model.TenantQuotaTargetTeam, team.Id, 5000), &allocation)
			assert.Equal(t, int64(-4400), allocation.Quota)
			assert.Equal(t, int64(5400), allocation.QuotaOut)
			assert.Equal(t, model.TenantQuotaGrantKindAllocation, allocation.Grant.Kind)
			assert.Equal(t, model.TenantQuotaTargetOrganization, allocation.Grant.SourceType)
			assert.Equal(t, org.Id, allocation.Grant.SourceId)

			// Switching back to a finite budget records a system allocation grant next to the top-up.
			_, rec = callTenantHandler(t, http.MethodPut, "/api/organization/1",
				map[string]any{"max_budget": 1000}, root.Id, UpdateOrganization, orgParam)
			var limited model.Organization
			requireTenantAPISuccess(t, rec, &limited)
			assert.Equal(t, int64(1000), limited.MaxBudget)
			assert.Equal(t, int64(-3400), limited.Quota)

			var after tenantQuotaSummaryPayload
			_, rec = callTenantHandler(t, http.MethodGet, "/api/organization/1/quota/grants", nil, orgAdmin.Id, GetOrganizationQuotaGrants, orgParam)
			requireTenantAPISuccess(t, rec, &after)
			assert.Equal(t, int64(1000), after.MaxBudget)
			assert.False(t, after.Unlimited)
			assert.Equal(t, int64(2000), after.TotalQuota)
			assert.Equal(t, int64(-3400), after.Quota)
			require.Len(t, after.Grants, 2)
			kinds := make(map[string]bool, len(after.Grants))
			for _, grant := range after.Grants {
				kinds[grant.Kind] = true
				assert.Equal(t, model.TenantQuotaSourceSystem, grant.SourceType)
			}
			assert.True(t, kinds[model.TenantQuotaGrantKindTopup])
			assert.True(t, kinds[model.TenantQuotaGrantKindAllocation])
		})
	})

	t.Run("OrganizationBudgetBackfill", func(t *testing.T) {
		// Organizations saved before budget allocation sync keep a finite
		// max_budget without a system allocation grant; quota reads and
		// allocations reconcile it idempotently.
		require.NoError(t, db.Model(&model.Organization{}).Where("id = ?", otherOrg.Id).Update("max_budget", int64(700)).Error)
		otherOrgParam := gin.Param{Key: "id", Value: strconv.Itoa(otherOrg.Id)}
		grantsPath := fmt.Sprintf("/api/organization/%d/quota/grants", otherOrg.Id)

		_, rec := callTenantHandler(t, http.MethodGet, grantsPath, nil, admin.Id, GetOrganizationQuotaGrants, otherOrgParam)
		var legacy tenantQuotaSummaryPayload
		requireTenantAPISuccess(t, rec, &legacy)
		assert.Equal(t, int64(700), legacy.MaxBudget)
		assert.False(t, legacy.Unlimited)
		assert.Equal(t, int64(700), legacy.Quota)
		assert.Equal(t, int64(700), legacy.TotalQuota)
		require.Len(t, legacy.Grants, 1)
		assert.Equal(t, model.TenantQuotaGrantKindAllocation, legacy.Grants[0].Kind)
		assert.Equal(t, model.TenantQuotaSourceSystem, legacy.Grants[0].SourceType)
		assert.Equal(t, int64(700), legacy.Grants[0].Amount)

		// A top-up adds to the system allocation: total quota is allocation + top-up.
		_, rec = callTenantHandler(t, http.MethodPost, fmt.Sprintf("/api/organization/%d/quota/topup", otherOrg.Id),
			map[string]any{"amount": 300, "remark": "legacy"}, admin.Id, TopupOrganizationQuota, otherOrgParam)
		requireTenantAPISuccess(t, rec, nil)

		_, rec = callTenantHandler(t, http.MethodGet, grantsPath, nil, admin.Id, GetOrganizationQuotaGrants, otherOrgParam)
		var withTopup tenantQuotaSummaryPayload
		requireTenantAPISuccess(t, rec, &withTopup)
		assert.Equal(t, int64(1000), withTopup.Quota)
		assert.Equal(t, int64(0), withTopup.QuotaOut)
		assert.Equal(t, int64(1000), withTopup.TotalQuota)
		require.Len(t, withTopup.Grants, 2)

		// Repeated reads stay idempotent and keep both grant kinds.
		_, rec = callTenantHandler(t, http.MethodGet, grantsPath, nil, admin.Id, GetOrganizationQuotaGrants, otherOrgParam)
		requireTenantAPISuccess(t, rec, &withTopup)
		assert.Equal(t, int64(1000), withTopup.Quota)
		assert.Equal(t, int64(1000), withTopup.TotalQuota)
		require.Len(t, withTopup.Grants, 2)
		kinds := make(map[string]bool, len(withTopup.Grants))
		for _, grant := range withTopup.Grants {
			kinds[grant.Kind] = true
			assert.Equal(t, model.TenantQuotaSourceSystem, grant.SourceType)
		}
		assert.True(t, kinds[model.TenantQuotaGrantKindTopup])
		assert.True(t, kinds[model.TenantQuotaGrantKindAllocation])

		// Allocating from a reconciled legacy organization spends the combined pool.
		_, rec = callTenantHandler(t, http.MethodPost, fmt.Sprintf("/api/organization/%d/quota/allocate", otherOrg.Id),
			map[string]any{"target_type": model.TenantQuotaTargetTeam, "target_id": otherTeam.Id, "amount": 600, "remark": "legacy alloc"},
			admin.Id, AllocateOrganizationQuota, otherOrgParam)
		var allocation tenantQuotaBalancePayload
		requireTenantAPISuccess(t, rec, &allocation)
		assert.Equal(t, int64(400), allocation.Quota)
		assert.Equal(t, int64(600), allocation.QuotaOut)
	})
}

func TestTenantRuntimeGuards(t *testing.T) {
	db := setupTenantTestDB(t)
	admin := seedTenantUser(t, db, "tenant-guard-admin", common.RoleAdminUser)
	memberUser := seedTenantUser(t, db, "tenant-guard-member", common.RoleCommonUser)
	nonMember := seedTenantUser(t, db, "tenant-guard-outsider", common.RoleCommonUser)
	now := common.GetTimestamp()

	org := model.Organization{
		Name: "Acme",
		TenantPolicy: model.TenantPolicy{
			Status:    model.TenantStatusEnabled,
			MaxBudget: 1000,
		},
		CreatedBy: admin.Id,
		CreatedAt: now,
		UpdatedAt: now,
	}
	require.NoError(t, db.Create(&org).Error)
	team := model.Team{
		OrganizationId:   org.Id,
		Name:             "Core",
		TeamMemberBudget: 100,
		TenantPolicy: model.TenantPolicy{
			Status:    model.TenantStatusEnabled,
			MaxBudget: 500,
		},
		CreatedBy: admin.Id,
		CreatedAt: now,
		UpdatedAt: now,
	}
	require.NoError(t, db.Create(&team).Error)
	project := model.Project{
		TeamId: team.Id,
		Name:   "P1",
		TenantPolicy: model.TenantPolicy{
			Status:    model.TenantStatusEnabled,
			MaxBudget: 300,
		},
		CreatedBy: admin.Id,
		CreatedAt: now,
		UpdatedAt: now,
	}
	require.NoError(t, db.Create(&project).Error)
	otherTeam := model.Team{
		Name:             "Other",
		TeamMemberBudget: -1,
		TenantPolicy: model.TenantPolicy{
			Status:    model.TenantStatusEnabled,
			MaxBudget: -1,
		},
		CreatedAt: now,
		UpdatedAt: now,
	}
	require.NoError(t, db.Create(&otherTeam).Error)
	otherProject := model.Project{
		TeamId: otherTeam.Id,
		Name:   "OtherP",
		TenantPolicy: model.TenantPolicy{
			Status:    model.TenantStatusEnabled,
			MaxBudget: -1,
		},
		CreatedAt: now,
		UpdatedAt: now,
	}
	require.NoError(t, db.Create(&otherProject).Error)
	require.NoError(t, db.Create(&model.TeamMember{
		TeamId:          team.Id,
		UserId:          memberUser.Id,
		Role:            model.TeamRoleUser,
		MaxBudgetInTeam: -1,
		CreatedAt:       now,
	}).Error)

	requireTenantAccessError := func(token *model.Token, wantStatus int, wantKey string) {
		t.Helper()
		tenant, err := service.LoadTenantContextForRequest(token)
		require.NotNil(t, err)
		assert.Nil(t, tenant)
		assert.Equal(t, wantStatus, err.StatusCode)
		assert.Equal(t, wantKey, err.MessageKey)
	}

	t.Run("TokensWithoutTenantAttachment", func(t *testing.T) {
		tenant, err := service.LoadTenantContextForRequest(nil)
		assert.Nil(t, tenant)
		assert.Nil(t, err)

		tenant, err = service.LoadTenantContextForRequest(&model.Token{UserId: memberUser.Id})
		assert.Nil(t, tenant)
		assert.Nil(t, err)
	})

	t.Run("InvalidTenantAttachment", func(t *testing.T) {
		cases := []struct {
			name       string
			token      *model.Token
			wantStatus int
			wantKey    string
		}{
			{
				name:       "service account without team",
				token:      &model.Token{UserId: 0},
				wantStatus: http.StatusUnauthorized,
				wantKey:    i18n.MsgAuthServiceAccountInvalid,
			},
			{
				name:       "project without team",
				token:      &model.Token{UserId: memberUser.Id, ProjectId: project.Id},
				wantStatus: http.StatusUnauthorized,
				wantKey:    i18n.MsgAuthServiceAccountInvalid,
			},
			{
				name:       "missing team",
				token:      &model.Token{UserId: 0, TeamId: 99999},
				wantStatus: http.StatusForbidden,
				wantKey:    i18n.MsgAuthTeamBlocked,
			},
			{
				name:       "missing project",
				token:      &model.Token{UserId: 0, TeamId: team.Id, ProjectId: 99999},
				wantStatus: http.StatusForbidden,
				wantKey:    i18n.MsgAuthProjectBlocked,
			},
			{
				name:       "project belongs to another team",
				token:      &model.Token{UserId: 0, TeamId: team.Id, ProjectId: otherProject.Id},
				wantStatus: http.StatusForbidden,
				wantKey:    i18n.MsgAuthProjectBlocked,
			},
			{
				name:       "non member token",
				token:      &model.Token{UserId: nonMember.Id, TeamId: team.Id},
				wantStatus: http.StatusForbidden,
				wantKey:    i18n.MsgAuthTenantMembershipRequired,
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				requireTenantAccessError(tc.token, tc.wantStatus, tc.wantKey)
			})
		}
	})

	memberToken := &model.Token{Id: 1, UserId: memberUser.Id, TeamId: team.Id, ProjectId: project.Id}
	serviceToken := &model.Token{Id: 2, UserId: 0, TeamId: team.Id, ProjectId: project.Id}

	t.Run("LoadMemberAndServiceAccountContext", func(t *testing.T) {
		tenant, err := service.LoadTenantContextForRequest(memberToken)
		require.Nil(t, err)
		require.NotNil(t, tenant)
		assert.False(t, tenant.IsServiceAccount)
		assert.Equal(t, org.Id, tenant.OrganizationId)
		assert.Equal(t, team.Id, tenant.TeamId)
		assert.Equal(t, project.Id, tenant.ProjectId)
		require.NotNil(t, tenant.Organization)
		require.NotNil(t, tenant.Team)
		require.NotNil(t, tenant.Project)
		require.NotNil(t, tenant.Member)
		assert.Equal(t, memberUser.Id, tenant.Member.UserId)
		assert.Equal(t, model.TeamRoleUser, tenant.Member.Role)
		assert.Equal(t, int64(-1), tenant.Member.MaxBudgetInTeam)
		assert.Equal(t, org.Id, tenant.OrganizationIdOf())
		assert.Equal(t, team.Id, tenant.TeamIdOf())
		assert.Equal(t, project.Id, tenant.ProjectIdOf())

		tenant, err = service.LoadTenantContextForRequest(serviceToken)
		require.Nil(t, err)
		require.NotNil(t, tenant)
		assert.True(t, tenant.IsServiceAccount)
		assert.Nil(t, tenant.Member)
		assert.Equal(t, org.Id, tenant.OrganizationId)
		assert.Equal(t, org.Id, tenant.OrganizationIdOf())

		var nilTenant *model.TenantContext
		assert.Equal(t, 0, nilTenant.OrganizationIdOf())
		assert.Equal(t, 0, nilTenant.TeamIdOf())
		assert.Equal(t, 0, nilTenant.ProjectIdOf())
	})

	t.Run("BlockedEntitiesDenyRequests", func(t *testing.T) {
		require.NoError(t, db.Model(&model.Organization{}).Where("id = ?", org.Id).
			Update("status", model.TenantStatusBlocked).Error)
		requireTenantAccessError(memberToken, http.StatusForbidden, i18n.MsgAuthOrganizationBlocked)
		require.NoError(t, db.Model(&model.Organization{}).Where("id = ?", org.Id).
			Update("status", model.TenantStatusEnabled).Error)
		tenant, err := service.LoadTenantContextForRequest(memberToken)
		require.Nil(t, err)
		require.NotNil(t, tenant)

		require.NoError(t, db.Model(&model.Team{}).Where("id = ?", team.Id).
			Update("status", model.TenantStatusBlocked).Error)
		requireTenantAccessError(memberToken, http.StatusForbidden, i18n.MsgAuthTeamBlocked)
		require.NoError(t, db.Model(&model.Team{}).Where("id = ?", team.Id).
			Update("status", model.TenantStatusEnabled).Error)

		require.NoError(t, db.Model(&model.Project{}).Where("id = ?", project.Id).
			Update("status", model.TenantStatusBlocked).Error)
		requireTenantAccessError(memberToken, http.StatusForbidden, i18n.MsgAuthProjectBlocked)
		require.NoError(t, db.Model(&model.Project{}).Where("id = ?", project.Id).
			Update("status", model.TenantStatusEnabled).Error)
	})

	t.Run("SpentBudgetDoesNotBlockTenantContext", func(t *testing.T) {
		// Spend limits no longer reject requests here; quota charging resolves
		// affordability from the tenant quota pools instead.
		require.NoError(t, db.Model(&model.Organization{}).Where("id = ?", org.Id).
			Updates(map[string]any{"max_budget": 100, "spend": 100}).Error)
		tenant, err := service.LoadTenantContextForRequest(memberToken)
		require.Nil(t, err)
		require.NotNil(t, tenant)
		assert.Equal(t, int64(100), tenant.Organization.Spend)
		assert.Equal(t, int64(100), tenant.Organization.MaxBudget)
		require.NoError(t, db.Model(&model.Organization{}).Where("id = ?", org.Id).
			Updates(map[string]any{"max_budget": 1000, "spend": 0}).Error)

		require.NoError(t, db.Model(&model.Team{}).Where("id = ?", team.Id).
			Updates(map[string]any{"max_budget": 100, "spend": 100}).Error)
		tenant, err = service.LoadTenantContextForRequest(memberToken)
		require.Nil(t, err)
		require.NotNil(t, tenant)
		assert.Equal(t, int64(100), tenant.Team.Spend)
		require.NoError(t, db.Model(&model.Team{}).Where("id = ?", team.Id).
			Updates(map[string]any{"max_budget": 500, "spend": 0}).Error)

		require.NoError(t, db.Model(&model.Project{}).Where("id = ?", project.Id).
			Updates(map[string]any{"max_budget": 50, "spend": 50}).Error)
		tenant, err = service.LoadTenantContextForRequest(memberToken)
		require.Nil(t, err)
		require.NotNil(t, tenant)
		assert.Equal(t, int64(50), tenant.Project.Spend)
		require.NoError(t, db.Model(&model.Project{}).Where("id = ?", project.Id).
			Updates(map[string]any{"max_budget": 300, "spend": 0}).Error)
	})

	t.Run("SpentMemberBudgetDoesNotBlockTenantContext", func(t *testing.T) {
		require.NoError(t, db.Model(&model.TeamMember{}).
			Where("team_id = ? AND user_id = ?", team.Id, memberUser.Id).
			Updates(map[string]any{"spend": 100, "max_budget_in_team": -1}).Error)
		tenant, err := service.LoadTenantContextForRequest(memberToken)
		require.Nil(t, err)
		require.NotNil(t, tenant)
		require.NotNil(t, tenant.Member)
		assert.Equal(t, int64(100), tenant.Member.Spend)
		assert.Equal(t, int64(-1), tenant.Member.MaxBudgetInTeam)

		tenant, err = service.LoadTenantContextForRequest(serviceToken)
		require.Nil(t, err)
		require.NotNil(t, tenant)
		assert.Nil(t, tenant.Member)

		require.NoError(t, db.Model(&model.TeamMember{}).
			Where("team_id = ? AND user_id = ?", team.Id, memberUser.Id).
			Updates(map[string]any{"spend": 60, "max_budget_in_team": 50}).Error)
		tenant, err = service.LoadTenantContextForRequest(memberToken)
		require.Nil(t, err)
		require.NotNil(t, tenant)
		require.NotNil(t, tenant.Member)
		assert.Equal(t, int64(50), tenant.Member.MaxBudgetInTeam)

		require.NoError(t, db.Model(&model.TeamMember{}).
			Where("team_id = ? AND user_id = ?", team.Id, memberUser.Id).
			Updates(map[string]any{"spend": 60, "max_budget_in_team": 200}).Error)
		tenant, err = service.LoadTenantContextForRequest(memberToken)
		require.Nil(t, err)
		require.NotNil(t, tenant)

		require.NoError(t, db.Model(&model.TeamMember{}).
			Where("team_id = ? AND user_id = ?", team.Id, memberUser.Id).
			Updates(map[string]any{"spend": 0, "max_budget_in_team": -1}).Error)
	})

	t.Run("BudgetWindowsResetLazily", func(t *testing.T) {
		past := common.GetTimestamp() - 10

		require.NoError(t, db.Model(&model.Organization{}).Where("id = ?", org.Id).
			Updates(map[string]any{
				"max_budget":      100,
				"spend":           100,
				"budget_duration": "1h",
				"budget_reset_at": past,
			}).Error)
		tenant, err := service.LoadTenantContextForRequest(memberToken)
		require.Nil(t, err)
		require.NotNil(t, tenant)
		assert.Equal(t, int64(0), tenant.Organization.Spend)
		var storedOrg model.Organization
		require.NoError(t, db.First(&storedOrg, org.Id).Error)
		assert.Equal(t, int64(0), storedOrg.Spend)
		assert.Greater(t, storedOrg.BudgetResetAt, common.GetTimestamp())
		require.NoError(t, db.Model(&model.Organization{}).Where("id = ?", org.Id).
			Updates(map[string]any{
				"max_budget":      1000,
				"budget_duration": "",
				"budget_reset_at": 0,
				"spend":           0,
			}).Error)

		require.NoError(t, db.Model(&model.Organization{}).Where("id = ?", org.Id).
			Updates(map[string]any{
				"budget_duration": "1h",
				"budget_reset_at": 0,
				"spend":           0,
			}).Error)
		tenant, err = service.LoadTenantContextForRequest(memberToken)
		require.Nil(t, err)
		require.NotNil(t, tenant)
		var initializedOrg model.Organization
		require.NoError(t, db.First(&initializedOrg, org.Id).Error)
		assert.Greater(t, initializedOrg.BudgetResetAt, common.GetTimestamp())
		require.NoError(t, db.Model(&model.Organization{}).Where("id = ?", org.Id).
			Updates(map[string]any{
				"budget_duration": "",
				"budget_reset_at": 0,
			}).Error)

		require.NoError(t, db.Model(&model.Team{}).Where("id = ?", team.Id).
			Updates(map[string]any{
				"max_budget":      100,
				"spend":           100,
				"budget_duration": "1h",
				"budget_reset_at": past,
			}).Error)
		require.NoError(t, db.Model(&model.TeamMember{}).
			Where("team_id = ? AND user_id = ?", team.Id, memberUser.Id).
			Update("spend", 80).Error)
		tenant, err = service.LoadTenantContextForRequest(memberToken)
		require.Nil(t, err)
		require.NotNil(t, tenant)
		assert.Equal(t, int64(0), tenant.Team.Spend)
		require.NotNil(t, tenant.Member)
		assert.Equal(t, int64(0), tenant.Member.Spend)
		var storedTeam model.Team
		require.NoError(t, db.First(&storedTeam, team.Id).Error)
		assert.Equal(t, int64(0), storedTeam.Spend)
		assert.Greater(t, storedTeam.BudgetResetAt, common.GetTimestamp())
		var storedMember model.TeamMember
		require.NoError(t, db.Where("team_id = ? AND user_id = ?", team.Id, memberUser.Id).First(&storedMember).Error)
		assert.Equal(t, int64(0), storedMember.Spend)
		require.NoError(t, db.Model(&model.Team{}).Where("id = ?", team.Id).
			Updates(map[string]any{
				"max_budget":      500,
				"budget_duration": "",
				"budget_reset_at": 0,
				"spend":           0,
			}).Error)

		require.NoError(t, db.Model(&model.Project{}).Where("id = ?", project.Id).
			Updates(map[string]any{
				"max_budget":      50,
				"spend":           50,
				"budget_duration": "1h",
				"budget_reset_at": past,
			}).Error)
		tenant, err = service.LoadTenantContextForRequest(memberToken)
		require.Nil(t, err)
		require.NotNil(t, tenant)
		assert.Equal(t, int64(0), tenant.Project.Spend)
		var storedProject model.Project
		require.NoError(t, db.First(&storedProject, project.Id).Error)
		assert.Equal(t, int64(0), storedProject.Spend)
		assert.Greater(t, storedProject.BudgetResetAt, common.GetTimestamp())
		require.NoError(t, db.Model(&model.Project{}).Where("id = ?", project.Id).
			Updates(map[string]any{
				"max_budget":      300,
				"budget_duration": "",
				"budget_reset_at": 0,
				"spend":           0,
			}).Error)
	})

	t.Run("EffectiveModelLimits", func(t *testing.T) {
		tenant := &model.TenantContext{
			Organization: &model.Organization{TenantPolicy: model.TenantPolicy{Models: model.StringList{"gpt-4o", "gpt-4o-mini"}}},
			Team:         &model.Team{TenantPolicy: model.TenantPolicy{Models: model.StringList{"gpt-4o-mini", "claude-3"}}},
			Project:      &model.Project{TenantPolicy: model.TenantPolicy{Models: model.StringList{"gpt-4o-mini"}}},
		}
		token := &model.Token{ModelLimitsEnabled: true, ModelLimits: "gpt-4o,gpt-4o-mini,claude-3"}
		enabled, limits := service.EffectiveModelLimits(token, tenant)
		assert.True(t, enabled)
		assert.Equal(t, map[string]bool{"gpt-4o-mini": true}, limits)

		enabled, limits = service.EffectiveModelLimits(nil, &model.TenantContext{
			Organization: &model.Organization{TenantPolicy: model.TenantPolicy{Models: model.StringList{"a", "b"}}},
		})
		assert.True(t, enabled)
		assert.Equal(t, map[string]bool{"a": true, "b": true}, limits)

		enabled, limits = service.EffectiveModelLimits(nil, &model.TenantContext{})
		assert.False(t, enabled)
		assert.NotNil(t, limits)
		assert.Empty(t, limits)

		enabled, limits = service.EffectiveModelLimits(&model.Token{ModelLimitsEnabled: true, ModelLimits: "x,y"}, nil)
		assert.True(t, enabled)
		assert.Equal(t, map[string]bool{"x": true, "y": true}, limits)
	})

	t.Run("VisibleScopeHelpers", func(t *testing.T) {
		organizationIds, allOrganizations, err := model.VisibleOrganizationIds(admin.Id)
		require.NoError(t, err)
		assert.True(t, allOrganizations)
		assert.Nil(t, organizationIds)

		organizationIds, allOrganizations, err = model.VisibleOrganizationIds(memberUser.Id)
		require.NoError(t, err)
		assert.False(t, allOrganizations)
		assert.Empty(t, organizationIds)

		teamIds, allTeams, err := model.VisibleTeamIds(admin.Id)
		require.NoError(t, err)
		assert.True(t, allTeams)
		assert.Nil(t, teamIds)

		teamIds, allTeams, err = model.VisibleTeamIds(memberUser.Id)
		require.NoError(t, err)
		assert.False(t, allTeams)
		assert.Equal(t, []int{team.Id}, teamIds)

		require.NoError(t, db.Create(&model.TeamMember{
			TeamId:          otherTeam.Id,
			UserId:          memberUser.Id,
			Role:            model.TeamRoleUser,
			MaxBudgetInTeam: -1,
			CreatedAt:       now,
		}).Error)
		teamIds, allTeams, err = model.VisibleTeamIds(memberUser.Id)
		require.NoError(t, err)
		assert.False(t, allTeams)
		assert.Equal(t, []int{team.Id, otherTeam.Id}, teamIds)

		require.NoError(t, db.Create(&model.OrganizationMember{
			OrganizationId: org.Id,
			UserId:         memberUser.Id,
			Role:           model.OrganizationRoleAdmin,
			CreatedAt:      now,
		}).Error)
		teamIds, allTeams, err = model.VisibleTeamIds(memberUser.Id)
		require.NoError(t, err)
		assert.False(t, allTeams)
		assert.Equal(t, []int{team.Id, otherTeam.Id}, teamIds)

		organizationIds, allOrganizations, err = model.VisibleOrganizationIds(memberUser.Id)
		require.NoError(t, err)
		assert.False(t, allOrganizations)
		assert.Equal(t, []int{org.Id}, organizationIds)
	})
}

func TestTenantRateLimitsAndSpend(t *testing.T) {
	db := setupTenantTestDB(t)
	require.NoError(t, i18n.Init())
	memberUser := seedTenantUser(t, db, "tenant-limit-member", common.RoleCommonUser)
	now := common.GetTimestamp()

	org := model.Organization{
		Name: "Acme",
		TenantPolicy: model.TenantPolicy{
			Status:    model.TenantStatusEnabled,
			MaxBudget: -1,
		},
		CreatedAt: now,
		UpdatedAt: now,
	}
	require.NoError(t, db.Create(&org).Error)
	team := model.Team{
		OrganizationId:   org.Id,
		Name:             "Core",
		TeamMemberBudget: -1,
		TenantPolicy: model.TenantPolicy{
			Status:    model.TenantStatusEnabled,
			MaxBudget: -1,
		},
		CreatedAt: now,
		UpdatedAt: now,
	}
	require.NoError(t, db.Create(&team).Error)
	project := model.Project{
		TeamId: team.Id,
		Name:   "P1",
		TenantPolicy: model.TenantPolicy{
			Status:    model.TenantStatusEnabled,
			MaxBudget: -1,
		},
		CreatedAt: now,
		UpdatedAt: now,
	}
	require.NoError(t, db.Create(&project).Error)
	require.NoError(t, db.Create(&model.TeamMember{
		TeamId:          team.Id,
		UserId:          memberUser.Id,
		Role:            model.TeamRoleUser,
		MaxBudgetInTeam: -1,
		CreatedAt:       now,
	}).Error)

	t.Run("NilTenantAndMessageHelpers", func(t *testing.T) {
		assert.Nil(t, service.CheckTenantRateLimits(nil, "gpt-4o"))
		assert.Equal(t, "", service.FormatTenantRateLimitMessage(i18n.LangEn, nil))
	})

	t.Run("OrganizationRPM", func(t *testing.T) {
		tenant := &model.TenantContext{
			OrganizationId: 7001,
			Organization: &model.Organization{
				Id: 7001,
				TenantPolicy: model.TenantPolicy{
					Status:    model.TenantStatusEnabled,
					MaxBudget: -1,
					RpmLimit:  1,
				},
			},
		}
		require.Nil(t, service.CheckTenantRateLimits(tenant, "gpt-4o"))
		limitErr := service.CheckTenantRateLimits(tenant, "gpt-4o")
		require.NotNil(t, limitErr)
		assert.Equal(t, "organization", limitErr.Scope)
		assert.Equal(t, int64(1), limitErr.Limit)
		assert.False(t, limitErr.IsTPM)
		assert.Equal(t, "Tenant rate limit exceeded: organization reached 1 requests per minute",
			service.FormatTenantRateLimitMessage(i18n.LangEn, limitErr))
	})

	t.Run("TeamRPM", func(t *testing.T) {
		tenant := &model.TenantContext{
			TeamId: 7002,
			Team: &model.Team{
				Id: 7002,
				TenantPolicy: model.TenantPolicy{
					Status:    model.TenantStatusEnabled,
					MaxBudget: -1,
					RpmLimit:  2,
				},
			},
		}
		require.Nil(t, service.CheckTenantRateLimits(tenant, "gpt-4o"))
		require.Nil(t, service.CheckTenantRateLimits(tenant, "gpt-4o"))
		limitErr := service.CheckTenantRateLimits(tenant, "gpt-4o")
		require.NotNil(t, limitErr)
		assert.Equal(t, "team", limitErr.Scope)
		assert.Equal(t, int64(2), limitErr.Limit)
		assert.False(t, limitErr.IsTPM)
	})

	t.Run("ProjectRPM", func(t *testing.T) {
		tenant := &model.TenantContext{
			TeamId:    7003,
			ProjectId: 7003,
			Project: &model.Project{
				Id:     7003,
				TeamId: 7003,
				TenantPolicy: model.TenantPolicy{
					Status:    model.TenantStatusEnabled,
					MaxBudget: -1,
					RpmLimit:  1,
				},
			},
		}
		require.Nil(t, service.CheckTenantRateLimits(tenant, "gpt-4o"))
		limitErr := service.CheckTenantRateLimits(tenant, "gpt-4o")
		require.NotNil(t, limitErr)
		assert.Equal(t, "project", limitErr.Scope)
		assert.Equal(t, int64(1), limitErr.Limit)
		assert.False(t, limitErr.IsTPM)
	})

	t.Run("ProjectModelRPM", func(t *testing.T) {
		tenant := &model.TenantContext{
			TeamId:    7004,
			ProjectId: 7004,
			Project: &model.Project{
				Id:     7004,
				TeamId: 7004,
				TenantPolicy: model.TenantPolicy{
					Status:         model.TenantStatusEnabled,
					MaxBudget:      -1,
					ModelRpmLimits: model.ModelLimitMap{"gpt-4o": 1},
				},
			},
		}
		require.Nil(t, service.CheckTenantRateLimits(tenant, "gpt-4o"))
		limitErr := service.CheckTenantRateLimits(tenant, "gpt-4o")
		require.NotNil(t, limitErr)
		assert.Equal(t, "project:gpt-4o", limitErr.Scope)
		assert.Equal(t, int64(1), limitErr.Limit)
		assert.False(t, limitErr.IsTPM)
		assert.Equal(t, "Tenant rate limit exceeded: project:gpt-4o reached 1 requests per minute",
			service.FormatTenantRateLimitMessage(i18n.LangEn, limitErr))
		assert.Nil(t, service.CheckTenantRateLimits(tenant, "gpt-4o-mini"))
	})

	t.Run("TPMBeforeRPM", func(t *testing.T) {
		tenant := &model.TenantContext{
			OrganizationId: 7005,
			Organization: &model.Organization{
				Id: 7005,
				TenantPolicy: model.TenantPolicy{
					Status:    model.TenantStatusEnabled,
					MaxBudget: -1,
					TpmLimit:  100,
					RpmLimit:  1,
				},
			},
		}
		tenant.RecordUsage(0, 120, "gpt-4o", 0)
		limitErr := service.CheckTenantRateLimits(tenant, "gpt-4o")
		require.NotNil(t, limitErr)
		assert.Equal(t, "organization", limitErr.Scope)
		assert.Equal(t, int64(100), limitErr.Limit)
		assert.True(t, limitErr.IsTPM)
		assert.Equal(t, "Tenant rate limit exceeded: organization reached 100 tokens per minute",
			service.FormatTenantRateLimitMessage(i18n.LangEn, limitErr))

		tenant.Organization.TpmLimit = 0
		require.Nil(t, service.CheckTenantRateLimits(tenant, "gpt-4o"))
		limitErr = service.CheckTenantRateLimits(tenant, "gpt-4o")
		require.NotNil(t, limitErr)
		assert.Equal(t, "organization", limitErr.Scope)
		assert.Equal(t, int64(1), limitErr.Limit)
		assert.False(t, limitErr.IsTPM)
	})

	t.Run("TeamTPM", func(t *testing.T) {
		tenant := &model.TenantContext{
			TeamId: 7006,
			Team: &model.Team{
				Id: 7006,
				TenantPolicy: model.TenantPolicy{
					Status:    model.TenantStatusEnabled,
					MaxBudget: -1,
					TpmLimit:  10,
				},
			},
		}
		tenant.RecordUsage(0, 10, "gpt-4o", 0)
		limitErr := service.CheckTenantRateLimits(tenant, "gpt-4o")
		require.NotNil(t, limitErr)
		assert.Equal(t, "team", limitErr.Scope)
		assert.Equal(t, int64(10), limitErr.Limit)
		assert.True(t, limitErr.IsTPM)
	})

	t.Run("ProjectTPM", func(t *testing.T) {
		tenant := &model.TenantContext{
			TeamId:    7007,
			ProjectId: 7007,
			Project: &model.Project{
				Id:     7007,
				TeamId: 7007,
				TenantPolicy: model.TenantPolicy{
					Status:    model.TenantStatusEnabled,
					MaxBudget: -1,
					TpmLimit:  10,
				},
			},
		}
		tenant.RecordUsage(0, 10, "gpt-4o", 0)
		limitErr := service.CheckTenantRateLimits(tenant, "gpt-4o")
		require.NotNil(t, limitErr)
		assert.Equal(t, "project", limitErr.Scope)
		assert.Equal(t, int64(10), limitErr.Limit)
		assert.True(t, limitErr.IsTPM)
	})

	t.Run("ProjectModelTPM", func(t *testing.T) {
		tenant := &model.TenantContext{
			TeamId:    7008,
			ProjectId: 7008,
			Project: &model.Project{
				Id:     7008,
				TeamId: 7008,
				TenantPolicy: model.TenantPolicy{
					Status:         model.TenantStatusEnabled,
					MaxBudget:      -1,
					ModelTpmLimits: model.ModelLimitMap{"gpt-4o": 5},
				},
			},
		}
		tenant.RecordUsage(0, 5, "gpt-4o", 0)
		limitErr := service.CheckTenantRateLimits(tenant, "gpt-4o")
		require.NotNil(t, limitErr)
		assert.Equal(t, "project:gpt-4o", limitErr.Scope)
		assert.Equal(t, int64(5), limitErr.Limit)
		assert.True(t, limitErr.IsTPM)
		assert.Nil(t, service.CheckTenantRateLimits(tenant, "gpt-4o-mini"))
	})

	t.Run("OrganizationModelLimits", func(t *testing.T) {
		tenant := &model.TenantContext{
			OrganizationId: 7011,
			Organization: &model.Organization{
				Id: 7011,
				TenantPolicy: model.TenantPolicy{
					Status:         model.TenantStatusEnabled,
					MaxBudget:      -1,
					ModelRpmLimits: model.ModelLimitMap{"gpt-4o": 1},
					ModelTpmLimits: model.ModelLimitMap{"gpt-4o": 5},
				},
			},
		}
		tenant.RecordUsage(0, 5, "gpt-4o", 0)
		limitErr := service.CheckTenantRateLimits(tenant, "gpt-4o")
		require.NotNil(t, limitErr)
		assert.Equal(t, "organization:gpt-4o", limitErr.Scope)
		assert.Equal(t, int64(5), limitErr.Limit)
		assert.True(t, limitErr.IsTPM)
		assert.Equal(t, "Tenant rate limit exceeded: organization:gpt-4o reached 5 tokens per minute",
			service.FormatTenantRateLimitMessage(i18n.LangEn, limitErr))

		// TPM 拦截不会占用 RPM 额度。
		tenant.Organization.ModelTpmLimits = nil
		require.Nil(t, service.CheckTenantRateLimits(tenant, "gpt-4o"))
		limitErr = service.CheckTenantRateLimits(tenant, "gpt-4o")
		require.NotNil(t, limitErr)
		assert.Equal(t, "organization:gpt-4o", limitErr.Scope)
		assert.Equal(t, int64(1), limitErr.Limit)
		assert.False(t, limitErr.IsTPM)
		assert.Nil(t, service.CheckTenantRateLimits(tenant, "gpt-4o-mini"))
	})

	t.Run("TeamModelLimits", func(t *testing.T) {
		tenant := &model.TenantContext{
			TeamId: 7012,
			Team: &model.Team{
				Id: 7012,
				TenantPolicy: model.TenantPolicy{
					Status:         model.TenantStatusEnabled,
					MaxBudget:      -1,
					ModelRpmLimits: model.ModelLimitMap{"gpt-4o": 1},
					ModelTpmLimits: model.ModelLimitMap{"gpt-4o": 5},
				},
			},
		}
		tenant.RecordUsage(0, 5, "gpt-4o", 0)
		limitErr := service.CheckTenantRateLimits(tenant, "gpt-4o")
		require.NotNil(t, limitErr)
		assert.Equal(t, "team:gpt-4o", limitErr.Scope)
		assert.Equal(t, int64(5), limitErr.Limit)
		assert.True(t, limitErr.IsTPM)

		tenant.Team.ModelTpmLimits = nil
		require.Nil(t, service.CheckTenantRateLimits(tenant, "gpt-4o"))
		limitErr = service.CheckTenantRateLimits(tenant, "gpt-4o")
		require.NotNil(t, limitErr)
		assert.Equal(t, "team:gpt-4o", limitErr.Scope)
		assert.Equal(t, int64(1), limitErr.Limit)
		assert.False(t, limitErr.IsTPM)
		assert.Nil(t, service.CheckTenantRateLimits(tenant, "gpt-4o-mini"))
	})

	t.Run("TeamKeyUsesTeamPolicyOnly", func(t *testing.T) {
		tenant := &model.TenantContext{
			OrganizationId: 7013,
			TeamId:         7014,
			Organization: &model.Organization{
				Id: 7013,
				TenantPolicy: model.TenantPolicy{
					Status:         model.TenantStatusEnabled,
					MaxBudget:      -1,
					RpmLimit:       1,
					TpmLimit:       5,
					ModelRpmLimits: model.ModelLimitMap{"gpt-4o": 1},
					ModelTpmLimits: model.ModelLimitMap{"gpt-4o": 5},
				},
			},
			Team: &model.Team{
				Id: 7014,
				TenantPolicy: model.TenantPolicy{
					Status:         model.TenantStatusEnabled,
					MaxBudget:      -1,
					ModelRpmLimits: model.ModelLimitMap{"gpt-4o": 1},
					ModelTpmLimits: model.ModelLimitMap{"gpt-4o": 10},
				},
			},
		}
		tenant.RecordUsage(0, 10, "gpt-4o", 0)
		limitErr := service.CheckTenantRateLimits(tenant, "gpt-4o")
		require.NotNil(t, limitErr)
		assert.Equal(t, "team:gpt-4o", limitErr.Scope)
		assert.Equal(t, int64(10), limitErr.Limit)
		assert.True(t, limitErr.IsTPM)

		// 团队 Key 的用量不会累加到组织层，组织自己的 Key 仍可正常请求。
		orgKey := &model.TenantContext{OrganizationId: 7013, Organization: tenant.Organization}
		assert.Nil(t, service.CheckTenantRateLimits(orgKey, "gpt-4o"))

		// 清空团队策略后组织限流不会接管。
		tenant.Team.TenantPolicy = model.TenantPolicy{Status: model.TenantStatusEnabled, MaxBudget: -1}
		assert.Nil(t, service.CheckTenantRateLimits(tenant, "gpt-4o"))
		assert.Nil(t, service.CheckTenantRateLimits(tenant, "gpt-4o"))
	})

	t.Run("ProjectKeyUsesProjectPolicyOnly", func(t *testing.T) {
		tenant := &model.TenantContext{
			OrganizationId: 7015,
			TeamId:         7016,
			ProjectId:      7017,
			Organization: &model.Organization{
				Id: 7015,
				TenantPolicy: model.TenantPolicy{
					Status:         model.TenantStatusEnabled,
					MaxBudget:      -1,
					RpmLimit:       1,
					TpmLimit:       5,
					ModelRpmLimits: model.ModelLimitMap{"gpt-4o": 1},
					ModelTpmLimits: model.ModelLimitMap{"gpt-4o": 5},
				},
			},
			Team: &model.Team{
				Id: 7016,
				TenantPolicy: model.TenantPolicy{
					Status:         model.TenantStatusEnabled,
					MaxBudget:      -1,
					RpmLimit:       1,
					TpmLimit:       5,
					ModelRpmLimits: model.ModelLimitMap{"gpt-4o": 1},
					ModelTpmLimits: model.ModelLimitMap{"gpt-4o": 5},
				},
			},
			Project: &model.Project{
				Id:     7017,
				TeamId: 7016,
				TenantPolicy: model.TenantPolicy{
					Status:    model.TenantStatusEnabled,
					MaxBudget: -1,
				},
			},
		}
		tenant.RecordUsage(0, 10, "gpt-4o", 0)
		assert.Nil(t, service.CheckTenantRateLimits(tenant, "gpt-4o"))
		assert.Nil(t, service.CheckTenantRateLimits(tenant, "gpt-4o"))

		// 项目 Key 的用量不会累加到团队层，团队自己的 Key 仍可正常请求。
		teamKey := &model.TenantContext{OrganizationId: 7015, TeamId: 7016, Organization: tenant.Organization, Team: tenant.Team}
		assert.Nil(t, service.CheckTenantRateLimits(teamKey, "gpt-4o"))
	})

	t.Run("RecordUsageAccumulatesSpend", func(t *testing.T) {
		tenant := &model.TenantContext{
			OrganizationId: org.Id,
			TeamId:         team.Id,
			ProjectId:      project.Id,
			Organization:   &org,
			Team:           &team,
			Project:        &project,
		}
		requireTenantSpend := func(t *testing.T, wantOrg, wantTeam, wantProject, wantMember int64) {
			t.Helper()
			var storedOrg model.Organization
			require.NoError(t, db.First(&storedOrg, org.Id).Error)
			assert.Equal(t, wantOrg, storedOrg.Spend)
			var storedTeam model.Team
			require.NoError(t, db.First(&storedTeam, team.Id).Error)
			assert.Equal(t, wantTeam, storedTeam.Spend)
			var storedProject model.Project
			require.NoError(t, db.First(&storedProject, project.Id).Error)
			assert.Equal(t, wantProject, storedProject.Spend)
			var storedMember model.TeamMember
			require.NoError(t, db.Where("team_id = ? AND user_id = ?", team.Id, memberUser.Id).First(&storedMember).Error)
			assert.Equal(t, wantMember, storedMember.Spend)
		}

		tenant.RecordUsage(150, 0, "gpt-4o", memberUser.Id)
		requireTenantSpend(t, 150, 150, 150, 150)

		tenant.RecordUsage(50, 0, "gpt-4o", 0)
		requireTenantSpend(t, 200, 200, 200, 150)

		model.AddTenantSpend(org.Id, team.Id, project.Id, memberUser.Id, 0)
		requireTenantSpend(t, 200, 200, 200, 150)
		model.AddTenantSpend(org.Id, team.Id, project.Id, memberUser.Id, -5)
		requireTenantSpend(t, 200, 200, 200, 150)
	})

	t.Run("ResolveTenantIdsForToken", func(t *testing.T) {
		organizationId, teamId, projectId := model.ResolveTenantIdsForToken(&model.Token{TeamId: team.Id, ProjectId: project.Id})
		assert.Equal(t, org.Id, organizationId)
		assert.Equal(t, team.Id, teamId)
		assert.Equal(t, project.Id, projectId)

		organizationId, teamId, projectId = model.ResolveTenantIdsForToken(nil)
		assert.Zero(t, organizationId)
		assert.Zero(t, teamId)
		assert.Zero(t, projectId)
	})
}

func TestTenantLogFiltersAndStats(t *testing.T) {
	db := setupTenantTestDB(t)
	require.NoError(t, i18n.Init())
	now := common.GetTimestamp()
	logs := []model.Log{
		{UserId: 11, Username: "org-a-member", CreatedAt: now - 30, Type: model.LogTypeConsume, ModelName: "gpt-4o", Quota: 100, PromptTokens: 10, CompletionTokens: 5, OrganizationId: 101, TeamId: 201, ProjectId: 301, ChannelId: 8, RequestId: "org-a-consume"},
		{UserId: 11, Username: "org-a-member", CreatedAt: now - 20, Type: model.LogTypeError, ModelName: "gpt-4o", OrganizationId: 101, TeamId: 201, ProjectId: 301, ChannelId: 8, RequestId: "org-a-error"},
		{UserId: 11, Username: "org-a-member", CreatedAt: now - 10, Type: model.LogTypeConsume, ModelName: "gpt-4o-mini", Quota: 40, PromptTokens: 4, CompletionTokens: 1, OrganizationId: 101, TeamId: 202, ProjectId: 302, ChannelId: 9, RequestId: "org-a-other-team"},
		{UserId: 12, Username: "org-b-member", CreatedAt: now - 5, Type: model.LogTypeConsume, ModelName: "gpt-4o", Quota: 70, PromptTokens: 7, CompletionTokens: 3, OrganizationId: 102, TeamId: 203, ProjectId: 303, RequestId: "org-b-consume"},
		{UserId: 12, Username: "org-b-member", CreatedAt: now, Type: model.LogTypeConsume, ModelName: "gpt-4o", Quota: 30, PromptTokens: 3, CompletionTokens: 2, RequestId: "untagged-consume"},
	}
	require.NoError(t, db.Create(&logs).Error)

	t.Run("AdminListFiltersByTenant", func(t *testing.T) {
		listed := callLogHandler(t, GetAllLogs, 1, common.RoleAdminUser, "organization_id=101&team_id=201&project_id=301")[0]
		require.Equal(t, true, listed["success"])
		data := listed["data"].(map[string]any)
		assert.EqualValues(t, 2, data["total"])
		items := data["items"].([]any)
		require.Len(t, items, 2)
		ids := []any{items[0].(map[string]any)["request_id"], items[1].(map[string]any)["request_id"]}
		assert.ElementsMatch(t, []any{"org-a-consume", "org-a-error"}, ids)

		byProject := callLogHandler(t, GetAllLogs, 1, common.RoleAdminUser, "project_id=302")[0]
		require.Equal(t, true, byProject["success"])
		assert.EqualValues(t, 1, byProject["data"].(map[string]any)["total"])
	})

	t.Run("AdminStatFiltersByTenant", func(t *testing.T) {
		stat := callLogHandler(t, GetLogsStat, 1, common.RoleAdminUser, "organization_id=101")[0]
		require.Equal(t, true, stat["success"])
		assert.Equal(t, map[string]any{"quota": 140.0, "rpm": 2.0, "tpm": 20.0}, stat["data"])

		projectStat := callLogHandler(t, GetLogsStat, 1, common.RoleAdminUser, "organization_id=101&project_id=302")[0]
		require.Equal(t, true, projectStat["success"])
		assert.Equal(t, map[string]any{"quota": 40.0, "rpm": 1.0, "tpm": 5.0}, projectStat["data"])
	})

	t.Run("UserListAndStatKeepTenantAndChannelFilters", func(t *testing.T) {
		listed := callLogHandler(t, GetUserLogs, 11, common.RoleCommonUser, "team_id=202&username=org-b-member")[0]
		require.Equal(t, true, listed["success"])
		data := listed["data"].(map[string]any)
		assert.EqualValues(t, 1, data["total"])
		items := data["items"].([]any)
		require.Len(t, items, 1)
		assert.Equal(t, "org-a-other-team", items[0].(map[string]any)["request_id"])

		stat := callLogHandler(t, GetLogsSelfStat, 11, common.RoleCommonUser, "organization_id=101&project_id=302&channel=9&username=org-b-member")[0]
		require.Equal(t, true, stat["success"])
		assert.Equal(t, map[string]any{"quota": 40.0, "rpm": 1.0, "tpm": 5.0}, stat["data"])

		otherChannel := callLogHandler(t, GetLogsSelfStat, 11, common.RoleCommonUser, "channel=8")[0]
		require.Equal(t, true, otherChannel["success"])
		assert.Equal(t, map[string]any{"quota": 100.0, "rpm": 1.0, "tpm": 15.0}, otherChannel["data"])
	})

	t.Run("ExportFiltersByTenant", func(t *testing.T) {
		lines := callLogHandler(t, ExportAllLogs, 1, common.RoleAdminUser, "organization_id=101&team_id=201&project_id=301")
		require.Len(t, lines, 3)
		assert.Equal(t, []any{"org-a-error", "org-a-consume"}, exportedRequestIds(lines))
		assert.Equal(t, map[string]any{"success": true, "message": "", "data": map[string]any{"count": float64(2)}}, lines[2])
	})
}

func TestTenantMemberUserCandidates(t *testing.T) {
	db := setupTenantTestDB(t)
	admin := seedTenantUser(t, db, "candidate-admin", common.RoleAdminUser)
	root := seedTenantUser(t, db, "candidate-root", common.RoleRootUser)
	orgAdmin := seedTenantUser(t, db, "candidate-org-admin", common.RoleCommonUser)
	orgMember := seedTenantUser(t, db, "candidate-org-member", common.RoleCommonUser)
	teamAdmin := seedTenantUser(t, db, "candidate-team-admin", common.RoleCommonUser)
	teamUser := seedTenantUser(t, db, "candidate-team-user", common.RoleCommonUser)
	outsider := seedTenantUser(t, db, "candidate-outsider", common.RoleCommonUser)
	otherOrgMember := seedTenantUser(t, db, "candidate-elsewhere", common.RoleCommonUser)
	target := seedTenantUser(t, db, "candidate-alice", common.RoleCommonUser)
	require.NoError(t, db.Model(&model.User{}).Where("id = ?", target.Id).Update("email", "alice@example.com").Error)
	disabled := seedTenantUser(t, db, "candidate-disabled", common.RoleCommonUser)
	require.NoError(t, db.Model(&model.User{}).Where("id = ?", disabled.Id).Update("status", common.UserStatusDisabled).Error)
	for i := range 25 {
		seedTenantUser(t, db, fmt.Sprintf("candidate-bulk-%c", 'a'+i), common.RoleCommonUser)
	}

	_, recorder := callTenantHandler(t, http.MethodPost, "/api/organization/", map[string]any{"name": "Candidates"}, root.Id, CreateOrganization)
	var org model.Organization
	requireTenantAPISuccess(t, recorder, &org)
	require.NoError(t, db.Create(&model.OrganizationMember{OrganizationId: org.Id, UserId: orgAdmin.Id, Role: model.OrganizationRoleAdmin, CreatedAt: common.GetTimestamp()}).Error)
	require.NoError(t, db.Create(&model.OrganizationMember{OrganizationId: org.Id, UserId: orgMember.Id, Role: model.OrganizationRoleMember, CreatedAt: common.GetTimestamp()}).Error)
	// 另一个组织及其成员，用于验证候选用户排除所有已归属组织的用户。
	_, recorder = callTenantHandler(t, http.MethodPost, "/api/organization/", map[string]any{"name": "Candidates Other"}, root.Id, CreateOrganization)
	var otherOrg model.Organization
	requireTenantAPISuccess(t, recorder, &otherOrg)
	otherOrgParam := gin.Param{Key: "id", Value: strconv.Itoa(otherOrg.Id)}
	_, recorder = callTenantHandler(t, http.MethodPost, "/api/organization/"+strconv.Itoa(otherOrg.Id)+"/members", map[string]any{"user_id": otherOrgMember.Id}, admin.Id, AddOrganizationMember, otherOrgParam)
	var addedOtherOrg model.OrganizationMember
	requireTenantAPISuccess(t, recorder, &addedOtherOrg)
	orgParam := gin.Param{Key: "id", Value: strconv.Itoa(org.Id)}
	orgTarget := "/api/organization/" + strconv.Itoa(org.Id) + "/user-candidates"

	t.Run("organization candidates allow global and organization admins only", func(t *testing.T) {
		for _, userId := range []int{admin.Id, orgAdmin.Id} {
			_, rec := callTenantHandler(t, http.MethodGet, orgTarget+"?keyword=alice", nil, userId, GetOrganizationUserCandidates, orgParam)
			var candidates []tenantUserBriefPayload
			requireTenantAPISuccess(t, rec, &candidates)
			require.Len(t, candidates, 1)
			assert.Equal(t, target.Id, candidates[0].Id)
		}
		_, rec := callTenantHandler(t, http.MethodGet, orgTarget, nil, orgMember.Id, GetOrganizationUserCandidates, orgParam)
		requireTenantAPIFailure(t, rec, http.StatusForbidden, "Permission denied")
		_, rec = callTenantHandler(t, http.MethodGet, orgTarget, nil, outsider.Id, GetOrganizationUserCandidates, orgParam)
		requireTenantAPIFailure(t, rec, http.StatusNotFound, "Organization not found")
		_, rec = callTenantHandler(t, http.MethodGet, "/api/organization/99999/user-candidates", nil, admin.Id, GetOrganizationUserCandidates, gin.Param{Key: "id", Value: "99999"})
		requireTenantAPIFailure(t, rec, http.StatusNotFound, "Organization not found")
	})

	t.Run("organization candidates match keyword and id with brief fields only", func(t *testing.T) {
		_, rec := callTenantHandler(t, http.MethodGet, orgTarget+"?keyword=alice", nil, admin.Id, GetOrganizationUserCandidates, orgParam)
		var byName []tenantUserBriefPayload
		requireTenantAPISuccess(t, rec, &byName)
		require.Len(t, byName, 1)
		assert.Equal(t, tenantUserBriefPayload{
			Id:          target.Id,
			Username:    target.Username,
			DisplayName: target.DisplayName,
			Email:       "alice@example.com",
		}, byName[0])

		_, rec = callTenantHandler(t, http.MethodGet, orgTarget+"?keyword="+strconv.Itoa(target.Id), nil, admin.Id, GetOrganizationUserCandidates, orgParam)
		var byId []tenantUserBriefPayload
		requireTenantAPISuccess(t, rec, &byId)
		require.Len(t, byId, 1)
		assert.Equal(t, target.Id, byId[0].Id)

		_, rec = callTenantHandler(t, http.MethodGet, orgTarget+"?keyword=alice", nil, admin.Id, GetOrganizationUserCandidates, orgParam)
		var raw []map[string]any
		requireTenantAPISuccess(t, rec, &raw)
		require.Len(t, raw, 1)
		keys := make([]string, 0, len(raw[0]))
		for key := range raw[0] {
			keys = append(keys, key)
		}
		assert.ElementsMatch(t, []string{"id", "username", "display_name", "email"}, keys)
	})

	t.Run("organization candidates exclude disabled users and cap the list", func(t *testing.T) {
		_, rec := callTenantHandler(t, http.MethodGet, orgTarget, nil, admin.Id, GetOrganizationUserCandidates, orgParam)
		var all []tenantUserBriefPayload
		requireTenantAPISuccess(t, rec, &all)
		require.Len(t, all, tenantUserCandidateLimit)
		for _, candidate := range all {
			assert.NotEqual(t, disabled.Id, candidate.Id)
		}

		_, rec = callTenantHandler(t, http.MethodGet, orgTarget+"?keyword=disabled", nil, admin.Id, GetOrganizationUserCandidates, orgParam)
		var disabledMatches []tenantUserBriefPayload
		requireTenantAPISuccess(t, rec, &disabledMatches)
		assert.Empty(t, disabledMatches)
	})

	t.Run("organization candidates exclude existing members on request", func(t *testing.T) {
		_, rec := callTenantHandler(t, http.MethodGet, orgTarget+"?keyword=org", nil, orgAdmin.Id, GetOrganizationUserCandidates, orgParam)
		var allMatches []tenantUserBriefPayload
		requireTenantAPISuccess(t, rec, &allMatches)
		require.Len(t, allMatches, 2)

		_, rec = callTenantHandler(t, http.MethodGet, orgTarget+"?keyword=org&exclude_members=true", nil, orgAdmin.Id, GetOrganizationUserCandidates, orgParam)
		var excluded []tenantUserBriefPayload
		requireTenantAPISuccess(t, rec, &excluded)
		assert.Empty(t, excluded)

		_, rec = callTenantHandler(t, http.MethodGet, orgTarget+"?keyword=candidate-team&exclude_members=true", nil, orgAdmin.Id, GetOrganizationUserCandidates, orgParam)
		var nonMembers []tenantUserBriefPayload
		requireTenantAPISuccess(t, rec, &nonMembers)
		require.Len(t, nonMembers, 2)

		_, rec = callTenantHandler(t, http.MethodGet, orgTarget+"?keyword=candidate-elsewhere", nil, orgAdmin.Id, GetOrganizationUserCandidates, orgParam)
		var otherOrgMatches []tenantUserBriefPayload
		requireTenantAPISuccess(t, rec, &otherOrgMatches)
		require.Len(t, otherOrgMatches, 1)
		assert.Equal(t, otherOrgMember.Id, otherOrgMatches[0].Id)

		_, rec = callTenantHandler(t, http.MethodGet, orgTarget+"?keyword=candidate-elsewhere&exclude_members=true", nil, orgAdmin.Id, GetOrganizationUserCandidates, orgParam)
		var excludedOtherOrg []tenantUserBriefPayload
		requireTenantAPISuccess(t, rec, &excludedOtherOrg)
		assert.Empty(t, excludedOtherOrg)
	})

	_, recorder = callTenantHandler(t, http.MethodPost, "/api/team/", map[string]any{"organization_id": org.Id, "name": "Candidates Team"}, admin.Id, CreateTeam)
	var team tenantTeamPayload
	requireTenantAPISuccess(t, recorder, &team)
	require.NoError(t, db.Create(&model.TeamMember{TeamId: team.Id, UserId: teamAdmin.Id, Role: model.TeamRoleAdmin, MaxBudgetInTeam: -1, CreatedAt: common.GetTimestamp()}).Error)
	require.NoError(t, db.Create(&model.TeamMember{TeamId: team.Id, UserId: teamUser.Id, Role: model.TeamRoleUser, MaxBudgetInTeam: -1, CreatedAt: common.GetTimestamp()}).Error)
	teamParam := gin.Param{Key: "id", Value: strconv.Itoa(team.Id)}
	teamTarget := "/api/team/" + strconv.Itoa(team.Id) + "/user-candidates"

	t.Run("team candidates allow team admins and above only", func(t *testing.T) {
		_, rec := callTenantHandler(t, http.MethodGet, teamTarget, nil, teamUser.Id, GetTeamUserCandidates, teamParam)
		requireTenantAPIFailure(t, rec, http.StatusForbidden, "Permission denied")
		_, rec = callTenantHandler(t, http.MethodGet, teamTarget, nil, outsider.Id, GetTeamUserCandidates, teamParam)
		requireTenantAPIFailure(t, rec, http.StatusNotFound, "Team not found")

		for _, userId := range []int{teamAdmin.Id, orgAdmin.Id, admin.Id} {
			_, rec := callTenantHandler(t, http.MethodGet, teamTarget+"?keyword=alice", nil, userId, GetTeamUserCandidates, teamParam)
			var candidates []tenantUserBriefPayload
			requireTenantAPISuccess(t, rec, &candidates)
			require.Len(t, candidates, 1)
			assert.Equal(t, target.Id, candidates[0].Id)
		}

		_, rec = callTenantHandler(t, http.MethodGet, teamTarget+"?keyword=disabled", nil, teamAdmin.Id, GetTeamUserCandidates, teamParam)
		var disabledMatches []tenantUserBriefPayload
		requireTenantAPISuccess(t, rec, &disabledMatches)
		assert.Empty(t, disabledMatches)
	})

	t.Run("team candidates exclude existing members on request", func(t *testing.T) {
		_, rec := callTenantHandler(t, http.MethodGet, teamTarget+"?keyword=candidate-admin&exclude_members=true", nil, teamAdmin.Id, GetTeamUserCandidates, teamParam)
		var ownerMatches []tenantUserBriefPayload
		requireTenantAPISuccess(t, rec, &ownerMatches)
		assert.Empty(t, ownerMatches)

		_, rec = callTenantHandler(t, http.MethodGet, teamTarget+"?keyword=candidate-team&exclude_members=true", nil, teamAdmin.Id, GetTeamUserCandidates, teamParam)
		var memberMatches []tenantUserBriefPayload
		requireTenantAPISuccess(t, rec, &memberMatches)
		assert.Empty(t, memberMatches)

		_, rec = callTenantHandler(t, http.MethodGet, teamTarget+"?keyword=alice&exclude_members=true", nil, teamAdmin.Id, GetTeamUserCandidates, teamParam)
		var candidates []tenantUserBriefPayload
		requireTenantAPISuccess(t, rec, &candidates)
		require.Len(t, candidates, 1)
		assert.Equal(t, target.Id, candidates[0].Id)
	})

	_, recorder = callTenantHandler(t, http.MethodPost, "/api/project/", map[string]any{"team_id": team.Id, "name": "Candidates Project"}, admin.Id, CreateProject)
	var project model.Project
	requireTenantAPISuccess(t, recorder, &project)
	projectParam := gin.Param{Key: "id", Value: strconv.Itoa(project.Id)}
	projectTarget := "/api/project/" + strconv.Itoa(project.Id) + "/user-candidates"
	_, recorder = callTenantHandler(t, http.MethodPost, "/api/project/"+strconv.Itoa(project.Id)+"/members", map[string]any{"user_id": teamAdmin.Id, "role": model.ProjectRoleMember}, admin.Id, AddProjectMember, projectParam)
	var addedProjectMember model.ProjectMember
	requireTenantAPISuccess(t, recorder, &addedProjectMember)

	t.Run("project candidates exclude existing members on request", func(t *testing.T) {
		_, rec := callTenantHandler(t, http.MethodGet, projectTarget+"?keyword=candidate-admin", nil, admin.Id, GetProjectUserCandidates, projectParam)
		var ownerMatches []tenantUserBriefPayload
		requireTenantAPISuccess(t, rec, &ownerMatches)
		require.Len(t, ownerMatches, 1)
		assert.Equal(t, admin.Id, ownerMatches[0].Id)

		_, rec = callTenantHandler(t, http.MethodGet, projectTarget+"?keyword=candidate-admin&exclude_members=true", nil, admin.Id, GetProjectUserCandidates, projectParam)
		var excludedOwner []tenantUserBriefPayload
		requireTenantAPISuccess(t, rec, &excludedOwner)
		assert.Empty(t, excludedOwner)

		_, rec = callTenantHandler(t, http.MethodGet, projectTarget+"?keyword=candidate-team-admin&exclude_members=true", nil, admin.Id, GetProjectUserCandidates, projectParam)
		var excludedMember []tenantUserBriefPayload
		requireTenantAPISuccess(t, rec, &excludedMember)
		assert.Empty(t, excludedMember)

		_, rec = callTenantHandler(t, http.MethodGet, projectTarget+"?keyword=candidate-alice&exclude_members=true", nil, admin.Id, GetProjectUserCandidates, projectParam)
		var nonMembers []tenantUserBriefPayload
		requireTenantAPISuccess(t, rec, &nonMembers)
		require.Len(t, nonMembers, 1)
		assert.Equal(t, target.Id, nonMembers[0].Id)
	})
}

func TestTenantResourceScopeManagement(t *testing.T) {
	db := setupTenantTestDB(t)
	confirmPaymentComplianceForTest(t)

	admin := seedTenantUser(t, db, "scope-admin", common.RoleAdminUser)
	root := seedTenantUser(t, db, "scope-root", common.RoleRootUser)
	orgAdmin := seedTenantUser(t, db, "scope-org-admin", common.RoleCommonUser)
	orgMember := seedTenantUser(t, db, "scope-org-member", common.RoleCommonUser)
	teamOwner := seedTenantUser(t, db, "scope-team-owner", common.RoleCommonUser)
	teamUser := seedTenantUser(t, db, "scope-team-user", common.RoleCommonUser)
	projectOwner := seedTenantUser(t, db, "scope-project-owner", common.RoleCommonUser)
	projectMember := seedTenantUser(t, db, "scope-project-member", common.RoleCommonUser)
	projectAdmin := seedTenantUser(t, db, "scope-project-admin", common.RoleCommonUser)
	outsider := seedTenantUser(t, db, "scope-outsider", common.RoleCommonUser)

	_, recorder := callTenantHandler(t, http.MethodPost, "/api/organization/", map[string]any{
		"name":       "ScopeOrg",
		"models":     []string{"gpt-4o", "gpt-4o-mini"},
		"max_budget": 1000,
	}, root.Id, CreateOrganization)
	var org model.Organization
	requireTenantAPISuccess(t, recorder, &org)
	require.NoError(t, db.Create(&model.OrganizationMember{
		OrganizationId: org.Id,
		UserId:         orgAdmin.Id,
		Role:           model.OrganizationRoleAdmin,
		CreatedAt:      common.GetTimestamp(),
	}).Error)
	orgParam := gin.Param{Key: "id", Value: strconv.Itoa(org.Id)}
	orgMembersTarget := "/api/organization/" + strconv.Itoa(org.Id) + "/members"

	t.Run("organization member budgets", func(t *testing.T) {
		_, rec := callTenantHandler(t, http.MethodPost, orgMembersTarget, map[string]any{
			"user_id":    orgMember.Id,
			"role":       model.OrganizationRoleMember,
			"max_budget": 200,
		}, orgAdmin.Id, AddOrganizationMember, orgParam)
		var added model.OrganizationMember
		requireTenantAPISuccess(t, rec, &added)
		assert.Equal(t, int64(200), added.MaxBudget)
		stored, err := model.GetOrganizationMember(org.Id, orgMember.Id)
		require.NoError(t, err)
		assert.Equal(t, int64(200), stored.MaxBudget)

		_, rec = callTenantHandler(t, http.MethodPut, orgMembersTarget+"/"+strconv.Itoa(orgMember.Id), map[string]any{
			"max_budget": 300,
		}, orgAdmin.Id, UpdateOrganizationMember, orgParam, gin.Param{Key: "user_id", Value: strconv.Itoa(orgMember.Id)})
		var updated model.OrganizationMember
		requireTenantAPISuccess(t, rec, &updated)
		assert.Equal(t, int64(300), updated.MaxBudget)

		_, rec = callTenantHandler(t, http.MethodPut, orgMembersTarget+"/"+strconv.Itoa(orgMember.Id), map[string]any{
			"max_budget": 1500,
		}, orgAdmin.Id, UpdateOrganizationMember, orgParam, gin.Param{Key: "user_id", Value: strconv.Itoa(orgMember.Id)})
		requireTenantAPIFailure(t, rec, http.StatusOK, "Budget cannot exceed the parent budget")
	})

	_, recorder = callTenantHandler(t, http.MethodPost, "/api/team/", map[string]any{
		"organization_id":    org.Id,
		"name":               "ScopeTeam",
		"models":             []string{"gpt-4o"},
		"max_budget":         500,
		"team_member_budget": 100,
	}, orgAdmin.Id, CreateTeam)
	var teamPayload tenantTeamPayload
	requireTenantAPISuccess(t, recorder, &teamPayload)
	team := teamPayload.Team
	assert.Equal(t, orgAdmin.Id, team.OwnerId)
	assert.Equal(t, orgAdmin.Id, team.CreatedBy)
	teamParam := gin.Param{Key: "id", Value: strconv.Itoa(team.Id)}
	teamMembersTarget := "/api/team/" + strconv.Itoa(team.Id) + "/members"
	teamOwnerTarget := "/api/team/" + strconv.Itoa(team.Id) + "/owner"

	t.Run("team owner transfer and member budgets", func(t *testing.T) {
		_, rec := callTenantHandler(t, http.MethodPost, teamMembersTarget, map[string]any{
			"user_id":            teamUser.Id,
			"role":               model.TeamRoleUser,
			"max_budget_in_team": 50,
		}, orgAdmin.Id, AddTeamMember, teamParam)
		var member model.TeamMember
		requireTenantAPISuccess(t, rec, &member)
		assert.Equal(t, int64(50), member.MaxBudgetInTeam)

		_, rec = callTenantHandler(t, http.MethodPut, teamMembersTarget+"/"+strconv.Itoa(orgAdmin.Id), map[string]any{
			"role": model.TeamRoleUser,
		}, orgAdmin.Id, UpdateTeamMember, teamParam, gin.Param{Key: "user_id", Value: strconv.Itoa(orgAdmin.Id)})
		requireTenantAPIFailure(t, rec, http.StatusOK, "Team owner must remain a team admin")

		_, rec = callTenantHandler(t, http.MethodPost, teamOwnerTarget, map[string]any{"user_id": teamOwner.Id}, teamUser.Id, TransferTeamOwner, teamParam)
		requireTenantAPIFailure(t, rec, http.StatusForbidden, "Permission denied")

		_, rec = callTenantHandler(t, http.MethodPost, teamOwnerTarget, map[string]any{"user_id": teamOwner.Id}, orgAdmin.Id, TransferTeamOwner, teamParam)
		var transferred tenantTeamPayload
		requireTenantAPISuccess(t, rec, &transferred)
		assert.Equal(t, teamOwner.Id, transferred.OwnerId)
		newOwnerMember, err := model.GetTeamMember(team.Id, teamOwner.Id)
		require.NoError(t, err)
		assert.Equal(t, model.TeamRoleAdmin, newOwnerMember.Role)
		// 转移后原拥有者保留团队管理员角色。
		oldOwnerMember, err := model.GetTeamMember(team.Id, orgAdmin.Id)
		require.NoError(t, err)
		assert.Equal(t, model.TeamRoleAdmin, oldOwnerMember.Role)
		_, rec = callTenantHandler(t, http.MethodPut, teamMembersTarget+"/"+strconv.Itoa(teamOwner.Id), map[string]any{
			"role": model.TeamRoleUser,
		}, teamOwner.Id, UpdateTeamMember, teamParam, gin.Param{Key: "user_id", Value: strconv.Itoa(teamOwner.Id)})
		requireTenantAPIFailure(t, rec, http.StatusOK, "Team owner must remain a team admin")

		for _, entry := range []struct {
			userID int
			budget int64
		}{
			{userID: projectOwner.Id, budget: 80},
			{userID: projectMember.Id, budget: 30},
			{userID: projectAdmin.Id, budget: 20},
		} {
			_, rec := callTenantHandler(t, http.MethodPost, teamMembersTarget, map[string]any{
				"user_id":            entry.userID,
				"role":               model.TeamRoleUser,
				"max_budget_in_team": entry.budget,
			}, teamOwner.Id, AddTeamMember, teamParam)
			var added model.TeamMember
			requireTenantAPISuccess(t, rec, &added)
			assert.Equal(t, entry.budget, added.MaxBudgetInTeam)
		}
	})

	_, recorder = callTenantHandler(t, http.MethodPost, "/api/project/", map[string]any{
		"team_id":    team.Id,
		"name":       "ScopeProject",
		"max_budget": 200,
	}, teamOwner.Id, CreateProject)
	var project model.Project
	requireTenantAPISuccess(t, recorder, &project)
	assert.Equal(t, teamOwner.Id, project.OwnerId)
	assert.Equal(t, teamOwner.Id, project.CreatedBy)
	creatorProjectMember, err := model.GetProjectMember(project.Id, teamOwner.Id)
	require.NoError(t, err)
	assert.Equal(t, model.ProjectRoleAdmin, creatorProjectMember.Role)
	projectParam := gin.Param{Key: "id", Value: strconv.Itoa(project.Id)}
	projectMembersTarget := "/api/project/" + strconv.Itoa(project.Id) + "/members"
	projectOwnerTarget := "/api/project/" + strconv.Itoa(project.Id) + "/owner"

	t.Run("project owner transfer and member budgets", func(t *testing.T) {
		_, rec := callTenantHandler(t, http.MethodPut, projectMembersTarget+"/"+strconv.Itoa(teamOwner.Id), map[string]any{
			"role": model.ProjectRoleMember,
		}, teamOwner.Id, UpdateProjectMember, projectParam, gin.Param{Key: "user_id", Value: strconv.Itoa(teamOwner.Id)})
		requireTenantAPIFailure(t, rec, http.StatusOK, "Project owner must remain a project admin")

		// 除拥有者外可以添加其他项目管理员。
		_, rec = callTenantHandler(t, http.MethodPost, projectMembersTarget, map[string]any{
			"user_id": projectAdmin.Id,
			"role":    model.ProjectRoleAdmin,
		}, teamOwner.Id, AddProjectMember, projectParam)
		var addedAdmin model.ProjectMember
		requireTenantAPISuccess(t, rec, &addedAdmin)
		assert.Equal(t, model.ProjectRoleAdmin, addedAdmin.Role)

		_, rec = callTenantHandler(t, http.MethodPost, projectOwnerTarget, map[string]any{"user_id": projectOwner.Id}, teamOwner.Id, TransferProjectOwner, projectParam)
		var transferred model.Project
		requireTenantAPISuccess(t, rec, &transferred)
		assert.Equal(t, projectOwner.Id, transferred.OwnerId)
		ownerMember, err := model.GetProjectMember(project.Id, projectOwner.Id)
		require.NoError(t, err)
		assert.Equal(t, model.ProjectRoleAdmin, ownerMember.Role)
		oldOwnerMember, err := model.GetProjectMember(project.Id, teamOwner.Id)
		require.NoError(t, err)
		assert.Equal(t, model.ProjectRoleAdmin, oldOwnerMember.Role)
		_, rec = callTenantHandler(t, http.MethodPut, projectMembersTarget+"/"+strconv.Itoa(projectOwner.Id), map[string]any{
			"role": model.ProjectRoleMember,
		}, projectOwner.Id, UpdateProjectMember, projectParam, gin.Param{Key: "user_id", Value: strconv.Itoa(projectOwner.Id)})
		requireTenantAPIFailure(t, rec, http.StatusOK, "Project owner must remain a project admin")

		_, rec = callTenantHandler(t, http.MethodPost, projectOwnerTarget, map[string]any{"user_id": outsider.Id}, projectOwner.Id, TransferProjectOwner, projectParam)
		requireTenantAPIFailure(t, rec, http.StatusOK, "User must be a team member")

		memberParam := gin.Param{Key: "user_id", Value: strconv.Itoa(projectMember.Id)}
		_, rec = callTenantHandler(t, http.MethodPost, projectMembersTarget, map[string]any{
			"user_id":    projectMember.Id,
			"role":       model.ProjectRoleMember,
			"max_budget": 50,
		}, projectOwner.Id, AddProjectMember, projectParam)
		var added model.ProjectMember
		requireTenantAPISuccess(t, rec, &added)
		assert.Equal(t, int64(50), added.MaxBudget)

		_, rec = callTenantHandler(t, http.MethodPut, projectMembersTarget+"/"+strconv.Itoa(projectMember.Id), map[string]any{
			"max_budget": 60,
		}, projectOwner.Id, UpdateProjectMember, projectParam, memberParam)
		var updated model.ProjectMember
		requireTenantAPISuccess(t, rec, &updated)
		assert.Equal(t, int64(60), updated.MaxBudget)

		_, rec = callTenantHandler(t, http.MethodPut, projectMembersTarget+"/"+strconv.Itoa(projectMember.Id), map[string]any{
			"max_budget": 500,
		}, projectOwner.Id, UpdateProjectMember, projectParam, memberParam)
		requireTenantAPIFailure(t, rec, http.StatusOK, "Project member budget cannot exceed the project budget")
	})

	t.Run("model metadata scoped to organization team and project", func(t *testing.T) {
		createModel := func(userID int, body map[string]any) model.Model {
			t.Helper()
			_, rec := callTenantHandler(t, http.MethodPost, "/api/models/", body, userID, CreateModelMeta)
			var created model.Model
			requireTenantAPISuccess(t, rec, &created)
			return created
		}
		loadModel := func(id int) model.Model {
			t.Helper()
			var stored model.Model
			require.NoError(t, db.First(&stored, id).Error)
			return stored
		}
		publicModel := createModel(admin.Id, map[string]any{"model_name": "scope-model-public", "status": 1})
		assert.Equal(t, model.ResourceScopePublic, publicModel.OwnerScope)
		assert.Zero(t, publicModel.OwnerId)
		orgModel := createModel(orgAdmin.Id, map[string]any{
			"model_name": "scope-model-org", "status": 1,
			"owner_scope": model.ResourceScopeOrganization, "owner_id": org.Id,
		})
		assert.Equal(t, model.ResourceScopeOrganization, orgModel.OwnerScope)
		assert.Equal(t, org.Id, orgModel.OwnerId)
		teamModel := createModel(teamOwner.Id, map[string]any{
			"model_name": "scope-model-team", "status": 1,
			"owner_scope": model.ResourceScopeTeam, "owner_id": team.Id,
		})
		assert.Equal(t, model.ResourceScopeTeam, teamModel.OwnerScope)
		moveModel := createModel(teamOwner.Id, map[string]any{
			"model_name": "scope-model-team-move", "status": 1,
			"owner_scope": model.ResourceScopeTeam, "owner_id": team.Id,
		})
		projectModel := createModel(projectOwner.Id, map[string]any{
			"model_name": "scope-model-project", "status": 1,
			"owner_scope": model.ResourceScopeProject, "owner_id": project.Id,
		})
		assert.Equal(t, model.ResourceScopeProject, projectModel.OwnerScope)
		assert.Equal(t, project.Id, projectModel.OwnerId)
		// 系统管理员只能创建公共与组织归属模型，团队和项目归属属于组织内部资源。
		adminOrgModel := createModel(admin.Id, map[string]any{
			"model_name": "scope-model-admin-org", "status": 1,
			"owner_scope": model.ResourceScopeOrganization, "owner_id": org.Id,
		})
		assert.Equal(t, model.ResourceScopeOrganization, adminOrgModel.OwnerScope)
		assert.Equal(t, org.Id, adminOrgModel.OwnerId)
		for _, tc := range []struct {
			name    string
			scope   string
			ownerID int
		}{
			{name: "team", scope: model.ResourceScopeTeam, ownerID: team.Id},
			{name: "project", scope: model.ResourceScopeProject, ownerID: project.Id},
		} {
			_, rec := callTenantHandler(t, http.MethodPost, "/api/models/", map[string]any{
				"model_name": "scope-model-admin-" + tc.name, "status": 1,
				"owner_scope": tc.scope, "owner_id": tc.ownerID,
			}, admin.Id, CreateModelMeta)
			requireTenantAPIFailure(t, rec, http.StatusForbidden, "Permission denied")
		}

		_, rec := callTenantHandler(t, http.MethodPost, "/api/models/", map[string]any{"model_name": "scope-model-denied", "status": 1}, orgAdmin.Id, CreateModelMeta)
		requireTenantAPIFailure(t, rec, http.StatusForbidden, "Permission denied")
		_, rec = callTenantHandler(t, http.MethodPost, "/api/models/", map[string]any{
			"model_name": "scope-model-denied", "status": 1,
			"owner_scope": model.ResourceScopeTeam, "owner_id": team.Id,
		}, teamUser.Id, CreateModelMeta)
		requireTenantAPIFailure(t, rec, http.StatusForbidden, "Permission denied")
		_, rec = callTenantHandler(t, http.MethodPost, "/api/models/", map[string]any{
			"model_name": "scope-model-bad", "status": 1, "owner_scope": model.ResourceScopeTeam,
		}, teamOwner.Id, CreateModelMeta)
		requireTenantAPIFailure(t, rec, http.StatusOK, "Resource scope owner is required")
		_, rec = callTenantHandler(t, http.MethodPost, "/api/models/", map[string]any{
			"model_name": "scope-model-bad", "status": 1, "owner_scope": "tenant", "owner_id": 1,
		}, admin.Id, CreateModelMeta)
		requireTenantAPIFailure(t, rec, http.StatusOK, "Invalid resource scope")

		_, rec = callTenantHandler(t, http.MethodPut, "/api/models/", map[string]any{
			"id": orgModel.Id, "model_name": "scope-model-org", "description": "hack", "status": 1,
		}, teamOwner.Id, UpdateModelMeta)
		requireTenantAPIFailure(t, rec, http.StatusForbidden, "Permission denied")
		_, rec = callTenantHandler(t, http.MethodPut, "/api/models/", map[string]any{
			"id": publicModel.Id, "model_name": "scope-model-public", "description": "hack", "status": 1,
		}, orgAdmin.Id, UpdateModelMeta)
		requireTenantAPIFailure(t, rec, http.StatusForbidden, "Permission denied")
		_, rec = callTenantHandler(t, http.MethodPut, "/api/models/", map[string]any{
			"id": teamModel.Id, "model_name": "scope-model-team", "description": "admin hack", "status": 1,
		}, admin.Id, UpdateModelMeta)
		requireTenantAPIFailure(t, rec, http.StatusForbidden, "Permission denied")
		_, rec = callTenantHandler(t, http.MethodPost, "/api/models/batch", map[string]any{"model_ids": []int{teamModel.Id}}, admin.Id, BatchDeleteModelMeta)
		requireTenantAPIFailure(t, rec, http.StatusForbidden, "Permission denied")

		_, rec = callTenantHandler(t, http.MethodPut, "/api/models/", map[string]any{
			"id": moveModel.Id, "model_name": "scope-model-team-move", "description": "moved", "status": 1,
			"owner_scope": model.ResourceScopeProject, "owner_id": project.Id,
		}, teamOwner.Id, UpdateModelMeta)
		var moved model.Model
		requireTenantAPISuccess(t, rec, &moved)
		assert.Equal(t, model.ResourceScopeProject, loadModel(moveModel.Id).OwnerScope)
		assert.Equal(t, project.Id, loadModel(moveModel.Id).OwnerId)

		_, rec = callTenantHandler(t, http.MethodPut, "/api/models/", map[string]any{
			"id": moveModel.Id, "model_name": "scope-model-team-move", "description": "project updated", "status": 1,
		}, projectOwner.Id, UpdateModelMeta)
		var updatedModel model.Model
		requireTenantAPISuccess(t, rec, &updatedModel)
		assert.Equal(t, model.ResourceScopeProject, updatedModel.OwnerScope)
		assert.Equal(t, project.Id, updatedModel.OwnerId)
		_, rec = callTenantHandler(t, http.MethodPut, "/api/models/", map[string]any{
			"id": moveModel.Id, "model_name": "scope-model-team-move", "description": "hack", "status": 1,
			"owner_scope": model.ResourceScopeOrganization, "owner_id": org.Id,
		}, projectOwner.Id, UpdateModelMeta)
		requireTenantAPIFailure(t, rec, http.StatusForbidden, "Permission denied")

		_, rec = callTenantHandler(t, http.MethodGet, "/api/models/"+strconv.Itoa(orgModel.Id), nil, teamUser.Id, GetModelMeta, gin.Param{Key: "id", Value: strconv.Itoa(orgModel.Id)})
		requireTenantAPIFailure(t, rec, http.StatusForbidden, "Permission denied")
		_, rec = callTenantHandler(t, http.MethodGet, "/api/models/"+strconv.Itoa(publicModel.Id), nil, outsider.Id, GetModelMeta, gin.Param{Key: "id", Value: strconv.Itoa(publicModel.Id)})
		var viewed model.Model
		requireTenantAPISuccess(t, rec, &viewed)
		assert.Equal(t, "scope-model-public", viewed.ModelName)

		listModelIDs := func(userID int) []int {
			t.Helper()
			_, rec := callTenantHandler(t, http.MethodGet, "/api/models/?page_size=100", nil, userID, GetAllModelsMeta)
			var page tenantPage[model.Model]
			requireTenantAPISuccess(t, rec, &page)
			ids := make([]int, 0, len(page.Items))
			for _, item := range page.Items {
				ids = append(ids, item.Id)
			}
			return ids
		}
		allModels := []int{publicModel.Id, orgModel.Id, teamModel.Id, moveModel.Id, projectModel.Id, adminOrgModel.Id}
		// 组织白名单为 gpt-4o/gpt-4o-mini，未包含 scope-model-public，租户视角只显示自有记录。
		assert.ElementsMatch(t, allModels, listModelIDs(admin.Id))
		assert.ElementsMatch(t, []int{orgModel.Id, teamModel.Id, moveModel.Id, projectModel.Id, adminOrgModel.Id}, listModelIDs(orgAdmin.Id))
		assert.ElementsMatch(t, []int{teamModel.Id, moveModel.Id, projectModel.Id}, listModelIDs(teamOwner.Id))
		assert.ElementsMatch(t, []int{moveModel.Id, projectModel.Id}, listModelIDs(projectOwner.Id))
		// 无管理范围时不限制，仍显示全部公共模型。
		assert.ElementsMatch(t, []int{publicModel.Id}, listModelIDs(outsider.Id))
	})

	t.Run("subscription plans scoped and authorized", func(t *testing.T) {
		createPlan := func(userID int, body map[string]any) model.SubscriptionPlan {
			t.Helper()
			_, rec := callTenantHandler(t, http.MethodPost, "/api/subscription/admin/plans", map[string]any{"plan": body}, userID, AdminCreateSubscriptionPlan)
			var created model.SubscriptionPlan
			requireTenantAPISuccess(t, rec, &created)
			return created
		}
		publicPlan := createPlan(admin.Id, map[string]any{"title": "Scope Public Plan", "price_amount": 10, "total_amount": 1000, "enabled": true})
		assert.Equal(t, model.ResourceScopePublic, publicPlan.OwnerScope)
		orgPlan := createPlan(orgAdmin.Id, map[string]any{
			"title": "Scope Org Plan", "price_amount": 10, "total_amount": 1000, "enabled": true,
			"owner_scope": model.ResourceScopeOrganization, "owner_id": org.Id,
		})
		assert.Equal(t, model.ResourceScopeOrganization, orgPlan.OwnerScope)
		assert.Equal(t, org.Id, orgPlan.OwnerId)
		teamPlan := createPlan(teamOwner.Id, map[string]any{
			"title": "Scope Team Plan", "price_amount": 10, "total_amount": 1000, "enabled": true,
			"owner_scope": model.ResourceScopeTeam, "owner_id": team.Id,
		})
		assert.Equal(t, model.ResourceScopeTeam, teamPlan.OwnerScope)
		assert.Equal(t, team.Id, teamPlan.OwnerId)
		projectPlan := createPlan(projectOwner.Id, map[string]any{
			"title": "Scope Project Plan", "price_amount": 10, "total_amount": 1000, "enabled": true,
			"owner_scope": model.ResourceScopeProject, "owner_id": project.Id,
		})
		assert.Equal(t, model.ResourceScopeProject, projectPlan.OwnerScope)
		assert.Equal(t, project.Id, projectPlan.OwnerId)

		_, rec := callTenantHandler(t, http.MethodPost, "/api/subscription/admin/plans", map[string]any{
			"plan": map[string]any{
				"title": "Admin Denied", "price_amount": 10, "enabled": true,
				"owner_scope": model.ResourceScopeTeam, "owner_id": team.Id,
			},
		}, admin.Id, AdminCreateSubscriptionPlan)
		requireTenantAPIFailure(t, rec, http.StatusForbidden, "Permission denied")
		_, rec = callTenantHandler(t, http.MethodPost, "/api/subscription/admin/plans", map[string]any{
			"plan": map[string]any{"title": "Denied", "price_amount": 10, "enabled": true},
		}, teamOwner.Id, AdminCreateSubscriptionPlan)
		requireTenantAPIFailure(t, rec, http.StatusForbidden, "Permission denied")
		_, rec = callTenantHandler(t, http.MethodPost, "/api/subscription/admin/plans", map[string]any{
			"plan": map[string]any{
				"title": "Denied", "price_amount": 10, "enabled": true,
				"owner_scope": model.ResourceScopeOrganization, "owner_id": org.Id,
			},
		}, outsider.Id, AdminCreateSubscriptionPlan)
		requireTenantAPIFailure(t, rec, http.StatusForbidden, "Permission denied")

		teamPlanParam := gin.Param{Key: "id", Value: strconv.Itoa(teamPlan.Id)}
		_, rec = callTenantHandler(t, http.MethodPut, "/api/subscription/admin/plans/"+strconv.Itoa(teamPlan.Id)+"/status", map[string]any{"enabled": false}, outsider.Id, AdminUpdateSubscriptionPlanStatus, teamPlanParam)
		requireTenantAPIFailure(t, rec, http.StatusForbidden, "Permission denied")
		_, rec = callTenantHandler(t, http.MethodPut, "/api/subscription/admin/plans/"+strconv.Itoa(orgPlan.Id), map[string]any{
			"plan": map[string]any{"title": "Hack"},
		}, projectOwner.Id, AdminUpdateSubscriptionPlan, gin.Param{Key: "id", Value: strconv.Itoa(orgPlan.Id)})
		requireTenantAPIFailure(t, rec, http.StatusForbidden, "Permission denied")

		_, rec = callTenantHandler(t, http.MethodPut, "/api/subscription/admin/plans/"+strconv.Itoa(teamPlan.Id)+"/status", map[string]any{"enabled": false}, teamOwner.Id, AdminUpdateSubscriptionPlanStatus, teamPlanParam)
		requireTenantAPISuccess(t, rec, nil)
		var storedPlan model.SubscriptionPlan
		require.NoError(t, db.First(&storedPlan, teamPlan.Id).Error)
		assert.False(t, storedPlan.Enabled)
		_, rec = callTenantHandler(t, http.MethodPut, "/api/subscription/admin/plans/"+strconv.Itoa(teamPlan.Id)+"/status", map[string]any{"enabled": true}, teamOwner.Id, AdminUpdateSubscriptionPlanStatus, teamPlanParam)
		requireTenantAPISuccess(t, rec, nil)

		_, rec = callTenantHandler(t, http.MethodPut, "/api/subscription/admin/plans/"+strconv.Itoa(teamPlan.Id), map[string]any{
			"plan": map[string]any{
				"title": "Scope Team Plan Updated", "price_amount": 5, "total_amount": 500, "enabled": true,
				"owner_scope": model.ResourceScopeTeam, "owner_id": team.Id,
			},
		}, orgAdmin.Id, AdminUpdateSubscriptionPlan, teamPlanParam)
		requireTenantAPISuccess(t, rec, nil)
		storedPlan = model.SubscriptionPlan{}
		require.NoError(t, db.First(&storedPlan, teamPlan.Id).Error)
		assert.Equal(t, "Scope Team Plan Updated", storedPlan.Title)
		assert.Equal(t, model.ResourceScopeTeam, storedPlan.OwnerScope)
		assert.Equal(t, team.Id, storedPlan.OwnerId)

		listPlanIDs := func(userID int, handler gin.HandlerFunc) []int {
			t.Helper()
			_, rec := callTenantHandler(t, http.MethodGet, "/api/subscription/admin/plans", nil, userID, handler)
			var dtos []SubscriptionPlanDTO
			requireTenantAPISuccess(t, rec, &dtos)
			ids := make([]int, 0, len(dtos))
			for _, dto := range dtos {
				ids = append(ids, dto.Plan.Id)
			}
			return ids
		}
		allPlans := []int{publicPlan.Id, orgPlan.Id, teamPlan.Id, projectPlan.Id}
		assert.ElementsMatch(t, allPlans, listPlanIDs(admin.Id, AdminListSubscriptionPlans))
		assert.ElementsMatch(t, allPlans, listPlanIDs(orgAdmin.Id, AdminListSubscriptionPlans))
		assert.ElementsMatch(t, []int{publicPlan.Id, teamPlan.Id, projectPlan.Id}, listPlanIDs(teamOwner.Id, AdminListSubscriptionPlans))
		assert.ElementsMatch(t, []int{publicPlan.Id, projectPlan.Id}, listPlanIDs(projectOwner.Id, AdminListSubscriptionPlans))
		assert.ElementsMatch(t, []int{publicPlan.Id}, listPlanIDs(outsider.Id, AdminListSubscriptionPlans))

		assert.ElementsMatch(t, allPlans, listPlanIDs(admin.Id, GetSubscriptionPlans))
		assert.ElementsMatch(t, []int{publicPlan.Id, orgPlan.Id}, listPlanIDs(orgMember.Id, GetSubscriptionPlans))
		assert.ElementsMatch(t, []int{publicPlan.Id, teamPlan.Id}, listPlanIDs(teamUser.Id, GetSubscriptionPlans))
		assert.ElementsMatch(t, []int{publicPlan.Id, teamPlan.Id, projectPlan.Id}, listPlanIDs(projectMember.Id, GetSubscriptionPlans))
		assert.ElementsMatch(t, []int{publicPlan.Id}, listPlanIDs(outsider.Id, GetSubscriptionPlans))
	})

	t.Run("redemption codes scoped, redeemable and deletable within scope", func(t *testing.T) {
		createRedemption := func(userID int, name, scope string, ownerID int) (model.Redemption, string) {
			t.Helper()
			body := map[string]any{"name": name, "count": 1, "quota": 100}
			if scope != "" {
				body["owner_scope"] = scope
				body["owner_id"] = ownerID
			}
			_, rec := callTenantHandler(t, http.MethodPost, "/api/redemption/", body, userID, AddRedemption)
			var keys []string
			requireTenantAPISuccess(t, rec, &keys)
			require.Len(t, keys, 1)
			var stored model.Redemption
			require.NoError(t, db.Where("key = ?", keys[0]).First(&stored).Error)
			return stored, keys[0]
		}
		publicRedemption, _ := createRedemption(admin.Id, "Public Code", "", 0)
		assert.Equal(t, model.ResourceScopePublic, publicRedemption.OwnerScope)
		assert.Zero(t, publicRedemption.OwnerId)
		orgRedemption, _ := createRedemption(orgAdmin.Id, "Org Code", model.ResourceScopeOrganization, org.Id)
		assert.Equal(t, model.ResourceScopeOrganization, orgRedemption.OwnerScope)
		assert.Equal(t, org.Id, orgRedemption.OwnerId)
		teamRedemption, _ := createRedemption(teamOwner.Id, "Team Code", model.ResourceScopeTeam, team.Id)
		assert.Equal(t, model.ResourceScopeTeam, teamRedemption.OwnerScope)
		projectRedemption, projectKey := createRedemption(projectOwner.Id, "Project Code", model.ResourceScopeProject, project.Id)
		assert.Equal(t, model.ResourceScopeProject, projectRedemption.OwnerScope)
		assert.Equal(t, project.Id, projectRedemption.OwnerId)

		_, rec := callTenantHandler(t, http.MethodPost, "/api/redemption/", map[string]any{
			"name": "Admin Denied", "count": 1, "quota": 100,
			"owner_scope": model.ResourceScopeTeam, "owner_id": team.Id,
		}, admin.Id, AddRedemption)
		requireTenantAPIFailure(t, rec, http.StatusForbidden, "Permission denied")
		_, rec = callTenantHandler(t, http.MethodPost, "/api/redemption/", map[string]any{
			"name": "Denied", "count": 1, "quota": 100,
			"owner_scope": model.ResourceScopeTeam, "owner_id": team.Id,
		}, teamUser.Id, AddRedemption)
		requireTenantAPIFailure(t, rec, http.StatusForbidden, "Permission denied")
		_, rec = callTenantHandler(t, http.MethodPost, "/api/redemption/", map[string]any{"name": "Denied", "count": 1, "quota": 100}, outsider.Id, AddRedemption)
		requireTenantAPIFailure(t, rec, http.StatusForbidden, "Permission denied")
		_, rec = callTenantHandler(t, http.MethodPost, "/api/redemption/", map[string]any{
			"name": "Denied", "count": 1, "quota": 100,
			"owner_scope": model.ResourceScopeOrganization, "owner_id": org.Id,
		}, projectOwner.Id, AddRedemption)
		requireTenantAPIFailure(t, rec, http.StatusForbidden, "Permission denied")

		listRedemptionIDs := func(userID int) []int {
			t.Helper()
			_, rec := callTenantHandler(t, http.MethodGet, "/api/redemption/?page_size=100", nil, userID, GetAllRedemptions)
			var page tenantPage[model.Redemption]
			requireTenantAPISuccess(t, rec, &page)
			ids := make([]int, 0, len(page.Items))
			for _, item := range page.Items {
				ids = append(ids, item.Id)
			}
			return ids
		}
		allRedemptions := []int{publicRedemption.Id, orgRedemption.Id, teamRedemption.Id, projectRedemption.Id}
		assert.ElementsMatch(t, allRedemptions, listRedemptionIDs(admin.Id))
		assert.ElementsMatch(t, allRedemptions, listRedemptionIDs(orgAdmin.Id))
		assert.ElementsMatch(t, []int{publicRedemption.Id, teamRedemption.Id, projectRedemption.Id}, listRedemptionIDs(teamOwner.Id))
		assert.ElementsMatch(t, []int{publicRedemption.Id, projectRedemption.Id}, listRedemptionIDs(projectOwner.Id))
		assert.ElementsMatch(t, []int{publicRedemption.Id}, listRedemptionIDs(outsider.Id))

		_, rec = callTenantHandler(t, http.MethodPost, "/api/redemption/batch", map[string]any{"ids": []int{teamRedemption.Id}}, admin.Id, DeleteRedemptionBatch)
		requireTenantAPIFailure(t, rec, http.StatusForbidden, "Permission denied")

		projectRedemptionParam := gin.Param{Key: "id", Value: strconv.Itoa(projectRedemption.Id)}
		orgRedemptionParam := gin.Param{Key: "id", Value: strconv.Itoa(orgRedemption.Id)}
		_, rec = callTenantHandler(t, http.MethodGet, "/api/redemption/"+strconv.Itoa(projectRedemption.Id), nil, teamUser.Id, GetRedemption, projectRedemptionParam)
		requireTenantAPIFailure(t, rec, http.StatusForbidden, "Permission denied")
		_, rec = callTenantHandler(t, http.MethodGet, "/api/redemption/"+strconv.Itoa(orgRedemption.Id), nil, projectOwner.Id, GetRedemption, orgRedemptionParam)
		requireTenantAPIFailure(t, rec, http.StatusForbidden, "Permission denied")
		_, rec = callTenantHandler(t, http.MethodGet, "/api/redemption/"+strconv.Itoa(publicRedemption.Id), nil, outsider.Id, GetRedemption, gin.Param{Key: "id", Value: strconv.Itoa(publicRedemption.Id)})
		var viewedRedemption model.Redemption
		requireTenantAPISuccess(t, rec, &viewedRedemption)
		assert.Equal(t, publicRedemption.Id, viewedRedemption.Id)

		_, err := model.Redeem(projectKey, outsider.Id)
		require.ErrorIs(t, err, model.ErrRedeemOutOfScope)
		// 范围外的用户兑换时提示兑换码不可用于当前账户，而不是通用失败。
		_, rec = callTenantHandler(t, http.MethodPost, "/api/user/topup", map[string]any{"key": projectKey}, outsider.Id, TopUp)
		requireTenantAPIFailure(t, rec, http.StatusOK, "Redemption code is not available for your account")
		assert.Contains(t, rec.Body.String(), `"message_key":"Redemption code is not available for your account"`)
		quota, err := model.Redeem(projectKey, projectMember.Id)
		require.NoError(t, err)
		assert.Equal(t, 100, quota)
		// 已兑换的兑换码再次兑换时提示已兑换，无法再次兑换。
		_, rec = callTenantHandler(t, http.MethodPost, "/api/user/topup", map[string]any{"key": projectKey}, projectMember.Id, TopUp)
		requireTenantAPIFailure(t, rec, http.StatusOK, "This redemption code has already been used and cannot be redeemed again")
		assert.Contains(t, rec.Body.String(), `"message_key":"This redemption code has already been used and cannot be redeemed again"`)
		var projectMemberUser model.User
		require.NoError(t, db.First(&projectMemberUser, projectMember.Id).Error)
		assert.Equal(t, 1100, projectMemberUser.Quota)
		assert.True(t, model.UserInResourceScope(orgMember.Id, model.ResourceScopeOrganization, org.Id))
		assert.False(t, model.UserInResourceScope(teamUser.Id, model.ResourceScopeOrganization, org.Id))
		assert.True(t, model.UserInResourceScope(teamOwner.Id, model.ResourceScopeTeam, team.Id))
		assert.True(t, model.UserInResourceScope(projectOwner.Id, model.ResourceScopeProject, project.Id))
		assert.False(t, model.UserInResourceScope(outsider.Id, model.ResourceScopeProject, project.Id))

		// 团队拥有者可管理团队下项目的兑换码，但不能管理组织范围内兑换码。
		_, rec = callTenantHandler(t, http.MethodPut, "/api/redemption/", map[string]any{
			"id": orgRedemption.Id, "name": "Hack", "quota": 100,
		}, teamOwner.Id, UpdateRedemption)
		requireTenantAPIFailure(t, rec, http.StatusForbidden, "Permission denied")
		_, rec = callTenantHandler(t, http.MethodPut, "/api/redemption/", map[string]any{
			"id": projectRedemption.Id, "name": "Project Code Updated", "quota": 150,
		}, projectOwner.Id, UpdateRedemption)
		var updatedRedemption model.Redemption
		requireTenantAPISuccess(t, rec, &updatedRedemption)
		assert.Equal(t, 150, updatedRedemption.Quota)
		assert.Equal(t, model.ResourceScopeProject, updatedRedemption.OwnerScope)
		assert.Equal(t, project.Id, updatedRedemption.OwnerId)

		_, rec = callTenantHandler(t, http.MethodDelete, "/api/redemption/"+strconv.Itoa(projectRedemption.Id), nil, teamUser.Id, DeleteRedemption, projectRedemptionParam)
		requireTenantAPIFailure(t, rec, http.StatusForbidden, "Permission denied")
		_, rec = callTenantHandler(t, http.MethodDelete, "/api/redemption/"+strconv.Itoa(orgRedemption.Id), nil, projectOwner.Id, DeleteRedemption, orgRedemptionParam)
		requireTenantAPIFailure(t, rec, http.StatusForbidden, "Permission denied")
		_, rec = callTenantHandler(t, http.MethodDelete, "/api/redemption/"+strconv.Itoa(projectRedemption.Id), nil, projectOwner.Id, DeleteRedemption, projectRedemptionParam)
		requireTenantAPISuccess(t, rec, nil)
		_, rec = callTenantHandler(t, http.MethodDelete, "/api/redemption/"+strconv.Itoa(orgRedemption.Id), nil, orgAdmin.Id, DeleteRedemption, orgRedemptionParam)
		requireTenantAPISuccess(t, rec, nil)
		var remainingRedemptions int64
		require.NoError(t, db.Model(&model.Redemption{}).Where("id IN ?", []int{projectRedemption.Id, orgRedemption.Id}).Count(&remainingRedemptions).Error)
		assert.Zero(t, remainingRedemptions)
	})

	t.Run("channels scoped and manageable within role scope", func(t *testing.T) {
		createChannel := func(userID int, name, scope string, ownerID int) int {
			t.Helper()
			payload := map[string]any{
				"type":   constant.ChannelTypeOpenAI,
				"name":   name,
				"key":    "sk-" + name,
				"models": "gpt-4o",
				"group":  "default",
			}
			if scope != "" {
				payload["owner_scope"] = scope
				payload["owner_id"] = ownerID
			}
			_, rec := callTenantHandler(t, http.MethodPost, "/api/channel/", map[string]any{
				"mode":    "single",
				"channel": payload,
			}, userID, AddChannel)
			var created struct {
				ID int `json:"id"`
			}
			requireTenantAPISuccess(t, rec, &created)
			require.Positive(t, created.ID)
			return created.ID
		}
		publicChannelID := createChannel(admin.Id, "scope-channel-public", "", 0)
		orgChannelID := createChannel(orgAdmin.Id, "scope-channel-org", model.ResourceScopeOrganization, org.Id)
		teamChannelID := createChannel(teamOwner.Id, "scope-channel-team", model.ResourceScopeTeam, team.Id)
		projectChannelID := createChannel(projectOwner.Id, "scope-channel-project", model.ResourceScopeProject, project.Id)
		for _, tc := range []struct {
			name    string
			scope   string
			ownerID int
		}{
			{name: "team", scope: model.ResourceScopeTeam, ownerID: team.Id},
			{name: "project", scope: model.ResourceScopeProject, ownerID: project.Id},
		} {
			_, rec := callTenantHandler(t, http.MethodPost, "/api/channel/", map[string]any{"mode": "single", "channel": map[string]any{
				"type": constant.ChannelTypeOpenAI, "name": "scope-channel-admin-" + tc.name, "key": "sk-admin-" + tc.name,
				"models": "gpt-4o", "group": "default", "owner_scope": tc.scope, "owner_id": tc.ownerID,
			}}, admin.Id, AddChannel)
			requireTenantAPIFailure(t, rec, http.StatusForbidden, "Permission denied")
		}

		for _, tc := range []struct {
			name    string
			id      int
			scope   string
			ownerID int
		}{
			{name: "public", id: publicChannelID, scope: model.ResourceScopePublic},
			{name: "organization", id: orgChannelID, scope: model.ResourceScopeOrganization, ownerID: org.Id},
			{name: "team", id: teamChannelID, scope: model.ResourceScopeTeam, ownerID: team.Id},
			{name: "project", id: projectChannelID, scope: model.ResourceScopeProject, ownerID: project.Id},
		} {
			var stored model.Channel
			require.NoError(t, db.First(&stored, tc.id).Error)
			assert.Equal(t, tc.scope, stored.OwnerScope, tc.name)
			assert.Equal(t, tc.ownerID, stored.OwnerId, tc.name)
		}

		_, rec := callTenantHandler(t, http.MethodPost, "/api/channel/", map[string]any{"mode": "single", "channel": map[string]any{
			"type": constant.ChannelTypeOpenAI, "name": "scope-channel-denied", "key": "sk-denied", "models": "gpt-4o", "group": "default",
		}}, teamOwner.Id, AddChannel)
		requireTenantAPIFailure(t, rec, http.StatusForbidden, "Permission denied")
		_, rec = callTenantHandler(t, http.MethodPost, "/api/channel/", map[string]any{"mode": "single", "channel": map[string]any{
			"type": constant.ChannelTypeOpenAI, "name": "scope-channel-denied", "key": "sk-denied", "models": "gpt-4o", "group": "default",
			"owner_scope": model.ResourceScopeTeam, "owner_id": team.Id,
		}}, teamUser.Id, AddChannel)
		requireTenantAPIFailure(t, rec, http.StatusForbidden, "Permission denied")
		_, rec = callTenantHandler(t, http.MethodPost, "/api/channel/", map[string]any{"mode": "single", "channel": map[string]any{
			"type": constant.ChannelTypeOpenAI, "name": "scope-channel-denied", "key": "sk-denied", "models": "gpt-4o", "group": "default",
			"owner_scope": model.ResourceScopeOrganization, "owner_id": org.Id,
		}}, outsider.Id, AddChannel)
		requireTenantAPIFailure(t, rec, http.StatusForbidden, "Permission denied")

		listChannelIDs := func(userID int) []int {
			t.Helper()
			_, rec := callTenantHandler(t, http.MethodGet, "/api/channel/?page_size=100", nil, userID, GetAllChannels)
			var page tenantPage[model.Channel]
			requireTenantAPISuccess(t, rec, &page)
			ids := make([]int, 0, len(page.Items))
			for _, item := range page.Items {
				ids = append(ids, item.Id)
			}
			return ids
		}
		allChannels := []int{publicChannelID, orgChannelID, teamChannelID, projectChannelID}
		assert.ElementsMatch(t, allChannels, listChannelIDs(admin.Id))
		assert.ElementsMatch(t, allChannels, listChannelIDs(orgAdmin.Id))
		assert.ElementsMatch(t, []int{publicChannelID, teamChannelID, projectChannelID}, listChannelIDs(teamOwner.Id))
		assert.ElementsMatch(t, []int{publicChannelID, projectChannelID}, listChannelIDs(projectOwner.Id))
		assert.ElementsMatch(t, []int{publicChannelID}, listChannelIDs(outsider.Id))

		// 类型统计应覆盖可管理范围内的全部渠道，不受排序和分页条件影响。
		require.NoError(t, db.Create(&[]model.Channel{
			{
				Type: constant.ChannelTypeAnthropic, Key: "sk-type-count-1", Status: common.ChannelStatusEnabled,
				Name: "scope-type-count-anthropic", Group: "default", Models: "gpt-4o",
				ResourceScope: model.ResourceScope{OwnerScope: model.ResourceScopeOrganization, OwnerId: org.Id},
			},
			{
				Type: constant.ChannelTypeGemini, Key: "sk-type-count-2", Status: common.ChannelStatusEnabled,
				Name: "scope-type-count-gemini", Group: "default", Models: "gpt-4o",
				ResourceScope: model.ResourceScope{OwnerScope: model.ResourceScopeTeam, OwnerId: team.Id},
			},
		}).Error)
		_, rec = callTenantHandler(t, http.MethodGet, "/api/channel/?p=1&page_size=1&sort_by=priority&sort_order=desc", nil, orgAdmin.Id, GetAllChannels)
		var countPage struct {
			Items      []model.Channel `json:"items"`
			Total      int             `json:"total"`
			TypeCounts map[int64]int64 `json:"type_counts"`
		}
		requireTenantAPISuccess(t, rec, &countPage)
		assert.Len(t, countPage.Items, 1)
		assert.Equal(t, 6, countPage.Total)
		assert.EqualValues(t, 4, countPage.TypeCounts[int64(constant.ChannelTypeOpenAI)])
		assert.EqualValues(t, 1, countPage.TypeCounts[int64(constant.ChannelTypeAnthropic)])
		assert.EqualValues(t, 1, countPage.TypeCounts[int64(constant.ChannelTypeGemini)])

		_, rec = callTenantHandler(t, http.MethodPut, "/api/channel/", map[string]any{
			"id": teamChannelID, "name": "scope-channel-hack",
		}, projectOwner.Id, UpdateChannel)
		requireTenantAPIFailure(t, rec, http.StatusForbidden, "Permission denied")
		_, rec = callTenantHandler(t, http.MethodPost, "/api/channel/batch", map[string]any{"ids": []int{publicChannelID}}, teamOwner.Id, DeleteChannelBatch)
		requireTenantAPIFailure(t, rec, http.StatusForbidden, "Permission denied")
		_, rec = callTenantHandler(t, http.MethodPost, "/api/channel/batch", map[string]any{"ids": []int{teamChannelID}}, projectOwner.Id, DeleteChannelBatch)
		requireTenantAPIFailure(t, rec, http.StatusForbidden, "Permission denied")
		_, rec = callTenantHandler(t, http.MethodPost, "/api/channel/batch", map[string]any{"ids": []int{teamChannelID}}, admin.Id, DeleteChannelBatch)
		requireTenantAPIFailure(t, rec, http.StatusForbidden, "Permission denied")
		_, rec = callTenantHandler(t, http.MethodPost, "/api/channel/batch", map[string]any{"ids": []int{teamChannelID}}, teamOwner.Id, DeleteChannelBatch)
		var deletedCount int64
		requireTenantAPISuccess(t, rec, &deletedCount)
		assert.EqualValues(t, 1, deletedCount)
		var remainingChannels int64
		require.NoError(t, db.Model(&model.Channel{}).Where("id = ?", teamChannelID).Count(&remainingChannels).Error)
		assert.Zero(t, remainingChannels)
	})

	t.Run("model pricing scoped and manageable within role scope", func(t *testing.T) {
		const pricingModel = "scope-pricing-model"
		userRoles := map[int]int{
			root.Id:         common.RoleRootUser,
			admin.Id:        common.RoleAdminUser,
			orgAdmin.Id:     common.RoleCommonUser,
			teamOwner.Id:    common.RoleCommonUser,
			projectOwner.Id: common.RoleCommonUser,
			outsider.Id:     common.RoleCommonUser,
		}
		callPricing := func(method, target string, body any, userID int, handler gin.HandlerFunc, params ...gin.Param) *httptest.ResponseRecorder {
			t.Helper()
			ctx, recorder := newAuthenticatedContext(t, method, target, body, userID)
			ctx.Set("role", userRoles[userID])
			if len(params) > 0 {
				ctx.Params = params
			}
			handler(ctx)
			return recorder
		}
		pricingTarget := func(scope string, ownerID int) string {
			return fmt.Sprintf("/api/models/pricing?owner_scope=%s&owner_id=%d&model=%s", scope, ownerID, pricingModel)
		}
		loadPricing := func(userID int, scope string, ownerID int) model.ModelPricingSnapshot {
			t.Helper()
			recorder := callPricing(http.MethodGet, pricingTarget(scope, ownerID), nil, userID, GetScopedModelPricingConfig)
			var snapshot model.ModelPricingSnapshot
			requireTenantAPISuccess(t, recorder, &snapshot)
			return snapshot
		}
		savePricing := func(userID int, scope string, ownerID int, change map[string]any) *httptest.ResponseRecorder {
			t.Helper()
			return callPricing(http.MethodPatch, "/api/models/pricing", map[string]any{
				"owner_scope": scope,
				"owner_id":    ownerID,
				"changes":     []map[string]any{change},
			}, userID, UpdateScopedModelPricingConfig)
		}

		publicSnapshot := loadPricing(root.Id, model.ResourceScopePublic, 0)
		require.Len(t, publicSnapshot.Entries, 1)
		for _, tc := range []struct {
			name   string
			userID int
		}{
			{name: "ordinary admin", userID: admin.Id},
			{name: "organization admin", userID: orgAdmin.Id},
		} {
			recorder := callPricing(http.MethodPatch, "/api/models/pricing", map[string]any{
				"owner_scope": model.ResourceScopePublic,
				"changes": []map[string]any{{
					"model_name":       pricingModel,
					"expected_version": publicSnapshot.EmptyVersion,
					"pricing":          map[string]any{"ModelRatio": 9.0},
				}},
			}, tc.userID, UpdateScopedModelPricingConfig)
			requireTenantAPIFailure(t, recorder, http.StatusForbidden, "Model pricing is managed by a super administrator.")
		}

		orgBefore := loadPricing(orgAdmin.Id, model.ResourceScopeOrganization, org.Id)
		require.Len(t, orgBefore.Entries, 1)
		assert.Equal(t, orgBefore.EmptyVersion, orgBefore.Entries[0].Version)
		assert.Empty(t, orgBefore.Entries[0].Configured)

		recorder := savePricing(orgAdmin.Id, model.ResourceScopeOrganization, org.Id, map[string]any{
			"model_name":       pricingModel,
			"expected_version": orgBefore.EmptyVersion,
			"pricing":          map[string]any{"ModelRatio": 2.0, "CompletionRatio": 4.0},
		})
		requireTenantAPISuccess(t, recorder, nil)

		orgSaved := loadPricing(orgAdmin.Id, model.ResourceScopeOrganization, org.Id)
		require.Len(t, orgSaved.Entries, 1)
		assert.NotEqual(t, orgSaved.EmptyVersion, orgSaved.Entries[0].Version)
		assert.Equal(t, 2.0, orgSaved.Entries[0].Configured["ModelRatio"])
		assert.Equal(t, 4.0, orgSaved.Entries[0].Configured["CompletionRatio"])

		recorder = savePricing(orgAdmin.Id, model.ResourceScopeOrganization, org.Id, map[string]any{
			"model_name":       pricingModel,
			"expected_version": orgBefore.EmptyVersion,
			"pricing":          map[string]any{"ModelRatio": 5.0},
		})
		requireTenantAPIFailure(t, recorder, http.StatusConflict, fmt.Sprintf("%v: %s", model.ErrModelPricingConflict, pricingModel))

		teamBefore := loadPricing(teamOwner.Id, model.ResourceScopeTeam, team.Id)
		require.Len(t, teamBefore.Entries, 1)
		assert.Equal(t, teamBefore.EmptyVersion, teamBefore.Entries[0].Version)
		requireTenantAPISuccess(t, savePricing(teamOwner.Id, model.ResourceScopeTeam, team.Id, map[string]any{
			"model_name":       pricingModel,
			"expected_version": teamBefore.EmptyVersion,
			"pricing":          map[string]any{"ModelRatio": 3.0},
		}), nil)

		projectBefore := loadPricing(projectOwner.Id, model.ResourceScopeProject, project.Id)
		require.Len(t, projectBefore.Entries, 1)
		assert.Equal(t, projectBefore.EmptyVersion, projectBefore.Entries[0].Version)
		requireTenantAPISuccess(t, savePricing(projectOwner.Id, model.ResourceScopeProject, project.Id, map[string]any{
			"model_name":       pricingModel,
			"expected_version": projectBefore.EmptyVersion,
			"pricing":          map[string]any{"ModelRatio": 4.0},
		}), nil)

		// 上级管理者可查看下级归属定价，下级管理者不能越级操作。
		teamByOrgAdmin := loadPricing(orgAdmin.Id, model.ResourceScopeTeam, team.Id)
		require.Len(t, teamByOrgAdmin.Entries, 1)
		assert.Equal(t, 3.0, teamByOrgAdmin.Entries[0].Configured["ModelRatio"])
		projectByTeamOwner := loadPricing(teamOwner.Id, model.ResourceScopeProject, project.Id)
		require.Len(t, projectByTeamOwner.Entries, 1)
		assert.Equal(t, 4.0, projectByTeamOwner.Entries[0].Configured["ModelRatio"])

		for _, tc := range []struct {
			name    string
			userID  int
			scope   string
			ownerID int
		}{
			{name: "team owner reads organization", userID: teamOwner.Id, scope: model.ResourceScopeOrganization, ownerID: org.Id},
			{name: "project owner reads organization", userID: projectOwner.Id, scope: model.ResourceScopeOrganization, ownerID: org.Id},
			{name: "project owner reads team", userID: projectOwner.Id, scope: model.ResourceScopeTeam, ownerID: team.Id},
			{name: "outsider reads organization", userID: outsider.Id, scope: model.ResourceScopeOrganization, ownerID: org.Id},
			{name: "outsider reads team", userID: outsider.Id, scope: model.ResourceScopeTeam, ownerID: team.Id},
			{name: "outsider reads project", userID: outsider.Id, scope: model.ResourceScopeProject, ownerID: project.Id},
		} {
			rec := callPricing(http.MethodGet, pricingTarget(tc.scope, tc.ownerID), nil, tc.userID, GetScopedModelPricingConfig)
			requireTenantAPIFailure(t, rec, http.StatusForbidden, "Permission denied")
		}

		// 全局管理员可查看组织归属定价，但团队与项目归属属于组织内部资源不开放管理。
		require.Len(t, loadPricing(admin.Id, model.ResourceScopeOrganization, org.Id).Entries, 1)
		for _, tc := range []struct {
			scope   string
			ownerID int
		}{
			{scope: model.ResourceScopeTeam, ownerID: team.Id},
			{scope: model.ResourceScopeProject, ownerID: project.Id},
		} {
			rec := callPricing(http.MethodGet, pricingTarget(tc.scope, tc.ownerID), nil, admin.Id, GetScopedModelPricingConfig)
			requireTenantAPIFailure(t, rec, http.StatusForbidden, "Permission denied")
			rec = callPricing(http.MethodPatch, "/api/models/pricing", map[string]any{
				"owner_scope": tc.scope,
				"owner_id":    tc.ownerID,
				"changes": []map[string]any{{
					"model_name":       pricingModel,
					"expected_version": "any",
					"reset":            true,
				}},
			}, admin.Id, UpdateScopedModelPricingConfig)
			requireTenantAPIFailure(t, rec, http.StatusForbidden, "Permission denied")
		}

		recorder = callPricing(http.MethodPost, "/api/models/pricing/preview", map[string]any{
			"owner_scope": model.ResourceScopeOrganization,
			"owner_id":    org.Id,
			"model_name":  pricingModel,
			"pricing":     map[string]any{"ModelRatio": 6.0},
		}, orgAdmin.Id, PreviewScopedModelPricing)
		var preview model.ModelPricingDescription
		requireTenantAPISuccess(t, recorder, &preview)
		assert.Equal(t, 6.0, preview.Effective["ModelRatio"])

		requireTenantAPISuccess(t, savePricing(orgAdmin.Id, model.ResourceScopeOrganization, org.Id, map[string]any{
			"model_name":       pricingModel,
			"expected_version": orgSaved.Entries[0].Version,
			"reset":            true,
		}), nil)
		orgReset := loadPricing(orgAdmin.Id, model.ResourceScopeOrganization, org.Id)
		require.Len(t, orgReset.Entries, 1)
		assert.Equal(t, orgReset.EmptyVersion, orgReset.Entries[0].Version)
		assert.Empty(t, orgReset.Entries[0].Configured)

		// 全局管理员可维护组织归属定价。
		requireTenantAPISuccess(t, savePricing(admin.Id, model.ResourceScopeOrganization, org.Id, map[string]any{
			"model_name":       pricingModel,
			"expected_version": orgReset.Entries[0].Version,
			"pricing":          map[string]any{"ModelRatio": 2.5},
		}), nil)

		recorder = callPricing(http.MethodGet, "/api/models/pricing?owner_scope=organization&model="+pricingModel, nil, orgAdmin.Id, GetScopedModelPricingConfig)
		requireTenantAPIFailure(t, recorder, http.StatusOK, "Resource scope owner is required")

		// 删除模型并清理定价：租户归属由对应管理者执行，公共归属仍限超级管理员。
		recorder = callPricing(http.MethodPost, "/api/models/", map[string]any{
			"model_name": "scope-pricing-delete", "status": 1,
			"owner_scope": model.ResourceScopeOrganization, "owner_id": org.Id,
		}, orgAdmin.Id, CreateModelMeta)
		var created model.Model
		requireTenantAPISuccess(t, recorder, &created)
		require.NotZero(t, created.Id)
		deleteBefore, err := model.GetTenantModelPricingSnapshot(model.ResourceScopeOrganization, org.Id, []string{"scope-pricing-delete"})
		require.NoError(t, err)
		require.Len(t, deleteBefore.Entries, 1)
		requireTenantAPISuccess(t, savePricing(orgAdmin.Id, model.ResourceScopeOrganization, org.Id, map[string]any{
			"model_name":       "scope-pricing-delete",
			"expected_version": deleteBefore.Entries[0].Version,
			"pricing":          map[string]any{"ModelRatio": 7.0},
		}), nil)
		deleteID := strconv.Itoa(created.Id)
		recorder = callPricing(http.MethodDelete, "/api/models/"+deleteID+"?remove_pricing=true", nil, orgAdmin.Id, DeleteModelMeta, gin.Param{Key: "id", Value: deleteID})
		requireTenantAPISuccess(t, recorder, nil)
		deleteAfter, err := model.GetTenantModelPricingSnapshot(model.ResourceScopeOrganization, org.Id, []string{"scope-pricing-delete"})
		require.NoError(t, err)
		require.Len(t, deleteAfter.Entries, 1)
		assert.Equal(t, deleteAfter.EmptyVersion, deleteAfter.Entries[0].Version)
		assert.Empty(t, deleteAfter.Entries[0].Configured)

		recorder = callPricing(http.MethodPost, "/api/models/", map[string]any{
			"model_name": "scope-pricing-public-delete", "status": 1,
		}, admin.Id, CreateModelMeta)
		var publicCreated model.Model
		requireTenantAPISuccess(t, recorder, &publicCreated)
		publicID := strconv.Itoa(publicCreated.Id)
		publicParam := gin.Param{Key: "id", Value: publicID}
		recorder = callPricing(http.MethodDelete, "/api/models/"+publicID+"?remove_pricing=true", nil, admin.Id, DeleteModelMeta, publicParam)
		requireTenantAPIFailure(t, recorder, http.StatusForbidden, "Model pricing is managed by a super administrator.")
		recorder = callPricing(http.MethodDelete, "/api/models/"+publicID, nil, admin.Id, DeleteModelMeta, publicParam)
		requireTenantAPISuccess(t, recorder, nil)
	})
}

func TestTenantModelListWhitelistAndOverride(t *testing.T) {
	db := setupTenantTestDB(t)

	admin := seedTenantUser(t, db, "wl-admin", common.RoleAdminUser)
	orgAdmin := seedTenantUser(t, db, "wl-org-admin", common.RoleCommonUser)
	openOrgAdmin := seedTenantUser(t, db, "wl-open-org-admin", common.RoleCommonUser)
	teamOwner := seedTenantUser(t, db, "wl-team-owner", common.RoleCommonUser)
	outsider := seedTenantUser(t, db, "wl-outsider", common.RoleCommonUser)

	org := model.Organization{
		Name:         "WhitelistOrg",
		TenantPolicy: model.TenantPolicy{Status: model.TenantStatusEnabled, Models: model.StringList{"gpt-4o", "gpt-4o-mini"}},
		CreatedBy:    admin.Id,
	}
	require.NoError(t, db.Create(&org).Error)
	require.NoError(t, db.Create(&model.OrganizationMember{OrganizationId: org.Id, UserId: orgAdmin.Id, Role: model.OrganizationRoleAdmin}).Error)

	openOrg := model.Organization{
		Name:         "OpenOrg",
		TenantPolicy: model.TenantPolicy{Status: model.TenantStatusEnabled},
		CreatedBy:    admin.Id,
	}
	require.NoError(t, db.Create(&openOrg).Error)
	require.NoError(t, db.Create(&model.OrganizationMember{OrganizationId: openOrg.Id, UserId: openOrgAdmin.Id, Role: model.OrganizationRoleAdmin}).Error)

	// 团队白名单与组织白名单取交集，只保留 gpt-4o-mini。
	team := model.Team{
		OrganizationId: org.Id,
		Name:           "WhitelistTeam",
		OwnerId:        teamOwner.Id,
		TenantPolicy:   model.TenantPolicy{Status: model.TenantStatusEnabled, Models: model.StringList{"gpt-4o-mini"}},
		CreatedBy:      admin.Id,
	}
	require.NoError(t, db.Create(&team).Error)

	vendorA := model.Vendor{Name: "WhitelistVendorA"}
	vendorB := model.Vendor{Name: "WhitelistVendorB"}
	vendorC := model.Vendor{Name: "WhitelistVendorC"}
	require.NoError(t, db.Create(&vendorA).Error)
	require.NoError(t, db.Create(&vendorB).Error)
	require.NoError(t, db.Create(&vendorC).Error)

	public4o := model.Model{ModelName: "gpt-4o", Description: "public 4o", VendorID: vendorA.Id, Status: 1, SyncOfficial: 1}
	publicMini := model.Model{ModelName: "gpt-4o-mini", Description: "public mini", VendorID: vendorB.Id, Status: 1, SyncOfficial: 1}
	publicClaude := model.Model{ModelName: "claude-3", Description: "public claude", VendorID: vendorC.Id, Status: 1, SyncOfficial: 1}
	publicPrefix := model.Model{ModelName: "gpt-4", NameRule: model.NameRulePrefix, Description: "prefix rule", VendorID: vendorB.Id, Status: 1, SyncOfficial: 1}
	for _, record := range []*model.Model{&public4o, &publicMini, &publicClaude, &publicPrefix} {
		require.NoError(t, db.Create(record).Error)
	}
	require.NoError(t, db.Create(&model.Channel{
		Type: constant.ChannelTypeOpenAI, Key: "wl-key", Status: common.ChannelStatusEnabled,
		Name: "wl-channel", Group: "default", Models: "gpt-4o-mini,claude-3,channel-only",
	}).Error)

	type modelListPage struct {
		Items        []model.Model   `json:"items"`
		Total        int             `json:"total"`
		VendorCounts map[int64]int64 `json:"vendor_counts"`
	}
	listPage := func(userID int, query string) modelListPage {
		t.Helper()
		_, rec := callTenantHandler(t, http.MethodGet, "/api/models/"+query, nil, userID, GetAllModelsMeta)
		var page modelListPage
		requireTenantAPISuccess(t, rec, &page)
		return page
	}
	modelIDs := func(items []model.Model) []int {
		ids := make([]int, 0, len(items))
		for _, item := range items {
			ids = append(ids, item.Id)
		}
		return ids
	}

	t.Run("organization whitelist filters public models and merges managed entities", func(t *testing.T) {
		page := listPage(orgAdmin.Id, "?page_size=100")
		assert.Equal(t, 3, page.Total)
		assert.ElementsMatch(t, []int{public4o.Id, publicMini.Id, publicPrefix.Id}, modelIDs(page.Items))
		assert.EqualValues(t, 1, page.VendorCounts[int64(vendorA.Id)])
		assert.EqualValues(t, 2, page.VendorCounts[int64(vendorB.Id)])
		assert.NotContains(t, page.VendorCounts, int64(vendorC.Id))
	})

	t.Run("parent and child whitelist intersect", func(t *testing.T) {
		page := listPage(teamOwner.Id, "?page_size=100")
		assert.Equal(t, 2, page.Total)
		assert.ElementsMatch(t, []int{publicMini.Id, publicPrefix.Id}, modelIDs(page.Items))
	})

	t.Run("empty whitelist allows every public model", func(t *testing.T) {
		page := listPage(openOrgAdmin.Id, "?page_size=100")
		assert.Equal(t, 4, page.Total)
		assert.ElementsMatch(t, []int{public4o.Id, publicMini.Id, publicClaude.Id, publicPrefix.Id}, modelIDs(page.Items))
	})

	t.Run("outsider and global admin remain unrestricted", func(t *testing.T) {
		for _, userID := range []int{admin.Id, outsider.Id} {
			page := listPage(userID, "?page_size=100")
			assert.Equal(t, 4, page.Total)
			assert.ElementsMatch(t, []int{public4o.Id, publicMini.Id, publicClaude.Id, publicPrefix.Id}, modelIDs(page.Items))
			assert.EqualValues(t, 1, page.VendorCounts[int64(vendorC.Id)])
		}
	})

	t.Run("synthetic channel models follow whitelist", func(t *testing.T) {
		restricted := listPage(orgAdmin.Id, "?include_channel_models=true&page_size=100")
		assert.ElementsMatch(t, []int{public4o.Id, publicMini.Id, publicPrefix.Id}, modelIDs(restricted.Items))
		assert.Equal(t, 3, restricted.Total)

		unrestricted := listPage(outsider.Id, "?include_channel_models=true&page_size=100")
		assert.Equal(t, 5, unrestricted.Total)
		var names []string
		for _, item := range unrestricted.Items {
			names = append(names, item.ModelName)
		}
		assert.ElementsMatch(t, []string{"gpt-4o", "gpt-4o-mini", "claude-3", "gpt-4", "channel-only"}, names)
	})

	t.Run("tenant override coexists with assigned public model and resolves at runtime", func(t *testing.T) {
		_, rec := callTenantHandler(t, http.MethodPost, "/api/models/", map[string]any{
			"model_name": "gpt-4o-mini", "description": "team override", "status": 1,
			"model_info":  map[string]any{"region": "team"},
			"owner_scope": model.ResourceScopeTeam, "owner_id": team.Id,
		}, teamOwner.Id, CreateModelMeta)
		var override model.Model
		requireTenantAPISuccess(t, rec, &override)
		assert.Equal(t, model.ResourceScopeTeam, override.OwnerScope)

		// 已分配的公共模型与租户自有覆盖记录并存展示。
		page := listPage(teamOwner.Id, "?page_size=100")
		assert.Equal(t, 3, page.Total)
		assert.ElementsMatch(t, []int{override.Id, publicMini.Id, publicPrefix.Id}, modelIDs(page.Items))
		byID := make(map[int]model.Model, len(page.Items))
		for _, item := range page.Items {
			byID[item.Id] = item
		}
		assert.Equal(t, "team override", byID[override.Id].Description)
		assert.Equal(t, model.JSONObject{"region": "team"}, byID[override.Id].ModelInfo)
		assert.Equal(t, "public mini", byID[publicMini.Id].Description)

		// 组织视角同时看到分配的公共模型与团队覆盖记录。
		orgPage := listPage(orgAdmin.Id, "?page_size=100")
		assert.Equal(t, 4, orgPage.Total)
		assert.ElementsMatch(t, []int{public4o.Id, publicMini.Id, override.Id, publicPrefix.Id}, modelIDs(orgPage.Items))

		resolved, err := model.ResolveModelMetadataForNamesWithTenant([]string{"gpt-4o-mini"}, &model.TenantContext{Organization: &org, Team: &team})
		require.NoError(t, err)
		require.NotNil(t, resolved["gpt-4o-mini"])
		assert.Equal(t, override.Id, resolved["gpt-4o-mini"].Id)

		_, infoRec := callTenantHandler(t, http.MethodGet, "/api/model/info", nil, teamOwner.Id, GetAdminModelInfo)
		var infoItems []tenantModelInfoItemPayload
		requireTenantAPISuccess(t, infoRec, &infoItems)
		require.Len(t, infoItems, 2)
		infoByModel := make(map[string]tenantModelInfoItemPayload, len(infoItems))
		for _, item := range infoItems {
			infoByModel[item.ModelName] = item
		}
		assert.Contains(t, infoByModel, "gpt-4o-mini")
		assert.Contains(t, infoByModel, "gpt-4")
		assert.Equal(t, override.Id, infoByModel["gpt-4o-mini"].Metadata.Id)

		// 租户覆盖记录不影响其他租户看到公共元数据。
		openPage := listPage(openOrgAdmin.Id, "?page_size=100")
		assert.Equal(t, 4, openPage.Total)
		assert.ElementsMatch(t, []int{public4o.Id, publicMini.Id, publicClaude.Id, publicPrefix.Id}, modelIDs(openPage.Items))
	})

	t.Run("organization-owned channel models are visible to the organization admin", func(t *testing.T) {
		orgChannel := model.Channel{
			Type: constant.ChannelTypeOpenAI, Key: "wl-org-key", Status: common.ChannelStatusEnabled,
			Name: "wl-org-channel", Group: "default", Models: "org-channel-only,gpt-4o-mini",
			ResourceScope: model.ResourceScope{OwnerScope: model.ResourceScopeOrganization, OwnerId: org.Id},
		}
		require.NoError(t, db.Create(&orgChannel).Error)
		var publicChannel model.Channel
		require.NoError(t, db.Where("name = ?", "wl-channel").First(&publicChannel).Error)
		require.NoError(t, db.Create(&[]model.Ability{
			{Group: "default", Model: "gpt-4o-mini", ChannelId: publicChannel.Id, Enabled: true},
			{Group: "default", Model: "gpt-4o-mini", ChannelId: orgChannel.Id, Enabled: true},
			{Group: "default", Model: "org-channel-only", ChannelId: orgChannel.Id, Enabled: true},
		}).Error)

		orgPage := listPage(orgAdmin.Id, "?include_channel_models=true&page_size=100")
		var orgChannelModel *model.Model
		for i := range orgPage.Items {
			if orgPage.Items[i].ModelName == "org-channel-only" {
				orgChannelModel = &orgPage.Items[i]
				break
			}
		}
		require.NotNil(t, orgChannelModel)
		assert.Equal(t, model.ResourceScopeOrganization, orgChannelModel.OwnerScope)
		assert.Equal(t, org.Id, orgChannelModel.OwnerId)
		assert.Equal(t, model.NameRuleExact, orgChannelModel.NameRule)
		assert.Equal(t, 1, orgChannelModel.ConfiguredChannelCount)
		assert.Equal(t, []model.BoundChannel{{Name: "wl-org-channel", Type: constant.ChannelTypeOpenAI}}, orgChannelModel.BoundChannels)
		assert.Equal(t, model.ModelSquareVisible, orgChannelModel.SquareState)

		// 同名模型按归属并存：公共元数据行与组织渠道合成行分别展示，渠道统计按归属链隔离。
		adminPage := listPage(admin.Id, "?include_channel_models=true&page_size=100")
		var publicRow, orgRow *model.Model
		for i := range adminPage.Items {
			item := &adminPage.Items[i]
			if item.ModelName != "gpt-4o-mini" {
				continue
			}
			if item.IsPublicResourceScope() {
				publicRow = item
				continue
			}
			if item.OwnerScope == model.ResourceScopeOrganization && item.OwnerId == org.Id {
				orgRow = item
			}
		}
		require.NotNil(t, publicRow)
		require.NotNil(t, orgRow)
		assert.Equal(t, publicMini.Id, publicRow.Id)
		assert.Equal(t, 1, publicRow.ConfiguredChannelCount)
		assert.Equal(t, []model.BoundChannel{{Name: "wl-channel", Type: constant.ChannelTypeOpenAI}}, publicRow.BoundChannels)
		assert.Equal(t, model.ModelSquareVisible, publicRow.SquareState)
		assert.Zero(t, orgRow.Id)
		assert.Equal(t, model.NameRuleExact, orgRow.NameRule)
		assert.Equal(t, 2, orgRow.ConfiguredChannelCount)
		assert.ElementsMatch(t, []model.BoundChannel{
			{Name: "wl-channel", Type: constant.ChannelTypeOpenAI},
			{Name: "wl-org-channel", Type: constant.ChannelTypeOpenAI},
		}, orgRow.BoundChannels)
		assert.Equal(t, model.ModelSquareVisible, orgRow.SquareState)

		for _, tc := range []struct {
			name   string
			userID int
		}{
			{name: "other organization admin", userID: openOrgAdmin.Id},
			{name: "outsider", userID: outsider.Id},
		} {
			page := listPage(tc.userID, "?include_channel_models=true&page_size=100")
			for _, item := range page.Items {
				assert.NotEqual(t, "org-channel-only", item.ModelName, tc.name)
				assert.False(t, item.OwnerScope == model.ResourceScopeOrganization && item.OwnerId == org.Id, tc.name)
			}
		}
	})
}

func TestListModelsAndModelInfoFollowTenantChannelScope(t *testing.T) {
	db := setupTenantTestDB(t)
	withSelfUseModeEnabled(t)

	publicOwner := channelOwnerName(constant.ChannelTypeOpenAI)
	teamOwner := channelOwnerName(constant.ChannelTypeAnthropic)
	require.NotEqual(t, publicOwner, teamOwner)

	require.NoError(t, db.Create(&[]model.Channel{
		{Id: 1, Type: constant.ChannelTypeOpenAI, Key: "k1", Status: common.ChannelStatusEnabled, Name: "scope-public", Group: "default", Models: "shared-model,public-model"},
		{Id: 2, Type: constant.ChannelTypeOpenAI, Key: "k2", Status: common.ChannelStatusEnabled, Name: "scope-org", Group: "default", Models: "org-model", ResourceScope: model.ResourceScope{OwnerScope: model.ResourceScopeOrganization, OwnerId: 11}},
		{Id: 3, Type: constant.ChannelTypeOpenAI, Key: "k3", Status: common.ChannelStatusEnabled, Name: "scope-team", Group: "default", Models: "team-model", ResourceScope: model.ResourceScope{OwnerScope: model.ResourceScopeTeam, OwnerId: 22}},
		{Id: 4, Type: constant.ChannelTypeOpenAI, Key: "k4", Status: common.ChannelStatusEnabled, Name: "scope-project", Group: "default", Models: "project-model", ResourceScope: model.ResourceScope{OwnerScope: model.ResourceScopeProject, OwnerId: 33}},
		{Id: 5, Type: constant.ChannelTypeAnthropic, Key: "k5", Status: common.ChannelStatusEnabled, Name: "scope-other-team", Group: "default", Models: "other-team-model,shared-model", ResourceScope: model.ResourceScope{OwnerScope: model.ResourceScopeTeam, OwnerId: 44}},
	}).Error)
	require.NoError(t, db.Create(&[]model.Ability{
		{Group: "default", Model: "shared-model", ChannelId: 1, Enabled: true},
		{Group: "default", Model: "public-model", ChannelId: 1, Enabled: true},
		{Group: "default", Model: "org-model", ChannelId: 2, Enabled: true},
		{Group: "default", Model: "team-model", ChannelId: 3, Enabled: true},
		{Group: "default", Model: "project-model", ChannelId: 4, Enabled: true},
		{Group: "default", Model: "other-team-model", ChannelId: 5, Enabled: true},
		{Group: "default", Model: "shared-model", ChannelId: 5, Enabled: true, Priority: tenantPtr(int64(10))},
	}).Error)
	model.InvalidatePricingCache()

	listModels := func(tenant *model.TenantContext) listModelsResponse {
		t.Helper()
		recorder := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(recorder)
		ctx.Request = httptest.NewRequest(http.MethodGet, "/v1/models", nil)
		common.SetContextKey(ctx, constant.ContextKeyUserGroup, "default")
		if tenant != nil {
			common.SetContextKey(ctx, constant.ContextKeyTenantInfo, tenant)
		}
		ListModels(ctx, constant.ChannelTypeOpenAI)
		return decodeListModelsPayload(t, recorder)
	}
	requireModelIDs := func(t *testing.T, resp listModelsResponse, want ...string) {
		t.Helper()
		got := make([]string, 0, len(resp.Data))
		for _, item := range resp.Data {
			got = append(got, item.Id)
		}
		assert.ElementsMatch(t, want, got)
	}

	publicOnly := listModels(nil)
	requireModelIDs(t, publicOnly, "shared-model", "public-model")
	for _, item := range publicOnly.Data {
		assert.Equal(t, publicOwner, item.OwnedBy, item.Id)
	}

	organizationTenant := &model.TenantContext{OrganizationId: 11}
	requireModelIDs(t, listModels(organizationTenant), "shared-model", "public-model", "org-model")

	teamTenant := &model.TenantContext{OrganizationId: 11, TeamId: 22}
	requireModelIDs(t, listModels(teamTenant), "shared-model", "public-model", "org-model", "team-model")

	projectTenant := &model.TenantContext{OrganizationId: 11, TeamId: 22, ProjectId: 33}
	requireModelIDs(t, listModels(projectTenant), "shared-model", "public-model", "org-model", "team-model", "project-model")

	otherTeamTenant := &model.TenantContext{TeamId: 44}
	otherTeamModels := listModels(otherTeamTenant)
	requireModelIDs(t, otherTeamModels, "shared-model", "public-model", "other-team-model")
	owners := make(map[string]string, len(otherTeamModels.Data))
	for _, item := range otherTeamModels.Data {
		owners[item.Id] = item.OwnedBy
	}
	assert.Equal(t, publicOwner, owners["public-model"])
	assert.Equal(t, teamOwner, owners["shared-model"])
	assert.Equal(t, teamOwner, owners["other-team-model"])

	modelInfo := func(target string, tenant *model.TenantContext) *httptest.ResponseRecorder {
		t.Helper()
		recorder := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(recorder)
		ctx.Request = httptest.NewRequest(http.MethodGet, target, nil)
		common.SetContextKey(ctx, constant.ContextKeyUserGroup, "default")
		if tenant != nil {
			common.SetContextKey(ctx, constant.ContextKeyTenantInfo, tenant)
		}
		GetModelInfo(ctx)
		require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
		return recorder
	}
	decodeModelInfo := func(recorder *httptest.ResponseRecorder) []tenantModelInfoItemPayload {
		t.Helper()
		var items []tenantModelInfoItemPayload
		requireTenantAPISuccess(t, recorder, &items)
		return items
	}
	modelInfoNames := func(items []tenantModelInfoItemPayload) []string {
		names := make([]string, 0, len(items))
		for _, item := range items {
			names = append(names, item.ModelName)
		}
		return names
	}

	assert.ElementsMatch(t, []string{"shared-model", "public-model"}, modelInfoNames(decodeModelInfo(modelInfo("/api/model/info", nil))))
	assert.ElementsMatch(t, []string{"shared-model", "public-model", "org-model"}, modelInfoNames(decodeModelInfo(modelInfo("/api/model/info", organizationTenant))))
	assert.ElementsMatch(t, []string{"shared-model", "public-model", "org-model", "team-model"}, modelInfoNames(decodeModelInfo(modelInfo("/api/model/info", teamTenant))))
	assert.ElementsMatch(t, []string{"shared-model", "public-model", "other-team-model"}, modelInfoNames(decodeModelInfo(modelInfo("/api/model/info", otherTeamTenant))))

	notFound := modelInfo("/api/model/info?model=org-model", nil)
	var payload struct {
		Error struct {
			Code any `json:"code"`
		} `json:"error"`
	}
	require.NoError(t, common.Unmarshal(notFound.Body.Bytes(), &payload))
	assert.Equal(t, "model_not_found", payload.Error.Code)

	projectInfo := decodeModelInfo(modelInfo("/api/model/info?model=project-model", projectTenant))
	require.Len(t, projectInfo, 1)
	assert.Equal(t, "project-model", projectInfo[0].ModelName)
}

func TestTenantOrganizationInvitationAccessAndLifecycle(t *testing.T) {
	db := setupTenantTestDB(t)
	require.NoError(t, i18n.Init())
	admin := seedTenantUser(t, db, "tenant-invite-admin", common.RoleAdminUser)
	orgAdmin := seedTenantUser(t, db, "tenant-invite-owner", common.RoleCommonUser)
	orgMember := seedTenantUser(t, db, "tenant-invite-member", common.RoleCommonUser)
	outsider := seedTenantUser(t, db, "tenant-invite-outsider", common.RoleCommonUser)
	now := common.GetTimestamp()

	org := model.Organization{
		Name:         "InviteOrg",
		DisplayName:  "Invite Org",
		TenantPolicy: model.TenantPolicy{Status: model.TenantStatusEnabled, MaxBudget: -1},
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	require.NoError(t, db.Create(&org).Error)
	require.NoError(t, db.Create(&model.OrganizationMember{
		OrganizationId: org.Id,
		UserId:         orgAdmin.Id,
		Role:           model.OrganizationRoleAdmin,
		MaxBudget:      -1,
		CreatedAt:      now,
	}).Error)
	require.NoError(t, db.Create(&model.OrganizationMember{
		OrganizationId: org.Id,
		UserId:         orgMember.Id,
		Role:           model.OrganizationRoleMember,
		MaxBudget:      -1,
		CreatedAt:      now,
	}).Error)
	otherOrg := model.Organization{
		Name:         "InviteOtherOrg",
		DisplayName:  "Invite Other Org",
		TenantPolicy: model.TenantPolicy{Status: model.TenantStatusEnabled, MaxBudget: -1},
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	require.NoError(t, db.Create(&otherOrg).Error)
	otherInvitation := model.OrganizationInvitation{
		OrganizationId: otherOrg.Id,
		MaxUses:        1,
		CreatedBy:      admin.Id,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	require.NoError(t, otherInvitation.Insert())

	orgPath := "/api/organization/" + strconv.Itoa(org.Id)
	orgParam := gin.Param{Key: "id", Value: strconv.Itoa(org.Id)}

	_, recorder := callTenantHandler(t, http.MethodGet, orgPath+"/invitations", nil, outsider.Id, GetOrganizationInvitations, orgParam)
	requireTenantAPIFailure(t, recorder, http.StatusNotFound, "Organization not found")
	_, recorder = callTenantHandler(t, http.MethodGet, orgPath+"/invitations", nil, orgMember.Id, GetOrganizationInvitations, orgParam)
	requireTenantAPIFailure(t, recorder, http.StatusForbidden, "Permission denied")
	_, recorder = callTenantHandler(t, http.MethodPost, orgPath+"/invitations", map[string]any{"max_uses": 1}, orgMember.Id, CreateOrganizationInvitation, orgParam)
	requireTenantAPIFailure(t, recorder, http.StatusForbidden, "Permission denied")

	_, recorder = callTenantHandler(t, http.MethodGet, orgPath+"/invitations", nil, orgAdmin.Id, GetOrganizationInvitations, orgParam)
	var emptyInvitations []model.OrganizationInvitation
	requireTenantAPISuccess(t, recorder, &emptyInvitations)
	assert.Empty(t, emptyInvitations)
	_, recorder = callTenantHandler(t, http.MethodGet, orgPath+"/invitations", nil, admin.Id, GetOrganizationInvitations, orgParam)
	var adminVisible []model.OrganizationInvitation
	requireTenantAPISuccess(t, recorder, &adminVisible)
	assert.Empty(t, adminVisible)

	for _, tc := range []struct {
		name string
		body map[string]any
	}{
		{name: "negative uses", body: map[string]any{"max_uses": -1, "expires_in_minutes": 0}},
		{name: "uses above limit", body: map[string]any{"max_uses": maxOrganizationInvitationUses + 1, "expires_in_minutes": 0}},
		{name: "negative expiry", body: map[string]any{"max_uses": 0, "expires_in_minutes": -1}},
		{name: "expiry above limit", body: map[string]any{"max_uses": 0, "expires_in_minutes": maxOrganizationInvitationExpiryMinutes + 1}},
	} {
		t.Run("create validation/"+tc.name, func(t *testing.T) {
			_, rec := callTenantHandler(t, http.MethodPost, orgPath+"/invitations", tc.body, orgAdmin.Id, CreateOrganizationInvitation, orgParam)
			requireTenantAPIFailure(t, rec, http.StatusOK, "Invalid invitation settings")
		})
	}

	_, recorder = callTenantHandler(t, http.MethodPost, orgPath+"/invitations", map[string]any{
		"max_uses":           1,
		"expires_in_minutes": 0,
	}, orgAdmin.Id, CreateOrganizationInvitation, orgParam)
	var oneTime model.OrganizationInvitation
	requireTenantAPISuccess(t, recorder, &oneTime)
	assert.NotEmpty(t, oneTime.Token)
	assert.LessOrEqual(t, len(oneTime.Token), 64)
	assert.Equal(t, org.Id, oneTime.OrganizationId)
	assert.Equal(t, 1, oneTime.MaxUses)
	assert.Zero(t, oneTime.UsedCount)
	assert.Zero(t, oneTime.ExpiresAt)
	assert.Zero(t, oneTime.RevokedAt)
	assert.Equal(t, orgAdmin.Id, oneTime.CreatedBy)

	beforeCreate := common.GetTimestamp()
	_, recorder = callTenantHandler(t, http.MethodPost, orgPath+"/invitations", map[string]any{
		"max_uses":           5,
		"expires_in_minutes": 60,
	}, orgAdmin.Id, CreateOrganizationInvitation, orgParam)
	afterCreate := common.GetTimestamp()
	var limited model.OrganizationInvitation
	requireTenantAPISuccess(t, recorder, &limited)
	assert.Equal(t, 5, limited.MaxUses)
	assert.GreaterOrEqual(t, limited.ExpiresAt, beforeCreate+3600)
	assert.LessOrEqual(t, limited.ExpiresAt, afterCreate+3600)

	_, recorder = callTenantHandler(t, http.MethodGet, orgPath+"/invitations", nil, admin.Id, GetOrganizationInvitations, orgParam)
	var invitations []model.OrganizationInvitation
	requireTenantAPISuccess(t, recorder, &invitations)
	require.Len(t, invitations, 2)
	assert.Equal(t, limited.Id, invitations[0].Id)
	assert.Equal(t, oneTime.Id, invitations[1].Id)

	revokePath := orgPath + "/invitations/"
	_, recorder = callTenantHandler(t, http.MethodDelete, revokePath+"abc", nil, orgAdmin.Id, RevokeOrganizationInvitation, orgParam, gin.Param{Key: "invitation_id", Value: "abc"})
	requireTenantAPIFailure(t, recorder, http.StatusBadRequest, "Invalid parameters")
	_, recorder = callTenantHandler(t, http.MethodDelete, revokePath+"99999", nil, orgAdmin.Id, RevokeOrganizationInvitation, orgParam, gin.Param{Key: "invitation_id", Value: "99999"})
	requireTenantAPIFailure(t, recorder, http.StatusNotFound, "Invitation link not found")
	_, recorder = callTenantHandler(t, http.MethodDelete, revokePath+strconv.Itoa(otherInvitation.Id), nil, orgAdmin.Id, RevokeOrganizationInvitation, orgParam, gin.Param{Key: "invitation_id", Value: strconv.Itoa(otherInvitation.Id)})
	requireTenantAPIFailure(t, recorder, http.StatusNotFound, "Invitation link not found")
	var storedOther model.OrganizationInvitation
	require.NoError(t, db.First(&storedOther, otherInvitation.Id).Error)
	assert.Zero(t, storedOther.RevokedAt)

	_, recorder = callTenantHandler(t, http.MethodDelete, revokePath+strconv.Itoa(limited.Id), nil, orgAdmin.Id, RevokeOrganizationInvitation, orgParam, gin.Param{Key: "invitation_id", Value: strconv.Itoa(limited.Id)})
	var revoked model.OrganizationInvitation
	requireTenantAPISuccess(t, recorder, &revoked)
	assert.Greater(t, revoked.RevokedAt, int64(0))
	_, recorder = callTenantHandler(t, http.MethodDelete, revokePath+strconv.Itoa(limited.Id), nil, orgAdmin.Id, RevokeOrganizationInvitation, orgParam, gin.Param{Key: "invitation_id", Value: strconv.Itoa(limited.Id)})
	var revokedAgain model.OrganizationInvitation
	requireTenantAPISuccess(t, recorder, &revokedAgain)
	assert.Equal(t, revoked.RevokedAt, revokedAgain.RevokedAt)

	expired := model.OrganizationInvitation{OrganizationId: org.Id, MaxUses: 0, ExpiresAt: now - 10, CreatedBy: orgAdmin.Id, CreatedAt: now, UpdatedAt: now}
	require.NoError(t, expired.Insert())
	exhausted := model.OrganizationInvitation{OrganizationId: org.Id, MaxUses: 1, UsedCount: 1, CreatedBy: orgAdmin.Id, CreatedAt: now, UpdatedAt: now}
	require.NoError(t, exhausted.Insert())
	blockedOrg := model.Organization{
		Name:         "InviteBlockedOrg",
		DisplayName:  "Blocked Org",
		TenantPolicy: model.TenantPolicy{Status: model.TenantStatusBlocked, MaxBudget: -1},
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	require.NoError(t, db.Create(&blockedOrg).Error)
	// Status 带 default:1 标签，创建后再显式置为封禁状态。
	require.NoError(t, db.Model(&model.Organization{}).Where("id = ?", blockedOrg.Id).Update("status", model.TenantStatusBlocked).Error)
	blockedOrg.Status = model.TenantStatusBlocked
	blockedInvitation := model.OrganizationInvitation{OrganizationId: blockedOrg.Id, CreatedBy: orgAdmin.Id, CreatedAt: now, UpdatedAt: now}
	require.NoError(t, blockedInvitation.Insert())

	preview := func(token string) (*httptest.ResponseRecorder, organizationInvitationPreview) {
		t.Helper()
		_, rec := callTenantHandler(t, http.MethodGet, "/api/invitation/"+token, nil, 0, GetOrganizationInvitationPreview, gin.Param{Key: "token", Value: token})
		var data organizationInvitationPreview
		requireTenantAPISuccess(t, rec, &data)
		return rec, data
	}
	_, previewData := preview(oneTime.Token)
	assert.True(t, previewData.Valid)
	assert.Equal(t, "InviteOrg", previewData.OrganizationName)
	assert.Equal(t, "Invite Org", previewData.OrganizationDisplay)
	assert.Equal(t, 1, previewData.MaxUses)
	assert.Zero(t, previewData.UsedCount)
	assert.Zero(t, previewData.ExpiresAt)

	for _, tc := range []struct {
		name   string
		token  string
		secret string
	}{
		{name: "unknown token", token: "unknown-invite-token"},
		{name: "token too long", token: strings.Repeat("a", 65)},
		{name: "empty token", token: ""},
		{name: "revoked token", token: limited.Token, secret: "InviteOrg"},
		{name: "expired token", token: expired.Token, secret: "InviteOrg"},
		{name: "exhausted token", token: exhausted.Token, secret: "InviteOrg"},
		{name: "blocked organization", token: blockedInvitation.Token, secret: "Blocked Org"},
	} {
		t.Run("preview/"+tc.name, func(t *testing.T) {
			rec, data := preview(tc.token)
			assert.Equal(t, organizationInvitationPreview{Valid: false}, data)
			if tc.secret != "" {
				assert.NotContains(t, rec.Body.String(), tc.secret)
			}
		})
	}
}

func TestTenantOrganizationInvitationJoinRules(t *testing.T) {
	db := setupTenantTestDB(t)
	require.NoError(t, i18n.Init())
	now := common.GetTimestamp()
	org := model.Organization{
		Name:         "JoinInviteOrg",
		DisplayName:  "Join Invite Org",
		TenantPolicy: model.TenantPolicy{Status: model.TenantStatusEnabled, MaxBudget: -1},
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	require.NoError(t, db.Create(&org).Error)
	otherOrg := model.Organization{
		Name:         "JoinOtherOrg",
		TenantPolicy: model.TenantPolicy{Status: model.TenantStatusEnabled, MaxBudget: -1},
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	require.NoError(t, db.Create(&otherOrg).Error)

	user1 := seedTenantUser(t, db, "invite-join-user1", common.RoleCommonUser)
	user2 := seedTenantUser(t, db, "invite-join-user2", common.RoleCommonUser)
	otherOrgUser := seedTenantUser(t, db, "invite-join-other", common.RoleCommonUser)
	freshUsers := []*model.User{
		seedTenantUser(t, db, "invite-join-fresh1", common.RoleCommonUser),
		seedTenantUser(t, db, "invite-join-fresh2", common.RoleCommonUser),
		seedTenantUser(t, db, "invite-join-fresh3", common.RoleCommonUser),
		seedTenantUser(t, db, "invite-join-fresh4", common.RoleCommonUser),
	}
	require.NoError(t, db.Create(&model.OrganizationMember{
		OrganizationId: otherOrg.Id,
		UserId:         otherOrgUser.Id,
		Role:           model.OrganizationRoleMember,
		MaxBudget:      -1,
		CreatedAt:      now,
	}).Error)

	join := func(token string, userId int) error {
		return db.Transaction(func(tx *gorm.DB) error {
			return model.JoinOrganizationByInvitationWithTx(tx, token, userId)
		})
	}

	invitation := model.OrganizationInvitation{OrganizationId: org.Id, MaxUses: 1, CreatedBy: 1, CreatedAt: now, UpdatedAt: now}
	require.NoError(t, invitation.Insert())
	require.NoError(t, join(invitation.Token, user1.Id))
	member, err := model.GetOrganizationMember(org.Id, user1.Id)
	require.NoError(t, err)
	assert.Equal(t, model.OrganizationRoleMember, member.Role)
	assert.Equal(t, int64(-1), member.MaxBudget)
	var reloaded model.OrganizationInvitation
	require.NoError(t, db.First(&reloaded, invitation.Id).Error)
	assert.Equal(t, 1, reloaded.UsedCount)

	assert.ErrorIs(t, join(invitation.Token, user2.Id), model.ErrOrganizationInvitationExhausted)
	_, err = model.GetOrganizationMember(org.Id, user2.Id)
	require.ErrorIs(t, err, gorm.ErrRecordNotFound)

	secondInvitation := model.OrganizationInvitation{OrganizationId: org.Id, MaxUses: 0, CreatedBy: 1, CreatedAt: now, UpdatedAt: now}
	require.NoError(t, secondInvitation.Insert())
	assert.ErrorIs(t, join(secondInvitation.Token, user1.Id), model.ErrOrganizationMemberAlreadyExists)
	assert.ErrorIs(t, join(secondInvitation.Token, otherOrgUser.Id), model.ErrUserBelongsToAnotherOrganization)
	var reloadedSecond model.OrganizationInvitation
	require.NoError(t, db.First(&reloadedSecond, secondInvitation.Id).Error)
	assert.Zero(t, reloadedSecond.UsedCount)

	expired := model.OrganizationInvitation{OrganizationId: org.Id, ExpiresAt: now - 5, CreatedBy: 1, CreatedAt: now, UpdatedAt: now}
	require.NoError(t, expired.Insert())
	assert.ErrorIs(t, join(expired.Token, freshUsers[0].Id), model.ErrOrganizationInvitationExpired)

	revoked := model.OrganizationInvitation{OrganizationId: org.Id, MaxUses: 0, CreatedBy: 1, CreatedAt: now, UpdatedAt: now}
	require.NoError(t, revoked.Insert())
	_, err = model.RevokeOrganizationInvitation(org.Id, revoked.Id)
	require.NoError(t, err)
	assert.ErrorIs(t, join(revoked.Token, freshUsers[1].Id), model.ErrOrganizationInvitationInvalid)

	blockedOrg := model.Organization{
		Name:         "JoinBlockedOrg",
		TenantPolicy: model.TenantPolicy{Status: model.TenantStatusBlocked, MaxBudget: -1},
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	require.NoError(t, db.Create(&blockedOrg).Error)
	require.NoError(t, db.Model(&model.Organization{}).Where("id = ?", blockedOrg.Id).Update("status", model.TenantStatusBlocked).Error)
	blockedOrg.Status = model.TenantStatusBlocked
	blockedInvitation := model.OrganizationInvitation{OrganizationId: blockedOrg.Id, MaxUses: 0, CreatedBy: 1, CreatedAt: now, UpdatedAt: now}
	require.NoError(t, blockedInvitation.Insert())
	assert.ErrorIs(t, join(blockedInvitation.Token, freshUsers[2].Id), model.ErrOrganizationInvitationInvalid)
	assert.ErrorIs(t, join(strings.Repeat("a", 65), freshUsers[3].Id), model.ErrOrganizationInvitationInvalid)
	assert.ErrorIs(t, join("", freshUsers[3].Id), model.ErrOrganizationInvitationInvalid)

	// 用户写入与邀请消费必须在同一事务内回滚。
	rolledBack := model.User{
		Username: "invite-join-rollback",
		Password: "Test-password-123",
		Role:     common.RoleCommonUser,
		Status:   common.UserStatusEnabled,
	}
	err = db.Transaction(func(tx *gorm.DB) error {
		if err := rolledBack.InsertWithTx(tx, 0); err != nil {
			return err
		}
		return model.JoinOrganizationByInvitationWithTx(tx, "missing-invite-token", rolledBack.Id)
	})
	assert.ErrorIs(t, err, model.ErrOrganizationInvitationInvalid)
	var userCount int64
	require.NoError(t, db.Model(&model.User{}).Where("username = ?", rolledBack.Username).Count(&userCount).Error)
	assert.Zero(t, userCount)
}

func TestRegisterWithOrganizationInvitation(t *testing.T) {
	db := setupTenantTestDB(t)
	require.NoError(t, i18n.Init())
	oldRegister, oldPasswordRegister, oldEmailVerification := common.RegisterEnabled, common.PasswordRegisterEnabled, common.EmailVerificationEnabled
	common.RegisterEnabled, common.PasswordRegisterEnabled, common.EmailVerificationEnabled = true, true, false
	t.Cleanup(func() {
		common.RegisterEnabled, common.PasswordRegisterEnabled, common.EmailVerificationEnabled = oldRegister, oldPasswordRegister, oldEmailVerification
	})
	now := common.GetTimestamp()
	org := model.Organization{
		Name:         "RegisterInviteOrg",
		DisplayName:  "Register Invite Org",
		TenantPolicy: model.TenantPolicy{Status: model.TenantStatusEnabled, MaxBudget: -1},
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	require.NoError(t, db.Create(&org).Error)
	invitation := model.OrganizationInvitation{OrganizationId: org.Id, MaxUses: 2, CreatedBy: 1, CreatedAt: now, UpdatedAt: now}
	require.NoError(t, invitation.Insert())

	registerUser := func(username, inviteToken string) *httptest.ResponseRecorder {
		body := map[string]any{
			"username": username,
			"password": "Test-password-123",
		}
		if inviteToken != "" {
			body["invite_token"] = inviteToken
		}
		_, recorder := callTenantHandler(t, http.MethodPost, "/api/user/register", body, 0, Register)
		return recorder
	}
	requireRegisterSuccess := func(username, inviteToken string) {
		t.Helper()
		recorder := registerUser(username, inviteToken)
		require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
		response := decodeAPIResponse(t, recorder)
		require.True(t, response.Success, recorder.Body.String())
	}

	requireRegisterSuccess("invite-user-1", invitation.Token)
	var registered model.User
	require.NoError(t, db.Where("username = ?", "invite-user-1").First(&registered).Error)
	member, err := model.GetOrganizationMember(org.Id, registered.Id)
	require.NoError(t, err)
	assert.Equal(t, model.OrganizationRoleMember, member.Role)
	assert.Equal(t, int64(-1), member.MaxBudget)
	var reloaded model.OrganizationInvitation
	require.NoError(t, db.First(&reloaded, invitation.Id).Error)
	assert.Equal(t, 1, reloaded.UsedCount)

	requireRegisterSuccess("invite-user-2", invitation.Token)
	require.NoError(t, db.First(&reloaded, invitation.Id).Error)
	assert.Equal(t, 2, reloaded.UsedCount)

	recorder := registerUser("invite-user-3", invitation.Token)
	requireTenantAPIFailure(t, recorder, http.StatusOK, "Invitation link has reached its usage limit")
	var userCount int64
	require.NoError(t, db.Model(&model.User{}).Where("username = ?", "invite-user-3").Count(&userCount).Error)
	assert.Zero(t, userCount)
	require.NoError(t, db.First(&reloaded, invitation.Id).Error)
	assert.Equal(t, 2, reloaded.UsedCount)

	expired := model.OrganizationInvitation{OrganizationId: org.Id, ExpiresAt: now - 60, CreatedBy: 1, CreatedAt: now, UpdatedAt: now}
	require.NoError(t, expired.Insert())
	revoked := model.OrganizationInvitation{OrganizationId: org.Id, CreatedBy: 1, CreatedAt: now, UpdatedAt: now}
	require.NoError(t, revoked.Insert())
	_, err = model.RevokeOrganizationInvitation(org.Id, revoked.Id)
	require.NoError(t, err)
	blockedOrg := model.Organization{
		Name:         "RegisterBlockedOrg",
		TenantPolicy: model.TenantPolicy{Status: model.TenantStatusBlocked, MaxBudget: -1},
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	require.NoError(t, db.Create(&blockedOrg).Error)
	require.NoError(t, db.Model(&model.Organization{}).Where("id = ?", blockedOrg.Id).Update("status", model.TenantStatusBlocked).Error)
	blockedOrg.Status = model.TenantStatusBlocked
	blockedInvitation := model.OrganizationInvitation{OrganizationId: blockedOrg.Id, CreatedBy: 1, CreatedAt: now, UpdatedAt: now}
	require.NoError(t, blockedInvitation.Insert())

	for _, tc := range []struct {
		username string
		token    string
		want     string
	}{
		{username: "invite-expired", token: expired.Token, want: "Invitation link has expired"},
		{username: "invite-revoked", token: revoked.Token, want: "Invitation link is invalid or has been revoked"},
		{username: "invite-unknown", token: "unknown-invite-token", want: "Invitation link is invalid or has been revoked"},
		{username: "invite-blocked", token: blockedInvitation.Token, want: "Invitation link is invalid or has been revoked"},
	} {
		t.Run(tc.username, func(t *testing.T) {
			rec := registerUser(tc.username, tc.token)
			requireTenantAPIFailure(t, rec, http.StatusOK, tc.want)
			var count int64
			require.NoError(t, db.Model(&model.User{}).Where("username = ?", tc.username).Count(&count).Error)
			assert.Zero(t, count)
		})
	}

	requireRegisterSuccess("invite-plain", "")
	var plainUser model.User
	require.NoError(t, db.Where("username = ?", "invite-plain").First(&plainUser).Error)
	var membershipCount int64
	require.NoError(t, db.Model(&model.OrganizationMember{}).Where("user_id = ?", plainUser.Id).Count(&membershipCount).Error)
	assert.Zero(t, membershipCount)
}

// tenantInvitationOAuthProvider 是组织邀请 OAuth 测试使用的可控 Provider。
type tenantInvitationOAuthProvider struct {
	prefix   string
	taken    bool
	existing *model.User
}

func (p *tenantInvitationOAuthProvider) GetName() string                       { return "Tenant Invite OAuth" }
func (p *tenantInvitationOAuthProvider) IsEnabled() bool                       { return true }
func (p *tenantInvitationOAuthProvider) IsUserIDTaken(string) bool             { return p.taken }
func (p *tenantInvitationOAuthProvider) GetProviderPrefix() string             { return p.prefix }
func (p *tenantInvitationOAuthProvider) ProviderUserIDColumn() string          { return "" }
func (p *tenantInvitationOAuthProvider) SetProviderUserID(*model.User, string) {}
func (p *tenantInvitationOAuthProvider) ExchangeToken(context.Context, string, *gin.Context) (*oauth.OAuthToken, error) {
	return &oauth.OAuthToken{}, nil
}
func (p *tenantInvitationOAuthProvider) GetUserInfo(context.Context, *oauth.OAuthToken) (*oauth.OAuthUser, error) {
	return &oauth.OAuthUser{ProviderUserID: "tenant-invite-oauth-user"}, nil
}
func (p *tenantInvitationOAuthProvider) FillUserByProviderID(user *model.User, _ string) error {
	if p.existing == nil {
		return gorm.ErrRecordNotFound
	}
	*user = *p.existing
	return nil
}

func TestOAuthInvitationJoinsOrganizationForNewUsersOnly(t *testing.T) {
	db := setupTenantTestDB(t)
	require.NoError(t, i18n.Init())
	oldRegister := common.RegisterEnabled
	common.RegisterEnabled = true
	t.Cleanup(func() { common.RegisterEnabled = oldRegister })
	now := common.GetTimestamp()
	org := model.Organization{
		Name:         "OAuthInviteOrg",
		DisplayName:  "OAuth Invite Org",
		TenantPolicy: model.TenantPolicy{Status: model.TenantStatusEnabled, MaxBudget: -1},
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	require.NoError(t, db.Create(&org).Error)
	invitation := model.OrganizationInvitation{OrganizationId: org.Id, MaxUses: 2, CreatedBy: 1, CreatedAt: now, UpdatedAt: now}
	require.NoError(t, invitation.Insert())

	newOAuthContext := func() *gin.Context {
		ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
		ctx.Request = httptest.NewRequest(http.MethodGet, "/api/oauth/tenant-invite-test", nil)
		return ctx
	}
	provider := &tenantInvitationOAuthProvider{prefix: "tenantinvite_"}
	user, migration, err := findOrCreateOAuthUser(newOAuthContext(), provider, &oauth.OAuthUser{ProviderUserID: "tenant-invite-oauth-user"}, &oauth.OAuthToken{}, "", invitation.Token)
	require.NoError(t, err)
	require.NotNil(t, user)
	assert.Nil(t, migration)
	assert.Positive(t, user.Id)
	member, err := model.GetOrganizationMember(org.Id, user.Id)
	require.NoError(t, err)
	assert.Equal(t, model.OrganizationRoleMember, member.Role)
	var reloaded model.OrganizationInvitation
	require.NoError(t, db.First(&reloaded, invitation.Id).Error)
	assert.Equal(t, 1, reloaded.UsedCount)

	existingProvider := &tenantInvitationOAuthProvider{prefix: "tenantinvite_", taken: true, existing: user}
	existingUser, _, err := findOrCreateOAuthUser(newOAuthContext(), existingProvider, &oauth.OAuthUser{ProviderUserID: "tenant-invite-oauth-user"}, &oauth.OAuthToken{}, "", invitation.Token)
	require.NoError(t, err)
	require.NotNil(t, existingUser)
	assert.Equal(t, user.Id, existingUser.Id)
	require.NoError(t, db.First(&reloaded, invitation.Id).Error)
	assert.Equal(t, 1, reloaded.UsedCount)
	var memberCount int64
	require.NoError(t, db.Model(&model.OrganizationMember{}).Where("organization_id = ?", org.Id).Count(&memberCount).Error)
	assert.Equal(t, int64(1), memberCount)

	// 无效邀请时新用户创建与 OAuth 绑定一起回滚，不留下孤儿账号。
	invalidProvider := &tenantInvitationOAuthProvider{prefix: "tenantinvitebad_"}
	_, _, err = findOrCreateOAuthUser(newOAuthContext(), invalidProvider, &oauth.OAuthUser{ProviderUserID: "tenant-invite-oauth-bad"}, &oauth.OAuthToken{}, "", "invalid-invite-token")
	assert.ErrorIs(t, err, model.ErrOrganizationInvitationInvalid)
	var orphanCount int64
	require.NoError(t, db.Model(&model.User{}).Where("username LIKE ?", "tenantinvitebad_%").Count(&orphanCount).Error)
	assert.Zero(t, orphanCount)
}

func setupOrganizationInvitationMatrixDB(t *testing.T, kind string, dbType common.DatabaseType, dsn string) {
	t.Helper()

	db, isolatedDSN := newAuditTestDatabase(t, kind, dsn)
	t.Cleanup(func() {
		if model.DB == nil {
			return
		}
		if connection, err := model.DB.DB(); err == nil {
			_ = connection.Close()
		}
	})
	t.Setenv("LOG_SQL_DSN", "")
	if kind == "sqlite" {
		common.SQLitePath = isolatedDSN
		t.Setenv("SQL_DSN", "local")
	} else {
		t.Setenv("SQL_DSN", isolatedDSN)
	}
	model.DB, model.LOG_DB = db, db
	common.SetDatabaseTypes(dbType, dbType)
}

// TestOrganizationInvitationDatabaseMatrix 在 SQLite、MySQL、PostgreSQL 上验证邀请表的
// 迁移（新库、升级、重复启动）以及创建、预览、撤销、注册消费和并发加入行为。
func TestOrganizationInvitationDatabaseMatrix(t *testing.T) {
	previousDB, previousLogDB := model.DB, model.LOG_DB
	previousMain, previousLog := common.MainDatabaseType(), common.LogDatabaseType()
	previousRedis, previousMemory := common.RedisEnabled, common.MemoryCacheEnabled
	previousMaster, previousSQLite := common.IsMasterNode, common.SQLitePath
	common.IsMasterNode = true
	common.RedisEnabled, common.MemoryCacheEnabled = false, false
	t.Cleanup(func() {
		common.IsMasterNode, common.SQLitePath = previousMaster, previousSQLite
		common.RedisEnabled, common.MemoryCacheEnabled = previousRedis, previousMemory
		model.DB, model.LOG_DB = previousDB, previousLogDB
		common.SetDatabaseTypes(previousMain, previousLog)
	})

	cases := []struct {
		name, env string
		dbType    common.DatabaseType
	}{
		{"sqlite", "", common.DatabaseTypeSQLite},
		{"mysql", "TEST_MYSQL_DSN", common.DatabaseTypeMySQL},
		{"postgres", "TEST_POSTGRES_DSN", common.DatabaseTypePostgreSQL},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dsn := os.Getenv(tc.env)
			if tc.env != "" && dsn == "" {
				t.Skip("set " + tc.env + " to run " + tc.name)
			}

			for _, upgrade := range []bool{false, true} {
				t.Run(fmt.Sprintf("migration_upgrade=%v", upgrade), func(t *testing.T) {
					setupOrganizationInvitationMatrixDB(t, tc.name, tc.dbType, dsn)
					versionSQL := "SELECT version()"
					if tc.name == "sqlite" {
						versionSQL = "SELECT sqlite_version()"
					}
					var version string
					require.NoError(t, model.DB.Raw(versionSQL).Scan(&version).Error)
					t.Logf("database: %s %s", tc.name, version)

					now := common.GetTimestamp()
					var seededUser model.User
					var seededOrg model.Organization
					var seededMember model.OrganizationMember
					if upgrade {
						// 先以当前结构初始化并写入已有业务数据，再仅移除本次新增的邀请表，
						// 模拟变更前数据库升级后的迁移与数据保留情况。
						require.NoError(t, model.InitDB())
						require.NoError(t, model.InitLogDB())
						seededUser = model.User{Username: "matrix-existing-user", Password: "placeholder", AffCode: "matrix-existing-aff", Quota: 4321}
						require.NoError(t, model.DB.Create(&seededUser).Error)
						seededOrg = model.Organization{Name: "MatrixExistingOrg", TenantPolicy: model.TenantPolicy{Status: model.TenantStatusEnabled, MaxBudget: -1}, CreatedAt: now, UpdatedAt: now}
						require.NoError(t, model.DB.Create(&seededOrg).Error)
						seededMember = model.OrganizationMember{OrganizationId: seededOrg.Id, UserId: seededUser.Id, Role: model.OrganizationRoleMember, MaxBudget: 123, CreatedAt: now}
						require.NoError(t, model.DB.Create(&seededMember).Error)
						require.True(t, model.DB.Migrator().HasTable(&model.OrganizationInvitation{}))
						require.NoError(t, model.DB.Migrator().DropTable(&model.OrganizationInvitation{}))
						require.False(t, model.DB.Migrator().HasTable(&model.OrganizationInvitation{}))
						if connection, err := model.DB.DB(); err == nil {
							require.NoError(t, connection.Close())
						}
					}

					for i := range 2 {
						if i > 0 {
							if connection, err := model.DB.DB(); err == nil {
								require.NoError(t, connection.Close())
							}
						}
						require.NoError(t, model.InitDB())
						require.NoError(t, model.InitLogDB())
					}

					db := model.DB
					require.True(t, db.Migrator().HasTable(&model.OrganizationInvitation{}))
					for _, column := range []string{"id", "organization_id", "token", "max_uses", "used_count", "expires_at", "revoked_at", "created_by", "created_at", "updated_at"} {
						assert.True(t, db.Migrator().HasColumn(&model.OrganizationInvitation{}, column), "missing column %s", column)
					}
					if upgrade {
						var user model.User
						require.NoError(t, db.First(&user, seededUser.Id).Error)
						assert.Equal(t, "matrix-existing-user", user.Username)
						assert.Equal(t, 4321, user.Quota)
						var member model.OrganizationMember
						require.NoError(t, db.First(&member, seededMember.Id).Error)
						assert.Equal(t, seededOrg.Id, member.OrganizationId)
						assert.Equal(t, seededUser.Id, member.UserId)
						assert.Equal(t, int64(123), member.MaxBudget)
					}
					org := model.Organization{Name: "MatrixInviteMigrationOrg", TenantPolicy: model.TenantPolicy{Status: model.TenantStatusEnabled, MaxBudget: -1}, CreatedAt: now, UpdatedAt: now}
					require.NoError(t, db.Create(&org).Error)
					invitation := model.OrganizationInvitation{OrganizationId: org.Id, MaxUses: 1, CreatedBy: 7}
					require.NoError(t, invitation.Insert())
					assert.Len(t, invitation.Token, 43)
					var stored model.OrganizationInvitation
					require.NoError(t, db.First(&stored, invitation.Id).Error)
					assert.Equal(t, invitation.Token, stored.Token)
					assert.Equal(t, 1, stored.MaxUses)
					assert.Zero(t, stored.UsedCount)
					assert.Zero(t, stored.ExpiresAt)
					assert.Zero(t, stored.RevokedAt)
					assert.Equal(t, 7, stored.CreatedBy)
					require.Error(t, db.Create(&model.OrganizationInvitation{OrganizationId: org.Id, Token: stored.Token}).Error, "duplicate token must be rejected by unique index")
					require.NoError(t, db.Create(&model.OrganizationInvitation{OrganizationId: org.Id, Token: strings.Repeat("t", 64)}).Error)
				})
			}

			t.Run("runtime", func(t *testing.T) {
				setupOrganizationInvitationMatrixDB(t, tc.name, tc.dbType, dsn)
				require.NoError(t, model.InitDB())
				require.NoError(t, model.InitLogDB())
				require.NoError(t, i18n.Init())
				db := model.DB
				oldRegister, oldPasswordRegister, oldEmailVerification := common.RegisterEnabled, common.PasswordRegisterEnabled, common.EmailVerificationEnabled
				common.RegisterEnabled, common.PasswordRegisterEnabled, common.EmailVerificationEnabled = true, true, false
				t.Cleanup(func() {
					common.RegisterEnabled, common.PasswordRegisterEnabled, common.EmailVerificationEnabled = oldRegister, oldPasswordRegister, oldEmailVerification
				})
				now := common.GetTimestamp()
				orgAdmin := seedTenantUser(t, db, "matrix-invite-admin", common.RoleCommonUser)
				org := model.Organization{Name: "MatrixRuntimeOrg", DisplayName: "Matrix Runtime Org", TenantPolicy: model.TenantPolicy{Status: model.TenantStatusEnabled, MaxBudget: -1}, CreatedAt: now, UpdatedAt: now}
				require.NoError(t, db.Create(&org).Error)
				require.NoError(t, db.Create(&model.OrganizationMember{OrganizationId: org.Id, UserId: orgAdmin.Id, Role: model.OrganizationRoleAdmin, MaxBudget: -1, CreatedAt: now}).Error)
				orgPath := "/api/organization/" + strconv.Itoa(org.Id)
				orgParam := gin.Param{Key: "id", Value: strconv.Itoa(org.Id)}

				_, recorder := callTenantHandler(t, http.MethodPost, orgPath+"/invitations", map[string]any{"max_uses": 1, "expires_in_minutes": 60}, orgAdmin.Id, CreateOrganizationInvitation, orgParam)
				var invitation model.OrganizationInvitation
				requireTenantAPISuccess(t, recorder, &invitation)
				require.NotEmpty(t, invitation.Token)

				_, recorder = callTenantHandler(t, http.MethodGet, orgPath+"/invitations", nil, orgAdmin.Id, GetOrganizationInvitations, orgParam)
				var listed []model.OrganizationInvitation
				requireTenantAPISuccess(t, recorder, &listed)
				require.Len(t, listed, 1)
				assert.Equal(t, invitation.Id, listed[0].Id)

				_, recorder = callTenantHandler(t, http.MethodGet, "/api/invitation/"+invitation.Token, nil, 0, GetOrganizationInvitationPreview, gin.Param{Key: "token", Value: invitation.Token})
				var preview organizationInvitationPreview
				requireTenantAPISuccess(t, recorder, &preview)
				assert.True(t, preview.Valid)
				assert.Equal(t, org.Name, preview.OrganizationName)
				assert.Equal(t, org.DisplayName, preview.OrganizationDisplay)

				register := func(username, token string) *httptest.ResponseRecorder {
					body := map[string]any{"username": username, "password": "Test-password-123"}
					if token != "" {
						body["invite_token"] = token
					}
					_, rec := callTenantHandler(t, http.MethodPost, "/api/user/register", body, 0, Register)
					return rec
				}
				recorder = register("mx-invite-1", invitation.Token)
				require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
				response := decodeAPIResponse(t, recorder)
				require.True(t, response.Success, recorder.Body.String())
				var registered model.User
				require.NoError(t, db.Where("username = ?", "mx-invite-1").First(&registered).Error)
				member, err := model.GetOrganizationMember(org.Id, registered.Id)
				require.NoError(t, err)
				assert.Equal(t, model.OrganizationRoleMember, member.Role)
				assert.Equal(t, int64(-1), member.MaxBudget)
				var stored model.OrganizationInvitation
				require.NoError(t, db.First(&stored, invitation.Id).Error)
				assert.Equal(t, 1, stored.UsedCount)

				// 一次性链接用尽后注册失败，用户写入与邀请消费在同一事务内回滚。
				recorder = register("mx-exhausted", invitation.Token)
				requireTenantAPIFailure(t, recorder, http.StatusOK, "Invitation link has reached its usage limit")
				var userCount int64
				require.NoError(t, db.Model(&model.User{}).Where("username = ?", "mx-exhausted").Count(&userCount).Error)
				assert.Zero(t, userCount)

				revokePath := orgPath + "/invitations/" + strconv.Itoa(invitation.Id)
				invitationParam := gin.Param{Key: "invitation_id", Value: strconv.Itoa(invitation.Id)}
				_, recorder = callTenantHandler(t, http.MethodDelete, revokePath, nil, orgAdmin.Id, RevokeOrganizationInvitation, orgParam, invitationParam)
				var revoked model.OrganizationInvitation
				requireTenantAPISuccess(t, recorder, &revoked)
				require.Positive(t, revoked.RevokedAt)
				_, recorder = callTenantHandler(t, http.MethodDelete, revokePath, nil, orgAdmin.Id, RevokeOrganizationInvitation, orgParam, invitationParam)
				var revokedAgain model.OrganizationInvitation
				requireTenantAPISuccess(t, recorder, &revokedAgain)
				assert.Equal(t, revoked.RevokedAt, revokedAgain.RevokedAt)

				// MySQL/PostgreSQL 验证行锁下的并发消费不会超发；SQLite 只验证顺序消费规则。
				concurrent := model.OrganizationInvitation{OrganizationId: org.Id, MaxUses: 1, CreatedBy: orgAdmin.Id}
				require.NoError(t, concurrent.Insert())
				joinUsers := []*model.User{
					seedTenantUser(t, db, "matrix-join-1", common.RoleCommonUser),
					seedTenantUser(t, db, "matrix-join-2", common.RoleCommonUser),
				}
				if tc.name == "sqlite" {
					require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
						return model.JoinOrganizationByInvitationWithTx(tx, concurrent.Token, joinUsers[0].Id)
					}))
					secondErr := db.Transaction(func(tx *gorm.DB) error {
						return model.JoinOrganizationByInvitationWithTx(tx, concurrent.Token, joinUsers[1].Id)
					})
					assert.ErrorIs(t, secondErr, model.ErrOrganizationInvitationExhausted)
				} else {
					start := make(chan struct{})
					results := make(chan error, len(joinUsers))
					var wg sync.WaitGroup
					for _, user := range joinUsers {
						wg.Go(func() {
							<-start
							results <- db.Transaction(func(tx *gorm.DB) error {
								return model.JoinOrganizationByInvitationWithTx(tx, concurrent.Token, user.Id)
							})
						})
					}
					close(start)
					wg.Wait()
					close(results)
					var successCount, exhaustedCount int
					for joinErr := range results {
						if joinErr == nil {
							successCount++
							continue
						}
						assert.ErrorIs(t, joinErr, model.ErrOrganizationInvitationExhausted)
						exhaustedCount++
					}
					assert.Equal(t, 1, successCount)
					assert.Equal(t, 1, exhaustedCount)
				}
				var joinMembers int64
				require.NoError(t, db.Model(&model.OrganizationMember{}).Where("organization_id = ? AND user_id IN ?", org.Id, []int{joinUsers[0].Id, joinUsers[1].Id}).Count(&joinMembers).Error)
				assert.Equal(t, int64(1), joinMembers)
				var joined model.OrganizationInvitation
				require.NoError(t, db.First(&joined, concurrent.Id).Error)
				assert.Equal(t, 1, joined.UsedCount)
			})
		})
	}
}

func TestTenantAdminUserListIncludesOrganization(t *testing.T) {
	db := setupTenantTestDB(t)
	admin := seedTenantUser(t, db, "org-list-admin", common.RoleAdminUser)
	root := seedTenantUser(t, db, "org-list-root", common.RoleRootUser)
	member := seedTenantUser(t, db, "org-list-member", common.RoleCommonUser)
	outsider := seedTenantUser(t, db, "org-list-outsider", common.RoleCommonUser)

	_, recorder := callTenantHandler(t, http.MethodPost, "/api/organization/", map[string]any{
		"name":         "Visible Org",
		"display_name": "Visible Org Display",
	}, root.Id, CreateOrganization)
	var org model.Organization
	requireTenantAPISuccess(t, recorder, &org)
	orgParam := gin.Param{Key: "id", Value: strconv.Itoa(org.Id)}
	_, recorder = callTenantHandler(t, http.MethodPost, "/api/organization/"+strconv.Itoa(org.Id)+"/members", map[string]any{
		"user_id": member.Id,
		"role":    model.OrganizationRoleAdmin,
	}, admin.Id, AddOrganizationMember, orgParam)
	requireTenantAPISuccess(t, recorder, nil)

	_, recorder = callTenantHandler(t, http.MethodGet, "/api/user/?p=1&page_size=20", nil, admin.Id, GetAllUsers)
	var page tenantPage[model.User]
	requireTenantAPISuccess(t, recorder, &page)
	require.Equal(t, 4, page.Total)
	usersById := make(map[int]model.User, len(page.Items))
	for _, item := range page.Items {
		usersById[item.Id] = item
	}
	require.NotNil(t, usersById[member.Id].Organization)
	assert.Equal(t, org.Id, usersById[member.Id].Organization.Id)
	assert.Equal(t, "Visible Org", usersById[member.Id].Organization.Name)
	assert.Equal(t, "Visible Org Display", usersById[member.Id].Organization.DisplayName)
	assert.Equal(t, model.OrganizationRoleAdmin, usersById[member.Id].Organization.Role)
	assert.Nil(t, usersById[outsider.Id].Organization)

	_, recorder = callTenantHandler(t, http.MethodGet, "/api/user/search?keyword=org-list-member&p=1&page_size=20", nil, admin.Id, SearchUsers)
	page = tenantPage[model.User]{}
	requireTenantAPISuccess(t, recorder, &page)
	require.Len(t, page.Items, 1)
	require.NotNil(t, page.Items[0].Organization)
	assert.Equal(t, org.Id, page.Items[0].Organization.Id)
	assert.Equal(t, "Visible Org Display", page.Items[0].Organization.DisplayName)

	ctx, detailRecorder := newAuthenticatedContext(t, http.MethodGet, "/api/user/1", nil, admin.Id)
	ctx.Set("role", common.RoleRootUser)
	ctx.Params = gin.Params{{Key: "id", Value: strconv.Itoa(member.Id)}}
	GetUser(ctx)
	var detail model.User
	requireTenantAPISuccess(t, detailRecorder, &detail)
	require.NotNil(t, detail.Organization)
	assert.Equal(t, org.Id, detail.Organization.Id)
}

func TestTenantAdminUserDeletionRemovesOrganizationMembership(t *testing.T) {
	db := setupTenantTestDB(t)
	root := seedTenantUser(t, db, "org-delete-root", common.RoleRootUser)
	admin := seedTenantUser(t, db, "org-delete-admin", common.RoleAdminUser)
	owner := seedTenantUser(t, db, "org-delete-owner", common.RoleCommonUser)
	softTarget := seedTenantUser(t, db, "org-delete-soft", common.RoleCommonUser)
	hardTarget := seedTenantUser(t, db, "org-delete-hard", common.RoleCommonUser)

	_, recorder := callTenantHandler(t, http.MethodPost, "/api/organization/", map[string]any{"name": "Delete Org"}, root.Id, CreateOrganization)
	var org model.Organization
	requireTenantAPISuccess(t, recorder, &org)
	orgParam := gin.Param{Key: "id", Value: strconv.Itoa(org.Id)}
	orgMembersTarget := "/api/organization/" + strconv.Itoa(org.Id) + "/members"
	_, recorder = callTenantHandler(t, http.MethodPost, orgMembersTarget, map[string]any{"user_id": owner.Id, "role": model.OrganizationRoleAdmin}, admin.Id, AddOrganizationMember, orgParam)
	requireTenantAPISuccess(t, recorder, nil)
	_, recorder = callTenantHandler(t, http.MethodPost, orgMembersTarget, map[string]any{"user_id": softTarget.Id}, admin.Id, AddOrganizationMember, orgParam)
	requireTenantAPISuccess(t, recorder, nil)
	_, recorder = callTenantHandler(t, http.MethodPost, orgMembersTarget, map[string]any{"user_id": hardTarget.Id}, admin.Id, AddOrganizationMember, orgParam)
	requireTenantAPISuccess(t, recorder, nil)

	_, recorder = callTenantHandler(t, http.MethodPost, "/api/team/", map[string]any{"organization_id": org.Id, "name": "Delete Team"}, owner.Id, CreateTeam)
	var team tenantTeamPayload
	requireTenantAPISuccess(t, recorder, &team)
	teamParam := gin.Param{Key: "id", Value: strconv.Itoa(team.Id)}
	teamMembersTarget := "/api/team/" + strconv.Itoa(team.Id) + "/members"
	_, recorder = callTenantHandler(t, http.MethodPost, teamMembersTarget, map[string]any{"user_id": softTarget.Id, "role": model.TeamRoleUser}, owner.Id, AddTeamMember, teamParam)
	requireTenantAPISuccess(t, recorder, nil)
	_, recorder = callTenantHandler(t, http.MethodPost, teamMembersTarget, map[string]any{"user_id": hardTarget.Id, "role": model.TeamRoleUser}, owner.Id, AddTeamMember, teamParam)
	requireTenantAPISuccess(t, recorder, nil)

	_, recorder = callTenantHandler(t, http.MethodPost, "/api/project/", map[string]any{"team_id": team.Id, "name": "Delete Project"}, owner.Id, CreateProject)
	var project model.Project
	requireTenantAPISuccess(t, recorder, &project)
	projectParam := gin.Param{Key: "id", Value: strconv.Itoa(project.Id)}
	projectMembersTarget := "/api/project/" + strconv.Itoa(project.Id) + "/members"
	_, recorder = callTenantHandler(t, http.MethodPost, projectMembersTarget, map[string]any{"user_id": softTarget.Id}, owner.Id, AddProjectMember, projectParam)
	requireTenantAPISuccess(t, recorder, nil)
	_, recorder = callTenantHandler(t, http.MethodPost, projectMembersTarget, map[string]any{"user_id": hardTarget.Id}, owner.Id, AddProjectMember, projectParam)
	requireTenantAPISuccess(t, recorder, nil)

	softOrgMember, err := model.GetOrganizationMember(org.Id, softTarget.Id)
	require.NoError(t, err)
	softTeamMember, err := model.GetTeamMember(team.Id, softTarget.Id)
	require.NoError(t, err)
	softProjectMember, err := model.GetProjectMember(project.Id, softTarget.Id)
	require.NoError(t, err)

	_, err = model.TopupTenantQuota(model.TenantQuotaTargetOrganization, org.Id, 1000, root.Id, "test")
	require.NoError(t, err)
	_, err = model.AllocateTenantQuota(model.TenantQuotaTargetOrganization, org.Id, model.TenantQuotaTargetTeam, team.Id, 400, root.Id, "test")
	require.NoError(t, err)
	_, err = model.AllocateTenantQuota(model.TenantQuotaTargetOrganization, org.Id, model.TenantQuotaTargetOrganizationMember, softOrgMember.Id, 100, root.Id, "test")
	require.NoError(t, err)
	_, err = model.AllocateTenantQuota(model.TenantQuotaTargetTeam, team.Id, model.TenantQuotaTargetTeamMember, softTeamMember.Id, 100, owner.Id, "test")
	require.NoError(t, err)
	_, err = model.AllocateTenantQuota(model.TenantQuotaTargetTeam, team.Id, model.TenantQuotaTargetProject, project.Id, 100, owner.Id, "test")
	require.NoError(t, err)
	_, err = model.AllocateTenantQuota(model.TenantQuotaTargetProject, project.Id, model.TenantQuotaTargetProjectMember, softProjectMember.Id, 50, owner.Id, "test")
	require.NoError(t, err)

	// 管理员通过用户管理删除（软删除）时，组织、团队和项目成员关系一并清理，并回收成员额度。
	operation := service.VerificationOperation{Scope: service.VerificationScopeAdminUserDelete, Context: []byte(fmt.Sprintf(`{"user_id":%d}`, softTarget.Id))}
	identity, proof := manageUserProof(t, db, operation)
	recorder = performVerifiedManageUserRequest(t, fmt.Sprintf(`{"id":%d,"action":"delete"}`, softTarget.Id), identity, proof)
	require.Contains(t, recorder.Body.String(), `"success":true`)

	_, err = model.GetOrganizationMember(org.Id, softTarget.Id)
	assert.ErrorIs(t, err, gorm.ErrRecordNotFound)
	_, err = model.GetTeamMember(team.Id, softTarget.Id)
	assert.ErrorIs(t, err, gorm.ErrRecordNotFound)
	_, err = model.GetProjectMember(project.Id, softTarget.Id)
	assert.ErrorIs(t, err, gorm.ErrRecordNotFound)
	orgQuota, orgQuotaOut, err := model.GetTenantQuotaBalance(model.TenantQuotaTargetOrganization, org.Id)
	require.NoError(t, err)
	assert.Equal(t, int64(600), orgQuota)
	assert.Equal(t, int64(400), orgQuotaOut)
	teamQuota, teamQuotaOut, err := model.GetTenantQuotaBalance(model.TenantQuotaTargetTeam, team.Id)
	require.NoError(t, err)
	assert.Equal(t, int64(300), teamQuota)
	assert.Equal(t, int64(100), teamQuotaOut)
	projectQuota, projectQuotaOut, err := model.GetTenantQuotaBalance(model.TenantQuotaTargetProject, project.Id)
	require.NoError(t, err)
	assert.Equal(t, int64(100), projectQuota)
	assert.Equal(t, int64(0), projectQuotaOut)

	// 硬删除（DELETE /api/user/:id）同样清理组织、团队和项目成员关系。
	hardOperation := service.VerificationOperation{Scope: service.VerificationScopeAdminUserDelete, Context: []byte(fmt.Sprintf(`{"user_id":%d}`, hardTarget.Id))}
	hardProof := issueSecurityEnrollmentProof(t, identity, hardOperation, service.VerificationMethodPassword)
	response := adminUserRequest(http.MethodDelete, "/api/user/:id", "", hardProof, identity, common.RoleRootUser, gin.Params{{Key: "id", Value: strconv.Itoa(hardTarget.Id)}}, DeleteUser)
	require.Contains(t, response.Body.String(), `"success":true`)
	_, err = model.GetUserById(hardTarget.Id, true)
	assert.Error(t, err)
	_, err = model.GetOrganizationMember(org.Id, hardTarget.Id)
	assert.ErrorIs(t, err, gorm.ErrRecordNotFound)
	_, err = model.GetTeamMember(team.Id, hardTarget.Id)
	assert.ErrorIs(t, err, gorm.ErrRecordNotFound)
	_, err = model.GetProjectMember(project.Id, hardTarget.Id)
	assert.ErrorIs(t, err, gorm.ErrRecordNotFound)
}
