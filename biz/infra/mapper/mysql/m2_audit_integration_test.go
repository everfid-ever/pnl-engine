//go:build integration

package mysql

import (
	"context"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
)

type auditReadRows struct {
	mu     sync.Mutex
	tables map[string]int
}

func (r *auditReadRows) add(q string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, table := range []string{"events", "prices", "asset_pnl", "trade_pnl", "projection_checkpoints"} {
		if strings.Contains(q, " FROM "+table+" WHERE ") {
			r.tables[table]++
			break
		}
	}
}
func (r *auditReadRows) snapshot() map[string]int {
	r.mu.Lock()
	defer r.mu.Unlock()
	v := map[string]int{}
	for k, n := range r.tables {
		v[k] = n
	}
	return v
}
func TestM2AuditQueryIntegrityScopeCountsRealDecodedRows(t *testing.T) {
	d := newDatabase(t, true)
	seedCheckpoints(t, d.s)
	clock := now()
	counter := &auditReadRows{tables: map[string]int{}}
	observed := observedStore(t, d, &observedConnector{afterNext: counter.add})
	a := appendApp(t, observed, &clock)
	from, to := at("2026-12-08T00:00:00Z"), at("2026-12-09T00:00:00Z")
	report, err := a.Analyze(ctx, "demo", portfolio.Query{From: &from, To: &to, At: &to})
	must(t, err)
	counts := counter.snapshot()
	// Full integrity reads include the old opening, even though financial replay
	// starts at the following day. Recovery points are not query dependencies.
	if counts["events"] != 7 || counts["prices"] != 13 || counts["asset_pnl"] != 12 || counts["trade_pnl"] != 9 || counts["projection_checkpoints"] != 0 {
		t.Fatal("query read scope changed", counts)
	}
	if report.Report.Summary.PNL == nil || report.Report.Summary.PNL.String() != "323" {
		t.Fatal(report)
	}
	if path := os.Getenv("PNL_M2_QUERY_AUDIT_REPORT"); path != "" {
		b, err := json.MarshalIndent(map[string]any{"source": "actual database driver Rows.Next, real MySQL, one narrow-period query", "decoded_rows": counts, "financial_seed": "2026-12-08T00:00:00Z", "old_opening_read_for_integrity": true, "checkpoint_rows_read": 0, "expected_pnl": "323", "scope": "returned/decoded records, not ROWS_EXAMINED; every raw input and stored result checked, financial prefix not replayed; no claim of full financial or source-chain recomputation per query"}, "", "  ")
		must(t, err)
		must(t, os.WriteFile(path, b, 0644))
	}
}
func TestM2AuditQueriesDetectOutOfWindowDamageAndIgnoreOptionalBadCheckpoint(t *testing.T) {
	for _, kind := range []string{"old_input", "old_result", "optional_checkpoint"} {
		t.Run(kind, func(t *testing.T) {
			d := newDatabase(t, true)
			a := seedCheckpoints(t, d.s)
			var query string
			switch kind {
			case "old_input":
				query = `UPDATE events SET payload=JSON_SET(payload,'$.holdings[0].quantity','999') WHERE account_id='demo' AND event_id='opening'`
			case "old_result":
				query = `UPDATE asset_pnl SET asset_value=1 WHERE account_id='demo' AND asset='ETH' AND as_of='2026-12-07'`
			case "optional_checkpoint":
				query = `UPDATE projection_checkpoints SET state_hash=UNHEX(REPEAT('00',32)) WHERE account_id='demo' AND as_of='2026-12-09'`
			}
			_, err := d.s.db.Exec(query)
			must(t, err)
			from, to := at("2026-12-08T00:00:00Z"), at("2026-12-09T00:00:00Z")
			r, err := a.Analyze(ctx, "demo", portfolio.Query{From: &from, To: &to})
			if kind == "optional_checkpoint" {
				must(t, err)
				if r.Report.Summary.PNL == nil || r.Report.Summary.PNL.String() != "323" {
					t.Fatal(r)
				}
				return
			}
			if err == nil {
				t.Fatal("query hid damage before the requested window", kind)
			}
		})
	}
}
func TestM2AuditSparseQueryKeepsOneVersionAcrossConcurrentHistoricalCommit(t *testing.T) {
	d := newDatabase(t, true)
	writer := seedCheckpoints(t, d.s)
	clock := now()
	paused, release := make(chan struct{}), make(chan struct{})
	var once atomic.Bool
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	observed := observedStore(t, d, &observedConnector{afterQuery: func(c context.Context, q string) error {
		if strings.HasPrefix(q, "SELECT "+accountColumns+",") && once.CompareAndSwap(false, true) {
			close(paused)
			select {
			case <-release:
				return nil
			case <-c.Done():
				return c.Err()
			}
		}
		return nil
	}})
	reader := appendApp(t, observed, &clock)
	from, to := at("2026-12-08T00:00:00Z"), at("2026-12-09T00:00:00Z")
	type result struct {
		report portfolio.AnalysisResult
		err    error
	}
	done := make(chan result, 1)
	go func() {
		r, err := reader.Analyze(ctx, "demo", portfolio.Query{From: &from, To: &to})
		done <- result{r, err}
	}()
	select {
	case <-paused:
	case <-time.After(5 * time.Second):
		t.Fatal("query did not establish snapshot")
	}
	e := revisionOf(t, d.s, "usdt-buy")
	e.Trade.Price = dec("129")
	e.Trade.QuoteAmount = dec("129")
	r, err := writer.ImportEvents(ctx, "demo", []pnl.Event{e})
	must(t, err)
	if r.DataVersion != 3 || r.Execution.Mode != "tail_replay" {
		t.Fatal(r)
	}
	close(release)
	select {
	case old := <-done:
		must(t, old.err)
		if old.report.Meta.DataVersion != 2 || old.report.Report.Summary.PNL == nil || old.report.Report.Summary.PNL.String() != "323" {
			t.Fatal("query mixed old header with new sparse rows/input", old)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("query failed to finish")
	}
	next, err := reader.Analyze(ctx, "demo", portfolio.Query{From: &from, To: &to})
	must(t, err)
	if next.Meta.DataVersion != 3 || next.Report.Summary.PNL == nil || next.Report.Summary.PNL.String() != "324" {
		t.Fatal(next)
	}
}
func TestM2AuditSourceEpochReconstructionIsExplicitMaintenance(t *testing.T) {
	d := newDatabase(t, true)
	seedCheckpoints(t, d.s)
	clock := now()
	a := appendApp(t, d.s, &clock)
	event := pnl.Event{ID: "epoch-append", Revision: 1, Type: pnl.TransferIn, OccurredAt: at("2026-12-09T09:00:00Z"), Sequence: 1, Transfer: &pnl.Holding{Asset: "USDT", Quantity: dec("1"), BasisMode: pnl.Provided, TotalCost: ptr("1")}}
	_, err := a.ImportEvents(ctx, "demo", []pnl.Event{event})
	must(t, err)
	// A valid-range stamp alteration does not change the canonical input content.
	// Document and prove that plain query hashing is not epoch-chain auditing.
	_, err = d.s.db.Exec(`UPDATE events SET data_version=2 WHERE account_id='demo' AND event_id='epoch-append'`)
	must(t, err)
	from, to := at("2026-12-08T00:00:00Z"), at("2026-12-09T00:00:00Z")
	query, err := a.Analyze(ctx, "demo", portfolio.Query{From: &from, To: &to})
	must(t, err)
	if query.Report.Summary.PNL == nil || query.Report.Summary.PNL.String() != "323" {
		t.Fatal(query)
	}
	maintenance, err := a.VerifyRecovery(ctx, "demo")
	must(t, err)
	foundCoverage := false
	for _, rejected := range maintenance.Rejected {
		foundCoverage = foundCoverage || rejected.Reason == "INPUT_COVERAGE"
	}
	if !maintenance.Verified || !maintenance.FullReplay || !foundCoverage {
		t.Fatal("explicit epoch audit did not detect altered provenance", maintenance)
	}
}
func TestM2AuditSparseStateRoundTripMatchesReferenceAfterMixedCorrections(t *testing.T) {
	d := newDatabase(t, true)
	seedCheckpoints(t, d.s)
	clock := now()
	a := appendApp(t, d.s, &clock)
	step := func(name string, action func() error) {
		t.Helper()
		t.Run(name, func(t *testing.T) {
			must(t, action())
			assertPublishedReference(t, d.s, clock)
			snap, err := d.s.Snapshot(ctx, "demo")
			must(t, err)
			ev, pr := []pnl.Event{}, []pnl.Price{}
			for _, v := range snap.Events {
				ev = append(ev, v.Event)
			}
			for _, v := range snap.Prices {
				pr = append(pr, v.Price)
			}
			engine, err := pnl.New(multiRules(t))
			must(t, err)
			for _, from := range []time.Time{at("2026-12-07T00:00:00Z"), at("2026-12-08T00:00:00Z"), at("2026-12-09T00:00:00Z")} {
				to := time.Date(clock.Year(), clock.Month(), clock.Day(), 0, 0, 0, 0, time.UTC)
				if !from.Before(to) {
					continue
				}
				got, err := a.Analyze(ctx, "demo", portfolio.Query{From: &from, To: &to, At: &to})
				must(t, err)
				want, err := engine.Analyze(pnl.Input{Now: clock, From: from, To: to, At: to, Events: ev, Prices: pr})
				must(t, err)
				if !reflect.DeepEqual(got.Report, want) {
					t.Fatal("mixed lifecycle query differs from reference", name, from)
				}
			}
		})
	}
	step("current_prices", func() error {
		_, err := a.ImportPrices(ctx, "demo", []pnl.Price{{Asset: "ETH", ObservedAt: at("2026-12-09T09:00:00Z"), Revision: 1, Value: ptr("100")}, {Asset: "BTC", ObservedAt: at("2026-12-09T09:00:00Z"), Revision: 1, Value: ptr("20000")}, {Asset: "BNB", ObservedAt: at("2026-12-09T09:00:00Z"), Revision: 1, Value: ptr("100")}})
		return err
	})
	for i := 0; i < 8; i++ {
		index := i
		step("append_"+string(rune('a'+i)), func() error {
			side, symbol, price, quote := "BUY", "ETH-USDT", "100", "10"
			if index%2 == 1 {
				side = "SELL"
			}
			if index%4 < 2 {
				symbol = "ETH-BTC"
				price = "0.005"
				quote = "0.0005"
			}
			feeAsset := []string{"USDT", "BTC", "ETH", "BNB"}[index%4]
			fee := []string{"0.01", "0.000001", "0.0001", "0.0001"}[index%4]
			e := pnl.Event{ID: "mixed-" + string(rune('a'+index)), Revision: 1, Type: pnl.TradeEvent, OccurredAt: at("2026-12-09T09:00:00Z").Add(time.Duration(index) * time.Second), Sequence: 2, Trade: &pnl.Trade{Symbol: symbol, Side: side, Quantity: dec("0.1"), Price: dec(price), QuoteAmount: dec(quote), FeeAsset: feeAsset, FeeAmount: dec(fee), FeeCategory: "PT"}}
			_, err := a.ImportEvents(ctx, "demo", []pnl.Event{e})
			return err
		})
	}
	step("void_then_reactivate_1", func() error {
		_, err := a.ImportEvents(ctx, "demo", []pnl.Event{{ID: "mixed-a", Revision: 2, Type: pnl.Void}})
		return err
	})
	step("void_then_reactivate_2", func() error {
		e := revisionOf(t, d.s, "mixed-a")
		e.Type = pnl.TradeEvent
		e.OccurredAt = at("2026-12-08T11:02:00Z")
		e.Sequence = 1
		e.Trade = &pnl.Trade{Symbol: "ETH-BTC", Side: "BUY", Quantity: dec("0.1"), Price: dec("0.005"), QuoteAmount: dec("0.0005"), FeeAsset: "BNB", FeeAmount: dec("0.0001"), FeeCategory: "STANDARD"}
		_, err := a.ImportEvents(ctx, "demo", []pnl.Event{e})
		return err
	})
	step("quote_revision", func() error {
		_, err := a.ImportPrices(ctx, "demo", []pnl.Price{{Asset: "BTC", ObservedAt: at("2026-12-08T12:00:00Z"), Revision: 2, Value: ptr("21000")}})
		return err
	})
	step("diagnostic_withdrawal", func() error {
		_, err := a.ImportPrices(ctx, "demo", []pnl.Price{{Asset: "ETH", ObservedAt: at("2026-12-08T11:00:00Z"), Revision: 2, Voided: true}})
		return err
	})
	clock = at("2026-12-10T12:00:00Z")
	step("close_new_day", func() error {
		_, err := a.ImportPrices(ctx, "demo", []pnl.Price{{Asset: "ETH", ObservedAt: at("2026-12-09T23:59:00Z"), Revision: 1, Value: ptr("160")}, {Asset: "BTC", ObservedAt: at("2026-12-09T23:59:00Z"), Revision: 1, Value: ptr("20000")}, {Asset: "BNB", ObservedAt: at("2026-12-09T23:59:00Z"), Revision: 1, Value: ptr("100")}})
		return err
	})
	clock = at("2026-12-15T12:00:00Z")
	step("quiet_gap_then_price_recovery", func() error {
		_, err := a.ImportPrices(ctx, "demo", []pnl.Price{{Asset: "ETH", ObservedAt: at("2026-12-14T23:59:00Z"), Revision: 1, Value: ptr("170")}, {Asset: "BTC", ObservedAt: at("2026-12-14T23:59:00Z"), Revision: 1, Value: ptr("20000")}, {Asset: "BNB", ObservedAt: at("2026-12-14T23:59:00Z"), Revision: 1, Value: ptr("100")}})
		return err
	})
}
