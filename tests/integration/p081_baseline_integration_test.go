//go:build integration && performance

package integration

import (
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"syscall"
	"testing"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
)

// This freezes full replay workloads, not a claim of v2/incremental execution.
// Analyze has no repository record limit; production M1's 10k cap is unchanged.
func TestP081FullReplayBaseline(t *testing.T) {
	engine, err := pnl.New(pnl.DefaultRules())
	must(t, err)
	results := []map[string]any{}
	for _, n := range []int{1000, 10000} {
		fixture := makePerformanceFixture(t, n)
		base := fixture.input
		appended := base
		appended.Events = append([]pnl.Event(nil), base.Events...)
		last := base.Events[len(base.Events)-2].OccurredAt
		for i := range 50 {
			for j := range 2 {
				side, price := "BUY", "100"
				if j == 1 {
					side, price = "SELL", "110"
				}
				appended.Events = append(appended.Events, pnl.Event{ID: fmt.Sprintf("append-%03d-%d", i, j), Revision: 1, Type: pnl.TradeEvent, OccurredAt: last.Add(time.Duration(i*2+j+1) * time.Second), Sequence: 1, Trade: &pnl.Trade{Symbol: "BTC-USDT", Side: side, Quantity: dec("1"), Price: dec(price), QuoteAmount: dec(price), FeeAsset: "USDT", FeeAmount: dec("1"), FeeCategory: "STANDARD"}})
			}
		}
		revised := base
		revised.Events = append([]pnl.Event(nil), base.Events...)
		e := base.Events[1+2*(fixture.cycles/2)]
		tr := *e.Trade
		tr.Price, tr.QuoteAmount = dec("99"), dec("99")
		e.Trade = &tr
		e.Revision = 2
		revised.Events = append(revised.Events, e)
		for _, c := range []struct {
			name     string
			input    pnl.Input
			expected int
		}{{"full", base, fixture.cycles*8 + 1}, {"append_100_full_replay", appended, fixture.cycles*8 + 401}, {"middle_event_revision_full_replay", revised, fixture.cycles*8 + 2}} {
			start := time.Now()
			report, err := engine.Analyze(c.input)
			must(t, err)
			ms := elapsed(start)
			asset, err := report.Summary.PNL.Format(18)
			must(t, err)
			trade, err := report.TradeTotals.TotalPNL.Format(18)
			must(t, err)
			if asset != fmt.Sprint(c.expected) || trade != asset {
				t.Fatalf("%d/%s expected %d got %s/%s", n, c.name, c.expected, asset, trade)
			}
			var usage syscall.Rusage
			must(t, syscall.Getrusage(syscall.RUSAGE_SELF, &usage))
			rss := usage.Maxrss
			if runtime.GOOS != "darwin" {
				rss *= 1024
			}
			results = append(results, map[string]any{"history_records": n, "scenario": c.name, "input_event_records": len(c.input.Events), "input_price_records": len(c.input.Prices), "full_replay_ms": ms, "process_peak_rss_bytes_so_far": rss, "expected_pnl_usdt": asset, "actual_read_records": nil, "recomputed_boundaries": nil})
		}
	}
	report := map[string]any{"scope": "M1 pure full replay baseline; supplied input lengths are not instrumented SQL reads or incremental work counts; quote correction/withdrawal on v2 NOT_RUN until P08.2", "go": runtime.Version(), "os": runtime.GOOS, "arch": runtime.GOARCH, "results": results}
	b, err := json.MarshalIndent(report, "", "  ")
	must(t, err)
	t.Log(string(b))
	if file := os.Getenv("PNL_P081_BASELINE_REPORT"); file != "" {
		must(t, os.WriteFile(file, append(b, '\n'), 0600))
	}
}
