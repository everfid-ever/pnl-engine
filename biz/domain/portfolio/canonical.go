package portfolio

import (
	"crypto/sha256"
	"encoding/json"
	"sort"
	"strconv"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
)

const canonicalFormat = "pnl-input-v1"

// VerifyInputHashes detects damaged stored input without involving a calculator.
// IPortfolioRepository returns normalized records, including sorted holdings/default fees.
func VerifyInputHashes(snapshot Snapshot) bool {
	for _, row := range snapshot.Events {
		b, err := canonicalEvent(snapshot.Account.ID, row.Event)
		if err != nil || sha256.Sum256(b) != row.ContentHash {
			return false
		}
	}
	for _, row := range snapshot.Prices {
		b, err := canonicalPrice(snapshot.Account.ID, row.Price)
		if err != nil || sha256.Sum256(b) != row.ContentHash {
			return false
		}
	}
	return true
}

type canonicalHolding struct {
	Asset    string    `json:"asset"`
	Quantity string    `json:"quantity"`
	Basis    pnl.Basis `json:"basis_mode"`
	Cost     *string   `json:"total_cost_usdt,omitempty"`
}

func holdingValue(h pnl.Holding) canonicalHolding {
	v := canonicalHolding{Asset: h.Asset, Quantity: h.Quantity.String(), Basis: h.BasisMode}
	if h.TotalCost != nil {
		s := h.TotalCost.String()
		v.Cost = &s
	}
	return v
}
func cloneHolding(h pnl.Holding) pnl.Holding {
	if h.TotalCost != nil {
		d := *h.TotalCost
		h.TotalCost = &d
	}
	return h
}

func (s *PortfolioDomain) normalizeEvent(id string, event pnl.Event, now time.Time) (EventRecord, error) {
	if err := s.engine.ValidateEvent(event, now); err != nil {
		return EventRecord{}, classify(err)
	}
	e := event
	e.OccurredAt = e.OccurredAt.UTC().Round(0)
	e.Opening = make([]pnl.Holding, len(event.Opening))
	for i, h := range event.Opening {
		e.Opening[i] = cloneHolding(h)
	}
	sort.Slice(e.Opening, func(i, j int) bool { return e.Opening[i].Asset < e.Opening[j].Asset })
	if event.Transfer != nil {
		h := cloneHolding(*event.Transfer)
		e.Transfer = &h
	}
	if event.Trade != nil {
		t := *event.Trade
		if t.FeeCategory == "" {
			t.FeeCategory = "STANDARD"
		}
		e.Trade = &t
	}
	data, err := canonicalEvent(id, e)
	if err != nil {
		return EventRecord{}, classify(err)
	}
	return EventRecord{Event: e, ContentHash: sha256.Sum256(data)}, nil
}
func canonicalEvent(id string, e pnl.Event) ([]byte, error) {
	var payload any
	switch e.Type {
	case pnl.Opening:
		h := make([]canonicalHolding, len(e.Opening))
		for i, v := range e.Opening {
			h[i] = holdingValue(v)
		}
		payload = struct {
			Holdings []canonicalHolding `json:"holdings"`
		}{h}
	case pnl.TransferIn, pnl.TransferOut:
		payload = holdingValue(*e.Transfer)
	case pnl.TradeEvent:
		t := e.Trade
		payload = struct {
			Symbol   string `json:"symbol"`
			Side     string `json:"side"`
			Quantity string `json:"quantity"`
			Price    string `json:"price"`
			Quote    string `json:"quote_amount"`
			FeeAsset string `json:"fee_asset"`
			Fee      string `json:"fee_amount"`
			Category string `json:"fee_category"`
		}{t.Symbol, t.Side, t.Quantity.String(), t.Price.String(), t.QuoteAmount.String(), t.FeeAsset, t.FeeAmount.String(), t.FeeCategory}
	}
	at, sequence := "", ""
	if e.Type != pnl.Void {
		at = e.OccurredAt.Format(time.RFC3339Nano)
		sequence = strconv.FormatUint(e.Sequence, 10)
	}
	return json.Marshal(struct {
		Format   string        `json:"format"`
		Kind     string        `json:"kind"`
		Account  string        `json:"account_id"`
		ID       string        `json:"event_id"`
		Revision uint32        `json:"revision"`
		Type     pnl.EventType `json:"type"`
		At       string        `json:"occurred_at,omitempty"`
		Sequence string        `json:"sequence,omitempty"`
		Payload  any           `json:"payload,omitempty"`
	}{canonicalFormat, "event", id, e.ID, e.Revision, e.Type, at, sequence, payload})
}
func (s *PortfolioDomain) normalizePrice(id string, price pnl.Price, now time.Time) (PriceRecord, error) {
	if err := s.engine.ValidatePrice(price, now); err != nil {
		return PriceRecord{}, classify(err)
	}
	p := price
	p.ObservedAt = p.ObservedAt.UTC().Round(0)
	if p.Value != nil {
		d := *p.Value
		p.Value = &d
	}
	data, err := canonicalPrice(id, p)
	if err != nil {
		return PriceRecord{}, classify(err)
	}
	return PriceRecord{Price: p, ContentHash: sha256.Sum256(data)}, nil
}
func canonicalPrice(id string, p pnl.Price) ([]byte, error) {
	var value *string
	if p.Value != nil {
		v := p.Value.String()
		value = &v
	}
	return json.Marshal(struct {
		Format   string  `json:"format"`
		Kind     string  `json:"kind"`
		Account  string  `json:"account_id"`
		Asset    string  `json:"asset"`
		At       string  `json:"observed_at"`
		Revision uint32  `json:"revision"`
		Voided   bool    `json:"voided"`
		Value    *string `json:"price_usdt,omitempty"`
	}{canonicalFormat, "price", id, p.Asset, p.ObservedAt.Format(time.RFC3339Nano), p.Revision, p.Voided, value})
}
