package portfolio

import (
	"testing"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
)

func tailTime(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return t
}
func TestHistoricalPlanUsesOldAndNewEventAndStrictPriceBounds(t *testing.T) {
	from := tailTime("2026-12-01T00:00:00Z")
	oldAt := tailTime("2026-12-05T09:00:00Z")
	newAt := tailTime("2026-12-03T00:00:00Z")
	old := pnl.Event{ID: "move", Revision: 1, Type: pnl.TradeEvent, OccurredAt: oldAt}
	next := old
	next.Revision = 2
	next.OccurredAt = newAt
	snap := AppendSnapshot{Projection: ProjectionHeader{From: &from}, KnownEvents: []EventRecord{{Event: old}}}
	plan := historicalPlan(snap, []EventRecord{{Event: next}}, nil)
	if plan == nil || !plan.Before.Equal(newAt) || !plan.Inclusive {
		t.Fatal("new earlier event date omitted", plan)
	}
	next.OccurredAt = oldAt.AddDate(0, 0, 2)
	plan = historicalPlan(snap, []EventRecord{{Event: next}}, nil)
	if plan == nil || !plan.Before.Equal(oldAt) || !plan.Inclusive {
		t.Fatal("old event date omitted", plan)
	}
	next.Type = pnl.Void
	next.OccurredAt = time.Time{}
	plan = historicalPlan(snap, []EventRecord{{Event: next}}, nil)
	if plan == nil || !plan.Before.Equal(oldAt) {
		t.Fatal("VOID did not use old effective time", plan)
	}
	price := PriceRecord{Price: pnl.Price{Asset: "BTC", ObservedAt: oldAt, Revision: 2}}
	next.Type = pnl.TradeEvent
	next.OccurredAt = oldAt
	plan = historicalPlan(snap, []EventRecord{{Event: next}}, []PriceRecord{price})
	if plan == nil || plan.Inclusive || !plan.Before.Equal(oldAt) {
		t.Fatal("price equality was treated as safe", plan)
	}
}
func TestHistoricalPlanFallsBackWhenOriginCanMove(t *testing.T) {
	from := tailTime("2026-12-01T00:00:00Z")
	old := pnl.Event{ID: "first", Revision: 1, Type: pnl.TransferIn, OccurredAt: from.Add(time.Hour)}
	snap := AppendSnapshot{Projection: ProjectionHeader{From: &from}, KnownEvents: []EventRecord{{Event: old}}}
	for _, next := range []pnl.Event{{ID: "first", Revision: 2, Type: pnl.Void}, {ID: "first", Revision: 2, Type: pnl.TransferIn, OccurredAt: from.AddDate(0, 0, 1)}, {ID: "first", Revision: 2, Type: pnl.Opening, OccurredAt: old.OccurredAt}, {ID: "earlier", Revision: 1, Type: pnl.TransferIn, OccurredAt: from.Add(-time.Hour)}} {
		if historicalPlan(snap, []EventRecord{{Event: next}}, nil) != nil {
			t.Fatal("unsafe analysis origin was reused", next)
		}
	}
}
func TestTailOverlayReplacesThenRemovesLatestIdentity(t *testing.T) {
	at := tailTime("2026-12-03T00:00:00Z")
	old := pnl.Event{ID: "event", Revision: 2, Type: pnl.TransferIn, OccurredAt: at.Add(time.Hour)}
	price := pnl.Price{Asset: "BTC", ObservedAt: at.Add(time.Hour), Revision: 1}
	snap := AppendSnapshot{Checkpoint: &pnl.Checkpoint{AsOf: at}, Events: []EventRecord{{Event: old}}, Prices: []PriceRecord{{Price: price}}}
	next := old
	next.Revision = 3
	next.OccurredAt = at.Add(2 * time.Hour)
	replacement := price
	replacement.Revision = 2
	replacement.Voided = true
	events, prices, err := overlayTail(snap, []EventRecord{{Event: next}}, []PriceRecord{{Price: replacement}})
	if err != nil || len(events) != 1 || events[0].Revision != 3 || len(prices) != 1 || !prices[0].Voided {
		t.Fatal("both revisions applied", events, prices, err)
	}
	next.Type = pnl.Void
	events, _, err = overlayTail(snap, []EventRecord{{Event: next}}, nil)
	if err != nil || len(events) != 0 {
		t.Fatal("VOID resurrected an old revision", events, err)
	}
	next.Type = pnl.TransferIn
	next.OccurredAt = at.Add(-time.Second)
	if _, _, err = overlayTail(snap, []EventRecord{{Event: next}}, nil); err == nil {
		t.Fatal("prefix-changing event accepted")
	}
	replacement.ObservedAt = at
	if _, _, err = overlayTail(snap, nil, []PriceRecord{{Price: replacement}}); err == nil {
		t.Fatal("price at checkpoint accepted")
	}
}
