package portfolio

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
)

func TestConcurrentRevisionCommandsAndAccountIsolation(t *testing.T) {
	for _, same := range []bool{true, false} {
		t.Run(fmt.Sprintf("same=%v", same), func(t *testing.T) {
			s, m := newService(t, DefaultLimits())
			loadG(t, s)
			ctx := context.Background()
			start := make(chan struct{})
			results := make(chan WriteResult, 2)
			errs := make(chan error, 2)
			var wg sync.WaitGroup
			for i := 0; i < 2; i++ {
				wg.Add(1)
				go func(i int) {
					defer wg.Done()
					<-start
					e := eventsG()[1]
					e.Revision = 2
					price := "95"
					if !same && i == 1 {
						price = "96"
					}
					e.Trade.Price = dec(price)
					e.Trade.QuoteAmount = dec(price)
					r, err := s.ImportEvents(ctx, "demo", []pnl.Event{e})
					results <- r
					errs <- err
				}(i)
			}
			close(start)
			wg.Wait()
			close(results)
			close(errs)
			added, duplicates, conflicts := 0, 0, 0
			for r := range results {
				added += r.Added
				duplicates += r.Duplicates
			}
			for err := range errs {
				if err != nil {
					checkError(t, err, "INPUT_CONFLICT", "")
					conflicts++
				}
			}
			if added != 1 || (same && (duplicates != 1 || conflicts != 0)) || (!same && conflicts != 1) {
				t.Fatalf("counts added=%d duplicates=%d conflict=%d", added, duplicates, conflicts)
			}
			snap, _ := m.Snapshot(ctx, "demo")
			if snap.Account.DataVersion != 3 || len(snap.Events) != 3 {
				t.Fatal("revision advanced twice")
			}
			if _, _, err := s.CreateAccount(ctx, "other", "other"); err != nil {
				t.Fatal(err)
			}
			if _, err := s.ImportEvents(ctx, "other", eventsG()); err != nil {
				t.Fatal(err)
			}
			other, _ := m.Snapshot(ctx, "other")
			if other.Account.DataVersion != 1 || other.Events[1].Event.Revision != 1 {
				t.Fatal("accounts mixed")
			}
			if other.Events[1].ContentHash == snap.Events[1].ContentHash {
				t.Fatal("canonical identity omits account")
			}
		})
	}
}

func TestBatchBoundsAndPhysicalHistoryAllowance(t *testing.T) {
	s, m := newService(t, DefaultLimits())
	ctx := context.Background()
	batch := make([]pnl.Event, 500)
	for i := range batch {
		batch[i] = pnl.Event{ID: fmt.Sprintf("cash-%d", i), Revision: 1, Type: pnl.TransferIn, OccurredAt: at("2026-12-08T10:00:00Z"), Sequence: uint64(i + 1), Transfer: &pnl.Holding{Asset: "USDT", Quantity: dec("1"), BasisMode: pnl.Provided, TotalCost: ptr(dec("1"))}}
	}
	result, err := s.ImportEvents(ctx, "demo", batch)
	if err != nil || result.Added != 500 || result.DataVersion != 1 {
		t.Fatal(result, err)
	}
	_, err = s.ImportEvents(ctx, "demo", append(batch, batch[0]))
	checkError(t, err, "BATCH_TOO_LARGE", "")
	_, err = s.ImportEvents(ctx, "demo", nil)
	checkError(t, err, "INVALID_REQUEST", "EMPTY_BATCH")
	prices := make([]pnl.Price, 1000)
	for i := range prices {
		prices[i] = pnl.Price{Asset: "BTC", ObservedAt: at("2026-12-08T10:00:00Z").Add(time.Duration(i) * time.Second), Revision: 1, Value: ptr(dec("100"))}
	}
	result, err = s.ImportPrices(ctx, "demo", prices)
	if err != nil || result.Added != 1000 || result.DataVersion != 2 {
		t.Fatal(result, err)
	}
	_, err = s.ImportPrices(ctx, "demo", append(prices, prices[0]))
	checkError(t, err, "BATCH_TOO_LARGE", "")
	duplicate := prices[0]
	duplicate.Revision = 2
	_, err = s.ImportPrices(ctx, "demo", []pnl.Price{prices[0], duplicate})
	checkError(t, err, "VALIDATION_FAILED", "DUPLICATE_BATCH_ID")
	snap, _ := m.Snapshot(ctx, "demo")
	if len(snap.Events) != 500 || len(snap.Prices) != 1000 || snap.Account.DataVersion != 2 {
		t.Fatal("over-limit batch mutated stored state")
	}
}

func TestDefaultDatesNoCompletedDaysAndEmptyPositions(t *testing.T) {
	s, _ := newService(t, DefaultLimits())
	ctx := context.Background()
	r, err := s.Positions(ctx, "demo", nil)
	if err != nil || len(r.Valuation.Items) != 0 {
		t.Fatal(r, err)
	}
	checkAmount(t, r.Valuation.Equity, "0")
	past := at("2026-12-08T00:00:00Z")
	_, err = s.Positions(ctx, "demo", &past)
	checkError(t, err, "VALIDATION_FAILED", "NO_EVENTS")
	future := fixedNow().Add(time.Microsecond)
	_, err = s.Positions(ctx, "demo", &future)
	checkError(t, err, "VALIDATION_FAILED", "INVALID_AT")
	now := fixedNow()
	if _, err = s.Positions(ctx, "demo", &now); err != nil {
		t.Fatal("explicit now on empty account", err)
	}
	e := eventsG()[0]
	e.OccurredAt = at("2026-12-09T09:00:00Z")
	if _, err = s.ImportEvents(ctx, "demo", []pnl.Event{e}); err != nil {
		t.Fatal(err)
	}
	_, err = s.Analyze(ctx, "demo", Query{})
	checkError(t, err, "VALIDATION_FAILED", "NO_COMPLETE_DAYS")
	if _, err = s.Positions(ctx, "demo", nil); err != nil {
		t.Fatal("current-day positions rejected", err)
	}
	s, _ = newService(t, DefaultLimits())
	e = eventsG()[0]
	e.OccurredAt = at("2026-11-01T09:00:00Z")
	if _, err = s.ImportEvents(ctx, "demo", []pnl.Event{e}); err != nil {
		t.Fatal(err)
	}
	analysis, err := s.Analyze(ctx, "demo", Query{})
	if err != nil {
		t.Fatal(err)
	}
	if analysis.Report.Summary.From != "2026-11-09" || analysis.Report.Summary.To != "2026-12-09" || len(analysis.Report.Daily) != 30 {
		t.Fatal("default date window")
	}
	from := at("2026-12-08T00:00:00Z")
	_, err = s.Analyze(ctx, "demo", Query{From: &from})
	checkError(t, err, "VALIDATION_FAILED", "INVALID_DATE_RANGE")
	before := at("2026-10-31T00:00:00Z")
	to := at("2026-12-09T00:00:00Z")
	_, err = s.Analyze(ctx, "demo", Query{From: &before, To: &to})
	checkError(t, err, "VALIDATION_FAILED", "BEFORE_ANALYSIS_START")
}

func TestUnreadySnapshotsMissingAccountsAndErrors(t *testing.T) {
	s, m := newService(t, DefaultLimits())
	ctx := context.Background()
	_, err := s.Positions(ctx, "missing", nil)
	checkError(t, err, "NOT_FOUND", "")
	if !errors.Is(err, ErrNotFound) {
		t.Fatal("not-found cause lost")
	}
	m.states["demo"].snapshot.Account.RulesVersion = "old-rules"
	_, err = s.Analyze(ctx, "demo", Query{})
	checkError(t, err, "UNAVAILABLE", "RULES_OR_PROJECTION_NOT_READY")
	_, err = s.ImportPrices(ctx, "demo", pricesG())
	checkError(t, err, "UNAVAILABLE", "RULES_OR_PROJECTION_NOT_READY")
	m.states["demo"].snapshot.Account.RulesVersion = "zeng-pnl-v1"
	m.states["demo"].snapshot.Account.ProjectedVersion = 99
	_, err = s.Positions(ctx, "demo", nil)
	checkError(t, err, "UNAVAILABLE", "RULES_OR_PROJECTION_NOT_READY")
	m.states["demo"].snapshot.Account.ProjectedVersion = 0
	m.states["demo"].snapshot.Account.ID = "other"
	_, err = s.Positions(ctx, "demo", nil)
	checkError(t, err, "INTERNAL_ERROR", "INVALID_SNAPSHOT")
	wrapped := classify(errors.New("driver details must not be public"))
	if wrapped.Error() == "driver details must not be public" {
		t.Fatal("raw driver error exposed")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	before := m.reads.Load()
	_, err = s.Positions(canceled, "demo", nil)
	if !errors.Is(err, context.Canceled) || m.reads.Load() != before {
		t.Fatal("canceled request entered storage")
	}
}

func TestVersionOverflowAndRevisionsOfVoidedEvent(t *testing.T) {
	s, m := newService(t, DefaultLimits())
	ctx := context.Background()
	loadG(t, s)
	v := pnl.Event{ID: "trade-2", Revision: 2, Type: pnl.Void}
	if _, err := s.ImportEvents(ctx, "demo", []pnl.Event{v}); err != nil {
		t.Fatal(err)
	}
	r, err := s.Analyze(ctx, "demo", Query{})
	if err != nil {
		t.Fatal(err)
	}
	checkAmount(t, r.Report.Summary.PNL, "0")
	if len(r.Report.Trades) != 0 {
		t.Fatal("old trade resurrected")
	}
	e := eventsG()[1]
	e.Revision = 3
	if _, err := s.ImportEvents(ctx, "demo", []pnl.Event{e}); err != nil {
		t.Fatal(err)
	}
	m.states["demo"].snapshot.Account.DataVersion = ^uint64(0)
	m.states["demo"].snapshot.Account.ProjectedVersion = ^uint64(0)
	retry, err := s.ImportEvents(ctx, "demo", []pnl.Event{e})
	if err != nil || retry.Added != 0 || retry.Duplicates != 1 {
		t.Fatal("pure retry at last version failed", err)
	}
	e.Revision = 4
	_, err = s.ImportEvents(ctx, "demo", []pnl.Event{e})
	checkError(t, err, "LIMIT_EXCEEDED", "DATA_VERSION")
}

func TestWaitingRequestCanValidateNewerAcceptedSnapshot(t *testing.T) {
	ctx := context.Background()
	later, m := newService(t, DefaultLimits())
	e := eventsG()[0]
	e.OccurredAt = fixedNow()
	if _, err := later.ImportEvents(ctx, "demo", []pnl.Event{e}); err != nil {
		t.Fatal(err)
	}
	// Model a request that captured its time before the newer commit, then waited
	// for the account lock. Its own submitted price is not in its future.
	earlier, err := New(m, pnl.DefaultRules(), DefaultLimits(), func() time.Time { return fixedNow().Add(-time.Second) })
	if err != nil {
		t.Fatal(err)
	}
	if _, err := earlier.ImportPrices(ctx, "demo", pricesG()); err != nil {
		t.Fatal("rejected already accepted history as future", err)
	}
	bad := pricesG()[0]
	bad.ObservedAt = fixedNow().Add(time.Second)
	_, err = earlier.ImportPrices(ctx, "demo", []pnl.Price{bad})
	checkError(t, err, "VALIDATION_FAILED", "INVALID_PRICE")
}

func TestVoidingAllEventsReplacesProjectionWithEmpty(t *testing.T) {
	s, m := newService(t, DefaultLimits())
	loadG(t, s)
	ctx := context.Background()
	voids := []pnl.Event{{ID: "opening-1", Revision: 2, Type: pnl.Void}, {ID: "trade-2", Revision: 2, Type: pnl.Void}}
	if _, err := s.ImportEvents(ctx, "demo", voids); err != nil {
		t.Fatal(err)
	}
	snap, _ := m.Snapshot(ctx, "demo")
	if snap.Projection.From != nil || len(m.states["demo"].projection.Assets) != 0 || len(m.states["demo"].projection.Trades) != 0 {
		t.Fatal("obsolete projection remained")
	}
	if len(snap.Events) != 4 || snap.Account.DataVersion != 3 {
		t.Fatal("lost immutable history")
	}
	r, err := s.Positions(ctx, "demo", nil)
	if err != nil || len(r.Valuation.Items) != 0 {
		t.Fatal(r, err)
	}
	if _, err := s.ImportEvents(ctx, "demo", eventsG()); err != nil {
		t.Fatal(err)
	}
	r, err = s.Positions(ctx, "demo", nil)
	if err != nil || len(r.Valuation.Items) != 0 || r.Meta.DataVersion != 3 {
		t.Fatal("old input resurrected")
	}
}
