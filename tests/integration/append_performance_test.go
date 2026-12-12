//go:build integration && performance

package integration

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"runtime"
	"syscall"
	"testing"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/adaptor/csvimport"
	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
)

func TestOrdinaryAppendPerformance(t *testing.T) {
	// Frozen before measurement: 100 appended events, <=2 checkpoint rows,
	// no old event rows, one new day, 3 asset + 3 trade writes (unchanged USDT omitted); <=3s per append
	// operation and <=512MiB cumulative process peak at both history sizes.
	results := []map[string]any{}
	for _, n := range []int{1000, 10000} {
		d := newDatabase(t, true)
		rules, input := referenceWorkload(t, n)
		clock := input.Now
		repo := &observedAppendRepository{Store: d.s}
		limits := portfolio.DefaultLimits()
		limits.EventRecordsPerAccount = 20000
		domain, err := portfolio.New(repo, rules, limits, func() time.Time { return clock })
		must(t, err)
		handler, err := newHTTPAPI(domain)
		must(t, err)
		server := httptest.NewServer(handler)
		httpCall(t, server, "POST", "/account/create", `{"account_id":"perf","name":"bounded append"}`, 201)
		var eventCSV, priceCSV bytes.Buffer
		ew, pw := csv.NewWriter(&eventCSV), csv.NewWriter(&priceCSV)
		must(t, ew.Write([]string{"event_id", "revision", "type", "occurred_at", "sequence", "payload"}))
		must(t, pw.Write([]string{"asset", "observed_at", "revision", "voided", "price_usdt"}))
		for _, e := range input.Events {
			var payload any = e.Trade
			if e.Type == pnl.Opening {
				payload = map[string]any{"holdings": e.Opening}
			}
			raw, err := json.Marshal(payload)
			must(t, err)
			must(t, ew.Write([]string{e.ID, fmt.Sprint(e.Revision), string(e.Type), e.OccurredAt.Format(time.RFC3339Nano), fmt.Sprint(e.Sequence), string(raw)}))
		}
		for _, p := range input.Prices {
			must(t, pw.Write([]string{p.Asset, p.ObservedAt.Format(time.RFC3339Nano), fmt.Sprint(p.Revision), "", p.Value.String()}))
		}
		ew.Flush()
		pw.Flush()
		must(t, ew.Error())
		must(t, pw.Error())
		_, err = csvimport.Import(ctx, bytes.NewReader(priceCSV.Bytes()), csvOptions(server.URL, "perf", "prices"), nil)
		must(t, err)
		_, err = csvimport.Import(ctx, bytes.NewReader(eventCSV.Bytes()), csvOptions(server.URL, "perf", "events"), nil)
		must(t, err)
		repo.reset()
		events, prices, closing := appendCSV(t)
		durations := []float64{}
		for _, v := range []struct {
			kind string
			data []byte
			next bool
		}{{"prices", prices, false}, {"events", events, false}, {"prices", closing, true}} {
			if v.next {
				clock = at("2026-12-10T12:00:00Z")
			}
			start := time.Now()
			_, err = csvimport.Import(ctx, bytes.NewReader(v.data), csvOptions(server.URL, "perf", v.kind), nil)
			must(t, err)
			ms := elapsed(start)
			durations = append(durations, ms)
			if ms > 3000 {
				t.Fatal("frozen 3s append budget exceeded", n, ms)
			}
		}
		runs := repo.stats()
		if len(runs) != 3 {
			t.Fatal(runs)
		}
		if runs[0].Mode != "append" || runs[0].EventRows != 0 || runs[1].Mode != "append" || runs[1].EventRows != 0 || runs[1].AppliedEvents != 100 || runs[2].Mode != "append" || runs[2].EventRows != 100 || runs[2].AppliedEvents != 100 || runs[2].RecomputedBoundaries != 1 || runs[2].WrittenAssetRows != 3 || runs[2].WrittenTradeRows != 3 {
			t.Fatal("work grew with old history or used full replay", n, runs)
		}
		for _, run := range runs {
			if run.CheckpointRows > 2 || run.EventIdentityRows > 1 {
				t.Fatal("read old checkpoint/input history", run)
			}
		}
		assertAppendRows(t, d, "perf", clock, rules)
		var usage syscall.Rusage
		must(t, syscall.Getrusage(syscall.RUSAGE_SELF, &usage))
		rss := uint64(usage.Maxrss)
		if runtime.GOOS == "linux" {
			rss *= 1024
		}
		if rss > 512<<20 {
			t.Fatal("RSS budget exceeded", rss)
		}
		plans := []string{}
		for _, q := range []string{`EXPLAIN ANALYZE SELECT e.event_id FROM events e FORCE INDEX (idx_event_boundary) WHERE e.account_id='perf' AND e.occurred_at>='2026-12-09' AND e.event_type<>'VOID' AND NOT EXISTS (SELECT 1 FROM events z FORCE INDEX (PRIMARY) WHERE z.account_id=e.account_id AND z.event_id=e.event_id AND z.revision>e.revision) ORDER BY e.occurred_at,e.event_order`, `EXPLAIN ANALYZE SELECT p.asset FROM prices p FORCE INDEX (idx_price_boundary) WHERE p.account_id='perf' AND p.observed_at>'2026-12-09' AND NOT EXISTS (SELECT 1 FROM prices z FORCE INDEX (PRIMARY) WHERE z.account_id=p.account_id AND z.asset=p.asset AND z.observed_at=p.observed_at AND z.revision>p.revision) ORDER BY p.asset,p.observed_at`} {
			var plan string
			must(t, d.db.QueryRow(q).Scan(&plan))
			plans = append(plans, plan)
		}
		results = append(results, map[string]any{"history_physical_event_records": n, "test_event_limit": limits.EventRecordsPerAccount, "appended_events": 100, "operation_ms": durations, "execution": runs, "full_reference_exact_match": true, "explain_analyze": plans, "process_peak_rss_bytes": rss})
		server.Close()
	}
	if path := os.Getenv("PNL_APPEND_PERF_REPORT"); path != "" {
		b, err := json.MarshalIndent(map[string]any{"results": results, "targets": map[string]any{"operation_ms": 3000, "rss_bytes": 512 << 20, "checkpoint_rows_max": 2, "append_event_rows_from_old_history": 0, "close_day_event_rows": 100, "new_boundaries": 1, "written_asset_rows": 3, "written_trade_rows": 3}, "scope": "real CSV/HTTP/MySQL; counts are decoded/returned source rows, index traversal shown by EXPLAIN ANALYZE; no concurrent-throughput claim; 20k test limit allows 10k+100 while production M1 limit remains 10k"}, "", "  ")
		must(t, err)
		must(t, os.WriteFile(path, b, 0644))
	}
}
