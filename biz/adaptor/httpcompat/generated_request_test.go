package httpcompat

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/everfid-ever/pnl-engine/biz/application/dto/account"
	"github.com/everfid-ever/pnl-engine/biz/application/dto/analysis"
	"github.com/everfid-ever/pnl-engine/biz/application/dto/ingest"
	"github.com/everfid-ever/pnl-engine/pkg/httpx"
	"github.com/everfid-ever/pnl-engine/provider"
)

// Generated Req objects are also usable as the real Service contract, without HTTP metadata.
func TestGeneratedRequestsWithoutHTTPMetadata(t *testing.T) {
	a, _ := newAPI(t)
	p := a.provider
	ctx := context.Background()
	created, err := p.AccountService.CreateAccount(ctx, &account.CreateAccountReq{AccountID: "typed", Name: "Typed request"})
	if err != nil || created.GetHTTPStatus() != 201 {
		t.Fatalf("create: %v %v", created, err)
	}
	fixture := fixture(t, "input.json")
	prices := new(ingest.ImportPricesReq)
	if err := json.Unmarshal([]byte(batchBody(fixture, "prices")), prices); err != nil {
		t.Fatal(err)
	}
	prices.AccountID = "typed"
	if _, err := p.IngestService.ImportPrices(ctx, prices); err != nil {
		t.Fatal(err)
	}
	events := new(ingest.ImportEventsReq)
	if err := json.Unmarshal([]byte(batchBody(fixture, "events")), events); err != nil {
		t.Fatal(err)
	}
	events.AccountID = "typed"
	if _, err := p.IngestService.ImportEvents(ctx, events); err != nil {
		t.Fatal(err)
	}
	from, to := "2026-12-08", "2026-12-09"
	result, err := p.AnalysisService.GetSummary(ctx, &analysis.GetSummaryReq{AccountID: "typed", FromDate: &from, ToDate: &to})
	if err != nil || result.GetData().GetPnlUsdt() != "9" {
		t.Fatalf("summary: %v %v", result, err)
	}
}

// Compare whole responses with the existing HTTP path, including explicit empty,
// false and zero values. These requests also run against the pre-refactor code.
func TestGeneratedRequestsMatchHTTPContracts(t *testing.T) {
	ctx := context.Background()
	from, to, at := "2026-12-08", "2026-12-09", "2026-12-08T23:59:01Z"
	empty, btc, symbol, cumulative := "", "BTC", "BTC-USDT", "cumulative"
	no, zero, one, maxPage := false, int64(0), int64(1), int64(9223372036854775807)
	maxVersion := "18446744073709551615"
	cases := []struct {
		name, method, path, body string
		status                   int
		call                     func(*provider.Provider) (any, error)
	}{
		{"summary", "GET", "/analysis/asset_summary?account_id=demo&from_date=2026-12-08&to_date=2026-12-09", "", 200,
			func(p *provider.Provider) (any, error) {
				return p.AnalysisService.GetSummary(ctx, &analysis.GetSummaryReq{AccountID: "demo", FromDate: &from, ToDate: &to})
			}},
		{"positions", "GET", "/analysis/balances?account_id=demo&at=2026-12-08T23:59:01Z", "", 200,
			func(p *provider.Provider) (any, error) {
				return p.AnalysisService.GetPositions(ctx, &analysis.GetPositionsReq{AccountID: "demo", At: &at})
			}},
		{"daily_asset", "GET", "/analysis/asset_daily?account_id=demo&from_date=2026-12-08&to_date=2026-12-09&asset=BTC", "", 200,
			func(p *provider.Provider) (any, error) {
				return p.AnalysisService.GetDaily(ctx, &analysis.GetDailyReq{AccountID: "demo", FromDate: &from, ToDate: &to, Asset: &btc})
			}},
		{"trade_symbol_mode", "GET", "/analysis/trade_pnl?account_id=demo&from_date=2026-12-08&to_date=2026-12-09&symbol=BTC-USDT&mode=cumulative", "", 422,
			func(p *provider.Provider) (any, error) {
				return p.AnalysisService.GetTradePNL(ctx, &analysis.GetTradePNLReq{AccountID: "demo", FromDate: &from, ToDate: &to, Symbol: &symbol, Mode: &cumulative})
			}},
		{"trade_asset", "GET", "/analysis/trade_pnl?account_id=demo&asset=BTC", "", 200,
			func(p *provider.Provider) (any, error) {
				return p.AnalysisService.GetTradePNL(ctx, &analysis.GetTradePNLReq{AccountID: "demo", Asset: &btc})
			}},
		{"allocation", "GET", "/analysis/asset_allocation?account_id=demo&at=2026-12-08T23:59:01Z", "", 200,
			func(p *provider.Provider) (any, error) {
				return p.AnalysisService.GetAllocation(ctx, &analysis.GetAllocationReq{AccountID: "demo", At: &at})
			}},
		{"benchmark", "GET", "/analysis/btc_benchmark?account_id=demo&from_date=2026-12-08&to_date=2026-12-09", "", 200,
			func(p *provider.Provider) (any, error) {
				return p.AnalysisService.GetBTCBenchmark(ctx, &analysis.GetBTCBenchmarkReq{AccountID: "demo", FromDate: &from, ToDate: &to})
			}},
		{"events_false", "GET", "/event/list?account_id=demo&history=false&page=1&page_size=1", "", 200,
			func(p *provider.Provider) (any, error) {
				return p.IngestService.GetEvents(ctx, &ingest.GetEventsReq{AccountID: "demo", History: &no, Page: &one, PageSize: &one})
			}},
		{"empty_date", "GET", "/analysis/asset_summary?account_id=demo&from_date=", "", 400,
			func(p *provider.Provider) (any, error) {
				return p.AnalysisService.GetSummary(ctx, &analysis.GetSummaryReq{AccountID: "demo", FromDate: &empty})
			}},
		{"empty_asset", "GET", "/analysis/asset_daily?account_id=demo&asset=", "", 400,
			func(p *provider.Provider) (any, error) {
				return p.AnalysisService.GetDaily(ctx, &analysis.GetDailyReq{AccountID: "demo", Asset: &empty})
			}},
		{"empty_mode", "GET", "/analysis/trade_pnl?account_id=demo&mode=", "", 400,
			func(p *provider.Provider) (any, error) {
				return p.AnalysisService.GetTradePNL(ctx, &analysis.GetTradePNLReq{AccountID: "demo", Mode: &empty})
			}},
		{"zero_page", "GET", "/event/list?account_id=demo&page=0", "", 400,
			func(p *provider.Provider) (any, error) {
				return p.IngestService.GetEvents(ctx, &ingest.GetEventsReq{AccountID: "demo", Page: &zero})
			}},
		{"signed_page_boundary", "GET", "/event/list?account_id=demo&page=9223372036854775807", "", 400,
			func(p *provider.Provider) (any, error) {
				return p.IngestService.GetEvents(ctx, &ingest.GetEventsReq{AccountID: "demo", Page: &maxPage})
			}},
		{"unsigned_version_boundary", "GET", "/event/list?account_id=demo&data_version=18446744073709551615", "", 409,
			func(p *provider.Provider) (any, error) {
				return p.IngestService.GetEvents(ctx, &ingest.GetEventsReq{AccountID: "demo", DataVersion: &maxVersion})
			}},
		{"raw_query_precedence", "GET", "/analysis/asset_summary?account_id=demo", "", 200,
			func(p *provider.Provider) (any, error) {
				return p.AnalysisService.GetSummary(ctx, &analysis.GetSummaryReq{AccountID: "ignored", FromDate: &empty, RawQuery: "account_id=demo"})
			}},
		{"duplicate_query", "GET", "/analysis/asset_summary?account_id=demo&account_id=other", "", 400,
			func(p *provider.Provider) (any, error) {
				return p.AnalysisService.GetSummary(ctx, &analysis.GetSummaryReq{AccountID: "demo", RawQuery: "account_id=demo&account_id=other"})
			}},
		{"unknown_query", "GET", "/analysis/asset_summary?account_id=demo&extra=1", "", 400,
			func(p *provider.Provider) (any, error) {
				return p.AnalysisService.GetSummary(ctx, &analysis.GetSummaryReq{AccountID: "demo", RawQuery: "account_id=demo&extra=1"})
			}},
		{"create", "POST", "/account/create", `{"account_id":"typed-new","name":"new"}`, 201,
			func(p *provider.Provider) (any, error) {
				return p.AccountService.CreateAccount(ctx, &account.CreateAccountReq{AccountID: "typed-new", Name: "new"})
			}},
		{"raw_body_precedence", "POST", "/account/create", `{"account_id":"raw-new","name":"raw"}`, 201,
			func(p *provider.Provider) (any, error) {
				return p.AccountService.CreateAccount(ctx, &account.CreateAccountReq{AccountID: "ignored", Name: "ignored", RawBody: []byte(`{"account_id":"raw-new","name":"raw"}`)})
			}},
		{"duplicate_body", "POST", "/account/create", `{"account_id":"raw-new","name":"raw","name":"other"}`, 400,
			func(p *provider.Provider) (any, error) {
				return p.AccountService.CreateAccount(ctx, &account.CreateAccountReq{AccountID: "ignored", RawBody: []byte(`{"account_id":"raw-new","name":"raw","name":"other"}`)})
			}},
		{"empty_events", "POST", "/event/import", `{"account_id":"demo","events":[]}`, 400,
			func(p *provider.Provider) (any, error) {
				return p.IngestService.ImportEvents(ctx, &ingest.ImportEventsReq{AccountID: "demo", Events: []*ingest.InputEvent{}})
			}},
		{"empty_prices", "POST", "/valuation_price/import", `{"account_id":"demo","prices":[]}`, 400,
			func(p *provider.Provider) (any, error) {
				return p.IngestService.ImportPrices(ctx, &ingest.ImportPricesReq{AccountID: "demo", Prices: []*ingest.InputPrice{}})
			}},
		{"null_events", "POST", "/event/import", `{"account_id":"demo","events":null}`, 400,
			func(p *provider.Provider) (any, error) {
				return p.IngestService.ImportEvents(ctx, &ingest.ImportEventsReq{AccountID: "demo"})
			}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			api, _ := newAPI(t)
			seed(t, api)
			direct, _ := newAPI(t)
			seed(t, direct)
			want := request(t, api, tc.method, tc.path, tc.body, true)
			value, err := tc.call(direct.provider)
			status := 200
			if err != nil {
				status, value, _, _ = httpx.ErrorResponse(err, "<request_id>")
			} else if resp, ok := value.(httpx.Response); ok && resp.GetHTTPStatus() != 0 {
				status = int(resp.GetHTTPStatus())
			}
			b, marshalErr := json.Marshal(value)
			if marshalErr != nil {
				t.Fatal(marshalErr)
			}
			var got map[string]any
			if json.Unmarshal(b, &got) != nil {
				t.Fatalf("invalid DTO JSON: %s", b)
			}
			for _, body := range []map[string]any{want.body, got} {
				delete(body, "request_id")
				if meta, ok := body["meta"].(map[string]any); ok {
					delete(meta, "request_id")
				}
			}
			if status != tc.status || want.status != tc.status || !reflect.DeepEqual(want.body, got) {
				t.Fatalf("HTTP=%d %+v; direct=%d %+v; expected status=%d", want.status, want.body, status, got, tc.status)
			}
		})
	}
}
