package portfolio

import (
	"context"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
)

// IProjectionRepository is the explicit maintenance boundary. It reads immutable
// inputs under the account lock even when existing projection rows are damaged.
// Only derived rows/rules change; data_version and all input records stay intact.
type IProjectionRepository interface {
	RebuildProjection(context.Context, string, string, func(Snapshot) (pnl.Projection, error)) (WriteResult, error)
}

func (s *PortfolioDomain) RebuildProjection(ctx context.Context, id string) (WriteResult, error) {
	if err := ctx.Err(); err != nil {
		return WriteResult{}, err
	}
	if err := checkAccount(id); err != nil {
		return WriteResult{}, err
	}
	storage, ok := s.storage.(IProjectionRepository)
	if !ok {
		return WriteResult{}, problem("UNAVAILABLE", "REBUILD_UNSUPPORTED", "", "")
	}
	now, err := s.clock()
	if err != nil {
		return WriteResult{}, err
	}
	result, err := storage.RebuildProjection(ctx, id, s.rulesVersion, func(snap Snapshot) (pnl.Projection, error) {
		if snap.Account.ID != id {
			return pnl.Projection{}, problem("INTERNAL_ERROR", "INVALID_SNAPSHOT", "account_id", "")
		}
		if snap.Account.RulesVersion == s.rulesVersion && snap.Account.RulesDigest != "" && snap.Account.RulesDigest != s.rulesDigest {
			return pnl.Projection{}, problem("VALIDATION_FAILED", "RULES_VERSION_REUSED", "rules_version", "")
		}
		if err := ctx.Err(); err != nil {
			return pnl.Projection{}, err
		}
		events, prices := rawInput(snap, nil, nil)
		calculationAt := acceptedTime(now, snap)
		if s.rules.TradeAllocation != nil && snap.Projection.Through.After(calculationAt) {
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
	if s.rules.TradeAllocation != nil {
		result.RulesDigest = s.rulesDigest
		result.AllocationPolicy = s.rules.TradeAllocation.Policy
	}
	return result, classify(err)
}

// No clock reads in callbacks: a waiting request may see a newer accepted input.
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
