//go:build integration && performance

package integration

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http/httptest"
	"os"
	"runtime"
	"sort"
	"syscall"
	"testing"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/adaptor/csvimport"
	"github.com/everfid-ever/pnl-engine/biz/conf"
	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
)

func referenceWorkload(t *testing.T, n int) (pnl.Rules, pnl.Input) {
	t.Helper()
	b, err := os.ReadFile("../../testdata/rules/v2.json")
	must(t, err)
	rules, err := conf.ParseRules(b)
	must(t, err)
	fixture := makePerformanceFixture(t, n)
	in := fixture.input
	in.At = in.To
	in.Prices = nil
	in.Events[0].Opening = []pnl.Holding{}
	for _, v := range []struct{ asset, q, cost string }{{"USDT", "100000000", "100000000"}, {"BTC", "10000", "200000000"}, {"ETH", "10000", "1000000"}, {"BNB", "10000", "1000000"}} {
		in.Events[0].Opening = append(in.Events[0].Opening, pnl.Holding{Asset: v.asset, Quantity: dec(v.q), BasisMode: pnl.Provided, TotalCost: ptr(v.cost)})
	}
	// Physical order is historical input order, including the first buy revision.
	for i := 1; i < len(in.Events); i++ {
		event := in.Events[i]
		tr := *event.Trade
		cycle := (i - 1) / 2
		if event.Revision == 2 {
			cycle = 0
		}
		tr.Symbol = "ETH-USDT"
		if cycle%2 == 0 {
			tr.Symbol = "ETH-BTC"
			tr.Price, err = tr.Price.Quo(dec("20000"))
			must(t, err)
			tr.QuoteAmount, err = tr.QuoteAmount.Quo(dec("20000"))
			must(t, err)
		}
		tr.FeeAsset = "BNB"
		tr.FeeAmount = dec("0.01")
		event.Trade = &tr
		in.Events[i] = event
	}
	addPrices := func(stamp time.Time) {
		for asset, value := range map[string]string{"BTC": "20000", "ETH": "100", "BNB": "100"} {
			in.Prices = append(in.Prices, pnl.Price{Asset: asset, ObservedAt: stamp, Revision: 1, Value: ptr(value)})
		}
	}
	addPrices(in.From)
	addPrices(in.Events[0].OccurredAt)
	for i := 0; i <= fixture.cycles*2+400; i += 300 {
		addPrices(at("2026-12-08T10:00:00Z").Add(time.Duration(i) * time.Second))
	}
	addPrices(at("2026-12-08T23:59:00Z"))
	return rules, in
}

func TestMultiQuoteReferencePerformance(t *testing.T) {
	results := []map[string]any{}
	for _, n := range []int{1000, 10000} {
		rules, base := referenceWorkload(t, n)
		engine, err := pnl.New(rules)
		must(t, err)
		cycles := (n - 2) / 2
		expected := int64(cycles*8 + 1)
		appended := base
		appended.Events = append([]pnl.Event(nil), base.Events...)
		last := base.Events[len(base.Events)-2].OccurredAt
		for i := range 50 {
			for j := range 2 {
				side, usd := "BUY", "100"
				if j == 1 {
					side, usd = "SELL", "110"
				}
				symbol := "ETH-USDT"
				price := dec(usd)
				if (cycles+i)%2 == 0 {
					symbol = "ETH-BTC"
					price, err = price.Quo(dec("20000"))
					must(t, err)
				}
				appended.Events = append(appended.Events, pnl.Event{ID: fmt.Sprintf("append-%03d-%d", i, j), Revision: 1, Type: pnl.TradeEvent, OccurredAt: last.Add(time.Duration(i*2+j+1) * time.Second), Sequence: 1, Trade: &pnl.Trade{Symbol: symbol, Side: side, Quantity: dec("1"), Price: price, QuoteAmount: price, FeeAsset: "BNB", FeeAmount: dec("0.01"), FeeCategory: "STANDARD"}})
			}
		}
		revised := base
		revised.Events = append([]pnl.Event(nil), base.Events...)
		mid := base.Events[1+2*(cycles/2)]
		tr := *mid.Trade
		factor := dec("0.99")
		tr.Price, err = tr.Price.Mul(factor)
		must(t, err)
		tr.QuoteAmount, err = tr.QuoteAmount.Mul(factor)
		must(t, err)
		mid.Trade = &tr
		mid.Revision = 2
		revised.Events = append(revised.Events, mid)
		changed := base
		changed.Prices = append([]pnl.Price(nil), base.Prices...)
		quoteAt := mid.OccurredAt.Truncate(5 * time.Minute)
		changed.Prices = append(changed.Prices, pnl.Price{Asset: "BTC", ObservedAt: quoteAt, Revision: 2, Value: ptr("22000")})
		// Independent rational delta: a BTC quote's extra 2000 USD mark changes
		// executed values in this 5-minute window, but not the native wallet legs.
		delta := big.NewRat(expected, 1)
		for _, v := range base.Events {
			if v.Trade == nil || v.Trade.Symbol != "ETH-BTC" || v.OccurredAt.Before(quoteAt) || !v.OccurredAt.Before(quoteAt.Add(5*time.Minute)) {
				continue
			}
			value, ok := new(big.Rat).SetString(v.Trade.QuoteAmount.String())
			if !ok {
				t.Fatal("bad rational fixture")
			}
			value.Mul(value, big.NewRat(2000, 1))
			if v.Trade.Side == "BUY" {
				delta.Sub(delta, value)
			} else {
				delta.Add(delta, value)
			}
		}
		if !delta.IsInt() {
			t.Fatal("expected integer PNL in frozen scenario", delta)
		}
		scenarios := []struct {
			name         string
			in           pnl.Input
			asset, trade int64
		}{{"full", base, expected, expected}, {"append_100_full_replay", appended, expected + 400, expected + 400}, {"middle_event_revision_full_replay", revised, expected + 1, expected + 1}, {"quote_price_correction_full_replay", changed, expected, delta.Num().Int64()}}
		for _, c := range scenarios {
			start := time.Now()
			report, err := engine.Analyze(c.in)
			must(t, err)
			ms := elapsed(start)
			asset, err := report.Summary.PNL.Format(18)
			must(t, err)
			trade, err := report.TradeTotals.TotalPNL.Format(18)
			must(t, err)
			if asset != fmt.Sprint(c.asset) || trade != fmt.Sprint(c.trade) {
				t.Fatalf("%d/%s asset=%s trade=%s expected %d/%d", n, c.name, asset, trade, c.asset, c.trade)
			}
			var usage syscall.Rusage
			must(t, syscall.Getrusage(syscall.RUSAGE_SELF, &usage))
			rss := usage.Maxrss
			if runtime.GOOS != "darwin" {
				rss *= 1024
			}
			budget := 2000.
			if n == 10000 {
				budget = 10000
			}
			if ms > budget || rss > 512<<20 {
				t.Error("reference budget exceeded", ms, rss)
			}
			results = append(results, map[string]any{"history_records": n, "scenario": c.name, "input_event_records": len(c.in.Events), "input_price_records": len(c.in.Prices), "full_replay_ms": ms, "process_peak_rss_bytes_so_far": rss, "expected_asset_pnl_usdt": asset, "expected_trade_pnl_usdt": trade, "actual_sql_reads": nil, "incremental_recomputed_boundaries": nil})
		}
		withdrawn := base
		withdrawn.Prices = append(append([]pnl.Price(nil), base.Prices...), pnl.Price{Asset: "BTC", ObservedAt: quoteAt, Revision: 2, Voided: true})
		start := time.Now()
		report, err := engine.Analyze(withdrawn)
		ms := elapsed(start)
		var business *pnl.Error
		if !errors.As(err, &business) || business.Reason != "MISSING_HISTORICAL_PRICE" || report.RulesVersion != "" {
			t.Fatal("invalid withdrawal produced a report", err)
		}
		results = append(results, map[string]any{"history_records": n, "scenario": "quote_price_withdrawal_rejected", "full_replay_ms": ms, "reason": business.Reason, "field": business.Field, "report_published": false})
	}
	report := map[string]any{"scope": "actual v2 pure complete reference calculation; no SQL, checkpoint, incremental or tail recomputation claim; 10k+100 uses pure calculator only; budgets retain previous full-reference limits", "go": runtime.Version(), "os": runtime.GOOS, "arch": runtime.GOARCH, "results": results}
	b, err := json.MarshalIndent(report, "", "  ")
	must(t, err)
	t.Log(string(b))
	if path := os.Getenv("PNL_MULTI_QUOTE_PERF_REPORT"); path != "" {
		must(t, os.WriteFile(path, append(b, '\n'), 0600))
	}
}

func TestMultiQuotePersistencePerformance(t *testing.T) {
	results := []map[string]any{}
	for _, n := range []int{1000, 10000} {
		d := newDatabase(t, true)
		rules, input := referenceWorkload(t, n)
		domain := persistenceDomain(t, d.s, rules)
		handler, err := newHTTPAPI(domain)
		must(t, err)
		server := httptest.NewServer(handler)
		httpCall(t, server, "POST", "/account/create", `{"account_id":"perf","name":"multi quote performance"}`, 201)
		var events, prices bytes.Buffer
		ew, pw := csv.NewWriter(&events), csv.NewWriter(&prices)
		must(t, ew.Write([]string{"event_id", "revision", "type", "occurred_at", "sequence", "payload"}))
		must(t, pw.Write([]string{"asset", "observed_at", "revision", "voided", "price_usdt"}))
		for _, event := range input.Events {
			var payload any = event.Trade
			if event.Type == pnl.Opening {
				payload = map[string]any{"holdings": event.Opening}
			}
			raw, err := json.Marshal(payload)
			must(t, err)
			must(t, ew.Write([]string{event.ID, fmt.Sprint(event.Revision), string(event.Type), event.OccurredAt.Format(time.RFC3339Nano), fmt.Sprint(event.Sequence), string(raw)}))
		}
		for _, price := range input.Prices {
			must(t, pw.Write([]string{price.Asset, price.ObservedAt.Format(time.RFC3339Nano), fmt.Sprint(price.Revision), "", price.Value.String()}))
		}
		ew.Flush()
		pw.Flush()
		must(t, ew.Error())
		must(t, pw.Error())
		_, err = csvimport.Import(ctx, bytes.NewReader(prices.Bytes()), csvOptions(server.URL, "perf", "prices"), nil)
		must(t, err)
		start := time.Now()
		imported, err := csvimport.Import(ctx, bytes.NewReader(events.Bytes()), csvOptions(server.URL, "perf", "events"), nil)
		must(t, err)
		importMS := elapsed(start)
		if imported.Added != n || imported.Version != fmt.Sprint(1+n/500) || imported.RulesDigest == "" {
			t.Fatal("CSV persisted identity/count/version mismatch", imported)
		}
		expected := fmt.Sprint(((n-2)/2)*8 + 1)
		query := func(path, field string) float64 {
			times := []float64{}
			for range 3 {
				start := time.Now()
				body := httpCall(t, server, "GET", path, "", 200)
				times = append(times, elapsed(start))
				if httpField(body, field) != expected || httpField(body, "meta.rules_digest") != imported.RulesDigest {
					t.Fatal("independent persisted PNL/identity expectation failed", body)
				}
			}
			sort.Float64s(times)
			return times[1]
		}
		summaryMS := query("/analysis/asset_summary?account_id=perf", "data.pnl_usdt")
		tradeMS := query("/analysis/trade_pnl?account_id=perf", "data.totals.total_pnl_usdt")
		start = time.Now()
		retry, err := csvimport.Import(ctx, bytes.NewReader(events.Bytes()), csvOptions(server.URL, "perf", "events"), nil)
		must(t, err)
		retryMS := elapsed(start)
		if retry.Duplicates != n || retry.Version != imported.Version {
			t.Fatal(retry)
		}
		snapshot, err := d.s.Snapshot(ctx, "perf")
		must(t, err)
		if len(snapshot.Events) != n || snapshot.Projection.SchemaVersion != 2 {
			t.Fatal("schema/input history lost")
		}
		var rows int
		must(t, d.db.QueryRow("SELECT (SELECT COUNT(*) FROM asset_pnl WHERE account_id='perf' AND state->>'$.state_schema_version'='2')+(SELECT COUNT(*) FROM trade_pnl WHERE account_id='perf' AND state->>'$.state_schema_version'='2')").Scan(&rows))
		if rows != 14 {
			t.Fatal("schema2 rows missing", rows)
		}
		var usage syscall.Rusage
		must(t, syscall.Getrusage(syscall.RUSAGE_SELF, &usage))
		rss := usage.Maxrss
		if runtime.GOOS != "darwin" {
			rss *= 1024
		}
		importBudget, queryBudget := 15000., 3000.
		if n == 10000 {
			importBudget, queryBudget = 120000, 5000
		}
		if importMS > importBudget || summaryMS > queryBudget || tradeMS > queryBudget || rss > 512<<20 {
			t.Error("local persistence budget exceeded", n, importMS, summaryMS, tradeMS, rss)
		}
		results = append(results, map[string]any{"physical_event_records": n, "csv_http_import_ms": importMS, "csv_retry_ms": retryMS, "summary_median_ms": summaryMS, "trade_median_ms": tradeMS, "process_peak_rss_bytes_so_far": rss, "schema2_rows": rows, "expected_pnl_usdt": expected, "data_version": imported.Version, "rules_digest": imported.RulesDigest, "actual_read_records": nil, "incremental_recomputed_boundaries": nil})
		server.Close()
	}
	report := map[string]any{"scope": "real CSV+TCP HTTP+MySQL schema2 publication and full reference queries, same existing local M1 budget ceilings; no incremental or concurrent throughput claim", "go": runtime.Version(), "os": runtime.GOOS, "arch": runtime.GOARCH, "results": results}
	b, err := json.MarshalIndent(report, "", "  ")
	must(t, err)
	t.Log(string(b))
	if file := os.Getenv("PNL_MULTI_QUOTE_PERSISTENCE_PERF_REPORT"); file != "" {
		must(t, os.WriteFile(file, append(b, '\n'), 0600))
	}
}
