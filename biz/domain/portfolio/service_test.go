package portfolio

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
)

func dec(s string) pnl.Decimal {
	d, err := pnl.ParseDecimal(s)
	if err != nil {
		panic(err)
	}
	return d
}
func ptr(d pnl.Decimal) *pnl.Decimal { return &d }
func at(s string) time.Time {
	v, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		panic(err)
	}
	return v
}
func fixedNow() time.Time { return at("2026-12-09T12:00:00Z") }
func pricesG() []pnl.Price {
	return []pnl.Price{{Asset: "BTC", ObservedAt: at("2026-12-08T10:00:00Z"), Revision: 1, Value: ptr(dec("100"))}, {Asset: "BTC", ObservedAt: at("2026-12-08T23:59:00Z"), Revision: 1, Value: ptr(dec("110"))}}
}
func eventsG() []pnl.Event {
	return []pnl.Event{{ID: "opening-1", Revision: 1, Type: pnl.Opening, OccurredAt: at("2026-12-08T09:00:00Z"), Sequence: 1, Opening: []pnl.Holding{{Asset: "USDT", Quantity: dec("101"), BasisMode: pnl.Provided, TotalCost: ptr(dec("101"))}}}, {ID: "trade-2", Revision: 1, Type: pnl.TradeEvent, OccurredAt: at("2026-12-08T10:00:00Z"), Sequence: 1, Trade: &pnl.Trade{Symbol: "BTC-USDT", Side: "BUY", Quantity: dec("1"), Price: dec("100"), QuoteAmount: dec("100"), FeeAsset: "USDT", FeeAmount: dec("1")}}}
}
func newService(t *testing.T, limits Limits) (*PortfolioDomain, *memory) {
	t.Helper()
	m := newMemory()
	s, err := New(m, pnl.DefaultRules(), limits, fixedNow)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.CreateAccount(context.Background(), "demo", "演示"); err != nil {
		t.Fatal(err)
	}
	return s, m
}
func checkAmount(t *testing.T, d *pnl.Decimal, want string) {
	t.Helper()
	if want == "null" {
		if d != nil {
			t.Fatalf("want null, got %s", d)
		}
		return
	}
	if d == nil {
		t.Fatalf("want %s, got null", want)
	}
	s, err := d.Format(18)
	if err != nil || s != want {
		t.Fatalf("want %s, got %s (%v)", want, s, err)
	}
}
func checkError(t *testing.T, err error, code, reason string) {
	t.Helper()
	var e *Error
	if !errors.As(err, &e) || e.Code != code || (reason != "" && e.Reason != reason) {
		t.Fatalf("want %s/%s, got %v", code, reason, err)
	}
}
func loadG(t *testing.T, s *PortfolioDomain) {
	t.Helper()
	ctx := context.Background()
	r, err := s.ImportPrices(ctx, "demo", pricesG())
	if err != nil || r.DataVersion != 1 || r.Added != 2 {
		t.Fatalf("prices %+v %v", r, err)
	}
	r, err = s.ImportEvents(ctx, "demo", eventsG())
	if err != nil || r.DataVersion != 2 || r.Added != 2 {
		t.Fatalf("events %+v %v", r, err)
	}
}

func TestImportGQueryAndImmutableInputs(t *testing.T) {
	s, m := newService(t, DefaultLimits())
	ctx := context.Background()
	events := eventsG()
	prices := pricesG()
	if _, err := s.ImportPrices(ctx, "demo", prices); err != nil {
		t.Fatal(err)
	}
	// Price-only account and empty positions are legal before the first event.
	pos, err := s.Positions(ctx, "demo", nil)
	if err != nil || len(pos.Valuation.Items) != 0 {
		t.Fatalf("price-only positions: %+v %v", pos, err)
	}
	checkAmount(t, pos.Valuation.Equity, "0")
	if _, err := s.Analyze(ctx, "demo", Query{}); err == nil {
		t.Fatal("invented a period for a price-only account")
	}
	if _, err := s.ImportEvents(ctx, "demo", events); err != nil {
		t.Fatal(err)
	}
	if events[1].Trade.FeeCategory != "" {
		t.Fatal("mutated caller default")
	}
	events[1].Trade.Price = dec("999")
	*events[0].Opening[0].TotalCost = dec("999")
	*prices[0].Value = dec("999")
	cutoff := at("2026-12-08T23:59:01Z")
	result, err := s.Analyze(ctx, "demo", Query{At: &cutoff})
	if err != nil {
		t.Fatal(err)
	}
	if result.Meta.DataVersion != 2 || result.Meta.RulesVersion != "zeng-pnl-v1" {
		t.Fatal("wrong metadata")
	}
	checkAmount(t, result.Report.Summary.PNL, "9")
	checkAmount(t, result.Report.Trades[0].ClosingPNL, "-1")
	checkAmount(t, result.Report.Trades[0].UnrealizedPNL, "10")
	checkAmount(t, result.Report.Positions.Equity, "110")
	state, _ := m.Snapshot(ctx, "demo")
	if state.Account.DataVersion != state.Account.ProjectedVersion || len(state.Events) != 2 || state.Events[1].CreatedAt != fixedNow() {
		t.Fatal("publication metadata inconsistent")
	}
	if state.Events[1].Event.Trade.Price.String() != "100" || state.Prices[0].Price.Value.String() != "100" {
		t.Fatal("stored input aliases caller")
	}
	if len(m.states["demo"].projection.Assets) != 6 || len(m.states["demo"].projection.Trades) != 4 {
		t.Fatal("full projection change missing")
	}
}

func TestIdempotentRetriesAndOldRevisionDoNotRestore(t *testing.T) {
	s, m := newService(t, DefaultLimits())
	loadG(t, s)
	ctx := context.Background()
	priceRetry := pricesG()
	priceRetry[0].Value = ptr(dec("100.0000"))
	priceRetry[0].ObservedAt = priceRetry[0].ObservedAt.In(time.FixedZone("zero", 0))
	pr, err := s.ImportPrices(ctx, "demo", priceRetry)
	if err != nil || pr.Added != 0 || pr.Duplicates != 2 || pr.DataVersion != 2 {
		t.Fatal("price retry changed version", pr, err)
	}
	r, err := s.ImportEvents(ctx, "demo", eventsG())
	if err != nil || r.Added != 0 || r.Duplicates != 2 || r.DataVersion != 2 {
		t.Fatalf("retry %+v %v", r, err)
	}
	correction := eventsG()[1]
	correction.Revision = 2
	correction.Trade.Price = dec("95.000")
	correction.Trade.QuoteAmount = dec("95")
	r, err = s.ImportEvents(ctx, "demo", []pnl.Event{correction})
	if err != nil || r.Added != 1 || r.DataVersion != 3 {
		t.Fatalf("correction %+v %v", r, err)
	}
	r, err = s.ImportEvents(ctx, "demo", []pnl.Event{eventsG()[1]})
	if err != nil || r.Added != 0 || r.Duplicates != 1 || r.DataVersion != 3 {
		t.Fatal("old revision resurrected", r, err)
	}
	result, err := s.Analyze(ctx, "demo", Query{})
	if err != nil {
		t.Fatal(err)
	}
	checkAmount(t, result.Report.Summary.PNL, "14")
	checkAmount(t, result.Report.Trades[0].UnrealizedPNL, "15")
	for _, row := range m.states["demo"].projection.Trades {
		if row.Base == "BTC" && row.AsOf.Equal(at("2026-12-09T00:00:00Z")) {
			if row.State.BuyQuoteValue != "95" {
				t.Fatal("projection not updated")
			}
		}
	}
}

func TestMixedNewAndDuplicateBatchAdvancesOnce(t *testing.T) {
	s, m := newService(t, DefaultLimits())
	loadG(t, s)
	ctx := context.Background()
	add := pnl.Event{ID: "extra-cash", Revision: 1, Type: pnl.TransferIn, OccurredAt: at("2026-12-08T11:00:00Z"), Sequence: 1, Transfer: &pnl.Holding{Asset: "USDT", Quantity: dec("1"), BasisMode: pnl.Provided, TotalCost: ptr(dec("1"))}}
	r, err := s.ImportEvents(ctx, "demo", []pnl.Event{eventsG()[1], add})
	if err != nil || r.Added != 1 || r.Duplicates != 1 || r.DataVersion != 3 {
		t.Fatal(r, err)
	}
	snap, _ := m.Snapshot(ctx, "demo")
	if len(snap.Events) != 3 || snap.Events[2].DataVersion != 3 || snap.Events[0].DataVersion != 2 {
		t.Fatal("batch/record versions inconsistent")
	}
	result, err := s.Analyze(ctx, "demo", Query{})
	if err != nil {
		t.Fatal(err)
	}
	checkAmount(t, result.Report.Summary.PNL, "9")
	if result.Report.Summary.In.String() != "102" {
		t.Fatal("new external cash missing")
	}
}

func TestConflictsAndInvalidCandidatesLeaveSnapshotUnchanged(t *testing.T) {
	s, m := newService(t, DefaultLimits())
	loadG(t, s)
	ctx := context.Background()
	changed := eventsG()[1]
	changed.Trade.Price = dec("95")
	changed.Trade.QuoteAmount = dec("95")
	_, err := s.ImportEvents(ctx, "demo", []pnl.Event{changed})
	checkError(t, err, "INPUT_CONFLICT", "")
	changed.Revision = 3
	_, err = s.ImportEvents(ctx, "demo", []pnl.Event{changed})
	checkError(t, err, "REVISION_CONFLICT", "")
	changed.Revision = 2
	_, err = s.ImportEvents(ctx, "demo", []pnl.Event{changed, eventsG()[1]})
	checkError(t, err, "VALIDATION_FAILED", "DUPLICATE_BATCH_ID")
	// This batch contains a valid correction and a different identity conflict.
	opening := eventsG()[0]
	opening.Opening[0].Quantity = dec("102")
	opening.Opening[0].TotalCost = ptr(dec("102"))
	_, err = s.ImportEvents(ctx, "demo", []pnl.Event{changed, opening})
	checkError(t, err, "INPUT_CONFLICT", "")
	voidOpening := pnl.Event{ID: "opening-1", Revision: 2, Type: pnl.Void}
	_, err = s.ImportEvents(ctx, "demo", []pnl.Event{voidOpening})
	checkError(t, err, "VALIDATION_FAILED", "INSUFFICIENT_BALANCE")
	snap, _ := m.Snapshot(ctx, "demo")
	if snap.Account.DataVersion != 2 || len(snap.Events) != 2 {
		t.Fatal("partial candidate committed")
	}
	r, err := s.Analyze(ctx, "demo", Query{})
	if err != nil {
		t.Fatal(err)
	}
	checkAmount(t, r.Report.Summary.PNL, "9")
}

func TestPriceCorrectionsRevalidateHistoricalTransfers(t *testing.T) {
	s, m := newService(t, DefaultLimits())
	ctx := context.Background()
	price := pricesG()[0]
	if _, err := s.ImportPrices(ctx, "demo", []pnl.Price{price}); err != nil {
		t.Fatal(err)
	}
	in := pnl.Event{ID: "in", Revision: 1, Type: pnl.TransferIn, OccurredAt: price.ObservedAt, Sequence: 1, Transfer: &pnl.Holding{Asset: "BTC", Quantity: dec("1"), BasisMode: pnl.RebaseAtMark}}
	if _, err := s.ImportEvents(ctx, "demo", []pnl.Event{in}); err != nil {
		t.Fatal(err)
	}
	void := price
	void.Revision = 2
	void.Voided = true
	void.Value = nil
	_, err := s.ImportPrices(ctx, "demo", []pnl.Price{void})
	checkError(t, err, "VALIDATION_FAILED", "MISSING_HISTORICAL_PRICE")
	snap, _ := m.Snapshot(ctx, "demo")
	if len(snap.Prices) != 1 || snap.Account.DataVersion != 2 {
		t.Fatal("invalid price withdrawal committed")
	}
	replacement := price
	replacement.ObservedAt = replacement.ObservedAt.Add(-time.Minute)
	replacement.Value = ptr(dec("90"))
	r, err := s.ImportPrices(ctx, "demo", []pnl.Price{void, replacement})
	if err != nil || r.Added != 2 || r.DataVersion != 3 {
		t.Fatalf("atomic price replacement %+v %v", r, err)
	}
	query, err := s.Analyze(ctx, "demo", Query{})
	if err != nil {
		t.Fatal(err)
	}
	if query.Report.Summary.In.String() != "90" {
		t.Fatal("historical external value not recalculated")
	}
}

func TestRecordAndProjectionLimitsAllowPureRetries(t *testing.T) {
	limits := DefaultLimits()
	limits.EventRecordsPerAccount = 2
	limits.PriceRecordsPerAccount = 2
	s, _ := newService(t, limits)
	loadG(t, s)
	ctx := context.Background()
	r, err := s.ImportEvents(ctx, "demo", eventsG())
	if err != nil || r.Duplicates != 2 || r.DataVersion != 2 {
		t.Fatal("duplicates incorrectly used record allowance")
	}
	e := eventsG()[1]
	e.Revision = 2
	_, err = s.ImportEvents(ctx, "demo", []pnl.Event{e})
	checkError(t, err, "LIMIT_EXCEEDED", "EVENT_RECORDS")
	p := pricesG()[0]
	p.Revision = 2
	_, err = s.ImportPrices(ctx, "demo", []pnl.Price{p})
	checkError(t, err, "LIMIT_EXCEEDED", "PRICE_RECORDS")
	limits = DefaultLimits()
	limits.ProjectionRowsPerAccount = 9
	s, m := newService(t, limits)
	if _, err := s.ImportPrices(ctx, "demo", pricesG()); err != nil {
		t.Fatal(err)
	}
	_, err = s.ImportEvents(ctx, "demo", eventsG())
	checkError(t, err, "LIMIT_EXCEEDED", "PROJECTION_ROWS")
	snap, _ := m.Snapshot(ctx, "demo")
	if len(snap.Events) != 0 || snap.Account.DataVersion != 1 {
		t.Fatal("projection budget failure left input")
	}
}

func TestSnapshotReadUsesOneVersion(t *testing.T) {
	s, m := newService(t, DefaultLimits())
	loadG(t, s)
	ctx := context.Background()
	before := m.reads.Load()
	m.afterSnapshot = func() {
		e := eventsG()[1]
		e.Revision = 2
		e.Trade.Price = dec("95")
		e.Trade.QuoteAmount = dec("95")
		if _, err := s.ImportEvents(ctx, "demo", []pnl.Event{e}); err != nil {
			t.Error(err)
		}
	}
	r, err := s.Analyze(ctx, "demo", Query{})
	if err != nil {
		t.Fatal(err)
	}
	if m.reads.Load()-before != 1 || r.Meta.DataVersion != 2 {
		t.Fatal("query mixed snapshot versions")
	}
	checkAmount(t, r.Report.Summary.PNL, "9")
	r, err = s.Analyze(ctx, "demo", Query{})
	if err != nil {
		t.Fatal(err)
	}
	if r.Meta.DataVersion != 3 {
		t.Fatal("next query did not observe commit")
	}
	checkAmount(t, r.Report.Summary.PNL, "14")
}

func TestCanceledAndFailedCommitPreserveInputAndProjection(t *testing.T) {
	s, m := newService(t, DefaultLimits())
	ctx := context.Background()
	m.failCommit = ErrUnavailable
	_, err := s.ImportPrices(ctx, "demo", pricesG())
	checkError(t, err, "UNAVAILABLE", "")
	if !errors.Is(err, ErrUnavailable) {
		t.Fatal("storage cause lost")
	}
	if m.states["demo"].snapshot.Account.DataVersion != 0 {
		t.Fatal("failed commit advanced version")
	}
	canceled, cancel := context.WithCancel(ctx)
	m.beforeCommit = cancel
	_, err = s.ImportPrices(canceled, "demo", pricesG())
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	m.beforeCommit = nil
	if m.states["demo"].snapshot.Account.DataVersion != 0 {
		t.Fatal("canceled write committed")
	}
	if _, err := s.ImportPrices(ctx, "demo", pricesG()); err != nil {
		t.Fatal(err)
	}
}

func TestCaptureClockOnceAcrossRetriedCallback(t *testing.T) {
	m := newMemory()
	m.retryCallback = true
	var calls atomic.Int64
	s, err := New(m, pnl.DefaultRules(), DefaultLimits(), func() time.Time { calls.Add(1); return fixedNow().Add(123 * time.Nanosecond) })
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.CreateAccount(context.Background(), "demo", "演示"); err != nil {
		t.Fatal(err)
	}
	before := calls.Load()
	if _, err := s.ImportEvents(context.Background(), "demo", eventsG()); err != nil {
		t.Fatal(err)
	}
	if calls.Load()-before != 1 {
		t.Fatal("callback fetched a new clock")
	}
	snap, _ := m.Snapshot(context.Background(), "demo")
	if snap.Events[0].CreatedAt != fixedNow() {
		t.Fatal("clock was not normalized to microseconds")
	}
}

func TestAccountLifecycleAndConcurrentCap(t *testing.T) {
	limits := DefaultLimits()
	limits.Accounts = 2
	s, _ := newService(t, limits)
	ctx := context.Background()
	a, created, err := s.CreateAccount(ctx, "demo", " \t演示\n")
	if err != nil || created || a.Name != "演示" {
		t.Fatal("same-name retry", created, err)
	}
	_, _, err = s.CreateAccount(ctx, "demo", "other")
	checkError(t, err, "ACCOUNT_EXISTS", "")
	if _, _, err := s.CreateAccount(ctx, "A-first", strings.Repeat("中", 128)); err != nil {
		t.Fatal(err)
	}
	_, _, err = s.CreateAccount(ctx, "third", "name")
	checkError(t, err, "LIMIT_EXCEEDED", "ACCOUNTS")
	_, _, err = s.CreateAccount(ctx, "_invalid", "name")
	checkError(t, err, "INVALID_REQUEST", "")
	accounts, err := s.ListAccounts(ctx)
	if err != nil || len(accounts) != 2 || accounts[0].ID != "A-first" {
		t.Fatal("account order", accounts, err)
	}
	limits.Accounts = 1
	m := newMemory()
	s, err = New(m, pnl.DefaultRules(), limits, fixedNow)
	if err != nil {
		t.Fatal(err)
	}
	var createdCount atomic.Int64
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, created, err := s.CreateAccount(ctx, fmt.Sprintf("a%d", i), "name")
			if err == nil && created {
				createdCount.Add(1)
			} else {
				var e *Error
				if !errors.As(err, &e) || e.Code != "LIMIT_EXCEEDED" {
					t.Error(err)
				}
			}
		}(i)
	}
	wg.Wait()
	if createdCount.Load() != 1 {
		t.Fatal("cap exceeded")
	}
}
