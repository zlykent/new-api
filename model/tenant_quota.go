package model

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// Tenant quota targets. Organization, team and project accounts hold their own
// pool; the member accounts hold the quota a container allocated to a member.
const (
	TenantQuotaTargetOrganization       = "organization"
	TenantQuotaTargetTeam               = "team"
	TenantQuotaTargetProject            = "project"
	TenantQuotaTargetOrganizationMember = "organization_member"
	TenantQuotaTargetTeamMember         = "team_member"
	TenantQuotaTargetProjectMember      = "project_member"

	TenantQuotaSourceSystem = "system"

	TenantQuotaGrantKindAllocation = "allocation"
	TenantQuotaGrantKindTopup      = "topup"
	TenantQuotaGrantKindReclaim    = "reclaim"
)

var (
	ErrTenantQuotaInvalidAmount       = errors.New("quota amount must be positive")
	ErrTenantQuotaOverflow            = errors.New("tenant quota exceeds supported range")
	ErrTenantQuotaAccountNotFound     = errors.New("tenant quota account not found")
	ErrTenantQuotaInvalidTarget       = errors.New("invalid tenant quota target")
	ErrTenantQuotaInvalidSource       = errors.New("invalid tenant quota source")
	ErrTenantQuotaInvalidAllocation   = errors.New("quota can only be allocated to a direct child of the source")
	ErrTenantQuotaInsufficient        = errors.New("tenant quota insufficient")
	ErrTenantQuotaReclaimExceedsLimit = errors.New("reclaim amount exceeds the remaining allocated quota")
)

// TenantQuotaGrant records one quota pool operation: a top-up from the system,
// an allocation from a parent organization, team or project, or a reclaim back
// to that parent. Grants form an append-only ledger; quota is consumed and
// allocated from the account's shared pool, so no entry carries a per-grant
// remaining balance. Reclaimed only reads historical rows written by the
// previous per-grant reclaim model and is never updated.
type TenantQuotaGrant struct {
	Id         int    `json:"id" gorm:"primaryKey"`
	Kind       string `json:"kind" gorm:"type:varchar(32);index"`
	SourceType string `json:"source_type" gorm:"type:varchar(32);index"`
	SourceId   int    `json:"source_id" gorm:"index;default:0"`
	TargetType string `json:"target_type" gorm:"type:varchar(32);index"`
	TargetId   int    `json:"target_id" gorm:"index"`
	Amount     int64  `json:"amount" gorm:"bigint"`
	Reclaimed  int64  `json:"-" gorm:"bigint;default:0"`
	CreatedBy  int    `json:"created_by" gorm:"index;default:0"`
	CreatedAt  int64  `json:"created_at" gorm:"bigint"`
	Remark     string `json:"remark" gorm:"type:varchar(255)"`
}

// TenantQuotaGrantQuery filters the quota grant ledger. TargetType/TargetId
// selects grants received by an account; SourceType/SourceId selects grants
// issued by a parent pool.
type TenantQuotaGrantQuery struct {
	TargetType string
	TargetId   int
	SourceType string
	SourceId   int
	Kind       string
	Limit      int
}

// TenantQuotaAllocatedTarget aggregates the allocation and reclaim operations a
// source pool performed for one direct target. Reclaims are standalone ledger
// entries and are not linked to any individual allocation.
type TenantQuotaAllocatedTarget struct {
	TargetType string              `json:"target_type"`
	TargetId   int                 `json:"target_id"`
	Allocated  int64               `json:"allocated"`
	Reclaimed  int64               `json:"reclaimed"`
	Net        int64               `json:"net"`
	Grants     []*TenantQuotaGrant `json:"grants"`
}

type tenantQuotaAccount struct {
	Id       int
	Quota    int64
	QuotaOut int64
}

type tenantQuotaGrantSourceRow struct {
	SourceType string
	SourceId   int
}

type tenantQuotaTargetRef struct {
	Type string
	Id   int
}

func tenantQuotaTargetModel(targetType string) (any, error) {
	switch targetType {
	case TenantQuotaTargetOrganization:
		return &Organization{}, nil
	case TenantQuotaTargetTeam:
		return &Team{}, nil
	case TenantQuotaTargetProject:
		return &Project{}, nil
	case TenantQuotaTargetOrganizationMember:
		return &OrganizationMember{}, nil
	case TenantQuotaTargetTeamMember:
		return &TeamMember{}, nil
	case TenantQuotaTargetProjectMember:
		return &ProjectMember{}, nil
	default:
		return nil, fmt.Errorf("%w: %q", ErrTenantQuotaInvalidTarget, targetType)
	}
}

func tenantQuotaSourceValid(sourceType string) bool {
	return sourceType == TenantQuotaTargetOrganization ||
		sourceType == TenantQuotaTargetTeam ||
		sourceType == TenantQuotaTargetProject
}

func normalizeTenantQuotaRemark(remark string) string {
	trimmed := strings.TrimSpace(remark)
	if trimmed == "" {
		return ""
	}
	runes := []rune(trimmed)
	if len(runes) > 255 {
		trimmed = string(runes[:255])
	}
	return trimmed
}

func validateTenantQuotaAmount(amount int64) error {
	if amount <= 0 {
		return ErrTenantQuotaInvalidAmount
	}
	if amount > int64(common.MaxWalletQuota) {
		return ErrTenantQuotaOverflow
	}
	return nil
}

func lockTenantQuotaAccount(tx *gorm.DB, targetType string, targetId int) (*tenantQuotaAccount, error) {
	model, err := tenantQuotaTargetModel(targetType)
	if err != nil {
		return nil, err
	}
	var account tenantQuotaAccount
	err = lockForUpdate(tx.Model(model)).Select("id", "quota", "quota_out").Where("id = ?", targetId).Take(&account).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrTenantQuotaAccountNotFound
	}
	if err != nil {
		return nil, err
	}
	return &account, nil
}

func updateTenantQuotaAccount(tx *gorm.DB, targetType string, targetId int, quotaDelta, quotaOutDelta int64) error {
	model, err := tenantQuotaTargetModel(targetType)
	if err != nil {
		return err
	}
	updates := make(map[string]any, 2)
	if quotaDelta != 0 {
		updates["quota"] = gorm.Expr("quota + ?", quotaDelta)
	}
	if quotaOutDelta != 0 {
		updates["quota_out"] = gorm.Expr("quota_out + ?", quotaOutDelta)
	}
	if len(updates) == 0 {
		return nil
	}
	result := tx.Model(model).Where("id = ?", targetId).UpdateColumns(updates)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrTenantQuotaAccountNotFound
	}
	return nil
}

// GetTenantQuotaBalance returns the account's available quota and the total
// quota it has allocated out or consumed.
func GetTenantQuotaBalance(targetType string, targetId int) (int64, int64, error) {
	model, err := tenantQuotaTargetModel(targetType)
	if err != nil {
		return 0, 0, err
	}
	var account tenantQuotaAccount
	err = DB.Model(model).Select("id", "quota", "quota_out").Where("id = ?", targetId).Take(&account).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return 0, 0, ErrTenantQuotaAccountNotFound
	}
	if err != nil {
		return 0, 0, err
	}
	return account.Quota, account.QuotaOut, nil
}

// GetTenantQuotaTotalReceived returns the total quota received by an account,
// which is the sum of quota allocated to it plus quota it topped up itself,
// minus standalone reclaim operations recorded against the account.
func GetTenantQuotaTotalReceived(targetType string, targetId int) (int64, error) {
	grants := make([]*TenantQuotaGrant, 0)
	if err := DB.Model(&TenantQuotaGrant{}).
		Select("kind", "amount", "reclaimed").
		Where("target_type = ? AND target_id = ?", targetType, targetId).
		Find(&grants).Error; err != nil {
		return 0, err
	}
	var total int64
	for _, grant := range grants {
		if grant.Kind == TenantQuotaGrantKindReclaim {
			total -= grant.Amount
			continue
		}
		net := grant.Amount - grant.Reclaimed
		if net <= 0 {
			continue
		}
		if total > math.MaxInt64-net {
			return math.MaxInt64, nil
		}
		total += net
	}
	return total, nil
}

// validateTenantQuotaAllocation verifies that the target belongs to the
// source container: organization → team / organization member, team → project
// / team member, project → project member.
func validateTenantQuotaAllocation(tx *gorm.DB, sourceType string, sourceId int, targetType string, targetId int) error {
	switch sourceType {
	case TenantQuotaTargetOrganization:
		switch targetType {
		case TenantQuotaTargetTeam:
			var team Team
			err := tx.Select("id", "organization_id").Where("id = ?", targetId).Take(&team).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrTenantQuotaAccountNotFound
			}
			if err != nil {
				return err
			}
			if team.OrganizationId != sourceId {
				return ErrTenantQuotaInvalidAllocation
			}
			return nil
		case TenantQuotaTargetOrganizationMember:
			var member OrganizationMember
			err := tx.Select("id", "organization_id").Where("id = ?", targetId).Take(&member).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrTenantQuotaAccountNotFound
			}
			if err != nil {
				return err
			}
			if member.OrganizationId != sourceId {
				return ErrTenantQuotaInvalidAllocation
			}
			return nil
		default:
			return ErrTenantQuotaInvalidAllocation
		}
	case TenantQuotaTargetTeam:
		switch targetType {
		case TenantQuotaTargetProject:
			var project Project
			err := tx.Select("id", "team_id").Where("id = ?", targetId).Take(&project).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrTenantQuotaAccountNotFound
			}
			if err != nil {
				return err
			}
			if project.TeamId != sourceId {
				return ErrTenantQuotaInvalidAllocation
			}
			return nil
		case TenantQuotaTargetTeamMember:
			var member TeamMember
			err := tx.Select("id", "team_id").Where("id = ?", targetId).Take(&member).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrTenantQuotaAccountNotFound
			}
			if err != nil {
				return err
			}
			if member.TeamId != sourceId {
				return ErrTenantQuotaInvalidAllocation
			}
			return nil
		default:
			return ErrTenantQuotaInvalidAllocation
		}
	case TenantQuotaTargetProject:
		switch targetType {
		case TenantQuotaTargetProjectMember:
			var member ProjectMember
			err := tx.Select("id", "project_id").Where("id = ?", targetId).Take(&member).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrTenantQuotaAccountNotFound
			}
			if err != nil {
				return err
			}
			if member.ProjectId != sourceId {
				return ErrTenantQuotaInvalidAllocation
			}
			return nil
		default:
			return ErrTenantQuotaInvalidAllocation
		}
	default:
		return ErrTenantQuotaInvalidSource
	}
}

// tenantQuotaAllocatedNet returns how much quota a parent pool currently has
// allocated to one target: allocation grants minus standalone reclaim records
// and legacy per-grant reclaimed amounts.
func tenantQuotaAllocatedNet(tx *gorm.DB, sourceType string, sourceId int, targetType string, targetId int) (int64, error) {
	grants := make([]*TenantQuotaGrant, 0)
	if err := tx.Model(&TenantQuotaGrant{}).
		Select("kind", "amount", "reclaimed").
		Where("source_type = ? AND source_id = ? AND target_type = ? AND target_id = ?", sourceType, sourceId, targetType, targetId).
		Find(&grants).Error; err != nil {
		return 0, err
	}
	var net int64
	for _, grant := range grants {
		if grant.Kind == TenantQuotaGrantKindReclaim {
			net -= grant.Amount
			continue
		}
		if grant.Kind != TenantQuotaGrantKindAllocation {
			continue
		}
		allocated := grant.Amount - grant.Reclaimed
		if allocated > 0 {
			net += allocated
		}
	}
	return net, nil
}

// tenantQuotaAllowsOverdraft reports whether an account may consume or allocate
// quota beyond its available balance. Overdraft is only allowed when the
// account and every container above it have unlimited budgets (MaxBudget < 0),
// so an unlimited organization can fund its children without a top-up while a
// finite organization still pays for its unlimited descendants.
func tenantQuotaAllowsOverdraft(tx *gorm.DB, targetType string, targetId int) (bool, error) {
	organizationUnlimited := func(organizationId int) (bool, error) {
		if organizationId <= 0 {
			return true, nil
		}
		var org Organization
		err := tx.Select("id", "max_budget").Where("id = ?", organizationId).Take(&org).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return true, nil
		}
		if err != nil {
			return false, err
		}
		return org.MaxBudget < 0, nil
	}
	switch targetType {
	case TenantQuotaTargetOrganization:
		var org Organization
		err := tx.Select("id", "max_budget").Where("id = ?", targetId).Take(&org).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return false, ErrTenantQuotaAccountNotFound
		}
		if err != nil {
			return false, err
		}
		return org.MaxBudget < 0, nil
	case TenantQuotaTargetTeam:
		var team Team
		err := tx.Select("id", "organization_id", "max_budget").Where("id = ?", targetId).Take(&team).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return false, ErrTenantQuotaAccountNotFound
		}
		if err != nil {
			return false, err
		}
		if team.MaxBudget >= 0 {
			return false, nil
		}
		return organizationUnlimited(team.OrganizationId)
	case TenantQuotaTargetProject:
		var project Project
		err := tx.Select("id", "team_id", "max_budget").Where("id = ?", targetId).Take(&project).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return false, ErrTenantQuotaAccountNotFound
		}
		if err != nil {
			return false, err
		}
		if project.MaxBudget >= 0 {
			return false, nil
		}
		var team Team
		err = tx.Select("id", "organization_id", "max_budget").Where("id = ?", project.TeamId).Take(&team).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return true, nil
		}
		if err != nil {
			return false, err
		}
		if team.MaxBudget >= 0 {
			return false, nil
		}
		return organizationUnlimited(team.OrganizationId)
	case TenantQuotaTargetOrganizationMember:
		var member OrganizationMember
		err := tx.Select("id", "organization_id", "max_budget").Where("id = ?", targetId).Take(&member).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return false, ErrTenantQuotaAccountNotFound
		}
		if err != nil {
			return false, err
		}
		if member.MaxBudget >= 0 {
			return false, nil
		}
		return organizationUnlimited(member.OrganizationId)
	case TenantQuotaTargetTeamMember:
		var member TeamMember
		err := tx.Select("id", "team_id", "max_budget_in_team").Where("id = ?", targetId).Take(&member).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return false, ErrTenantQuotaAccountNotFound
		}
		if err != nil {
			return false, err
		}
		if member.MaxBudgetInTeam >= 0 {
			return false, nil
		}
		var team Team
		err = tx.Select("id", "organization_id", "max_budget", "team_member_budget").Where("id = ?", member.TeamId).Take(&team).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return true, nil
		}
		if err != nil {
			return false, err
		}
		if team.TeamMemberBudget >= 0 || team.MaxBudget >= 0 {
			return false, nil
		}
		return organizationUnlimited(team.OrganizationId)
	case TenantQuotaTargetProjectMember:
		var member ProjectMember
		err := tx.Select("id", "project_id", "max_budget").Where("id = ?", targetId).Take(&member).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return false, ErrTenantQuotaAccountNotFound
		}
		if err != nil {
			return false, err
		}
		if member.MaxBudget >= 0 {
			return false, nil
		}
		var project Project
		err = tx.Select("id", "team_id", "max_budget").Where("id = ?", member.ProjectId).Take(&project).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return true, nil
		}
		if err != nil {
			return false, err
		}
		if project.MaxBudget >= 0 {
			return false, nil
		}
		var team Team
		err = tx.Select("id", "organization_id", "max_budget").Where("id = ?", project.TeamId).Take(&team).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return true, nil
		}
		if err != nil {
			return false, err
		}
		if team.MaxBudget >= 0 {
			return false, nil
		}
		return organizationUnlimited(team.OrganizationId)
	default:
		return false, fmt.Errorf("%w: %q", ErrTenantQuotaInvalidTarget, targetType)
	}
}

// GetTenantQuotaBudgetLimit returns the effective budget of an account (-1
// when unlimited) and whether its whole hierarchy is unlimited, which allows
// the account to overdraw.
func GetTenantQuotaBudgetLimit(targetType string, targetId int) (int64, bool, error) {
	unlimited, err := tenantQuotaAllowsOverdraft(DB, targetType, targetId)
	if err != nil {
		return 0, false, err
	}
	notFound := func(err error) error {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrTenantQuotaAccountNotFound
		}
		return err
	}
	switch targetType {
	case TenantQuotaTargetOrganization:
		org, err := GetOrganizationById(targetId)
		if err != nil {
			return 0, false, notFound(err)
		}
		return org.MaxBudget, unlimited, nil
	case TenantQuotaTargetTeam:
		team, err := GetTeamById(targetId)
		if err != nil {
			return 0, false, notFound(err)
		}
		return team.MaxBudget, unlimited, nil
	case TenantQuotaTargetProject:
		project, err := GetProjectById(targetId)
		if err != nil {
			return 0, false, notFound(err)
		}
		return project.MaxBudget, unlimited, nil
	case TenantQuotaTargetOrganizationMember:
		var member OrganizationMember
		if err := DB.Select("id", "max_budget").Where("id = ?", targetId).Take(&member).Error; err != nil {
			return 0, false, notFound(err)
		}
		return member.MaxBudget, unlimited, nil
	case TenantQuotaTargetTeamMember:
		var member TeamMember
		if err := DB.Select("id", "team_id", "max_budget_in_team").Where("id = ?", targetId).Take(&member).Error; err != nil {
			return 0, false, notFound(err)
		}
		if member.MaxBudgetInTeam >= 0 {
			return member.MaxBudgetInTeam, unlimited, nil
		}
		team, err := GetTeamById(member.TeamId)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return -1, unlimited, nil
		}
		if err != nil {
			return 0, false, err
		}
		return team.TeamMemberBudget, unlimited, nil
	case TenantQuotaTargetProjectMember:
		var member ProjectMember
		if err := DB.Select("id", "max_budget").Where("id = ?", targetId).Take(&member).Error; err != nil {
			return 0, false, notFound(err)
		}
		return member.MaxBudget, unlimited, nil
	default:
		return 0, false, fmt.Errorf("%w: %q", ErrTenantQuotaInvalidTarget, targetType)
	}
}

// SyncOrganizationBudgetQuota reconciles an organization's system-allocated
// quota with its max_budget. A finite budget is applied through system ledger
// entries (an allocation grant when the budget grows, a reclaim entry when it
// shrinks) so the budget and the quota pool share the same amount; an unlimited
// budget leaves existing entries untouched. It must run inside the transaction
// that persists the organization row.
func SyncOrganizationBudgetQuota(tx *gorm.DB, org *Organization, operatorId int) error {
	if org == nil || org.Id <= 0 {
		return ErrTenantQuotaAccountNotFound
	}
	if org.MaxBudget < 0 {
		return nil
	}
	account, err := lockTenantQuotaAccount(tx, TenantQuotaTargetOrganization, org.Id)
	if err != nil {
		return err
	}
	grants := make([]*TenantQuotaGrant, 0)
	if err := tx.
		Where("target_type = ? AND target_id = ? AND source_type = ? AND kind IN ?",
			TenantQuotaTargetOrganization, org.Id, TenantQuotaSourceSystem,
			[]string{TenantQuotaGrantKindAllocation, TenantQuotaGrantKindReclaim}).
		Order("id asc").Find(&grants).Error; err != nil {
		return err
	}
	var currentNet int64
	for _, grant := range grants {
		if grant.Kind == TenantQuotaGrantKindReclaim {
			currentNet -= grant.Amount
			continue
		}
		net := grant.Amount - grant.Reclaimed
		if net <= 0 {
			continue
		}
		if currentNet > math.MaxInt64-net {
			currentNet = math.MaxInt64
			break
		}
		currentNet += net
	}
	delta := org.MaxBudget - currentNet
	if delta == 0 {
		org.Quota = account.Quota
		return nil
	}
	grant := &TenantQuotaGrant{
		SourceType: TenantQuotaSourceSystem,
		SourceId:   0,
		TargetType: TenantQuotaTargetOrganization,
		TargetId:   org.Id,
		CreatedBy:  operatorId,
		CreatedAt:  common.GetTimestamp(),
	}
	if delta > 0 {
		if err := validateTenantQuotaAmount(delta); err != nil {
			return err
		}
		if account.Quota > math.MaxInt64-delta {
			return ErrTenantQuotaOverflow
		}
		grant.Kind = TenantQuotaGrantKindAllocation
		grant.Amount = delta
	} else {
		if account.Quota < math.MinInt64-delta {
			return ErrTenantQuotaOverflow
		}
		grant.Kind = TenantQuotaGrantKindReclaim
		grant.Amount = -delta
	}
	if err := tx.Create(grant).Error; err != nil {
		return err
	}
	if err := updateTenantQuotaAccount(tx, TenantQuotaTargetOrganization, org.Id, delta, 0); err != nil {
		return err
	}
	org.Quota = account.Quota + delta
	return nil
}

// ReconcileOrganizationBudgetQuota applies an organization's stored budget to
// its quota ledger. Organizations saved before budget allocation sync keep a
// finite max_budget without the matching system allocation grant; reconciling
// before quota reads and allocations applies that budget idempotently.
func ReconcileOrganizationBudgetQuota(orgId int) error {
	if orgId <= 0 {
		return ErrTenantQuotaAccountNotFound
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		var org Organization
		if err := lockForUpdate(tx).Select("id", "max_budget").Where("id = ?", orgId).Take(&org).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrTenantQuotaAccountNotFound
			}
			return err
		}
		return SyncOrganizationBudgetQuota(tx, &org, 0)
	})
}

// TryReserveTenantQuota atomically deducts quota from an account when its
// available quota covers the amount. Accounts on an all-unlimited hierarchy
// may overdraw so an unlimited organization can fund its children without a
// top-up. It returns false when the balance is insufficient or the account
// would overflow; no user wallet is touched.
func TryReserveTenantQuota(targetType string, targetId int, quota int) (bool, error) {
	if quota < 0 {
		return false, ErrTenantQuotaInvalidAmount
	}
	if quota == 0 {
		return true, nil
	}
	return tryReserveTenantQuotaTx(DB, targetType, targetId, int64(quota))
}

func tryReserveTenantQuotaTx(tx *gorm.DB, targetType string, targetId int, quota int64) (bool, error) {
	model, err := tenantQuotaTargetModel(targetType)
	if err != nil {
		return false, err
	}
	updates := map[string]any{
		"quota":     gorm.Expr("quota - ?", quota),
		"quota_out": gorm.Expr("quota_out + ?", quota),
	}
	result := tx.Model(model).
		Where("id = ? AND quota >= ? AND quota_out <= ?", targetId, quota, math.MaxInt64-quota).
		UpdateColumns(updates)
	if result.Error != nil {
		return false, result.Error
	}
	if result.RowsAffected == 1 {
		return true, nil
	}
	overdraft, err := tenantQuotaAllowsOverdraft(tx, targetType, targetId)
	if errors.Is(err, ErrTenantQuotaAccountNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !overdraft {
		return false, nil
	}
	result = tx.Model(model).
		Where("id = ? AND quota >= ? AND quota_out <= ?", targetId, math.MinInt64+quota, math.MaxInt64-quota).
		UpdateColumns(updates)
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected == 1, nil
}

// DecreaseTenantQuota deducts a settlement or task delta from an account. It
// rejects the operation when the account cannot cover the amount.
func DecreaseTenantQuota(targetType string, targetId int, quota int) error {
	if quota < 0 {
		return ErrTenantQuotaInvalidAmount
	}
	reserved, err := TryReserveTenantQuota(targetType, targetId, quota)
	if err != nil {
		return err
	}
	if !reserved {
		return ErrTenantQuotaInsufficient
	}
	return nil
}

// SettleTenantQuota 在同一事务内调整租户额度账户与令牌额度（delta > 0 扣费，delta < 0 退还）。
func SettleTenantQuota(targetType string, targetId, delta int, token *SettlementToken) error {
	if delta == 0 {
		return nil
	}
	return settleQuota(int64(delta), token, 0, func(tx *gorm.DB) error {
		if delta < 0 {
			return updateTenantQuotaAccount(tx, targetType, targetId, int64(-delta), int64(delta))
		}
		model, err := tenantQuotaTargetModel(targetType)
		if err != nil {
			return err
		}
		updates := map[string]any{
			"quota":     gorm.Expr("quota - ?", delta),
			"quota_out": gorm.Expr("quota_out + ?", delta),
		}
		result := tx.Model(model).
			Where("id = ? AND quota >= ? AND quota_out <= ?", targetId, delta, math.MaxInt64-int64(delta)).
			UpdateColumns(updates)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 1 {
			return nil
		}
		overdraft, err := tenantQuotaAllowsOverdraft(tx, targetType, targetId)
		if errors.Is(err, ErrTenantQuotaAccountNotFound) {
			return ErrTenantQuotaInsufficient
		}
		if err != nil {
			return err
		}
		if !overdraft {
			return ErrTenantQuotaInsufficient
		}
		result = tx.Model(model).
			Where("id = ? AND quota >= ? AND quota_out <= ?", targetId, math.MinInt64+int64(delta), math.MaxInt64-int64(delta)).
			UpdateColumns(updates)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrTenantQuotaInsufficient
		}
		return nil
	})
}

// IncreaseTenantQuota returns previously consumed quota to an account, used
// for refunds and negative settlement deltas.
func IncreaseTenantQuota(targetType string, targetId int, quota int) error {
	if quota < 0 {
		return ErrTenantQuotaInvalidAmount
	}
	if quota == 0 {
		return nil
	}
	return updateTenantQuotaAccount(DB, targetType, targetId, int64(quota), -int64(quota))
}

// TopupTenantQuota injects system quota into an organization or team pool and
// records a top-up grant.
func TopupTenantQuota(targetType string, targetId int, amount int64, operatorId int, remark string) (*TenantQuotaGrant, error) {
	if !tenantQuotaSourceValid(targetType) {
		return nil, ErrTenantQuotaInvalidTarget
	}
	if err := validateTenantQuotaAmount(amount); err != nil {
		return nil, err
	}
	remark = normalizeTenantQuotaRemark(remark)
	var created *TenantQuotaGrant
	err := DB.Transaction(func(tx *gorm.DB) error {
		account, err := lockTenantQuotaAccount(tx, targetType, targetId)
		if err != nil {
			return err
		}
		if account.Quota > math.MaxInt64-amount {
			return ErrTenantQuotaOverflow
		}
		grant := &TenantQuotaGrant{
			Kind:       TenantQuotaGrantKindTopup,
			SourceType: TenantQuotaSourceSystem,
			SourceId:   0,
			TargetType: targetType,
			TargetId:   targetId,
			Amount:     amount,
			CreatedBy:  operatorId,
			CreatedAt:  common.GetTimestamp(),
			Remark:     remark,
		}
		if err := tx.Create(grant).Error; err != nil {
			return err
		}
		if err := updateTenantQuotaAccount(tx, targetType, targetId, amount, 0); err != nil {
			return err
		}
		created = grant
		return nil
	})
	if err != nil {
		return nil, err
	}
	return created, nil
}

// AllocateTenantQuota moves quota from a parent pool to one of its direct
// children. The source pool's available quota decreases immediately and the
// allocation is recorded in the ledger; quota is one shared pool, so the
// allocation is not tracked as a separate balance afterwards.
func AllocateTenantQuota(sourceType string, sourceId int, targetType string, targetId int, amount int64, operatorId int, remark string) (*TenantQuotaGrant, error) {
	if !tenantQuotaSourceValid(sourceType) {
		return nil, ErrTenantQuotaInvalidSource
	}
	if err := validateTenantQuotaAmount(amount); err != nil {
		return nil, err
	}
	remark = normalizeTenantQuotaRemark(remark)
	var created *TenantQuotaGrant
	err := DB.Transaction(func(tx *gorm.DB) error {
		source, err := lockTenantQuotaAccount(tx, sourceType, sourceId)
		if err != nil {
			return err
		}
		if err := validateTenantQuotaAllocation(tx, sourceType, sourceId, targetType, targetId); err != nil {
			return err
		}
		target, err := lockTenantQuotaAccount(tx, targetType, targetId)
		if err != nil {
			return err
		}
		if source.Quota < amount {
			overdraft, err := tenantQuotaAllowsOverdraft(tx, sourceType, sourceId)
			if err != nil {
				return err
			}
			if !overdraft {
				return ErrTenantQuotaInsufficient
			}
		}
		if source.Quota < math.MinInt64+amount || source.QuotaOut > math.MaxInt64-amount {
			return ErrTenantQuotaOverflow
		}
		if target.Quota > math.MaxInt64-amount {
			return ErrTenantQuotaOverflow
		}
		if err := updateTenantQuotaAccount(tx, sourceType, sourceId, -amount, amount); err != nil {
			return err
		}
		if err := updateTenantQuotaAccount(tx, targetType, targetId, amount, 0); err != nil {
			return err
		}
		grant := &TenantQuotaGrant{
			Kind:       TenantQuotaGrantKindAllocation,
			SourceType: sourceType,
			SourceId:   sourceId,
			TargetType: targetType,
			TargetId:   targetId,
			Amount:     amount,
			CreatedBy:  operatorId,
			CreatedAt:  common.GetTimestamp(),
			Remark:     remark,
		}
		if err := tx.Create(grant).Error; err != nil {
			return err
		}
		created = grant
		return nil
	})
	if err != nil {
		return nil, err
	}
	return created, nil
}

// ReclaimTenantQuota returns part of the quota a source pool allocated to a
// child account. The reclaim is recorded as a standalone ledger entry and the
// original allocation grants are never modified. The amount is bounded by the
// child's available quota and the net quota allocated from the source pool to
// that child, so top-ups, spent quota and personal balances are never touched.
func ReclaimTenantQuota(sourceType string, sourceId int, targetType string, targetId int, amount int64, operatorId int, remark string) (*TenantQuotaGrant, error) {
	if !tenantQuotaSourceValid(sourceType) {
		return nil, ErrTenantQuotaInvalidSource
	}
	if _, err := tenantQuotaTargetModel(targetType); err != nil {
		return nil, err
	}
	if err := validateTenantQuotaAmount(amount); err != nil {
		return nil, err
	}
	if targetId <= 0 {
		return nil, ErrTenantQuotaAccountNotFound
	}
	remark = normalizeTenantQuotaRemark(remark)
	var created *TenantQuotaGrant
	err := DB.Transaction(func(tx *gorm.DB) error {
		source, err := lockTenantQuotaAccount(tx, sourceType, sourceId)
		if err != nil {
			return err
		}
		if err := validateTenantQuotaAllocation(tx, sourceType, sourceId, targetType, targetId); err != nil {
			return err
		}
		target, err := lockTenantQuotaAccount(tx, targetType, targetId)
		if err != nil {
			return err
		}
		outstanding, err := tenantQuotaAllocatedNet(tx, sourceType, sourceId, targetType, targetId)
		if err != nil {
			return err
		}
		if amount > outstanding || amount > target.Quota || amount > source.QuotaOut {
			return ErrTenantQuotaReclaimExceedsLimit
		}
		if err := updateTenantQuotaAccount(tx, targetType, targetId, -amount, 0); err != nil {
			return err
		}
		if err := updateTenantQuotaAccount(tx, sourceType, sourceId, amount, -amount); err != nil {
			return err
		}
		grant := &TenantQuotaGrant{
			Kind:       TenantQuotaGrantKindReclaim,
			SourceType: sourceType,
			SourceId:   sourceId,
			TargetType: targetType,
			TargetId:   targetId,
			Amount:     amount,
			CreatedBy:  operatorId,
			CreatedAt:  common.GetTimestamp(),
			Remark:     remark,
		}
		if err := tx.Create(grant).Error; err != nil {
			return err
		}
		created = grant
		return nil
	})
	if err != nil {
		return nil, err
	}
	return created, nil
}

// ReclaimAllTenantQuotaForAccountTx returns the net quota allocated from each
// non-system parent pool to the account, bounded by the account's available
// quota, and records one reclaim entry per parent. Any leftover balance from
// top-ups is retired because the account is about to be deleted. The returned
// amount is the quota returned to parents.
func ReclaimAllTenantQuotaForAccountTx(tx *gorm.DB, targetType string, targetId int) (int64, error) {
	if _, err := tenantQuotaTargetModel(targetType); err != nil {
		return 0, err
	}
	var rows []tenantQuotaGrantSourceRow
	if err := tx.Model(&TenantQuotaGrant{}).
		Select("source_type", "source_id").
		Where("target_type = ? AND target_id = ? AND kind IN ? AND source_type <> ? AND source_id > 0",
			targetType, targetId,
			[]string{TenantQuotaGrantKindAllocation, TenantQuotaGrantKindReclaim},
			TenantQuotaSourceSystem).
		Find(&rows).Error; err != nil {
		return 0, err
	}
	sources := make([]tenantQuotaGrantSourceRow, 0, len(rows))
	seen := make(map[tenantQuotaGrantSourceRow]bool, len(rows))
	for _, row := range rows {
		key := tenantQuotaGrantSourceRow{SourceType: row.SourceType, SourceId: row.SourceId}
		if !seen[key] {
			seen[key] = true
			sources = append(sources, key)
		}
	}
	slices.SortFunc(sources, func(a, b tenantQuotaGrantSourceRow) int {
		if a.SourceType != b.SourceType {
			return cmp.Compare(a.SourceType, b.SourceType)
		}
		return cmp.Compare(a.SourceId, b.SourceId)
	})
	// Lock parent pools before the target to keep the same lock order as
	// allocation and reclaim.
	for _, source := range sources {
		if _, err := lockTenantQuotaAccount(tx, source.SourceType, source.SourceId); err != nil {
			return 0, err
		}
	}
	target, err := lockTenantQuotaAccount(tx, targetType, targetId)
	if errors.Is(err, ErrTenantQuotaAccountNotFound) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	if target.Quota <= 0 {
		return 0, nil
	}
	available := target.Quota
	var returned int64
	for _, source := range sources {
		if available <= 0 {
			break
		}
		net, err := tenantQuotaAllocatedNet(tx, source.SourceType, source.SourceId, targetType, targetId)
		if err != nil {
			return 0, err
		}
		if net <= 0 {
			continue
		}
		take := min(net, available)
		if err := updateTenantQuotaAccount(tx, source.SourceType, source.SourceId, take, -take); err != nil {
			return 0, err
		}
		reclaim := &TenantQuotaGrant{
			Kind:       TenantQuotaGrantKindReclaim,
			SourceType: source.SourceType,
			SourceId:   source.SourceId,
			TargetType: targetType,
			TargetId:   targetId,
			Amount:     take,
			CreatedAt:  common.GetTimestamp(),
		}
		if err := tx.Create(reclaim).Error; err != nil {
			return 0, err
		}
		returned += take
		available -= take
	}
	// Top-up balance has no parent pool; retire whatever is left so the
	// deleted account leaves no outstanding balance.
	if err := updateTenantQuotaAccount(tx, targetType, targetId, -target.Quota, 0); err != nil {
		return 0, err
	}
	return returned, nil
}

// ListTenantQuotaGrants returns grant ledger entries matching the query.
func ListTenantQuotaGrants(query TenantQuotaGrantQuery) ([]*TenantQuotaGrant, error) {
	db := DB.Model(&TenantQuotaGrant{})
	if query.TargetType != "" {
		db = db.Where("target_type = ? AND target_id = ?", query.TargetType, query.TargetId)
	}
	if query.SourceType != "" {
		db = db.Where("source_type = ? AND source_id = ?", query.SourceType, query.SourceId)
	}
	if query.Kind != "" {
		db = db.Where("kind = ?", query.Kind)
	}
	if query.TargetType == "" && query.SourceType == "" {
		return []*TenantQuotaGrant{}, nil
	}
	limit := query.Limit
	if limit <= 0 {
		limit = 100
	}
	if limit > 200 {
		limit = 200
	}
	grants := make([]*TenantQuotaGrant, 0)
	if err := db.Order("id desc").Limit(limit).Find(&grants).Error; err != nil {
		return nil, err
	}
	return grants, nil
}

// ListTenantQuotaAllocatedTargets returns the allocation and reclaim operations
// a source pool issued to its direct targets, grouped by target and ordered by
// the target's latest operation first.
func ListTenantQuotaAllocatedTargets(sourceType string, sourceId int) ([]TenantQuotaAllocatedTarget, error) {
	targets := make([]TenantQuotaAllocatedTarget, 0)
	if !tenantQuotaSourceValid(sourceType) || sourceId <= 0 {
		return targets, nil
	}
	grants := make([]*TenantQuotaGrant, 0)
	if err := DB.Model(&TenantQuotaGrant{}).
		Where("source_type = ? AND source_id = ? AND kind IN ?", sourceType, sourceId, []string{TenantQuotaGrantKindAllocation, TenantQuotaGrantKindReclaim}).
		Order("id desc").
		Find(&grants).Error; err != nil {
		return nil, err
	}
	indexByTarget := make(map[string]int)
	for _, grant := range grants {
		key := fmt.Sprintf("%s:%d", grant.TargetType, grant.TargetId)
		index, ok := indexByTarget[key]
		if !ok {
			index = len(targets)
			indexByTarget[key] = index
			targets = append(targets, TenantQuotaAllocatedTarget{
				TargetType: grant.TargetType,
				TargetId:   grant.TargetId,
				Grants:     make([]*TenantQuotaGrant, 0, 1),
			})
		}
		target := &targets[index]
		target.Grants = append(target.Grants, grant)
		if grant.Kind == TenantQuotaGrantKindReclaim {
			target.Reclaimed += grant.Amount
			target.Net -= grant.Amount
			continue
		}
		target.Allocated += grant.Amount
		target.Reclaimed += grant.Reclaimed
		target.Net += grant.Amount - grant.Reclaimed
	}
	return targets, nil
}

// UserTenantQuota reports the personal quota balance a user holds as a member
// of one organization, team or project.
type UserTenantQuota struct {
	Scope                   string `json:"scope"`
	ResourceId              int    `json:"resource_id"`
	MemberId                int    `json:"member_id"`
	Name                    string `json:"name"`
	DisplayName             string `json:"display_name"`
	Role                    string `json:"role"`
	Quota                   int64  `json:"quota"`
	QuotaOut                int64  `json:"quota_out"`
	OrganizationId          int    `json:"organization_id,omitempty"`
	OrganizationName        string `json:"organization_name,omitempty"`
	OrganizationDisplayName string `json:"organization_display_name,omitempty"`
	TeamId                  int    `json:"team_id,omitempty"`
	TeamName                string `json:"team_name,omitempty"`
	TeamDisplayName         string `json:"team_display_name,omitempty"`
}

func loadTenantOrganizationSummaries(organizationIds []int) (map[int]Organization, error) {
	organizationsById := make(map[int]Organization, len(organizationIds))
	if len(organizationIds) == 0 {
		return organizationsById, nil
	}
	var organizations []Organization
	if err := DB.Select("id", "name", "display_name").Where("id IN ?", organizationIds).Find(&organizations).Error; err != nil {
		return nil, err
	}
	for i := range organizations {
		organizationsById[organizations[i].Id] = organizations[i]
	}
	return organizationsById, nil
}

// ListUserTenantQuotas returns the quota allocated to a user as a member of
// their organization, teams and projects, ordered by scope (organization, team,
// project) and member id. Memberships of soft-deleted resources are omitted.
func ListUserTenantQuotas(userId int) ([]UserTenantQuota, error) {
	quotas := make([]UserTenantQuota, 0)
	if userId <= 0 {
		return quotas, nil
	}

	orgMember, err := GetUserOrganizationMembership(userId)
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	if orgMember != nil {
		orgsById, err := loadTenantOrganizationSummaries([]int{orgMember.OrganizationId})
		if err != nil {
			return nil, err
		}
		if org, ok := orgsById[orgMember.OrganizationId]; ok {
			quotas = append(quotas, UserTenantQuota{
				Scope:       TenantRoleScopeOrganization,
				ResourceId:  org.Id,
				MemberId:    orgMember.Id,
				Name:        org.Name,
				DisplayName: org.DisplayName,
				Role:        orgMember.Role,
				Quota:       orgMember.Quota,
				QuotaOut:    orgMember.QuotaOut,
			})
		}
	}

	var teamMembers []TeamMember
	if err := DB.Where("user_id = ?", userId).Order("id asc").Find(&teamMembers).Error; err != nil {
		return nil, err
	}
	if len(teamMembers) > 0 {
		ids := make([]int, 0, len(teamMembers))
		for i := range teamMembers {
			ids = append(ids, teamMembers[i].TeamId)
		}
		var teams []Team
		if err := DB.Select("id", "name", "display_name", "organization_id").Where("id IN ?", ids).Find(&teams).Error; err != nil {
			return nil, err
		}
		teamsById := make(map[int]Team, len(teams))
		organizationIds := make([]int, 0, len(teams))
		seenOrganizations := make(map[int]bool, len(teams))
		for i := range teams {
			teamsById[teams[i].Id] = teams[i]
			if organizationId := teams[i].OrganizationId; organizationId > 0 && !seenOrganizations[organizationId] {
				seenOrganizations[organizationId] = true
				organizationIds = append(organizationIds, organizationId)
			}
		}
		organizationsById, err := loadTenantOrganizationSummaries(organizationIds)
		if err != nil {
			return nil, err
		}
		for i := range teamMembers {
			member := &teamMembers[i]
			team, ok := teamsById[member.TeamId]
			if !ok {
				continue
			}
			quota := UserTenantQuota{
				Scope:       TenantRoleScopeTeam,
				ResourceId:  team.Id,
				MemberId:    member.Id,
				Name:        team.Name,
				DisplayName: team.DisplayName,
				Role:        member.Role,
				Quota:       member.Quota,
				QuotaOut:    member.QuotaOut,
			}
			if organization, ok := organizationsById[team.OrganizationId]; ok {
				quota.OrganizationId = organization.Id
				quota.OrganizationName = organization.Name
				quota.OrganizationDisplayName = organization.DisplayName
			}
			quotas = append(quotas, quota)
		}
	}

	var projectMembers []ProjectMember
	if err := DB.Where("user_id = ?", userId).Order("id asc").Find(&projectMembers).Error; err != nil {
		return nil, err
	}
	if len(projectMembers) > 0 {
		ids := make([]int, 0, len(projectMembers))
		for i := range projectMembers {
			ids = append(ids, projectMembers[i].ProjectId)
		}
		var projects []Project
		if err := DB.Select("id", "name", "display_name", "team_id").Where("id IN ?", ids).Find(&projects).Error; err != nil {
			return nil, err
		}
		projectsById := make(map[int]Project, len(projects))
		teamIds := make([]int, 0, len(projects))
		seenTeams := make(map[int]bool, len(projects))
		for i := range projects {
			projectsById[projects[i].Id] = projects[i]
			if teamId := projects[i].TeamId; teamId > 0 && !seenTeams[teamId] {
				seenTeams[teamId] = true
				teamIds = append(teamIds, teamId)
			}
		}
		teamsById := make(map[int]Team, len(teamIds))
		organizationIds := make([]int, 0, len(teamIds))
		seenOrganizations := make(map[int]bool, len(teamIds))
		if len(teamIds) > 0 {
			var teams []Team
			if err := DB.Select("id", "name", "display_name", "organization_id").Where("id IN ?", teamIds).Find(&teams).Error; err != nil {
				return nil, err
			}
			for i := range teams {
				teamsById[teams[i].Id] = teams[i]
				if organizationId := teams[i].OrganizationId; organizationId > 0 && !seenOrganizations[organizationId] {
					seenOrganizations[organizationId] = true
					organizationIds = append(organizationIds, organizationId)
				}
			}
		}
		organizationsById, err := loadTenantOrganizationSummaries(organizationIds)
		if err != nil {
			return nil, err
		}
		for i := range projectMembers {
			member := &projectMembers[i]
			project, ok := projectsById[member.ProjectId]
			if !ok {
				continue
			}
			quota := UserTenantQuota{
				Scope:       TenantRoleScopeProject,
				ResourceId:  project.Id,
				MemberId:    member.Id,
				Name:        project.Name,
				DisplayName: project.DisplayName,
				Role:        member.Role,
				Quota:       member.Quota,
				QuotaOut:    member.QuotaOut,
			}
			if team, ok := teamsById[project.TeamId]; ok {
				quota.TeamId = team.Id
				quota.TeamName = team.Name
				quota.TeamDisplayName = team.DisplayName
				if organization, ok := organizationsById[team.OrganizationId]; ok {
					quota.OrganizationId = organization.Id
					quota.OrganizationName = organization.Name
					quota.OrganizationDisplayName = organization.DisplayName
				}
			}
			quotas = append(quotas, quota)
		}
	}

	return quotas, nil
}

// tenantQuotaTargetHasBudget reports whether a quota account owns a budget or
// balance: an explicit finite budget (max_budget >= 0) or available quota.
// Unlimited and empty levels defer to their parent budget instead.
func tenantQuotaTargetHasBudget(targetType string, targetId int) bool {
	switch targetType {
	case TenantQuotaTargetOrganization:
		org, err := GetOrganizationById(targetId)
		return err == nil && (org.MaxBudget >= 0 || org.Quota > 0)
	case TenantQuotaTargetTeam:
		team, err := GetTeamById(targetId)
		return err == nil && (team.MaxBudget >= 0 || team.Quota > 0)
	case TenantQuotaTargetProject:
		project, err := GetProjectById(targetId)
		return err == nil && (project.MaxBudget >= 0 || project.Quota > 0)
	case TenantQuotaTargetOrganizationMember:
		var member OrganizationMember
		err := DB.Select("id", "max_budget", "quota").Where("id = ?", targetId).Take(&member).Error
		return err == nil && (member.MaxBudget >= 0 || member.Quota > 0)
	case TenantQuotaTargetTeamMember:
		var member TeamMember
		err := DB.Select("id", "team_id", "max_budget_in_team", "quota").Where("id = ?", targetId).Take(&member).Error
		if err != nil {
			return false
		}
		if member.MaxBudgetInTeam >= 0 || member.Quota > 0 {
			return true
		}
		team, err := GetTeamById(member.TeamId)
		return err == nil && team.TeamMemberBudget >= 0
	case TenantQuotaTargetProjectMember:
		var member ProjectMember
		err := DB.Select("id", "max_budget", "quota").Where("id = ?", targetId).Take(&member).Error
		return err == nil && (member.MaxBudget >= 0 || member.Quota > 0)
	default:
		return false
	}
}

// pickTenantQuotaTarget chooses the innermost candidate that owns a budget or
// balance and falls back to the innermost scope when none does, so quota
// charging still applies and reports insufficient quota.
func pickTenantQuotaTarget(chain []tenantQuotaTargetRef) (string, int) {
	for _, candidate := range chain {
		if tenantQuotaTargetHasBudget(candidate.Type, candidate.Id) {
			return candidate.Type, candidate.Id
		}
	}
	if len(chain) == 0 {
		return "", 0
	}
	return chain[0].Type, chain[0].Id
}

func tenantTeamMemberQuotaChain(teamMemberId, teamId, organizationId int) []tenantQuotaTargetRef {
	chain := []tenantQuotaTargetRef{{Type: TenantQuotaTargetTeamMember, Id: teamMemberId}}
	if teamId > 0 {
		chain = append(chain, tenantQuotaTargetRef{Type: TenantQuotaTargetTeam, Id: teamId})
	}
	if organizationId > 0 {
		chain = append(chain, tenantQuotaTargetRef{Type: TenantQuotaTargetOrganization, Id: organizationId})
	}
	return chain
}

// ResolveTenantQuotaTarget returns the quota account that pays for a tenant
// request. Service account keys consume the project, team or organization pool
// of the key; member keys consume the quota allocated to the member inside the
// key's scope. Levels are tried from the innermost scope outward: unlimited or
// empty levels defer to the first ancestor that owns a budget or balance, so an
// unlimited member draws from its team or project budget and an unlimited
// team/project draws from the organization budget. It returns ("", 0) when no
// tenant quota account applies.
func ResolveTenantQuotaTarget(organizationId, teamId, projectId int, isServiceAccount bool, userId int) (string, int) {
	if isServiceAccount {
		chain := make([]tenantQuotaTargetRef, 0, 3)
		if projectId > 0 {
			chain = append(chain, tenantQuotaTargetRef{Type: TenantQuotaTargetProject, Id: projectId})
			if teamId <= 0 {
				if project, err := GetProjectById(projectId); err == nil {
					teamId = project.TeamId
				}
			}
		}
		if teamId > 0 {
			chain = append(chain, tenantQuotaTargetRef{Type: TenantQuotaTargetTeam, Id: teamId})
			if organizationId <= 0 {
				if team, err := GetTeamById(teamId); err == nil {
					organizationId = team.OrganizationId
				}
			}
		}
		if organizationId > 0 {
			chain = append(chain, tenantQuotaTargetRef{Type: TenantQuotaTargetOrganization, Id: organizationId})
		}
		return pickTenantQuotaTarget(chain)
	}
	if userId <= 0 {
		return "", 0
	}
	if projectId > 0 {
		project, err := GetProjectById(projectId)
		if err != nil {
			return "", 0
		}
		teamIdForChain := teamId
		if teamIdForChain <= 0 {
			teamIdForChain = project.TeamId
		}
		organizationIdForChain := organizationId
		if teamIdForChain > 0 {
			if team, err := GetTeamById(teamIdForChain); err == nil && organizationIdForChain <= 0 {
				organizationIdForChain = team.OrganizationId
			}
		}
		if member, err := GetProjectMember(projectId, userId); err == nil {
			chain := []tenantQuotaTargetRef{
				{Type: TenantQuotaTargetProjectMember, Id: member.Id},
				{Type: TenantQuotaTargetProject, Id: projectId},
			}
			if teamIdForChain > 0 {
				chain = append(chain, tenantQuotaTargetRef{Type: TenantQuotaTargetTeam, Id: teamIdForChain})
			}
			if organizationIdForChain > 0 {
				chain = append(chain, tenantQuotaTargetRef{Type: TenantQuotaTargetOrganization, Id: organizationIdForChain})
			}
			return pickTenantQuotaTarget(chain)
		}
		if teamId > 0 {
			if member, err := GetTeamMember(teamId, userId); err == nil {
				return pickTenantQuotaTarget(tenantTeamMemberQuotaChain(member.Id, teamId, organizationIdForChain))
			}
		}
		return "", 0
	}
	if teamId > 0 {
		organizationIdForChain := organizationId
		if organizationIdForChain <= 0 {
			if team, err := GetTeamById(teamId); err == nil {
				organizationIdForChain = team.OrganizationId
			}
		}
		if member, err := GetTeamMember(teamId, userId); err == nil {
			return pickTenantQuotaTarget(tenantTeamMemberQuotaChain(member.Id, teamId, organizationIdForChain))
		}
		return "", 0
	}
	if organizationId > 0 {
		if member, err := GetOrganizationMember(organizationId, userId); err == nil {
			return pickTenantQuotaTarget([]tenantQuotaTargetRef{
				{Type: TenantQuotaTargetOrganizationMember, Id: member.Id},
				{Type: TenantQuotaTargetOrganization, Id: organizationId},
			})
		}
	}
	return "", 0
}
