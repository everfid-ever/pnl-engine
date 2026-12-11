package pnl

import "time"

func (e *Engine) tradePNL(h history, book priceBook, start Valuation, from, to time.Time) ([]TradePNL, TradeTotals, error) {
	if e.rules.TradeAllocation != nil {
		return e.allocatedTradePNL(h, book, start, from, to)
	}
	m := new(arithmetic)
	rows := []TradePNL{}
	for i, asset := range e.assets {
		if asset == "USDT" {
			continue
		}
		p := start.Items[i]
		row := TradePNL{Asset: asset, Symbol: e.symbolByBase[asset], BuyQuantity: p.Quantity, BuyValue: p.Value, Fees: make(map[string]Decimal), Issues: []Issue{}}
		if p.Status != "COMPLETE" {
			row.Issues = append(row.Issues, Issue{asset, from, p.Status})
		}
		for _, f := range h.flows {
			if f.asset != asset || f.at.Before(from) || !f.at.Before(to) {
				continue
			}
			if f.in {
				row.BuyQuantity = m.add(row.BuyQuantity, f.quantity)
				row.BuyValue = m.nullableSum(row.BuyValue, amount(f.statistic))
			} else {
				row.SellQuantity = m.add(row.SellQuantity, f.quantity)
				row.SellValue = m.add(row.SellValue, f.statistic)
			}
		}
		for _, v := range h.trades {
			if v.asset != asset || v.at.Before(from) || !v.at.Before(to) {
				continue
			}
			t := v.trade
			if t.Side == "BUY" {
				row.BuyQuantity = m.add(row.BuyQuantity, t.Quantity)
				row.BuyValue = m.nullableSum(row.BuyValue, amount(t.QuoteAmount))
			} else {
				row.SellQuantity = m.add(row.SellQuantity, t.Quantity)
				row.SellValue = m.add(row.SellValue, t.QuoteAmount)
			}
			row.Fees[t.FeeAsset] = m.add(row.Fees[t.FeeAsset], t.FeeAmount)
			row.FeeValue = m.add(row.FeeValue, v.feeValue)
			if t.FeeCategory == "PT" {
				row.PTFeeValue = m.add(row.PTFeeValue, v.feeValue)
			}
		}
		if row.BuyQuantity.Sign() == 0 && row.SellQuantity.Sign() == 0 && row.FeeValue.Sign() == 0 {
			continue
		}
		finishTrade(m, &row, book, to, e.age(true))
		rows = append(rows, row)
	}
	if m.err != nil {
		return nil, TradeTotals{}, m.err
	}
	totals, _, err := SummarizeTrades(rows)
	return rows, totals, err
}

// SummarizeTrades applies the same amount/ROI rules to a selected scope.
func SummarizeTrades(rows []TradePNL) (TradeTotals, []Issue, error) {
	m := new(arithmetic)
	totals := TradeTotals{BuyValue: amount(Decimal{}), ClosingPNL: amount(Decimal{}), UnrealizedPNL: amount(Decimal{}), TotalPNL: amount(Decimal{})}
	issues := []Issue{}
	for _, row := range rows {
		totals.BuyValue = m.nullableSum(totals.BuyValue, row.BuyValue)
		totals.SellValue = m.add(totals.SellValue, row.SellValue)
		totals.FeeValue = m.add(totals.FeeValue, row.FeeValue)
		totals.PTFeeValue = m.add(totals.PTFeeValue, row.PTFeeValue)
		totals.ClosingPNL = m.nullableSum(totals.ClosingPNL, row.ClosingPNL)
		totals.UnrealizedPNL = m.nullableSum(totals.UnrealizedPNL, row.UnrealizedPNL)
		totals.TotalPNL = m.nullableSum(totals.TotalPNL, row.TotalPNL)
		issues = mergeIssues(issues, row.Issues)
		sumMarketValues(m, &totals.BaseMarketValues, row.BaseMarketValues)
	}
	if totals.TotalPNL != nil && totals.BuyValue != nil && totals.BuyValue.Sign() > 0 {
		totals.ROI = amount(m.quo(*totals.TotalPNL, *totals.BuyValue))
	}
	return totals, issues, m.err
}

// finishTrade is shared by both rule versions; allocation changes the inputs,
// never the per-symbol PNL formula or fee treatment.
func finishTrade(m *arithmetic, row *TradePNL, book priceBook, to time.Time, age time.Duration) {
	asset := row.Asset
	if row.BuyQuantity.Sign() > 0 && row.BuyValue != nil {
		row.AverageBuy = amount(m.quo(*row.BuyValue, row.BuyQuantity))
	}
	if row.SellQuantity.Sign() > 0 {
		row.AverageSell = amount(m.quo(row.SellValue, row.SellQuantity))
	}
	row.Matched = row.BuyQuantity
	if row.SellQuantity.Cmp(row.Matched) < 0 {
		row.Matched = row.SellQuantity
	}
	row.Holding = m.sub(row.BuyQuantity, row.Matched)
	if row.Matched.Sign() == 0 {
		row.ClosingPNL = amount(m.sub(Decimal{}, row.FeeValue))
	} else if row.AverageBuy != nil && row.AverageSell != nil {
		row.ClosingPNL = amount(m.sub(m.mul(row.Matched, m.sub(*row.AverageSell, *row.AverageBuy)), row.FeeValue))
	}
	mark, _, status := book.lookup(asset, to, age)
	if status == "COMPLETE" {
		row.LastPrice = mark
	}
	if row.Holding.Sign() == 0 {
		row.UnrealizedPNL = amount(Decimal{})
	} else {
		if status != "COMPLETE" {
			row.Issues = mergeIssues(row.Issues, []Issue{{asset, to, status}})
		}
		if row.AverageBuy != nil && status == "COMPLETE" {
			row.UnrealizedPNL = amount(m.mul(m.sub(*mark, *row.AverageBuy), row.Holding))
		}
		if row.BuyValue != nil {
			sellPart := Decimal{}
			if row.Matched.Sign() > 0 {
				sellPart = m.mul(row.Matched, *row.AverageSell)
			}
			row.DilutedCost = amount(m.quo(m.sub(*row.BuyValue, sellPart), row.Holding))
		}
	}
	row.TotalPNL = m.nullableSum(row.ClosingPNL, row.UnrealizedPNL)
	if row.TotalPNL != nil && row.BuyValue != nil && row.BuyValue.Sign() > 0 {
		row.ROI = amount(m.quo(*row.TotalPNL, *row.BuyValue))
	}
}
