package convert

import (
	"github.com/everfid-ever/pnl-engine/biz/application/dto"
	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
)

func (m *mapper) fromHolding(v pnl.Holding) dto.Holding {
	var r dto.Holding
	r.Asset = v.Asset
	r.Quantity = m.amount(v.Quantity)
	r.BasisMode = dto.Basis(v.BasisMode)
	if v.TotalCost != nil {
		var v1 dto.Decimal
		v1 = m.amount(*v.TotalCost)
		r.TotalCost = &v1
	}
	return r
}

func (m *mapper) toHolding(v dto.Holding) pnl.Holding {
	var r pnl.Holding
	r.Asset = v.Asset
	r.Quantity = m.parse(v.Quantity)
	r.BasisMode = pnl.Basis(v.BasisMode)
	if v.TotalCost != nil {
		var v2 pnl.Decimal
		v2 = m.parse(*v.TotalCost)
		r.TotalCost = &v2
	}
	return r
}

func (m *mapper) fromTrade(v pnl.Trade) dto.Trade {
	var r dto.Trade
	r.Symbol = v.Symbol
	r.Side = v.Side
	r.Quantity = m.amount(v.Quantity)
	r.Price = m.amount(v.Price)
	r.QuoteAmount = m.amount(v.QuoteAmount)
	r.FeeAsset = v.FeeAsset
	r.FeeAmount = m.amount(v.FeeAmount)
	r.FeeCategory = v.FeeCategory
	return r
}

func (m *mapper) toTrade(v dto.Trade) pnl.Trade {
	var r pnl.Trade
	r.Symbol = v.Symbol
	r.Side = v.Side
	r.Quantity = m.parse(v.Quantity)
	r.Price = m.parse(v.Price)
	r.QuoteAmount = m.parse(v.QuoteAmount)
	r.FeeAsset = v.FeeAsset
	r.FeeAmount = m.parse(v.FeeAmount)
	r.FeeCategory = v.FeeCategory
	return r
}

func (m *mapper) fromEvent(v pnl.Event) dto.Event {
	var r dto.Event
	r.ID = v.ID
	r.Revision = v.Revision
	r.Type = dto.EventType(v.Type)
	r.OccurredAt = v.OccurredAt
	r.Sequence = v.Sequence
	if v.Opening != nil {
		r.Opening = make([]dto.Holding, len(v.Opening))
		for k3, item3 := range v.Opening {
			var v3 dto.Holding
			v3 = m.fromHolding(item3)
			r.Opening[k3] = v3
		}
	}
	if v.Transfer != nil {
		var v4 dto.Holding
		v4 = m.fromHolding(*v.Transfer)
		r.Transfer = &v4
	}
	if v.Trade != nil {
		var v5 dto.Trade
		v5 = m.fromTrade(*v.Trade)
		r.Trade = &v5
	}
	return r
}

func ToEvent(v dto.Event) (pnl.Event, error) { m := new(mapper); r := m.toEvent(v); return r, m.err }

func (m *mapper) toEvent(v dto.Event) pnl.Event {
	var r pnl.Event
	r.ID = v.ID
	r.Revision = v.Revision
	r.Type = pnl.EventType(v.Type)
	r.OccurredAt = v.OccurredAt
	r.Sequence = v.Sequence
	if v.Opening != nil {
		r.Opening = make([]pnl.Holding, len(v.Opening))
		for k6, item6 := range v.Opening {
			var v6 pnl.Holding
			v6 = m.toHolding(item6)
			r.Opening[k6] = v6
		}
	}
	if v.Transfer != nil {
		var v7 pnl.Holding
		v7 = m.toHolding(*v.Transfer)
		r.Transfer = &v7
	}
	if v.Trade != nil {
		var v8 pnl.Trade
		v8 = m.toTrade(*v.Trade)
		r.Trade = &v8
	}
	return r
}

func ToPrice(v dto.Price) (pnl.Price, error) { m := new(mapper); r := m.toPrice(v); return r, m.err }

func (m *mapper) toPrice(v dto.Price) pnl.Price {
	var r pnl.Price
	r.Asset = v.Asset
	r.ObservedAt = v.ObservedAt
	r.Revision = v.Revision
	r.Voided = v.Voided
	if v.Value != nil {
		var v10 pnl.Decimal
		v10 = m.parse(*v.Value)
		r.Value = &v10
	}
	return r
}

func ToInput(v dto.Input) (pnl.Input, error) { m := new(mapper); r := m.toInput(v); return r, m.err }

func (m *mapper) toInput(v dto.Input) pnl.Input {
	var r pnl.Input
	r.Now = v.Now
	r.From = v.From
	r.To = v.To
	r.At = v.At
	if v.Events != nil {
		r.Events = make([]pnl.Event, len(v.Events))
		for k13, item13 := range v.Events {
			var v13 pnl.Event
			v13 = m.toEvent(item13)
			r.Events[k13] = v13
		}
	}
	if v.Prices != nil {
		r.Prices = make([]pnl.Price, len(v.Prices))
		for k14, item14 := range v.Prices {
			var v14 pnl.Price
			v14 = m.toPrice(item14)
			r.Prices[k14] = v14
		}
	}
	return r
}

func ToHolding(v dto.Holding) (pnl.Holding, error) {
	m := new(mapper)
	r := m.toHolding(v)
	return r, m.err
}
func ToTrade(v dto.Trade) (pnl.Trade, error) { m := new(mapper); r := m.toTrade(v); return r, m.err }
