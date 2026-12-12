//go:build integration && performance

package integration

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"runtime"
	"sort"
	"syscall"
	"testing"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
)

// Keep the original 1k/10k one-day workload as a TCP HTTP latency check;
// the mapper's ten-day workload separately proves a retained financial prefix.
func TestHistoricalTailHTTPPerformance(t *testing.T) {
	results := []map[string]any{}
	for _, n := range []int{1000, 10000} {
		d := newDatabase(t, true)
		rules, input := referenceWorkload(t, n)
		repo := &observedAppendRepository{Store: d.s}
		limits := portfolio.DefaultLimits()
		limits.EventRecordsPerAccount = 20000
		domain, err := portfolio.New(repo, rules, limits, now)
		must(t, err)
		_, _, err = domain.CreateAccount(ctx, "perf", "historical HTTP performance")
		must(t, err)
		_, err = domain.ImportPrices(ctx, "perf", input.Prices)
		must(t, err)
		for i := 0; i < len(input.Events); i += 500 {
			end := i + 500
			if end > len(input.Events) {
				end = len(input.Events)
			}
			_, err = domain.ImportEvents(ctx, "perf", input.Events[i:end])
			must(t, err)
		}
		handler, err := newHTTPAPI(domain)
		must(t, err)
		server := httptest.NewServer(handler)
		cycles := (n - 2) / 2
		mid := input.Events[1+2*(cycles/2)]
		original := *mid.Trade
		times := []float64{}
		runs := []portfolio.ExecutionStats{}
		for i := 1; i <= 3; i++ {
			tr := original
			delta := dec(fmt.Sprint(i))
			if rules.Symbols[tr.Symbol].Quote == "BTC" {
				delta, err = delta.Quo(dec("20000"))
				must(t, err)
			}
			tr.Price, err = tr.Price.Sub(delta)
			must(t, err)
			tr.QuoteAmount, err = tr.QuoteAmount.Sub(delta)
			must(t, err)
			body, err := json.Marshal(map[string]any{"account_id": "perf", "events": []any{map[string]any{"event_id": mid.ID, "revision": mid.Revision + uint32(i), "type": "TRADE", "occurred_at": mid.OccurredAt.Format(time.RFC3339Nano), "sequence": fmt.Sprint(mid.Sequence), "payload": tr}}})
			must(t, err)
			repo.reset()
			start := time.Now()
			response := httpCall(t, server, "POST", "/event/import", string(body), 200)
			times = append(times, elapsed(start))
			stats := repo.stats()
			if len(stats) != 1 || stats[0].Mode != "tail_replay" || stats[0].EventRows != n-1 || stats[0].RecomputedBoundaries != 1 || stats[0].DeletedAssetRows != 4 || stats[0].DeletedTradeRows != 3 {
				t.Fatal("HTTP correction bypassed bounded path", stats)
			}
			runs = append(runs, stats[0])
			want := fmt.Sprint(cycles*8 + 1 + i)
			summary := httpCall(t, server, "GET", "/analysis/asset_summary?account_id=perf", "", 200)
			if httpField(summary, "data.pnl_usdt") != want || httpField(summary, "meta.data_version") != httpField(response, "meta.data_version") {
				t.Fatal("independent HTTP correction expectation failed", summary)
			}
			assertAppendRows(t, d, "perf", now(), rules)
		}
		sorted := append([]float64(nil), times...)
		sort.Float64s(sorted)
		budget := 2000.
		if n == 10000 {
			budget = 5000
		}
		var usage syscall.Rusage
		must(t, syscall.Getrusage(syscall.RUSAGE_SELF, &usage))
		rss := uint64(usage.Maxrss)
		if runtime.GOOS == "linux" {
			rss *= 1024
		}
		if sorted[1] > budget || rss > 512<<20 {
			t.Fatal("frozen HTTP correction budget exceeded", n, sorted, rss)
		}
		recovery, err := domain.VerifyRecovery(ctx, "perf")
		must(t, err)
		if !recovery.Verified || recovery.FullReplay {
			t.Fatal(recovery)
		}
		results = append(results, map[string]any{"history_physical_events": n, "history_days": 1, "measurements": 3, "operation_ms": times, "median_ms": sorted[1], "median_budget_ms": budget, "execution": runs, "process_peak_rss_bytes": rss, "independent_pnl_after_third_revision": fmt.Sprint(cycles*8 + 4), "full_state_reference_match": true})
		server.Close()
	}
	if path := os.Getenv("PNL_TAIL_HTTP_PERF_REPORT"); path != "" {
		b, err := json.MarshalIndent(map[string]any{"results": results, "scope": "real TCP HTTP + MySQL; unchanged original one-day physical workload, three middle-event revisions; 20k test-only limit permits revisions above production 10k guard; ten-day retained prefix is verified separately"}, "", "  ")
		must(t, err)
		must(t, os.WriteFile(path, b, 0644))
	}
}
