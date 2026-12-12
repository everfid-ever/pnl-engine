//go:build integration && performance

package mysql

import (
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"runtime"
	"syscall"
	"testing"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
)

// Ten days separate a genuinely unaffected prefix from an affected suffix;
// the existing one-day reference workloads remain unchanged and are rerun too.
func historicalWorkload(t *testing.T, n int) ([]pnl.Event, []pnl.Price, time.Time, time.Time) {
	t.Helper()
	from := at("2026-12-01T00:00:00Z")
	clock := from.AddDate(0, 0, 10).Add(12 * time.Hour)
	events := []pnl.Event{{ID: "opening", Revision: 1, Type: pnl.Opening, OccurredAt: from.Add(8*time.Hour + 59*time.Minute), Sequence: 1, Opening: []pnl.Holding{{Asset: "USDT", Quantity: dec("100000000"), BasisMode: pnl.Provided, TotalCost: ptr("100000000")}, {Asset: "BTC", Quantity: dec("10000"), BasisMode: pnl.Provided, TotalCost: ptr("200000000")}, {Asset: "ETH", Quantity: dec("10000"), BasisMode: pnl.Provided, TotalCost: ptr("1000000")}, {Asset: "BNB", Quantity: dec("10000"), BasisMode: pnl.Provided, TotalCost: ptr("1000000")}}}}
	prices := []pnl.Price{}
	perDay := (n - 1 + 9) / 10
	marks := func(stamp time.Time) {
		for _, v := range []struct{ a, p string }{{"BTC", "20000"}, {"ETH", "100"}, {"BNB", "100"}} {
			prices = append(prices, pnl.Price{Asset: v.a, ObservedAt: stamp, Revision: 1, Value: ptr(v.p)})
		}
	}
	for d := 0; d < 10; d++ {
		day := from.AddDate(0, 0, d)
		marks(day.Add(8*time.Hour + 59*time.Minute))
		for sec := 0; sec < perDay; sec += 300 {
			marks(day.Add(9*time.Hour + time.Duration(sec)*time.Second))
		}
		marks(day.Add(23*time.Hour + 59*time.Minute))
	}
	for i := 0; i < n-1; i++ {
		stamp := from.AddDate(0, 0, i/perDay).Add(9*time.Hour + time.Duration(i%perDay)*time.Second)
		side, price, quote := "BUY", "100", "100"
		if i%2 == 1 {
			side, price, quote = "SELL", "104", "104"
		}
		symbol := "ETH-USDT"
		if (i/2)%2 == 0 {
			symbol = "ETH-BTC"
			if side == "BUY" {
				price, quote = "0.005", "0.005"
			} else {
				price, quote = "0.0052", "0.0052"
			}
		}
		category := "STANDARD"
		if i%3 == 0 {
			category = "PT"
		}
		events = append(events, pnl.Event{ID: fmt.Sprintf("hist-%05d", i), Revision: 1, Type: pnl.TradeEvent, OccurredAt: stamp, Sequence: 1, Trade: &pnl.Trade{Symbol: symbol, Side: side, Quantity: dec("1"), Price: dec(price), QuoteAmount: dec(quote), FeeAsset: "BNB", FeeAmount: dec("0.001"), FeeCategory: category}})
	}
	return events, prices, from, clock
}
func TestHistoricalTailPerformance(t *testing.T) {
	// Frozen before measurement: <=5s per accepted correction, <=512MiB process
	// peak; 5 boundaries / 20 asset + 15 trade replacements, no prefix writes.
	results := []map[string]any{}
	for _, n := range []int{1000, 10000} {
		d := newDatabase(t, true)
		events, prices, from, clock := historicalWorkload(t, n)
		limits := portfolio.DefaultLimits()
		limits.EventRecordsPerAccount = 20000
		a, err := portfolio.New(d.s, multiRules(t), limits, func() time.Time { return clock })
		must(t, err)
		_, _, err = a.CreateAccount(ctx, "demo", "historical workload")
		must(t, err)
		_, err = a.ImportPrices(ctx, "demo", prices)
		must(t, err)
		for i := 0; i < len(events); i += 500 {
			end := i + 500
			if end > len(events) {
				end = len(events)
			}
			_, err = a.ImportEvents(ctx, "demo", events[i:end])
			must(t, err)
		}
		to := from.AddDate(0, 0, 10)
		q := portfolio.Query{From: &from, To: &to}
		base, err := a.Analyze(ctx, "demo", q)
		must(t, err)
		expected, _ := dec(fmt.Sprint(38*((n-2)/2) - 1)).Quo(dec("10"))
		if base.Report.Summary.PNL == nil || base.Report.Summary.PNL.Cmp(expected) != 0 {
			t.Fatal("independent baseline cash expectation failed")
		}
		current := inflow("current-after-history", 1)
		current.OccurredAt = to.Add(9 * time.Hour)
		_, err = a.ImportEvents(ctx, "demo", []pnl.Event{current})
		must(t, err)
		seed := from.AddDate(0, 0, 5)
		prefix := prefixBytes(t, d.s, seed)
		perDay := (n - 1 + 9) / 10
		mid := 5 * perDay
		targetID := fmt.Sprintf("hist-%05d", mid)
		tailEvents := (n - 1 - mid) + 1
		accepted := []map[string]any{}
		for _, kind := range []string{"event_price", "quote_price", "event_void"} {
			var correction pnl.Event
			if kind == "event_price" {
				correction = revisionOf(t, d.s, targetID)
				correction.Trade.Price = dec("0.00495")
				correction.Trade.QuoteAmount = dec("0.00495")
			}
			start := time.Now()
			var r portfolio.WriteResult
			switch kind {
			case "event_price":
				r, err = a.ImportEvents(ctx, "demo", []pnl.Event{correction})
			case "quote_price":
				r, err = a.ImportPrices(ctx, "demo", []pnl.Price{{Asset: "BTC", ObservedAt: seed.Add(9 * time.Hour), Revision: 2, Value: ptr("21000")}})
			case "event_void":
				r, err = a.ImportEvents(ctx, "demo", []pnl.Event{{ID: fmt.Sprintf("hist-%05d", mid+1), Revision: 2, Type: pnl.Void}})
			}
			ms := float64(time.Since(start).Microseconds()) / 1000
			must(t, err)
			applied := tailEvents
			if kind == "event_void" {
				applied--
			}
			if r.Execution.Mode != "tail_replay" || r.Execution.ReplayFrom == nil || !r.Execution.ReplayFrom.Equal(seed) || r.Execution.EventRows != tailEvents+1 || r.Execution.AppliedEvents != applied || r.Execution.RecomputedBoundaries != 5 || r.Execution.WrittenAssetRows != 20 || r.Execution.WrittenTradeRows != 15 || r.Execution.DeletedAssetRows != 20 || r.Execution.DeletedTradeRows != 15 || r.Execution.DeletedCheckpoints != 5 {
				t.Fatal("historical suffix bounds/read/write mismatch", n, kind, r.Execution)
			}
			if ms > 5000 {
				t.Fatal("frozen historical latency exceeded", n, kind, ms)
			}
			if !reflect.DeepEqual(prefix, prefixBytes(t, d.s, seed)) {
				t.Fatal("unaffected historical prefix rewritten")
			}
			assertPublishedReference(t, d.s, clock)
			want, _ := expected.Add(dec("1"))
			if kind == "event_void" {
				want, _ = want.Sub(dec("3.9"))
			}
			report, err := a.Analyze(ctx, "demo", q)
			must(t, err)
			if report.Report.Summary.PNL == nil || report.Report.Summary.PNL.Cmp(want) != 0 {
				t.Fatal("independent revised cash expectation failed", kind, report.Report.Summary.PNL, want)
			}
			accepted = append(accepted, map[string]any{"case": kind, "ms": ms, "execution": r.Execution, "expected_asset_pnl_usdt": want.String(), "exact_full_reference_match": true})
		}
		before, err := d.s.RecoverySnapshot(ctx, "demo")
		must(t, err)
		_, err = a.ImportPrices(ctx, "demo", []pnl.Price{{Asset: "BTC", ObservedAt: seed.Add(9 * time.Hour), Revision: 3, Voided: true}, {Asset: "BTC", ObservedAt: seed.Add(8*time.Hour + 59*time.Minute), Revision: 2, Voided: true}})
		if err == nil {
			t.Fatal("required quote withdrawal accepted")
		}
		after, err := d.s.RecoverySnapshot(ctx, "demo")
		must(t, err)
		if !reflect.DeepEqual(before, after) {
			t.Fatal("rejected price withdrawal partially published")
		}
		var usage syscall.Rusage
		must(t, syscall.Getrusage(syscall.RUSAGE_SELF, &usage))
		rss := uint64(usage.Maxrss)
		if runtime.GOOS == "linux" {
			rss *= 1024
		}
		if rss > 512<<20 {
			t.Fatal("historical RSS budget exceeded", rss)
		}
		var plan string
		must(t, d.s.db.QueryRow(`EXPLAIN ANALYZE SELECT e.event_id FROM events e FORCE INDEX(idx_event_boundary) WHERE e.account_id='demo' AND e.occurred_at>=? AND e.event_type<>'VOID' AND NOT EXISTS(SELECT 1 FROM events z FORCE INDEX (PRIMARY) WHERE z.account_id=e.account_id AND z.event_id=e.event_id AND z.revision>e.revision) ORDER BY e.occurred_at,e.event_order`, seed).Scan(&plan))
		results = append(results, map[string]any{"history_physical_events": n, "history_days": 10, "test_event_limit": limits.EventRecordsPerAccount, "baseline_asset_pnl_usdt": expected.String(), "replayed_tail_events_before_void": tailEvents, "retained_prefix_unchanged": true, "accepted": accepted, "required_quote_withdrawal_atomic_rejection": true, "process_peak_rss_bytes": rss, "explain_analyze": plan})
	}
	if path := os.Getenv("PNL_TAIL_PERF_REPORT"); path != "" {
		b, err := json.MarshalIndent(map[string]any{"results": results, "targets": map[string]any{"operation_ms_max": 5000, "process_rss_bytes_max": 512 << 20, "affected_daily_boundaries": 5, "asset_rows": 20, "trade_rows": 15}, "scope": "real domain + MySQL; ten-day history, half retained; counters are decoded source rows including initial head-range attempt, not ROWS_EXAMINED; test limit20k leaves production10k unchanged"}, "", "  ")
		must(t, err)
		must(t, os.WriteFile(path, b, 0644))
	}
}
