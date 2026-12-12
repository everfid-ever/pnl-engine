//go:build integration

package integration

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"net/http/httptest"
	"os"
	"reflect"
	"testing"

	"github.com/everfid-ever/pnl-engine/biz/adaptor/csvimport"
	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
)

func TestHistoricalTailCSVHTTPFinancialContract(t *testing.T) {
	d := newDatabase(t, true)
	repo := &observedAppendRepository{Store: d.s}
	rules := persistenceRules(t)
	domain, err := portfolio.New(repo, rules, portfolio.DefaultLimits(), now)
	must(t, err)
	handler, err := newHTTPAPI(domain)
	must(t, err)
	server := httptest.NewServer(handler)
	defer server.Close()
	httpCall(t, server, "POST", "/account/create", `{"account_id":"demo","name":"historical correction"}`, 201)
	for _, kind := range []string{"prices", "events"} {
		f, err := os.Open("../../testdata/multi-quote/multi-" + kind + ".csv")
		must(t, err)
		_, err = csvimport.Import(ctx, f, csvOptions(server.URL, "demo", kind), nil)
		must(t, f.Close())
		must(t, err)
	}
	snapshot, err := d.s.RecoverySnapshot(ctx, "demo")
	must(t, err)
	repo.reset()
	// CSV uses the existing payload and real REST contract; no new endpoint.
	payload := `{"symbol":"ETH-USDT","side":"BUY","quantity":"1","price":"129","quote_amount":"129","fee_asset":"USDT","fee_amount":"1","fee_category":"STANDARD"}`
	var data bytes.Buffer
	w := csv.NewWriter(&data)
	must(t, w.Write([]string{"event_id", "revision", "type", "occurred_at", "sequence", "payload"}))
	must(t, w.Write([]string{"usdt-buy", "2", "TRADE", "2026-12-08T11:00:00Z", "1", payload}))
	w.Flush()
	must(t, w.Error())
	csvResult, err := csvimport.Import(ctx, bytes.NewReader(data.Bytes()), csvOptions(server.URL, "demo", "events"), nil)
	must(t, err)
	runs := repo.stats()
	if len(runs) != 1 || runs[0].Mode != "tail_replay" || runs[0].ReplayFrom == nil || !runs[0].ReplayFrom.Equal(at("2026-12-08T00:00:00Z")) {
		t.Fatal(runs)
	}
	after, err := d.s.RecoverySnapshot(ctx, "demo")
	must(t, err)
	if !reflect.DeepEqual(snapshot.Checkpoints[0], after.Checkpoints[0]) {
		t.Fatal("CSV rewrote safe prefix")
	}
	assertAppendRows(t, d, "demo", now(), rules)
	summaryPath := "/analysis/asset_summary?account_id=demo&from_date=2026-12-08&to_date=2026-12-09"
	summary := httpCall(t, server, "GET", summaryPath, "", 200)
	if httpField(summary, "data.pnl_usdt") != "324" || httpField(summary, "meta.data_version") != "3" {
		t.Fatal(summary)
	}
	responses := map[string]any{"after_csv_price_revision": summary}
	for name, path := range map[string]string{"daily": "/analysis/asset_daily?account_id=demo&from_date=2026-12-08&to_date=2026-12-09", "trades": "/analysis/trade_pnl?account_id=demo&from_date=2026-12-08&to_date=2026-12-09", "balances": "/analysis/balances?account_id=demo&at=2026-12-09T00:00:00Z"} {
		responses[name] = httpCall(t, server, "GET", path, "", 200)
	}
	retry, err := csvimport.Import(ctx, bytes.NewReader(data.Bytes()), csvOptions(server.URL, "demo", "events"), nil)
	must(t, err)
	duplicate, err := d.s.RecoverySnapshot(ctx, "demo")
	must(t, err)
	if !reflect.DeepEqual(after, duplicate) {
		t.Fatal("CSV retry changed publication")
	}
	responses["void_buy"] = httpCall(t, server, "POST", "/event/import", `{"account_id":"demo","events":[{"event_id":"btc-buy","revision":2,"type":"VOID"}]}`, 200)
	voidSummary := httpCall(t, server, "GET", summaryPath, "", 200)
	if httpField(voidSummary, "data.pnl_usdt") != "295" || httpField(voidSummary, "meta.data_version") != "4" {
		t.Fatal(voidSummary)
	}
	responses["after_void"] = voidSummary
	assertAppendRows(t, d, "demo", now(), rules)
	// Withdraw a required quote observation used by the remaining BTC sell.
	beforeReject, err := d.s.RecoverySnapshot(ctx, "demo")
	must(t, err)
	responses["required_quote_withdrawal"] = httpCall(t, server, "POST", "/valuation_price/import", `{"account_id":"demo","prices":[{"asset":"BTC","observed_at":"2026-12-08T12:00:00Z","revision":2,"voided":true}]}`, 422)
	rejected, err := d.s.RecoverySnapshot(ctx, "demo")
	must(t, err)
	if !reflect.DeepEqual(beforeReject, rejected) {
		t.Fatal("HTTP rejection partially published")
	}
	recovery, err := domain.VerifyRecovery(ctx, "demo")
	must(t, err)
	if !recovery.Verified || recovery.FullReplay {
		t.Fatal(recovery)
	}
	if path := os.Getenv("PNL_TAIL_HTTP_REPORT"); path != "" {
		for _, response := range responses {
			if v, ok := response.(map[string]any); ok {
				if meta, ok := v["meta"].(map[string]any); ok {
					meta["request_id"] = "<request_id>"
				}
			}
		}
		b, err := json.MarshalIndent(map[string]any{"source": "real CSV + TCP HTTP + MySQL", "csv_revision": csvResult, "csv_duplicate_retry": retry, "execution": repo.stats(), "responses": responses, "safe_prefix_unchanged": true, "required_quote_withdrawal_atomic_rejection": true, "exact_full_reference_match": true, "recovery": recovery}, "", "  ")
		must(t, err)
		must(t, os.WriteFile(path, b, 0644))
	}
}
