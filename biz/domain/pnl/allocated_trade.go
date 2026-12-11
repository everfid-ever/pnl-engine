package pnl

import (
	"sort"
	"time"
)

func newMarketValues() *BaseMarketValues {
	return &BaseMarketValues{BuyValue: amount(Decimal{}), SellValue: amount(Decimal{}), Issues: []Issue{}}
}
func sumMarketValues(m *arithmetic, target **BaseMarketValues, source *BaseMarketValues) {
	if source == nil {
		return
	}
	if *target == nil {
		*target = newMarketValues()
	}
	d := *target
	d.BuyValue = m.nullableSum(d.BuyValue, source.BuyValue)
	d.SellValue = m.nullableSum(d.SellValue, source.SellValue)
	d.Issues = mergeIssues(d.Issues, source.Issues)
}

func (e *Engine) allocatedTradePNL(h history, book priceBook, start Valuation, from, to time.Time) ([]TradePNL, TradeTotals, error) {
	m := new(arithmetic)
	buckets := make(map[string]*TradePNL, len(e.rules.Symbols))
	symbols := make([]string, 0, len(e.rules.Symbols))
	for symbol, s := range e.rules.Symbols {
		symbols = append(symbols, symbol)
		buckets[symbol] = &TradePNL{Asset: s.Base, Symbol: symbol, BuyValue: amount(Decimal{}), Fees: make(map[string]Decimal), Issues: []Issue{}, RawQuote: &RawQuote{Asset: s.Quote}, BaseMarketValues: newMarketValues()}
	}
	sort.Strings(symbols)
	for _, p := range start.Items {
		parts, err := e.allocate(p.Asset, p.Quantity, p.Value)
		if err != nil {
			return nil, TradeTotals{}, err
		}
		for _, symbol := range symbols {
			a, ok := parts[symbol]
			if !ok {
				continue
			}
			row := buckets[symbol]
			row.BuyQuantity = a.quantity
			row.BuyValue = a.value
			if a.value == nil {
				row.Issues = mergeIssues(row.Issues, []Issue{{p.Asset, from, p.Status}})
			}
		}
	}
	for _, f := range h.flows {
		if f.at.Before(from) || !f.at.Before(to) {
			continue
		}
		parts, err := e.allocate(f.asset, f.quantity, amount(f.statistic))
		if err != nil {
			return nil, TradeTotals{}, err
		}
		for _, symbol := range symbols {
			a, ok := parts[symbol]
			if !ok {
				continue
			}
			row := buckets[symbol]
			if f.in {
				row.BuyQuantity = m.add(row.BuyQuantity, a.quantity)
				row.BuyValue = m.nullableSum(row.BuyValue, a.value)
			} else {
				row.SellQuantity = m.add(row.SellQuantity, a.quantity)
				row.SellValue = m.add(row.SellValue, *a.value)
			}
		}
	}
	for _, v := range h.trades {
		if v.at.Before(from) || !v.at.Before(to) {
			continue
		}
		t := v.trade
		row := buckets[t.Symbol]
		if t.Side == "BUY" {
			row.BuyQuantity = m.add(row.BuyQuantity, t.Quantity)
			row.BuyValue = m.nullableSum(row.BuyValue, amount(v.quoteValue))
			row.RawQuote.BuyAmount = m.add(row.RawQuote.BuyAmount, t.QuoteAmount)
			row.BaseMarketValues.BuyValue = m.nullableSum(row.BaseMarketValues.BuyValue, v.baseValue)
		} else {
			row.SellQuantity = m.add(row.SellQuantity, t.Quantity)
			row.SellValue = m.add(row.SellValue, v.quoteValue)
			row.RawQuote.SellAmount = m.add(row.RawQuote.SellAmount, t.QuoteAmount)
			row.BaseMarketValues.SellValue = m.nullableSum(row.BaseMarketValues.SellValue, v.baseValue)
		}
		row.BaseMarketValues.Issues = mergeIssues(row.BaseMarketValues.Issues, v.issues)
		row.Fees[t.FeeAsset] = m.add(row.Fees[t.FeeAsset], t.FeeAmount)
		row.FeeValue = m.add(row.FeeValue, v.feeValue)
		if t.FeeCategory == "PT" {
			row.PTFeeValue = m.add(row.PTFeeValue, v.feeValue)
		}
	}
	rows := []TradePNL{}
	for _, symbol := range symbols {
		row := buckets[symbol]
		if row.BuyQuantity.Sign() == 0 && row.SellQuantity.Sign() == 0 && row.FeeValue.Sign() == 0 {
			continue
		}
		finishTrade(m, row, book, to, e.age(true))
		rows = append(rows, *row)
	}
	if m.err != nil {
		return nil, TradeTotals{}, m.err
	}
	totals, _, err := SummarizeTrades(rows)
	if totals.BaseMarketValues == nil {
		totals.BaseMarketValues = newMarketValues()
	}
	return rows, totals, err
}

// AggregateTradesByAsset sums already computed symbol PNL. Averages here are
// display statistics; they never re-match quantities across symbol buckets.
func AggregateTradesByAsset(rows []TradePNL) ([]TradePNL, error) {
	groups := make(map[string][]TradePNL)
	for _, row := range rows {
		groups[row.Asset] = append(groups[row.Asset], row)
	}
	assets := make([]string, 0, len(groups))
	for asset := range groups {
		assets = append(assets, asset)
	}
	sort.Strings(assets)
	result := []TradePNL{}
	m := new(arithmetic)
	for _, asset := range assets {
		parts := groups[asset]
		totals, issues, err := SummarizeTrades(parts)
		if err != nil {
			return nil, err
		}
		row := TradePNL{Asset: asset, BuyValue: totals.BuyValue, SellValue: totals.SellValue, Fees: map[string]Decimal{}, FeeValue: totals.FeeValue, PTFeeValue: totals.PTFeeValue, ClosingPNL: totals.ClosingPNL, UnrealizedPNL: totals.UnrealizedPNL, TotalPNL: totals.TotalPNL, ROI: totals.ROI, BaseMarketValues: totals.BaseMarketValues, Issues: issues, LastPrice: parts[0].LastPrice}
		remaining := amount(Decimal{})
		for _, p := range parts {
			row.BuyQuantity = m.add(row.BuyQuantity, p.BuyQuantity)
			row.SellQuantity = m.add(row.SellQuantity, p.SellQuantity)
			row.Matched = m.add(row.Matched, p.Matched)
			row.Holding = m.add(row.Holding, p.Holding)
			for fee, q := range p.Fees {
				row.Fees[fee] = m.add(row.Fees[fee], q)
			}
			if p.BuyValue == nil {
				remaining = nil
			} else {
				sold := Decimal{}
				if p.Matched.Sign() > 0 {
					if p.AverageSell == nil {
						return nil, invalid("INVALID_TRADE_AGGREGATE", "", asset)
					}
					sold = m.mul(p.Matched, *p.AverageSell)
				}
				remaining = m.nullableSum(remaining, amount(m.sub(*p.BuyValue, sold)))
			}
		}
		if row.BuyQuantity.Sign() > 0 && row.BuyValue != nil {
			row.AverageBuy = amount(m.quo(*row.BuyValue, row.BuyQuantity))
		}
		if row.SellQuantity.Sign() > 0 {
			row.AverageSell = amount(m.quo(row.SellValue, row.SellQuantity))
		}
		if row.Holding.Sign() > 0 && remaining != nil {
			row.DilutedCost = amount(m.quo(*remaining, row.Holding))
		}
		result = append(result, row)
	}
	return result, m.err
}
