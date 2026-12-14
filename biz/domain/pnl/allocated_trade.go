package pnl

import (
	"sort"
	"time"

	"github.com/everfid-ever/pnl-engine/types/enum"
	"github.com/everfid-ever/pnl-engine/types/errno"
)

func sumMarketValues(m *arithmetic, target **BaseMarketValues, source *BaseMarketValues) {
	if source == nil {
		return
	}
	if *target == nil {
		*target = &BaseMarketValues{BuyValue: new(Decimal), SellValue: new(Decimal), Issues: []Issue{}}
	}
	d := *target
	d.BuyValue = m.nullableSum(d.BuyValue, source.BuyValue)
	d.SellValue = m.nullableSum(d.SellValue, source.SellValue)
	d.Issues = mergeIssues(d.Issues, source.Issues)
}

// tradePNL 计算区间交易统计：先把期初持仓和区间内充提按固定权重分配到币对桶，
// 再并入实际成交，最后逐桶计算均价、配对、已实现/未实现盈亏。
// 分配先于筛选，查询条件不会改变每个桶拿到的数量。
func (e *Engine) tradePNL(h history, book priceBook, start Valuation, from, to time.Time) ([]TradePNL, TradeTotals, error) {
	m := new(arithmetic)
	// 交易统计按日终价格口径估值。
	dailyAge := time.Duration(e.rules.DailyPriceMaxAgeSeconds) * time.Second
	// 每个币对一个独立统计桶；币对顺序固定用于确定性输出。
	buckets := make(map[string]*TradePNL, len(e.rules.Symbols))
	symbols := make([]string, 0, len(e.rules.Symbols))
	for symbol, s := range e.rules.Symbols {
		symbols = append(symbols, symbol)
		buckets[symbol] = &TradePNL{
			Asset:    s.Base,
			Symbol:   symbol,
			BuyValue: new(Decimal),
			Fees:     make(map[string]Decimal),
			Issues:   []Issue{},
			RawQuote: &RawQuote{Asset: s.Quote},
			BaseMarketValues: &BaseMarketValues{
				BuyValue:  new(Decimal),
				SellValue: new(Decimal),
				Issues:    []Issue{},
			},
		}
	}
	sort.Strings(symbols)
	// 查询期初的真实持仓按边界市值分给全部币对；必须先分配，再在领域查询中筛选。
	// 期初分配只用于本次交易统计，不改变真实资产数量。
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
	// 周期内的 OPENING/转入计入统计买入，转出计入统计卖出。
	// 这里使用申报成本或重置估值；资产收益视图使用的外部流市值另行累计。
	for _, f := range h.flows {
		if f.at.Before(from) || !f.at.Before(to) {
			continue
		}
		flowValue := f.statistic
		parts, err := e.allocate(f.asset, f.quantity, &flowValue)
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
	// 实际成交只进入所属币对；原币成交额、USDT 换算值和基础币估值诊断分别保存。
	for _, v := range h.trades {
		if v.at.Before(from) || !v.at.Before(to) {
			continue
		}
		t := v.trade
		row := buckets[t.Symbol]
		if t.Side == enum.SideBuy {
			row.BuyQuantity = m.add(row.BuyQuantity, t.Quantity)
			buyValue := v.quoteValue
			row.BuyValue = m.nullableSum(row.BuyValue, &buyValue)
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
		if t.FeeCategory == enum.FeePT {
			row.PTFeeValue = m.add(row.PTFeeValue, v.feeValue)
		}
	}
	rows := []TradePNL{}
	for _, symbol := range symbols {
		row := buckets[symbol]
		// 没有买卖也没有任何费用的币对不输出，避免空行进入汇总。
		if row.BuyQuantity.Sign() == 0 && row.SellQuantity.Sign() == 0 && row.FeeValue.Sign() == 0 {
			continue
		}
		// 桶内配对并计算均价/盈亏；不能借用其他币对的成本重新配对。
		finishTrade(m, row, book, to, dailyAge)
		rows = append(rows, *row)
	}
	if m.err != nil {
		return nil, TradeTotals{}, m.err
	}
	totals, _, err := SummarizeTrades(rows)
	if totals.BaseMarketValues == nil {
		totals.BaseMarketValues = &BaseMarketValues{BuyValue: new(Decimal), SellValue: new(Decimal), Issues: []Issue{}}
	}
	return rows, totals, err
}

// AggregateTradesByAsset 汇总各币对已经算好的盈亏。
// 汇总均价仅用于展示，不能跨币对重新配对买卖数量。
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
		// 摊薄成本只在组内把已配对卖出的收入从总买入额中扣除，
		// 再用剩余统计持有量求单位成本；任一子行缺买入估值则整组保持未知。
		remaining := new(Decimal)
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
						return nil, invalid(errno.ReasonInvalidTradeAggregate, "", asset)
					}
					sold = m.mul(p.Matched, *p.AverageSell)
				}
				remainingValue := m.sub(*p.BuyValue, sold)
				remaining = m.nullableSum(remaining, &remainingValue)
			}
		}
		if row.BuyQuantity.Sign() > 0 && row.BuyValue != nil {
			averageBuy := m.quo(*row.BuyValue, row.BuyQuantity)
			row.AverageBuy = &averageBuy
		}
		if row.SellQuantity.Sign() > 0 {
			averageSell := m.quo(row.SellValue, row.SellQuantity)
			row.AverageSell = &averageSell
		}
		if row.Holding.Sign() > 0 && remaining != nil {
			dilutedCost := m.quo(*remaining, row.Holding)
			row.DilutedCost = &dilutedCost
		}
		result = append(result, row)
	}
	return result, m.err
}
