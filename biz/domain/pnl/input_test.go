package pnl

import (
	"testing"
	"time"
)

func testBuy() Event {
	return transaction("buy", "2026-12-08T10:00:00Z", "BUY", "1", "100", "100", "0")
}
func funded(events ...Event) Input {
	return baseInput(append([]Event{cash("2026-12-08T09:00:00Z", "1000")}, events...), []Price{priceAt("2026-12-08T23:59:00Z", "110")})
}

func TestNumericOrderAndCollision(t *testing.T) {
	buy := testBuy()
	buy.ID = "z-buy"
	buy.Sequence = 2
	sell := transaction("a-sell", "2026-12-08T10:00:00Z", "SELL", "1", "120", "120", "0")
	sell.Sequence = 10
	r := calculate(t, funded(sell, buy))
	assertAmount(t, r.Trades[0].ClosingPNL, "20")
	sell.Sequence = 2
	reason(t, funded(buy, sell), "AMBIGUOUS_EVENT_ORDER")
}

func TestEventRevisionsSelectBeforeVoid(t *testing.T) {
	buy := testBuy()
	void := Event{ID: buy.ID, Revision: 2, Type: Void}
	r := calculate(t, funded(buy, void))
	assertAmount(t, amount(position(t, r, "BTC").Quantity), "0")
	assertAmount(t, amount(position(t, r, "USDT").Quantity), "1000")
	restored := buy
	restored.Revision = 3
	r = calculate(t, funded(void, restored, buy, buy))
	assertAmount(t, amount(position(t, r, "BTC").Quantity), "1")
	jump := buy
	jump.Revision = 4294967295
	reason(t, funded(jump), "REVISION_CONFLICT")
	firstVoid := void
	firstVoid.Revision = 1
	reason(t, funded(firstVoid), "REVISION_CONFLICT")
	different := buy
	body := *buy.Trade
	body.Price = number("110")
	body.QuoteAmount = number("110")
	different.Trade = &body
	reason(t, funded(buy, different), "INPUT_CONFLICT")
	sell := transaction("sell", "2026-12-08T11:00:00Z", "SELL", "1", "120", "120", "0")
	reason(t, funded(buy, sell, void), "INSUFFICIENT_BALANCE")
}

func TestPriceRevisionWithdrawalAndNoResurrection(t *testing.T) {
	in := funded(testBuy())
	in.At = stamp("2026-12-08T10:01:00Z")
	p := priceAt("2026-12-08T10:00:00Z", "100")
	p2 := p
	p2.Revision = 2
	p2.Value = amount(number("110"))
	p3 := p
	p3.Revision = 3
	p3.Voided = true
	p3.Value = nil
	in.Prices = []Price{p, p2, p3}
	r := calculate(t, in)
	bp := position(t, r, "BTC")
	if bp.Status != "MISSING_PRICE" || bp.Mark != nil {
		t.Fatal("resurrected withdrawn price")
	}
	assertAmount(t, bp.Value, "null")
	in.Prices = append(in.Prices, priceAt("2026-12-08T09:59:00Z", "90"))
	r = calculate(t, in)
	assertAmount(t, position(t, r, "BTC").Mark, "90")
	p4 := p
	p4.Revision = 4
	p4.Value = amount(number("120"))
	in.Prices = append(in.Prices, p4)
	r = calculate(t, in)
	assertAmount(t, position(t, r, "BTC").Mark, "120")
}

func TestTimeBoundaryPriceAgeAndNoFuture(t *testing.T) {
	in := funded(testBuy())
	tradeTime := stamp("2026-12-08T10:00:00Z")
	in.At = tradeTime
	in.Prices = []Price{priceAt("2026-12-08T10:00:00Z", "100")}
	r := calculate(t, in)
	assertAmount(t, amount(position(t, r, "BTC").Quantity), "0")
	in.At = tradeTime.Add(time.Microsecond)
	r = calculate(t, in)
	assertAmount(t, amount(position(t, r, "BTC").Quantity), "1")
	assertAmount(t, position(t, r, "BTC").Mark, "100")
	in.At = tradeTime.Add(300 * time.Second)
	r = calculate(t, in)
	if position(t, r, "BTC").Status != "COMPLETE" {
		t.Fatal("exact age boundary rejected")
	}
	in.At = in.At.Add(time.Microsecond)
	r = calculate(t, in)
	p := position(t, r, "BTC")
	if p.Status != "STALE_PRICE" || p.Mark == nil || p.MarkAt == nil {
		t.Fatal("stale diagnostics missing")
	}
	assertAmount(t, p.Value, "null")
	assertAmount(t, r.Positions.Equity, "null")
	// A price after the requested cutoff cannot repair the stale valuation.
	in.Prices = append(in.Prices, priceAt("2026-12-08T11:00:00Z", "999"))
	r = calculate(t, in)
	if position(t, r, "BTC").Status != "STALE_PRICE" {
		t.Fatal("used future price")
	}
	in.Prices = []Price{priceAt("2026-12-08T23:45:00Z", "110")}
	r = calculate(t, in)
	assertAmount(t, r.Summary.PNL, "10")
	in.Prices[0].ObservedAt = in.Prices[0].ObservedAt.Add(-time.Microsecond)
	r = calculate(t, in)
	assertAmount(t, r.Summary.PNL, "null")
	future := priceAt("2026-12-09T12:00:00.000001Z", "110")
	in.Prices = []Price{future}
	reason(t, in, "INVALID_PRICE")
}

func TestTransfersRequireEventTimePrice(t *testing.T) {
	deposit := Event{ID: "in", Revision: 1, Type: TransferIn, OccurredAt: stamp("2026-12-08T10:00:00Z"), Sequence: 1, Transfer: &Holding{Asset: "BTC", Quantity: number("1"), BasisMode: RebaseAtMark}}
	in := baseInput([]Event{deposit}, []Price{priceAt("2026-12-08T10:01:00Z", "100")})
	reason(t, in, "MISSING_HISTORICAL_PRICE")
	in.Prices = []Price{priceAt("2026-12-08T10:00:00Z", "100")}
	calculate(t, in)
	in.Prices[0].ObservedAt = stamp("2026-12-08T09:55:00Z")
	calculate(t, in)
	in.Prices[0].ObservedAt = in.Prices[0].ObservedAt.Add(-time.Microsecond)
	reason(t, in, "MISSING_HISTORICAL_PRICE")
	in.Prices = []Price{priceAt("2026-12-08T10:00:00Z", "100")}
	withdraw := deposit
	withdraw.ID = "out"
	withdraw.Type = TransferOut
	withdraw.OccurredAt = stamp("2026-12-08T11:00:00Z")
	in.Events = append(in.Events, withdraw)
	reason(t, in, "MISSING_HISTORICAL_PRICE")
}

func TestClosedBalanceAndUnknownAllocation(t *testing.T) {
	in := funded(testBuy(), transaction("sell", "2026-12-08T11:00:00Z", "SELL", "1", "120", "120", "0"))
	in.Prices = nil
	r := calculate(t, in)
	assertAmount(t, position(t, r, "BTC").Value, "0")
	assertAmount(t, r.Summary.PNL, "20")
	assertAmount(t, r.Trades[0].UnrealizedPNL, "0")
	assertAmount(t, r.Trades[0].DilutedCost, "null")
	in = funded(testBuy())
	in.Prices = nil
	r = calculate(t, in)
	for _, a := range r.Allocation {
		assertAmount(t, a.Ratio, "null")
	}
}

func TestZeroEquityAndMidnightCashFlow(t *testing.T) {
	in := baseInput([]Event{cash("2026-12-07T09:00:00Z", "100"), {ID: "out", Revision: 1, Type: TransferOut, OccurredAt: stamp("2026-12-08T00:00:00Z"), Sequence: 1, Transfer: &Holding{Asset: "USDT", Quantity: number("100"), BasisMode: Provided, TotalCost: amount(number("100"))}}}, nil)
	in.From = stamp("2026-12-07T00:00:00Z")
	r := calculate(t, in)
	assertAmount(t, amount(r.Daily[0].Out), "0")
	assertAmount(t, amount(r.Daily[1].Out), "100")
	assertAmount(t, r.Summary.PNL, "0")
	assertAmount(t, r.Positions.Equity, "0")
	for _, a := range r.Allocation {
		assertAmount(t, a.Ratio, "null")
	}
	in.At = stamp("2026-12-08T00:00:00Z")
	r = calculate(t, in)
	assertAmount(t, r.Positions.Equity, "100")
	in.At = in.At.Add(time.Microsecond)
	r = calculate(t, in)
	assertAmount(t, r.Positions.Equity, "0")
}

func TestInvalidCandidateHistories(t *testing.T) {
	t.Run("negative balance", func(t *testing.T) {
		reason(t, funded(transaction("large", "2026-12-08T10:00:00Z", "BUY", "11", "100", "1100", "0")), "INSUFFICIENT_BALANCE")
	})
	t.Run("quantity precision", func(t *testing.T) {
		b := testBuy()
		b.Trade.Quantity = number("0.000000001")
		reason(t, funded(b), "PRECISION_EXCEEDED")
	})
	t.Run("quote mismatch", func(t *testing.T) {
		b := testBuy()
		b.Trade.QuoteAmount = number("99")
		reason(t, funded(b), "INVALID_QUOTE_AMOUNT")
	})
	t.Run("second opening", func(t *testing.T) {
		v := cash("2026-12-08T10:01:00Z", "10")
		v.ID = "other"
		reason(t, funded(v), "INVALID_OPENING")
	})
	t.Run("unsupported fee", func(t *testing.T) { b := testBuy(); b.Trade.FeeAsset = "DOGE"; reason(t, funded(b), "INVALID_FEE") })
	t.Run("missing declared basis", func(t *testing.T) {
		in := funded()
		in.Events[0].Opening[0].TotalCost = nil
		reason(t, in, "INVALID_BASIS")
	})
	t.Run("future event", func(t *testing.T) {
		b := testBuy()
		b.OccurredAt = stamp("2026-12-09T12:00:00.000001Z")
		reason(t, funded(b), "INVALID_EVENT")
	})
	t.Run("input created by out of range arithmetic", func(t *testing.T) {
		b := testBuy()
		large, err := number("99999999999999999999").Mul(number("99999999999999999999"))
		if err != nil {
			t.Fatal(err)
		}
		b.Trade.Price = large
		reason(t, funded(b), "PRECISION_EXCEEDED")
	})
	t.Run("non UTC cutoff", func(t *testing.T) {
		in := funded(testBuy())
		in.At = in.At.In(time.FixedZone("offset", 3600))
		reason(t, in, "INVALID_AT")
	})
	t.Run("sub microsecond", func(t *testing.T) {
		b := testBuy()
		b.OccurredAt = b.OccurredAt.Add(time.Nanosecond)
		reason(t, funded(b), "INVALID_EVENT")
	})
	t.Run("before start", func(t *testing.T) {
		in := funded(testBuy())
		in.From = in.From.AddDate(0, 0, -1)
		reason(t, in, "BEFORE_ANALYSIS_START")
	})
	t.Run("empty effective history", func(t *testing.T) { in := baseInput(nil, nil); reason(t, in, "NO_EVENTS") })
}

func TestSettlementHalfEven(t *testing.T) {
	b1 := transaction("one", "2026-12-08T10:00:00Z", "BUY", "0.5", "1.00000001", "0.5", "0")
	b2 := transaction("two", "2026-12-08T10:01:00Z", "BUY", "0.5", "1.00000003", "0.50000002", "0")
	r := calculate(t, funded(b1, b2))
	assertAmount(t, r.Trades[0].BuyValue, "1.00000002")
}

func TestAggregateROIUsesTotalBuyValue(t *testing.T) {
	btc := transaction("btc", "2026-12-08T10:00:00Z", "BUY", "1", "100", "100", "0")
	eth := transaction("eth", "2026-12-08T11:00:00Z", "BUY", "1", "200", "200", "0")
	eth.Trade.Symbol = "ETH-USDT"
	in := funded(btc, eth)
	in.Prices = []Price{priceAt("2026-12-08T23:59:00Z", "110"), {Asset: "ETH", ObservedAt: stamp("2026-12-08T23:59:00Z"), Revision: 1, Value: amount(number("240"))}}
	r := calculate(t, in)
	assertAmount(t, r.TradeTotals.TotalPNL, "50")
	assertAmount(t, r.TradeTotals.ROI, "0.166666666666666667")
}
