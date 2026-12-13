package pnl

import "time"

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

// finishTrade computes per-symbol PNL after opening balances and flows are allocated.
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
