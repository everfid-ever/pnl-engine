//go:build integration

package integration

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/everfid-ever/pnl-engine/biz/adaptor/csvimport"
	"github.com/everfid-ever/pnl-engine/biz/conf"
	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
	mapper "github.com/everfid-ever/pnl-engine/biz/infra/mapper/mysql"
)

type multiHTTPCase struct {
	ID, Method, Path string
	Body             json.RawMessage
	Response         struct {
		Status int
		Body   json.RawMessage
	}
}

func persistenceRules(t *testing.T) pnl.Rules {
	t.Helper()
	b, err := os.ReadFile("../../testdata/rules/v2.json")
	must(t, err)
	r, err := conf.ParseRules(b)
	must(t, err)
	return r
}
func persistenceDomain(t *testing.T, s portfolio.IPortfolioRepository, r pnl.Rules) *portfolio.PortfolioDomain {
	t.Helper()
	d, err := portfolio.New(s, r, portfolio.DefaultLimits(), now)
	must(t, err)
	return d
}

func assertMultiHTTP(t *testing.T, server *httptest.Server, c multiHTTPCase) map[string]any {
	t.Helper()
	var body io.Reader
	if len(c.Body) > 0 && string(c.Body) != "null" {
		body = bytes.NewReader(c.Body)
	}
	request, err := http.NewRequest(c.Method, server.URL+c.Path, body)
	must(t, err)
	request.Header.Set("Authorization", "Bearer "+httpToken)
	if c.Method == "POST" {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := server.Client().Do(request)
	must(t, err)
	defer response.Body.Close()
	raw, err := io.ReadAll(response.Body)
	must(t, err)
	if response.StatusCode != c.Response.Status {
		t.Fatalf("%s %s status=%d want=%d body=%s", c.Method, c.Path, response.StatusCode, c.Response.Status, raw)
	}
	id := response.Header.Get("X-Request-ID")
	if !regexp.MustCompile(`^req-[a-f0-9]{32}$`).MatchString(id) || response.Header.Get("Cache-Control") != "no-store" || !strings.HasPrefix(response.Header.Get("Content-Type"), "application/json") {
		t.Fatal("protocol headers invalid")
	}
	var actual, want map[string]any
	must(t, json.Unmarshal(raw, &actual))
	must(t, json.Unmarshal(c.Response.Body, &want))
	if meta, ok := actual["meta"].(map[string]any); ok {
		if meta["request_id"] != id {
			t.Fatal("response request_id mismatch")
		}
		meta["request_id"] = "<request_id>"
	}
	if value, ok := actual["request_id"]; ok {
		if value != id {
			t.Fatal("error request_id mismatch")
		}
		actual["request_id"] = "<request_id>"
	}
	if !reflect.DeepEqual(actual, want) {
		t.Fatalf("%s complete response differs\nactual: %s\nexpected: %s", c.ID, raw, c.Response.Body)
	}
	return actual
}

func TestMultiQuoteHTTPMySQLContractsAndCSV(t *testing.T) {
	d := newDatabase(t, true)
	rules := persistenceRules(t)
	domain := persistenceDomain(t, d.s, rules)
	handler, err := newHTTPAPI(domain)
	must(t, err)
	server := httptest.NewServer(handler)
	defer server.Close()
	fixture, err := os.ReadFile("../../testdata/contract/multi-quote.json")
	must(t, err)
	var contract struct{ Cases []multiHTTPCase }
	must(t, json.Unmarshal(fixture, &contract))
	results := []map[string]any{}
	byID := map[string]multiHTTPCase{}
	for _, c := range contract.Cases {
		byID[c.ID] = c
		if !t.Run(c.ID, func(t *testing.T) {
			var before portfolio.Snapshot
			if c.Response.Status >= 400 {
				before, err = d.s.Snapshot(ctx, "multi")
				must(t, err)
			}
			actual := assertMultiHTTP(t, server, c)
			if c.Response.Status >= 400 {
				after, err := d.s.Snapshot(ctx, "multi")
				must(t, err)
				if !reflect.DeepEqual(before, after) {
					t.Fatal("failed HTTP operation changed inputs/version/publication")
				}
			}
			got, err := json.Marshal(actual)
			must(t, err)
			var expected map[string]any
			must(t, json.Unmarshal(c.Response.Body, &expected))
			want, err := json.Marshal(expected)
			must(t, err)
			a, b := sha256.Sum256(got), sha256.Sum256(want)
			results = append(results, map[string]any{"case": c.ID, "method": c.Method, "path": c.Path, "status": c.Response.Status, "actual_response_sha256": hex.EncodeToString(a[:]), "expected_response_sha256": hex.EncodeToString(b[:])})
		}) {
			return
		}
	}
	snap, err := d.s.Snapshot(ctx, "multi")
	must(t, err)
	if snap.Account.DataVersion != 9 || snap.Projection.SchemaVersion != 2 || !portfolio.VerifyInputHashes(snap) {
		t.Fatal("HTTP publication/schema/input identity invalid")
	}
	// Read persisted full-precision state rather than reconstructing it from DTOs.
	var stateBytes []byte
	must(t, d.db.QueryRow("SELECT state FROM trade_pnl WHERE account_id='multi' AND symbol='ETH-USDT' AND as_of='2026-12-09 00:00:00'").Scan(&stateBytes))
	var state pnl.TradeState
	must(t, json.Unmarshal(stateBytes, &state))
	if state.RulesDigest != snap.Account.RulesDigest || state.AllocatedFlows.InValue != "487.5" || state.BuyQuoteAmount != "130" || state.BuyQuoteValue != "130" || state.BuyBaseValue != nil {
		t.Fatal("schema2 persisted state lost flows/raw values/diagnostic null", state)
	}
	// New SQL pool and service instance restore the same published identity/results.
	reopened, err := mapper.Open(ctx, d.dsn)
	must(t, err)
	defer reopened.Close()
	next := persistenceDomain(t, reopened, rules)
	must(t, next.Ready(ctx))
	h, err := newHTTPAPI(next)
	must(t, err)
	restarted := httptest.NewServer(h)
	defer restarted.Close()
	assertMultiHTTP(t, restarted, byID["closing_mark_null"])
	rebuilt, err := next.RebuildProjection(ctx, "multi")
	must(t, err)
	if rebuilt.DataVersion != 9 {
		t.Fatal("rebuild changed data version")
	}
	assertMultiHTTP(t, restarted, byID["closing_mark_null"])
	after, err := reopened.Snapshot(ctx, "multi")
	must(t, err)
	if !reflect.DeepEqual(snap, after) {
		t.Fatal("restart/rebuild changed immutable inputs or identity")
	}
	// A second process with reused rules_version cannot read, import, or rebuild.
	changedRules := pnl.CloneRules(rules)
	changedRules.TradeAllocation.WeightsByBase["ETH"]["ETH-USDT"] = 4
	foreign := persistenceDomain(t, reopened, changedRules)
	foreignHandler, err := newHTTPAPI(foreign)
	must(t, err)
	foreignServer := httptest.NewServer(foreignHandler)
	defer foreignServer.Close()
	unready := []byte(`{"error":{"code":"UNAVAILABLE","message":"服务暂不可用","details":{"reason":"RULES_OR_PROJECTION_NOT_READY"}},"request_id":"<request_id>"}`)
	rejected := byID["closing_mark_null"]
	rejected.ID = "same_version_changed_rules_read"
	rejected.Response.Status = 503
	rejected.Response.Body = unready
	assertMultiHTTP(t, foreignServer, rejected)
	rejected = byID["events_retry"]
	rejected.ID = "same_version_changed_rules_duplicate"
	rejected.Response.Status = 503
	rejected.Response.Body = unready
	assertMultiHTTP(t, foreignServer, rejected)
	if _, err := foreign.RebuildProjection(ctx, "multi"); err == nil {
		t.Fatal("same-version changed rules rebuilt through new service instance")
	}
	// CSV is the real client path through REST, not a direct database importer.
	httpCall(t, restarted, "POST", "/account/create", `{"account_id":"csv-multi","name":"CSV multi"}`, 201)
	csvResults := []csvimport.Summary{}
	for _, kind := range []string{"prices", "events", "events"} {
		file, err := os.Open("../../testdata/multi-quote/multi-" + kind + ".csv")
		must(t, err)
		var progress bytes.Buffer
		result, err := csvimport.Import(ctx, file, csvOptions(restarted.URL, "csv-multi", kind), &progress)
		file.Close()
		must(t, err)
		if result.RulesDigest != snap.Account.RulesDigest || result.AllocationPolicy != pnl.FixedWeightV1 || !strings.Contains(progress.String(), `"rules_digest":"`+snap.Account.RulesDigest+`"`) {
			t.Fatal("CSV lost published rule identity", result, progress.String())
		}
		csvResults = append(csvResults, result)
	}
	if csvResults[1].Added != 7 || csvResults[2].Duplicates != 7 || csvResults[2].Version != "2" {
		t.Fatal(csvResults)
	}
	csvExpected := byID["trades_symbol"]
	csvExpected.Path = strings.ReplaceAll(csvExpected.Path, "account_id=multi", "account_id=csv-multi")
	assertMultiHTTP(t, restarted, csvExpected)
	csvSummary := byID["summary"]
	csvSummary.Path = strings.ReplaceAll(csvSummary.Path, "account_id=multi", "account_id=csv-multi")
	assertMultiHTTP(t, restarted, csvSummary)
	before, err := reopened.Snapshot(ctx, "csv-multi")
	must(t, err)
	badCSV := "asset,observed_at,revision,voided,price_usdt\nBTC,2026-12-08T11:00:00Z,2,true,\n"
	_, err = csvimport.Import(ctx, strings.NewReader(badCSV), csvOptions(restarted.URL, "csv-multi", "prices"), nil)
	var failure *csvimport.ImportError
	if !errors.As(err, &failure) || failure.Code != "VALIDATION_FAILED" || failure.Reason != "MISSING_HISTORICAL_PRICE" || failure.Committed != 0 || failure.Unknown {
		t.Fatal("CSV required-price withdrawal misclassified", err)
	}
	unchanged, err := reopened.Snapshot(ctx, "csv-multi")
	must(t, err)
	if !reflect.DeepEqual(before, unchanged) {
		t.Fatal("failed CSV batch published changes")
	}
	if path := os.Getenv("PNL_MULTI_QUOTE_API_REPORT"); path != "" {
		value := map[string]any{"backend": "real MySQL8.4.7 + TCP HTTP + native CSV client", "fixture_clock": now(), "normalization": "Only checked request_id; complete JSON field sets and values compared", "cases": results, "restart_and_explicit_rebuild_preserve_results": true, "csv_summaries": csvResults, "csv_failure_atomic": true}
		b, err := json.MarshalIndent(value, "", "  ")
		must(t, err)
		must(t, os.WriteFile(path, append(b, '\n'), 0600))
	}
}

func TestIncompleteMigrationRejectsBusinessRequests(t *testing.T) {
	d := newDatabase(t, true)
	_, err := d.db.Exec("DELETE FROM schema_migrations WHERE version=2")
	must(t, err)
	domain := persistenceDomain(t, d.s, persistenceRules(t))
	handler, err := newHTTPAPI(domain)
	must(t, err)
	server := httptest.NewServer(handler)
	defer server.Close()
	expected := json.RawMessage(`{"error":{"code":"UNAVAILABLE","message":"服务暂不可用","details":{"reason":"STORAGE"}},"request_id":"<request_id>"}`)
	for _, c := range []multiHTTPCase{{ID: "list_before_migration", Method: "GET", Path: "/account/list"}, {ID: "read_before_migration", Method: "GET", Path: "/analysis/balances?account_id=missing"}, {ID: "create_before_migration", Method: "POST", Path: "/account/create", Body: json.RawMessage(`{"account_id":"new","name":"new"}`)}} {
		c.Response.Status = 503
		c.Response.Body = expected
		assertMultiHTTP(t, server, c)
	}
	c := multiHTTPCase{ID: "ready_before_migration", Method: "GET", Path: "/readyz"}
	c.Response.Status = 503
	c.Response.Body = json.RawMessage(`{"status":"not_ready"}`)
	assertMultiHTTP(t, server, c)
}
