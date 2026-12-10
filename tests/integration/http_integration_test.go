//go:build integration

package integration

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	httpapi "github.com/everfid-ever/pnl-engine/biz/adaptor/httpcompat"
	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
	mapper "github.com/everfid-ever/pnl-engine/biz/infra/mapper/mysql"
	"github.com/everfid-ever/pnl-engine/tests/testutil"
)

const httpToken = "integration-operator-token-0123456789abcdef"

func newHTTPAPI(d portfolio.IPortfolioDomain) (http.Handler, error) {
	a, err := httpapi.New(httpToken, nil)
	if err != nil {
		return nil, err
	}
	return testutil.Handler(testutil.Provider(d), a), nil
}

func httpCall(t *testing.T, server *httptest.Server, method, path, body string, want int) map[string]any {
	t.Helper()
	request, err := http.NewRequest(method, server.URL+path, strings.NewReader(body))
	must(t, err)
	request.Header.Set("Authorization", "Bearer "+httpToken)
	if method == "POST" {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := server.Client().Do(request)
	must(t, err)
	defer response.Body.Close()
	raw, err := io.ReadAll(response.Body)
	must(t, err)
	if response.StatusCode != want {
		t.Fatalf("%s %s: %d want %d: %s", method, path, response.StatusCode, want, raw)
	}
	if response.Header.Get("X-Request-ID") == "" || response.Header.Get("Cache-Control") != "no-store" {
		t.Fatal("missing protocol headers")
	}
	var value map[string]any
	must(t, json.Unmarshal(raw, &value))
	return value
}
func httpField(v map[string]any, path string) any {
	var current any = v
	for _, k := range strings.Split(path, ".") {
		m, ok := current.(map[string]any)
		if !ok {
			return nil
		}
		current = m[k]
	}
	return current
}
func httpFixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("../../testdata/g/input.json")
	must(t, err)
	var v map[string]json.RawMessage
	must(t, json.Unmarshal(b, &v))
	return `{"` + name + `":` + string(v[name]) + `}`
}

func TestHTTPMySQLBusinessAndFailureChain(t *testing.T) {
	d := newDatabase(t, true)
	api, err := newHTTPAPI(app(t, d.s))
	must(t, err)
	server := httptest.NewServer(api)
	defer server.Close()
	httpCall(t, server, "GET", "/healthz", "", 200)
	httpCall(t, server, "GET", "/readyz", "", 200)
	httpCall(t, server, "POST", "/account/create", `{"account_id":"demo","name":"真实 SQL HTTP"}`, 201)
	httpCall(t, server, "POST", "/valuation_price/import", accountBody("demo", httpFixture(t, "prices")), 200)
	result := httpCall(t, server, "POST", "/event/import", accountBody("demo", httpFixture(t, "events")), 200)
	if httpField(result, "meta.data_version") != "2" {
		t.Fatal(result)
	}
	result = httpCall(t, server, "GET", "/analysis/asset_summary?account_id=demo", "", 200)
	if httpField(result, "data.pnl_usdt") != "9" {
		t.Fatal(result)
	}
	result = httpCall(t, server, "GET", "/analysis/trade_pnl?account_id=demo", "", 200)
	if httpField(result, "data.totals.total_pnl_usdt") != "9" || httpField(result, "data.totals.roi") != "0.09" {
		t.Fatal(result)
	}
	for _, path := range []string{"/config/get", "/account/list", "/analysis/asset_daily?account_id=demo&asset=BTC", "/analysis/balances?account_id=demo&at=2026-12-08T23:59:01Z", "/analysis/asset_allocation?account_id=demo&at=2026-12-08T23:59:01Z", "/analysis/btc_benchmark?account_id=demo"} {
		httpCall(t, server, "GET", path, "", 200)
	}
	result = httpCall(t, server, "POST", "/event/import", accountBody("demo", httpFixture(t, "events")), 200)
	if httpField(result, "data.duplicates") != float64(2) || httpField(result, "meta.data_version") != "2" {
		t.Fatal(result)
	}
	httpCall(t, server, "GET", "/event/list?account_id=demo&page_size=1", "", 200)
	_, err = d.db.Exec("CREATE TRIGGER http_fail_version BEFORE UPDATE ON accounts FOR EACH ROW SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT='SECRET_DRIVER_PAYLOAD'")
	must(t, err)
	flow := `{"events":[{"event_id":"new-flow","revision":1,"type":"TRANSFER_IN","occurred_at":"2026-12-08T11:00:00Z","sequence":"1","payload":{"asset":"USDT","quantity":"1","basis_mode":"PROVIDED","total_cost_usdt":"1"}}]}`
	result = httpCall(t, server, "POST", "/event/import", accountBody("demo", flow), 500)
	raw, _ := json.Marshal(result)
	if strings.Contains(string(raw), "SECRET_DRIVER_PAYLOAD") {
		t.Fatal("raw database error escaped")
	}
	snap, err := d.s.Snapshot(ctx, "demo")
	must(t, err)
	if snap.Account.DataVersion != 2 || len(snap.Events) != 2 {
		t.Fatal("HTTP failure left a partial publication")
	}
	_, err = d.db.Exec("DROP TRIGGER http_fail_version")
	must(t, err)
	httpCall(t, server, "POST", "/event/import", accountBody("demo", flow), 200)
	result = httpCall(t, server, "GET", "/event/list?account_id=demo&page=2&page_size=1&data_version=2", "", 409)
	if httpField(result, "error.code") != "DATA_CHANGED" {
		t.Fatal(result)
	}
	result = httpCall(t, server, "GET", "/analysis/asset_summary?account_id=demo", "", 200)
	if httpField(result, "data.pnl_usdt") != "9" || httpField(result, "meta.data_version") != "3" {
		t.Fatal(result)
	}
	must(t, d.s.Close())
	reopened, err := mapper.Open(ctx, d.dsn)
	must(t, err)
	defer reopened.Close()
	api, err = newHTTPAPI(app(t, reopened))
	must(t, err)
	restarted := httptest.NewServer(api)
	defer restarted.Close()
	result = httpCall(t, restarted, "GET", "/analysis/asset_summary?account_id=demo", "", 200)
	if httpField(result, "data.pnl_usdt") != "9" || httpField(result, "meta.data_version") != "3" {
		t.Fatal("restart changed result", result)
	}
}

func TestReadinessMigrationRulesDamageAndMissingPrice(t *testing.T) {
	d := newDatabase(t, false)
	api, err := newHTTPAPI(app(t, d.s))
	must(t, err)
	server := httptest.NewServer(api)
	defer server.Close()
	httpCall(t, server, "GET", "/healthz", "", 200)
	httpCall(t, server, "GET", "/readyz", "", 503)
	must(t, d.s.Migrate(ctx))
	httpCall(t, server, "GET", "/readyz", "", 200)
	seed(t, d.s)
	httpCall(t, server, "GET", "/readyz", "", 200)
	// Fixed now is far beyond the last mark, but account missing/stale price is
	// a financial data condition, not an infrastructure readiness failure.
	result := httpCall(t, server, "GET", "/analysis/balances?account_id=demo", "", 200)
	if httpField(result, "data.equity_usdt") != nil {
		t.Fatal("stale valuation became zero")
	}
	httpCall(t, server, "GET", "/readyz", "", 200)
	rules := pnl.DefaultRules()
	rules.Version = "http-next-rules"
	next, err := portfolio.New(d.s, rules, portfolio.DefaultLimits(), now)
	must(t, err)
	handler, err := newHTTPAPI(next)
	must(t, err)
	other := httptest.NewServer(handler)
	defer other.Close()
	httpCall(t, other, "GET", "/readyz", "", 503)
	httpCall(t, other, "GET", "/analysis/asset_summary?account_id=demo", "", 503)
	_, err = next.RebuildProjection(ctx, "demo")
	must(t, err)
	httpCall(t, other, "GET", "/readyz", "", 200)
	httpCall(t, server, "GET", "/readyz", "", 503)
	_, err = d.db.Exec("DELETE FROM asset_pnl WHERE account_id='demo'")
	must(t, err)
	httpCall(t, other, "GET", "/readyz", "", 503)
	httpCall(t, other, "GET", "/analysis/asset_summary?account_id=demo", "", 503)
	_, err = next.RebuildProjection(ctx, "demo")
	must(t, err)
	httpCall(t, other, "GET", "/readyz", "", 200)
	_, err = d.db.Exec("UPDATE schema_migrations SET dirty=TRUE WHERE version=1")
	must(t, err)
	httpCall(t, other, "GET", "/readyz", "", 503)
}
