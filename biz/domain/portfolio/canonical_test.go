package portfolio

import (
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
)

func TestCanonicalV1IndependentBytesAndHashes(t *testing.T) {
	s, err := New(newMemory(), pnl.DefaultRules(), DefaultLimits(), fixedNow)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "testdata", "canonical", "v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Format string                                     `json:"format"`
		Cases  []struct{ Name, Canonical, SHA256 string } `json:"cases"`
	}
	if err := json.Unmarshal(b, &fixture); err != nil {
		t.Fatal(err)
	}
	opening := pnl.Event{ID: "opening", Revision: 1, Type: pnl.Opening, OccurredAt: at("2026-12-08T09:00:00.000000Z").In(time.FixedZone("zero", 0)), Sequence: 7, Opening: []pnl.Holding{{Asset: "USDT", Quantity: dec("101.000"), BasisMode: pnl.Provided, TotalCost: ptr(dec("101"))}, {Asset: "BTC", Quantity: dec("0.5000"), BasisMode: pnl.Provided, TotalCost: ptr(dec("50.000"))}}}
	trade := eventsG()[1]
	trade.ID = "buy"
	trade.Sequence = 2
	events := map[string]pnl.Event{"opening": opening, "trade": trade, "transfer": {ID: "transfer", Revision: 1, Type: pnl.TransferOut, OccurredAt: at("2026-12-08T11:00:00Z"), Sequence: 1, Transfer: &pnl.Holding{Asset: "BTC", Quantity: dec("0.25000"), BasisMode: pnl.RebaseAtMark}}, "void": {ID: "buy", Revision: 2, Type: pnl.Void}}
	for _, item := range fixture.Cases {
		t.Run(item.Name, func(t *testing.T) {
			var actual []byte
			var hash [32]byte
			if event, ok := events[item.Name]; ok {
				record, err := s.normalizeEvent("demo", event, fixedNow())
				if err != nil {
					t.Fatal(err)
				}
				actual, err = canonicalEvent("demo", record.Event)
				if err != nil {
					t.Fatal(err)
				}
				hash = record.ContentHash
			} else {
				p := pricesG()[0]
				p.Value = ptr(dec("100.0000"))
				if item.Name == "price-void" {
					p.Revision = 2
					p.Voided = true
					p.Value = nil
				}
				record, err := s.normalizePrice("demo", p, fixedNow())
				if err != nil {
					t.Fatal(err)
				}
				actual, err = canonicalPrice("demo", record.Price)
				if err != nil {
					t.Fatal(err)
				}
				hash = record.ContentHash
			}
			if string(actual) != item.Canonical || hex.EncodeToString(hash[:]) != item.SHA256 {
				t.Fatalf("canonical contract changed:\n%s\n%x", actual, hash)
			}
		})
	}
	if opening.Opening[0].Asset != "USDT" {
		t.Fatal("normalization sorted caller input in place")
	}
}

func TestPayloadOrderDefaultsAndAccountScope(t *testing.T) {
	s, _ := New(newMemory(), pnl.DefaultRules(), DefaultLimits(), fixedNow)
	a, b := eventsG()[1], eventsG()[1]
	left := []byte(`{"symbol":"BTC-USDT","side":"BUY","quantity":"1.000","price":"100","quote_amount":"100.00","fee_asset":"USDT","fee_amount":"1"}`)
	right := []byte(`{"fee_category":"STANDARD","fee_amount":"1.0","fee_asset":"USDT","quote_amount":"100","price":"100.000","quantity":"1","side":"BUY","symbol":"BTC-USDT"}`)
	if err := json.Unmarshal(left, a.Trade); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(right, b.Trade); err != nil {
		t.Fatal(err)
	}
	one, err := s.normalizeEvent("demo", a, fixedNow())
	if err != nil {
		t.Fatal(err)
	}
	two, err := s.normalizeEvent("demo", b, fixedNow().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if one.ContentHash != two.ContentHash {
		t.Fatal("JSON order, defaults or decimal zeros changed content")
	}
	other, err := s.normalizeEvent("other", a, fixedNow())
	if err != nil {
		t.Fatal(err)
	}
	if one.ContentHash == other.ContentHash {
		t.Fatal("account ID missing from identity")
	}
}
