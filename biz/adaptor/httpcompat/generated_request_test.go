package httpcompat

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/everfid-ever/pnl-engine/biz/application/dto/account"
	"github.com/everfid-ever/pnl-engine/biz/application/dto/analysis"
	"github.com/everfid-ever/pnl-engine/biz/application/dto/ingest"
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
