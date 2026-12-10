//go:build integration && performance

package mysql

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"runtime"
	"sort"
	"syscall"
	"testing"
	"time"

	httpapi "github.com/everfid-ever/pnl-engine/biz/adaptor/controller/pnlapi"
	"github.com/everfid-ever/pnl-engine/biz/adaptor/csvimport"
	application "github.com/everfid-ever/pnl-engine/biz/application/service"
	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
)

type performanceFixture struct {
	events, prices string
	input          pnl.Input
	cycles, pt     int
}

func makePerformanceFixture(t *testing.T, n int) performanceFixture {
	t.Helper()
	cycles := (n - 2) / 2
	f := performanceFixture{cycles: cycles, pt: (cycles + 1) / 2, input: pnl.Input{Now: now(), From: at("2026-12-08T00:00:00Z"), To: at("2026-12-09T00:00:00Z"), At: at("2026-12-09T00:00:00Z")}}
	var events, prices bytes.Buffer
	ew, pw := csv.NewWriter(&events), csv.NewWriter(&prices)
	must(t, ew.Write([]string{"event_id", "revision", "type", "occurred_at", "sequence", "payload"}))
	must(t, pw.Write([]string{"asset", "observed_at", "revision", "voided", "price_usdt"}))
	appendEvent := func(e pnl.Event, payload any) {
		b, err := json.Marshal(payload)
		must(t, err)
		must(t, ew.Write([]string{e.ID, fmt.Sprint(e.Revision), string(e.Type), e.OccurredAt.Format(time.RFC3339Nano), fmt.Sprint(e.Sequence), string(b)}))
		f.input.Events = append(f.input.Events, e)
	}
	opening := pnl.Event{ID: "opening", Revision: 1, Type: pnl.Opening, OccurredAt: at("2026-12-08T09:00:00Z"), Sequence: 1, Opening: []pnl.Holding{{Asset: "USDT", Quantity: dec("100000"), BasisMode: pnl.Provided, TotalCost: ptr("100000")}}}
	appendEvent(opening, struct {
		Holdings []pnl.Holding `json:"holdings"`
	}{opening.Opening})
	begin := at("2026-12-08T10:00:00Z")
	for i := range cycles {
		category := "STANDARD"
		if i%2 == 0 {
			category = "PT"
		}
		buy := pnl.Event{ID: fmt.Sprintf("buy-%04d", i), Revision: 1, Type: pnl.TradeEvent, OccurredAt: begin.Add(time.Duration(i*2) * time.Second), Sequence: 1, Trade: &pnl.Trade{Symbol: "BTC-USDT", Side: "BUY", Quantity: dec("1"), Price: dec("100"), QuoteAmount: dec("100"), FeeAsset: "USDT", FeeAmount: dec("1"), FeeCategory: category}}
		appendEvent(buy, buy.Trade)
		sell := pnl.Event{ID: fmt.Sprintf("sell-%04d", i), Revision: 1, Type: pnl.TradeEvent, OccurredAt: begin.Add(time.Duration(i*2+1) * time.Second), Sequence: 1, Trade: &pnl.Trade{Symbol: "BTC-USDT", Side: "SELL", Quantity: dec("1"), Price: dec("110"), QuoteAmount: dec("110"), FeeAsset: "USDT", FeeAmount: dec("1"), FeeCategory: "STANDARD"}}
		appendEvent(sell, sell.Trade)
	}
	correction := f.input.Events[1]
	trade := *correction.Trade
	trade.Price, trade.QuoteAmount = dec("99"), dec("99")
	correction.Trade = &trade
	correction.Revision = 2
	appendEvent(correction, correction.Trade)
	price := func(stamp time.Time, value string) {
		p := pnl.Price{Asset: "BTC", ObservedAt: stamp, Revision: 1, Value: ptr(value)}
		f.input.Prices = append(f.input.Prices, p)
		must(t, pw.Write([]string{"BTC", stamp.Format(time.RFC3339Nano), "1", "", value}))
	}
	price(f.input.From, "100")
	for i := 0; i <= cycles*2; i += 300 {
		price(begin.Add(time.Duration(i)*time.Second), "100")
	}
	price(at("2026-12-08T23:59:00Z"), "110")
	ew.Flush()
	pw.Flush()
	must(t, ew.Error())
	must(t, pw.Error())
	f.events, f.prices = events.String(), prices.String()
	return f
}

type performanceResult struct {
	Records     int     `json:"physical_event_records"`
	Cycles      int     `json:"round_trips"`
	ImportMS    float64 `json:"csv_http_import_ms"`
	RetryMS     float64 `json:"csv_retry_ms"`
	SummaryMS   float64 `json:"summary_median_ms"`
	TradeMS     float64 `json:"trade_median_ms"`
	ReferenceMS float64 `json:"full_reference_ms"`
	PeakRSS     int64   `json:"process_peak_rss_bytes_so_far"`
	HeapAfterGC uint64  `json:"heap_after_gc_bytes"`
	Allocated   uint64  `json:"total_allocated_bytes"`
	PNL         string  `json:"expected_pnl_usdt"`
	Version     string  `json:"data_version"`
}

func elapsed(start time.Time) float64 { return float64(time.Since(start).Microseconds()) / 1000 }
func TestM1Performance(t *testing.T) {
	// Local M1 budgets are declared BEFORE measurement, not final M4 SLOs.
	results := []performanceResult{}
	for _, n := range []int{1000, 10000} {
		d := newDatabase(t, true)
		fixture := makePerformanceFixture(t, n)
		api, err := httpapi.New(application.New(app(t, d.s)), httpToken, nil)
		must(t, err)
		server := httptest.NewServer(api)
		httpCall(t, server, "POST", "/api/v1/accounts", `{"account_id":"perf","name":"M1 performance"}`, 201)
		_, err = csvimport.Import(ctx, stringsReader(fixture.prices), csvOptions(server.URL, "perf", "prices"), nil)
		must(t, err)
		runtime.GC()
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		start := time.Now()
		imported, err := csvimport.Import(ctx, stringsReader(fixture.events), csvOptions(server.URL, "perf", "events"), nil)
		must(t, err)
		r := performanceResult{Records: n, Cycles: fixture.cycles, ImportMS: elapsed(start), PNL: fmt.Sprint(fixture.cycles*8 + 1), Version: imported.Version}
		if imported.Added != n || imported.Duplicates != 0 || imported.Version != fmt.Sprint(1+n/500) {
			t.Fatal(imported)
		}
		medians := func(path string, assert func(map[string]any)) float64 {
			times := []float64{}
			for range 3 {
				start := time.Now()
				body := httpCall(t, server, "GET", path, "", 200)
				times = append(times, elapsed(start))
				assert(body)
			}
			sort.Float64s(times)
			return times[1]
		}
		r.SummaryMS = medians("/api/v1/accounts/perf/summary", func(body map[string]any) {
			if httpField(body, "data.pnl_usdt") != r.PNL || httpField(body, "data.end_equity_usdt") != fmt.Sprint(100000+fixture.cycles*8+1) {
				t.Fatal(body)
			}
		})
		r.TradeMS = medians("/api/v1/accounts/perf/trade-pnl", func(body map[string]any) {
			if httpField(body, "data.totals.total_pnl_usdt") != r.PNL || httpField(body, "data.totals.total_buy_value_usdt") != fmt.Sprint(fixture.cycles*100-1) || httpField(body, "data.totals.total_fee_value_usdt") != fmt.Sprint(fixture.cycles*2) || httpField(body, "data.totals.pt_fee_value_usdt") != fmt.Sprint(fixture.pt) {
				t.Fatal(body)
			}
		})
		engine, err := pnl.New(pnl.DefaultRules())
		must(t, err)
		start = time.Now()
		reference, err := engine.Analyze(fixture.input)
		must(t, err)
		r.ReferenceMS = elapsed(start)
		got, err := reference.Summary.PNL.Format(18)
		must(t, err)
		if got != r.PNL {
			t.Fatal("independent cash expectation failed", got, r.PNL)
		}
		got, err = reference.TradeTotals.TotalPNL.Format(18)
		must(t, err)
		if got != r.PNL {
			t.Fatal("independent trade expectation failed", got, r.PNL)
		}
		start = time.Now()
		retry, err := csvimport.Import(ctx, stringsReader(fixture.events), csvOptions(server.URL, "perf", "events"), nil)
		must(t, err)
		r.RetryMS = elapsed(start)
		if retry.Added != 0 || retry.Duplicates != n || retry.Version != r.Version {
			t.Fatal(retry)
		}
		snapshot, err := d.s.Snapshot(ctx, "perf")
		must(t, err)
		if len(snapshot.Events) != n {
			t.Fatal("revision records were dropped")
		}
		runtime.KeepAlive(fixture)
		runtime.GC()
		runtime.ReadMemStats(&after)
		r.HeapAfterGC = after.HeapAlloc
		r.Allocated = after.TotalAlloc - before.TotalAlloc
		var usage syscall.Rusage
		must(t, syscall.Getrusage(syscall.RUSAGE_SELF, &usage))
		r.PeakRSS = usage.Maxrss
		if runtime.GOOS != "darwin" {
			r.PeakRSS *= 1024
		}
		importBudget, queryBudget, referenceBudget := 15000., 3000., 2000.
		if n == 10000 {
			importBudget, queryBudget, referenceBudget = 120000, 5000, 10000
		}
		if r.ImportMS > importBudget || r.SummaryMS > queryBudget || r.TradeMS > queryBudget || r.ReferenceMS > referenceBudget || r.PeakRSS > 512<<20 {
			t.Errorf("M1 local budget exceeded: %+v", r)
		}
		results = append(results, r)
		server.Close()
		must(t, d.s.Close())
	}
	report := map[string]any{"go": runtime.Version(), "os": runtime.GOOS, "arch": runtime.GOARCH, "cpu_count": runtime.NumCPU(), "scope": "one Go test process includes CSV client, HTTP server, SQL driver, fixture and reference calculator; RSS is cumulative peak; queries are median of 3", "targets": map[string]any{"1000": map[string]int{"import_ms": 15000, "query_ms": 3000, "reference_ms": 2000}, "10000": map[string]int{"import_ms": 120000, "query_ms": 5000, "reference_ms": 10000}, "peak_rss_bytes": 512 << 20}, "results": results}
	b, err := json.MarshalIndent(report, "", "  ")
	must(t, err)
	t.Log(string(b))
	if path := os.Getenv("PNL_PERF_REPORT"); path != "" {
		must(t, os.WriteFile(path, append(b, '\n'), 0600))
	}
}

func stringsReader(s string) *bytes.Reader { return bytes.NewReader([]byte(s)) }
