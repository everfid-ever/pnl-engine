//go:build integration

package integration

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/adaptor/csvimport"
	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
	mapper "github.com/everfid-ever/pnl-engine/biz/infra/mapper/mysql"
)

// Test instrumentation wraps the real repository; no production fault/counter
// injection, debug endpoint or alternate calculation path is introduced.
type observedAppendRepository struct {
	*mapper.Store
	mu   sync.Mutex
	runs []portfolio.ExecutionStats
}

func (s *observedAppendRepository) UpdateAppend(ctx context.Context, id string, events []portfolio.EventRecord, prices []portfolio.PriceRecord, fn func(portfolio.AppendSnapshot) (portfolio.Change, error), full func(portfolio.Snapshot) (portfolio.Change, error)) (portfolio.WriteResult, error) {
	r, err := s.Store.UpdateAppend(ctx, id, events, prices, fn, full)
	s.mu.Lock()
	defer s.mu.Unlock()
	if r.Execution != nil {
		s.runs = append(s.runs, *r.Execution)
	}
	return r, err
}
func (s *observedAppendRepository) reset() { s.mu.Lock(); defer s.mu.Unlock(); s.runs = nil }
func (s *observedAppendRepository) stats() []portfolio.ExecutionStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]portfolio.ExecutionStats{}, s.runs...)
}
func appendCSV(t *testing.T) ([]byte, []byte, []byte) {
	t.Helper()
	var events, prices, closing bytes.Buffer
	ew, pw, cw := csv.NewWriter(&events), csv.NewWriter(&prices), csv.NewWriter(&closing)
	must(t, ew.Write([]string{"event_id", "revision", "type", "occurred_at", "sequence", "payload"}))
	for _, w := range []*csv.Writer{pw, cw} {
		must(t, w.Write([]string{"asset", "observed_at", "revision", "voided", "price_usdt"}))
	}
	for i := 0; i < 100; i++ {
		stamp := at("2026-12-09T09:00:00Z").Add(time.Duration(i) * time.Minute)
		symbol, price, quote := "ETH-USDT", "100", "100"
		if i%4 < 2 {
			symbol, price, quote = "ETH-BTC", "0.005", "0.005"
		}
		side := "BUY"
		if i%2 == 1 {
			side = "SELL"
		}
		payload := pnl.Trade{Symbol: symbol, Side: side, Quantity: dec("1"), Price: dec(price), QuoteAmount: dec(quote), FeeAsset: "BNB", FeeAmount: dec("0.001"), FeeCategory: "PT"}
		raw, err := json.Marshal(payload)
		must(t, err)
		must(t, ew.Write([]string{fmt.Sprintf("ordinary-%03d", i), "1", "TRADE", stamp.Format(time.RFC3339Nano), "1", string(raw)}))
		for _, v := range []struct{ a, p string }{{"ETH", "100"}, {"BTC", "20000"}, {"BNB", "100"}} {
			must(t, pw.Write([]string{v.a, stamp.Format(time.RFC3339Nano), "1", "", v.p}))
		}
	}
	for _, v := range []struct{ a, p string }{{"ETH", "160"}, {"BTC", "20000"}, {"BNB", "100"}} {
		must(t, cw.Write([]string{v.a, "2026-12-09T23:59:00Z", "1", "", v.p}))
	}
	for _, w := range []*csv.Writer{ew, pw, cw} {
		w.Flush()
		must(t, w.Error())
	}
	return events.Bytes(), prices.Bytes(), closing.Bytes()
}
func assertAppendRows(t *testing.T, d database, id string, clock time.Time, rules pnl.Rules) {
	t.Helper()
	snap, err := d.s.Snapshot(ctx, id)
	must(t, err)
	events := []pnl.Event{}
	prices := []pnl.Price{}
	for _, v := range snap.Events {
		events = append(events, v.Event)
	}
	for _, v := range snap.Prices {
		prices = append(prices, v.Price)
	}
	engine, err := pnl.New(rules)
	must(t, err)
	full, err := engine.Project(events, prices, clock, 100000)
	must(t, err)
	assets := map[string]pnl.AssetSnapshot{}
	trades := map[string]pnl.TradeState{}
	for _, v := range full.Assets {
		assets[v.Asset+v.AsOf.Format(time.RFC3339)] = v
	}
	for _, v := range full.Trades {
		trades[v.Symbol+v.AsOf.Format(time.RFC3339)] = v.State
	}
	rows, err := d.db.Query(`SELECT asset,as_of,state,daily_pnl FROM asset_pnl WHERE account_id=?`, id)
	must(t, err)
	seen := 0
	for rows.Next() {
		var asset string
		var boundary time.Time
		var state []byte
		var daily *string
		must(t, rows.Scan(&asset, &boundary, &state, &daily))
		var got pnl.AssetState
		must(t, json.Unmarshal(state, &got))
		expected, ok := assets[asset+boundary.Format(time.RFC3339)]
		var wantDaily *string
		if expected.DailyPNL != nil {
			s := expected.DailyPNL.String()
			wantDaily = &s
		}
		if !ok || !reflect.DeepEqual(got, expected.State) || !reflect.DeepEqual(daily, wantDaily) {
			t.Fatal("persisted asset state/PNL differs from full reference")
		}
		seen++
	}
	must(t, rows.Err())
	must(t, rows.Close())
	if !snap.Sparse && seen != len(assets) {
		t.Fatal("asset row count differs")
	}
	rows, err = d.db.Query(`SELECT symbol,as_of,state FROM trade_pnl WHERE account_id=?`, id)
	must(t, err)
	seen = 0
	for rows.Next() {
		var symbol string
		var boundary time.Time
		var state []byte
		must(t, rows.Scan(&symbol, &boundary, &state))
		var got pnl.TradeState
		must(t, json.Unmarshal(state, &got))
		want, ok := trades[symbol+boundary.Format(time.RFC3339)]
		if !ok || !reflect.DeepEqual(got, want) {
			t.Fatal("persisted symbol state differs from full reference")
		}
		seen++
	}
	must(t, rows.Err())
	must(t, rows.Close())
	if !snap.Sparse && seen != len(trades) {
		t.Fatal("trade row count differs")
	}
	if snap.Sparse {
		read, err := d.s.RecoverySnapshot(ctx, id)
		must(t, err)
		expected := map[time.Time]pnl.Checkpoint{}
		for _, cp := range full.Checkpoints {
			expected[cp.AsOf] = cp
		}
		for _, cp := range read.Checkpoints {
			want, ok := expected[cp.AsOf]
			if !ok || !reflect.DeepEqual(cp.Assets, want.Assets) || !reflect.DeepEqual(cp.Trades, want.Trades) || !reflect.DeepEqual(cp.Links, want.Links) {
				t.Fatal("sparse dense-boundary financial coverage differs")
			}
		}
		if len(read.Checkpoints) != len(full.Checkpoints) {
			t.Fatal("sparse boundary coverage missing")
		}
	}
}
func TestOrdinaryAppendCSVHTTPFinancialContract(t *testing.T) {
	d := newDatabase(t, true)
	repo := &observedAppendRepository{Store: d.s}
	clock := now()
	var clockMu sync.RWMutex
	rules := persistenceRules(t)
	domain, err := portfolio.New(repo, rules, portfolio.DefaultLimits(), func() time.Time { clockMu.RLock(); defer clockMu.RUnlock(); return clock })
	must(t, err)
	handler, err := newHTTPAPI(domain)
	must(t, err)
	server := httptest.NewServer(handler)
	defer server.Close()
	httpCall(t, server, "POST", "/account/create", `{"account_id":"demo","name":"ordinary append"}`, 201)
	for _, kind := range []string{"prices", "events"} {
		f, err := os.Open("../../testdata/multi-quote/multi-" + kind + ".csv")
		must(t, err)
		_, err = csvimport.Import(ctx, f, csvOptions(server.URL, "demo", kind), nil)
		must(t, f.Close())
		must(t, err)
	}
	repo.reset()
	events, prices, closing := appendCSV(t)
	_, err = csvimport.Import(ctx, bytes.NewReader(prices), csvOptions(server.URL, "demo", "prices"), nil)
	must(t, err)
	_, err = csvimport.Import(ctx, bytes.NewReader(events), csvOptions(server.URL, "demo", "events"), nil)
	must(t, err)
	clockMu.Lock()
	clock = at("2026-12-10T12:00:00Z")
	clockMu.Unlock()
	_, err = csvimport.Import(ctx, bytes.NewReader(closing), csvOptions(server.URL, "demo", "prices"), nil)
	must(t, err)
	runs := repo.stats()
	if len(runs) != 3 {
		t.Fatal(runs)
	}
	for _, r := range runs {
		if r.Mode != "append" {
			t.Fatal("CSV bypassed actual append", r)
		}
	}
	assertAppendRows(t, d, "demo", clock, rules)
	summary := httpCall(t, server, "GET", "/analysis/asset_summary?account_id=demo&from_date=2026-12-08&to_date=2026-12-10", "", 200)
	if httpField(summary, "data.pnl_usdt") != "313" || httpField(summary, "meta.data_version") != "5" {
		t.Fatal(summary)
	}
	responses := map[string]any{"summary": summary}
	for name, path := range map[string]string{"trades": "/analysis/trade_pnl?account_id=demo&from_date=2026-12-08&to_date=2026-12-10", "daily": "/analysis/asset_daily?account_id=demo&from_date=2026-12-08&to_date=2026-12-10", "balances": "/analysis/balances?account_id=demo&at=2026-12-10T00:00:00Z"} {
		responses[name] = httpCall(t, server, "GET", path, "", 200)
	}
	var oldRows, newRows int
	must(t, d.db.QueryRow(`SELECT (SELECT COUNT(*) FROM asset_pnl WHERE account_id='demo' AND data_version=2)+(SELECT COUNT(*) FROM trade_pnl WHERE account_id='demo' AND data_version=2)`).Scan(&oldRows))
	must(t, d.db.QueryRow(`SELECT (SELECT COUNT(*) FROM asset_pnl WHERE account_id='demo' AND data_version=5)+(SELECT COUNT(*) FROM trade_pnl WHERE account_id='demo' AND data_version=5)`).Scan(&newRows))
	if oldRows != 21 || newRows != 6 {
		t.Fatal("CSV rewrote prefix or omitted new boundary", oldRows, newRows)
	}
	if path := os.Getenv("PNL_APPEND_HTTP_REPORT"); path != "" {
		for _, response := range responses {
			if v, ok := response.(map[string]any); ok {
				if meta, ok := v["meta"].(map[string]any); ok {
					meta["request_id"] = "<request_id>"
				}
			}
		}
		b, err := json.MarshalIndent(map[string]any{"source": "real CSV + TCP HTTP + MySQL", "execution": runs, "preserved_old_version_rows": oldRows, "new_boundary_rows": newRows, "independent_pnl": "313", "responses": responses}, "", "  ")
		must(t, err)
		must(t, os.WriteFile(path, b, 0644))
	}
}
