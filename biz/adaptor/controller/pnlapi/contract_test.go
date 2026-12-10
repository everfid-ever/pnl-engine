package pnlapi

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
	save("unauthorized", "GET", "/api/v1/accounts", "", false)
	save("health", "GET", "/healthz", "", false)
	save("ready", "GET", "/readyz", "", false)
	save("config", "GET", "/api/v1/config", "", true)
	save("root", "GET", "/", "", true)
	save("empty_create", "POST", "/api/v1/accounts", `{"account_id":"empty","name":"Empty"}`, true)
	save("empty_positions", "GET", "/api/v1/accounts/empty/positions", "", true)
	save("empty_summary", "GET", "/api/v1/accounts/empty/summary", "", true)
	seed(t, a)
	for _, path := range []string{"summary", "daily", "daily?asset=BTC", "positions?at=2026-12-08T23:59:01Z", "trade-pnl", "trade-pnl?asset=BTC", "trade-pnl?symbol=BTC-USDT", "trade-pnl?mode=cumulative", "allocation?at=2026-12-08T23:59:01Z", "benchmark/btc", "events?history=true"} {
		save("g/"+path, "GET", "/api/v1/accounts/demo/"+path, "", true)
	}
	save("accounts", "GET", "/api/v1/accounts", "", true)
	save("repeat", "POST", "/api/v1/accounts/demo/events", batchBody(fixture(t, "input.json"), "events"), true)
	save("invalid_json", "POST", "/api/v1/accounts/demo/events", `{"events":[],"events":[]}`, true)
	save("invalid_decimal", "POST", "/api/v1/accounts/demo/prices", `{"prices":[{"asset":"BTC","observed_at":"2026-12-08T12:00:00Z","revision":1,"price_usdt":"1e2"}]}`, true)
	save("correct", "POST", "/api/v1/accounts/demo/events", `{"events":[{"event_id":"trade-2","revision":2,"type":"TRADE","occurred_at":"2026-12-08T10:00:00Z","sequence":"1","payload":{"symbol":"BTC-USDT","side":"BUY","quantity":"1","price":"95","quote_amount":"95","fee_asset":"USDT","fee_amount":"1"}}]}`, true)
	save("corrected_summary", "GET", "/api/v1/accounts/demo/summary", "", true)
	save("corrected_trade", "GET", "/api/v1/accounts/demo/trade-pnl", "", true)
	save("stale_page", "GET", "/api/v1/accounts/demo/events?page=2&page_size=1&data_version=2", "", true)
	save("unavailable_stream", "GET", "/api/v1/stream?account_id=demo", "", true)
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
	expected, err := os.ReadFile("../../../../testdata/contract/api-v0.3.json")
	if err != nil {
		t.Fatal(err)
	}
	var want, got any
	if json.Unmarshal(expected, &want) != nil || json.Unmarshal(b, &got) != nil || !reflect.DeepEqual(want, got) {
		t.Fatalf("API contract differs from frozen baseline:\n%s", b)
	}
}
