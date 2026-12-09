package pnl

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestProjectionAcceptsPricesBeforeEvents(t *testing.T) {
	e, _ := New(DefaultRules())
	now := stamp("2026-12-09T12:00:00Z")
	p, err := e.Project(nil, []Price{priceAt("2026-12-08T10:00:00Z", "100")}, now, 10)
	if err != nil {
		t.Fatal(err)
	}
	if p.From != nil || len(p.Assets) != 0 || len(p.Trades) != 0 || !p.Through.Equal(day(now)) {
		t.Fatal("invented a history for a price-only account")
	}
	bad := priceAt("2026-12-10T00:00:00Z", "100")
	if _, err := e.Project(nil, []Price{bad}, now, 10); err == nil {
		t.Fatal("price-only validation was skipped")
	}
}

func TestProjectionCumulativeStateAndDailyAmounts(t *testing.T) {
	e, _ := New(DefaultRules())
	buy := testBuy()
	buy.Trade.FeeAmount = number("1")
	buy.Trade.FeeCategory = "PT"
	input := funded(buy)
	input.Prices = append(input.Prices, priceAt("2026-12-08T10:00:00Z", "90"))
	p, err := e.Project(input.Events, input.Prices, input.Now, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Assets) != 6 || len(p.Trades) != 4 {
		t.Fatalf("unexpected result rows %d/%d", len(p.Assets), len(p.Trades))
	}
	for _, r := range p.Assets {
		if r.AsOf.Equal(input.To) && r.Asset == "BTC" {
			assertAmount(t, r.DailyPNL, "110")
			if r.State.Value == nil || *r.State.Value != "110" {
				t.Fatal("wrong market value state")
			}
		}
		if r.AsOf.Equal(*p.From) && r.DailyPNL != nil {
			t.Fatal("initial boundary invented previous-day pnl")
		}
	}
	for _, r := range p.Trades {
		if r.AsOf.Equal(input.To) && r.Base == "BTC" {
			s := r.State
			if s.BuyQuoteValue != "100" || s.BuyBaseValue == nil || *s.BuyBaseValue != "90" || s.FeeValue != "1" || s.PTFeeValue != "1" || s.BuyQuantity != "1" {
				t.Fatalf("wrong raw cumulative state: %+v", s)
			}
		}
	}
	if _, err := e.Project(input.Events, input.Prices, input.Now, 9); err == nil {
		t.Fatal("projection row budget not enforced")
	}
}

func TestProjectionPreservesSubDisplayPrecision(t *testing.T) {
	e, _ := New(DefaultRules())
	opening := Event{ID: "tiny", Revision: 1, Type: Opening, OccurredAt: stamp("2026-12-08T09:00:00Z"), Sequence: 1, Opening: []Holding{{Asset: "BTC", Quantity: number("0.00000001"), BasisMode: Provided, TotalCost: amount(Decimal{})}}}
	prices := []Price{priceAt("2026-12-08T09:00:00Z", "0.000000000000000001"), priceAt("2026-12-09T00:00:00Z", "0.000000000000000001")}
	p, err := e.Project([]Event{opening}, prices, stamp("2026-12-09T12:00:00Z"), 10)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range p.Assets {
		if r.Asset == "BTC" && r.AsOf.Equal(p.Through) {
			want := "0.00000000000000000000000001"
			if r.State.Value == nil || *r.State.Value != want || r.State.InValue != want {
				t.Fatalf("state was display-rounded: %+v", r.State)
			}
			b, err := json.Marshal(r.State)
			if err != nil {
				t.Fatal(err)
			}
			var roundtrip AssetState
			if err := json.Unmarshal(b, &roundtrip); err != nil {
				t.Fatal(err)
			}
			if *roundtrip.Value != want || roundtrip.InValue != want {
				t.Fatal("state JSON lost precision")
			}
		}
	}
}

func TestProjectionValidatesTodayAndRemovesVoidedHistory(t *testing.T) {
	e, _ := New(DefaultRules())
	now := stamp("2026-12-09T12:00:00Z")
	cashEvent := cash("2026-12-09T09:00:00Z", "100")
	p, err := e.Project([]Event{cashEvent}, nil, now, 5)
	if err != nil {
		t.Fatal(err)
	}
	if p.From == nil || !p.From.Equal(day(now)) || len(p.Assets) != 3 {
		t.Fatal("today's first event rejected")
	}
	for _, r := range p.Assets {
		assertAmount(t, amount(r.Quantity), "0")
	}
	bad := transaction("sell", "2026-12-09T10:00:00Z", "SELL", "1", "100", "100", "0")
	if _, err := e.Project([]Event{cashEvent, bad}, nil, now, 5); err == nil {
		t.Fatal("current-day insolvency was not checked")
	}
	p, err = e.Project([]Event{cashEvent, {ID: "cash", Revision: 2, Type: Void}}, nil, now, 5)
	if err != nil {
		t.Fatal(err)
	}
	if p.From != nil || len(p.Assets) > 0 || len(p.Trades) > 0 {
		t.Fatal("old projection survived an empty effective history")
	}
	ancient := cash("1000-01-01T00:00:00Z", "100")
	_, err = e.Project([]Event{ancient}, nil, now, 10)
	var core *Error
	if !errors.As(err, &core) || core.Reason != "PROJECTION_ROWS" {
		t.Fatal("unbounded history was not rejected before allocation", err)
	}
}
