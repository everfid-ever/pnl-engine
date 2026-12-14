package pnl

import "github.com/everfid-ever/pnl-engine/types/enum"

import "github.com/everfid-ever/pnl-engine/types/errno"

import "time"

// valueTrade 按事件发生时刻分别估值所需币种。
// 基础币市场值仅作诊断，不能替代缺失的计价币或费用币价格。
func (e *Engine) valueTrade(t Trade, event Event, book priceBook) (valuedTrade, error) {
	s := e.rules.Symbols[t.Symbol]
	v := valuedTrade{at: event.OccurredAt, trade: t, asset: s.Base, issues: []Issue{}}
	m := new(arithmetic)
	// 成交估值使用实时价格年龄阈值。
	intradayAge := time.Duration(e.rules.PriceMaxAgeSeconds) * time.Second
	// 先将原始计价币成交额换算为 USDT；USDT 自身由价格簿恒定返回 1。
	// 计价币缺价会影响成交价值，因此整批拒绝，不能用基础币诊断价替代。
	quote, _, status := book.lookup(s.Quote, event.OccurredAt, intradayAge)
	if status != enum.StatusComplete {
		return valuedTrade{}, invalid(errno.ReasonMissingHistoricalPrice, event.ID, s.Quote)
	}
	v.quoteValue = m.mul(t.QuoteAmount, *quote)
	if t.FeeAmount.Sign() != 0 {
		feePrice := quote
		// 计价币费用直接用其换算价；基础币费用用申报成交价乘计价币换算价。
		// 第三币费用单独查事件时刻行情；零费用无需额外价格依赖。
		if t.FeeAsset == s.Base {
			baseFeePrice := m.mul(t.Price, *quote)
			feePrice = &baseFeePrice
		} else if t.FeeAsset != s.Quote {
			feePrice, _, status = book.lookup(t.FeeAsset, event.OccurredAt, intradayAge)
			if status != enum.StatusComplete {
				return valuedTrade{}, invalid(errno.ReasonMissingHistoricalPrice, event.ID, t.FeeAsset)
			}
		}
		v.feeValue = m.mul(t.FeeAmount, *feePrice)
	}
	base, _, status := book.lookup(s.Base, event.OccurredAt, intradayAge)
	if status == enum.StatusComplete {
		baseMarketValue := m.mul(t.Quantity, *base)
		v.baseValue = &baseMarketValue
	} else {
		v.issues = append(v.issues, Issue{s.Base, event.OccurredAt, status})
	}
	return v, m.err
}
