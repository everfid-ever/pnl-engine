package portfolio

import (
	"context"
	"errors"
	"reflect"
	"sort"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
)

// RecoverySnapshot is an explicit maintenance read. It verifies authoritative
// inputs even if derived result rows are damaged, and never repairs on read.
type ICheckpointRepository interface {
	RecoverySnapshot(context.Context, string) (CheckpointSnapshot, error)
}
type CheckpointSnapshot struct {
	Snapshot    Snapshot
	Checkpoints []pnl.Checkpoint
	Rejected    []CheckpointRejection
}
type CheckpointRejection struct {
	AsOf   *time.Time `json:"as_of"`
	Reason string     `json:"reason"`
}
type RecoveryResult struct {
	AccountID     string                `json:"account_id"`
	DataVersion   uint64                `json:"data_version"`
	RulesVersion  string                `json:"rules_version"`
	RulesDigest   string                `json:"rules_digest"`
	Verified      bool                  `json:"verified"`
	FullReplay    bool                  `json:"full_replay"`
	RecoveredFrom *time.Time            `json:"recovered_from"`
	Through       time.Time             `json:"through"`
	AssetRows     int                   `json:"asset_rows"`
	TradeRows     int                   `json:"trade_rows"`
	Rejected      []CheckpointRejection `json:"rejected"`
}

// VerifyRecovery deliberately also runs the reference calculation. It proves
// exact continuation and reports fallback without publishing any derived rows.
func (s *PortfolioDomain) VerifyRecovery(ctx context.Context, id string) (RecoveryResult, error) {
	if err := ctx.Err(); err != nil {
		return RecoveryResult{}, err
	}
	if err := checkAccount(id); err != nil {
		return RecoveryResult{}, err
	}
	storage, ok := s.storage.(ICheckpointRepository)
	if !ok {
		return RecoveryResult{}, problem("UNAVAILABLE", "RECOVERY_UNSUPPORTED", "", "")
	}
	read, err := storage.RecoverySnapshot(ctx, id)
	if err != nil {
		return RecoveryResult{}, classify(err)
	}
	snap := read.Snapshot
	if err := s.readyAccount(snap.Account, id); err != nil {
		return RecoveryResult{}, err
	}
	now, err := s.clock()
	if err != nil {
		return RecoveryResult{}, err
	}
	events, prices := rawInput(snap, nil, nil)
	now = acceptedTime(now, snap)
	full, err := s.engine.Project(events, prices, now, s.limits.ProjectionRowsPerAccount)
	if err != nil {
		return RecoveryResult{}, classify(err)
	}
	result := RecoveryResult{AccountID: id, DataVersion: snap.Account.DataVersion, RulesVersion: s.rulesVersion, RulesDigest: s.rulesDigest, Through: full.Through, Rejected: append([]CheckpointRejection{}, read.Rejected...)}
	candidates := append([]pnl.Checkpoint{}, read.Checkpoints...)
	sort.Slice(candidates, func(i, j int) bool { return candidates[i].AsOf.After(candidates[j].AsOf) })
	for _, cp := range candidates {
		if err := ctx.Err(); err != nil {
			return RecoveryResult{}, err
		}
		var tail pnl.Projection
		var err error
		reference, found := referenceCheckpoint(full, cp)
		if !found || !matchesCheckpoint(full, reference) {
			err = &pnl.Error{Reason: "INVALID_CHECKPOINT", Field: "reference_mismatch"}
		} else {
			tail, err = s.engine.ResumeProjection(events, prices, now, s.limits.ProjectionRowsPerAccount, reference)
		}
		if err == nil && !reflect.DeepEqual(tail, projectionTail(full, cp.AsOf)) {
			err = &pnl.Error{Reason: "INVALID_CHECKPOINT", Field: "reference_mismatch"}
		}
		if err != nil {
			var invalid *pnl.Error
			if !errors.As(err, &invalid) || invalid.Reason != "INVALID_CHECKPOINT" {
				return RecoveryResult{}, classify(err)
			}
			at := cp.AsOf
			result.Rejected = append(result.Rejected, CheckpointRejection{&at, invalid.Field})
			continue
		}
		at := cp.AsOf
		result.Verified = true
		result.RecoveredFrom = &at
		result.AssetRows, result.TradeRows = len(tail.Assets), len(tail.Trades)
		return result, ctx.Err()
	}
	result.Verified, result.FullReplay = true, true
	result.AssetRows, result.TradeRows = len(full.Assets), len(full.Trades)
	reason := "NO_VALID_CHECKPOINT"
	if s.rules.TradeAllocation == nil {
		reason = "M1_REFERENCE_ONLY"
	}
	result.Rejected = append(result.Rejected, CheckpointRejection{nil, reason})
	return result, ctx.Err()
}
func projectionTail(full pnl.Projection, at time.Time) pnl.Projection {
	tail := full
	tail.Assets, tail.Trades, tail.Checkpoints = []pnl.AssetSnapshot{}, []pnl.TradeSnapshot{}, nil
	for _, a := range full.Assets {
		if a.AsOf.After(at) {
			tail.Assets = append(tail.Assets, a)
		}
	}
	for _, t := range full.Trades {
		if t.AsOf.After(at) {
			tail.Trades = append(tail.Trades, t)
		}
	}
	for _, cp := range full.Checkpoints {
		if cp.AsOf.After(at) {
			tail.Checkpoints = append(tail.Checkpoints, cp)
		}
	}
	return tail
}

func matchesCheckpoint(full pnl.Projection, candidate pnl.Checkpoint) bool {
	for _, cp := range full.Checkpoints {
		if cp.AsOf.Equal(candidate.AsOf) {
			return reflect.DeepEqual(cp, candidate)
		}
	}
	return false
}

func referenceCheckpoint(full pnl.Projection, cp pnl.Checkpoint) (pnl.Checkpoint, bool) {
	if cp.SchemaVersion == pnl.CheckpointSchema {
		return cp, true
	}
	for _, expected := range full.Checkpoints {
		if expected.AsOf.Equal(cp.AsOf) {
			cp.SchemaVersion = pnl.CheckpointSchema
			cp.Source = nil
			cp.InputDigest = expected.InputDigest
			cp.EventRecords = expected.EventRecords
			cp.PriceRecords = expected.PriceRecords
			cp.PreviousDigest = expected.PreviousDigest
			var err error
			cp.Digest, _, err = pnl.CheckpointDigest(cp)
			return cp, err == nil
		}
	}
	return cp, false
}
