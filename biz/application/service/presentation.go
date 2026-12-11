package service

import (
	"time"

	api "github.com/everfid-ever/pnl-engine/biz/application/dto/analysis"
	"github.com/everfid-ever/pnl-engine/biz/application/dto/ingest"
	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
)

// presentation converts shared financial values directly into generated HTTP DTOs.
// Rounding happens only here; no display value is used as calculation state.
type presentation struct{ err error }

func (m *presentation) amount(v pnl.Decimal) string {
	s, err := v.Format(18)
	if m.err == nil {
		m.err = err
	}
	return s
}
func (m *presentation) optionalAmount(v *pnl.Decimal) *string {
	if v == nil {
		return nil
	}
	s := m.amount(*v)
	return &s
}
func utc(v time.Time) string { return v.UTC().Format(time.RFC3339Nano) }
func optionalUTC(v *time.Time) *string {
	if v == nil {
		return nil
	}
	s := utc(*v)
	return &s
}
func optionalString(v string) *string { return &v }
func (m *presentation) fees(v map[string]pnl.Decimal) map[string]string {
	if v == nil {
		return nil
	}
	out := make(map[string]string, len(v))
	for k, x := range v {
		out[k] = m.amount(x)
	}
	return out
}
func (m *presentation) issue(v pnl.Issue) *api.Issue {
	return &api.Issue{
		Asset:  v.Asset,
		At:     utc(v.At),
		Reason: v.Reason,
	}
}
func (m *presentation) position(v pnl.Position) *api.Position {
	return &api.Position{
		Asset:           v.Asset,
		Quantity:        m.amount(v.Quantity),
		MarketValueUsdt: m.optionalAmount(v.Value),
		MarkPriceUsdt:   m.optionalAmount(v.Mark),
		MarkAt:          optionalUTC(v.MarkAt),
		ValuationStatus: v.Status,
	}
}
func (m *presentation) valuation(v pnl.Valuation) *api.Valuation {
	return &api.Valuation{
		At:         utc(v.At),
		EquityUsdt: m.optionalAmount(v.Equity),
		Items:      m.positions(v.Items),
		Issues:     m.issues(v.Issues),
	}
}
func (m *presentation) dailyPoint(v pnl.DailyPoint) *api.DailyPoint {
	return &api.DailyPoint{
		Date:              v.Date,
		OpeningValueUsdt:  m.optionalAmount(v.Opening),
		ClosingValueUsdt:  m.optionalAmount(v.Closing),
		ExternalInUsdt:    m.amount(v.In),
		ExternalOutUsdt:   m.amount(v.Out),
		PnlUsdt:           m.optionalAmount(v.PNL),
		DailyPnlRate:      m.optionalAmount(v.Rate),
		CumulativePnlRate: m.optionalAmount(v.CumulativeRate),
		Issues:            m.issues(v.Issues),
	}
}
func (m *presentation) summary(v pnl.Summary) *api.Summary {
	return &api.Summary{
		FromDate:          v.From,
		ToDate:            v.To,
		StartEquityUsdt:   m.optionalAmount(v.Opening),
		EndEquityUsdt:     m.optionalAmount(v.Closing),
		ExternalInUsdt:    m.amount(v.In),
		ExternalOutUsdt:   m.amount(v.Out),
		PnlUsdt:           m.optionalAmount(v.PNL),
		CumulativePnlRate: m.optionalAmount(v.CumulativeRate),
		RateMethod:        v.RateMethod,
		Issues:            m.issues(v.Issues),
	}
}
func (m *presentation) tradePNL(v pnl.TradePNL) *api.TradePNL {
	return &api.TradePNL{
		RawQuote:             m.rawQuote(v.RawQuote),
		BaseMarketValues:     m.baseMarketValues(v.BaseMarketValues),
		Asset:                optionalString(v.Asset),
		Symbol:               optionalString(v.Symbol),
		TotalBuyBaseAmount:   m.amount(v.BuyQuantity),
		TotalBuyValueUsdt:    m.optionalAmount(v.BuyValue),
		TotalSellBaseAmount:  m.amount(v.SellQuantity),
		TotalSellValueUsdt:   m.amount(v.SellValue),
		AverageBuyPriceUsdt:  m.optionalAmount(v.AverageBuy),
		AverageSellPriceUsdt: m.optionalAmount(v.AverageSell),
		MatchedBaseAmount:    m.amount(v.Matched),
		HoldingBaseAmount:    m.amount(v.Holding),
		FeeByAsset:           m.fees(v.Fees),
		TotalFeeValueUsdt:    m.amount(v.FeeValue),
		PtFeeValueUsdt:       m.amount(v.PTFeeValue),
		ClosingPnlUsdt:       m.optionalAmount(v.ClosingPNL),
		UnrealizedPnlUsdt:    m.optionalAmount(v.UnrealizedPNL),
		TotalPnlUsdt:         m.optionalAmount(v.TotalPNL),
		Roi:                  m.optionalAmount(v.ROI),
		DilutedCostUsdt:      m.optionalAmount(v.DilutedCost),
		LastPriceUsdt:        m.optionalAmount(v.LastPrice),
		Issues:               m.issues(v.Issues),
	}
}
func (m *presentation) tradeTotals(v pnl.TradeTotals) *api.TradeTotals {
	return &api.TradeTotals{
		BaseMarketValues:   m.baseMarketValues(v.BaseMarketValues),
		TotalBuyValueUsdt:  m.optionalAmount(v.BuyValue),
		TotalSellValueUsdt: m.amount(v.SellValue),
		TotalFeeValueUsdt:  m.amount(v.FeeValue),
		PtFeeValueUsdt:     m.amount(v.PTFeeValue),
		ClosingPnlUsdt:     m.optionalAmount(v.ClosingPNL),
		UnrealizedPnlUsdt:  m.optionalAmount(v.UnrealizedPNL),
		TotalPnlUsdt:       m.optionalAmount(v.TotalPNL),
		Roi:                m.optionalAmount(v.ROI),
	}
}
func (m *presentation) allocation(v pnl.Allocation) *api.Allocation {
	return &api.Allocation{
		Asset:           v.Asset,
		MarketValueUsdt: m.optionalAmount(v.Value),
		Ratio:           m.optionalAmount(v.Ratio),
	}
}
func (m *presentation) benchmark(v pnl.Benchmark) *api.BenchmarkData {
	return &api.BenchmarkData{
		StartPriceUsdt: m.optionalAmount(v.StartPrice),
		EndPriceUsdt:   m.optionalAmount(v.EndPrice),
		BtcReturnRate:  m.optionalAmount(v.Rate),
		Issues:         m.issues(v.Issues),
	}
}
func (m *presentation) issues(v []pnl.Issue) []*api.Issue {
	if v == nil {
		return nil
	}
	out := make([]*api.Issue, len(v))
	for i, x := range v {
		out[i] = m.issue(x)
	}
	return out
}
func (m *presentation) positions(v []pnl.Position) []*api.Position {
	if v == nil {
		return nil
	}
	out := make([]*api.Position, len(v))
	for i, x := range v {
		out[i] = m.position(x)
	}
	return out
}
func (m *presentation) days(v []pnl.DailyPoint) []*api.DailyPoint {
	if v == nil {
		return nil
	}
	out := make([]*api.DailyPoint, len(v))
	for i, x := range v {
		out[i] = m.dailyPoint(x)
	}
	return out
}
func (m *presentation) trades(v []pnl.TradePNL) []*api.TradePNL {
	if v == nil {
		return nil
	}
	out := make([]*api.TradePNL, len(v))
	for i, x := range v {
		out[i] = m.tradePNL(x)
	}
	return out
}
func (m *presentation) allocations(v []pnl.Allocation) []*api.Allocation {
	if v == nil {
		return nil
	}
	out := make([]*api.Allocation, len(v))
	for i, x := range v {
		out[i] = m.allocation(x)
	}
	return out
}
func (m *presentation) holding(v pnl.Holding) *ingest.Holding {
	return &ingest.Holding{Asset: v.Asset, Quantity: m.amount(v.Quantity), BasisMode: string(v.BasisMode), TotalCostUsdt: m.optionalAmount(v.TotalCost)}
}
func (m *presentation) payload(e pnl.Event) *ingest.EventPayload {
	switch e.Type {
	case pnl.Opening:
		var holdings []*ingest.Holding
		if e.Opening != nil {
			holdings = make([]*ingest.Holding, len(e.Opening))
			for i, h := range e.Opening {
				holdings[i] = m.holding(h)
			}
		}
		return &ingest.EventPayload{Holdings: holdings}
	case pnl.TransferIn, pnl.TransferOut:
		h := e.Transfer
		return &ingest.EventPayload{Asset: optionalString(h.Asset), Quantity: optionalString(m.amount(h.Quantity)), BasisMode: optionalString(string(h.BasisMode)), TotalCostUsdt: m.optionalAmount(h.TotalCost)}
	case pnl.TradeEvent:
		t := e.Trade
		return &ingest.EventPayload{Symbol: optionalString(t.Symbol), Side: optionalString(t.Side), Quantity: optionalString(m.amount(t.Quantity)), Price: optionalString(m.amount(t.Price)), QuoteAmount: optionalString(m.amount(t.QuoteAmount)), FeeAsset: optionalString(t.FeeAsset), FeeAmount: optionalString(m.amount(t.FeeAmount)), FeeCategory: optionalString(t.FeeCategory)}
	default:
		return nil
	}
}

func (m *presentation) rawQuote(v *pnl.RawQuote) *api.RawQuote {
	if v == nil {
		return nil
	}
	return &api.RawQuote{Asset: v.Asset, BuyAmount: m.amount(v.BuyAmount), SellAmount: m.amount(v.SellAmount)}
}
func (m *presentation) baseMarketValues(v *pnl.BaseMarketValues) *api.BaseMarketValues {
	if v == nil {
		return nil
	}
	return &api.BaseMarketValues{BuyValueUsdt: m.optionalAmount(v.BuyValue), SellValueUsdt: m.optionalAmount(v.SellValue), Issues: m.issues(v.Issues)}
}
