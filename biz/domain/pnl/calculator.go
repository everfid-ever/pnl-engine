package pnl

import "time"

type ICalculator interface {
	AppendProjection(AppendInput) (Projection, error)
	Analyze(Input) (Report, error)
	AnalyzeSparse(Input, SparseState) (Report, error)
	PositionsSparse([]Event, []Price, time.Time, time.Time, SparseState) (Valuation, error)
	Project([]Event, []Price, time.Time, int) (Projection, error)
	ResumeProjection([]Event, []Price, time.Time, int, Checkpoint) (Projection, error)
	Positions([]Event, []Price, time.Time, time.Time) (Valuation, error)
	ValidateEvent(Event, time.Time) error
	ValidatePrice(Price, time.Time) error
}

var _ ICalculator = (*Engine)(nil)
