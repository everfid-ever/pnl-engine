package pnl

// valueTrade values each dependency at the event timestamp. Base market marks
// are diagnostics; they cannot substitute for a missing quote or fee price.
func (e *Engine) valueTrade(t Trade, event Event, book priceBook) (valuedTrade, error) {
	s := e.rules.Symbols[t.Symbol]
	v := valuedTrade{at: event.OccurredAt, trade: t, asset: s.Base, issues: []Issue{}}
	m := new(arithmetic)
	quote, _, status := book.lookup(s.Quote, event.OccurredAt, e.age(false))
	if status != "COMPLETE" {
		return valuedTrade{}, invalid("MISSING_HISTORICAL_PRICE", event.ID, s.Quote)
	}
	v.quoteValue = m.mul(t.QuoteAmount, *quote)
	if t.FeeAmount.Sign() != 0 {
		feePrice := quote
		if t.FeeAsset == s.Base {
			feePrice = amount(m.mul(t.Price, *quote))
		} else if t.FeeAsset != s.Quote {
			feePrice, _, status = book.lookup(t.FeeAsset, event.OccurredAt, e.age(false))
			if status != "COMPLETE" {
				return valuedTrade{}, invalid("MISSING_HISTORICAL_PRICE", event.ID, t.FeeAsset)
			}
		}
		v.feeValue = m.mul(t.FeeAmount, *feePrice)
	}
	base, _, status := book.lookup(s.Base, event.OccurredAt, e.age(false))
	if status == "COMPLETE" {
		v.baseValue = amount(m.mul(t.Quantity, *base))
	} else {
		v.issues = append(v.issues, Issue{s.Base, event.OccurredAt, status})
	}
	return v, m.err
}
