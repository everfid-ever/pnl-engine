package pnl

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

func financialCheckpoint(cp Checkpoint) Checkpoint {
	cp.SchemaVersion = CheckpointSchema
	cp.Source = nil
	cp.InputDigest = ""
	cp.EventRecords = 0
	cp.PriceRecords = 0
	cp.PreviousDigest = ""
	cp.Digest = ""
	return cp
}
func assertAppendEqualsReference(t *testing.T, e *Engine, base Input, addedEvents []Event, addedPrices []Price, now time.Time) Projection {
	t.Helper()
	old, err := e.Project(base.Events, base.Prices, base.Now, 1000)
	if err != nil {
		t.Fatal(err)
	}
	seed := roundTripCheckpoint(t, old.Checkpoints[len(old.Checkpoints)-1])
	seed.Source = &CheckpointSource{Version: 1, BaseVersion: 1, Format: AppendCoverageFormat}
	seed.Digest, _, err = CheckpointDigest(seed)
	if err != nil {
		t.Fatal(err)
	}
	events := []Event{}
	prices := []Price{}
	effective, book, err := e.effective(base)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range effective {
		if !v.OccurredAt.Before(seed.AsOf) {
			events = append(events, v)
		}
	}
	for _, group := range book {
		for _, v := range group {
			if v.ObservedAt.After(seed.AsOf) {
				prices = append(prices, v)
			}
		}
	}
	events = append(events, addedEvents...)
	prices = append(prices, addedPrices...)
	got, err := e.AppendProjection(AppendInput{Checkpoint: seed, Events: events, Prices: prices, Now: now, MaxRows: 1000, Version: 2, InputDigest: strings.Repeat("a", 64), EventRecords: len(base.Events) + len(addedEvents), PriceRecords: len(base.Prices) + len(addedPrices)})
	if err != nil {
		t.Fatal(err)
	}
	full, err := e.Project(append(append([]Event{}, base.Events...), addedEvents...), append(append([]Price{}, base.Prices...), addedPrices...), now, 1000)
	if err != nil {
		t.Fatal(err)
	}
	expected := checkpointTail(full, seed.AsOf)
	if !reflect.DeepEqual(got.Assets, expected.Assets) || !reflect.DeepEqual(got.Trades, expected.Trades) {
		t.Fatal("incremental financial rows differ from full reference")
	}
	for _, cp := range got.Checkpoints {
		found := false
		for _, other := range full.Checkpoints {
			if other.AsOf.Equal(cp.AsOf) {
				found = true
				if !reflect.DeepEqual(financialCheckpoint(cp), financialCheckpoint(other)) {
					t.Fatal("exact cumulative state, cursor or links differ", cp.AsOf)
				}
			}
		}
		if !found {
			t.Fatal("unexpected boundary")
		}
	}
	return got
}
func appendFixture(t *testing.T) ([]Event, []Price) {
	t.Helper()
	events := []Event{}
	prices := []Price{}
	for i := 0; i < 100; i++ {
		at := stamp("2026-12-09T09:00:00Z").Add(time.Duration(i) * time.Minute)
		symbol, price, quote := "ETH-USDT", "100", "100"
		if i%4 < 2 {
			symbol, price, quote = "ETH-BTC", "0.005", "0.005"
		}
		side := "BUY"
		if i%2 == 1 {
			side = "SELL"
		}
		events = append(events, Event{ID: "append-" + at.Format("150405"), Revision: 1, Type: TradeEvent, OccurredAt: at, Sequence: 1, Trade: &Trade{Symbol: symbol, Side: side, Quantity: number("1"), Price: number(price), QuoteAmount: number(quote), FeeAsset: "BNB", FeeAmount: number("0.001"), FeeCategory: "PT"}})
		for _, v := range []struct{ asset, value string }{{"ETH", "100"}, {"BTC", "20000"}, {"BNB", "100"}} {
			prices = append(prices, Price{Asset: v.asset, ObservedAt: at, Revision: 1, Value: amount(number(v.value))})
		}
	}
	for _, v := range []struct{ asset, value string }{{"ETH", "160"}, {"BTC", "20000"}, {"BNB", "100"}} {
		prices = append(prices, Price{Asset: v.asset, ObservedAt: stamp("2026-12-09T23:59:00Z"), Revision: 1, Value: amount(number(v.value))})
	}
	return events, prices
}
func TestAppendProjectionDifferential(t *testing.T) {
	e := multiEngine(t, contractRules(t))
	base := multiInput(t)
	events, prices := appendFixture(t)
	t.Run("cross_day_100_trades", func(t *testing.T) {
		p := assertAppendEqualsReference(t, e, base, events, prices, stamp("2026-12-10T12:00:00Z"))
		if len(p.Assets) != 4 || len(p.Trades) != 3 {
			t.Fatal("prefix recalculated")
		}
	})
	t.Run("current_unfinished_day", func(t *testing.T) {
		p := assertAppendEqualsReference(t, e, base, events, prices[:300], base.Now)
		if len(p.Assets)+len(p.Trades) != 0 {
			t.Fatal("invented completed day")
		}
	})
	t.Run("price_only", func(t *testing.T) {
		assertAppendEqualsReference(t, e, base, nil, prices, stamp("2026-12-10T12:00:00Z"))
	})
	t.Run("missing_end_marks", func(t *testing.T) {
		p := assertAppendEqualsReference(t, e, base, events, prices[:300], stamp("2026-12-11T12:00:00Z"))
		if p.Checkpoints[len(p.Checkpoints)-1].Links.Account != nil {
			t.Fatal("unknown return became zero")
		}
	})
	t.Run("event_at_boundary", func(t *testing.T) {
		event := Event{ID: "boundary", Revision: 1, Type: TransferIn, OccurredAt: stamp("2026-12-09T00:00:00Z"), Sequence: 1, Transfer: &Holding{Asset: "USDT", Quantity: number("1"), BasisMode: Provided, TotalCost: amount(number("1"))}}
		assertAppendEqualsReference(t, e, base, []Event{event}, nil, stamp("2026-12-10T12:00:00Z"))
	})
}
func TestAppendProjectionExactFractionAndRejection(t *testing.T) {
	rules := contractRules(t)
	rules.TradeAllocation.WeightsByBase["ETH"] = map[string]int64{"ETH-BTC": 1, "ETH-USDT": 2}
	e := multiEngine(t, rules)
	base := multiInput(t)
	base.Events = []Event{{ID: "tiny", Revision: 1, Type: Opening, OccurredAt: stamp("2026-12-08T09:00:00Z"), Sequence: 1, Opening: []Holding{{Asset: "ETH", Quantity: number("0.00000003"), BasisMode: Provided, TotalCost: amount(number("1"))}}}}
	event := Event{ID: "tiny-more", Revision: 1, Type: TransferIn, OccurredAt: stamp("2026-12-09T09:00:00Z"), Sequence: 1, Transfer: &Holding{Asset: "ETH", Quantity: number("0.00000003"), BasisMode: Provided, TotalCost: amount(number("1"))}}
	prices := []Price{{Asset: "ETH", ObservedAt: event.OccurredAt, Revision: 1, Value: amount(number("100"))}}
	p := assertAppendEqualsReference(t, e, base, []Event{event}, prices, stamp("2026-12-10T12:00:00Z"))
	long := false
	for _, v := range p.Trades {
		if len(v.State.AllocatedFlows.InValue) > 70 {
			long = true
		}
	}
	if !long {
		t.Fatal("precision fixture did not exercise recurring decimal")
	}
	old, err := e.Project(base.Events, base.Prices, base.Now, 100)
	if err != nil {
		t.Fatal(err)
	}
	seed := old.Checkpoints[len(old.Checkpoints)-1]
	seed.Source = &CheckpointSource{Version: 1, BaseVersion: 1, Format: AppendCoverageFormat}
	seed.Digest, _, err = CheckpointDigest(seed)
	if err != nil {
		t.Fatal(err)
	}
	in := AppendInput{Checkpoint: seed, Events: []Event{event}, Prices: prices, Now: stamp("2026-12-10T12:00:00Z"), MaxRows: 100, Version: 2, InputDigest: strings.Repeat("a", 64), EventRecords: 2, PriceRecords: len(base.Prices) + 1}
	for name, mutate := range map[string]func(*AppendInput){"missing_source": func(v *AppendInput) { v.Checkpoint.Source = nil }, "stale_counts": func(v *AppendInput) { v.EventRecords = 0 }, "bad_root": func(v *AppendInput) { v.InputDigest = "bad" }, "before_boundary": func(v *AppendInput) {
		v.Events = append([]Event{}, v.Events...)
		v.Events[0].OccurredAt = seed.AsOf.Add(-time.Second)
	}, "checksum": func(v *AppendInput) { v.Checkpoint.Digest = "bad" }, "no_funding": func(v *AppendInput) {
		out := event
		out.Type = TransferOut
		h := *event.Transfer
		h.Quantity = number("1")
		out.Transfer = &h
		v.Events = []Event{out}
	}} {
		t.Run(name, func(t *testing.T) {
			copy := in
			mutate(&copy)
			if _, err := e.AppendProjection(copy); err == nil {
				t.Fatal("invalid append accepted")
			}
		})
	}
}
