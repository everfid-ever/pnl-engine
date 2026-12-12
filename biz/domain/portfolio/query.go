package portfolio

import (
	"context"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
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
	if s.rules.TradeAllocation != nil {
		m.RulesDigest = snap.Account.RulesDigest
		m.AllocationPolicy = s.rules.TradeAllocation.Policy
	}
	return m
}

// Analyze uses one fully audited snapshot. Sparse publications resume balances
// at the query boundary; the same Engine fills days and values every cutoff.
func (s *PortfolioDomain) Analyze(ctx context.Context, id string, query Query) (AnalysisResult, error) {
	if err := ctx.Err(); err != nil {
		return AnalysisResult{}, err
	}
	if (!query.Cumulative && (query.From == nil) != (query.To == nil)) || (query.Cumulative && query.From != nil) {
		return AnalysisResult{}, problem("VALIDATION_FAILED", "INVALID_DATE_RANGE", "from_date/to_date", "")
	}
	snap, err := s.snapshot(ctx, id)
	if err != nil {
		return AnalysisResult{}, err
	}
	// Capture after the consistent read, so a concurrent commit observed by that
	// read cannot be newer than a pre-read request clock on this process.
	now, err := s.clock()
	if err != nil {
		return AnalysisResult{}, err
	}
	if snap.Projection.From == nil {
		return AnalysisResult{}, problem("VALIDATION_FAILED", "NO_EVENTS", "", "")
	}
	from, to := utcDay(now).AddDate(0, 0, -30), utcDay(now)
	if query.Cumulative {
		from = *snap.Projection.From
		if query.To != nil {
			to = *query.To
		} else if !from.Before(to) {
			return AnalysisResult{}, problem("VALIDATION_FAILED", "NO_COMPLETE_DAYS", "", "")
		}
	} else if query.From == nil {
		if from.Before(*snap.Projection.From) {
			from = *snap.Projection.From
		}
		if !from.Before(to) {
			return AnalysisResult{}, problem("VALIDATION_FAILED", "NO_COMPLETE_DAYS", "", "")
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
	var value pnl.Valuation
	if snap.Sparse && snap.Projection.From != nil {
		value, err = s.engine.PositionsSparse(events, prices, now, cutoff, pnl.SparseState{From: *snap.Projection.From, Through: snap.Projection.Through, Assets: snap.AssetStates})
	} else {
		value, err = s.engine.Positions(events, prices, now, cutoff)
	}
	if err != nil {
		return PositionResult{}, classify(err)
	}
	if at != nil && snap.Projection.From == nil && cutoff.Before(now) {
		return PositionResult{}, problem("VALIDATION_FAILED", "NO_EVENTS", "at", "")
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

func (s *PortfolioDomain) Trades(ctx context.Context, id string, q TradeQuery) (TradeResult, error) {
	if q.Asset != "" && q.Symbol != "" {
		return TradeResult{}, problem("INVALID_REQUEST", "MUTUALLY_EXCLUSIVE_FILTERS", "asset/symbol", "")
	}
	if q.Asset != "" {
		if _, ok := s.rules.Assets[q.Asset]; !ok {
			return TradeResult{}, problem("VALIDATION_FAILED", "UNSUPPORTED_ASSET", "asset", "")
		}
	}
	if q.Symbol != "" {
		if _, ok := s.rules.Symbols[q.Symbol]; !ok {
			return TradeResult{}, problem("VALIDATION_FAILED", "UNSUPPORTED_SYMBOL", "symbol", "")
		}
	}
	r, err := s.Analyze(ctx, id, q.Query)
	if err != nil {
		return TradeResult{}, err
	}
	rows := []pnl.TradePNL{}
	scope := "all"
	if q.Asset != "" {
		scope = "asset"
	}
	if q.Symbol != "" {
		scope = "symbol"
	}
	source := r.Report.Trades
	if q.Asset != "" && s.rules.TradeAllocation != nil {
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

func (s *PortfolioDomain) Daily(ctx context.Context, id string, q Query, asset string) (DailyResult, error) {
	if asset != "" {
		if _, ok := s.rules.Assets[asset]; !ok {
			return DailyResult{}, problem("VALIDATION_FAILED", "UNSUPPORTED_ASSET", "asset", "")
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
