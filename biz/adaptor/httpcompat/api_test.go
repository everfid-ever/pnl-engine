package httpcompat

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
	"github.com/everfid-ever/pnl-engine/provider"
	"github.com/everfid-ever/pnl-engine/tests/testutil"
)

const testToken = "test-operator-token-0123456789-abcdef"

// A storage double only; SQL/isolation evidence is in store's integration tests.
type memory struct {
	mu        sync.Mutex
	states    map[string]portfolio.Snapshot
	checkErr  error
	reads     int
	afterRead func()
}

func newMemory() *memory { return &memory{states: map[string]portfolio.Snapshot{}} }
func (m *memory) CreateAccount(ctx context.Context, a portfolio.Account, limit int) (portfolio.Account, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return a, false, err
	}
	if existing, ok := m.states[a.ID]; ok {
		if existing.Account.Name != a.Name {
			return a, false, portfolio.ErrAccountExists
		}
		return existing.Account, false, nil
	}
	if len(m.states) >= limit {
		return a, false, portfolio.ErrAccountLimit
	}
	m.states[a.ID] = portfolio.Snapshot{Account: a}
	return a, true, nil
}
func (m *memory) ListAccounts(ctx context.Context) ([]portfolio.Account, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	a := []portfolio.Account{}
	for _, s := range m.states {
		a = append(a, s.Account)
	}
	return a, nil
}
func (m *memory) Snapshot(ctx context.Context, id string) (portfolio.Snapshot, error) {
	m.mu.Lock()
	if err := ctx.Err(); err != nil {
		m.mu.Unlock()
		return portfolio.Snapshot{}, err
	}
	s, ok := m.states[id]
	m.reads++
	hook := m.afterRead
	m.afterRead = nil
	m.mu.Unlock()
	if !ok {
		return s, portfolio.ErrNotFound
	}
	if hook != nil {
		hook()
	}
	return s, nil
}
func (m *memory) Update(ctx context.Context, id string, fn func(portfolio.Snapshot) (portfolio.Change, error)) (portfolio.WriteResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.states[id]
	if !ok {
		return portfolio.WriteResult{}, portfolio.ErrNotFound
	}
	c, err := fn(s)
	if err != nil {
		return portfolio.WriteResult{}, err
	}
	if err := ctx.Err(); err != nil {
		return portfolio.WriteResult{}, err
	}
	added := len(c.Events) + len(c.Prices)
	if added > 0 {
		s.Events = append(append([]portfolio.EventRecord{}, s.Events...), c.Events...)
		s.Prices = append(append([]portfolio.PriceRecord{}, s.Prices...), c.Prices...)
		s.Account.DataVersion = c.TargetVersion
		s.Account.ProjectedVersion = c.TargetVersion
		s.Account.RulesVersion = c.RulesVersion
		s.Account.RulesDigest = c.Projection.RulesDigest
		s.Projection = portfolio.ProjectionHeader{From: c.Projection.From, Through: c.Projection.Through, SchemaVersion: c.Projection.SchemaVersion}
		m.states[id] = s
	}
	return portfolio.WriteResult{Added: added, Duplicates: c.Duplicates, DataVersion: s.Account.DataVersion, RulesVersion: s.Account.RulesVersion}, nil
}
func (m *memory) Check(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	return m.checkErr
}

type testAPI struct {
	*API
	provider *provider.Provider
}

func (a *testAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	testutil.Handler(a.provider, a.API).ServeHTTP(w, r)
}
func newTestAPI(d portfolio.IPortfolioDomain, logger *slog.Logger) (*testAPI, error) {
	a, err := New(testToken, logger)
	if err != nil {
		return nil, err
	}
	return &testAPI{a, testutil.Provider(d)}, nil
}

func fixedNow() time.Time { return time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC) }
func newAPI(t *testing.T) (*testAPI, *memory) {
	t.Helper()
	m := newMemory()
	s, err := portfolio.New(m, pnl.DefaultRules(), portfolio.DefaultLimits(), fixedNow)
	if err != nil {
		t.Fatal(err)
	}
	a, err := newTestAPI(s, nil)
	if err != nil {
		t.Fatal(err)
	}
	return a, m
}

type response struct {
	status  int
	body    map[string]any
	raw     string
	headers http.Header
}

func request(t *testing.T, a http.Handler, method, path, body string, auth bool) response {
	t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if auth {
		r.Header.Set("Authorization", "Bearer "+testToken)
	}
	if method == "POST" {
		r.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	a.ServeHTTP(w, r)
	var value map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &value); err != nil {
		t.Fatal(w.Code, w.Body.String(), err)
	}
	if w.Header().Get("X-Request-ID") == "" || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("missing response headers")
	}
	if id := field(value, "meta.request_id"); id != nil && id != w.Header().Get("X-Request-ID") {
		t.Fatal("request IDs disagree")
	}
	if id := value["request_id"]; id != nil && id != w.Header().Get("X-Request-ID") {
		t.Fatal("error request IDs disagree")
	}
	return response{w.Code, value, w.Body.String(), w.Header()}
}
func field(v map[string]any, path string) any {
	var value any = v
	for _, key := range strings.Split(path, ".") {
		m, ok := value.(map[string]any)
		if !ok {
			return nil
		}
		value = m[key]
	}
	return value
}
func expect(t *testing.T, r response, status int, fields map[string]any) {
	t.Helper()
	if r.status != status {
		t.Fatalf("status %d want %d: %s", r.status, status, r.raw)
	}
	for key, want := range fields {
		if got := field(r.body, key); got != want {
			t.Fatalf("%s got %#v want %#v: %s", key, got, want, r.raw)
		}
	}
}
func fixture(t *testing.T, name string) map[string]json.RawMessage {
	t.Helper()
	b, err := os.ReadFile("../../../testdata/g/" + name)
	if err != nil {
		t.Fatal(err)
	}
	var v map[string]json.RawMessage
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	return v
}
func batchBody(v map[string]json.RawMessage, name string) string {
	return `{"` + name + `":` + string(v[name]) + `}`
}
func seed(t *testing.T, a http.Handler) {
	t.Helper()
	expect(t, request(t, a, "POST", "/account/create", `{"account_id":"demo","name":" 演示账户 "}`, true), 201, map[string]any{"data.name": "演示账户", "meta.data_version": "0"})
	v := fixture(t, "input.json")
	expect(t, request(t, a, "POST", "/valuation_price/import", accountBody("demo", batchBody(v, "prices")), true), 200, map[string]any{"meta.data_version": "1"})
	expect(t, request(t, a, "POST", "/event/import", accountBody("demo", batchBody(v, "events")), true), 200, map[string]any{"meta.data_version": "2"})
}

func TestAllOperationsGCorrectionsAndVersions(t *testing.T) {
	a, _ := newAPI(t)
	seed(t, a)
	expect(t, request(t, a, "POST", "/account/create", `{"account_id":"demo","name":"演示账户"}`, true), 200, map[string]any{"meta.data_version": "2"})
	expect(t, request(t, a, "POST", "/account/create", `{"account_id":"demo","name":"different"}`, true), 409, map[string]any{"error.code": "ACCOUNT_EXISTS"})
	for _, query := range []struct {
		path   string
		fields map[string]any
	}{
		{"/analysis/asset_summary?account_id=demo&from_date=2026-12-08&to_date=2026-12-09", map[string]any{"data.pnl_usdt": "9", "data.cumulative_pnl_rate": "0.089108910891089109", "meta.metric_basis": "ZENG_ASSET_CHANGE"}},
		{"/analysis/balances?account_id=demo&at=2026-12-08T23:59:01Z", map[string]any{"data.equity_usdt": "110"}},
		{"/analysis/asset_daily?account_id=demo&asset=BTC", map[string]any{"data.asset": "BTC", "data.rate_method": "ZENG_DAILY_LINKED"}},
		{"/analysis/trade_pnl?account_id=demo", map[string]any{"data.totals.total_pnl_usdt": "9", "data.totals.roi": "0.09", "meta.value_basis": "QUOTE_CONVERTED", "meta.metric_basis": "ZENG_PERIOD_AGGREGATE"}},
		{"/analysis/trade_pnl?account_id=demo&mode=cumulative&to_date=2026-12-09&symbol=BTC-USDT", map[string]any{"data.from_date": "2026-12-08", "data.scope": "symbol", "data.totals.total_pnl_usdt": "9"}},
		{"/analysis/trade_pnl?account_id=demo&asset=ETH", map[string]any{"data.scope": "asset", "data.totals.total_pnl_usdt": "0", "data.totals.roi": nil}},
		{"/analysis/asset_allocation?account_id=demo&at=2026-12-08T23:59:01Z", map[string]any{"data.equity_usdt": "110"}},
		{"/analysis/btc_benchmark?account_id=demo", map[string]any{"data.start_price_usdt": nil, "data.end_price_usdt": "110", "data.btc_return_rate": nil}},
	} {
		r := request(t, a, "GET", query.path, "", true)
		query.fields["meta.data_version"] = "2"
		query.fields["meta.rules_version"] = "zeng-pnl-v1"
		expect(t, r, 200, query.fields)
	}
	for _, path := range []string{"/account/list", "/config/get", "/healthz", "/readyz"} {
		expect(t, request(t, a, "GET", path, "", true), 200, nil)
	}
	r := request(t, a, "GET", "/analysis/trade_pnl?account_id=demo&asset=BTC", "", true)
	items := field(r.body, "data.items").([]any)
	row := items[0].(map[string]any)
	if row["asset"] != "BTC" || row["symbol"] != nil || row["closing_pnl_usdt"] != "-1" || row["unrealized_pnl_usdt"] != "10" || row["diluted_cost_usdt"] != "100" {
		t.Fatal(r.raw)
	}
	r = request(t, a, "GET", "/analysis/asset_allocation?account_id=demo&at=2026-12-08T23:59:01Z", "", true)
	for _, item := range field(r.body, "data.items").([]any) {
		v := item.(map[string]any)
		if v["asset"] == "BTC" && v["ratio"] != "1" {
			t.Fatal(r.raw)
		}
	}
	v := fixture(t, "input.json")
	expect(t, request(t, a, "POST", "/event/import", accountBody("demo", batchBody(v, "events")), true), 200, map[string]any{"data.duplicates": float64(2), "meta.data_version": "2"})
	correction := `{"events":[{"event_id":"trade-2","revision":2,"type":"TRADE","occurred_at":"2026-12-08T10:00:00Z","sequence":"1","payload":{"symbol":"BTC-USDT","side":"BUY","quantity":"1","price":"95","quote_amount":"95","fee_asset":"USDT","fee_amount":"1"}}]}`
	expect(t, request(t, a, "POST", "/event/import", accountBody("demo", correction), true), 200, map[string]any{"meta.data_version": "3"})
	expect(t, request(t, a, "GET", "/analysis/asset_summary?account_id=demo", "", true), 200, map[string]any{"data.pnl_usdt": "14", "meta.data_version": "3"})
	expect(t, request(t, a, "GET", "/analysis/trade_pnl?account_id=demo", "", true), 200, map[string]any{"data.totals.total_pnl_usdt": "14"})
	expect(t, request(t, a, "POST", "/event/import", accountBody("demo", batchBody(v, "events")), true), 200, map[string]any{"meta.data_version": "3", "data.duplicates": float64(2)})
}

func TestAuthenticationHealthSecretsAndStage(t *testing.T) {
	a, m := newAPI(t)
	var logs bytes.Buffer
	a.logger = slog.New(slog.NewJSONHandler(&logs, nil))
	for _, path := range []string{"/account/list", "/config/get", "/missing"} {
		expect(t, request(t, a, "GET", path, "", false), 401, map[string]any{"error.code": "UNAUTHORIZED"})
	}
	for _, path := range []string{"/healthz", "/readyz"} {
		expect(t, request(t, a, "GET", path, "", false), 200, nil)
	}
	m.checkErr = errors.New("driver failed DSN=SECRET_DATABASE_PASSWORD")
	expect(t, request(t, a, "GET", "/readyz", "", false), 503, map[string]any{"status": "not_ready"})
	expect(t, request(t, a, "GET", "/healthz", "", false), 200, map[string]any{"status": "ok"})
	expect(t, request(t, a, "GET", "/notification/stream?account_id=demo", "", true), 503, map[string]any{"error.code": "FEATURE_UNAVAILABLE"})
	expect(t, request(t, a, "GET", "/missing", "", true), 404, map[string]any{"error.code": "NOT_FOUND"})
	expect(t, request(t, a, "DELETE", "/account/list", "", true), 404, map[string]any{"error.code": "NOT_FOUND"})
	r := request(t, a, "GET", "/config/get?token="+testToken, "", true)
	expect(t, r, 400, nil)
	if strings.Contains(logs.String()+r.raw, testToken) || strings.Contains(logs.String()+r.raw, "SECRET_DATABASE_PASSWORD") {
		t.Fatal("credentials entered responses/logs")
	}
	raw := httptest.NewRequest("GET", "/config/get", nil)
	raw.Header["Authorization"] = []string{"Bearer " + testToken, "Bearer " + testToken}
	w := httptest.NewRecorder()
	a.ServeHTTP(w, raw)
	if w.Code != 401 {
		t.Fatal("duplicate authorization accepted")
	}
}

func TestBackendDoesNotServeFrontend(t *testing.T) {
	a, _ := newAPI(t)
	for _, path := range []string{"/", "/index.html", "/styles.css", "/app.mjs", "/model.mjs", "/icon.svg"} {
		for _, method := range []string{"GET", "HEAD"} {
			for _, authenticated := range []bool{false, true} {
				r := httptest.NewRequest(method, path, nil)
				if authenticated {
					r.Header.Set("Authorization", "Bearer "+testToken)
				}
				w := httptest.NewRecorder()
				a.ServeHTTP(w, r)
				status := http.StatusUnauthorized
				if authenticated {
					status = http.StatusNotFound
				}
				if w.Code != status || !strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") || strings.Contains(w.Body.String(), "<html") {
					t.Fatalf("%s %s authenticated=%v: status=%d, body=%s", method, path, authenticated, w.Code, w.Body.String())
				}
			}
		}
	}
	expect(t, request(t, a, "GET", "/config/get", "", true), 200, map[string]any{
		"data.capabilities.rest_operations": float64(14),
		"data.capabilities.csv":             true,
		"data.capabilities.web":             false,
	})
}

func TestStrictInputFormatAndBusinessErrors(t *testing.T) {
	a, _ := newAPI(t)
	seed(t, a)
	cases := []struct {
		body   string
		status int
	}{
		{`{"events":null}`, 400}, {`{"events":[],"events":[]}`, 400}, {`{"EVENTS":[]}`, 400}, {`{"events":[]} {}`, 400}, {`[]`, 400}, {`{"events":[],"extra":1}`, 400},
		{`{"events":[{"event_id":"x","revision":4294967296,"type":"VOID"}]}`, 400},
		{`{"events":[{"event_id":"x","revision":1e0,"type":"VOID"}]}`, 400},
		{`{"events":[{"event_id":"x","revision":1,"type":"VOID","payload":{}}]}`, 400},
		{`{"events":[{"event_id":"x","revision":1,"type":"VOID"}]}`, 409},
	}
	for _, test := range cases {
		expect(t, request(t, a, "POST", "/event/import", accountBody("demo", test.body), true), test.status, nil)
	}
	base := `{"events":[{"event_id":"transfer","revision":1,"type":"TRANSFER_IN","occurred_at":"2026-12-08T11:00:00Z","sequence":"1","payload":{"asset":"USDT","quantity":"1","basis_mode":"PROVIDED","total_cost_usdt":"1"}}]}`
	for _, test := range []struct {
		old, new string
		status   int
	}{
		{`"quantity":"1"`, `"quantity":1`, 400}, {`"quantity":"1"`, `"quantity":"1e0"`, 400}, {`"quantity":"1"`, `"quantity":"0.0000000000000000001"`, 422},
		{`"sequence":"1"`, `"sequence":"18446744073709551616"`, 400}, {`"sequence":"1"`, `"sequence":1`, 400},
		{`T11:00:00Z`, `T11:00:00.0000001Z`, 400}, {`T11:00:00Z`, `T11:00:00+00:00`, 400},
		{`"quantity":"1"`, `"quantity":"0"`, 422}, {`"asset":"USDT"`, `"asset":"usdt"`, 400},
		{`"asset":"USDT"`, `"asset":"DOGE"`, 422}, {`"asset":"USDT"`, `"asset":"USDT","asset":"USDT"`, 400},
		{`2026-12-08T11:00:00Z`, `2026-12-10T11:00:00Z`, 422},
	} {
		expect(t, request(t, a, "POST", "/event/import", accountBody("demo", strings.Replace(base, test.old, test.new, 1)), true), test.status, nil)
	}
	expect(t, request(t, a, "GET", "/analysis/asset_summary?account_id=demo", "", true), 200, map[string]any{"meta.data_version": "2"})
	for _, body := range []string{`{"prices":[{"asset":"BTC","observed_at":"2026-12-08T12:00:00Z","revision":1,"price_usdt":1}]}`, `{"prices":[{"asset":"BTC","observed_at":"2026-12-08T12:00:00Z","revision":1,"price_usdt":"1e2"}]}`, `{"prices":[{"asset":"BTC","observed_at":"2026-12-08T12:00:00Z","revision":1,"voided":"false","price_usdt":"1"}]}`} {
		expect(t, request(t, a, "POST", "/valuation_price/import", accountBody("demo", body), true), 400, nil)
	}
	negative := `{"prices":[{"asset":"BTC","observed_at":"2026-12-08T12:00:00Z","revision":1,"price_usdt":"-1"}]}`
	expect(t, request(t, a, "POST", "/valuation_price/import", accountBody("demo", negative), true), 422, map[string]any{"error.details.reason": "INVALID_PRICE"})
}

func TestPaginationVoidAndOneSnapshot(t *testing.T) {
	a, m := newAPI(t)
	seed(t, a)
	first := request(t, a, "GET", "/event/list?account_id=demo&page_size=1", "", true)
	expect(t, first, 200, map[string]any{"data.total": float64(2), "meta.data_version": "2"})
	expect(t, request(t, a, "GET", "/event/list?account_id=demo&page=2&page_size=1", "", true), 400, nil)
	expect(t, request(t, a, "GET", "/event/list?account_id=demo&page=2&page_size=1&data_version=2", "", true), 200, map[string]any{"data.total": float64(2)})
	void := `{"events":[{"event_id":"trade-2","revision":2,"type":"VOID"}]}`
	expect(t, request(t, a, "POST", "/event/import", accountBody("demo", void), true), 200, nil)
	expect(t, request(t, a, "GET", "/event/list?account_id=demo&page=2&data_version=2", "", true), 409, map[string]any{"error.code": "DATA_CHANGED"})
	r := request(t, a, "GET", "/event/list?account_id=demo&event_id=trade-2", "", true)
	expect(t, r, 200, map[string]any{"data.total": float64(1)})
	row := field(r.body, "data.items").([]any)[0].(map[string]any)
	if row["type"] != "VOID" || row["payload"] != nil || row["occurred_at"] != nil || row["sequence"] != nil || row["is_latest"] != true {
		t.Fatal(r.raw)
	}
	r = request(t, a, "GET", "/event/list?account_id=demo&history=true&event_id=trade-2", "", true)
	expect(t, r, 200, map[string]any{"data.total": float64(2)})
	m.mu.Lock()
	before := m.reads
	m.afterRead = func() {
		m.mu.Lock()
		s := m.states["demo"]
		s.Account.DataVersion = 99
		s.Account.ProjectedVersion = 99
		m.states["demo"] = s
		m.mu.Unlock()
	}
	m.mu.Unlock()
	r = request(t, a, "GET", "/event/list?account_id=demo", "", true)
	expect(t, r, 200, map[string]any{"meta.data_version": "3"})
	m.mu.Lock()
	if m.reads-before != 1 {
		t.Fatal("history reread the store")
	}
	m.mu.Unlock()
}

func TestQueryBoundsEmptyAndBodyLimits(t *testing.T) {
	a, _ := newAPI(t)
	expect(t, request(t, a, "POST", "/account/create", `{"account_id":"empty","name":"空"}`, true), 201, nil)
	expect(t, request(t, a, "GET", "/analysis/balances?account_id=empty", "", true), 200, map[string]any{"data.equity_usdt": "0"})
	expect(t, request(t, a, "GET", "/analysis/asset_allocation?account_id=empty", "", true), 200, map[string]any{"data.equity_usdt": "0"})
	expect(t, request(t, a, "GET", "/analysis/balances?account_id=empty&at=2026-12-08T00:00:00Z", "", true), 422, map[string]any{"error.details.reason": "NO_EVENTS"})
	seed(t, a)
	for _, q := range []string{"/analysis/asset_summary?account_id=demo&extra=1", "/analysis/asset_summary?account_id=demo&from_date=bad&to_date=2026-12-09", "/analysis/asset_summary?account_id=demo&to_date=2026-12-09&to_date=2026-12-09", "/analysis/asset_daily?account_id=demo&asset=btc", "/analysis/trade_pnl?account_id=demo&mode=other", "/analysis/balances?account_id=demo&at=2026-12-08T12:00:00.1234567Z", "/event/list?account_id=demo&data_version=18446744073709551616", "/event/list?account_id=demo&history=0", "/event/list?account_id=demo&page_size=501"} {
		expect(t, request(t, a, "GET", q, "", true), 400, nil)
	}
	for _, q := range []string{"/analysis/asset_summary?account_id=demo&from_date=2026-12-08", "/analysis/asset_summary?account_id=demo&from_date=2026-12-07&to_date=2026-12-09", "/analysis/balances?account_id=demo&at=2026-12-10T00:00:00Z", "/analysis/asset_daily?account_id=demo&asset=DOGE", "/analysis/trade_pnl?account_id=demo&mode=cumulative&from_date=2026-12-08&to_date=2026-12-09"} {
		expect(t, request(t, a, "GET", q, "", true), 422, nil)
	}
	r := httptest.NewRequest("POST", "/account/create", strings.NewReader(`{}`))
	r.Header.Set("Authorization", "Bearer "+testToken)
	r.Header.Set("Content-Type", "text/plain")
	w := httptest.NewRecorder()
	a.ServeHTTP(w, r)
	if w.Code != 400 {
		t.Fatal(w.Code)
	}
	large := `{"account_id":"x","name":"` + strings.Repeat("a", int(BodyBytes)) + `"}`
	expect(t, request(t, a, "POST", "/account/create", large, true), 413, map[string]any{"error.code": "BATCH_TOO_LARGE"})
	r = httptest.NewRequest("POST", "/account/create", io.NopCloser(strings.NewReader(large)))
	r.ContentLength = -1
	r.Header.Set("Authorization", "Bearer "+testToken)
	r.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	a.ServeHTTP(w, r)
	if w.Code != 413 {
		t.Fatal("chunked body bypassed limit", w.Code)
	}
	for _, name := range []string{"events", "prices"} {
		count := 501
		if name == "prices" {
			count = 1001
		}
		body := `{"` + name + `":[` + strings.TrimSuffix(strings.Repeat(`{},`, count), ",") + `]}`
		expect(t, request(t, a, "POST", map[string]string{"events": "/event/import", "prices": "/valuation_price/import"}[name], accountBody("demo", body), true), 413, nil)
	}
}
