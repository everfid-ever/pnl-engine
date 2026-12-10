package service

import (
	"context"
	"regexp"
	"sort"
	"time"

	"github.com/everfid-ever/pnl-engine/internal/pnl"
)

func cloneRules(r pnl.Rules) pnl.Rules {
	c := r
	c.Assets = make(map[string]pnl.AssetRules, len(r.Assets))
	c.Symbols = make(map[string]pnl.SymbolRules, len(r.Symbols))
	for k, v := range r.Assets {
		c.Assets[k] = v
	}
	for k, v := range r.Symbols {
		c.Symbols[k] = v
	}
	return c
}
func (s *Service) Configuration() (pnl.Rules, Limits) { return cloneRules(s.rules), s.limits }

type ReadinessStorage interface{ Check(context.Context) error }

func (s *Service) Ready(ctx context.Context) error {
	storage, ok := s.storage.(ReadinessStorage)
	if !ok {
		return problem("UNAVAILABLE", "READINESS_UNSUPPORTED", "", "")
	}
	if err := storage.Check(ctx); err != nil {
		return classify(err)
	}
	accounts, err := s.ListAccounts(ctx)
	if err != nil {
		return err
	}
	for _, a := range accounts {
		if _, err := s.snapshot(ctx, a.ID); err != nil {
			return err
		}
	}
	return ctx.Err()
}

type EventQuery struct {
	ID             string
	History        bool
	Page, PageSize int
	Version        *uint64
}
type ListedEvent struct {
	EventRecord
	IsLatest bool
}
type EventPage struct {
	Meta                  ReadMeta
	Items                 []ListedEvent
	Total, Page, PageSize int
}

var eventIDSyntax = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,95}$`)

func (s *Service) Events(ctx context.Context, id string, q EventQuery) (EventPage, error) {
	if q.Page < 1 || q.PageSize < 1 || q.PageSize > 500 || (q.Page > 1 && q.Version == nil) || (q.ID != "" && !eventIDSyntax.MatchString(q.ID)) {
		return EventPage{}, problem("INVALID_REQUEST", "INVALID_PAGINATION", "", "")
	}
	snap, err := s.snapshot(ctx, id)
	if err != nil {
		return EventPage{}, err
	}
	if q.Version != nil && *q.Version != snap.Account.DataVersion {
		return EventPage{}, problem("DATA_CHANGED", "SNAPSHOT_VERSION", "data_version", "")
	}
	latest := make(map[string]uint32)
	for _, r := range snap.Events {
		if r.Event.Revision > latest[r.Event.ID] {
			latest[r.Event.ID] = r.Event.Revision
		}
	}
	rows := []ListedEvent{}
	for _, r := range snap.Events {
		isLatest := r.Event.Revision == latest[r.Event.ID]
		if (q.ID == "" || q.ID == r.Event.ID) && (q.History || isLatest) {
			rows = append(rows, ListedEvent{r, isLatest})
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		a, b := rows[i].Event, rows[j].Event
		if a.ID == b.ID {
			return a.Revision < b.Revision
		}
		return a.ID < b.ID
	})
	page := EventPage{Meta: s.meta(snap), Items: []ListedEvent{}, Total: len(rows), Page: q.Page, PageSize: q.PageSize}
	if q.Page-1 <= len(rows)/q.PageSize {
		start := (q.Page - 1) * q.PageSize
		if start < len(rows) {
			end := min(start+q.PageSize, len(rows))
			page.Items = rows[start:end]
		}
	}
	if err := ctx.Err(); err != nil {
		return EventPage{}, err
	}
	return page, nil
}

type AllocationResult struct {
	Meta   ReadMeta
	At     time.Time
	Equity *pnl.Decimal
	Items  []pnl.Allocation
	Issues []pnl.Issue
}

func (s *Service) Allocation(ctx context.Context, id string, at *time.Time) (AllocationResult, error) {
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

func (s *Service) Trades(ctx context.Context, id string, q TradeQuery) (TradeResult, error) {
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
	for _, row := range r.Report.Trades {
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

func (s *Service) Daily(ctx context.Context, id string, q Query, asset string) (DailyResult, error) {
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
