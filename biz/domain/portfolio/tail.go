package portfolio

import (
	"time"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
)

// TailPlan is a bound on a safe checkpoint, not a guessed price-expiry window.
// Event instants allow equality; price observations require a strict predecessor.
type TailPlan struct {
	Before    time.Time
	Inclusive bool
}

func historicalPlan(snap AppendSnapshot, events []EventRecord, prices []PriceRecord) *TailPlan {
	if snap.Projection.From == nil {
		return nil
	}
	plan := &TailPlan{}
	constrain := func(at time.Time, inclusive bool) {
		if plan.Before.IsZero() || at.Before(plan.Before) {
			plan.Before, plan.Inclusive = at, inclusive
		} else if at.Equal(plan.Before) {
			plan.Inclusive = plan.Inclusive && inclusive
		}
	}
	latest := map[string]pnl.Event{}
	for _, row := range snap.KnownEvents {
		if row.Event.Revision > latest[row.Event.ID].Revision {
			latest[row.Event.ID] = row.Event
		}
	}
	for _, row := range events {
		next := row.Event
		old, exists := latest[next.ID]
		if next.Type == pnl.Opening || (exists && old.Type == pnl.Opening) {
			return nil
		}
		if exists && old.Type != pnl.Void {
			// A removed/moved first-day record can advance the analysis origin. The
			// complete path determines the new origin and validates global OPENING.
			if utcDay(old.OccurredAt).Equal(*snap.Projection.From) && (next.Type == pnl.Void || !utcDay(next.OccurredAt).Equal(*snap.Projection.From)) {
				return nil
			}
			constrain(old.OccurredAt, true)
		}
		if next.Type != pnl.Void {
			if next.OccurredAt.Before(*snap.Projection.From) {
				return nil
			}
			constrain(next.OccurredAt, true)
		}
	}
	for _, row := range prices {
		constrain(row.Price.ObservedAt, false)
	}
	if plan.Before.IsZero() {
		return nil
	}
	return plan
}

func overlayTail(snap AppendSnapshot, events []EventRecord, prices []PriceRecord) ([]pnl.Event, []pnl.Price, error) {
	at := snap.Checkpoint.AsOf
	effective := map[string]pnl.Event{}
	for _, row := range snap.Events {
		effective[row.Event.ID] = row.Event
	}
	for _, row := range events {
		e := row.Event
		if e.Type == pnl.Void {
			delete(effective, e.ID)
			continue
		}
		if e.OccurredAt.Before(at) {
			return nil, nil, problem("UNAVAILABLE", "UNSAFE_TAIL_EVENT", "", e.ID)
		}
		effective[e.ID] = e
	}
	observations := map[priceIdentity]pnl.Price{}
	for _, row := range snap.Prices {
		p := row.Price
		observations[priceIdentity{p.Asset, p.ObservedAt}] = p
	}
	for _, row := range prices {
		p := row.Price
		if !p.ObservedAt.After(at) {
			return nil, nil, problem("UNAVAILABLE", "UNSAFE_TAIL_PRICE", "", "")
		}
		observations[priceIdentity{p.Asset, p.ObservedAt}] = p
	}
	resultEvents := make([]pnl.Event, 0, len(effective))
	resultPrices := make([]pnl.Price, 0, len(observations))
	for _, e := range effective {
		resultEvents = append(resultEvents, e)
	}
	for _, p := range observations {
		resultPrices = append(resultPrices, p)
	}
	return resultEvents, resultPrices, nil
}
