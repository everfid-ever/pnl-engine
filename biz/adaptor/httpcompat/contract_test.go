package httpcompat

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

// Golden is captured from the pre-refactor API, never from new DTO converters.
func TestFrozenAPIContract(t *testing.T) {
	a, _ := newAPI(t)
	snapshots := map[string]any{}
	save := func(name, method, path, body string, auth bool) {
		r := request(t, a, method, path, body, auth)
		delete(r.body, "request_id")
		if m, ok := r.body["meta"].(map[string]any); ok {
			delete(m, "request_id")
		}
		snapshots[name] = map[string]any{"status": r.status, "content_type": r.headers.Get("Content-Type"), "cache_control": r.headers.Get("Cache-Control"), "body": r.body}
	}
	save("unauthorized", "GET", "/account/list", "", false)
	save("health", "GET", "/healthz", "", false)
	save("ready", "GET", "/readyz", "", false)
	save("config", "GET", "/config/get", "", true)
	save("root", "GET", "/", "", true)
	save("empty_create", "POST", "/account/create", `{"account_id":"empty","name":"Empty"}`, true)
	save("empty_positions", "GET", "/analysis/balances?account_id=empty", "", true)
	save("empty_summary", "GET", "/analysis/asset_summary?account_id=empty", "", true)
	seed(t, a)
	for _, item := range []struct{ name, path string }{
		{"g/summary", "/analysis/asset_summary?account_id=demo"},
		{"g/daily", "/analysis/asset_daily?account_id=demo"},
		{"g/daily?asset=BTC", "/analysis/asset_daily?account_id=demo&asset=BTC"},
		{"g/positions?at=2026-12-08T23:59:01Z", "/analysis/balances?account_id=demo&at=2026-12-08T23:59:01Z"},
		{"g/trade-pnl", "/analysis/trade_pnl?account_id=demo"},
		{"g/trade-pnl?asset=BTC", "/analysis/trade_pnl?account_id=demo&asset=BTC"},
		{"g/trade-pnl?symbol=BTC-USDT", "/analysis/trade_pnl?account_id=demo&symbol=BTC-USDT"},
		{"g/trade-pnl?mode=cumulative", "/analysis/trade_pnl?account_id=demo&mode=cumulative"},
		{"g/allocation?at=2026-12-08T23:59:01Z", "/analysis/asset_allocation?account_id=demo&at=2026-12-08T23:59:01Z"},
		{"g/benchmark/btc", "/analysis/btc_benchmark?account_id=demo"},
		{"g/events?history=true", "/event/list?account_id=demo&history=true"},
	} {
		save(item.name, "GET", item.path, "", true)
	}
	save("accounts", "GET", "/account/list", "", true)
	save("repeat", "POST", "/event/import", accountBody("demo", batchBody(fixture(t, "input.json"), "events")), true)
	save("invalid_json", "POST", "/event/import", accountBody("demo", `{"events":[],"events":[]}`), true)
	save("invalid_decimal", "POST", "/valuation_price/import", accountBody("demo", `{"prices":[{"asset":"BTC","observed_at":"2026-12-08T12:00:00Z","revision":1,"price_usdt":"1e2"}]}`), true)
	save("correct", "POST", "/event/import", accountBody("demo", `{"events":[{"event_id":"trade-2","revision":2,"type":"TRADE","occurred_at":"2026-12-08T10:00:00Z","sequence":"1","payload":{"symbol":"BTC-USDT","side":"BUY","quantity":"1","price":"95","quote_amount":"95","fee_asset":"USDT","fee_amount":"1"}}]}`), true)
	save("corrected_summary", "GET", "/analysis/asset_summary?account_id=demo", "", true)
	save("corrected_trade", "GET", "/analysis/trade_pnl?account_id=demo", "", true)
	save("stale_page", "GET", "/event/list?account_id=demo&page=2&page_size=1&data_version=2", "", true)
	save("unavailable_stream", "GET", "/notification/stream?account_id=demo", "", true)
	b, err := json.MarshalIndent(snapshots, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if capture := os.Getenv("PNL_CONTRACT_CAPTURE"); capture != "" {
		if err := os.WriteFile(capture, append(b, '\n'), 0600); err != nil {
			t.Fatal(err)
		}
		return
	}
	expected, err := os.ReadFile("../../../testdata/contract/api-v0.3.json")
	if err != nil {
		t.Fatal(err)
	}
	var want, got any
	if json.Unmarshal(expected, &want) != nil || json.Unmarshal(b, &got) != nil || !reflect.DeepEqual(want, got) {
		t.Fatalf("API contract differs from frozen baseline:\n%s", b)
	}
}
