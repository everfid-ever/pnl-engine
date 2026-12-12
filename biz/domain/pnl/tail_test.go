package pnl

import (
	"reflect"
	"strings"
	"testing"
)

func TestHistoricalTailContinuationMatchesFullReference(t *testing.T) {
	for _, kind := range []string{"void", "fee_asset", "symbol", "sequence", "price_revision", "diagnostic_withdrawal"} {
		t.Run(kind, func(t *testing.T) {
			e := multiEngine(t, contractRules(t))
			base := multiInput(t)
			old, err := e.Project(base.Events, base.Prices, base.Now, 1000)
			if err != nil {
				t.Fatal(err)
			}
			seed := roundTripCheckpoint(t, old.Checkpoints[1])
			seed.SchemaVersion = AppendCheckpointSchema
			seed.Source = &CheckpointSource{Version: 2, BaseVersion: 2, Format: AppendCoverageFormat}
			seed.InputDigest = strings.Repeat("b", 64)
			seed.Digest, _, err = CheckpointDigest(seed)
			if err != nil {
				t.Fatal(err)
			}
			candidate := base
			candidate.Events = append([]Event{}, base.Events...)
			candidate.Prices = append([]Price{}, base.Prices...)
			if kind == "price_revision" || kind == "diagnostic_withdrawal" {
				p := Price{Asset: "BTC", ObservedAt: stamp("2026-12-08T11:00:00Z"), Revision: 2, Value: amount(number("21000"))}
				if kind == "diagnostic_withdrawal" {
					p.Asset = "ETH"
					p.Value = nil
					p.Voided = true
				}
				candidate.Prices = append(candidate.Prices, p)
			} else {
				var changed Event
				for _, v := range base.Events {
					if v.ID == "btc-buy" {
						changed = v
					}
				}
				changed.Revision = 2
				if kind == "void" {
					changed = Event{ID: changed.ID, Revision: 2, Type: Void}
				} else {
					tr := *changed.Trade
					changed.Trade = &tr
					switch kind {
					case "fee_asset":
						tr.FeeAsset = "ETH"
						tr.FeeAmount = number("0.01")
					case "symbol":
						tr.Symbol = "ETH-USDT"
						tr.Price = number("130")
						tr.QuoteAmount = number("130")
					case "sequence":
						changed.Sequence = 99
					}
				}
				candidate.Events = append(candidate.Events, changed)
			}
			ordered, book, err := e.effective(candidate)
			if err != nil {
				t.Fatal(err)
			}
			events := []Event{}
			prices := []Price{}
			for _, v := range ordered {
				if !v.OccurredAt.Before(seed.AsOf) {
					events = append(events, v)
				}
			}
			for _, list := range book {
				for _, v := range list {
					if v.ObservedAt.After(seed.AsOf) {
						prices = append(prices, v)
					}
				}
			}
			got, err := e.AppendProjection(AppendInput{Checkpoint: seed, Events: events, Prices: prices, Now: base.Now, MaxRows: 1000, InputDigest: strings.Repeat("a", 64), PublishedVersion: 10, Version: 11, EventRecords: len(candidate.Events), PriceRecords: len(candidate.Prices)})
			if err != nil {
				t.Fatal(err)
			}
			full, err := e.Project(candidate.Events, candidate.Prices, base.Now, 1000)
			if err != nil {
				t.Fatal(err)
			}
			expected := checkpointTail(full, seed.AsOf)
			if !reflect.DeepEqual(got.Assets, expected.Assets) || !reflect.DeepEqual(got.Trades, expected.Trades) {
				t.Fatal("historical exact financial state differs")
			}
			for _, cp := range got.Checkpoints {
				found := false
				for _, v := range full.Checkpoints {
					if v.AsOf.Equal(cp.AsOf) {
						found = true
						if !reflect.DeepEqual(financialCheckpoint(cp), financialCheckpoint(v)) {
							t.Fatal("historical cumulative/link/price/cursor differs")
						}
					}
				}
				if !found {
					t.Fatal("unexpected historical boundary")
				}
			}
		})
	}
}
