package service

import (
	"context"
	"time"

	"github.com/everfid-ever/pnl-engine/internal/pnl"
)

type Query struct {
	From, To, At *time.Time
	Cumulative   bool
}
type ReadMeta struct {
	AccountID    string
	DataVersion  uint64
	RulesVersion string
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
func (s *Service) meta(snap Snapshot) ReadMeta {
	return ReadMeta{snap.Account.ID, snap.Account.DataVersion, s.rulesVersion}
}

// Analyze currently uses the full M0 reference on one loaded snapshot. The
// committed header supplies the effective analysis start; no second read occurs.
func (s *Service) Analyze(ctx context.Context, id string, query Query) (AnalysisResult, error) {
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
	report, err := s.engine.Analyze(pnl.Input{Now: now, From: from, To: to, At: at, Events: events, Prices: prices})
	if err != nil {
		return AnalysisResult{}, classify(err)
	}
	if err := ctx.Err(); err != nil {
		return AnalysisResult{}, err
	}
	return AnalysisResult{Meta: s.meta(snap), Report: report}, nil
}

func (s *Service) Positions(ctx context.Context, id string, at *time.Time) (PositionResult, error) {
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
	value, err := s.engine.Positions(events, prices, now, cutoff)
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
