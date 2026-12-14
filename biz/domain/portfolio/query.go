package portfolio

import (
	"context"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
	"github.com/everfid-ever/pnl-engine/pkg/errorx"
	"github.com/everfid-ever/pnl-engine/types/enum"
	"github.com/everfid-ever/pnl-engine/types/errno"
)

type Query struct {
	From, To, At *time.Time
	Cumulative   bool
}
type ReadMeta struct {
	RulesDigest, AllocationPolicy string
	AccountID                     string
	DataVersion                   uint64
	RulesVersion                  string
}
type AnalysisResult struct {
	Meta   ReadMeta
	Report pnl.Report
}
type PositionResult struct {
	Meta      ReadMeta
	Valuation pnl.Valuation
}

func utcDay(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}
func (s *PortfolioDomain) meta(snap Snapshot) ReadMeta {
	m := ReadMeta{AccountID: snap.Account.ID, DataVersion: snap.Account.DataVersion, RulesVersion: s.rulesVersion}

	m.RulesDigest = snap.Account.RulesDigest
	m.AllocationPolicy = s.rules.TradeAllocation.Policy

	return m
}

// Analyze 使用一次完整校验的账户快照。稀疏发布从查询边界附近的状态恢复余额，
// 再由同一引擎补齐每日结果，并对每个截止点重新估值。
func (s *PortfolioDomain) Analyze(ctx context.Context, id string, query Query) (AnalysisResult, error) {
	if err := ctx.Err(); err != nil {
		return AnalysisResult{}, err
	}
	// 查询窗口规则：普通查询必须同时给 from/to 或都省略；
	// 累计模式不接受 from，只从投影起点累计，允许单独给 to。
	if (!query.Cumulative && (query.From == nil) != (query.To == nil)) || (query.Cumulative && query.From != nil) {
		return AnalysisResult{}, errorx.New(errno.CodeValidationFailed, errno.ReasonInvalidDateRange, "from_date/to_date", "")
	}
	snap, err := s.snapshot(ctx, id)
	if err != nil {
		return AnalysisResult{}, err
	}
	// 在一致性读取后捕获查询时钟，避免读到的并发提交比本请求的时钟更新。
	now, err := s.clock()
	if err != nil {
		return AnalysisResult{}, err
	}
	if snap.Projection.From == nil {
		return AnalysisResult{}, errorx.New(errno.CodeValidationFailed, errno.ReasonNoEvents, "", "")
	}
	// 缺省取最近 30 个完整 UTC 日，而不是从投影起点开始，
	// 避免默认查询随历史数据增长而变慢。
	from, to := utcDay(now).AddDate(0, 0, -30), utcDay(now)
	if query.Cumulative {
		// 累计模式从投影起点开始；to 省略时到今天之前，至少需要一个完整日。
		from = *snap.Projection.From
		if query.To != nil {
			to = *query.To
		} else if !from.Before(to) {
			return AnalysisResult{}, errorx.New(errno.CodeValidationFailed, errno.ReasonNoCompleteDays, "", "")
		}
	} else if query.From == nil {
		// 默认窗口不能早于投影起点；没有完整日时明确失败，不能返回空序列冒充零收益。
		if from.Before(*snap.Projection.From) {
			from = *snap.Projection.From
		}
		if !from.Before(to) {
			return AnalysisResult{}, errorx.New(errno.CodeValidationFailed, errno.ReasonNoCompleteDays, "", "")
		}
	} else {
		from, to = *query.From, *query.To
	}
	at := now
	if query.At != nil {
		at = *query.At
	}
	events, prices := rawInput(snap, nil, nil)
	input := pnl.Input{Now: now, From: from, To: to, At: at, Events: events, Prices: prices}
	var report pnl.Report
	if snap.Sparse {
		// 稀疏发布只保存边界状态和之后的事件/价格；
		// 恢复余额后仍走同一引擎，逐日重新估值，结果与完整回放一致。
		report, err = s.engine.AnalyzeSparse(input, pnl.SparseState{From: *snap.Projection.From, Through: snap.Projection.Through, Assets: snap.AssetStates})
	} else {
		report, err = s.engine.Analyze(input)
	}
	if err != nil {
		return AnalysisResult{}, classify(err)
	}
	if err := ctx.Err(); err != nil {
		return AnalysisResult{}, err
	}
	return AnalysisResult{Meta: s.meta(snap), Report: report}, nil
}

func (s *PortfolioDomain) Positions(ctx context.Context, id string, at *time.Time) (PositionResult, error) {
	if err := ctx.Err(); err != nil {
		return PositionResult{}, err
	}
	snap, err := s.snapshot(ctx, id)
	if err != nil {
		return PositionResult{}, err
	}
	now, err := s.clock()
	if err != nil {
		return PositionResult{}, err
	}
	cutoff := now
	if at != nil {
		cutoff = *at
	}
	events, prices := rawInput(snap, nil, nil)
	// 截止点缺省为请求时钟；稀疏账户从边界状态恢复持仓，
	// 数量已知但缺价时保留数量并把市值/权益标记为未知。
	var value pnl.Valuation
	if snap.Sparse && snap.Projection.From != nil {
		value, err = s.engine.PositionsSparse(events, prices, now, cutoff, pnl.SparseState{From: *snap.Projection.From, Through: snap.Projection.Through, Assets: snap.AssetStates})
	} else {
		value, err = s.engine.Positions(events, prices, now, cutoff)
	}
	if err != nil {
		return PositionResult{}, classify(err)
	}
	// 空账户请求历史时点没有可回放的余额起点，不能把“不存在”当成“零持仓”。
	if at != nil && snap.Projection.From == nil && cutoff.Before(now) {
		return PositionResult{}, errorx.New(errno.CodeValidationFailed, errno.ReasonNoEvents, "at", "")
	}
	if err := ctx.Err(); err != nil {
		return PositionResult{}, err
	}
	return PositionResult{Meta: s.meta(snap), Valuation: value}, nil
}

type AllocationResult struct {
	Meta   ReadMeta
	At     time.Time
	Equity *pnl.Decimal
	Items  []pnl.Allocation
	Issues []pnl.Issue
}

// Allocation 在持仓估值之上计算资产占比；账户权益未知时占比也未知，
// 不能用部分资产的市值做局部归一化。
func (s *PortfolioDomain) Allocation(ctx context.Context, id string, at *time.Time) (AllocationResult, error) {
	r, err := s.Positions(ctx, id, at)
	if err != nil {
		return AllocationResult{}, err
	}
	rows, err := pnl.Allocations(r.Valuation)
	if err != nil {
		return AllocationResult{}, classify(err)
	}
	return AllocationResult{r.Meta, r.Valuation.At, r.Valuation.Equity, rows, r.Valuation.Issues}, nil
}

type TradeQuery struct {
	Query
	Asset, Symbol string
}
type TradeResult struct {
	Meta            ReadMeta
	From, To, Scope string
	Items           []pnl.TradePNL
	Totals          pnl.TradeTotals
	Issues          []pnl.Issue
}

// Trades 返回交易统计。asset 维度按单资产跨币对聚合，symbol 维度按单币对聚合；
// 两者互斥，且都必须是当前规则已配置的维度。
func (s *PortfolioDomain) Trades(ctx context.Context, id string, q TradeQuery) (TradeResult, error) {
	if q.Asset != "" && q.Symbol != "" {
		return TradeResult{}, errorx.New(errno.CodeInvalidRequest, errno.ReasonMutuallyExclusiveFilters, "asset/symbol", "")
	}
	if q.Asset != "" {
		if _, ok := s.rules.Assets[q.Asset]; !ok {
			return TradeResult{}, errorx.New(errno.CodeValidationFailed, errno.ReasonUnsupportedAsset, "asset", "")
		}
	}
	if q.Symbol != "" {
		if _, ok := s.rules.Symbols[q.Symbol]; !ok {
			return TradeResult{}, errorx.New(errno.CodeValidationFailed, errno.ReasonUnsupportedSymbol, "symbol", "")
		}
	}
	r, err := s.Analyze(ctx, id, q.Query)
	if err != nil {
		return TradeResult{}, err
	}
	rows := []pnl.TradePNL{}
	scope := enum.ScopeAll
	if q.Asset != "" {
		scope = enum.ScopeAsset
	}
	if q.Symbol != "" {
		scope = enum.ScopeSymbol
	}
	// 汇总均价只在各自维度内有效，不能跨币对重新配对买卖数量。
	source := r.Report.Trades
	if q.Asset != "" && true {
		source = r.Report.AssetTrades
	}
	for _, row := range source {
		if (q.Asset == "" || q.Asset == row.Asset) && (q.Symbol == "" || q.Symbol == row.Symbol) {
			rows = append(rows, row)
		}
	}
	totals, issues, err := pnl.SummarizeTrades(rows)
	if err != nil {
		return TradeResult{}, classify(err)
	}
	return TradeResult{r.Meta, r.Report.Summary.From, r.Report.Summary.To, scope, rows, totals, issues}, nil
}

type DailyResult struct {
	Meta     ReadMeta
	From, To string
	Asset    *string
	Items    []pnl.DailyPoint
}

// Daily 返回账户日序列；指定 asset 时切换到该资产独立的日序列，
// 单资产收益率不能从账户日收益中拆分或汇总。
func (s *PortfolioDomain) Daily(ctx context.Context, id string, q Query, asset string) (DailyResult, error) {
	if asset != "" {
		if _, ok := s.rules.Assets[asset]; !ok {
			return DailyResult{}, errorx.New(errno.CodeValidationFailed, errno.ReasonUnsupportedAsset, "asset", "")
		}
	}
	r, err := s.Analyze(ctx, id, q)
	if err != nil {
		return DailyResult{}, err
	}
	result := DailyResult{Meta: r.Meta, From: r.Report.Summary.From, To: r.Report.Summary.To, Items: r.Report.Daily}
	if asset != "" {
		result.Asset = &asset
		result.Items = r.Report.AssetDaily[asset]
	}
	return result, nil
}
