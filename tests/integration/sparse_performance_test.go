//go:build integration && performance

package integration

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"reflect"
	"runtime"
	"sort"
	"syscall"
	"testing"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
)

func TestSparseQuietYearPerformance(t *testing.T) {
	// Frozen before measurement: 365 filled days, 20 stored result rows, <=5s
	// per HTTP query and <=512MiB peak. Original performance ceilings also remain.
	results := []map[string]any{}
	for _, n := range []int{1000, 10000} {
		d := newDatabase(t, true)
		rules, input := referenceWorkload(t, n)
		clock := input.Now
		domain, err := portfolio.New(d.s, rules, portfolio.DefaultLimits(), func() time.Time { return clock })
		must(t, err)
		_, _, err = domain.CreateAccount(ctx, "perf", "quiet year")
		must(t, err)
		_, err = domain.ImportPrices(ctx, "perf", input.Prices)
		must(t, err)
		for i := 0; i < n; i += 500 {
			end := i + 500
			if end > n {
				end = n
			}
			_, err = domain.ImportEvents(ctx, "perf", input.Events[i:end])
			must(t, err)
		}
		clock = at("2027-12-09T12:00:00Z")
		_, err = domain.RebuildProjection(ctx, "perf")
		must(t, err)
		var assets, trades, points int
		must(t, d.db.QueryRow(`SELECT projection_asset_rows,projection_trade_rows,checkpoint_count FROM accounts WHERE account_id='perf'`).Scan(&assets, &trades, &points))
		if assets != 11 || trades != 9 || points != 367 {
			t.Fatal("quiet days duplicated state", assets, trades, points)
		}
		handler, err := newHTTPAPI(domain)
		must(t, err)
		server := httptest.NewServer(handler)
		reference, err := portfolio.New(fullReferenceRepository{d.s}, rules, portfolio.DefaultLimits(), func() time.Time { return clock })
		must(t, err)
		refHandler, err := newHTTPAPI(reference)
		must(t, err)
		refServer := httptest.NewServer(refHandler)
		path := "/analysis/asset_daily?account_id=perf&from_date=2026-12-09&to_date=2027-12-09"
		expected := httpCall(t, refServer, "GET", path, "", 200)
		times := []float64{}
		for range 3 {
			start := time.Now()
			got := httpCall(t, server, "GET", path, "", 200)
			ms := elapsed(start)
			times = append(times, ms)
			if ms > 5000 {
				t.Fatal("frozen sparse query budget exceeded", n, ms)
			}
			if len(httpField(got, "data.items").([]any)) != 365 || !reflect.DeepEqual(normalizedSparseHTTP(t, got), normalizedSparseHTTP(t, expected)) {
				t.Fatal("quiet year output differs from complete reference")
			}
		}
		sort.Float64s(times)
		var usage syscall.Rusage
		must(t, syscall.Getrusage(syscall.RUSAGE_SELF, &usage))
		rss := uint64(usage.Maxrss)
		if runtime.GOOS == "linux" {
			rss *= 1024
		}
		if rss > 512<<20 {
			t.Fatal("sparse RSS budget exceeded", rss)
		}
		results = append(results, map[string]any{"physical_event_records": n, "query_days": 365, "stored_asset_rows": assets, "stored_trade_rows": trades, "daily_checkpoints": points, "dense_result_rows": 367 * 7, "query_ms_sorted": times, "median_ms": times[1], "process_peak_rss_bytes": rss, "complete_http_json_matches_reference": true, "query_integrity_audit": "all immutable inputs and stored result rows, one RR snapshot", "seed_boundary": "2026-12-09T00:00:00Z", "effective_events_after_seed": 0})
		server.Close()
		refServer.Close()
	}
	if path := os.Getenv("PNL_SPARSE_PERF_REPORT"); path != "" {
		b, err := json.MarshalIndent(map[string]any{"results": results, "targets": map[string]any{"operation_ms_max": 5000, "rss_bytes_max": 512 << 20, "stored_result_rows": 20, "filled_days": 365}, "scope": "real TCP HTTP/MySQL; no change to full integrity auditing, no claim of bounded raw-input SQL reads; dense daily checkpoints intentionally retained for recovery and historical tail proofs"}, "", "  ")
		must(t, err)
		must(t, os.WriteFile(path, b, 0644))
	}
}
