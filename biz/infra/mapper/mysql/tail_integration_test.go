//go:build integration

package mysql

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
)

func revisionOf(t *testing.T, s *Store, id string) pnl.Event {
	t.Helper()
	snap, err := s.Snapshot(ctx, "demo")
	must(t, err)
	var e pnl.Event
	for _, r := range snap.Events {
		if r.Event.ID == id && r.Event.Revision > e.Revision {
			e = r.Event
		}
	}
	if e.Revision == 0 {
		t.Fatal("missing fixture event", id)
	}
	e.Revision++
	if e.Trade != nil {
		v := *e.Trade
		e.Trade = &v
	}
	if e.Transfer != nil {
		v := *e.Transfer
		e.Transfer = &v
	}
	return e
}
func TestHistoricalTailRevisionsMatchIndependentFinancialAndFullReference(t *testing.T) {
	evidence := []map[string]any{}
	for _, kind := range []string{"gross_price", "base_fee", "third_fee", "fee_category", "symbol", "declared_flow_cost", "void_buy", "void_sell", "move_earlier", "move_later", "diagnostic_price_void", "quote_price_revision", "end_mark_void", "midnight_price_backfill", "sequence"} {
		t.Run(kind, func(t *testing.T) {
			d := newDatabase(t, true)
			seedCheckpoints(t, d.s)
			clock := now()
			a := appendApp(t, d.s, &clock)
			if kind == "move_later" {
				_, err := a.ImportPrices(ctx, "demo", []pnl.Price{{Asset: "BTC", ObservedAt: at("2026-12-09T09:00:00Z"), Revision: 1, Value: ptr("20000")}, {Asset: "BNB", ObservedAt: at("2026-12-09T09:00:00Z"), Revision: 1, Value: ptr("100")}})
				must(t, err)
			}
			boundary := at("2026-12-08T00:00:00Z")
			if kind == "move_earlier" || kind == "midnight_price_backfill" {
				boundary = at("2026-12-07T00:00:00Z")
			}
			prefix := prefixBytes(t, d.s, boundary)
			before, err := d.s.Snapshot(ctx, "demo")
			must(t, err)
			expectedPNL := "323"
			var r portfolio.WriteResult
			switch kind {
			case "quote_price_revision":
				r, err = a.ImportPrices(ctx, "demo", []pnl.Price{{Asset: "BTC", ObservedAt: at("2026-12-08T11:00:00Z"), Revision: 2, Value: ptr("21000")}})
			case "diagnostic_price_void":
				r, err = a.ImportPrices(ctx, "demo", []pnl.Price{{Asset: "ETH", ObservedAt: at("2026-12-08T11:00:00Z"), Revision: 2, Voided: true}})
			case "end_mark_void":
				expectedPNL = "null"
				r, err = a.ImportPrices(ctx, "demo", []pnl.Price{{Asset: "ETH", ObservedAt: at("2026-12-08T23:59:00Z"), Revision: 2, Voided: true}})
			case "midnight_price_backfill":
				expectedPNL = "243"
				r, err = a.ImportPrices(ctx, "demo", []pnl.Price{{Asset: "ETH", ObservedAt: at("2026-12-08T00:00:00Z"), Revision: 1, Value: ptr("120")}})
			default:
				id := "btc-buy"
				if kind == "void_sell" {
					id = "btc-sell"
				}
				if kind == "declared_flow_cost" {
					id = "in"
				}
				if kind == "gross_price" {
					id = "usdt-buy"
				}
				e := revisionOf(t, d.s, id)
				switch kind {
				case "gross_price":
					e.Trade.Price = dec("129")
					e.Trade.QuoteAmount = dec("129")
					expectedPNL = "324"
				case "base_fee":
					e.Trade.FeeAsset = "ETH"
					e.Trade.FeeAmount = dec("0.01")
					expectedPNL = "322.4"
				case "third_fee":
					e.Trade.FeeAmount = dec("0.02")
					expectedPNL = "322"
				case "fee_category":
					e.Trade.FeeCategory = "STANDARD"
				case "symbol":
					e.Trade.Symbol = "ETH-USDT"
					e.Trade.Price = dec("130")
					e.Trade.QuoteAmount = dec("130")
				case "declared_flow_cost":
					e.Transfer.TotalCost = ptr("300")
				case "void_buy":
					e = pnl.Event{ID: e.ID, Revision: e.Revision, Type: pnl.Void}
					expectedPNL = "294"
				case "void_sell":
					e = pnl.Event{ID: e.ID, Revision: e.Revision, Type: pnl.Void}
					expectedPNL = "328"
				case "move_earlier":
					e.OccurredAt = at("2026-12-07T23:59:00Z")
					e.Sequence = 2
					expectedPNL = "354"
				case "move_later":
					e.OccurredAt = at("2026-12-09T09:00:00Z")
					expectedPNL = "294"
				case "sequence":
					e.Sequence = 99
				}
				r, err = a.ImportEvents(ctx, "demo", []pnl.Event{e})
			}
			must(t, err)
			if r.Execution == nil || r.Execution.Mode != "tail_replay" || r.Execution.ReplayFrom == nil || !r.Execution.ReplayFrom.Equal(boundary) || r.DataVersion != before.Account.DataVersion+1 {
				t.Fatal("did not select safe historical boundary", kind, r.Execution)
			}
			if prefix != nil && !reflect.DeepEqual(prefix, prefixBytes(t, d.s, boundary)) {
				t.Fatal("unaffected prefix rewritten", kind)
			}
			assertPublishedReference(t, d.s, clock)
			from, to := at("2026-12-08T00:00:00Z"), at("2026-12-09T00:00:00Z")
			report, err := a.Analyze(ctx, "demo", portfolio.Query{From: &from, To: &to})
			must(t, err)
			if expectedPNL == "null" {
				if report.Report.Summary.PNL != nil {
					t.Fatal("unknown valuation became known")
				}
			} else if report.Report.Summary.PNL == nil || report.Report.Summary.PNL.String() != expectedPNL {
				t.Fatal("independent PNL expectation failed", kind, report.Report.Summary.PNL, expectedPNL)
			}
			if kind == "declared_flow_cost" && (report.Report.TradeTotals.TotalPNL == nil || report.Report.TradeTotals.TotalPNL.String() != "273") {
				t.Fatal("declared trade flow cost mixed with asset market flow")
			}
			after, err := d.s.RecoverySnapshot(ctx, "demo")
			must(t, err)
			if kind == "diagnostic_price_void" {
				missing := false
				for _, v := range after.Checkpoints[len(after.Checkpoints)-1].Trades {
					if v.State.BuyBaseValue == nil && len(v.State.BaseValueIssues) > 0 {
						missing = true
					}
				}
				if !missing {
					t.Fatal("missing diagnostics silently filled")
				}
			}
			evidence = append(evidence, map[string]any{"case": kind, "expected_asset_pnl": expectedPNL, "data_version": r.DataVersion, "execution": r.Execution, "exact_full_reference_match": true})
		})
	}
	if path := os.Getenv("PNL_TAIL_SQL_REPORT"); path != "" {
		b, err := json.MarshalIndent(evidence, "", "  ")
		must(t, err)
		must(t, os.WriteFile(path, b, 0644))
	}
}
func TestHistoricalTailRequiredPriceAndBalanceErrorsAreAtomic(t *testing.T) {
	for _, kind := range []string{"quote_void", "fee_price_void", "insufficient_fee", "insufficient_flow", "move_before_opening", "ambiguous_sequence"} {
		t.Run(kind, func(t *testing.T) {
			d := newDatabase(t, true)
			a := seedCheckpoints(t, d.s)
			before, err := d.s.RecoverySnapshot(ctx, "demo")
			must(t, err)
			prefix := prefixBytes(t, d.s, at("2026-12-09T00:00:00Z"))
			switch kind {
			case "quote_void":
				_, err = a.ImportPrices(ctx, "demo", []pnl.Price{{Asset: "BTC", ObservedAt: at("2026-12-08T11:00:00Z"), Revision: 2, Voided: true}})
			case "fee_price_void":
				_, err = a.ImportPrices(ctx, "demo", []pnl.Price{{Asset: "BNB", ObservedAt: at("2026-12-08T11:00:00Z"), Revision: 2, Voided: true}})
			default:
				e := revisionOf(t, d.s, "btc-buy")
				switch kind {
				case "insufficient_fee":
					e.Trade.FeeAmount = dec("2")
				case "insufficient_flow":
					e = revisionOf(t, d.s, "out")
					e.Transfer.Quantity = dec("999")
				case "move_before_opening":
					e.OccurredAt = at("2026-12-07T23:58:00Z")
				case "ambiguous_sequence":
					e.OccurredAt = at("2026-12-08T11:00:00Z")
					e.Sequence = 1
				}
				_, err = a.ImportEvents(ctx, "demo", []pnl.Event{e})
			}
			if err == nil {
				t.Fatal("illegal historical candidate accepted", kind)
			}
			after, err := d.s.RecoverySnapshot(ctx, "demo")
			must(t, err)
			if !reflect.DeepEqual(before, after) || !reflect.DeepEqual(prefix, prefixBytes(t, d.s, at("2026-12-09T00:00:00Z"))) {
				t.Fatal("invalid history partially published", kind)
			}
		})
	}
}
func TestHistoricalTailDeletionPublicationAndCancellationRollBack(t *testing.T) {
	for _, target := range []string{"DELETE FROM asset_pnl", "DELETE FROM trade_pnl", "DELETE FROM projection_checkpoints", "INSERT INTO asset_pnl", "INSERT INTO trade_pnl", "UPDATE projection_checkpoints", "INSERT INTO projection_checkpoints", "UPDATE accounts SET data_version", "commit", "cancel"} {
		t.Run(target, func(t *testing.T) {
			d := newDatabase(t, true)
			seedCheckpoints(t, d.s)
			before, err := d.s.RecoverySnapshot(ctx, "demo")
			must(t, err)
			prefix := prefixBytes(t, d.s, at("2026-12-09T00:00:00Z"))
			c, cancel := context.WithCancel(ctx)
			defer cancel()
			observer := &observedConnector{beforeExec: func(q string) error {
				if strings.HasPrefix(q, target) {
					return errors.New("historical tail interruption")
				}
				if target == "cancel" && strings.HasPrefix(q, "DELETE FROM projection_checkpoints") {
					cancel()
					return context.Canceled
				}
				return nil
			}}
			if target == "commit" {
				observer.beforeCommit = func() error { return errors.New("historical commit interrupted") }
			}
			a := rulesApp(t, observedStore(t, d, observer), multiRules(t))
			e := revisionOf(t, d.s, "usdt-buy")
			e.Trade.Price = dec("129")
			e.Trade.QuoteAmount = dec("129")
			if _, err = a.ImportEvents(c, "demo", []pnl.Event{e}); err == nil {
				t.Fatal("injected fault hidden")
			}
			after, err := d.s.RecoverySnapshot(ctx, "demo")
			must(t, err)
			if !reflect.DeepEqual(before, after) || !reflect.DeepEqual(prefix, prefixBytes(t, d.s, at("2026-12-09T00:00:00Z"))) {
				t.Fatal("historical replacement split publication")
			}
		})
	}
}
func TestHistoricalOpeningOriginChangesAndNoSafePointUseFullReplay(t *testing.T) {
	for _, kind := range []string{"opening", "origin_move", "origin_void", "price_at_first_boundary"} {
		t.Run(kind, func(t *testing.T) {
			d := newDatabase(t, true)
			var a *portfolio.PortfolioDomain
			var err error
			if kind == "origin_move" || kind == "origin_void" {
				a = rulesApp(t, d.s, multiRules(t))
				_, _, err = a.CreateAccount(ctx, "demo", "origin")
				must(t, err)
				e := inflow("first", 1)
				_, err = a.ImportEvents(ctx, "demo", []pnl.Event{e})
				must(t, err)
			} else {
				a = seedCheckpoints(t, d.s)
			}
			var r portfolio.WriteResult
			switch kind {
			case "opening":
				e := revisionOf(t, d.s, "opening")
				r, err = a.ImportEvents(ctx, "demo", []pnl.Event{e})
			case "origin_move":
				e := revisionOf(t, d.s, "first")
				e.OccurredAt = at("2026-12-09T09:00:00Z")
				r, err = a.ImportEvents(ctx, "demo", []pnl.Event{e})
			case "origin_void":
				r, err = a.ImportEvents(ctx, "demo", []pnl.Event{{ID: "first", Revision: 2, Type: pnl.Void}})
			case "price_at_first_boundary":
				r, err = a.ImportPrices(ctx, "demo", []pnl.Price{{Asset: "ETH", ObservedAt: at("2026-12-07T00:00:00Z"), Revision: 1, Value: ptr("100")}})
			}
			must(t, err)
			if r.Execution.Mode != "full_replay" || r.Execution.FallbackReason == "" {
				t.Fatal("unsafe origin reused", r.Execution)
			}
			snap, err := d.s.Snapshot(ctx, "demo")
			must(t, err)
			if kind == "origin_move" && (!snap.Projection.From.Equal(at("2026-12-09T00:00:00Z"))) {
				t.Fatal("old origin was retained")
			}
			if kind == "origin_void" && (snap.Projection.From != nil) {
				t.Fatal("VOID resurrected old origin")
			}
			var obsolete int
			if kind == "origin_move" || kind == "origin_void" {
				must(t, d.s.db.QueryRow("SELECT COUNT(*) FROM asset_pnl WHERE account_id='demo' AND as_of<'2026-12-09'").Scan(&obsolete))
				if obsolete != 0 {
					t.Fatal("obsolete result rows kept")
				}
			}
		})
	}
}

func TestHistoricalTailUntrustedChainFallsBackAndDamagedInputRejects(t *testing.T) {
	for _, kind := range []string{"seed_checksum", "intermediate_checksum", "missing_seed", "raw_tail_hash", "missing_result"} {
		t.Run(kind, func(t *testing.T) {
			d := newDatabase(t, true)
			a := seedCheckpoints(t, d.s)
			e := revisionOf(t, d.s, "usdt-buy")
			e.Trade.Price = dec("129")
			e.Trade.QuoteAmount = dec("129")
			var err error
			switch kind {
			case "seed_checksum":
				_, err = d.s.db.Exec("UPDATE projection_checkpoints SET state=JSON_SET(state,'$.assets[0].state.quantity','999') WHERE account_id='demo' AND as_of='2026-12-08'")
			case "intermediate_checksum":
				_, err = d.s.db.Exec("UPDATE projection_checkpoints SET state=JSON_SET(state,'$.assets[0].state.quantity','999') WHERE account_id='demo' AND as_of='2026-12-08'")
				must(t, err)
				e = revisionOf(t, d.s, "btc-buy")
				e.OccurredAt = at("2026-12-07T23:59:00Z")
				e.Sequence = 2
			case "missing_seed":
				_, err = d.s.db.Exec("DELETE FROM projection_checkpoints WHERE account_id='demo' AND as_of='2026-12-08'")
			case "raw_tail_hash":
				_, err = d.s.db.Exec("UPDATE events SET content_hash=REPEAT('x',32) WHERE account_id='demo' AND event_id='usdt-buy'")
			case "missing_result":
				_, err = d.s.db.Exec("DELETE FROM asset_pnl WHERE account_id='demo' AND asset='ETH' AND as_of='2026-12-09'")
			}
			must(t, err)
			var version uint64
			must(t, d.s.db.QueryRow("SELECT data_version FROM accounts WHERE account_id='demo'").Scan(&version))
			r, err := a.ImportEvents(ctx, "demo", []pnl.Event{e})
			if kind == "raw_tail_hash" || kind == "missing_result" {
				if err == nil {
					t.Fatal("damaged required range accepted", kind)
				}
				var after uint64
				must(t, d.s.db.QueryRow("SELECT data_version FROM accounts WHERE account_id='demo'").Scan(&after))
				if version != after {
					t.Fatal("failed update changed version")
				}
				var extra int
				must(t, d.s.db.QueryRow("SELECT COUNT(*) FROM events WHERE account_id='demo' AND revision=2").Scan(&extra))
				if extra != 0 {
					t.Fatal("failed history input appended")
				}
				return
			}
			must(t, err)
			if r.Execution.Mode != "full_replay" || r.Execution.FallbackReason == "" {
				t.Fatal("broken chain trusted", kind, r.Execution)
			}
			assertPublishedReference(t, d.s, now())
		})
	}
}
func TestHistoricalTailSerializesWithAppendAndRetriesUnknownCommit(t *testing.T) {
	d := newDatabase(t, true)
	seedCheckpoints(t, d.s)
	clock := now()
	a := appendApp(t, d.s, &clock)
	reached, release := make(chan struct{}), make(chan struct{})
	observer := &observedConnector{beforeExec: func(q string) error {
		if strings.HasPrefix(q, "DELETE FROM trade_pnl") {
			close(reached)
			select {
			case <-release:
				return nil
			case <-time.After(5 * time.Second):
				return errors.New("historical barrier timeout")
			}
		}
		return nil
	}}
	left := appendApp(t, observedStore(t, d, observer), &clock)
	changed := revisionOf(t, d.s, "usdt-buy")
	changed.Trade.Price = dec("129")
	changed.Trade.QuoteAmount = dec("129")
	type outcome struct {
		r   portfolio.WriteResult
		err error
	}
	one, two := make(chan outcome, 1), make(chan outcome, 1)
	go func() { r, err := left.ImportEvents(ctx, "demo", []pnl.Event{changed}); one <- outcome{r, err} }()
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	select {
	case <-reached:
	case <-time.After(5 * time.Second):
		t.Fatal("historical replacement barrier not reached")
	}
	current := inflow("append-after-correction", 1)
	current.OccurredAt = at("2026-12-09T09:00:00Z")
	go func() { r, err := a.ImportEvents(ctx, "demo", []pnl.Event{current}); two <- outcome{r, err} }()
	awaitAccountLockWait(t, d)
	close(release)
	for i, c := range []chan outcome{one, two} {
		select {
		case got := <-c:
			must(t, got.err)
			want := "tail_replay"
			if i == 1 {
				want = "append"
			}
			if got.r.Execution.Mode != want {
				t.Fatal("incorrect path after waiting", got.r.Execution)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("serialized history update did not finish")
		}
	}
	assertPublishedReference(t, d.s, clock)
	fee := revisionOf(t, d.s, "btc-buy")
	fee.Trade.FeeAmount = dec("0.02")
	ambiguous := appendApp(t, observedStore(t, d, &observedConnector{afterCommit: func() error { return errors.New("historical acknowledgement lost") }}), &clock)
	if _, err := ambiguous.ImportEvents(ctx, "demo", []pnl.Event{fee}); err == nil {
		t.Fatal("ambiguous commit hidden")
	}
	before, err := d.s.RecoverySnapshot(ctx, "demo")
	must(t, err)
	r, err := a.ImportEvents(ctx, "demo", []pnl.Event{fee})
	must(t, err)
	after, err := d.s.RecoverySnapshot(ctx, "demo")
	must(t, err)
	if r.Duplicates != 1 || r.Added != 0 || r.DataVersion != 5 || !reflect.DeepEqual(before, after) {
		t.Fatal("historical retry republished state")
	}
	assertPublishedReference(t, d.s, clock)
}
