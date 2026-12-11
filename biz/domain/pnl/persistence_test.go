package pnl

import (
	"encoding/json"
	"testing"
)

func TestSchema2CumulativeStateAndBoundaryDifferences(t *testing.T) {
	e := multiEngine(t, contractRules(t))
	in := multiInput(t)
	p, err := e.Project(in.Events, in.Prices, in.Now, 21)
	if err != nil {
		t.Fatal(err)
	}
	digest, err := RulesDigest(contractRules(t))
	if err != nil {
		t.Fatal(err)
	}
	if p.SchemaVersion != 2 || p.RulesDigest != digest || len(p.Assets) != 12 || len(p.Trades) != 9 {
		t.Fatal("incorrect schema/boundaries", p.SchemaVersion, len(p.Assets), len(p.Trades))
	}
	for _, r := range p.Assets {
		if r.State.SchemaVersion != 2 || r.State.RulesDigest != digest {
			t.Fatal("asset identity missing")
		}
		if r.AsOf.Equal(in.To) && r.Asset == "ETH" {
			s := r.State
			if s.Quantity != "4.5" || s.InAmount != "6" || s.InValue != "650" || s.OutAmount != "1" || s.OutValue != "140" {
				t.Fatal(s)
			}
			assertAmount(t, r.DailyPNL, "210")
		}
	}
	var start, end TradeState
	for _, r := range p.Trades {
		if r.State.SchemaVersion != 2 || r.State.RulesDigest != digest || r.State.AllocatedFlows == nil || r.State.AllocationPolicy != FixedWeightV1 {
			t.Fatal("trade identity missing")
		}
		if r.Symbol == "ETH-BTC" {
			if r.AsOf.Equal(in.From) {
				start = r.State
			}
			if r.AsOf.Equal(in.To) {
				end = r.State
			}
		}
	}
	if start.AllocatedFlows.InQuantity != "1" || start.AllocatedFlows.InValue != "102.5" {
		t.Fatal("pre-period declared opening cost was lost", start)
	}
	f := end.AllocatedFlows
	if f.InQuantity != "1.5" || f.InValue != "162.5" || f.OutQuantity != "0.25" || f.OutValue != "35" {
		t.Fatal("allocated flows duplicated or pooled", f)
	}
	if end.BuyQuantity != "1" || end.BuyQuoteAmount != "0.0065" || end.BuyQuoteValue != "130" || end.BuyBaseValue == nil || *end.BuyBaseValue != "125" || end.SellQuantity != "0.5" || end.SellQuoteAmount != "0.00375" || end.SellQuoteValue != "75" || end.FeeValue != "1" || end.PTFeeValue != "1" || end.Fees["BNB"] != "0.01" {
		t.Fatal("raw trade state contaminated by allocated flows", end)
	}
	if _, err = e.Project(in.Events, in.Prices, in.Now, 20); err == nil {
		t.Fatal("schema2 result limit bypassed")
	}
	// Query uses actual opening quantity/market value, not cumulative declared cost.
	report := multiReport(t, e, in)
	assertAmount(t, symbolRow(t, report, "ETH-BTC").BuyValue, "290")
}

func TestSchema2KeepsFullPrecisionAndPriceOnlyIdentity(t *testing.T) {
	r := contractRules(t)
	r.TradeAllocation.WeightsByBase["ETH"] = map[string]int64{"ETH-BTC": 1, "ETH-USDT": 2}
	e := multiEngine(t, r)
	in := multiInput(t)
	in.Events = []Event{{ID: "tiny", Revision: 1, Type: Opening, OccurredAt: stamp("2026-12-08T09:00:00Z"), Sequence: 1, Opening: []Holding{{Asset: "ETH", Quantity: number("0.00000003"), BasisMode: Provided, TotalCost: amount(number("1"))}}}}
	p, err := e.Project(in.Events, in.Prices, in.Now, 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range p.Trades {
		if row.Symbol == "ETH-BTC" && row.AsOf.Equal(in.To) {
			v := row.State.AllocatedFlows.InValue
			if len(v) < 70 {
				t.Fatal("exact allocation state rounded", v)
			}
			b, err := json.Marshal(row.State)
			if err != nil {
				t.Fatal(err)
			}
			var copy TradeState
			if json.Unmarshal(b, &copy) != nil || copy.AllocatedFlows.InValue != v {
				t.Fatal("state precision lost")
			}
		}
	}
	empty, err := e.Project(nil, in.Prices, in.Now, 100)
	if err != nil || empty.RulesDigest == "" || empty.SchemaVersion != 2 || empty.From != nil || len(empty.Assets)+len(empty.Trades) != 0 {
		t.Fatal("price-only publication lost rule identity", err)
	}
}
