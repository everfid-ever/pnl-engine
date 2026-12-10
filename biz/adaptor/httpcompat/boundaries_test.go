package httpcompat

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
)

func TestExactBodyBatchAndDateLimits(t *testing.T) {
	a, _ := newAPI(t)
	body := `{"account_id":"exact","name":"exact body"}`
	body += strings.Repeat(" ", int(BodyBytes)-len(body))
	expect(t, request(t, a, "POST", "/account/create", body, true), 201, nil)
	expect(t, request(t, a, "POST", "/account/create", body+" ", true), 413, nil)
	rows := []string{}
	for i := range 500 {
		rows = append(rows, fmt.Sprintf(`{"event_id":"flow-%03d","revision":1,"type":"TRANSFER_IN","occurred_at":"2026-12-08T11:00:00Z","sequence":"%d","payload":{"asset":"USDT","quantity":"1","basis_mode":"PROVIDED","total_cost_usdt":"1"}}`, i, i+1))
	}
	expect(t, request(t, a, "POST", "/event/import", accountBody("exact", `{"events":[`+strings.Join(rows, ",")+`]}`), true), 200, map[string]any{"data.added": float64(500), "meta.data_version": "1"})
	expect(t, request(t, a, "POST", "/account/create", `{"account_id":"prices","name":"price limit"}`, true), 201, nil)
	rows = nil
	for i := range 1000 {
		rows = append(rows, fmt.Sprintf(`{"asset":"BTC","observed_at":"2026-12-08T10:00:00.%06dZ","revision":1,"price_usdt":"1"}`, i))
	}
	expect(t, request(t, a, "POST", "/valuation_price/import", accountBody("prices", `{"prices":[`+strings.Join(rows, ",")+`]}`), true), 200, map[string]any{"data.added": float64(1000)})
	expect(t, request(t, a, "POST", "/account/create", `{"account_id":"dates","name":"date limit"}`, true), 201, nil)
	opening := `{"events":[{"event_id":"old","revision":1,"type":"TRANSFER_IN","occurred_at":"2025-12-08T01:00:00Z","sequence":"1","payload":{"asset":"USDT","quantity":"1","basis_mode":"PROVIDED","total_cost_usdt":"1"}}]}`
	expect(t, request(t, a, "POST", "/event/import", accountBody("dates", opening), true), 200, nil)
	expect(t, request(t, a, "GET", "/analysis/asset_summary?account_id=dates&from_date=2025-12-08&to_date=2026-12-09", "", true), 200, map[string]any{"data.pnl_usdt": "0"})
	expect(t, request(t, a, "GET", "/analysis/asset_summary?account_id=dates&from_date=2025-12-07&to_date=2026-12-09", "", true), 422, map[string]any{"error.details.reason": "INVALID_DATE_RANGE"})
}

func TestTradeScopeExcludesUnknownOtherAssetAndBenchmark(t *testing.T) {
	a, _ := newAPI(t)
	expect(t, request(t, a, "POST", "/account/create", `{"account_id":"demo","name":"scope"}`, true), 201, nil)
	prices := `{"prices":[{"asset":"BTC","observed_at":"2026-12-08T23:59:00Z","revision":1,"price_usdt":"110"},{"asset":"ETH","observed_at":"2026-12-08T23:59:00Z","revision":1,"price_usdt":"40"}]}`
	expect(t, request(t, a, "POST", "/valuation_price/import", accountBody("demo", prices), true), 200, nil)
	events := `{"events":[{"event_id":"open","revision":1,"type":"TRANSFER_IN","occurred_at":"2026-12-08T09:00:00Z","sequence":"1","payload":{"asset":"USDT","quantity":"200","basis_mode":"PROVIDED","total_cost_usdt":"200"}},{"event_id":"btc","revision":1,"type":"TRADE","occurred_at":"2026-12-08T10:00:00Z","sequence":"1","payload":{"symbol":"BTC-USDT","side":"BUY","quantity":"1","price":"100","quote_amount":"100","fee_asset":"USDT","fee_amount":"0"}},{"event_id":"eth","revision":1,"type":"TRADE","occurred_at":"2026-12-08T10:00:00Z","sequence":"2","payload":{"symbol":"ETH-USDT","side":"BUY","quantity":"1","price":"50","quote_amount":"50","fee_asset":"USDT","fee_amount":"0"}}]}`
	expect(t, request(t, a, "POST", "/event/import", accountBody("demo", events), true), 200, nil)
	expect(t, request(t, a, "GET", "/analysis/trade_pnl?account_id=demo", "", true), 200, map[string]any{"data.totals.total_pnl_usdt": "0", "data.totals.roi": "0"})
	expect(t, request(t, a, "GET", "/analysis/trade_pnl?account_id=demo&symbol=BTC-USDT", "", true), 200, map[string]any{"data.totals.total_pnl_usdt": "10", "data.totals.roi": "0.1"})
	void := `{"prices":[{"asset":"ETH","observed_at":"2026-12-08T23:59:00Z","revision":2,"voided":true}]}`
	expect(t, request(t, a, "POST", "/valuation_price/import", accountBody("demo", void), true), 200, nil)
	expect(t, request(t, a, "GET", "/analysis/trade_pnl?account_id=demo", "", true), 200, map[string]any{"data.totals.total_pnl_usdt": nil})
	expect(t, request(t, a, "GET", "/analysis/trade_pnl?account_id=demo&asset=BTC", "", true), 200, map[string]any{"data.totals.total_pnl_usdt": "10", "data.totals.roi": "0.1"})
	expect(t, request(t, a, "POST", "/account/create", `{"account_id":"benchmark","name":"no BTC holdings"}`, true), 201, nil)
	prices = `{"prices":[{"asset":"BTC","observed_at":"2026-12-08T00:00:00Z","revision":1,"price_usdt":"100"},{"asset":"BTC","observed_at":"2026-12-08T23:59:00Z","revision":1,"price_usdt":"110"}]}`
	expect(t, request(t, a, "POST", "/valuation_price/import", accountBody("benchmark", prices), true), 200, nil)
	flow := `{"events":[{"event_id":"cash","revision":1,"type":"TRANSFER_IN","occurred_at":"2026-12-08T00:00:00Z","sequence":"1","payload":{"asset":"USDT","quantity":"1","basis_mode":"PROVIDED","total_cost_usdt":"1"}}]}`
	expect(t, request(t, a, "POST", "/event/import", accountBody("benchmark", flow), true), 200, nil)
	expect(t, request(t, a, "GET", "/analysis/btc_benchmark?account_id=benchmark", "", true), 200, map[string]any{"data.btc_return_rate": "0.1", "data.start_price_usdt": "100", "data.end_price_usdt": "110"})
}

func TestCurrentDayOnlyAndNoCompleteDays(t *testing.T) {
	a, _ := newAPI(t)
	expect(t, request(t, a, "POST", "/account/create", `{"account_id":"today","name":"today only"}`, true), 201, nil)
	events := `{"events":[{"event_id":"today","revision":1,"type":"TRANSFER_IN","occurred_at":"2026-12-09T10:00:00Z","sequence":"1","payload":{"asset":"USDT","quantity":"1","basis_mode":"PROVIDED","total_cost_usdt":"1"}}]}`
	expect(t, request(t, a, "POST", "/event/import", accountBody("today", events), true), 200, nil)
	for _, path := range []string{"/analysis/asset_summary?account_id=today", "/analysis/asset_daily?account_id=today", "/analysis/trade_pnl?account_id=today&mode=cumulative"} {
		expect(t, request(t, a, "GET", path, "", true), 422, map[string]any{"error.details.reason": "NO_COMPLETE_DAYS"})
	}
	expect(t, request(t, a, "GET", "/analysis/balances?account_id=today&at=2026-12-09T10:00:00Z", "", true), 200, map[string]any{"data.equity_usdt": "0"})
	expect(t, request(t, a, "GET", "/analysis/asset_allocation?account_id=today&at=2026-12-09T10:00:00.000001Z", "", true), 200, map[string]any{"data.equity_usdt": "1"})
}

type failedStorage struct {
	portfolio.IPortfolioRepository
	err        error
	panicValue any
}

func (s failedStorage) Snapshot(context.Context, string) (portfolio.Snapshot, error) {
	if s.panicValue != nil {
		panic(s.panicValue)
	}
	return portfolio.Snapshot{}, s.err
}
func TestCancellationPanicAndInternalErrorDoNotLeak(t *testing.T) {
	_, m := newAPI(t)
	for _, store := range []failedStorage{{IPortfolioRepository: m, err: portfolio.ErrUnavailable}, {IPortfolioRepository: m, err: context.DeadlineExceeded}, {IPortfolioRepository: m, err: errors.New("secret database cause " + testToken)}, {IPortfolioRepository: m, panicValue: "panic with " + testToken}} {
		svc, err := portfolio.New(store, pnl.DefaultRules(), portfolio.DefaultLimits(), fixedNow)
		if err != nil {
			t.Fatal(err)
		}
		var logs bytes.Buffer
		a, err := newTestAPI(svc, slog.New(slog.NewJSONHandler(&logs, nil)))
		if err != nil {
			t.Fatal(err)
		}
		r := request(t, a, "GET", "/analysis/asset_summary?account_id=demo", "", true)
		want := 500
		if errors.Is(store.err, portfolio.ErrUnavailable) || errors.Is(store.err, context.DeadlineExceeded) {
			want = 503
		}
		expect(t, r, want, nil)
		if strings.Contains(r.raw+logs.String(), testToken) || strings.Contains(r.raw+logs.String(), "secret database") {
			t.Fatal("internal error or panic escaped")
		}
	}
}
