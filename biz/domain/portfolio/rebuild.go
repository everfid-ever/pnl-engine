package portfolio

import (
	"context"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
	"github.com/everfid-ever/pnl-engine/pkg/errorx"
	"github.com/everfid-ever/pnl-engine/types/errno"
)

// IProjectionRepository 是显式重建边界，在账户锁内读取不可变输入，
// 即使旧派生结果已经损坏也可重建；只更新派生结果和规则，保留输入与 data_version。
type IProjectionRepository interface {
	RebuildProjection(context.Context, string, string, func(Snapshot) (pnl.Projection, error)) (WriteResult, error)
}

// RebuildProjection 在账户锁内用当前规则完整重算派生结果，保留权威输入和 data_version。
// 即使旧派生行已损坏也可以重建，但输入哈希和规则版本复用仍会被校验。
func (s *PortfolioDomain) RebuildProjection(ctx context.Context, id string) (WriteResult, error) {
	if err := ctx.Err(); err != nil {
		return WriteResult{}, err
	}
	if err := checkAccount(id); err != nil {
		return WriteResult{}, err
	}
	storage, ok := s.storage.(IProjectionRepository)
	if !ok {
		return WriteResult{}, errorx.New(errno.CodeUnsupportedOperation, errno.ReasonRebuildUnsupported, "", "")
	}
	now, err := s.clock()
	if err != nil {
		return WriteResult{}, err
	}
	result, err := storage.RebuildProjection(ctx, id, s.rulesVersion, func(snap Snapshot) (pnl.Projection, error) {
		if snap.Account.ID != id {
			return pnl.Projection{}, errorx.New(errno.CodeInternalError, errno.ReasonInvalidSnapshot, "account_id", "")
		}
		// 同名规则不能偷偷改变内容；显式重建也不能绕过规则版本复用校验。
		if snap.Account.RulesVersion == s.rulesVersion && snap.Account.RulesDigest != "" && snap.Account.RulesDigest != s.rulesDigest {
			return pnl.Projection{}, errorx.New(errno.CodeValidationFailed, errno.ReasonRulesVersionReused, "rules_version", "")
		}
		if err := ctx.Err(); err != nil {
			return pnl.Projection{}, err
		}
		events, prices := rawInput(snap, nil, nil)
		calculationAt := acceptedTime(now, snap)
		if snap.Projection.Through.After(calculationAt) {
			calculationAt = snap.Projection.Through
		}
		projection, err := s.engine.Project(events, prices, calculationAt, s.limits.ProjectionRowsPerAccount)
		if err != nil {
			return pnl.Projection{}, classify(err)
		}
		if err := ctx.Err(); err != nil {
			return pnl.Projection{}, err
		}
		return projection, nil
	})
	if err != nil {
		return WriteResult{}, classify(err)
	}

	result.RulesDigest = s.rulesDigest
	result.AllocationPolicy = s.rules.TradeAllocation.Policy

	return result, classify(err)
}

// 回调不读取时钟：等待账户锁的请求可能读到比自身捕获时刻更新的已接受输入。
func acceptedTime(now time.Time, snap Snapshot) time.Time {
	if snap.Account.CreatedAt.After(now) {
		now = snap.Account.CreatedAt
	}
	for _, r := range snap.Events {
		if r.CreatedAt.After(now) {
			now = r.CreatedAt
		}
	}
	for _, r := range snap.Prices {
		if r.CreatedAt.After(now) {
			now = r.CreatedAt
		}
	}
	return now.UTC()
}
