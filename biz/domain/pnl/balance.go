package pnl

import (
	"sort"
	"time"

	"github.com/everfid-ever/pnl-engine/types/enum"
	"github.com/everfid-ever/pnl-engine/types/errno"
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

// replayFrom 按时间顺序回放事件，在每个请求边界保存真实资产余额快照；
// 同时收集外部流和已估值成交，供收益与交易统计使用。
// 交易统计累计量不在这里计算，而由独立状态恢复。
func (e *Engine) replayFrom(events []Event, book priceBook, cutoffs []time.Time, initial map[string]Decimal) (history, error) {
	h := history{snapshots: make(map[time.Time]map[string]Decimal)}
	// 从检查点或稀疏状态继承起始余额；来源可信性由调用方先校验。
	balances := make(map[string]Decimal, len(initial))
	for asset, q := range initial {
		balances[asset] = q
	}
	// 回放过程中的事件/充提使用实时价格年龄阈值。
	intradayAge := time.Duration(e.rules.PriceMaxAgeSeconds) * time.Second
	// 边界排序后单次扫描，避免每个边界重复回放整个历史。
	sort.Slice(cutoffs, func(i, j int) bool { return cutoffs[i].Before(cutoffs[j]) })
	apply := func(event Event) error {
		m := new(arithmetic)
		// 先按资产合并本事件的资金腿，等整条事件处理完再检查净余额。
		delta := make(map[string]Decimal)
		move := func(asset string, value Decimal) { delta[asset] = m.add(delta[asset], value) }
		addFlow := func(holding Holding, in bool) error {
			mark, _, status := book.lookup(holding.Asset, event.OccurredAt, intradayAge)
			if status != enum.StatusComplete {
				return invalid(errno.ReasonMissingHistoricalPrice, event.ID, holding.Asset)
			}
			// 资产外部流按当时市值计量；交易统计可使用显式申报成本，两者不能混用。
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
		case enum.Opening:
			for _, holding := range event.Opening {
				if err := addFlow(holding, true); err != nil {
					return err
				}
			}
		case enum.TransferIn, enum.TransferOut:
			if err := addFlow(*event.Transfer, event.Type == enum.TransferIn); err != nil {
				return err
			}
		case enum.TradeEvent:
			// 成交改变基础币、计价币和费用币的真实余额；
			// quote/base 估值另存到 trades，不参与余额计算。
			t := *event.Trade
			s := e.rules.Symbols[t.Symbol]
			q, g := t.Quantity, t.QuoteAmount
			if t.Side == enum.SideBuy {
				move(s.Base, q)
				move(s.Quote, m.sub(Decimal{}, g))
			} else {
				move(s.Base, m.sub(Decimal{}, q))
				move(s.Quote, g)
			}
			move(t.FeeAsset, m.sub(Decimal{}, t.FeeAmount))
			v, err := e.valueTrade(t, event, book)
			if err != nil {
				return err
			}

			h.trades = append(h.trades, v)
		}
		if m.err != nil {
			return m.err
		}
		// 同一事件的买卖资金腿与费用先按资产合并，再检查净余额。
		// 这样到账的币也可支付本次费用，不会因虚构的中间状态误报余额不足。
		for _, asset := range e.assets {
			d, ok := delta[asset]
			if !ok {
				continue
			}
			next := m.add(balances[asset], d)
			if next.Sign() < 0 {
				return invalid(errno.ReasonInsufficientBalance, event.ID, asset)
			}
			balances[asset] = next
		}
		return m.err
	}
	i := 0
	for _, at := range cutoffs {
		// 边界 T 的持仓只包含发生时间严格小于 T 的事件；恰好在 T 的事件归下一段。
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
	// 即使事件发生在查询截止之后，也必须保证整份候选历史余额合法。
	for ; i < len(events); i++ {
		if err := apply(events[i]); err != nil {
			return history{}, err
		}
	}
	return h, nil
}

// value 把真实余额按边界行情估值为持仓；缺价时保留数量，
// 但市值、汇总权益和收益率都传递为未知。
func (e *Engine) value(balances map[string]Decimal, book priceBook, at time.Time, daily bool) (Valuation, error) {
	v := Valuation{At: at, Equity: new(Decimal), Items: make([]Position, 0, len(e.assets)), Issues: []Issue{}}
	m := new(arithmetic)
	// 日终估值使用更宽的价格年龄上限，实时持仓使用更严格的阈值。
	maxAge := time.Duration(e.rules.PriceMaxAgeSeconds) * time.Second
	if daily {
		maxAge = time.Duration(e.rules.DailyPriceMaxAgeSeconds) * time.Second
	}
	for _, asset := range e.assets {
		q := balances[asset]
		p := Position{Asset: asset, Quantity: q, Value: new(Decimal), Status: enum.StatusComplete}
		// 零持仓不要求行情；USDT 作为计价单位恒为 1。
		if q.Sign() != 0 || asset == "USDT" {
			p.Mark, p.MarkAt, p.Status = book.lookup(asset, at, maxAge)
			if p.Status == enum.StatusComplete {
				marketValue := m.mul(q, *p.Mark)
				p.Value = &marketValue
			} else {
				p.Value = nil
				v.Issues = append(v.Issues, Issue{asset, at, p.Status})
			}
		}
		// 数量已知但非零持仓缺价时保留数量，市值与汇总权益传递未知，不能用零补齐。
		v.Equity = m.nullableSum(v.Equity, p.Value)
		v.Items = append(v.Items, p)
	}
	return v, m.err
}
