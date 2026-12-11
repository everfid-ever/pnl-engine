package pnl

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"time"
)

// effective validates immutable history, then selects latest BEFORE removing voids.
func (e *Engine) effective(input Input) ([]Event, map[string][]Price, error) {
	events := make(map[string]map[uint32]Event)
	for _, event := range input.Events {
		if err := e.ValidateEvent(event, input.Now); err != nil {
			return nil, nil, err
		}
		if event.Type == TradeEvent && event.Trade.FeeCategory == "" {
			t := *event.Trade
			t.FeeCategory = "STANDARD"
			event.Trade = &t
		}
		if events[event.ID] == nil {
			events[event.ID] = make(map[uint32]Event)
		}
		if old, ok := events[event.ID][event.Revision]; ok && !sameInput(old, event) {
			return nil, nil, invalid("INPUT_CONFLICT", event.ID, "")
		}
		events[event.ID][event.Revision] = event
	}
	ordered := make([]Event, 0, len(events))
	for id, history := range events {
		if err := continuous(history); err != nil {
			return nil, nil, invalid("REVISION_CONFLICT", id, "")
		}
		first := history[1]
		if first.Type == Void {
			return nil, nil, invalid("REVISION_CONFLICT", id, "type")
		}
		latest := history[uint32(len(history))]
		if latest.Type != Void {
			ordered = append(ordered, latest)
		}
	}
	sort.Slice(ordered, func(i, j int) bool {
		if ordered[i].OccurredAt.Equal(ordered[j].OccurredAt) {
			return ordered[i].Sequence < ordered[j].Sequence
		}
		return ordered[i].OccurredAt.Before(ordered[j].OccurredAt)
	})
	for i, event := range ordered {
		if event.Type == Opening && i != 0 {
			return nil, nil, invalid("INVALID_OPENING", event.ID, "")
		}
		if i > 0 && event.OccurredAt.Equal(ordered[i-1].OccurredAt) && event.Sequence == ordered[i-1].Sequence {
			return nil, nil, invalid("AMBIGUOUS_EVENT_ORDER", event.ID, "sequence")
		}
	}
	type priceKey struct {
		asset string
		at    time.Time
	}
	histories := make(map[priceKey]map[uint32]Price)
	for _, price := range input.Prices {
		if err := e.ValidatePrice(price, input.Now); err != nil {
			return nil, nil, err
		}
		key := priceKey{price.Asset, price.ObservedAt.UTC()}
		if histories[key] == nil {
			histories[key] = make(map[uint32]Price)
		}
		if old, ok := histories[key][price.Revision]; ok && !sameInput(old, price) {
			return nil, nil, invalid("INPUT_CONFLICT", "", price.Asset)
		}
		histories[key][price.Revision] = price
	}
	book := make(map[string][]Price)
	for key, history := range histories {
		if err := continuous(history); err != nil || history[1].Voided {
			return nil, nil, invalid("REVISION_CONFLICT", "", key.asset)
		}
		latest := history[uint32(len(history))]
		if !latest.Voided {
			book[key.asset] = append(book[key.asset], latest)
		}
	}
	for asset := range book {
		sort.Slice(book[asset], func(i, j int) bool { return book[asset][i].ObservedAt.Before(book[asset][j].ObservedAt) })
	}
	return ordered, book, nil
}

func continuous[T any](history map[uint32]T) error {
	// Iterating physical record count avoids looping to an attacker-supplied revision.
	for i := 1; i <= len(history); i++ {
		if _, ok := history[uint32(i)]; !ok {
			return fmt.Errorf("non-contiguous revisions")
		}
	}
	return nil
}
func sameInput(a, b any) bool {
	x, err := json.Marshal(a)
	if err != nil {
		return false
	}
	y, err := json.Marshal(b)
	return err == nil && bytes.Equal(x, y)
}

func (e *Engine) validateHolding(h Holding, id string) error {
	a, ok := e.rules.Assets[h.Asset]
	if !ok {
		return invalid("UNSUPPORTED_ASSET", id, h.Asset)
	}
	if h.Quantity.Sign() <= 0 || !businessNumber(h.Quantity, a.QuantityScale) {
		return invalid("PRECISION_EXCEEDED", id, "quantity")
	}
	if h.BasisMode != Provided && h.BasisMode != RebaseAtMark {
		return invalid("INVALID_BASIS", id, "basis_mode")
	}
	if (h.BasisMode == Provided && (h.TotalCost == nil || h.TotalCost.Sign() < 0 || !businessNumber(*h.TotalCost, 18))) || (h.BasisMode == RebaseAtMark && h.TotalCost != nil) {
		return invalid("INVALID_BASIS", id, "total_cost_usdt")
	}
	if h.Asset == "USDT" && (h.BasisMode != Provided || h.TotalCost == nil || h.TotalCost.Cmp(h.Quantity) != 0) {
		return invalid("INVALID_BASIS", id, "total_cost_usdt")
	}
	return nil
}

// ValidateEvent checks one record's semantics. History/solvency are checked by Project.
func (e *Engine) ValidateEvent(event Event, now time.Time) error {
	if !eventSyntax.MatchString(event.ID) || event.Revision == 0 {
		return invalid("INVALID_EVENT", event.ID, "identity")
	}
	if event.Type == Void {
		if !event.OccurredAt.IsZero() || event.Sequence != 0 || len(event.Opening) > 0 || event.Transfer != nil || event.Trade != nil {
			return invalid("INVALID_EVENT", event.ID, "VOID")
		}
		return nil
	}
	if !validTime(event.OccurredAt, now) || event.Sequence == 0 {
		return invalid("INVALID_EVENT", event.ID, "occurred_at/sequence")
	}
	switch event.Type {
	case Opening:
		if event.Trade != nil || event.Transfer != nil || len(event.Opening) == 0 || len(event.Opening) > 100 {
			return invalid("INVALID_OPENING", event.ID, "")
		}
		seen := make(map[string]bool)
		for _, h := range event.Opening {
			if seen[h.Asset] {
				return invalid("INVALID_OPENING", event.ID, h.Asset)
			}
			seen[h.Asset] = true
			if err := e.validateHolding(h, event.ID); err != nil {
				return err
			}
		}
	case TransferIn, TransferOut:
		if event.Transfer == nil || event.Trade != nil || len(event.Opening) > 0 {
			return invalid("INVALID_EVENT", event.ID, "payload")
		}
		return e.validateHolding(*event.Transfer, event.ID)
	case TradeEvent:
		if event.Trade == nil || event.Transfer != nil || len(event.Opening) > 0 {
			return invalid("INVALID_EVENT", event.ID, "payload")
		}
		t := event.Trade
		s, ok := e.rules.Symbols[t.Symbol]
		if !ok {
			return invalid("UNSUPPORTED_SYMBOL", event.ID, "symbol")
		}
		if t.Side != "BUY" && t.Side != "SELL" {
			return invalid("INVALID_EVENT", event.ID, "side")
		}
		if t.Quantity.Sign() <= 0 || t.Price.Sign() <= 0 || t.QuoteAmount.Sign() <= 0 {
			return invalid("INVALID_EVENT", event.ID, "trade amounts")
		}
		if !businessNumber(t.Quantity, e.rules.Assets[s.Base].QuantityScale) || !businessNumber(t.Price, s.PriceScale) || !businessNumber(t.QuoteAmount, s.SettlementScale) {
			return invalid("PRECISION_EXCEEDED", event.ID, "")
		}
		feeAsset, ok := e.rules.Assets[t.FeeAsset]
		if !ok || (e.rules.TradeAllocation == nil && t.FeeAsset != s.Base && t.FeeAsset != "USDT") || t.FeeAmount.Sign() < 0 || !businessNumber(t.FeeAmount, feeAsset.QuantityScale) || (t.FeeCategory != "" && t.FeeCategory != "STANDARD" && t.FeeCategory != "PT") {
			return invalid("INVALID_FEE", event.ID, "")
		}
		product, err := t.Quantity.Mul(t.Price)
		if err != nil {
			return err
		}
		expected, err := product.Format(s.SettlementScale)
		if err != nil {
			return err
		}
		if expected != t.QuoteAmount.String() {
			return invalid("INVALID_QUOTE_AMOUNT", event.ID, "quote_amount")
		}
	default:
		return invalid("INVALID_EVENT", event.ID, "type")
	}
	return nil
}

// ValidatePrice checks a record without requiring events or a query period.
func (e *Engine) ValidatePrice(price Price, now time.Time) error {
	if _, ok := e.rules.Assets[price.Asset]; !ok || price.Asset == "USDT" {
		return invalid("UNSUPPORTED_ASSET", "", price.Asset)
	}
	if price.Revision == 0 || !validTime(price.ObservedAt, now) {
		return invalid("INVALID_PRICE", "", price.Asset)
	}
	if (price.Voided && price.Value != nil) || (!price.Voided && (price.Value == nil || price.Value.Sign() <= 0 || !businessNumber(*price.Value, 18))) {
		return invalid("INVALID_PRICE", "", price.Asset)
	}
	return nil
}

type priceBook map[string][]Price

func (book priceBook) lookup(asset string, at time.Time, maxAge time.Duration) (*Decimal, *time.Time, string) {
	if asset == "USDT" {
		return amount(one()), nil, "COMPLETE"
	}
	prices := book[asset]
	i := sort.Search(len(prices), func(i int) bool { return prices[i].ObservedAt.After(at) }) - 1
	if i < 0 {
		return nil, nil, "MISSING_PRICE"
	}
	p := prices[i]
	stamp := p.ObservedAt.UTC()
	status := "COMPLETE"
	if at.Sub(p.ObservedAt) > maxAge {
		status = "STALE_PRICE"
	}
	return amount(*p.Value), &stamp, status
}

func businessNumber(d Decimal, scale uint32) bool {
	_, err := ParseDecimal(d.String())
	return err == nil && d.ScaleOK(scale)
}
