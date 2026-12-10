package pnl

import (
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"
)

func stamp(s string) time.Time {
	v, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		panic(err)
	}
	return v
}
func priceAt(at, value string) Price {
	return Price{Asset: "BTC", ObservedAt: stamp(at), Revision: 1, Value: amount(number(value))}
}
func cash(at, value string) Event {
	return Event{ID: "cash", Revision: 1, Type: Opening, OccurredAt: stamp(at), Sequence: 1, Opening: []Holding{{Asset: "USDT", Quantity: number(value), BasisMode: Provided, TotalCost: amount(number(value))}}}
}
func transaction(id, at, side, q, p, g, fee string) Event {
	return Event{ID: id, Revision: 1, Type: TradeEvent, OccurredAt: stamp(at), Sequence: 1, Trade: &Trade{Symbol: "BTC-USDT", Side: side, Quantity: number(q), Price: number(p), QuoteAmount: number(g), FeeAsset: "USDT", FeeAmount: number(fee)}}
}
func baseInput(events []Event, prices []Price) Input {
	return Input{Now: stamp("2026-12-09T12:00:00Z"), From: stamp("2026-12-08T00:00:00Z"), To: stamp("2026-12-09T00:00:00Z"), At: stamp("2026-12-08T23:59:01Z"), Events: events, Prices: prices}
}
func calculate(t *testing.T, in Input) Report {
	t.Helper()
	engine, err := New(DefaultRules())
	if err != nil {
		t.Fatal(err)
	}
	r, err := engine.Analyze(in)
	if err != nil {
		t.Fatal(err)
	}
	return r
}
func position(t *testing.T, r Report, asset string) Position {
	t.Helper()
	for _, p := range r.Positions.Items {
		if p.Asset == asset {
			return p
		}
	}
	t.Fatalf("missing %s", asset)
	return Position{}
}
func reason(t *testing.T, in Input, want string) {
	t.Helper()
	engine, _ := New(DefaultRules())
	_, err := engine.Analyze(in)
	var business *Error
	if !errors.As(err, &business) || business.Reason != want {
		t.Fatalf("want %s, got %v", want, err)
	}
}

func TestTradeAggregateGoldenCases(t *testing.T) {
	type fill struct{ side, q, p, g, fee string }
	cases := []struct {
		name                                  string
		fills                                 []fill
		mark, closing, u, total, roi, diluted string
	}{
		{"Z02 weighted", []fill{{"BUY", "1", "100", "100", "0"}, {"BUY", "1", "200", "200", "0"}, {"SELL", "1", "180", "180", "0"}}, "160", "30", "10", "40", "0.133333333333333333", "120"},
		{"Z02 interleaved", []fill{{"BUY", "1", "100", "100", "0"}, {"SELL", "1", "120", "120", "0"}, {"BUY", "1", "200", "200", "0"}}, "210", "-30", "60", "30", "0.1", "180"},
		{"Z03 fee allocation", []fill{{"BUY", "1", "100", "100", "2"}, {"SELL", "0.5", "120", "60", "1"}}, "120", "7", "10", "17", "0.17", "80"},
		{"Z11 partial", []fill{{"BUY", "1", "100", "100", "0"}, {"SELL", "0.5", "120", "60", "0"}}, "120", "10", "10", "20", "0.2", "80"},
		{"Z11 negative diluted", []fill{{"BUY", "1", "100", "100", "0"}, {"SELL", "0.75", "200", "150", "0"}}, "200", "75", "25", "100", "1", "-200"},
		{"Z11 full close", []fill{{"BUY", "1", "100", "100", "0"}, {"SELL", "1", "120", "120", "0"}}, "120", "20", "0", "20", "0.2", "null"},
		{"fee may exceed proceeds with cash", []fill{{"BUY", "0.1", "1", "0.1", "0"}, {"SELL", "0.1", "1", "0.1", "1"}}, "1", "-1", "0", "-1", "-10", "null"},
		{"Z24 tiny full close", []fill{{"BUY", "0.00000003", "1", "0.00000003", "0"}, {"SELL", "0.00000001", "1", "0.00000001", "0"}, {"SELL", "0.00000002", "1", "0.00000002", "0"}}, "1", "0", "0", "0", "0", "null"},
		{"Z24 repeating average", []fill{{"BUY", "1", "1", "1", "0"}, {"BUY", "2", "2", "4", "0"}, {"SELL", "1", "2", "2", "0"}}, "2", "0.333333333333333333", "0.666666666666666667", "1", "0.2", "1.5"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			events := []Event{cash("2026-12-08T09:00:00Z", "1000")}
			for i, f := range tc.fills {
				at := stamp("2026-12-08T10:00:00Z").Add(time.Duration(i) * time.Minute).Format(time.RFC3339)
				events = append(events, transaction(fmt.Sprintf("t%d", i), at, f.side, f.q, f.p, f.g, f.fee))
			}
			r := calculate(t, baseInput(events, []Price{priceAt("2026-12-08T23:59:00Z", tc.mark)}))
			if len(r.Trades) != 1 {
				t.Fatal("expected BTC trade bucket")
			}
			row := r.Trades[0]
			assertAmount(t, row.ClosingPNL, tc.closing)
			assertAmount(t, row.UnrealizedPNL, tc.u)
			assertAmount(t, row.TotalPNL, tc.total)
			assertAmount(t, row.ROI, tc.roi)
			assertAmount(t, row.DilutedCost, tc.diluted)
			assertAmount(t, r.Summary.PNL, tc.total)
		})
	}
}

func TestOpeningTransfersAndZeroCost(t *testing.T) {
	for _, basis := range []Basis{Provided, RebaseAtMark} {
		t.Run(string(basis), func(t *testing.T) {
			h := Holding{Asset: "BTC", Quantity: number("1"), BasisMode: basis}
			if basis == Provided {
				h.TotalCost = amount(number("80"))
			}
			event := Event{ID: "opening", Revision: 1, Type: Opening, OccurredAt: stamp("2026-12-08T09:00:00Z"), Sequence: 1, Opening: []Holding{h}}
			prices := []Price{priceAt("2026-12-08T09:00:00Z", "100"), priceAt("2026-12-08T23:59:00Z", "100")}
			r := calculate(t, baseInput([]Event{event}, prices))
			assertAmount(t, r.Summary.PNL, "0")
			if basis == Provided {
				assertAmount(t, r.Trades[0].BuyValue, "80")
				assertAmount(t, r.Trades[0].UnrealizedPNL, "20")
			} else {
				assertAmount(t, r.Trades[0].BuyValue, "100")
				assertAmount(t, r.Trades[0].UnrealizedPNL, "0")
			}
			// A withdrawal is a statistical sale, valued at its own event time.
			out := Event{ID: "out", Revision: 1, Type: TransferOut, OccurredAt: stamp("2026-12-08T12:00:00Z"), Sequence: 1, Transfer: &Holding{Asset: "BTC", Quantity: number("1"), BasisMode: RebaseAtMark}}
			prices = append(prices, priceAt("2026-12-08T12:00:00Z", "110"))
			r = calculate(t, baseInput([]Event{event, out}, prices))
			assertAmount(t, r.Summary.PNL, "10")
			assertAmount(t, amount(position(t, r, "BTC").Quantity), "0")
			if basis == Provided {
				assertAmount(t, r.Trades[0].ClosingPNL, "30")
			} else {
				assertAmount(t, r.Trades[0].ClosingPNL, "10")
			}
			assertAmount(t, r.Trades[0].DilutedCost, "null")
		})
	}
	h := Holding{Asset: "BTC", Quantity: number("1"), BasisMode: Provided, TotalCost: amount(Decimal{})}
	in := baseInput([]Event{{ID: "zero-basis", Revision: 1, Type: Opening, OccurredAt: stamp("2026-12-08T09:00:00Z"), Sequence: 1, Opening: []Holding{h}}}, []Price{priceAt("2026-12-08T09:00:00Z", "100"), priceAt("2026-12-08T23:59:00Z", "100")})
	r := calculate(t, in)
	assertAmount(t, r.Trades[0].ROI, "null")
	assertAmount(t, r.Trades[0].TotalPNL, "100")
	assertAmount(t, r.Summary.PNL, "0")
}

func TestPeriodOpeningUsesBoundaryMark(t *testing.T) {
	event := Event{ID: "opening", Revision: 1, Type: Opening, OccurredAt: stamp("2026-12-07T09:00:00Z"), Sequence: 1, Opening: []Holding{{Asset: "BTC", Quantity: number("1"), BasisMode: Provided, TotalCost: amount(number("80"))}}}
	in := baseInput([]Event{event, transaction("sell", "2026-12-08T10:00:00Z", "SELL", "0.5", "120", "60", "0")}, []Price{priceAt("2026-12-07T09:00:00Z", "100"), priceAt("2026-12-08T00:00:00Z", "100"), priceAt("2026-12-09T00:00:00Z", "120")})
	r := calculate(t, in)
	assertAmount(t, r.Trades[0].BuyValue, "100")
	assertAmount(t, r.Trades[0].ClosingPNL, "10")
	assertAmount(t, r.Trades[0].UnrealizedPNL, "10")
	assertAmount(t, r.Summary.PNL, "20")
}

func TestAssetDailyRatesAndBenchmark(t *testing.T) {
	event := Event{ID: "opening", Revision: 1, Type: Opening, OccurredAt: stamp("2026-12-06T09:00:00Z"), Sequence: 1, Opening: []Holding{{Asset: "BTC", Quantity: number("1"), BasisMode: Provided, TotalCost: amount(number("100"))}}}
	in := baseInput([]Event{event, {ID: "in", Revision: 1, Type: TransferIn, OccurredAt: stamp("2026-12-07T12:00:00Z"), Sequence: 1, Transfer: &Holding{Asset: "USDT", Quantity: number("100"), BasisMode: Provided, TotalCost: amount(number("100"))}}, {ID: "out", Revision: 1, Type: TransferOut, OccurredAt: stamp("2026-12-08T12:00:00Z"), Sequence: 1, Transfer: &Holding{Asset: "USDT", Quantity: number("50"), BasisMode: Provided, TotalCost: amount(number("50"))}}}, []Price{priceAt("2026-12-06T09:00:00Z", "100"), priceAt("2026-12-07T00:00:00Z", "100"), priceAt("2026-12-08T00:00:00Z", "120"), priceAt("2026-12-09T00:00:00Z", "137")})
	in.From = stamp("2026-12-07T00:00:00Z")
	in.At = in.To
	r := calculate(t, in)
	assertAmount(t, r.Daily[0].PNL, "20")
	assertAmount(t, r.Daily[0].Rate, "0.1")
	assertAmount(t, r.Daily[1].PNL, "17")
	assertAmount(t, r.Daily[1].Rate, "0.077272727272727273")
	assertAmount(t, r.Summary.PNL, "37")
	assertAmount(t, r.Summary.CumulativeRate, "0.185")
	assertAmount(t, r.BTC.Rate, "0.37")
	assertAmount(t, r.AssetDaily["BTC"][0].PNL, "20")
	assertAmount(t, r.AssetDaily["USDT"][0].PNL, "0")
}

func TestBaseFeesPTAndPhysicalQuantity(t *testing.T) {
	buy := transaction("buy", "2026-12-08T10:00:00Z", "BUY", "1", "100", "100", "0.01")
	buy.Trade.FeeAsset = "BTC"
	buy.Trade.FeeCategory = "PT"
	r := calculate(t, baseInput([]Event{cash("2026-12-08T09:00:00Z", "1000"), buy}, []Price{priceAt("2026-12-08T23:59:00Z", "110")}))
	assertAmount(t, amount(position(t, r, "BTC").Quantity), "0.99")
	assertAmount(t, amount(r.Trades[0].Holding), "1")
	assertAmount(t, amount(r.Trades[0].FeeValue), "1")
	assertAmount(t, amount(r.Trades[0].PTFeeValue), "1")
	assertAmount(t, r.Trades[0].ClosingPNL, "-1")
	assertAmount(t, r.Trades[0].UnrealizedPNL, "10")
	assertAmount(t, r.Trades[0].TotalPNL, "9")
	assertAmount(t, r.Summary.PNL, "8.9")
}

func TestMiddleMissingPriceDoesNotErasePeriodPNL(t *testing.T) {
	event := Event{ID: "opening", Revision: 1, Type: Opening, OccurredAt: stamp("2026-12-06T09:00:00Z"), Sequence: 1, Opening: []Holding{{Asset: "BTC", Quantity: number("1"), BasisMode: Provided, TotalCost: amount(number("100"))}}}
	in := baseInput([]Event{event}, []Price{priceAt("2026-12-06T09:00:00Z", "100"), priceAt("2026-12-07T00:00:00Z", "100"), priceAt("2026-12-09T00:00:00Z", "130")})
	in.From = stamp("2026-12-07T00:00:00Z")
	in.At = in.To
	r := calculate(t, in)
	assertAmount(t, r.Summary.PNL, "30")
	assertAmount(t, r.Summary.CumulativeRate, "null")
	assertAmount(t, r.Daily[0].PNL, "null")
	assertAmount(t, r.Daily[1].PNL, "null")
	if len(r.Summary.Issues) == 0 {
		t.Fatal("missing rate issues")
	}
}

func TestEngineOwnershipAndConcurrentReplay(t *testing.T) {
	rules := DefaultRules()
	engine, err := New(rules)
	if err != nil {
		t.Fatal(err)
	}
	rules.Assets["BTC"] = AssetRules{0}
	delete(rules.Symbols, "BTC-USDT")
	buy := transaction("buy", "2026-12-08T10:00:00Z", "BUY", "0.5", "100", "50", "0")
	in := baseInput([]Event{cash("2026-12-08T09:00:00Z", "1000"), buy}, []Price{priceAt("2026-12-08T23:59:00Z", "110")})
	before, _ := json.Marshal(in)
	reference, err := engine.Analyze(in)
	if err != nil {
		t.Fatal(err)
	}
	expected, _ := json.Marshal(reference)
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, err := engine.Analyze(in)
			if err != nil {
				t.Error(err)
				return
			}
			b, err := json.Marshal(r)
			if err != nil || string(b) != string(expected) {
				t.Errorf("nondeterministic replay: %v", err)
			}
		}()
	}
	wg.Wait()
	after, _ := json.Marshal(in)
	if string(before) != string(after) {
		t.Fatal("mutated caller input")
	}
	*reference.Positions.Items[0].Mark = number("999")
	if in.Prices[0].Value.String() != "110" {
		t.Fatal("result mark aliases caller input")
	}
}
