package httpcompat

import (
	"testing"
)

func TestAccountParameterLocationAndIsolation(t *testing.T) {
	a, m := newAPI(t)
	seed(t, a)
	expect(t, request(t, a, "POST", "/account/create", `{"account_id":"other","name":"Other"}`, true), 201, nil)
	for _, path := range []string{
		"/analysis/balances", "/analysis/balances?account_id=",
		"/analysis/asset_summary?account_id=demo&account_id=other",
		"/event/list?account_id=demo&account_id=demo",
		"/analysis/asset_daily?account_id=demo&extra=1",
		"/account/list?account_id=demo", "/config/get?account_id=demo",
	} {
		expect(t, request(t, a, "GET", path, "", true), 400, nil)
	}
	for _, path := range []string{"/event/import", "/valuation_price/import"} {
		key := "events"
		if path == "/valuation_price/import" {
			key = "prices"
		}
		for _, body := range []string{
			`{"` + key + `":[]}`, `{"account_id":"","` + key + `":[]}`,
			`{"account_id":1,"` + key + `":[]}`, `{"account_id":null,"` + key + `":[]}`,
			`{"account_id":"demo","account_id":"other","` + key + `":[]}`,
		} {
			expect(t, request(t, a, "POST", path, body, true), 400, nil)
		}
		expect(t, request(t, a, "POST", path+"?account_id=other", accountBody("demo", `{"`+key+`":[]}`), true), 400, nil)
	}
	expect(t, request(t, a, "GET", "/analysis/balances?account_id=demo", `{"account_id":"other"}`, true), 400, nil)
	expect(t, request(t, a, "GET", "/analysis/balances", `{"account_id":"demo"}`, true), 400, nil)
	expect(t, request(t, a, "GET", "/notification/stream?account_id=demo", `{"account_id":"other"}`, true), 400, nil)
	// Rejected carrier/ambiguity cases must never change the imported account's version.
	expect(t, request(t, a, "GET", "/analysis/asset_summary?account_id=demo", "", true), 200, map[string]any{"data.pnl_usdt": "9", "meta.data_version": "2"})
	expect(t, request(t, a, "GET", "/analysis/balances?account_id=other", "", true), 200, map[string]any{"data.equity_usdt": "0", "meta.data_version": "0"})
	m.mu.Lock()
	if len(m.states["demo"].Events) != 2 || len(m.states["other"].Events) != 0 {
		t.Error("invalid carrier request changed stored input")
	}
	m.mu.Unlock()
}

func TestLegacyPathsAreNotRegistered(t *testing.T) {
	a, _ := newAPI(t)
	for _, path := range []string{
		"/api/v1/accounts", "/api/v1/config", "/api/v1/accounts/demo/events",
		"/api/v1/accounts/demo/prices", "/api/v1/accounts/demo/positions",
		"/api/v1/accounts/demo/summary", "/api/v1/accounts/demo/daily",
		"/api/v1/accounts/demo/trade-pnl", "/api/v1/accounts/demo/allocation",
		"/api/v1/accounts/demo/benchmark/btc", "/api/v1/stream",
	} {
		for _, method := range []string{"GET", "POST"} {
			expect(t, request(t, a, method, path, `{}`, true), 404, map[string]any{"error.details.reason": "ROUTE"})
		}
	}
	for _, path := range []string{"/account/list/", "//account/list", "/analysis/asset_summary/"} {
		expect(t, request(t, a, "GET", path, "", true), 404, nil)
	}
}
