package pnl

import (
	"sort"
	"time"
)

type flow struct {
	at                          time.Time
	asset                       string
	quantity, market, statistic Decimal
	in                          bool
}
type valuedTrade struct {
	at         time.Time
	trade      Trade
	asset      string
	feeValue   Decimal
	quoteValue Decimal
	baseValue  *Decimal
	issues     []Issue
}
type history struct {
	snapshots map[time.Time]map[string]Decimal
	flows     []flow
	trades    []valuedTrade
}

func (e *Engine) replay(events []Event, book priceBook, cutoffs []time.Time) (history, error) {
	return e.replayFrom(events, book, cutoffs, nil)
}

// replayFrom restores real wallet balances; statistics are restored separately.
func (e *Engine) replayFrom(events []Event, book priceBook, cutoffs []time.Time, initial map[string]Decimal) (history, error) {
	h := history{snapshots: make(map[time.Time]map[string]Decimal)}
	balances := make(map[string]Decimal, len(initial))
	for asset, q := range initial {
		balances[asset] = q
	}
	sort.Slice(cutoffs, func(i, j int) bool { return cutoffs[i].Before(cutoffs[j]) })
	apply := func(event Event) error {
		m := new(arithmetic)
		delta := make(map[string]Decimal)
		move := func(asset string, value Decimal) { delta[asset] = m.add(delta[asset], value) }
		addFlow := func(holding Holding, in bool) error {
			mark, _, status := book.lookup(holding.Asset, event.OccurredAt, e.age(false))
			if status != "COMPLETE" {
				return invalid("MISSING_HISTORICAL_PRICE", event.ID, holding.Asset)
			}
			market := m.mul(holding.Quantity, *mark)
			stat := market
			if holding.TotalCost != nil {
				stat = *holding.TotalCost
			}
			h.flows = append(h.flows, flow{event.OccurredAt, holding.Asset, holding.Quantity, market, stat, in})
			q := holding.Quantity
			if !in {
				q = m.sub(Decimal{}, q)
			}
			move(holding.Asset, q)
			return nil
		}
		switch event.Type {
		case Opening:
			for _, holding := range event.Opening {
				if err := addFlow(holding, true); err != nil {
					return err
				}
			}
		case TransferIn, TransferOut:
			if err := addFlow(*event.Transfer, event.Type == TransferIn); err != nil {
				return err
			}
		case TradeEvent:
			t := *event.Trade
			s := e.rules.Symbols[t.Symbol]
			q, g := t.Quantity, t.QuoteAmount
			if t.Side == "BUY" {
				move(s.Base, q)
				move(s.Quote, m.sub(Decimal{}, g))
			} else {
				move(s.Base, m.sub(Decimal{}, q))
				move(s.Quote, g)
			}
			move(t.FeeAsset, m.sub(Decimal{}, t.FeeAmount))
			v := valuedTrade{at: event.OccurredAt, trade: t, asset: s.Base}
			if e.rules.TradeAllocation != nil {
				var err error
				v, err = e.valueTrade(t, event, book)
				if err != nil {
					return err
				}
			} else {
				v.feeValue = t.FeeAmount
				if t.FeeAsset == s.Base {
					v.feeValue = m.mul(t.FeeAmount, t.Price)
				}
			}
			h.trades = append(h.trades, v)
		}
		if m.err != nil {
			return m.err
		}
		for _, asset := range e.assets {
			d, ok := delta[asset]
			if !ok {
				continue
			}
			next := m.add(balances[asset], d)
			if next.Sign() < 0 {
				return invalid("INSUFFICIENT_BALANCE", event.ID, asset)
			}
			balances[asset] = next
		}
		return m.err
	}
	i := 0
	for _, at := range cutoffs {
		for i < len(events) && events[i].OccurredAt.Before(at) {
			if err := apply(events[i]); err != nil {
				return history{}, err
			}
			i++
		}
		copy := make(map[string]Decimal, len(balances))
		for asset, q := range balances {
			copy[asset] = q
		}
		h.snapshots[at.UTC()] = copy
	}
	// A history must remain valid beyond the requested view, too.
	for ; i < len(events); i++ {
		if err := apply(events[i]); err != nil {
			return history{}, err
		}
	}
	return h, nil
}

func (e *Engine) value(balances map[string]Decimal, book priceBook, at time.Time, daily bool) (Valuation, error) {
	v := Valuation{At: at, Equity: amount(Decimal{}), Items: make([]Position, 0, len(e.assets)), Issues: []Issue{}}
	m := new(arithmetic)
	for _, asset := range e.assets {
		q := balances[asset]
		p := Position{Asset: asset, Quantity: q, Value: amount(Decimal{}), Status: "COMPLETE"}
		if q.Sign() != 0 || asset == "USDT" {
			p.Mark, p.MarkAt, p.Status = book.lookup(asset, at, e.age(daily))
			if p.Status == "COMPLETE" {
				p.Value = amount(m.mul(q, *p.Mark))
			} else {
				p.Value = nil
				v.Issues = append(v.Issues, Issue{asset, at, p.Status})
			}
		}
		v.Equity = m.nullableSum(v.Equity, p.Value)
		v.Items = append(v.Items, p)
	}
	return v, m.err
}
