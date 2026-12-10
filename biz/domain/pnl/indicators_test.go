package pnl

import "testing"

func TestAllocationUsesAccountEquity(t *testing.T) {
	in := funded(transaction("buy", "2026-12-08T10:00:00Z", "BUY", "1", "30", "30", "0"))
	in.Events[0] = cash("2026-12-08T09:00:00Z", "100")
	in.Prices = []Price{priceAt("2026-12-08T23:59:00Z", "30")}
	r := calculate(t, in)
	assertAmount(t, r.Positions.Equity, "100")
	for _, row := range r.Allocation {
		switch row.Asset {
		case "BTC":
			assertAmount(t, row.Ratio, "0.3")
		case "USDT":
			assertAmount(t, row.Ratio, "0.7")
		case "ETH":
			assertAmount(t, row.Ratio, "0")
		}
	}
}

func TestCashFlowsDoNotCreateProfit(t *testing.T) {
	in := baseInput([]Event{cash("2026-12-08T09:00:00Z", "100"), {ID: "in", Revision: 1, Type: TransferIn, OccurredAt: stamp("2026-12-08T10:00:00Z"), Sequence: 1, Transfer: &Holding{Asset: "USDT", Quantity: number("50"), BasisMode: Provided, TotalCost: amount(number("50"))}}, {ID: "out", Revision: 1, Type: TransferOut, OccurredAt: stamp("2026-12-08T11:00:00Z"), Sequence: 1, Transfer: &Holding{Asset: "USDT", Quantity: number("20"), BasisMode: Provided, TotalCost: amount(number("20"))}}}, nil)
	r := calculate(t, in)
	assertAmount(t, r.Positions.Equity, "130")
	assertAmount(t, r.Summary.PNL, "0")
	assertAmount(t, r.Summary.CumulativeRate, "0")
	assertAmount(t, amount(r.Summary.In), "150")
	assertAmount(t, amount(r.Summary.Out), "20")
	if len(r.Trades) != 0 {
		t.Fatal("cash incorrectly included as a base trade bucket")
	}
	assertAmount(t, r.TradeTotals.ROI, "null")
}

func TestM0RejectsUnresolvedMultiQuoteConfiguration(t *testing.T) {
	rules := DefaultRules()
	rules.Symbols["ETH-BTC"] = SymbolRules{Base: "ETH", Quote: "BTC", PriceScale: 8, SettlementScale: 8}
	if _, err := New(rules); err == nil {
		t.Fatal("M0 silently enabled unresolved D05 allocation")
	}
	rules = DefaultRules()
	delete(rules.Symbols, "ETH-USDT")
	if _, err := New(rules); err == nil {
		t.Fatal("asset would have no defined statistical bucket")
	}
}

func TestQueryDayLimit(t *testing.T) {
	in := baseInput([]Event{cash("2025-12-08T09:00:00Z", "100")}, nil)
	in.From = stamp("2025-12-08T00:00:00Z")
	r := calculate(t, in)
	if len(r.Daily) != 366 {
		t.Fatalf("want 366 days, got %d", len(r.Daily))
	}
	assertAmount(t, r.Summary.PNL, "0")
	in.From = stamp("2025-12-07T00:00:00Z")
	reason(t, in, "INVALID_DATE_RANGE")
}

func TestBTCBenchmarkDoesNotRequireBTCHoldings(t *testing.T) {
	in := baseInput([]Event{cash("2026-12-08T09:00:00Z", "100")}, []Price{priceAt("2026-12-08T00:00:00Z", "100"), priceAt("2026-12-09T00:00:00Z", "120")})
	r := calculate(t, in)
	assertAmount(t, r.BTC.Rate, "0.2")
	assertAmount(t, amount(position(t, r, "BTC").Quantity), "0")
	assertAmount(t, r.Summary.PNL, "0")
}
