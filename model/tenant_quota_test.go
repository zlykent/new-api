package model

import (
	"fmt"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type tenantQuotaFixture struct {
	org, otherOrg               Organization
	orgAdmin, orgMember         OrganizationMember
	otherOrgMember              OrganizationMember
	team, otherTeam             Team
	teamAdmin, teamMember       TeamMember
	project, otherProject       Project
	projectMember               ProjectMember
	orgAdminUser, orgMemberUser *User
	teamAdminUser, teamUser     *User
	outsider                    *User
}

func setupTenantQuotaModelTest(t *testing.T) *gorm.DB {
	t.Helper()

	common.SetDatabaseTypes(common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)
	dsn := fmt.Sprintf("file:%s?mode=memory&cache=shared", strings.ReplaceAll(t.Name(), "/", "_"))
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	previousDB := DB
	previousLogDB := LOG_DB
	DB = db
	LOG_DB = db
	t.Cleanup(func() {
		DB = previousDB
		LOG_DB = previousLogDB
		_ = sqlDB.Close()
	})
	require.NoError(t, db.AutoMigrate(
		&User{},
		&Organization{},
		&OrganizationMember{},
		&Team{},
		&TeamMember{},
		&Project{},
		&ProjectMember{},
		&TenantQuotaGrant{},
	))
	return db
}

func seedTenantQuotaHierarchy(t *testing.T, db *gorm.DB) *tenantQuotaFixture {
	t.Helper()

	seedUser := func(username string) *User {
		user := &User{
			Username: username,
			Password: "password",
			Status:   common.UserStatusEnabled,
			Group:    "default",
			AffCode:  username,
			Quota:    1000,
		}
		require.NoError(t, db.Create(user).Error)
		return user
	}
	f := &tenantQuotaFixture{
		orgAdminUser:  seedUser("tq-org-admin"),
		orgMemberUser: seedUser("tq-org-member"),
		teamAdminUser: seedUser("tq-team-admin"),
		teamUser:      seedUser("tq-team-user"),
		outsider:      seedUser("tq-outsider"),
	}
	now := common.GetTimestamp()

	f.org = Organization{Name: "tq-org", TenantPolicy: TenantPolicy{Status: TenantStatusEnabled, MaxBudget: -1}, CreatedAt: now, UpdatedAt: now}
	require.NoError(t, db.Create(&f.org).Error)
	f.otherOrg = Organization{Name: "tq-other-org", TenantPolicy: TenantPolicy{Status: TenantStatusEnabled, MaxBudget: -1}, CreatedAt: now, UpdatedAt: now}
	require.NoError(t, db.Create(&f.otherOrg).Error)

	f.orgAdmin = OrganizationMember{OrganizationId: f.org.Id, UserId: f.orgAdminUser.Id, Role: OrganizationRoleAdmin, MaxBudget: -1, CreatedAt: now}
	require.NoError(t, db.Create(&f.orgAdmin).Error)
	f.orgMember = OrganizationMember{OrganizationId: f.org.Id, UserId: f.orgMemberUser.Id, Role: OrganizationRoleMember, MaxBudget: -1, CreatedAt: now}
	require.NoError(t, db.Create(&f.orgMember).Error)
	f.otherOrgMember = OrganizationMember{OrganizationId: f.otherOrg.Id, UserId: f.teamUser.Id, Role: OrganizationRoleMember, MaxBudget: -1, CreatedAt: now}
	require.NoError(t, db.Create(&f.otherOrgMember).Error)

	f.team = Team{OrganizationId: f.org.Id, Name: "tq-team", TeamMemberBudget: -1, TenantPolicy: TenantPolicy{Status: TenantStatusEnabled, MaxBudget: -1}, CreatedAt: now, UpdatedAt: now}
	require.NoError(t, db.Create(&f.team).Error)
	f.otherTeam = Team{OrganizationId: f.otherOrg.Id, Name: "tq-other-team", TeamMemberBudget: -1, TenantPolicy: TenantPolicy{Status: TenantStatusEnabled, MaxBudget: -1}, CreatedAt: now, UpdatedAt: now}
	require.NoError(t, db.Create(&f.otherTeam).Error)

	f.teamAdmin = TeamMember{TeamId: f.team.Id, UserId: f.orgAdminUser.Id, Role: TeamRoleAdmin, MaxBudgetInTeam: -1, CreatedAt: now}
	require.NoError(t, db.Create(&f.teamAdmin).Error)
	f.teamMember = TeamMember{TeamId: f.team.Id, UserId: f.orgMemberUser.Id, Role: TeamRoleUser, MaxBudgetInTeam: -1, CreatedAt: now}
	require.NoError(t, db.Create(&f.teamMember).Error)

	f.project = Project{TeamId: f.team.Id, Name: "tq-project", TenantPolicy: TenantPolicy{Status: TenantStatusEnabled, MaxBudget: -1}, CreatedAt: now, UpdatedAt: now}
	require.NoError(t, db.Create(&f.project).Error)
	f.otherProject = Project{TeamId: f.otherTeam.Id, Name: "tq-other-project", TenantPolicy: TenantPolicy{Status: TenantStatusEnabled, MaxBudget: -1}, CreatedAt: now, UpdatedAt: now}
	require.NoError(t, db.Create(&f.otherProject).Error)

	f.projectMember = ProjectMember{ProjectId: f.project.Id, UserId: f.orgMemberUser.Id, Role: ProjectRoleMember, MaxBudget: -1, CreatedAt: now}
	require.NoError(t, db.Create(&f.projectMember).Error)
	return f
}

func requireTenantQuotaBalanceValues(t *testing.T, targetType string, targetId int, wantQuota, wantOut int64) {
	t.Helper()
	quota, quotaOut, err := GetTenantQuotaBalance(targetType, targetId)
	require.NoError(t, err)
	assert.Equal(t, wantQuota, quota, "quota of %s %d", targetType, targetId)
	assert.Equal(t, wantOut, quotaOut, "quota_out of %s %d", targetType, targetId)
}

func snapshotUserQuotas(t *testing.T, db *gorm.DB) map[int]int {
	t.Helper()
	var users []User
	require.NoError(t, db.Select("id", "quota").Find(&users).Error)
	result := make(map[int]int, len(users))
	for _, user := range users {
		result[user.Id] = user.Quota
	}
	return result
}

func TestTenantQuotaAllocationAndReclaimLifecycle(t *testing.T) {
	db := setupTenantQuotaModelTest(t)
	f := seedTenantQuotaHierarchy(t, db)
	// Keep the organization budget finite so allocations cannot overdraw.
	require.NoError(t, db.Model(&Organization{}).Where("id = ?", f.org.Id).Update("max_budget", int64(0)).Error)
	f.org.MaxBudget = 0
	walletBefore := snapshotUserQuotas(t, db)

	_, err := TopupTenantQuota(TenantQuotaTargetOrganization, f.org.Id, 1000, f.orgAdminUser.Id, "initial")
	require.NoError(t, err)
	requireTenantQuotaBalanceValues(t, TenantQuotaTargetOrganization, f.org.Id, 1000, 0)

	_, err = AllocateTenantQuota(TenantQuotaTargetOrganization, f.org.Id, TenantQuotaTargetTeam, f.team.Id, 400, f.orgAdminUser.Id, "")
	require.NoError(t, err)
	requireTenantQuotaBalanceValues(t, TenantQuotaTargetOrganization, f.org.Id, 600, 400)
	requireTenantQuotaBalanceValues(t, TenantQuotaTargetTeam, f.team.Id, 400, 0)

	_, err = AllocateTenantQuota(TenantQuotaTargetTeam, f.team.Id, TenantQuotaTargetProject, f.project.Id, 150, f.orgAdminUser.Id, "")
	require.NoError(t, err)
	requireTenantQuotaBalanceValues(t, TenantQuotaTargetTeam, f.team.Id, 250, 150)
	requireTenantQuotaBalanceValues(t, TenantQuotaTargetProject, f.project.Id, 150, 0)

	_, err = AllocateTenantQuota(TenantQuotaTargetProject, f.project.Id, TenantQuotaTargetProjectMember, f.projectMember.Id, 50, f.orgAdminUser.Id, "")
	require.NoError(t, err)
	requireTenantQuotaBalanceValues(t, TenantQuotaTargetProject, f.project.Id, 100, 50)
	requireTenantQuotaBalanceValues(t, TenantQuotaTargetProjectMember, f.projectMember.Id, 50, 0)

	_, err = AllocateTenantQuota(TenantQuotaTargetOrganization, f.org.Id, TenantQuotaTargetOrganizationMember, f.orgMember.Id, 100, f.orgAdminUser.Id, "")
	require.NoError(t, err)
	requireTenantQuotaBalanceValues(t, TenantQuotaTargetOrganization, f.org.Id, 500, 500)
	requireTenantQuotaBalanceValues(t, TenantQuotaTargetOrganizationMember, f.orgMember.Id, 100, 0)

	_, err = AllocateTenantQuota(TenantQuotaTargetTeam, f.team.Id, TenantQuotaTargetTeamMember, f.teamMember.Id, 70, f.orgAdminUser.Id, "")
	require.NoError(t, err)
	requireTenantQuotaBalanceValues(t, TenantQuotaTargetTeam, f.team.Id, 180, 220)
	requireTenantQuotaBalanceValues(t, TenantQuotaTargetTeamMember, f.teamMember.Id, 70, 0)

	t.Run("AllocationBoundaries", func(t *testing.T) {
		_, err := AllocateTenantQuota(TenantQuotaTargetOrganization, f.org.Id, TenantQuotaTargetTeam, f.team.Id, 501, f.orgAdminUser.Id, "")
		assert.ErrorIs(t, err, ErrTenantQuotaInsufficient)
		requireTenantQuotaBalanceValues(t, TenantQuotaTargetOrganization, f.org.Id, 500, 500)
		requireTenantQuotaBalanceValues(t, TenantQuotaTargetTeam, f.team.Id, 180, 220)

		_, err = AllocateTenantQuota(TenantQuotaTargetOrganization, f.org.Id, TenantQuotaTargetProject, f.project.Id, 10, f.orgAdminUser.Id, "")
		assert.ErrorIs(t, err, ErrTenantQuotaInvalidAllocation)

		_, err = AllocateTenantQuota(TenantQuotaTargetOrganization, f.org.Id, TenantQuotaTargetTeam, f.otherTeam.Id, 10, f.orgAdminUser.Id, "")
		assert.ErrorIs(t, err, ErrTenantQuotaInvalidAllocation)

		_, err = AllocateTenantQuota(TenantQuotaTargetOrganization, f.org.Id, TenantQuotaTargetOrganizationMember, f.otherOrgMember.Id, 10, f.orgAdminUser.Id, "")
		assert.ErrorIs(t, err, ErrTenantQuotaInvalidAllocation)

		_, err = AllocateTenantQuota(TenantQuotaTargetTeam, f.team.Id, TenantQuotaTargetProject, f.otherProject.Id, 10, f.orgAdminUser.Id, "")
		assert.ErrorIs(t, err, ErrTenantQuotaInvalidAllocation)

		_, err = AllocateTenantQuota(TenantQuotaTargetOrganization, f.org.Id, TenantQuotaTargetTeam, 999999, 10, f.orgAdminUser.Id, "")
		assert.ErrorIs(t, err, ErrTenantQuotaAccountNotFound)

		_, err = AllocateTenantQuota(TenantQuotaTargetOrganization, f.org.Id, TenantQuotaTargetTeam, f.team.Id, 0, f.orgAdminUser.Id, "")
		assert.ErrorIs(t, err, ErrTenantQuotaInvalidAmount)

		_, err = AllocateTenantQuota(TenantQuotaTargetTeamMember, f.teamMember.Id, TenantQuotaTargetProjectMember, f.projectMember.Id, 10, f.orgAdminUser.Id, "")
		assert.ErrorIs(t, err, ErrTenantQuotaInvalidSource)
	})

	t.Run("ReclaimBoundaries", func(t *testing.T) {
		// Reclaim requires a direct child target of the source pool.
		_, err := ReclaimTenantQuota(TenantQuotaTargetOrganization, f.org.Id, TenantQuotaTargetProject, f.project.Id, 10, f.orgAdminUser.Id, "")
		assert.ErrorIs(t, err, ErrTenantQuotaInvalidAllocation)
		_, err = ReclaimTenantQuota(TenantQuotaTargetOrganization, f.org.Id, "unknown", 1, 10, f.orgAdminUser.Id, "")
		assert.ErrorIs(t, err, ErrTenantQuotaInvalidTarget)
		_, err = ReclaimTenantQuota(TenantQuotaTargetOrganization, f.org.Id, TenantQuotaTargetTeam, 0, 10, f.orgAdminUser.Id, "")
		assert.ErrorIs(t, err, ErrTenantQuotaAccountNotFound)
		_, err = ReclaimTenantQuota(TenantQuotaTargetTeamMember, f.teamMember.Id, TenantQuotaTargetProjectMember, f.projectMember.Id, 10, f.orgAdminUser.Id, "")
		assert.ErrorIs(t, err, ErrTenantQuotaInvalidSource)
		_, err = ReclaimTenantQuota(TenantQuotaTargetOrganization, f.org.Id, TenantQuotaTargetTeam, f.team.Id, 0, f.orgAdminUser.Id, "")
		assert.ErrorIs(t, err, ErrTenantQuotaInvalidAmount)

		// A child with no allocation from this pool cannot be reclaimed.
		_, err = ReclaimTenantQuota(TenantQuotaTargetTeam, f.team.Id, TenantQuotaTargetTeamMember, f.teamAdmin.Id, 10, f.orgAdminUser.Id, "")
		assert.ErrorIs(t, err, ErrTenantQuotaReclaimExceedsLimit)

		// Reclaim cannot exceed the allocated amount.
		_, err = ReclaimTenantQuota(TenantQuotaTargetProject, f.project.Id, TenantQuotaTargetProjectMember, f.projectMember.Id, 51, f.orgAdminUser.Id, "")
		assert.ErrorIs(t, err, ErrTenantQuotaReclaimExceedsLimit)
		requireTenantQuotaBalanceValues(t, TenantQuotaTargetProject, f.project.Id, 100, 50)
		requireTenantQuotaBalanceValues(t, TenantQuotaTargetProjectMember, f.projectMember.Id, 50, 0)

		// Consumption draws from the shared pool; reclaim is bounded by the quota
		// still available on the child.
		reserved, err := TryReserveTenantQuota(TenantQuotaTargetProjectMember, f.projectMember.Id, 20)
		require.NoError(t, err)
		require.True(t, reserved)
		requireTenantQuotaBalanceValues(t, TenantQuotaTargetProjectMember, f.projectMember.Id, 30, 20)

		_, err = ReclaimTenantQuota(TenantQuotaTargetProject, f.project.Id, TenantQuotaTargetProjectMember, f.projectMember.Id, 31, f.orgAdminUser.Id, "")
		assert.ErrorIs(t, err, ErrTenantQuotaReclaimExceedsLimit)
		reclaimed, err := ReclaimTenantQuota(TenantQuotaTargetProject, f.project.Id, TenantQuotaTargetProjectMember, f.projectMember.Id, 30, f.orgAdminUser.Id, "recall")
		require.NoError(t, err)
		assert.Equal(t, TenantQuotaGrantKindReclaim, reclaimed.Kind)
		assert.Equal(t, TenantQuotaTargetProject, reclaimed.SourceType)
		assert.Equal(t, f.project.Id, reclaimed.SourceId)
		assert.Equal(t, TenantQuotaTargetProjectMember, reclaimed.TargetType)
		assert.Equal(t, f.projectMember.Id, reclaimed.TargetId)
		assert.Equal(t, int64(30), reclaimed.Amount)
		assert.Equal(t, "recall", reclaimed.Remark)
		requireTenantQuotaBalanceValues(t, TenantQuotaTargetProjectMember, f.projectMember.Id, 0, 20)
		requireTenantQuotaBalanceValues(t, TenantQuotaTargetProject, f.project.Id, 130, 20)

		_, err = ReclaimTenantQuota(TenantQuotaTargetProject, f.project.Id, TenantQuotaTargetProjectMember, f.projectMember.Id, 1, f.orgAdminUser.Id, "")
		assert.ErrorIs(t, err, ErrTenantQuotaReclaimExceedsLimit)

		partial, err := ReclaimTenantQuota(TenantQuotaTargetOrganization, f.org.Id, TenantQuotaTargetOrganizationMember, f.orgMember.Id, 40, f.orgAdminUser.Id, "")
		require.NoError(t, err)
		assert.Equal(t, TenantQuotaGrantKindReclaim, partial.Kind)
		assert.Equal(t, int64(40), partial.Amount)
		requireTenantQuotaBalanceValues(t, TenantQuotaTargetOrganizationMember, f.orgMember.Id, 60, 0)
		requireTenantQuotaBalanceValues(t, TenantQuotaTargetOrganization, f.org.Id, 540, 460)

		back, err := ReclaimTenantQuota(TenantQuotaTargetTeam, f.team.Id, TenantQuotaTargetTeamMember, f.teamMember.Id, 70, f.orgAdminUser.Id, "")
		require.NoError(t, err)
		assert.Equal(t, TenantQuotaGrantKindReclaim, back.Kind)
		assert.Equal(t, int64(70), back.Amount)
		requireTenantQuotaBalanceValues(t, TenantQuotaTargetTeamMember, f.teamMember.Id, 0, 0)
		requireTenantQuotaBalanceValues(t, TenantQuotaTargetTeam, f.team.Id, 250, 150)

		// A top-up raises the child's available balance but not the net quota
		// allocated from the parent, so reclaim stays bounded by that net amount.
		_, err = TopupTenantQuota(TenantQuotaTargetProject, f.project.Id, 200, f.orgAdminUser.Id, "project topup")
		require.NoError(t, err)
		requireTenantQuotaBalanceValues(t, TenantQuotaTargetProject, f.project.Id, 330, 20)
		_, err = ReclaimTenantQuota(TenantQuotaTargetTeam, f.team.Id, TenantQuotaTargetProject, f.project.Id, 151, f.orgAdminUser.Id, "")
		assert.ErrorIs(t, err, ErrTenantQuotaReclaimExceedsLimit)
		teamReclaim, err := ReclaimTenantQuota(TenantQuotaTargetTeam, f.team.Id, TenantQuotaTargetProject, f.project.Id, 150, f.orgAdminUser.Id, "")
		require.NoError(t, err)
		assert.Equal(t, TenantQuotaGrantKindReclaim, teamReclaim.Kind)
		assert.Equal(t, int64(150), teamReclaim.Amount)
		requireTenantQuotaBalanceValues(t, TenantQuotaTargetProject, f.project.Id, 180, 20)
		requireTenantQuotaBalanceValues(t, TenantQuotaTargetTeam, f.team.Id, 400, 0)
	})

	assert.Equal(t, walletBefore, snapshotUserQuotas(t, db))
}

func TestTenantQuotaConsumptionAndRefund(t *testing.T) {
	db := setupTenantQuotaModelTest(t)
	f := seedTenantQuotaHierarchy(t, db)
	// Keep the organization budget finite so the team cannot overdraw.
	require.NoError(t, db.Model(&Organization{}).Where("id = ?", f.org.Id).Update("max_budget", int64(0)).Error)
	f.org.MaxBudget = 0
	walletBefore := snapshotUserQuotas(t, db)

	_, err := TopupTenantQuota(TenantQuotaTargetOrganization, f.org.Id, 100, f.orgAdminUser.Id, "")
	require.NoError(t, err)
	first, err := AllocateTenantQuota(TenantQuotaTargetOrganization, f.org.Id, TenantQuotaTargetTeam, f.team.Id, 40, f.orgAdminUser.Id, "first")
	require.NoError(t, err)
	second, err := AllocateTenantQuota(TenantQuotaTargetOrganization, f.org.Id, TenantQuotaTargetTeam, f.team.Id, 60, f.orgAdminUser.Id, "second")
	require.NoError(t, err)
	requireTenantQuotaBalanceValues(t, TenantQuotaTargetTeam, f.team.Id, 100, 0)

	reserved, err := TryReserveTenantQuota(TenantQuotaTargetTeam, f.team.Id, 50)
	require.NoError(t, err)
	require.True(t, reserved)
	requireTenantQuotaBalanceValues(t, TenantQuotaTargetTeam, f.team.Id, 50, 50)

	// Grants stay an append-only ledger: consumption never alters grant rows.
	grants, err := ListTenantQuotaGrants(TenantQuotaGrantQuery{TargetType: TenantQuotaTargetTeam, TargetId: f.team.Id})
	require.NoError(t, err)
	require.Len(t, grants, 2)
	assert.Equal(t, second.Id, grants[0].Id)
	assert.Equal(t, int64(60), grants[0].Amount)
	assert.Equal(t, int64(0), grants[0].Reclaimed)
	assert.Equal(t, first.Id, grants[1].Id)
	assert.Equal(t, int64(40), grants[1].Amount)
	assert.Equal(t, int64(0), grants[1].Reclaimed)
	reserved, err = TryReserveTenantQuota(TenantQuotaTargetTeam, f.team.Id, 60)
	require.NoError(t, err)
	assert.False(t, reserved)
	requireTenantQuotaBalanceValues(t, TenantQuotaTargetTeam, f.team.Id, 50, 50)

	reserved, err = TryReserveTenantQuota(TenantQuotaTargetTeam, f.team.Id, 50)
	require.NoError(t, err)
	require.True(t, reserved)
	requireTenantQuotaBalanceValues(t, TenantQuotaTargetTeam, f.team.Id, 0, 100)

	require.NoError(t, IncreaseTenantQuota(TenantQuotaTargetTeam, f.team.Id, 20))
	requireTenantQuotaBalanceValues(t, TenantQuotaTargetTeam, f.team.Id, 20, 80)

	assert.ErrorIs(t, DecreaseTenantQuota(TenantQuotaTargetTeam, f.team.Id, 30), ErrTenantQuotaInsufficient)
	requireTenantQuotaBalanceValues(t, TenantQuotaTargetTeam, f.team.Id, 20, 80)
	require.NoError(t, DecreaseTenantQuota(TenantQuotaTargetTeam, f.team.Id, 5))
	requireTenantQuotaBalanceValues(t, TenantQuotaTargetTeam, f.team.Id, 15, 85)

	// Reclaim is bounded by the team's available quota; it is recorded as a new
	// ledger entry and leaves the earlier allocation grants untouched.
	_, err = ReclaimTenantQuota(TenantQuotaTargetOrganization, f.org.Id, TenantQuotaTargetTeam, f.team.Id, 16, f.orgAdminUser.Id, "")
	assert.ErrorIs(t, err, ErrTenantQuotaReclaimExceedsLimit)
	reclaimed, err := ReclaimTenantQuota(TenantQuotaTargetOrganization, f.org.Id, TenantQuotaTargetTeam, f.team.Id, 15, f.orgAdminUser.Id, "return")
	require.NoError(t, err)
	assert.Equal(t, TenantQuotaGrantKindReclaim, reclaimed.Kind)
	assert.Equal(t, int64(15), reclaimed.Amount)
	assert.Equal(t, "return", reclaimed.Remark)
	requireTenantQuotaBalanceValues(t, TenantQuotaTargetTeam, f.team.Id, 0, 85)
	requireTenantQuotaBalanceValues(t, TenantQuotaTargetOrganization, f.org.Id, 15, 85)
	grants, err = ListTenantQuotaGrants(TenantQuotaGrantQuery{TargetType: TenantQuotaTargetTeam, TargetId: f.team.Id})
	require.NoError(t, err)
	require.Len(t, grants, 3)
	assert.Equal(t, reclaimed.Id, grants[0].Id)
	assert.Equal(t, TenantQuotaGrantKindReclaim, grants[0].Kind)
	for _, grant := range grants[1:] {
		assert.Equal(t, int64(0), grant.Reclaimed, "allocation grant %d must stay untouched", grant.Id)
	}

	reserved, err = TryReserveTenantQuota(TenantQuotaTargetTeam, f.team.Id, -1)
	assert.False(t, reserved)
	assert.ErrorIs(t, err, ErrTenantQuotaInvalidAmount)
	reserved, err = TryReserveTenantQuota(TenantQuotaTargetTeam, f.team.Id, 0)
	assert.True(t, reserved)
	assert.NoError(t, err)
	_, err = TryReserveTenantQuota("unknown", 1, 1)
	assert.ErrorIs(t, err, ErrTenantQuotaInvalidTarget)
	reserved, err = TryReserveTenantQuota(TenantQuotaTargetTeam, f.team.Id, 1)
	require.NoError(t, err)
	assert.False(t, reserved)
	assert.ErrorIs(t, DecreaseTenantQuota(TenantQuotaTargetTeam, f.team.Id, -1), ErrTenantQuotaInvalidAmount)
	assert.ErrorIs(t, IncreaseTenantQuota(TenantQuotaTargetTeam, f.team.Id, -1), ErrTenantQuotaInvalidAmount)

	assert.Equal(t, walletBefore, snapshotUserQuotas(t, db))
}

func TestTenantQuotaTargetResolution(t *testing.T) {
	db := setupTenantQuotaModelTest(t)
	f := seedTenantQuotaHierarchy(t, db)

	cases := []struct {
		name           string
		orgId          int
		teamId         int
		projectId      int
		serviceAccount bool
		userId         int
		wantType       string
		wantId         int
	}{
		{name: "service account project", orgId: f.org.Id, teamId: f.team.Id, projectId: f.project.Id, serviceAccount: true, wantType: TenantQuotaTargetProject, wantId: f.project.Id},
		{name: "service account team", orgId: f.org.Id, teamId: f.team.Id, serviceAccount: true, wantType: TenantQuotaTargetTeam, wantId: f.team.Id},
		{name: "service account organization", orgId: f.org.Id, serviceAccount: true, wantType: TenantQuotaTargetOrganization, wantId: f.org.Id},
		{name: "service account without scope", serviceAccount: true, wantType: "", wantId: 0},
		{name: "project member", orgId: f.org.Id, teamId: f.team.Id, projectId: f.project.Id, userId: f.orgMemberUser.Id, wantType: TenantQuotaTargetProjectMember, wantId: f.projectMember.Id},
		{name: "team member key in project", orgId: f.org.Id, teamId: f.team.Id, projectId: f.project.Id, userId: f.orgAdminUser.Id, wantType: TenantQuotaTargetTeamMember, wantId: f.teamAdmin.Id},
		{name: "team member", orgId: f.org.Id, teamId: f.team.Id, userId: f.orgMemberUser.Id, wantType: TenantQuotaTargetTeamMember, wantId: f.teamMember.Id},
		{name: "organization member", orgId: f.org.Id, userId: f.orgMemberUser.Id, wantType: TenantQuotaTargetOrganizationMember, wantId: f.orgMember.Id},
		{name: "organization non-member", orgId: f.org.Id, userId: f.outsider.Id, wantType: "", wantId: 0},
		{name: "missing user", orgId: f.org.Id, teamId: f.team.Id, userId: 0, wantType: "", wantId: 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotType, gotId := ResolveTenantQuotaTarget(tc.orgId, tc.teamId, tc.projectId, tc.serviceAccount, tc.userId)
			assert.Equal(t, tc.wantType, gotType)
			assert.Equal(t, tc.wantId, gotId)
		})
	}
}

func TestTenantQuotaReclaimAllOnAccountRemoval(t *testing.T) {
	db := setupTenantQuotaModelTest(t)
	f := seedTenantQuotaHierarchy(t, db)
	walletBefore := snapshotUserQuotas(t, db)

	_, err := TopupTenantQuota(TenantQuotaTargetOrganization, f.org.Id, 200, f.orgAdminUser.Id, "")
	require.NoError(t, err)
	_, err = AllocateTenantQuota(TenantQuotaTargetOrganization, f.org.Id, TenantQuotaTargetTeam, f.team.Id, 100, f.orgAdminUser.Id, "")
	require.NoError(t, err)
	_, err = TopupTenantQuota(TenantQuotaTargetTeam, f.team.Id, 30, f.orgAdminUser.Id, "")
	require.NoError(t, err)
	_, err = AllocateTenantQuota(TenantQuotaTargetTeam, f.team.Id, TenantQuotaTargetProject, f.project.Id, 60, f.orgAdminUser.Id, "")
	require.NoError(t, err)
	_, err = AllocateTenantQuota(TenantQuotaTargetTeam, f.team.Id, TenantQuotaTargetTeamMember, f.teamMember.Id, 50, f.orgAdminUser.Id, "")
	require.NoError(t, err)
	requireTenantQuotaBalanceValues(t, TenantQuotaTargetOrganization, f.org.Id, 100, 100)
	requireTenantQuotaBalanceValues(t, TenantQuotaTargetTeam, f.team.Id, 20, 110)
	requireTenantQuotaBalanceValues(t, TenantQuotaTargetProject, f.project.Id, 60, 0)
	requireTenantQuotaBalanceValues(t, TenantQuotaTargetTeamMember, f.teamMember.Id, 50, 0)

	reclaimAll := func(targetType string, targetId int) int64 {
		t.Helper()
		var returned int64
		require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
			var err error
			returned, err = ReclaimAllTenantQuotaForAccountTx(tx, targetType, targetId)
			return err
		}))
		return returned
	}

	assert.Equal(t, int64(60), reclaimAll(TenantQuotaTargetProject, f.project.Id))
	requireTenantQuotaBalanceValues(t, TenantQuotaTargetProject, f.project.Id, 0, 0)
	requireTenantQuotaBalanceValues(t, TenantQuotaTargetTeam, f.team.Id, 80, 50)
	projectGrants, err := ListTenantQuotaGrants(TenantQuotaGrantQuery{TargetType: TenantQuotaTargetProject, TargetId: f.project.Id})
	require.NoError(t, err)
	require.Len(t, projectGrants, 2)
	assert.Equal(t, TenantQuotaGrantKindReclaim, projectGrants[0].Kind)
	assert.Equal(t, int64(60), projectGrants[0].Amount)
	assert.Equal(t, TenantQuotaGrantKindAllocation, projectGrants[1].Kind)
	assert.Equal(t, int64(60), projectGrants[1].Amount)
	teamTargets, err := ListTenantQuotaAllocatedTargets(TenantQuotaTargetTeam, f.team.Id)
	require.NoError(t, err)
	require.Len(t, teamTargets, 2)
	targetByType := make(map[string]TenantQuotaAllocatedTarget, len(teamTargets))
	for _, target := range teamTargets {
		targetByType[target.TargetType] = target
	}
	projectTarget := targetByType[TenantQuotaTargetProject]
	assert.Equal(t, f.project.Id, projectTarget.TargetId)
	assert.Equal(t, int64(60), projectTarget.Allocated)
	assert.Equal(t, int64(60), projectTarget.Reclaimed)
	assert.Equal(t, int64(0), projectTarget.Net)
	require.Len(t, projectTarget.Grants, 2)
	assert.Equal(t, TenantQuotaGrantKindReclaim, projectTarget.Grants[0].Kind)
	assert.Equal(t, TenantQuotaGrantKindAllocation, projectTarget.Grants[1].Kind)
	assert.Equal(t, int64(50), targetByType[TenantQuotaTargetTeamMember].Net)

	assert.Equal(t, int64(50), reclaimAll(TenantQuotaTargetTeamMember, f.teamMember.Id))
	requireTenantQuotaBalanceValues(t, TenantQuotaTargetTeamMember, f.teamMember.Id, 0, 0)
	requireTenantQuotaBalanceValues(t, TenantQuotaTargetTeam, f.team.Id, 130, 0)
	teamTargets, err = ListTenantQuotaAllocatedTargets(TenantQuotaTargetTeam, f.team.Id)
	require.NoError(t, err)
	require.Len(t, teamTargets, 2)
	targetByType = make(map[string]TenantQuotaAllocatedTarget, len(teamTargets))
	for _, target := range teamTargets {
		targetByType[target.TargetType] = target
	}
	assert.Equal(t, int64(60), targetByType[TenantQuotaTargetProject].Reclaimed)
	memberTarget := targetByType[TenantQuotaTargetTeamMember]
	assert.Equal(t, f.teamMember.Id, memberTarget.TargetId)
	assert.Equal(t, int64(50), memberTarget.Allocated)
	assert.Equal(t, int64(50), memberTarget.Reclaimed)
	assert.Equal(t, int64(0), memberTarget.Net)

	// Deleting the team returns its allocation to the organization and retires
	// its own top-up quota instead of leaking it to the parent pool.
	assert.Equal(t, int64(100), reclaimAll(TenantQuotaTargetTeam, f.team.Id))
	requireTenantQuotaBalanceValues(t, TenantQuotaTargetTeam, f.team.Id, 0, 0)
	requireTenantQuotaBalanceValues(t, TenantQuotaTargetOrganization, f.org.Id, 200, 0)
	orgOutGrants, err := ListTenantQuotaGrants(TenantQuotaGrantQuery{SourceType: TenantQuotaTargetOrganization, SourceId: f.org.Id})
	require.NoError(t, err)
	require.Len(t, orgOutGrants, 2)
	assert.Equal(t, TenantQuotaGrantKindReclaim, orgOutGrants[0].Kind)
	assert.Equal(t, int64(100), orgOutGrants[0].Amount)
	assert.Equal(t, TenantQuotaGrantKindAllocation, orgOutGrants[1].Kind)
	orgTargets, err := ListTenantQuotaAllocatedTargets(TenantQuotaTargetOrganization, f.org.Id)
	require.NoError(t, err)
	require.Len(t, orgTargets, 1)
	assert.Equal(t, TenantQuotaTargetTeam, orgTargets[0].TargetType)
	assert.Equal(t, f.team.Id, orgTargets[0].TargetId)
	assert.Equal(t, int64(100), orgTargets[0].Allocated)
	assert.Equal(t, int64(100), orgTargets[0].Reclaimed)
	assert.Equal(t, int64(0), orgTargets[0].Net)
	require.Len(t, orgTargets[0].Grants, 2)
	assert.Equal(t, TenantQuotaGrantKindReclaim, orgTargets[0].Grants[0].Kind)
	assert.Equal(t, TenantQuotaGrantKindAllocation, orgTargets[0].Grants[1].Kind)

	// Repeating the cleanup is a no-op.
	assert.Equal(t, int64(0), reclaimAll(TenantQuotaTargetTeam, f.team.Id))
	requireTenantQuotaBalanceValues(t, TenantQuotaTargetOrganization, f.org.Id, 200, 0)
	orgOutGrants, err = ListTenantQuotaGrants(TenantQuotaGrantQuery{SourceType: TenantQuotaTargetOrganization, SourceId: f.org.Id})
	require.NoError(t, err)
	require.Len(t, orgOutGrants, 2)
	orgTargets, err = ListTenantQuotaAllocatedTargets(TenantQuotaTargetOrganization, f.org.Id)
	require.NoError(t, err)
	require.Len(t, orgTargets, 1)
	require.Len(t, orgTargets[0].Grants, 2)

	// Legacy allocations carrying a historical reclaimed amount still count
	// toward the target's reclaimed total.
	legacyGrant := &TenantQuotaGrant{
		Kind:       TenantQuotaGrantKindAllocation,
		SourceType: TenantQuotaTargetOrganization,
		SourceId:   f.org.Id,
		TargetType: TenantQuotaTargetTeam,
		TargetId:   f.team.Id,
		Amount:     40,
		Reclaimed:  15,
		CreatedAt:  1700000000,
	}
	require.NoError(t, db.Create(legacyGrant).Error)
	orgTargets, err = ListTenantQuotaAllocatedTargets(TenantQuotaTargetOrganization, f.org.Id)
	require.NoError(t, err)
	require.Len(t, orgTargets, 1)
	assert.Equal(t, int64(140), orgTargets[0].Allocated)
	assert.Equal(t, int64(115), orgTargets[0].Reclaimed)
	assert.Equal(t, int64(25), orgTargets[0].Net)
	require.Len(t, orgTargets[0].Grants, 3)

	invalidTargets, err := ListTenantQuotaAllocatedTargets("unknown", 1)
	require.NoError(t, err)
	assert.Empty(t, invalidTargets)

	var reclaimErr error
	require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
		_, reclaimErr = ReclaimAllTenantQuotaForAccountTx(tx, "unknown", 1)
		return nil
	}))
	assert.ErrorIs(t, reclaimErr, ErrTenantQuotaInvalidTarget)

	assert.Equal(t, walletBefore, snapshotUserQuotas(t, db))
}

func TestTenantQuotaUnlimitedHierarchyOverdraft(t *testing.T) {
	setupTenantQuotaModelTest(t)
	f := seedTenantQuotaHierarchy(t, DB)

	// Every level is unlimited, so the organization can allocate without any
	// top-up and the source pool may go negative.
	grant, err := AllocateTenantQuota(TenantQuotaTargetOrganization, f.org.Id, TenantQuotaTargetTeam, f.team.Id, 300, f.orgAdminUser.Id, "unlimited")
	require.NoError(t, err)
	assert.Equal(t, int64(300), grant.Amount)
	requireTenantQuotaBalanceValues(t, TenantQuotaTargetOrganization, f.org.Id, -300, 300)
	requireTenantQuotaBalanceValues(t, TenantQuotaTargetTeam, f.team.Id, 300, 0)

	reserved, err := TryReserveTenantQuota(TenantQuotaTargetTeam, f.team.Id, 200)
	require.NoError(t, err)
	require.True(t, reserved)
	requireTenantQuotaBalanceValues(t, TenantQuotaTargetTeam, f.team.Id, 100, 200)

	// Excess consumption and settlement overdraft the pool while the whole
	// hierarchy stays unlimited.
	reserved, err = TryReserveTenantQuota(TenantQuotaTargetTeam, f.team.Id, 200)
	require.NoError(t, err)
	require.True(t, reserved)
	requireTenantQuotaBalanceValues(t, TenantQuotaTargetTeam, f.team.Id, -100, 400)
	require.NoError(t, SettleTenantQuota(TenantQuotaTargetTeam, f.team.Id, 10, nil))
	requireTenantQuotaBalanceValues(t, TenantQuotaTargetTeam, f.team.Id, -110, 410)

	// An unlimited member without its own allocation can also overdraw.
	reserved, err = TryReserveTenantQuota(TenantQuotaTargetTeamMember, f.teamMember.Id, 50)
	require.NoError(t, err)
	require.True(t, reserved)
	requireTenantQuotaBalanceValues(t, TenantQuotaTargetTeamMember, f.teamMember.Id, -50, 50)

	maxBudget, unlimited, err := GetTenantQuotaBudgetLimit(TenantQuotaTargetTeam, f.team.Id)
	require.NoError(t, err)
	assert.Equal(t, int64(-1), maxBudget)
	assert.True(t, unlimited)

	// A finite ancestor removes the overdraft ability for every descendant.
	require.NoError(t, DB.Model(&Organization{}).Where("id = ?", f.org.Id).Update("max_budget", int64(0)).Error)
	reserved, err = TryReserveTenantQuota(TenantQuotaTargetTeam, f.team.Id, 1)
	require.NoError(t, err)
	assert.False(t, reserved)
	assert.ErrorIs(t, SettleTenantQuota(TenantQuotaTargetTeam, f.team.Id, 1, nil), ErrTenantQuotaInsufficient)
	reserved, err = TryReserveTenantQuota(TenantQuotaTargetTeamMember, f.teamMember.Id, 1)
	require.NoError(t, err)
	assert.False(t, reserved)
	_, err = AllocateTenantQuota(TenantQuotaTargetOrganization, f.org.Id, TenantQuotaTargetTeam, f.team.Id, 1, f.orgAdminUser.Id, "")
	assert.ErrorIs(t, err, ErrTenantQuotaInsufficient)
	requireTenantQuotaBalanceValues(t, TenantQuotaTargetOrganization, f.org.Id, -300, 300)

	_, unlimited, err = GetTenantQuotaBudgetLimit(TenantQuotaTargetTeam, f.team.Id)
	require.NoError(t, err)
	assert.False(t, unlimited)
}

func TestTenantQuotaBudgetSync(t *testing.T) {
	db := setupTenantQuotaModelTest(t)
	f := seedTenantQuotaHierarchy(t, db)

	syncBudget := func(maxBudget, wantQuota int64) {
		t.Helper()
		require.NoError(t, db.Model(&Organization{}).Where("id = ?", f.org.Id).Update("max_budget", maxBudget).Error)
		f.org.MaxBudget = maxBudget
		require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
			return SyncOrganizationBudgetQuota(tx, &f.org, f.orgAdminUser.Id)
		}))
		assert.Equal(t, wantQuota, f.org.Quota)
		requireTenantQuotaBalanceValues(t, TenantQuotaTargetOrganization, f.org.Id, wantQuota, 0)
	}
	systemGrants := func(kind string) []*TenantQuotaGrant {
		t.Helper()
		grants, err := ListTenantQuotaGrants(TenantQuotaGrantQuery{
			TargetType: TenantQuotaTargetOrganization,
			TargetId:   f.org.Id,
			Kind:       kind,
		})
		require.NoError(t, err)
		return grants
	}
	requireTotalReceived := func(want int64) {
		t.Helper()
		total, err := GetTenantQuotaTotalReceived(TenantQuotaTargetOrganization, f.org.Id)
		require.NoError(t, err)
		assert.Equal(t, want, total)
	}

	syncBudget(1000, 1000)
	grants := systemGrants(TenantQuotaGrantKindAllocation)
	require.Len(t, grants, 1)
	assert.Equal(t, TenantQuotaSourceSystem, grants[0].SourceType)
	assert.Equal(t, 0, grants[0].SourceId)
	assert.Equal(t, int64(1000), grants[0].Amount)
	assert.Equal(t, f.orgAdminUser.Id, grants[0].CreatedBy)
	requireTotalReceived(1000)

	// Repeating the same budget is a no-op.
	syncBudget(1000, 1000)
	assert.Len(t, systemGrants(TenantQuotaGrantKindAllocation), 1)
	assert.Empty(t, systemGrants(TenantQuotaGrantKindReclaim))

	// Raising the budget injects the difference as another system allocation.
	syncBudget(1200, 1200)
	require.Len(t, systemGrants(TenantQuotaGrantKindAllocation), 2)
	requireTotalReceived(1200)

	// Top-ups and system allocations add up to the total quota pool.
	_, err := TopupTenantQuota(TenantQuotaTargetOrganization, f.org.Id, 500, f.orgAdminUser.Id, "topup")
	require.NoError(t, err)
	requireTenantQuotaBalanceValues(t, TenantQuotaTargetOrganization, f.org.Id, 1700, 0)
	requireTotalReceived(1700)

	// Lowering the budget records a standalone reclaim entry without touching
	// earlier allocations.
	syncBudget(900, 1400)
	allocations := systemGrants(TenantQuotaGrantKindAllocation)
	require.Len(t, allocations, 2)
	for _, grant := range allocations {
		assert.Equal(t, int64(0), grant.Reclaimed)
	}
	reclaims := systemGrants(TenantQuotaGrantKindReclaim)
	require.Len(t, reclaims, 1)
	assert.Equal(t, TenantQuotaSourceSystem, reclaims[0].SourceType)
	assert.Equal(t, 0, reclaims[0].SourceId)
	assert.Equal(t, int64(300), reclaims[0].Amount)
	assert.Equal(t, f.orgAdminUser.Id, reclaims[0].CreatedBy)
	requireTotalReceived(1400)

	// Switching to unlimited keeps the existing grants untouched.
	syncBudget(-1, 1400)
	require.Len(t, systemGrants(TenantQuotaGrantKindAllocation), 2)
	require.Len(t, systemGrants(TenantQuotaGrantKindReclaim), 1)

	// A zero budget reclaims the whole system allocation but leaves top-ups alone.
	syncBudget(0, 500)
	reclaims = systemGrants(TenantQuotaGrantKindReclaim)
	require.Len(t, reclaims, 2)
	var reclaimed int64
	for _, grant := range reclaims {
		reclaimed += grant.Amount
	}
	assert.Equal(t, int64(1200), reclaimed)
	requireTotalReceived(500)
	syncBudget(0, 500)
	require.Len(t, systemGrants(TenantQuotaGrantKindReclaim), 2)
	requireTotalReceived(500)

	// Raising the budget again adds a fresh system allocation on top of the
	// reclaim history.
	syncBudget(300, 800)
	require.Len(t, systemGrants(TenantQuotaGrantKindAllocation), 3)
	require.Len(t, systemGrants(TenantQuotaGrantKindReclaim), 2)
	requireTotalReceived(800)

	maxBudget, unlimited, err := GetTenantQuotaBudgetLimit(TenantQuotaTargetOrganization, f.org.Id)
	require.NoError(t, err)
	assert.Equal(t, int64(300), maxBudget)
	assert.False(t, unlimited)
}

func TestTenantQuotaTargetResolutionFallsBackToBudgetOwner(t *testing.T) {
	t.Run("unlimited descendants use the nearest funded ancestor", func(t *testing.T) {
		db := setupTenantQuotaModelTest(t)
		f := seedTenantQuotaHierarchy(t, db)
		_, err := TopupTenantQuota(TenantQuotaTargetOrganization, f.org.Id, 100, f.orgAdminUser.Id, "")
		require.NoError(t, err)

		assertTarget := func(wantType string, wantId int, orgId, teamId, projectId int, serviceAccount bool, userId int) {
			t.Helper()
			gotType, gotId := ResolveTenantQuotaTarget(orgId, teamId, projectId, serviceAccount, userId)
			assert.Equal(t, wantType, gotType)
			assert.Equal(t, wantId, gotId)
		}

		// Only the organization holds quota, so every scope resolves to it.
		assertTarget(TenantQuotaTargetOrganization, f.org.Id, f.org.Id, f.team.Id, f.project.Id, true, 0)
		assertTarget(TenantQuotaTargetOrganization, f.org.Id, f.org.Id, f.team.Id, 0, true, 0)
		assertTarget(TenantQuotaTargetOrganization, f.org.Id, f.org.Id, f.team.Id, f.project.Id, false, f.orgAdminUser.Id)
		assertTarget(TenantQuotaTargetOrganization, f.org.Id, f.org.Id, f.team.Id, f.project.Id, false, f.orgMemberUser.Id)

		_, err = AllocateTenantQuota(TenantQuotaTargetOrganization, f.org.Id, TenantQuotaTargetTeam, f.team.Id, 50, f.orgAdminUser.Id, "")
		require.NoError(t, err)
		assertTarget(TenantQuotaTargetTeam, f.team.Id, f.org.Id, f.team.Id, f.project.Id, true, 0)
		assertTarget(TenantQuotaTargetTeam, f.team.Id, f.org.Id, f.team.Id, 0, true, 0)
		assertTarget(TenantQuotaTargetTeam, f.team.Id, f.org.Id, f.team.Id, f.project.Id, false, f.orgAdminUser.Id)
		assertTarget(TenantQuotaTargetTeam, f.team.Id, f.org.Id, f.team.Id, f.project.Id, false, f.orgMemberUser.Id)

		_, err = AllocateTenantQuota(TenantQuotaTargetTeam, f.team.Id, TenantQuotaTargetProject, f.project.Id, 30, f.orgAdminUser.Id, "")
		require.NoError(t, err)
		assertTarget(TenantQuotaTargetProject, f.project.Id, f.org.Id, f.team.Id, f.project.Id, true, 0)
		assertTarget(TenantQuotaTargetProject, f.project.Id, f.org.Id, f.team.Id, f.project.Id, false, f.orgMemberUser.Id)
		assertTarget(TenantQuotaTargetTeam, f.team.Id, f.org.Id, f.team.Id, f.project.Id, false, f.orgAdminUser.Id)

		_, err = AllocateTenantQuota(TenantQuotaTargetProject, f.project.Id, TenantQuotaTargetProjectMember, f.projectMember.Id, 10, f.orgAdminUser.Id, "")
		require.NoError(t, err)
		assertTarget(TenantQuotaTargetProjectMember, f.projectMember.Id, f.org.Id, f.team.Id, f.project.Id, false, f.orgMemberUser.Id)
		assertTarget(TenantQuotaTargetTeam, f.team.Id, f.org.Id, f.team.Id, f.project.Id, false, f.orgAdminUser.Id)
	})

	t.Run("finite organization pays unlimited descendants", func(t *testing.T) {
		db := setupTenantQuotaModelTest(t)
		f := seedTenantQuotaHierarchy(t, db)
		require.NoError(t, db.Model(&Organization{}).Where("id = ?", f.org.Id).Update("max_budget", int64(0)).Error)
		_, err := TopupTenantQuota(TenantQuotaTargetOrganization, f.org.Id, 100, f.orgAdminUser.Id, "")
		require.NoError(t, err)

		for _, tc := range []struct {
			name           string
			teamId         int
			projectId      int
			serviceAccount bool
			userId         int
			wantType       string
		}{
			{name: "service account project", teamId: f.team.Id, projectId: f.project.Id, serviceAccount: true, wantType: TenantQuotaTargetOrganization},
			{name: "service account team", teamId: f.team.Id, serviceAccount: true, wantType: TenantQuotaTargetOrganization},
			{name: "team member in project", teamId: f.team.Id, projectId: f.project.Id, userId: f.orgAdminUser.Id, wantType: TenantQuotaTargetOrganization},
			{name: "team member", teamId: f.team.Id, userId: f.orgMemberUser.Id, wantType: TenantQuotaTargetOrganization},
			{name: "project member", teamId: f.team.Id, projectId: f.project.Id, userId: f.orgMemberUser.Id, wantType: TenantQuotaTargetOrganization},
			{name: "organization member", userId: f.orgMemberUser.Id, wantType: TenantQuotaTargetOrganization},
		} {
			t.Run(tc.name, func(t *testing.T) {
				gotType, gotId := ResolveTenantQuotaTarget(f.org.Id, tc.teamId, tc.projectId, tc.serviceAccount, tc.userId)
				assert.Equal(t, tc.wantType, gotType)
				assert.Equal(t, f.org.Id, gotId)
			})
		}
	})
}
