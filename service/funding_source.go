package service

import (
	"errors"
	"time"

	"github.com/QuantumNous/new-api/model"
)

// ---------------------------------------------------------------------------
// FundingSource — 资金来源接口（钱包 or 订阅）
// ---------------------------------------------------------------------------

// FundingSource 抽象了预扣费的资金来源。
type FundingSource interface {
	// Source 返回资金来源标识："wallet" 或 "subscription"
	Source() string
	// PreConsume 从该资金来源预扣 amount 额度
	PreConsume(amount int) error
	// Settle 在同一事务内调整资金来源和令牌（正数补扣，负数退还）
	Settle(delta int, token *model.SettlementToken) error
	// Refund 退还所有预扣费
	Refund() error
}

// ---------------------------------------------------------------------------
// WalletFunding — 钱包资金来源实现
// ---------------------------------------------------------------------------

// ErrInsufficientWalletQuota 钱包原子预扣失败（余额不足），未发生任何扣减。
// BillingSession 据此映射为 ErrorCodeInsufficientUserQuota，
// 使 wallet_first 等计费偏好可以回退到订阅。
var ErrInsufficientWalletQuota = errors.New("wallet quota insufficient")

type WalletFunding struct {
	userId   int
	consumed int // 实际预扣的用户额度
}

func (w *WalletFunding) Source() string { return BillingSourceWallet }

func (w *WalletFunding) PreConsume(amount int) error {
	if amount <= 0 {
		return nil
	}
	reserved, err := model.TryReserveUserQuota(w.userId, amount)
	if err != nil {
		return err
	}
	if !reserved {
		return ErrInsufficientWalletQuota
	}
	// 发送前补扣会再次预扣，累加后退款才能退回全部预扣。
	w.consumed += amount
	return nil
}

func (w *WalletFunding) Settle(delta int, token *model.SettlementToken) error {
	return model.SettleWalletQuota(w.userId, delta, token)
}

func (w *WalletFunding) Refund() error {
	if w.consumed <= 0 {
		return nil
	}
	// IncreaseUserQuota 是 quota += N 的非幂等操作，不能重试，否则会多退额度。
	// 订阅的 RefundSubscriptionPreConsume 有 requestId 幂等保护所以可以重试。
	return model.IncreaseUserQuota(w.userId, w.consumed, false)
}

// ---------------------------------------------------------------------------
// SubscriptionFunding — 订阅资金来源实现
// ---------------------------------------------------------------------------

type SubscriptionFunding struct {
	requestId      string
	userId         int
	modelName      string
	amount         int64 // 预扣的订阅额度（subConsume）
	subscriptionId int
	preConsumed    int64
	settledDelta   int64
	// 以下字段在 PreConsume 成功后填充，供 RelayInfo 同步使用
	AmountTotal     int64
	AmountUsedAfter int64
	PlanId          int
	PlanTitle       string
}

func (s *SubscriptionFunding) Source() string { return BillingSourceSubscription }

func (s *SubscriptionFunding) PreConsume(_ int) error {
	// amount 参数被忽略，使用内部 s.amount（已在构造时根据 preConsumedQuota 计算）
	res, err := model.PreConsumeUserSubscription(s.requestId, s.userId, s.modelName, 0, s.amount)
	if err != nil {
		return err
	}
	s.subscriptionId = res.UserSubscriptionId
	s.preConsumed = res.PreConsumed
	s.AmountTotal = res.AmountTotal
	s.AmountUsedAfter = res.AmountUsedAfter
	// 获取订阅计划信息
	if planInfo, err := model.GetSubscriptionPlanInfoByUserSubscriptionId(res.UserSubscriptionId); err == nil && planInfo != nil {
		s.PlanId = planInfo.PlanId
		s.PlanTitle = planInfo.PlanTitle
	}
	return nil
}

func (s *SubscriptionFunding) Settle(delta int, token *model.SettlementToken) error {
	applied, err := model.SettleSubscriptionQuota(s.subscriptionId, int64(delta), token)
	if err != nil {
		return err
	}
	s.settledDelta = applied
	return nil
}

func (s *SubscriptionFunding) Refund() error {
	if s.preConsumed <= 0 {
		return nil
	}
	return refundWithRetry(func() error {
		return model.RefundSubscriptionPreConsume(s.requestId)
	})
}

// ---------------------------------------------------------------------------
// TenantQuotaFunding — 租户额度池资金来源实现（组织/团队/项目/成员分配额度）
// ---------------------------------------------------------------------------

// ErrInsufficientTenantQuota 租户额度池原子预扣失败（余额不足），未发生任何扣减。
// 租户维度密钥只消耗分配额度，不足时直接拒绝，不回退用户钱包或订阅。
var ErrInsufficientTenantQuota = errors.New("tenant quota insufficient")

type TenantQuotaFunding struct {
	targetType string
	targetId   int
	consumed   int // 实际预扣的租户额度
}

func (t *TenantQuotaFunding) Source() string { return BillingSourceTenant }

func (t *TenantQuotaFunding) PreConsume(amount int) error {
	if amount <= 0 {
		return nil
	}
	reserved, err := model.TryReserveTenantQuota(t.targetType, t.targetId, amount)
	if err != nil {
		return err
	}
	if !reserved {
		return ErrInsufficientTenantQuota
	}
	// 发送前补扣会再次预扣，累加后退款才能退回全部预扣。
	t.consumed += amount
	return nil
}

func (t *TenantQuotaFunding) Settle(delta int, token *model.SettlementToken) error {
	return model.SettleTenantQuota(t.targetType, t.targetId, delta, token)
}

func (t *TenantQuotaFunding) Refund() error {
	if t.consumed <= 0 {
		return nil
	}
	// IncreaseTenantQuota 是 quota += N 的非幂等操作，不能重试，否则会多退额度。
	if err := model.IncreaseTenantQuota(t.targetType, t.targetId, t.consumed); err != nil {
		return err
	}
	t.consumed = 0
	return nil
}

// ---------------------------------------------------------------------------
// TokenOnlyFunding — 仅令牌额度的资金来源（Service Account Key）
// ---------------------------------------------------------------------------

// TokenOnlyFunding 用于不属于任何用户的服务账号密钥（token.UserId == 0）。
// 这类密钥没有用户钱包或订阅，所有扣费只通过令牌额度完成。
type TokenOnlyFunding struct{}

func (t *TokenOnlyFunding) Source() string       { return BillingSourceTokenOnly }
func (t *TokenOnlyFunding) PreConsume(int) error { return nil }
func (t *TokenOnlyFunding) Settle(delta int, token *model.SettlementToken) error {
	return model.SettleTokenQuota(delta, token)
}
func (t *TokenOnlyFunding) Refund() error { return nil }

// refundWithRetry 尝试多次执行退款操作以提高成功率，只能用于基于事务的退款函数！！！！！！
// try to refund with retries, only for refund functions based on transactions!!!
func refundWithRetry(fn func() error) error {
	if fn == nil {
		return nil
	}
	const maxAttempts = 3
	var lastErr error
	for i := range maxAttempts {
		if err := fn(); err == nil {
			return nil
		} else {
			lastErr = err
		}
		if i < maxAttempts-1 {
			time.Sleep(time.Duration(200*(i+1)) * time.Millisecond)
		}
	}
	return lastErr
}
