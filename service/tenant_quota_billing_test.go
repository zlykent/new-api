package service

import (
	"net/http"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type tenantBillingFixture struct {
	org        model.Organization
	team       model.Team
	orgMember  model.OrganizationMember
	teamMember model.TeamMember
}

func setupTenantBillingTest(t *testing.T) {
	t.Helper()
	truncate(t)
	require.NoError(t, model.DB.AutoMigrate(
		&model.Organization{},
		&model.OrganizationMember{},
		&model.Team{},
		&model.TeamMember{},
		&model.Project{},
		&model.ProjectMember{},
		&model.TenantQuotaGrant{},
	))
	t.Cleanup(func() {
		model.DB.Exec("DELETE FROM tenant_quota_grants")
		model.DB.Exec("DELETE FROM project_members")
		model.DB.Exec("DELETE FROM projects")
		model.DB.Exec("DELETE FROM team_members")
		model.DB.Exec("DELETE FROM teams")
		model.DB.Exec("DELETE FROM organization_members")
		model.DB.Exec("DELETE FROM organizations")
	})
}

func seedTenantBillingUser(t *testing.T, username string, walletQuota int) *model.User {
	t.Helper()
	user := &model.User{
		Username: username,
		Password: "password",
		Status:   common.UserStatusEnabled,
		Group:    "default",
		AffCode:  username,
		Quota:    walletQuota,
	}
	require.NoError(t, model.DB.Create(user).Error)
	return user
}

func seedTenantBillingHierarchy(t *testing.T, memberUserId int) tenantBillingFixture {
	t.Helper()
	now := common.GetTimestamp()
	f := tenantBillingFixture{
		org: model.Organization{
			Name:         "tenant-billing-org",
			TenantPolicy: model.TenantPolicy{Status: model.TenantStatusEnabled, MaxBudget: 0},
			CreatedAt:    now,
			UpdatedAt:    now,
		},
	}
	require.NoError(t, model.DB.Create(&f.org).Error)
	// The max_budget column defaults to -1, so persist the finite budget explicitly.
	require.NoError(t, model.DB.Model(&model.Organization{}).Where("id = ?", f.org.Id).Update("max_budget", int64(0)).Error)
	f.org.MaxBudget = 0

	f.team = model.Team{
		OrganizationId:   f.org.Id,
		Name:             "tenant-billing-team",
		TeamMemberBudget: -1,
		TenantPolicy:     model.TenantPolicy{Status: model.TenantStatusEnabled, MaxBudget: -1},
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	require.NoError(t, model.DB.Create(&f.team).Error)

	f.orgMember = model.OrganizationMember{OrganizationId: f.org.Id, UserId: memberUserId, Role: model.OrganizationRoleMember, MaxBudget: -1, CreatedAt: now}
	require.NoError(t, model.DB.Create(&f.orgMember).Error)

	f.teamMember = model.TeamMember{TeamId: f.team.Id, UserId: memberUserId, Role: model.TeamRoleUser, MaxBudgetInTeam: -1, CreatedAt: now}
	require.NoError(t, model.DB.Create(&f.teamMember).Error)
	return f
}

func requireTenantBillingBalance(t *testing.T, targetType string, targetId int, wantQuota, wantOut int64) {
	t.Helper()
	quota, quotaOut, err := model.GetTenantQuotaBalance(targetType, targetId)
	require.NoError(t, err)
	assert.Equal(t, wantQuota, quota, "quota of %s %d", targetType, targetId)
	assert.Equal(t, wantOut, quotaOut, "quota_out of %s %d", targetType, targetId)
}

func TestTenantQuotaFundingPreConsumeSettleAndRefund(t *testing.T) {
	setupTenantBillingTest(t)

	admin := seedTenantBillingUser(t, "tb-funding-admin", 0)
	refundUser := seedTenantBillingUser(t, "tb-funding-refund", 777)
	settleUser := seedTenantBillingUser(t, "tb-funding-settle", 888)
	f := seedTenantBillingHierarchy(t, refundUser.Id)
	settleMember := model.OrganizationMember{OrganizationId: f.org.Id, UserId: settleUser.Id, Role: model.OrganizationRoleMember, MaxBudget: -1, CreatedAt: common.GetTimestamp()}
	require.NoError(t, model.DB.Create(&settleMember).Error)

	_, err := model.TopupTenantQuota(model.TenantQuotaTargetOrganization, f.org.Id, 1000, admin.Id, "")
	require.NoError(t, err)
	_, err = model.AllocateTenantQuota(model.TenantQuotaTargetOrganization, f.org.Id, model.TenantQuotaTargetOrganizationMember, f.orgMember.Id, 500, admin.Id, "")
	require.NoError(t, err)
	_, err = model.AllocateTenantQuota(model.TenantQuotaTargetOrganization, f.org.Id, model.TenantQuotaTargetOrganizationMember, settleMember.Id, 500, admin.Id, "")
	require.NoError(t, err)
	requireTenantBillingBalance(t, model.TenantQuotaTargetOrganization, f.org.Id, 0, 1000)

	t.Run("PreConsumeAndRefund", func(t *testing.T) {
		funding := &TenantQuotaFunding{targetType: model.TenantQuotaTargetOrganizationMember, targetId: f.orgMember.Id}
		require.NoError(t, funding.PreConsume(300))
		assert.Equal(t, 300, funding.consumed)
		requireTenantBillingBalance(t, model.TenantQuotaTargetOrganizationMember, f.orgMember.Id, 200, 300)

		assert.ErrorIs(t, funding.PreConsume(201), ErrInsufficientTenantQuota)
		assert.Equal(t, 300, funding.consumed)
		requireTenantBillingBalance(t, model.TenantQuotaTargetOrganizationMember, f.orgMember.Id, 200, 300)

		require.NoError(t, funding.PreConsume(0))
		require.NoError(t, funding.PreConsume(-10))
		assert.Equal(t, 300, funding.consumed)

		require.NoError(t, funding.Refund())
		assert.Zero(t, funding.consumed)
		requireTenantBillingBalance(t, model.TenantQuotaTargetOrganizationMember, f.orgMember.Id, 500, 0)

		// Repeating a refund after consumed was cleared is a no-op.
		require.NoError(t, funding.Refund())
		requireTenantBillingBalance(t, model.TenantQuotaTargetOrganizationMember, f.orgMember.Id, 500, 0)
	})

	t.Run("SettleDelta", func(t *testing.T) {
		funding := &TenantQuotaFunding{targetType: model.TenantQuotaTargetOrganizationMember, targetId: settleMember.Id}
		require.NoError(t, funding.PreConsume(300))
		requireTenantBillingBalance(t, model.TenantQuotaTargetOrganizationMember, settleMember.Id, 200, 300)

		require.NoError(t, funding.Settle(0, nil))
		require.NoError(t, funding.Settle(50, nil))
		requireTenantBillingBalance(t, model.TenantQuotaTargetOrganizationMember, settleMember.Id, 150, 350)

		require.NoError(t, funding.Settle(-80, nil))
		requireTenantBillingBalance(t, model.TenantQuotaTargetOrganizationMember, settleMember.Id, 230, 270)

		assert.ErrorIs(t, funding.Settle(500, nil), model.ErrTenantQuotaInsufficient)
		requireTenantBillingBalance(t, model.TenantQuotaTargetOrganizationMember, settleMember.Id, 230, 270)
	})

	assert.Equal(t, 777, getUserQuota(t, refundUser.Id))
	assert.Equal(t, 888, getUserQuota(t, settleUser.Id))
}

func TestBillingSessionTenantQuotaBilling(t *testing.T) {
	t.Run("MemberKeyPreConsumeReserveSettle", func(t *testing.T) {
		setupTenantBillingTest(t)

		admin := seedTenantBillingUser(t, "tb-member-admin", 0)
		member := seedTenantBillingUser(t, "tb-member", 10_000)
		const tokenID = 9201
		const tokenKey = "sk-tenant-member-key"
		seedToken(t, tokenID, member.Id, tokenKey, 100_000)

		f := seedTenantBillingHierarchy(t, member.Id)
		_, err := model.TopupTenantQuota(model.TenantQuotaTargetOrganization, f.org.Id, 1000, admin.Id, "")
		require.NoError(t, err)
		_, err = model.AllocateTenantQuota(model.TenantQuotaTargetOrganization, f.org.Id, model.TenantQuotaTargetTeam, f.team.Id, 600, admin.Id, "")
		require.NoError(t, err)
		_, err = model.AllocateTenantQuota(model.TenantQuotaTargetTeam, f.team.Id, model.TenantQuotaTargetTeamMember, f.teamMember.Id, 300, admin.Id, "")
		require.NoError(t, err)

		c := newBillingTestContext(t)
		relayInfo := &relaycommon.RelayInfo{
			RequestId:       "req-tenant-member",
			UserId:          member.Id,
			TokenId:         tokenID,
			TokenKey:        tokenKey,
			OrganizationId:  f.org.Id,
			TeamId:          f.team.Id,
			OriginModelName: "tenant-test-model",
			UserSetting:     dto.UserSetting{BillingPreference: "wallet_first"},
		}

		require.Nil(t, PreConsumeBilling(c, 200, relayInfo))
		require.NotNil(t, relayInfo.Billing)
		assert.Equal(t, BillingSourceTenant, relayInfo.BillingSource)
		assert.Equal(t, 200, relayInfo.FinalPreConsumedQuota)
		assert.Equal(t, model.TenantQuotaTargetTeamMember, relayInfo.TenantQuotaTargetType)
		assert.Equal(t, f.teamMember.Id, relayInfo.TenantQuotaTargetId)
		requireTenantBillingBalance(t, model.TenantQuotaTargetTeamMember, f.teamMember.Id, 100, 200)
		assert.Equal(t, 99_800, getTokenRemainQuota(t, tokenID))
		assert.Equal(t, 200, getTokenUsedQuota(t, tokenID))
		assert.Equal(t, 10_000, getUserQuota(t, member.Id))

		// A retry top-up reserves its delta from the allocated tenant quota as well.
		require.Nil(t, PreConsumeBilling(c, 250, relayInfo))
		assert.Equal(t, 250, relayInfo.FinalPreConsumedQuota)
		requireTenantBillingBalance(t, model.TenantQuotaTargetTeamMember, f.teamMember.Id, 50, 250)
		assert.Equal(t, 99_750, getTokenRemainQuota(t, tokenID))
		assert.Equal(t, 250, getTokenUsedQuota(t, tokenID))
		assert.Equal(t, 10_000, getUserQuota(t, member.Id))

		// Settling below the reservation refunds the difference to the tenant pool and token only.
		require.NoError(t, SettleBilling(c, relayInfo, 180))
		requireTenantBillingBalance(t, model.TenantQuotaTargetTeamMember, f.teamMember.Id, 120, 180)
		assert.Equal(t, 99_820, getTokenRemainQuota(t, tokenID))
		assert.Equal(t, 180, getTokenUsedQuota(t, tokenID))
		assert.Equal(t, 10_000, getUserQuota(t, member.Id))
		assert.False(t, relayInfo.Billing.NeedsRefund())

		// Repeated settlement is a no-op.
		require.NoError(t, SettleBilling(c, relayInfo, 500))
		requireTenantBillingBalance(t, model.TenantQuotaTargetTeamMember, f.teamMember.Id, 120, 180)
		assert.Equal(t, 99_820, getTokenRemainQuota(t, tokenID))
		assert.Equal(t, 180, getTokenUsedQuota(t, tokenID))
		assert.Equal(t, 10_000, getUserQuota(t, member.Id))
		assert.Equal(t, 250, relayInfo.FinalPreConsumedQuota)
	})

	t.Run("InsufficientAndReserveRollback", func(t *testing.T) {
		setupTenantBillingTest(t)

		admin := seedTenantBillingUser(t, "tb-insufficient-admin", 0)
		member := seedTenantBillingUser(t, "tb-insufficient-member", 10_000)
		const tokenID = 9301
		const tokenKey = "sk-tenant-insufficient-key"
		seedToken(t, tokenID, member.Id, tokenKey, 100_000)

		f := seedTenantBillingHierarchy(t, member.Id)
		_, err := model.TopupTenantQuota(model.TenantQuotaTargetOrganization, f.org.Id, 1000, admin.Id, "")
		require.NoError(t, err)
		_, err = model.AllocateTenantQuota(model.TenantQuotaTargetOrganization, f.org.Id, model.TenantQuotaTargetOrganizationMember, f.orgMember.Id, 100, admin.Id, "")
		require.NoError(t, err)

		c := newBillingTestContext(t)
		relayInfo := &relaycommon.RelayInfo{
			RequestId:       "req-tenant-insufficient",
			UserId:          member.Id,
			TokenId:         tokenID,
			TokenKey:        tokenKey,
			OrganizationId:  f.org.Id,
			OriginModelName: "tenant-test-model",
			UserSetting:     dto.UserSetting{BillingPreference: "wallet_first"},
		}

		// The allocated quota is insufficient even though the user's wallet has plenty:
		// the request is rejected and neither wallet nor token is touched.
		apiErr := PreConsumeBilling(c, 150, relayInfo)
		require.NotNil(t, apiErr)
		assert.Equal(t, http.StatusForbidden, apiErr.StatusCode)
		assert.Equal(t, types.ErrorCodeInsufficientUserQuota, apiErr.GetErrorCode())
		assert.NotEmpty(t, apiErr.Error())
		assert.Nil(t, relayInfo.Billing)
		assert.Zero(t, relayInfo.FinalPreConsumedQuota)
		requireTenantBillingBalance(t, model.TenantQuotaTargetOrganizationMember, f.orgMember.Id, 100, 0)
		assert.Equal(t, 100_000, getTokenRemainQuota(t, tokenID))
		assert.Zero(t, getTokenUsedQuota(t, tokenID))
		assert.Equal(t, 10_000, getUserQuota(t, member.Id))

		// A retry whose token cannot cover the delta rolls the tenant reserve back.
		require.Nil(t, PreConsumeBilling(c, 40, relayInfo))
		requireTenantBillingBalance(t, model.TenantQuotaTargetOrganizationMember, f.orgMember.Id, 60, 40)
		require.NoError(t, model.DB.Model(&model.Token{}).Where("id = ?", tokenID).Update("remain_quota", 5).Error)

		apiErr = PreConsumeBilling(c, 80, relayInfo)
		require.NotNil(t, apiErr)
		assert.Equal(t, http.StatusForbidden, apiErr.StatusCode)
		assert.Equal(t, types.ErrorCodePreConsumeTokenQuotaFailed, apiErr.GetErrorCode())
		assert.Equal(t, 40, relayInfo.FinalPreConsumedQuota)
		assert.Equal(t, 40, relayInfo.Billing.GetPreConsumedQuota())
		requireTenantBillingBalance(t, model.TenantQuotaTargetOrganizationMember, f.orgMember.Id, 60, 40)
		assert.Equal(t, 5, getTokenRemainQuota(t, tokenID))
		assert.Equal(t, 40, getTokenUsedQuota(t, tokenID))
		assert.Equal(t, 10_000, getUserQuota(t, member.Id))
	})

	t.Run("RefundRestoresAllocatedQuota", func(t *testing.T) {
		setupTenantBillingTest(t)

		admin := seedTenantBillingUser(t, "tb-refund-admin", 0)
		member := seedTenantBillingUser(t, "tb-refund-member", 10_000)
		const tokenID = 9401
		const tokenKey = "sk-tenant-refund-key"
		seedToken(t, tokenID, member.Id, tokenKey, 100_000)

		f := seedTenantBillingHierarchy(t, member.Id)
		_, err := model.TopupTenantQuota(model.TenantQuotaTargetOrganization, f.org.Id, 1000, admin.Id, "")
		require.NoError(t, err)
		_, err = model.AllocateTenantQuota(model.TenantQuotaTargetOrganization, f.org.Id, model.TenantQuotaTargetOrganizationMember, f.orgMember.Id, 500, admin.Id, "")
		require.NoError(t, err)

		c := newBillingTestContext(t)
		relayInfo := &relaycommon.RelayInfo{
			RequestId:       "req-tenant-refund",
			UserId:          member.Id,
			TokenId:         tokenID,
			TokenKey:        tokenKey,
			OrganizationId:  f.org.Id,
			OriginModelName: "tenant-test-model",
		}

		require.Nil(t, PreConsumeBilling(c, 300, relayInfo))
		requireTenantBillingBalance(t, model.TenantQuotaTargetOrganizationMember, f.orgMember.Id, 200, 300)
		assert.True(t, relayInfo.Billing.NeedsRefund())

		refundDone := make(chan struct{}, 1)
		const callbackName = "tenant_refund_completed"
		require.NoError(t, model.DB.Callback().Update().After("gorm:commit_or_rollback_transaction").Register(callbackName, func(tx *gorm.DB) {
			if tx.Statement.Table == "tokens" && tx.Error == nil {
				select {
				case refundDone <- struct{}{}:
				default:
				}
			}
		}))
		t.Cleanup(func() { require.NoError(t, model.DB.Callback().Update().Remove(callbackName)) })

		// The second Refund call must be a no-op; the first runs asynchronously.
		relayInfo.Billing.Refund(c)
		relayInfo.Billing.Refund(c)
		select {
		case <-refundDone:
		case <-time.After(5 * time.Second):
			t.Fatal("tenant refund did not finish")
		}

		assert.False(t, relayInfo.Billing.NeedsRefund())
		requireTenantBillingBalance(t, model.TenantQuotaTargetOrganizationMember, f.orgMember.Id, 500, 0)
		assert.Equal(t, 100_000, getTokenRemainQuota(t, tokenID))
		assert.Zero(t, getTokenUsedQuota(t, tokenID))
		assert.Equal(t, 10_000, getUserQuota(t, member.Id))

		// A tenant-funded session without token consumption (e.g. playground)
		// must still report the refundable pre-consumed tenant quota.
		tenantOnlySession := &BillingSession{
			relayInfo: &relaycommon.RelayInfo{UserId: member.Id, IsPlayground: true},
			funding:   &TenantQuotaFunding{targetType: model.TenantQuotaTargetOrganizationMember, targetId: f.orgMember.Id, consumed: 100},
		}
		assert.True(t, tenantOnlySession.NeedsRefund())
	})

	t.Run("RealtimeChargedQuotaSettlesTenantPoolAndToken", func(t *testing.T) {
		setupTenantBillingTest(t)

		admin := seedTenantBillingUser(t, "tb-realtime-admin", 0)
		member := seedTenantBillingUser(t, "tb-realtime-member", 10_000)
		const tokenID = 9601
		const tokenKey = "sk-tenant-realtime-key"
		seedToken(t, tokenID, member.Id, tokenKey, 100_000)

		f := seedTenantBillingHierarchy(t, member.Id)
		_, err := model.TopupTenantQuota(model.TenantQuotaTargetOrganization, f.org.Id, 1000, admin.Id, "")
		require.NoError(t, err)
		_, err = model.AllocateTenantQuota(model.TenantQuotaTargetOrganization, f.org.Id, model.TenantQuotaTargetOrganizationMember, f.orgMember.Id, 500, admin.Id, "")
		require.NoError(t, err)

		c := newBillingTestContext(t)
		relayInfo := &relaycommon.RelayInfo{
			RequestId:       "req-tenant-realtime",
			UserId:          member.Id,
			TokenId:         tokenID,
			TokenKey:        tokenKey,
			OrganizationId:  f.org.Id,
			OriginModelName: "tenant-test-model",
		}
		require.Nil(t, PreConsumeBilling(c, 200, relayInfo))

		// PreWssConsumeQuota charges each confirmed realtime response through
		// PostConsumeQuota and counts it towards the session's pre-consumed quota.
		require.NoError(t, PostConsumeQuota(relayInfo, 50, 0, false))
		relayInfo.RealtimeChargedQuota += 50
		relayInfo.FinalPreConsumedQuota += 50
		requireTenantBillingBalance(t, model.TenantQuotaTargetOrganizationMember, f.orgMember.Id, 250, 250)
		assert.Equal(t, 99_750, getTokenRemainQuota(t, tokenID))

		require.NoError(t, SettleBilling(c, relayInfo, 180))
		requireTenantBillingBalance(t, model.TenantQuotaTargetOrganizationMember, f.orgMember.Id, 320, 180)
		assert.Equal(t, 99_820, getTokenRemainQuota(t, tokenID))
		assert.Equal(t, 180, getTokenUsedQuota(t, tokenID))
		assert.Equal(t, 10_000, getUserQuota(t, member.Id))
	})

	t.Run("ServiceAccountOrganizationKey", func(t *testing.T) {
		setupTenantBillingTest(t)

		admin := seedTenantBillingUser(t, "tb-sa-admin", 500)
		const tokenID = 9501
		const tokenKey = "sk-tenant-sa-key"
		seedToken(t, tokenID, 0, tokenKey, 100_000)

		f := seedTenantBillingHierarchy(t, admin.Id)
		_, err := model.TopupTenantQuota(model.TenantQuotaTargetOrganization, f.org.Id, 1000, admin.Id, "")
		require.NoError(t, err)

		c := newBillingTestContext(t)
		relayInfo := &relaycommon.RelayInfo{
			RequestId:        "req-tenant-sa",
			TokenId:          tokenID,
			TokenKey:         tokenKey,
			IsServiceAccount: true,
			OrganizationId:   f.org.Id,
			OriginModelName:  "tenant-test-model",
		}

		require.Nil(t, PreConsumeBilling(c, 300, relayInfo))
		require.NotNil(t, relayInfo.Billing)
		assert.Equal(t, BillingSourceTenant, relayInfo.BillingSource)
		assert.Equal(t, model.TenantQuotaTargetOrganization, relayInfo.TenantQuotaTargetType)
		assert.Equal(t, f.org.Id, relayInfo.TenantQuotaTargetId)
		requireTenantBillingBalance(t, model.TenantQuotaTargetOrganization, f.org.Id, 700, 300)
		assert.Equal(t, 99_700, getTokenRemainQuota(t, tokenID))
		assert.Equal(t, 300, getTokenUsedQuota(t, tokenID))
		require.NoError(t, SettleBilling(c, relayInfo, 300))
		requireTenantBillingBalance(t, model.TenantQuotaTargetOrganization, f.org.Id, 700, 300)

		exhausted := &relaycommon.RelayInfo{
			RequestId:        "req-tenant-sa-exhausted",
			TokenId:          tokenID,
			TokenKey:         tokenKey,
			IsServiceAccount: true,
			OrganizationId:   f.org.Id,
			OriginModelName:  "tenant-test-model",
		}
		apiErr := PreConsumeBilling(c, 800, exhausted)
		require.NotNil(t, apiErr)
		assert.Equal(t, http.StatusForbidden, apiErr.StatusCode)
		assert.Equal(t, types.ErrorCodeInsufficientUserQuota, apiErr.GetErrorCode())
		assert.Nil(t, exhausted.Billing)
		requireTenantBillingBalance(t, model.TenantQuotaTargetOrganization, f.org.Id, 700, 300)
		assert.Equal(t, 99_700, getTokenRemainQuota(t, tokenID))
		assert.Equal(t, 300, getTokenUsedQuota(t, tokenID))
		assert.Equal(t, 500, getUserQuota(t, admin.Id))
	})

	t.Run("UnlimitedOrganizationAllocatesWithoutTopup", func(t *testing.T) {
		setupTenantBillingTest(t)

		admin := seedTenantBillingUser(t, "tb-unlimited-org-admin", 0)
		member := seedTenantBillingUser(t, "tb-unlimited-org-member", 10_000)
		const tokenID = 9701
		const tokenKey = "sk-tenant-unlimited-org-key"
		seedToken(t, tokenID, member.Id, tokenKey, 100_000)

		f := seedTenantBillingHierarchy(t, member.Id)
		require.NoError(t, model.DB.Model(&model.Organization{}).Where("id = ?", f.org.Id).Update("max_budget", int64(-1)).Error)

		// An unlimited organization allocates quota without any top-up and overdraws its pool.
		_, err := model.AllocateTenantQuota(model.TenantQuotaTargetOrganization, f.org.Id, model.TenantQuotaTargetTeam, f.team.Id, 600, admin.Id, "")
		require.NoError(t, err)
		requireTenantBillingBalance(t, model.TenantQuotaTargetOrganization, f.org.Id, -600, 600)
		_, err = model.AllocateTenantQuota(model.TenantQuotaTargetTeam, f.team.Id, model.TenantQuotaTargetTeamMember, f.teamMember.Id, 300, admin.Id, "")
		require.NoError(t, err)
		requireTenantBillingBalance(t, model.TenantQuotaTargetTeam, f.team.Id, 300, 300)

		c := newBillingTestContext(t)
		memberInfo := &relaycommon.RelayInfo{
			RequestId:       "req-tenant-unlimited-member",
			UserId:          member.Id,
			TokenId:         tokenID,
			TokenKey:        tokenKey,
			OrganizationId:  f.org.Id,
			TeamId:          f.team.Id,
			OriginModelName: "tenant-test-model",
			UserSetting:     dto.UserSetting{BillingPreference: "wallet_first"},
		}
		require.Nil(t, PreConsumeBilling(c, 200, memberInfo))
		assert.Equal(t, BillingSourceTenant, memberInfo.BillingSource)
		assert.Equal(t, model.TenantQuotaTargetTeamMember, memberInfo.TenantQuotaTargetType)
		assert.Equal(t, f.teamMember.Id, memberInfo.TenantQuotaTargetId)
		requireTenantBillingBalance(t, model.TenantQuotaTargetTeamMember, f.teamMember.Id, 100, 200)
		assert.Equal(t, 99_800, getTokenRemainQuota(t, tokenID))
		assert.Equal(t, 200, getTokenUsedQuota(t, tokenID))
		assert.Equal(t, 10_000, getUserQuota(t, member.Id))

		// The unlimited organization itself can overdraw when a service account key pays from it.
		orgInfo := &relaycommon.RelayInfo{
			RequestId:        "req-tenant-unlimited-org",
			TokenId:          tokenID,
			TokenKey:         tokenKey,
			IsServiceAccount: true,
			OrganizationId:   f.org.Id,
			OriginModelName:  "tenant-test-model",
		}
		require.Nil(t, PreConsumeBilling(c, 700, orgInfo))
		assert.Equal(t, BillingSourceTenant, orgInfo.BillingSource)
		assert.Equal(t, model.TenantQuotaTargetOrganization, orgInfo.TenantQuotaTargetType)
		assert.Equal(t, f.org.Id, orgInfo.TenantQuotaTargetId)
		requireTenantBillingBalance(t, model.TenantQuotaTargetOrganization, f.org.Id, -1300, 1300)
		assert.Equal(t, 99_100, getTokenRemainQuota(t, tokenID))
		assert.Equal(t, 900, getTokenUsedQuota(t, tokenID))
		assert.Equal(t, 10_000, getUserQuota(t, member.Id))
	})

	t.Run("UnlimitedMemberDrawsFromContainerBudget", func(t *testing.T) {
		setupTenantBillingTest(t)

		admin := seedTenantBillingUser(t, "tb-container-admin", 0)
		member := seedTenantBillingUser(t, "tb-container-member", 10_000)
		const tokenID = 9801
		const tokenKey = "sk-tenant-container-key"
		seedToken(t, tokenID, member.Id, tokenKey, 100_000)

		f := seedTenantBillingHierarchy(t, member.Id)
		_, err := model.TopupTenantQuota(model.TenantQuotaTargetOrganization, f.org.Id, 500, admin.Id, "")
		require.NoError(t, err)
		_, err = model.AllocateTenantQuota(model.TenantQuotaTargetOrganization, f.org.Id, model.TenantQuotaTargetTeam, f.team.Id, 200, admin.Id, "")
		require.NoError(t, err)

		now := common.GetTimestamp()
		project := model.Project{
			TeamId:       f.team.Id,
			Name:         "tenant-billing-project",
			TenantPolicy: model.TenantPolicy{Status: model.TenantStatusEnabled, MaxBudget: -1},
			CreatedAt:    now,
			UpdatedAt:    now,
		}
		require.NoError(t, model.DB.Create(&project).Error)
		projectMember := model.ProjectMember{ProjectId: project.Id, UserId: member.Id, Role: model.ProjectRoleMember, MaxBudget: -1, CreatedAt: now}
		require.NoError(t, model.DB.Create(&projectMember).Error)
		_, err = model.AllocateTenantQuota(model.TenantQuotaTargetTeam, f.team.Id, model.TenantQuotaTargetProject, project.Id, 100, admin.Id, "")
		require.NoError(t, err)
		requireTenantBillingBalance(t, model.TenantQuotaTargetTeam, f.team.Id, 100, 100)
		requireTenantBillingBalance(t, model.TenantQuotaTargetProject, project.Id, 100, 0)

		c := newBillingTestContext(t)
		// The unlimited project member defers to the project pool.
		projectInfo := &relaycommon.RelayInfo{
			RequestId:       "req-tenant-container-project",
			UserId:          member.Id,
			TokenId:         tokenID,
			TokenKey:        tokenKey,
			OrganizationId:  f.org.Id,
			TeamId:          f.team.Id,
			ProjectId:       project.Id,
			OriginModelName: "tenant-test-model",
		}
		require.Nil(t, PreConsumeBilling(c, 80, projectInfo))
		assert.Equal(t, model.TenantQuotaTargetProject, projectInfo.TenantQuotaTargetType)
		assert.Equal(t, project.Id, projectInfo.TenantQuotaTargetId)
		requireTenantBillingBalance(t, model.TenantQuotaTargetProject, project.Id, 20, 80)
		requireTenantBillingBalance(t, model.TenantQuotaTargetProjectMember, projectMember.Id, 0, 0)
		assert.Equal(t, 99_920, getTokenRemainQuota(t, tokenID))
		assert.Equal(t, 80, getTokenUsedQuota(t, tokenID))
		assert.Equal(t, 10_000, getUserQuota(t, member.Id))

		// A retry beyond the project pool fails and rolls the token reserve back.
		apiErr := PreConsumeBilling(c, 150, projectInfo)
		require.NotNil(t, apiErr)
		assert.Equal(t, http.StatusForbidden, apiErr.StatusCode)
		assert.Equal(t, types.ErrorCodeInsufficientUserQuota, apiErr.GetErrorCode())
		requireTenantBillingBalance(t, model.TenantQuotaTargetProject, project.Id, 20, 80)
		assert.Equal(t, 99_920, getTokenRemainQuota(t, tokenID))
		assert.Equal(t, 80, getTokenUsedQuota(t, tokenID))
		assert.Equal(t, 10_000, getUserQuota(t, member.Id))

		// The unlimited team member defers to the team pool.
		teamInfo := &relaycommon.RelayInfo{
			RequestId:       "req-tenant-container-team",
			UserId:          member.Id,
			TokenId:         tokenID,
			TokenKey:        tokenKey,
			OrganizationId:  f.org.Id,
			TeamId:          f.team.Id,
			OriginModelName: "tenant-test-model",
		}
		require.Nil(t, PreConsumeBilling(c, 50, teamInfo))
		assert.Equal(t, model.TenantQuotaTargetTeam, teamInfo.TenantQuotaTargetType)
		assert.Equal(t, f.team.Id, teamInfo.TenantQuotaTargetId)
		requireTenantBillingBalance(t, model.TenantQuotaTargetTeam, f.team.Id, 50, 150)
		assert.Equal(t, 99_870, getTokenRemainQuota(t, tokenID))
		assert.Equal(t, 130, getTokenUsedQuota(t, tokenID))
		assert.Equal(t, 10_000, getUserQuota(t, member.Id))

		// Once the team member receives its own allocation, it pays from that balance.
		_, err = model.AllocateTenantQuota(model.TenantQuotaTargetTeam, f.team.Id, model.TenantQuotaTargetTeamMember, f.teamMember.Id, 50, admin.Id, "")
		require.NoError(t, err)
		requireTenantBillingBalance(t, model.TenantQuotaTargetTeam, f.team.Id, 0, 200)
		memberInfo := &relaycommon.RelayInfo{
			RequestId:       "req-tenant-container-team-member",
			UserId:          member.Id,
			TokenId:         tokenID,
			TokenKey:        tokenKey,
			OrganizationId:  f.org.Id,
			TeamId:          f.team.Id,
			OriginModelName: "tenant-test-model",
		}
		require.Nil(t, PreConsumeBilling(c, 30, memberInfo))
		assert.Equal(t, model.TenantQuotaTargetTeamMember, memberInfo.TenantQuotaTargetType)
		assert.Equal(t, f.teamMember.Id, memberInfo.TenantQuotaTargetId)
		requireTenantBillingBalance(t, model.TenantQuotaTargetTeamMember, f.teamMember.Id, 20, 30)
		requireTenantBillingBalance(t, model.TenantQuotaTargetTeam, f.team.Id, 0, 200)
		assert.Equal(t, 99_840, getTokenRemainQuota(t, tokenID))
		assert.Equal(t, 160, getTokenUsedQuota(t, tokenID))
		assert.Equal(t, 10_000, getUserQuota(t, member.Id))
	})
}
