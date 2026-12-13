package pnl

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"math/rand"
	"os"
	"reflect"
	"sort"
	"strconv"
	"testing"
	"time"
)

func multiInput(t *testing.T) Input {
	t.Helper()
	b, err := os.ReadFile("../../../testdata/multi-quote/input.json")
	if err != nil {
		t.Fatal(err)
	}
	var raw struct {
		Now    string
		From   string `json:"from_date"`
		To     string `json:"to_date"`
		At     string
		Events []struct {
			ID       string `json:"event_id"`
			Revision uint32
			Type     EventType
			At       string `json:"occurred_at"`
			Sequence string
			Payload  json.RawMessage
		}
		Prices []struct {
			Asset    string
			At       string `json:"observed_at"`
			Revision uint32
			Value    Decimal `json:"price_usdt"`
		}
	}
	if err = json.Unmarshal(b, &raw); err != nil {
		t.Fatal(err)
	}
	in := Input{Now: stamp(raw.Now), From: stamp(raw.From + "T00:00:00Z"), To: stamp(raw.To + "T00:00:00Z"), At: stamp(raw.At)}
	for _, v := range raw.Events {
		seq, err := strconv.ParseUint(v.Sequence, 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		e := Event{ID: v.ID, Revision: v.Revision, Type: v.Type, OccurredAt: stamp(v.At), Sequence: seq}
		switch v.Type {
		case Opening:
			var payload struct{ Holdings []Holding }
			err = json.Unmarshal(v.Payload, &payload)
			e.Opening = payload.Holdings
		case TransferIn, TransferOut:
			e.Transfer = new(Holding)
			err = json.Unmarshal(v.Payload, e.Transfer)
		case TradeEvent:
			e.Trade = new(Trade)
			err = json.Unmarshal(v.Payload, e.Trade)
		}
		if err != nil {
			t.Fatal(err)
		}
		in.Events = append(in.Events, e)
	}
	for _, v := range raw.Prices {
		in.Prices = append(in.Prices, Price{Asset: v.Asset, ObservedAt: stamp(v.At), Revision: v.Revision, Value: amount(v.Value)})
	}
	return in
}
func multiEngine(t *testing.T, r Rules) *Engine {
	t.Helper()
	e, err := New(r)
	if err != nil {
		t.Fatal(err)
	}
	return e
}
func multiReport(t *testing.T, e *Engine, in Input) Report {
	t.Helper()
	r, err := e.Analyze(in)
	if err != nil {
		t.Fatal(err)
	}
	return r
}
func symbolRow(t *testing.T, r Report, symbol string) TradePNL {
	t.Helper()
	for _, row := range r.Trades {
		if row.Symbol == symbol {
			return row
		}
	}
	t.Fatal("missing symbol", symbol)
	return TradePNL{}
}
func assetRow(t *testing.T, r Report, asset string) TradePNL {
	t.Helper()
	for _, row := range r.AssetTrades {
		if row.Asset == asset {
			return row
		}
	}
	t.Fatal("missing asset", asset)
	return TradePNL{}
}
func removePrice(in Input, asset, at string) Input {
	p := []Price{}
	for _, v := range in.Prices {
		if v.Asset != asset || !v.ObservedAt.Equal(stamp(at)) {
			p = append(p, v)
		}
	}
	in.Prices = p
	return in
}
func checkBusinessError(t *testing.T, e *Engine, in Input, reason, event, field string) {
	t.Helper()
	r, err := e.Analyze(in)
	var business *Error
	if !errors.As(err, &business) || business.Reason != reason || business.EventID != event || business.Field != field || !reflect.DeepEqual(r, Report{}) {
		t.Fatalf("expected %s/%s/%s with no report, got %v", reason, event, field, err)
	}
}

func TestMultiQuoteD05CompleteAccount(t *testing.T) {
	e := multiEngine(t, contractRules(t))
	in := multiInput(t)
	r := multiReport(t, e, in)
	a, b := symbolRow(t, r, "ETH-USDT"), symbolRow(t, r, "ETH-BTC")
	for _, v := range []struct {
		r                                 TradePNL
		bq, bv, sq, sv, closing, u, total string
	}{{a, "5.5", "610", "2.75", "405", "99", "135", "234"}, {b, "2.5", "290", "0.75", "110", "22", "77", "99"}} {
		assertAmount(t, amount(v.r.BuyQuantity), v.bq)
		assertAmount(t, v.r.BuyValue, v.bv)
		assertAmount(t, amount(v.r.SellQuantity), v.sq)
		assertAmount(t, amount(v.r.SellValue), v.sv)
		assertAmount(t, v.r.ClosingPNL, v.closing)
		assertAmount(t, v.r.UnrealizedPNL, v.u)
		assertAmount(t, v.r.TotalPNL, v.total)
	}
	assertAmount(t, amount(b.RawQuote.BuyAmount), "0.0065")
	assertAmount(t, amount(b.RawQuote.SellAmount), "0.00375")
	assertAmount(t, b.BaseMarketValues.BuyValue, "125")
	assertAmount(t, b.BaseMarketValues.SellValue, "72.5")
	assertAmount(t, amount(b.FeeValue), "1")
	assertAmount(t, amount(b.PTFeeValue), "1")
	agg := assetRow(t, r, "ETH")
	assertAmount(t, agg.ClosingPNL, "121")
	assertAmount(t, agg.UnrealizedPNL, "212")
	assertAmount(t, agg.TotalPNL, "333")
	assertAmount(t, agg.ROI, "0.37")
	assertAmount(t, agg.DilutedCost, "85.555555555555555556")
	if agg.RawQuote != nil || agg.Symbol != "" {
		t.Fatal("asset grouping exposes mixed raw quote amounts")
	}
	assertAmount(t, r.TradeTotals.BuyValue, "20900")
	assertAmount(t, r.TradeTotals.TotalPNL, "333")
	assertAmount(t, r.Summary.PNL, "323")
	for asset, want := range map[string]string{"USDT": "1169", "BTC": "0.99725", "ETH": "4.5", "BNB": "0.99"} {
		assertAmount(t, amount(position(t, r, asset).Quantity), want)
	}
	// Filtering selects already allocated rows; totals must not re-run allocation.
	selected, _, err := SummarizeTrades([]TradePNL{b})
	if err != nil {
		t.Fatal(err)
	}
	assertAmount(t, selected.BuyValue, "290")
	assertAmount(t, selected.TotalPNL, "99")
	// Determinism includes map iteration and arbitrary physical history ordering.
	expected, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	rng := rand.New(rand.NewSource(29))
	for range 20 {
		rng.Shuffle(len(in.Events), func(i, j int) { in.Events[i], in.Events[j] = in.Events[j], in.Events[i] })
		rng.Shuffle(len(in.Prices), func(i, j int) { in.Prices[i], in.Prices[j] = in.Prices[j], in.Prices[i] })
		actual, _ := json.Marshal(multiReport(t, e, in))
		if string(actual) != string(expected) {
			t.Fatal("nondeterministic complete report")
		}
	}
	if p, err := e.Project(in.Events, in.Prices, in.Now, 100000); err != nil || p.SchemaVersion != 2 {
		t.Fatal("v2 projection not enabled", err)
	}
}

func TestD05AllocationExamples(t *testing.T) {
	bytes, err := os.ReadFile("../../../testdata/multi-quote/d05-allocation-cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases struct {
		Cases []struct {
			ID       string
			Quantity string
			Scale    uint32
			Weights  map[string]int64
			Value    string `json:"statistic_value_usdt"`
			Market   string `json:"market_value_usdt"`
			Expected json.RawMessage
		} `json:"allocation_cases"`
	}
	if err = json.Unmarshal(bytes, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases.Cases {
		if c.Quantity == "" {
			continue
		}
		t.Run(c.ID, func(t *testing.T) {
			var expected map[string]struct {
				Quantity string
				Value    string `json:"statistic_value_usdt"`
				Market   string `json:"market_value_usdt"`
			}
			if err := json.Unmarshal(c.Expected, &expected); err != nil {
				t.Fatal(err)
			}
			r := contractRules(t)
			r.Assets["ETH"] = AssetRules{c.Scale}
			r.TradeAllocation.WeightsByBase["ETH"] = c.Weights
			for s, cfg := range r.Symbols {
				if cfg.Base == "ETH" {
					if _, ok := c.Weights[s]; !ok {
						delete(r.Symbols, s)
					}
				}
			}
			e := multiEngine(t, r)
			q := number(c.Quantity)
			parts, err := e.allocate("ETH", q, amount(number(c.Value)))
			if err != nil {
				t.Fatal(err)
			}
			for s, want := range expected {
				assertAmount(t, amount(parts[s].quantity), want.Quantity)
				assertAmount(t, parts[s].value, want.Value)
			}
			if c.Market != "" {
				parts, err = e.allocate("ETH", q, amount(number(c.Market)))
				if err != nil {
					t.Fatal(err)
				}
				for s, want := range expected {
					assertAmount(t, parts[s].value, want.Market)
				}
			}
		})
	}
}

func TestAllocationExactConservation(t *testing.T) {
	r := contractRules(t)
	r.Symbols["ETH-BNB"] = SymbolRules{"ETH", "BNB", 8, 8}
	r.TradeAllocation.WeightsByBase["ETH"] = map[string]int64{"ETH-USDT": 7, "ETH-BTC": 3, "ETH-BNB": 0}
	e := multiEngine(t, r)
	rng := rand.New(rand.NewSource(821))
	for i := range 100 {
		n := rng.Int63n(1000000000000) + 1
		q := number(fmt.Sprintf("%d.%08d", n/100000000, n%100000000))
		if i == 0 {
			q = number("99999999999999999999.99999999")
		} // N*w exceeds uint64.
		value := number("1")
		parts, err := e.allocate("ETH", q, amount(value))
		if err != nil {
			t.Fatal(err)
		}
		sumQ, sumV := Decimal{}, Decimal{}
		symbols := []string{"ETH-BNB", "ETH-BTC", "ETH-USDT"}
		for _, s := range symbols {
			p := parts[s]
			sumQ, _ = sumQ.Add(p.quantity)
			sumV, _ = sumV.Add(*p.value)
			if !p.quantity.ScaleOK(8) {
				t.Fatal("fractional native quantum")
			}
		}
		if sumQ.Cmp(q) != 0 || sumV.Cmp(value) != 0 || parts["ETH-BNB"].quantity.Sign() != 0 || parts["ETH-BNB"].value.Sign() != 0 {
			t.Fatal("quantity/value not conserved", parts)
		}
		// Independent rational ideal: every allocation differs by < one native unit.
		whole, _ := new(big.Rat).SetString(q.String())
		for _, s := range symbols {
			got, _ := new(big.Rat).SetString(parts[s].quantity.String())
			ideal := new(big.Rat).Mul(whole, big.NewRat(r.TradeAllocation.WeightsByBase["ETH"][s], 10))
			distance := new(big.Rat).Abs(new(big.Rat).Sub(got, ideal))
			if distance.Cmp(big.NewRat(1, 100000000)) >= 0 {
				t.Fatal("allocation exceeds one quantum")
			}
		}
	}
	parts, err := e.allocate("ETH", number("0.00000003"), amount(number("1")))
	if err != nil {
		t.Fatal(err)
	}
	// Decimal80 residuals are retained, not replaced with 18-place display values.
	if len(parts["ETH-BTC"].value.String()) < 70 {
		t.Fatal("internal value rounded for display")
	}
	parts, err = e.allocate("ETH", Decimal{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range parts {
		assertAmount(t, p.value, "0")
	}
	parts, err = e.allocate("ETH", number("0.00000001"), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range parts {
		if p.quantity.Sign() == 0 {
			assertAmount(t, p.value, "0")
		} else if p.value != nil {
			t.Fatal("unknown price fabricated")
		}
	}
}

func TestMultiQuoteHistoricalDependencies(t *testing.T) {
	e := multiEngine(t, contractRules(t))
	t.Run("quote_missing", func(t *testing.T) {
		in := removePrice(multiInput(t), "BTC", "2026-12-08T11:00:00Z")
		checkBusinessError(t, e, in, "MISSING_HISTORICAL_PRICE", "btc-buy", "BTC")
	})
	t.Run("third_fee_missing", func(t *testing.T) {
		in := removePrice(multiInput(t), "BNB", "2026-12-08T11:00:00Z")
		checkBusinessError(t, e, in, "MISSING_HISTORICAL_PRICE", "btc-buy", "BNB")
	})
	t.Run("zero_fee_needs_no_price", func(t *testing.T) {
		in := removePrice(multiInput(t), "BNB", "2026-12-08T11:00:00Z")
		in.Events[4].Trade.FeeAmount = Decimal{}
		r := multiReport(t, e, in)
		assertAmount(t, r.TradeTotals.TotalPNL, "334")
	})
	t.Run("third_fee_needs_balance", func(t *testing.T) {
		in := multiInput(t)
		in.Events[0].Opening = in.Events[0].Opening[:3]
		checkBusinessError(t, e, in, "INSUFFICIENT_BALANCE", "btc-buy", "BNB")
	})
	t.Run("base_diagnostic_missing", func(t *testing.T) {
		in := removePrice(multiInput(t), "ETH", "2026-12-08T11:00:00Z")
		r := multiReport(t, e, in)
		row := symbolRow(t, r, "ETH-BTC")
		assertAmount(t, row.BuyValue, "290")
		assertAmount(t, row.TotalPNL, "99")
		assertAmount(t, row.BaseMarketValues.BuyValue, "null")
		if len(row.BaseMarketValues.Issues) != 1 || row.BaseMarketValues.Issues[0].Reason != "STALE_PRICE" {
			t.Fatal(row.BaseMarketValues)
		}
		assertAmount(t, assetRow(t, r, "ETH").BaseMarketValues.BuyValue, "null")
	})
	t.Run("base_fee_uses_execution_price", func(t *testing.T) {
		in := removePrice(multiInput(t), "ETH", "2026-12-08T11:00:00Z")
		in.Events[4].Trade.FeeAsset = "ETH"
		r := multiReport(t, e, in)
		row := symbolRow(t, r, "ETH-BTC")
		assertAmount(t, amount(row.FeeValue), "1.3")
		assertAmount(t, amount(row.PTFeeValue), "1.3")
		assertAmount(t, row.TotalPNL, "98.7")
		assertAmount(t, amount(position(t, r, "ETH").Quantity), "4.49")
		assertAmount(t, r.Summary.PNL, "322.4")
	})
	t.Run("quote_fee_valued_once", func(t *testing.T) {
		in := multiInput(t)
		in.Events[4].Trade.FeeAsset = "BTC"
		in.Events[4].Trade.FeeAmount = number("0.00005")
		r := multiReport(t, e, in)
		row := symbolRow(t, r, "ETH-BTC")
		assertAmount(t, amount(row.FeeValue), "1")
		assertAmount(t, amount(row.RawQuote.BuyAmount), "0.0065")
		assertAmount(t, amount(position(t, r, "BTC").Quantity), "0.9972")
		assertAmount(t, r.Summary.PNL, "323")
	})
}

func TestMultiQuoteRevisionsAndBoundaries(t *testing.T) {
	e := multiEngine(t, contractRules(t))
	t.Run("quote_price_revision", func(t *testing.T) {
		in := multiInput(t)
		in.Prices = append(in.Prices, Price{Asset: "BTC", ObservedAt: stamp("2026-12-08T11:00:00Z"), Revision: 2, Value: amount(number("22000"))})
		r := multiReport(t, e, in)
		row := symbolRow(t, r, "ETH-BTC")
		assertAmount(t, row.BuyValue, "303")
		assertAmount(t, row.TotalPNL, "86")
		assertAmount(t, r.Summary.PNL, "323")
	})
	t.Run("quote_withdrawal", func(t *testing.T) {
		in := multiInput(t)
		in.Prices = append(in.Prices, Price{Asset: "BTC", ObservedAt: stamp("2026-12-08T11:00:00Z"), Revision: 2, Voided: true})
		checkBusinessError(t, e, in, "MISSING_HISTORICAL_PRICE", "btc-buy", "BTC")
	})
	t.Run("event_revision", func(t *testing.T) {
		in := multiInput(t)
		v := in.Events[4]
		v.Revision = 2
		tr := *v.Trade
		tr.Quantity = number("2")
		tr.QuoteAmount = number("0.013")
		v.Trade = &tr
		in.Events = append(in.Events, v)
		r := multiReport(t, e, in)
		assertAmount(t, symbolRow(t, r, "ETH-BTC").TotalPNL, "129")
		assertAmount(t, r.Summary.PNL, "353")
	})
	t.Run("void_trade", func(t *testing.T) {
		in := multiInput(t)
		in.Events = append(in.Events, Event{ID: "btc-buy", Revision: 2, Type: Void})
		r := multiReport(t, e, in)
		assertAmount(t, symbolRow(t, r, "ETH-BTC").TotalPNL, "70")
		assertAmount(t, r.Summary.PNL, "294")
	})
	t.Run("boundary_events_half_open_prices_inclusive", func(t *testing.T) {
		in := multiInput(t)
		at := in.Events[4].OccurredAt
		before, err := e.Positions(in.Events, in.Prices, in.Now, at)
		if err != nil {
			t.Fatal(err)
		}
		after, err := e.Positions(in.Events, in.Prices, in.Now, at.Add(time.Microsecond))
		if err != nil {
			t.Fatal(err)
		}
		for _, v := range before.Items {
			if v.Asset == "ETH" {
				assertAmount(t, amount(v.Quantity), "6")
			}
		}
		for _, v := range after.Items {
			if v.Asset == "ETH" {
				assertAmount(t, amount(v.Quantity), "7")
			}
		}
	})
	t.Run("opening_within_period_uses_declared_cost", func(t *testing.T) {
		in := multiInput(t)
		in.From = stamp("2026-12-07T00:00:00Z")
		r := multiReport(t, e, in)
		row := assetRow(t, r, "ETH")
		assertAmount(t, row.BuyValue, "910")
		assertAmount(t, row.TotalPNL, "323")
	})
}

func TestStatisticsDoNotRestrictActualSolvency(t *testing.T) {
	r := contractRules(t)
	r.TradeAllocation.WeightsByBase["ETH"] = map[string]int64{"ETH-BTC": 1, "ETH-USDT": 1}
	e := multiEngine(t, r)
	in := multiInput(t)
	in.Events = in.Events[:1]
	in.Events[0].Opening = []Holding{{Asset: "ETH", Quantity: number("1"), BasisMode: Provided, TotalCost: amount(number("100"))}}
	sell := Event{ID: "sell", Revision: 1, Type: TradeEvent, OccurredAt: stamp("2026-12-08T12:00:00Z"), Sequence: 1, Trade: &Trade{Symbol: "ETH-BTC", Side: "SELL", Quantity: number("1"), Price: number("0.006"), QuoteAmount: number("0.006"), FeeAsset: "BTC", FeeAmount: Decimal{}}}
	in.Events = append(in.Events, sell)
	for i := range in.Prices {
		p := in.Prices[i]
		if p.Asset == "ETH" && p.ObservedAt.Equal(stamp("2026-12-08T23:59:00Z")) {
			in.Prices[i].Value = amount(number("110"))
		}
	}
	report := multiReport(t, e, in)
	a := symbolRow(t, report, "ETH-USDT")
	b := symbolRow(t, report, "ETH-BTC")
	assertAmount(t, a.TotalPNL, "5")
	assertAmount(t, b.TotalPNL, "10")
	assertAmount(t, assetRow(t, report, "ETH").TotalPNL, "15")
	assertAmount(t, amount(assetRow(t, report, "ETH").Matched), "0.5")
	assertAmount(t, assetRow(t, report, "ETH").DilutedCost, "80")
	assertAmount(t, report.Summary.PNL, "20")
	assertAmount(t, amount(position(t, report, "ETH").Quantity), "0")
	// Fee in the credited quote can be paid from these proceeds; legs are merged.
	in.Events[1].Trade.FeeAmount = number("0.006")
	report = multiReport(t, e, in)
	assertAmount(t, amount(position(t, report, "BTC").Quantity), "0")
	assertAmount(t, amount(symbolRow(t, report, "ETH-BTC").FeeValue), "120")
	// A zero-weight bucket still accepts a real trade, without borrowing holdings.
	r.TradeAllocation.WeightsByBase["ETH"] = map[string]int64{"ETH-BTC": 0, "ETH-USDT": 1}
	report = multiReport(t, multiEngine(t, r), in)
	assertAmount(t, amount(symbolRow(t, report, "ETH-BTC").BuyQuantity), "0")
}

func TestOtherStableQuoteUsesObservedPrice(t *testing.T) {
	r := contractRules(t)
	r.Assets["USDC"] = AssetRules{8}
	r.Symbols["ETH-USDC"] = SymbolRules{"ETH", "USDC", 8, 8}
	r.TradeAllocation.WeightsByBase["ETH"]["ETH-USDC"] = 1
	e := multiEngine(t, r)
	in := multiInput(t)
	in.Events = []Event{cash("2026-12-08T09:00:00Z", "1")}
	in.Events[0].Opening = append(in.Events[0].Opening, Holding{Asset: "USDC", Quantity: number("200"), BasisMode: Provided, TotalCost: amount(number("180"))})
	in.Events = append(in.Events, Event{ID: "usdc-buy", Revision: 1, Type: TradeEvent, OccurredAt: stamp("2026-12-08T11:00:00Z"), Sequence: 1, Trade: &Trade{Symbol: "ETH-USDC", Side: "BUY", Quantity: number("1"), Price: number("100"), QuoteAmount: number("100"), FeeAsset: "USDC", FeeAmount: number("1")}})
	for _, at := range []string{"2026-12-08T09:00:00Z", "2026-12-08T11:00:00Z", "2026-12-08T23:59:00Z"} {
		in.Prices = append(in.Prices, Price{Asset: "USDC", ObservedAt: stamp(at), Revision: 1, Value: amount(number("0.9"))})
	}
	report := multiReport(t, e, in)
	row := symbolRow(t, report, "ETH-USDC")
	assertAmount(t, row.BuyValue, "90")
	assertAmount(t, amount(row.FeeValue), "0.9")
	assertAmount(t, row.TotalPNL, "69.1")
	assertAmount(t, amount(position(t, report, "USDC").Quantity), "99")
}

func TestReferenceSingleSymbolCompatibility(t *testing.T) {
	rules := DefaultRules()
	reference := multiEngine(t, rules)
	in := baseInput([]Event{cash("2026-12-08T09:00:00Z", "1000"), transaction("buy", "2026-12-08T10:00:00Z", "BUY", "1", "100", "100", "1"), transaction("sell", "2026-12-08T11:00:00Z", "SELL", "0.5", "120", "60", "1")}, []Price{priceAt("2026-12-08T10:00:00Z", "100"), priceAt("2026-12-08T11:00:00Z", "120"), priceAt("2026-12-08T23:59:00Z", "150")})
	current := multiReport(t, reference, in)
	// Independent arithmetic: sold half yields 10; fee 2; remaining half gains 25.
	row := symbolRow(t, current, "BTC-USDT")
	assertAmount(t, row.ClosingPNL, "8")
	assertAmount(t, row.UnrealizedPNL, "25")
	assertAmount(t, row.TotalPNL, "33")
	assertAmount(t, current.Summary.PNL, "33")
	assertAmount(t, current.Positions.Equity, "1033")
	if row.RawQuote == nil || row.BaseMarketValues == nil {
		t.Fatal("single quote diagnostics missing")
	}
	// Domain output ordering follows ASCII symbol regardless of configured map order.
	names := []string{}
	for _, row := range current.Trades {
		names = append(names, row.Symbol)
	}
	if !sort.StringsAreSorted(names) {
		t.Fatal(names)
	}
}

func TestMissingOpeningAndClosingValuations(t *testing.T) {
	rules := contractRules(t)
	t.Run("opening_unknown_does_not_pollute_zero_weight_bucket", func(t *testing.T) {
		rules.TradeAllocation.WeightsByBase["ETH"] = map[string]int64{"ETH-USDT": 1, "ETH-BTC": 0}
		e := multiEngine(t, rules)
		in := multiInput(t)
		in.Events[0].OccurredAt = stamp("2026-12-07T09:00:00Z")
		// A valid opening event price becomes stale by the query's From boundary.
		for i := range in.Prices {
			if in.Prices[i].ObservedAt.Equal(stamp("2026-12-07T23:59:00Z")) {
				in.Prices[i].ObservedAt = stamp("2026-12-07T09:00:00Z")
			}
		}
		report := multiReport(t, e, in)
		a, b := symbolRow(t, report, "ETH-USDT"), symbolRow(t, report, "ETH-BTC")
		assertAmount(t, a.BuyValue, "null")
		assertAmount(t, a.TotalPNL, "null")
		assertAmount(t, b.BuyValue, "130")
		assertAmount(t, b.TotalPNL, "24")
		assertAmount(t, report.TradeTotals.TotalPNL, "null")
	})
	t.Run("closing_unknown_keeps_quantities", func(t *testing.T) {
		in := removePrice(multiInput(t), "ETH", "2026-12-08T23:59:00Z")
		report := multiReport(t, multiEngine(t, contractRules(t)), in)
		row := symbolRow(t, report, "ETH-BTC")
		assertAmount(t, amount(row.Holding), "1.75")
		assertAmount(t, row.ClosingPNL, "22")
		assertAmount(t, row.UnrealizedPNL, "null")
		assertAmount(t, row.TotalPNL, "null")
		assertAmount(t, amount(position(t, report, "ETH").Quantity), "4.5")
		assertAmount(t, report.Summary.PNL, "null")
	})
}

func TestMixedCurrencyWalletConservation(t *testing.T) {
	e := multiEngine(t, contractRules(t))
	in := multiInput(t)
	in.Events = []Event{cash("2026-12-08T09:00:00Z", "10000")}
	in.Prices = nil
	for _, v := range []struct{ asset, q, cost string }{{"BTC", "1", "20000"}, {"ETH", "10", "1000"}, {"BNB", "10", "1000"}} {
		in.Events[0].Opening = append(in.Events[0].Opening, Holding{Asset: v.asset, Quantity: number(v.q), BasisMode: Provided, TotalCost: amount(number(v.cost))})
	}
	const quantum = int64(100000000)
	wallet := map[string]int64{"USDT": 10000 * quantum, "BTC": quantum, "ETH": 10 * quantum, "BNB": 10 * quantum}
	text := func(v int64) string { return fmt.Sprintf("%d.%08d", v/quantum, v%quantum) }
	addPrices := func(at time.Time) {
		for asset, value := range map[string]string{"BTC": "20000", "ETH": "100", "BNB": "100"} {
			in.Prices = append(in.Prices, Price{Asset: asset, ObservedAt: at, Revision: 1, Value: amount(number(value))})
		}
	}
	addPrices(in.Events[0].OccurredAt)
	rng := rand.New(rand.NewSource(7301))
	var totalFee, ptFee int64
	for i := range 100 {
		at := stamp("2026-12-08T10:00:00Z").Add(time.Duration(i) * time.Minute)
		addPrices(at)
		usd := int64(80 + rng.Intn(41))
		quote, symbol, quoteUnits := "USDT", "ETH-USDT", usd*quantum
		if i%2 == 0 {
			quote, symbol, quoteUnits = "BTC", "ETH-BTC", usd*5000
		}
		feeAsset := []string{"ETH", "BTC", "BNB", "USDT"}[i%4]
		feeUnits := map[string]int64{"ETH": 1000000, "BTC": 5000, "BNB": 1000000, "USDT": quantum}[feeAsset]
		side := "BUY"
		sign := int64(1)
		if rng.Intn(2) == 0 && wallet["ETH"] >= quantum+1000000 {
			side = "SELL"
			sign = -1
		}
		wallet["ETH"] += sign * quantum
		wallet[quote] -= sign * quoteUnits
		wallet[feeAsset] -= feeUnits
		for asset, q := range wallet {
			if q < 0 {
				t.Fatal("independent fixture insolvency", asset)
			}
		}
		feeValue := quantum
		if feeAsset == "ETH" {
			feeValue = feeUnits * usd
		}
		totalFee += feeValue
		if i%2 == 0 {
			ptFee += feeValue
		}
		category := "STANDARD"
		if i%2 == 0 {
			category = "PT"
		}
		in.Events = append(in.Events, Event{ID: fmt.Sprintf("mixed-%d", i), Revision: 1, Type: TradeEvent, OccurredAt: at, Sequence: 1, Trade: &Trade{Symbol: symbol, Side: side, Quantity: number("1"), Price: number(text(quoteUnits)), QuoteAmount: number(text(quoteUnits)), FeeAsset: feeAsset, FeeAmount: number(text(feeUnits)), FeeCategory: category}})
	}
	addPrices(stamp("2026-12-08T23:59:00Z"))
	report := multiReport(t, e, in)
	for asset, q := range wallet {
		assertAmount(t, amount(position(t, report, asset).Quantity), number(text(q)).String())
	}
	profit := wallet["USDT"] + wallet["BTC"]*20000 + wallet["ETH"]*100 + wallet["BNB"]*100 - 32000*quantum
	expected := fmt.Sprintf("%d.%08d", profit/quantum, profit%quantum)
	if profit < 0 {
		expected = "-" + fmt.Sprintf("%d.%08d", -profit/quantum, -profit%quantum)
	}
	assertAmount(t, report.Summary.PNL, number(expected).String())
	assertAmount(t, amount(report.TradeTotals.FeeValue), number(text(totalFee)).String())
	assertAmount(t, amount(report.TradeTotals.PTFeeValue), number(text(ptFee)).String())
}

func TestBaseFeeMergesWithCreditedQuantity(t *testing.T) {
	in := multiInput(t)
	in.Events = in.Events[:5]
	in.Events[4].Trade.FeeAsset = "ETH"
	in.Events[4].Trade.FeeAmount = number("7")
	report := multiReport(t, multiEngine(t, contractRules(t)), in)
	// 6 existing ETH + 1 gross buy - 7 fee = 0. No intermediate balance check.
	assertAmount(t, amount(position(t, report, "ETH").Quantity), "0")
	assertAmount(t, amount(symbolRow(t, report, "ETH-BTC").FeeValue), "910")
}

func TestQuoteSettlementAndBaseFeeUseDistinctInputs(t *testing.T) {
	in := multiInput(t)
	tr := in.Events[4].Trade
	tr.Quantity = number("0.3")
	tr.Price = number("0.33333333")
	tr.QuoteAmount = number("0.1")
	tr.FeeAsset = "ETH"
	tr.FeeAmount = number("0.01")
	// 0.3 * 0.33333333 = 0.099999999, settled to 0.1 BTC at scale8.
	report := multiReport(t, multiEngine(t, contractRules(t)), in)
	row := symbolRow(t, report, "ETH-BTC")
	assertAmount(t, amount(row.RawQuote.BuyAmount), "0.1")
	assertAmount(t, row.BuyValue, "2160")              // 160 opening/flow cost + 2000 executed quote value.
	assertAmount(t, amount(row.FeeValue), "66.666666") // .01 * declared .33333333 * 20000.
	assertAmount(t, row.BaseMarketValues.BuyValue, "37.5")
}

func TestDefaultSingleQuoteAcceptsConfiguredThirdAssetFee(t *testing.T) {
	in := baseInput([]Event{cash("2026-12-08T09:00:00Z", "1000"), transaction("buy", "2026-12-08T10:00:00Z", "BUY", "1", "100", "100", "1")}, []Price{priceAt("2026-12-08T10:00:00Z", "100"), priceAt("2026-12-08T23:59:00Z", "110")})
	in.Events[0].Opening = append(in.Events[0].Opening, Holding{Asset: "ETH", Quantity: number("2"), BasisMode: Provided, TotalCost: amount(number("20"))})
	for _, at := range []string{"2026-12-08T09:00:00Z", "2026-12-08T10:00:00Z", "2026-12-08T23:59:00Z"} {
		in.Prices = append(in.Prices, Price{Asset: "ETH", ObservedAt: stamp(at), Revision: 1, Value: amount(number("10"))})
	}
	in.Events[1].Trade.FeeAsset = "ETH"
	report := calculate(t, in)
	row := symbolRow(t, report, "BTC-USDT")
	assertAmount(t, amount(row.FeeValue), "10")
	assertAmount(t, row.ClosingPNL, "-10")
	assertAmount(t, row.UnrealizedPNL, "10")
	assertAmount(t, row.TotalPNL, "0")
	assertAmount(t, amount(position(t, report, "ETH").Quantity), "1")
	// Positive third-asset fees need an event-time mark even with a valid balance.
	closingOnly := []Price{}
	for _, p := range in.Prices {
		if p.Asset != "ETH" || !p.ObservedAt.Before(stamp("2026-12-08T23:59:00Z")) {
			closingOnly = append(closingOnly, p)
		}
	}
	in.Prices = closingOnly
	// Keep opening valuation available, but stale at the trade timestamp.
	in.Prices = append(in.Prices, Price{Asset: "ETH", ObservedAt: stamp("2026-12-08T09:00:00Z"), Revision: 1, Value: amount(number("10"))})
	reason(t, in, "MISSING_HISTORICAL_PRICE")
}
