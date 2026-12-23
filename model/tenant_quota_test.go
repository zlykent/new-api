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
	walletBefore := snapshotUserQuotas(t, db)

	orgTopup, err := TopupTenantQuota(TenantQuotaTargetOrganization, f.org.Id, 1000, f.orgAdminUser.Id, "initial")
	require.NoError(t, err)
	requireTenantQuotaBalanceValues(t, TenantQuotaTargetOrganization, f.org.Id, 1000, 0)

	teamGrant, err := AllocateTenantQuota(TenantQuotaTargetOrganization, f.org.Id, TenantQuotaTargetTeam, f.team.Id, 400, f.orgAdminUser.Id, "")
	require.NoError(t, err)
	requireTenantQuotaBalanceValues(t, TenantQuotaTargetOrganization, f.org.Id, 600, 400)
	requireTenantQuotaBalanceValues(t, TenantQuotaTargetTeam, f.team.Id, 400, 0)

	_, err = AllocateTenantQuota(TenantQuotaTargetTeam, f.team.Id, TenantQuotaTargetProject, f.project.Id, 150, f.orgAdminUser.Id, "")
	require.NoError(t, err)
	requireTenantQuotaBalanceValues(t, TenantQuotaTargetTeam, f.team.Id, 250, 150)
	requireTenantQuotaBalanceValues(t, TenantQuotaTargetProject, f.project.Id, 150, 0)

	memberGrant, err := AllocateTenantQuota(TenantQuotaTargetProject, f.project.Id, TenantQuotaTargetProjectMember, f.projectMember.Id, 50, f.orgAdminUser.Id, "")
	require.NoError(t, err)
	requireTenantQuotaBalanceValues(t, TenantQuotaTargetProject, f.project.Id, 100, 50)
	requireTenantQuotaBalanceValues(t, TenantQuotaTargetProjectMember, f.projectMember.Id, 50, 0)

	orgMemberGrant, err := AllocateTenantQuota(TenantQuotaTargetOrganization, f.org.Id, TenantQuotaTargetOrganizationMember, f.orgMember.Id, 100, f.orgAdminUser.Id, "")
	require.NoError(t, err)
	requireTenantQuotaBalanceValues(t, TenantQuotaTargetOrganization, f.org.Id, 500, 500)
	requireTenantQuotaBalanceValues(t, TenantQuotaTargetOrganizationMember, f.orgMember.Id, 100, 0)

	teamMemberGrant, err := AllocateTenantQuota(TenantQuotaTargetTeam, f.team.Id, TenantQuotaTargetTeamMember, f.teamMember.Id, 70, f.orgAdminUser.Id, "")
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
		// Top-up grants cannot be reclaimed.
		_, err := ReclaimTenantQuota(TenantQuotaTargetOrganization, f.org.Id, orgTopup.Id, 10, f.orgAdminUser.Id, "")
		assert.ErrorIs(t, err, ErrTenantQuotaReclaimNotAllowed)

		// A grant issued by another source cannot be reclaimed from this pool.
		_, err = ReclaimTenantQuota(TenantQuotaTargetTeam, f.team.Id, teamGrant.Id, 10, f.orgAdminUser.Id, "")
		assert.ErrorIs(t, err, ErrTenantQuotaReclaimNotAllowed)

		_, err = ReclaimTenantQuota(TenantQuotaTargetOrganization, f.org.Id, 999999, 10, f.orgAdminUser.Id, "")
		assert.ErrorIs(t, err, ErrTenantQuotaGrantNotFound)

		// Reclaim cannot exceed the granted amount.
		_, err = ReclaimTenantQuota(TenantQuotaTargetProject, f.project.Id, memberGrant.Id, 51, f.orgAdminUser.Id, "")
		assert.ErrorIs(t, err, ErrTenantQuotaReclaimExceedsLimit)
		requireTenantQuotaBalanceValues(t, TenantQuotaTargetProject, f.project.Id, 100, 50)
		requireTenantQuotaBalanceValues(t, TenantQuotaTargetProjectMember, f.projectMember.Id, 50, 0)

		// Consumption takes the oldest grant first; reclaim is bounded by that grant's remaining quota.
		reserved, err := TryReserveTenantQuota(TenantQuotaTargetProjectMember, f.projectMember.Id, 20)
		require.NoError(t, err)
		require.True(t, reserved)
		requireTenantQuotaBalanceValues(t, TenantQuotaTargetProjectMember, f.projectMember.Id, 30, 20)

		_, err = ReclaimTenantQuota(TenantQuotaTargetProject, f.project.Id, memberGrant.Id, 31, f.orgAdminUser.Id, "")
		assert.ErrorIs(t, err, ErrTenantQuotaReclaimExceedsLimit)
		reclaimed, err := ReclaimTenantQuota(TenantQuotaTargetProject, f.project.Id, memberGrant.Id, 30, f.orgAdminUser.Id, "recall")
		require.NoError(t, err)
		assert.Equal(t, int64(30), reclaimed.Reclaimed)
		assert.Equal(t, int64(0), reclaimed.Remaining)
		requireTenantQuotaBalanceValues(t, TenantQuotaTargetProjectMember, f.projectMember.Id, 0, 20)
		requireTenantQuotaBalanceValues(t, TenantQuotaTargetProject, f.project.Id, 130, 20)

		_, err = ReclaimTenantQuota(TenantQuotaTargetProject, f.project.Id, memberGrant.Id, 1, f.orgAdminUser.Id, "")
		assert.ErrorIs(t, err, ErrTenantQuotaReclaimExceedsLimit)

		partial, err := ReclaimTenantQuota(TenantQuotaTargetOrganization, f.org.Id, orgMemberGrant.Id, 40, f.orgAdminUser.Id, "")
		require.NoError(t, err)
		assert.Equal(t, int64(40), partial.Reclaimed)
		assert.Equal(t, int64(60), partial.Remaining)
		requireTenantQuotaBalanceValues(t, TenantQuotaTargetOrganizationMember, f.orgMember.Id, 60, 0)
		requireTenantQuotaBalanceValues(t, TenantQuotaTargetOrganization, f.org.Id, 540, 460)

		back, err := ReclaimTenantQuota(TenantQuotaTargetTeam, f.team.Id, teamMemberGrant.Id, 70, f.orgAdminUser.Id, "")
		require.NoError(t, err)
		assert.Equal(t, int64(0), back.Remaining)
		requireTenantQuotaBalanceValues(t, TenantQuotaTargetTeamMember, f.teamMember.Id, 0, 0)
		requireTenantQuotaBalanceValues(t, TenantQuotaTargetTeam, f.team.Id, 250, 150)
	})

	assert.Equal(t, walletBefore, snapshotUserQuotas(t, db))
}

func TestTenantQuotaConsumptionFIFOAndRefund(t *testing.T) {
	db := setupTenantQuotaModelTest(t)
	f := seedTenantQuotaHierarchy(t, db)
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

	grants, err := ListTenantQuotaGrants(TenantQuotaGrantQuery{TargetType: TenantQuotaTargetTeam, TargetId: f.team.Id})
	require.NoError(t, err)
	remaining := make(map[int]int64, len(grants))
	for _, grant := range grants {
		remaining[grant.Id] = grant.Remaining
	}
	assert.Equal(t, int64(0), remaining[first.Id])
	assert.Equal(t, int64(50), remaining[second.Id])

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

	// Only the remaining 15 of the newest allocation can be reclaimed.
	_, err = ReclaimTenantQuota(TenantQuotaTargetOrganization, f.org.Id, second.Id, 16, f.orgAdminUser.Id, "")
	assert.ErrorIs(t, err, ErrTenantQuotaReclaimExceedsLimit)
	reclaimed, err := ReclaimTenantQuota(TenantQuotaTargetOrganization, f.org.Id, second.Id, 15, f.orgAdminUser.Id, "")
	require.NoError(t, err)
	assert.Equal(t, int64(0), reclaimed.Remaining)
	requireTenantQuotaBalanceValues(t, TenantQuotaTargetTeam, f.team.Id, 0, 85)
	requireTenantQuotaBalanceValues(t, TenantQuotaTargetOrganization, f.org.Id, 15, 85)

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

	assert.Equal(t, int64(50), reclaimAll(TenantQuotaTargetTeamMember, f.teamMember.Id))
	requireTenantQuotaBalanceValues(t, TenantQuotaTargetTeamMember, f.teamMember.Id, 0, 0)
	requireTenantQuotaBalanceValues(t, TenantQuotaTargetTeam, f.team.Id, 130, 0)

	// Deleting the team returns its allocation to the organization and retires
	// its own top-up quota instead of leaking it to the parent pool.
	assert.Equal(t, int64(100), reclaimAll(TenantQuotaTargetTeam, f.team.Id))
	requireTenantQuotaBalanceValues(t, TenantQuotaTargetTeam, f.team.Id, 0, 0)
	requireTenantQuotaBalanceValues(t, TenantQuotaTargetOrganization, f.org.Id, 200, 0)

	// Repeating the cleanup is a no-op.
	assert.Equal(t, int64(0), reclaimAll(TenantQuotaTargetTeam, f.team.Id))
	requireTenantQuotaBalanceValues(t, TenantQuotaTargetOrganization, f.org.Id, 200, 0)

	var reclaimErr error
	require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
		_, reclaimErr = ReclaimAllTenantQuotaForAccountTx(tx, "unknown", 1)
		return nil
	}))
	assert.ErrorIs(t, reclaimErr, ErrTenantQuotaInvalidTarget)

	assert.Equal(t, walletBefore, snapshotUserQuotas(t, db))
}
