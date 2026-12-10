package pnl

import "time"

type ICalculator interface {
	Analyze(Input) (Report, error)
	Project([]Event, []Price, time.Time, int) (Projection, error)
	Positions([]Event, []Price, time.Time, time.Time) (Valuation, error)
	ValidateEvent(Event, time.Time) error
	ValidatePrice(Price, time.Time) error
}

var _ ICalculator = (*Engine)(nil)
