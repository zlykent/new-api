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
)

var (
	ErrTenantQuotaInvalidAmount       = errors.New("quota amount must be positive")
	ErrTenantQuotaOverflow            = errors.New("tenant quota exceeds supported range")
	ErrTenantQuotaAccountNotFound     = errors.New("tenant quota account not found")
	ErrTenantQuotaInvalidTarget       = errors.New("invalid tenant quota target")
	ErrTenantQuotaInvalidSource       = errors.New("invalid tenant quota source")
	ErrTenantQuotaInvalidAllocation   = errors.New("quota can only be allocated to a direct child of the source")
	ErrTenantQuotaInsufficient        = errors.New("tenant quota insufficient")
	ErrTenantQuotaGrantNotFound       = errors.New("tenant quota grant not found")
	ErrTenantQuotaReclaimNotAllowed   = errors.New("only allocated quota can be reclaimed")
	ErrTenantQuotaReclaimExceedsLimit = errors.New("reclaim amount exceeds the remaining allocated quota")
)

// TenantQuotaGrant records one quota injection into an account: either a
// top-up from the system or an allocation from a parent organization, team or
// project. Reclaimed tracks how much of an allocation has been returned to its
// source. Remaining is derived on read from the account's current balance.
type TenantQuotaGrant struct {
	Id         int    `json:"id" gorm:"primaryKey"`
	Kind       string `json:"kind" gorm:"type:varchar(32);index"`
	SourceType string `json:"source_type" gorm:"type:varchar(32);index"`
	SourceId   int    `json:"source_id" gorm:"index;default:0"`
	TargetType string `json:"target_type" gorm:"type:varchar(32);index"`
	TargetId   int    `json:"target_id" gorm:"index"`
	Amount     int64  `json:"amount" gorm:"bigint"`
	Reclaimed  int64  `json:"reclaimed" gorm:"bigint;default:0"`
	CreatedBy  int    `json:"created_by" gorm:"index;default:0"`
	CreatedAt  int64  `json:"created_at" gorm:"bigint"`
	Remark     string `json:"remark" gorm:"type:varchar(255)"`
	Remaining  int64  `json:"remaining" gorm:"-"`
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

type tenantQuotaAccount struct {
	Id       int
	Quota    int64
	QuotaOut int64
}

type tenantQuotaGrantSourceRow struct {
	SourceType string
	SourceId   int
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

func loadTenantQuotaGrantsForBalance(tx *gorm.DB, targetType string, targetId int) ([]*TenantQuotaGrant, error) {
	grants := make([]*TenantQuotaGrant, 0)
	err := tx.Where("target_type = ? AND target_id = ?", targetType, targetId).Order("id asc").Find(&grants).Error
	return grants, err
}

// tenantQuotaGrantRemainingMap computes each grant's remaining amount from the
// account balance using FIFO consumption: the oldest grants are consumed first,
// so the newest grants keep their remaining quota the longest.
func tenantQuotaGrantRemainingMap(grants []*TenantQuotaGrant, balance int64) map[int]int64 {
	remaining := make(map[int]int64, len(grants))
	var laterNet int64
	for i := len(grants) - 1; i >= 0; i-- {
		grant := grants[i]
		net := grant.Amount - grant.Reclaimed
		if net < 0 {
			net = 0
		}
		value := net
		if laterNet >= balance {
			value = 0
		} else if available := balance - laterNet; value > available {
			value = available
		}
		if value < 0 {
			value = 0
		}
		remaining[grant.Id] = value
		if laterNet > math.MaxInt64-net {
			laterNet = math.MaxInt64
		} else {
			laterNet += net
		}
	}
	return remaining
}

func annotateTenantQuotaGrantsRemaining(grants []*TenantQuotaGrant) error {
	if len(grants) == 0 {
		return nil
	}
	type targetKey struct {
		Type string
		Id   int
	}
	seen := make(map[targetKey]bool)
	keys := make([]targetKey, 0)
	for _, grant := range grants {
		key := targetKey{Type: grant.TargetType, Id: grant.TargetId}
		if !seen[key] {
			seen[key] = true
			keys = append(keys, key)
		}
	}
	remainingByGrant := make(map[int]int64, len(grants))
	for _, key := range keys {
		balance, _, err := GetTenantQuotaBalance(key.Type, key.Id)
		if errors.Is(err, ErrTenantQuotaAccountNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		allGrants, err := loadTenantQuotaGrantsForBalance(DB, key.Type, key.Id)
		if err != nil {
			return err
		}
		for id, value := range tenantQuotaGrantRemainingMap(allGrants, balance) {
			remainingByGrant[id] = value
		}
	}
	for _, grant := range grants {
		grant.Remaining = remainingByGrant[grant.Id]
	}
	return nil
}

// TryReserveTenantQuota atomically deducts quota from an account when its
// available quota covers the amount. It returns false when the balance is
// insufficient; the account is never overdrawn and no user wallet is touched.
func TryReserveTenantQuota(targetType string, targetId int, quota int) (bool, error) {
	if quota < 0 {
		return false, ErrTenantQuotaInvalidAmount
	}
	if quota == 0 {
		return true, nil
	}
	model, err := tenantQuotaTargetModel(targetType)
	if err != nil {
		return false, err
	}
	result := DB.Model(model).
		Where("id = ? AND quota >= ?", targetId, quota).
		UpdateColumns(map[string]any{
			"quota":     gorm.Expr("quota - ?", quota),
			"quota_out": gorm.Expr("quota_out + ?", quota),
		})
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
		result := tx.Model(model).
			Where("id = ? AND quota >= ?", targetId, delta).
			UpdateColumns(map[string]any{
				"quota":     gorm.Expr("quota - ?", delta),
				"quota_out": gorm.Expr("quota_out + ?", delta),
			})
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
			Reclaimed:  0,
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
		grant.Remaining = amount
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
// allocation is recorded so it can later be reclaimed.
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
			return ErrTenantQuotaInsufficient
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
			Reclaimed:  0,
			CreatedBy:  operatorId,
			CreatedAt:  common.GetTimestamp(),
			Remark:     remark,
		}
		if err := tx.Create(grant).Error; err != nil {
			return err
		}
		grant.Remaining = amount
		created = grant
		return nil
	})
	if err != nil {
		return nil, err
	}
	return created, nil
}

// ReclaimTenantQuota returns part of an allocation from the child account back
// to the source pool. Only quota that is still available from the allocation
// (FIFO remaining) can be reclaimed: top-ups, spent quota and user wallet
// balances are never touched.
func ReclaimTenantQuota(sourceType string, sourceId int, grantId int, amount int64, operatorId int, remark string) (*TenantQuotaGrant, error) {
	if !tenantQuotaSourceValid(sourceType) {
		return nil, ErrTenantQuotaInvalidSource
	}
	if err := validateTenantQuotaAmount(amount); err != nil {
		return nil, err
	}
	if grantId <= 0 {
		return nil, ErrTenantQuotaGrantNotFound
	}
	remark = normalizeTenantQuotaRemark(remark)
	var updated *TenantQuotaGrant
	err := DB.Transaction(func(tx *gorm.DB) error {
		source, err := lockTenantQuotaAccount(tx, sourceType, sourceId)
		if err != nil {
			return err
		}
		var grant TenantQuotaGrant
		err = lockForUpdate(tx).Where("id = ?", grantId).Take(&grant).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrTenantQuotaGrantNotFound
		}
		if err != nil {
			return err
		}
		if grant.Kind != TenantQuotaGrantKindAllocation || grant.SourceType != sourceType || grant.SourceId != sourceId {
			return ErrTenantQuotaReclaimNotAllowed
		}
		target, err := lockTenantQuotaAccount(tx, grant.TargetType, grant.TargetId)
		if err != nil {
			return err
		}
		if amount > grant.Amount-grant.Reclaimed || amount > target.Quota || amount > source.QuotaOut {
			return ErrTenantQuotaReclaimExceedsLimit
		}
		grants, err := loadTenantQuotaGrantsForBalance(tx, grant.TargetType, grant.TargetId)
		if err != nil {
			return err
		}
		remaining := tenantQuotaGrantRemainingMap(grants, target.Quota)[grant.Id]
		if amount > remaining {
			return ErrTenantQuotaReclaimExceedsLimit
		}
		if err := tx.Model(&TenantQuotaGrant{}).Where("id = ?", grant.Id).
			Update("reclaimed", gorm.Expr("reclaimed + ?", amount)).Error; err != nil {
			return err
		}
		if err := updateTenantQuotaAccount(tx, grant.TargetType, grant.TargetId, -amount, 0); err != nil {
			return err
		}
		if err := updateTenantQuotaAccount(tx, sourceType, sourceId, amount, -amount); err != nil {
			return err
		}
		grant.Reclaimed += amount
		grant.Remaining = remaining - amount
		updated = &grant
		return nil
	})
	if err != nil {
		return nil, err
	}
	return updated, nil
}

// ReclaimAllTenantQuotaForAccountTx returns every reclaimable allocation
// targeting the account back to its source pools and retires any remaining
// top-up balance. It is used when a member, project, team or organization is
// deleted or removed. The returned amount is the quota returned to parents.
func ReclaimAllTenantQuotaForAccountTx(tx *gorm.DB, targetType string, targetId int) (int64, error) {
	if _, err := tenantQuotaTargetModel(targetType); err != nil {
		return 0, err
	}
	var rows []tenantQuotaGrantSourceRow
	if err := tx.Model(&TenantQuotaGrant{}).
		Select("source_type", "source_id").
		Where("target_type = ? AND target_id = ? AND kind = ? AND source_type <> ?",
			targetType, targetId, TenantQuotaGrantKindAllocation, TenantQuotaSourceSystem).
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
	grants, err := loadTenantQuotaGrantsForBalance(tx, targetType, targetId)
	if err != nil {
		return 0, err
	}
	remainingByGrant := tenantQuotaGrantRemainingMap(grants, target.Quota)
	var retired int64
	var returned int64
	for _, grant := range grants {
		remaining := remainingByGrant[grant.Id]
		if remaining <= 0 {
			continue
		}
		if grant.Kind == TenantQuotaGrantKindAllocation && grant.SourceType != TenantQuotaSourceSystem && grant.SourceId > 0 {
			if err := tx.Model(&TenantQuotaGrant{}).Where("id = ?", grant.Id).
				Update("reclaimed", gorm.Expr("reclaimed + ?", remaining)).Error; err != nil {
				return 0, err
			}
			if err := updateTenantQuotaAccount(tx, grant.SourceType, grant.SourceId, remaining, -remaining); err != nil {
				return 0, err
			}
			retired += remaining
			returned += remaining
			continue
		}
		// Top-up quota has no parent pool; retire the remaining balance so the
		// deleted account leaves no outstanding grant.
		if err := tx.Model(&TenantQuotaGrant{}).Where("id = ?", grant.Id).
			Update("reclaimed", gorm.Expr("reclaimed + ?", remaining)).Error; err != nil {
			return 0, err
		}
		retired += remaining
	}
	if retired > 0 {
		if err := updateTenantQuotaAccount(tx, targetType, targetId, -retired, 0); err != nil {
			return 0, err
		}
	}
	return returned, nil
}

// ListTenantQuotaGrants returns grant ledger entries matching the query with
// their FIFO remaining amounts filled in.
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
	if err := annotateTenantQuotaGrantsRemaining(grants); err != nil {
		return nil, err
	}
	return grants, nil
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

// ResolveTenantQuotaTarget returns the quota account that pays for a tenant
// request. Service account keys consume the project, team or organization pool
// of the key; member keys consume the quota allocated to the member inside the
// key's scope. It returns ("", 0) when no tenant quota account applies.
func ResolveTenantQuotaTarget(organizationId, teamId, projectId int, isServiceAccount bool, userId int) (string, int) {
	if isServiceAccount {
		switch {
		case projectId > 0:
			return TenantQuotaTargetProject, projectId
		case teamId > 0:
			return TenantQuotaTargetTeam, teamId
		case organizationId > 0:
			return TenantQuotaTargetOrganization, organizationId
		default:
			return "", 0
		}
	}
	if userId <= 0 {
		return "", 0
	}
	switch {
	case projectId > 0:
		if member, err := GetProjectMember(projectId, userId); err == nil {
			return TenantQuotaTargetProjectMember, member.Id
		}
		if teamId > 0 {
			if member, err := GetTeamMember(teamId, userId); err == nil {
				return TenantQuotaTargetTeamMember, member.Id
			}
		}
	case teamId > 0:
		if member, err := GetTeamMember(teamId, userId); err == nil {
			return TenantQuotaTargetTeamMember, member.Id
		}
	case organizationId > 0:
		if member, err := GetOrganizationMember(organizationId, userId); err == nil {
			return TenantQuotaTargetOrganizationMember, member.Id
		}
	}
	return "", 0
}
