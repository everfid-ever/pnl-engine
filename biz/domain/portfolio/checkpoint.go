package portfolio

import (
	"context"
	"errors"
	"reflect"
	"sort"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
	"github.com/everfid-ever/pnl-engine/pkg/errorx"
	"github.com/everfid-ever/pnl-engine/types/errno"
)

// RecoverySnapshot 是显式维护读取，即使派生结果损坏也必须校验权威输入。
// 读取本身不执行修复。
type ICheckpointRepository interface {
	RecoverySnapshot(context.Context, string) (CheckpointSnapshot, error)
}
type CheckpointSnapshot struct {
	Snapshot                   Snapshot
	PublicationHash, InputRoot string
	Checkpoints                []pnl.Checkpoint
	Rejected                   []CheckpointRejection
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

// VerifyRecovery 同时执行完整参考回放，逐项证明接续结果精确一致。
// 返回恢复或回退情况，不发布任何派生结果。
func (s *PortfolioDomain) VerifyRecovery(ctx context.Context, id string) (RecoveryResult, error) {
	if err := ctx.Err(); err != nil {
		return RecoveryResult{}, err
	}
	if err := checkAccount(id); err != nil {
		return RecoveryResult{}, err
	}
	storage, ok := s.storage.(ICheckpointRepository)
	if !ok {
		return RecoveryResult{}, errorx.New(errno.CodeUnsupportedOperation, errno.ReasonRecoveryUnsupported, "", "")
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
	// 先计算独立的完整参考结果，再按时间倒序尝试候选检查点。
	// 摘要正确只证明内容一致，不能代替金融状态与完整参考的逐项比较；
	// 第一个能精确续算到同一尾部结果的检查点才被接受。
	full, err := s.engine.Project(events, prices, now, s.limits.ProjectionRowsPerAccount)
	if err != nil {
		return RecoveryResult{}, classify(err)
	}
	return s.verifyRecovery(ctx, read, full, events, prices, now)
}

// verifyRecovery 复用调用方已经算出的完整参考，确保恢复校验与批处理看到同一版本。
func (s *PortfolioDomain) verifyRecovery(ctx context.Context, read CheckpointSnapshot, full pnl.Projection, events []pnl.Event, prices []pnl.Price, now time.Time) (RecoveryResult, error) {
	snap := read.Snapshot
	result := RecoveryResult{AccountID: snap.Account.ID, DataVersion: snap.Account.DataVersion, RulesVersion: s.rulesVersion, RulesDigest: s.rulesDigest, Through: full.Through, Rejected: append([]CheckpointRejection{}, read.Rejected...)}
	candidates := append([]pnl.Checkpoint{}, read.Checkpoints...)
	sort.Slice(candidates, func(i, j int) bool { return candidates[i].AsOf.After(candidates[j].AsOf) })
	for _, cp := range candidates {
		if err := ctx.Err(); err != nil {
			return RecoveryResult{}, err
		}
		var tail pnl.Projection
		var err error
		reference, matches := referenceCheckpoint(full, cp)
		if !matches {
			err = &pnl.Error{Reason: errno.ReasonInvalidCheckpoint, Field: "reference_mismatch"}
		} else {
			tail, err = s.engine.ResumeProjection(events, prices, now, s.limits.ProjectionRowsPerAccount, reference)
		}
		if err == nil && !reflect.DeepEqual(tail, projectionTail(full, cp.AsOf)) {
			err = &pnl.Error{Reason: errno.ReasonInvalidCheckpoint, Field: "reference_mismatch"}
		}
		if err != nil {
			var invalid *pnl.Error
			if !errors.As(err, &invalid) || invalid.Reason != errno.ReasonInvalidCheckpoint {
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

func referenceCheckpoint(full pnl.Projection, cp pnl.Checkpoint) (pnl.Checkpoint, bool) {
	if cp.SchemaVersion != pnl.CheckpointSchema || cp.Source == nil {
		return cp, false
	}

	for _, expected := range full.Checkpoints {
		if expected.AsOf.Equal(cp.AsOf) {
			// 这里只归一发布来源、输入覆盖和检查点链元数据，以便和纯参考回放比较。
			// 实际数量、累计成本、费用、估值与收益链接不得被参考值覆盖。
			cp.Source = expected.Source
			cp.InputDigest = expected.InputDigest
			cp.EventRecords = expected.EventRecords
			cp.PriceRecords = expected.PriceRecords
			cp.PreviousDigest = expected.PreviousDigest
			var err error
			cp.Digest, _, err = pnl.CheckpointDigest(cp)
			return cp, err == nil && reflect.DeepEqual(expected, cp)
		}
	}
	return cp, false
}
