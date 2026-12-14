package pnl

import (
	"time"

	"github.com/everfid-ever/pnl-engine/types/enum"
)

// SummarizeTrades 对筛选后的范围应用统一金额汇总与 ROI 规则。
func SummarizeTrades(rows []TradePNL) (TradeTotals, []Issue, error) {
	m := new(arithmetic)
	totals := TradeTotals{BuyValue: new(Decimal), ClosingPNL: new(Decimal), UnrealizedPNL: new(Decimal), TotalPNL: new(Decimal)}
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
	// 汇总 ROI 用总盈亏除以总买入估值，不能对各币对 ROI 求平均。
	if totals.TotalPNL != nil && totals.BuyValue != nil && totals.BuyValue.Sign() > 0 {
		roi := m.quo(*totals.TotalPNL, *totals.BuyValue)
		totals.ROI = &roi
	}
	return totals, issues, m.err
}

// finishTrade 在期初和充提已经分配之后，计算单个币对的统计盈亏。
func finishTrade(m *arithmetic, row *TradePNL, book priceBook, to time.Time, age time.Duration) {
	asset := row.Asset
	if row.BuyQuantity.Sign() > 0 && row.BuyValue != nil {
		averageBuy := m.quo(*row.BuyValue, row.BuyQuantity)
		row.AverageBuy = &averageBuy
	}
	if row.SellQuantity.Sign() > 0 {
		averageSell := m.quo(row.SellValue, row.SellQuantity)
		row.AverageSell = &averageSell
	}
	// 配对量取统计买卖数量的较小值；剩余量是统计持有量，不等于扣费后的真实余额。
	// 单桶卖出量超过买入量时，也不能借用其他币对的成本重新配对。
	row.Matched = row.BuyQuantity
	if row.SellQuantity.Cmp(row.Matched) < 0 {
		row.Matched = row.SellQuantity
	}
	row.Holding = m.sub(row.BuyQuantity, row.Matched)
	// 费用从已实现盈亏独立扣一次，不并入买入均价；没有配对卖出时仍须确认费用。
	if row.Matched.Sign() == 0 {
		closingPNL := m.sub(Decimal{}, row.FeeValue)
		row.ClosingPNL = &closingPNL
	} else if row.AverageBuy != nil && row.AverageSell != nil {
		closingPNL := m.sub(m.mul(row.Matched, m.sub(*row.AverageSell, *row.AverageBuy)), row.FeeValue)
		row.ClosingPNL = &closingPNL
	}
	mark, _, status := book.lookup(asset, to, age)
	if status == enum.StatusComplete {
		row.LastPrice = mark
	}
	if row.Holding.Sign() == 0 {
		row.UnrealizedPNL = new(Decimal)
	} else {
		if status != enum.StatusComplete {
			row.Issues = mergeIssues(row.Issues, []Issue{{asset, to, status}})
		}
		if row.AverageBuy != nil && status == enum.StatusComplete {
			unrealizedPNL := m.mul(m.sub(*mark, *row.AverageBuy), row.Holding)
			row.UnrealizedPNL = &unrealizedPNL
		}
		if row.BuyValue != nil {
			sellPart := Decimal{}
			if row.Matched.Sign() > 0 {
				sellPart = m.mul(row.Matched, *row.AverageSell)
			}
			// 摊薄成本反映扣除已配对卖出收入后的剩余统计成本，不把费用再次资本化。
			dilutedCost := m.quo(m.sub(*row.BuyValue, sellPart), row.Holding)
			row.DilutedCost = &dilutedCost
		}
	}
	row.TotalPNL = m.nullableSum(row.ClosingPNL, row.UnrealizedPNL)
	if row.TotalPNL != nil && row.BuyValue != nil && row.BuyValue.Sign() > 0 {
		roi := m.quo(*row.TotalPNL, *row.BuyValue)
		row.ROI = &roi
	}
}
