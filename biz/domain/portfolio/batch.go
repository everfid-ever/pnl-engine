package portfolio

import (
	"context"
	"fmt"
	"reflect"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
)

// IBatchRepository 在一个已提交版本上读取实时状态，按持久化规则核对完整回放。
type IBatchRepository interface {
	CompareProjection(context.Context, string, func(CheckpointSnapshot) (pnl.Projection, error)) error
}

// BatchResult 保存已核对的历史窗口。恢复诊断随本次运行返回，
// 同一发布即使改用完整回放也只产生一份历史结果。
type BatchResult struct {
	AccountID       string         `json:"account_id"`
	DataVersion     uint64         `json:"data_version,string"`
	RulesVersion    string         `json:"rules_version"`
	RulesDigest     string         `json:"rules_digest"`
	PublicationHash string         `json:"publication_hash"`
	InputRoot       string         `json:"input_root"`
	Through         time.Time      `json:"through"`
	DenseAssetRows  int            `json:"dense_asset_rows"`
	DenseTradeRows  int            `json:"dense_trade_rows"`
	Reports         []pnl.Report   `json:"reports"`
	Recovery        RecoveryResult `json:"-"`
}

// Batch 以账户实际发布边界为准，调度时间不会把未发布的新日期写入历史。
func (s *PortfolioDomain) Batch(ctx context.Context, id string) (BatchResult, error) {
	if err := ctx.Err(); err != nil {
		return BatchResult{}, err
	}
	if err := checkAccount(id); err != nil {
		return BatchResult{}, err
	}
	repo, ok := s.storage.(IBatchRepository)
	if !ok {
		return BatchResult{}, fmt.Errorf("batch requires a projection repository")
	}
	var result BatchResult
	err := repo.CompareProjection(ctx, id, func(read CheckpointSnapshot) (pnl.Projection, error) {
		snap := read.Snapshot
		if err := s.ready(snap, id); err != nil {
			return pnl.Projection{}, err
		}
		result = BatchResult{
			AccountID: id, DataVersion: snap.Account.DataVersion, RulesVersion: s.rulesVersion,
			RulesDigest: s.rulesDigest, PublicationHash: read.PublicationHash, InputRoot: read.InputRoot,
			Through: snap.Projection.Through, Reports: []pnl.Report{},
		}
		// 新建账户尚无发布日，也没有可计算的历史窗口。
		if snap.Account.DataVersion == 0 && snap.Projection.Through.IsZero() {
			return pnl.Projection{}, nil
		}
		events, prices := rawInput(snap, nil, nil)
		now := acceptedTime(snap.Projection.Through, snap)
		full, err := s.engine.Project(events, prices, now, s.limits.ProjectionRowsPerAccount)
		if err != nil {
			return pnl.Projection{}, classify(err)
		}
		if !reflect.DeepEqual(full.From, snap.Projection.From) || !full.Through.Equal(snap.Projection.Through) {
			return pnl.Projection{}, fmt.Errorf("batch projection boundary mismatch")
		}
		// 检查点的来源覆盖已在仓储中重建。完整链还须与账户发布头相符；
		// 若检查点自身受损，仍可独立核对权威输入和实时投影。
		for _, rejected := range read.Rejected {
			if rejected.Reason == "INPUT_COVERAGE" {
				return pnl.Projection{}, fmt.Errorf("batch input coverage mismatch")
			}
		}
		if len(read.Rejected) == 0 && len(read.Checkpoints) > 0 {
			head := read.Checkpoints[len(read.Checkpoints)-1]
			if head.Source.Version != snap.Account.DataVersion || head.InputDigest != read.InputRoot || !head.AsOf.Equal(full.Through) {
				return pnl.Projection{}, fmt.Errorf("batch checkpoint head mismatch")
			}
		}
		if full.From == nil && read.InputRoot != sourceDigest("", snap.Account.DataVersion, snap.Events, snap.Prices) {
			return pnl.Projection{}, fmt.Errorf("batch input root mismatch")
		}
		result.DenseAssetRows, result.DenseTradeRows = len(full.Assets), len(full.Trades)
		// 检查点只用于核对恢复能力。拒绝不可信点后仍以独立回放为准，
		// 实时结果若与回放不符，整个账户的批结果都不会发布。
		result.Recovery, err = s.verifyRecovery(ctx, read, full, events, prices, now)
		if err != nil {
			return pnl.Projection{}, err
		}
		if full.From == nil {
			return full, nil
		}
		sparse := pnl.SparseState{From: *full.From, Through: full.Through, Assets: snap.AssetStates}
		// 按查询上限拆分完整 UTC 日。每个窗口独立链接收益，不能跨窗口相加。
		for from := *full.From; from.Before(full.Through); {
			if err := ctx.Err(); err != nil {
				return pnl.Projection{}, err
			}
			to := from.AddDate(0, 0, 366)
			if to.After(full.Through) {
				to = full.Through
			}
			input := pnl.Input{Events: events, Prices: prices, Now: now, From: from, To: to, At: to}
			report, err := s.engine.Analyze(input)
			if err != nil {
				return pnl.Projection{}, classify(err)
			}
			online, err := s.engine.AnalyzeSparse(input, sparse)
			if err != nil {
				return pnl.Projection{}, classify(err)
			}
			if !reflect.DeepEqual(report, online) {
				return pnl.Projection{}, fmt.Errorf("batch analysis mismatch: %s to %s", from.Format(time.DateOnly), to.Format(time.DateOnly))
			}
			result.Reports = append(result.Reports, report)
			from = to
		}
		return full, nil
	})
	if err != nil {
		return BatchResult{}, err
	}
	return result, ctx.Err()
}
