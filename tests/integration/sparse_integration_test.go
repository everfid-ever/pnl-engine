//go:build integration

package integration

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	mapper "github.com/everfid-ever/pnl-engine/biz/infra/mapper/mysql"
	"net/http/httptest"
	"os"
	"reflect"
	"regexp"
	"sync"
	"testing"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/adaptor/csvimport"
	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
)

type fullReferenceRepository struct{ *mapper.Store }

func (s fullReferenceRepository) Snapshot(ctx context.Context, id string) (portfolio.Snapshot, error) {
	snap, err := s.Store.Snapshot(ctx, id)
	snap.Sparse = false
	snap.AssetStates = nil
	return snap, err
}
func normalizedSparseHTTP(t *testing.T, body map[string]any) map[string]any {
	t.Helper()
	b, err := json.Marshal(body)
	must(t, err)
	var copy map[string]any
	must(t, json.Unmarshal(b, &copy))
	meta := copy["meta"].(map[string]any)
	id, ok := meta["request_id"].(string)
	if !ok || !regexp.MustCompile(`^req-[0-9a-f]{32}$`).MatchString(id) {
		t.Fatal("invalid request_id")
	}
	meta["request_id"] = "<request_id>"
	return copy
}

func TestSparseCSVHTTPDailyValuationAndGapLinkContract(t *testing.T) {
	d := newDatabase(t, true)
	rules := persistenceRules(t)
	var clockMu sync.RWMutex
	clock := at("2026-12-07T12:00:00Z")
	domain, err := portfolio.New(d.s, rules, portfolio.DefaultLimits(), func() time.Time { clockMu.RLock(); defer clockMu.RUnlock(); return clock })
	must(t, err)
	handler, err := newHTTPAPI(domain)
	must(t, err)
	server := httptest.NewServer(handler)
	defer server.Close()
	httpCall(t, server, "POST", "/account/create", `{"account_id":"demo","name":"sparse daily gaps"}`, 201)
	var prices bytes.Buffer
	pw := csv.NewWriter(&prices)
	must(t, pw.Write([]string{"asset", "observed_at", "revision", "voided", "price_usdt"}))
	for _, v := range [][]string{{"ETH", "2026-12-01T08:59:00Z", "1", "", "100"}, {"ETH", "2026-12-01T23:59:00Z", "1", "", "110"}, {"ETH", "2026-12-02T23:59:00Z", "1", "", "120"}, {"ETH", "2026-12-05T23:59:00Z", "1", "", "150"}, {"ETH", "2026-12-06T23:59:00Z", "1", "", "160"}} {
		must(t, pw.Write(v))
	}
	pw.Flush()
	must(t, pw.Error())
	imported, err := csvimport.Import(ctx, bytes.NewReader(prices.Bytes()), csvOptions(server.URL, "demo", "prices"), nil)
	must(t, err)
	body := `{"account_id":"demo","events":[{"event_id":"opening","revision":1,"type":"OPENING","occurred_at":"2026-12-01T09:00:00Z","sequence":"1","payload":{"holdings":[{"asset":"ETH","quantity":"1","basis_mode":"PROVIDED","total_cost_usdt":"100"},{"asset":"USDT","quantity":"100","basis_mode":"PROVIDED","total_cost_usdt":"100"}]}}]}`
	httpCall(t, server, "POST", "/event/import", body, 200)
	reference, err := portfolio.New(fullReferenceRepository{d.s}, rules, portfolio.DefaultLimits(), func() time.Time { clockMu.RLock(); defer clockMu.RUnlock(); return clock })
	must(t, err)
	refHandler, err := newHTTPAPI(reference)
	must(t, err)
	refServer := httptest.NewServer(refHandler)
	defer refServer.Close()
	before, err := d.s.RecoverySnapshot(ctx, "demo")
	must(t, err)
	responses := map[string]any{}
	requests := map[string]string{}
	paths := map[string]string{"summary": "/analysis/asset_summary?account_id=demo&from_date=2026-12-02&to_date=2026-12-07", "daily": "/analysis/asset_daily?account_id=demo&from_date=2026-12-02&to_date=2026-12-07", "asset_daily": "/analysis/asset_daily?account_id=demo&from_date=2026-12-02&to_date=2026-12-07&asset=ETH", "trades": "/analysis/trade_pnl?account_id=demo&from_date=2026-12-02&to_date=2026-12-07", "balances": "/analysis/balances?account_id=demo&at=2026-12-07T00:04:00Z", "expired_balances": "/analysis/balances?account_id=demo&at=2026-12-07T00:04:01Z", "later_origin": "/analysis/asset_summary?account_id=demo&from_date=2026-12-06&to_date=2026-12-07", "stale_origin_trades": "/analysis/trade_pnl?account_id=demo&from_date=2026-12-05&to_date=2026-12-07", "btc_missing": "/analysis/btc_benchmark?account_id=demo&from_date=2026-12-02&to_date=2026-12-07"}
	for name, path := range paths {
		requests[name] = "GET " + path
		responses[name] = httpCall(t, server, "GET", path, "", 200)
		expected := httpCall(t, refServer, "GET", path, "", 200)
		if !reflect.DeepEqual(normalizedSparseHTTP(t, responses[name].(map[string]any)), normalizedSparseHTTP(t, expected)) {
			t.Fatal("complete sparse HTTP JSON differs from full reference", name)
		}
	}
	summary := responses["summary"].(map[string]any)
	if httpField(summary, "data.pnl_usdt") != "50" || httpField(summary, "data.cumulative_pnl_rate") != nil || httpField(summary, "meta.data_version") != "2" {
		t.Fatal(summary)
	}
	daily := responses["daily"].(map[string]any)
	items := httpField(daily, "data.items").([]any)
	if len(items) != 5 {
		t.Fatal("query omitted no-trade days", daily)
	}
	for i, v := range items {
		row := v.(map[string]any)
		if i == 0 || i == 4 {
			if row["pnl_usdt"] != "10" {
				t.Fatal(row)
			}
		} else if row["pnl_usdt"] != nil || row["daily_pnl_rate"] != nil {
			t.Fatal("unknown day became zero", row)
		}
		if i > 0 && row["cumulative_pnl_rate"] != nil {
			t.Fatal("cumulative link healed", row)
		}
	}
	if httpField(responses["later_origin"].(map[string]any), "data.cumulative_pnl_rate") != "0.04" {
		t.Fatal(responses["later_origin"])
	}
	known := httpField(responses["balances"].(map[string]any), "data.items").([]any)
	stale := httpField(responses["expired_balances"].(map[string]any), "data.items").([]any)
	for i, v := range known {
		row := v.(map[string]any)
		if row["asset"] == "ETH" {
			s := stale[i].(map[string]any)
			if row["quantity"] != "1" || row["market_value_usdt"] != "160" || s["quantity"] != "1" || s["market_value_usdt"] != nil {
				t.Fatal("age boundary changed known quantity", row, s)
			}
		}
	}
	assertAppendRows(t, d, "demo", clock, rules)
	after, err := d.s.RecoverySnapshot(ctx, "demo")
	must(t, err)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("read-only sparse queries published data")
	}
	clockMu.Lock()
	clock = at("2026-12-10T12:00:00Z")
	clockMu.Unlock()
	responses["after_publication"] = httpCall(t, server, "GET", "/analysis/asset_daily?account_id=demo&from_date=2026-12-08&to_date=2026-12-10", "", 200)
	rows := httpField(responses["after_publication"].(map[string]any), "data.items").([]any)
	if len(rows) != 2 || rows[0].(map[string]any)["pnl_usdt"] != nil {
		t.Fatal("missing unpublished day output", rows)
	}
	var count int
	must(t, d.db.QueryRow(`SELECT projection_asset_rows+projection_trade_rows FROM accounts WHERE account_id='demo'`).Scan(&count))
	if count != 23 {
		t.Fatal("sparse rows grew on read", count)
	}
	if path := os.Getenv("PNL_SPARSE_HTTP_REPORT"); path != "" {
		for _, response := range responses {
			v := response.(map[string]any)
			if meta, ok := v["meta"].(map[string]any); ok {
				meta["request_id"] = "<request_id>"
			}
		}
		b, err := json.MarshalIndent(map[string]any{"source": "real CSV + TCP HTTP + MySQL", "csv_import": imported, "opening_request": json.RawMessage(body), "requests": requests, "responses": responses, "stored_rows": 23, "dense_rows": 49, "queries_are_read_only": true, "expected_pnl": "50", "gap_cumulative_rate": nil, "later_origin_rate": "0.04", "all_precise_boundary_states_match_full_reference": true}, "", "  ")
		must(t, err)
		must(t, os.WriteFile(path, b, 0644))
	}
}
