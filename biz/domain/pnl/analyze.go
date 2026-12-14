package pnl

import (
	"fmt"
	"sort"
	"time"

	"github.com/everfid-ever/pnl-engine/types/enum"
	"github.com/everfid-ever/pnl-engine/types/errno"
)

// Analyze 是确定性的离线参考计算，不持久化输入或发布版本。
func (e *Engine) Analyze(input Input) (Report, error) { return e.analyze(input, nil) }
func (e *Engine) AnalyzeSparse(input Input, state SparseState) (Report, error) {
	return e.analyze(input, &state)
}
func (e *Engine) analyze(input Input, sparse *SparseState) (Report, error) {
	// 先归一输入时钟：At 缺省为 Now；查询区间必须是完整 UTC 日，
	// 且最多 366 天、from 严格早于 to。
	if !validTime(input.Now, input.Now) {
		return Report{}, invalid(errno.ReasonInvalidAt, "", "now")
	}
	if input.At.IsZero() {
		input.At = input.Now
	}
	input.Now = input.Now.UTC()
	if !validTime(input.At, input.Now) {
		return Report{}, invalid(errno.ReasonInvalidAt, "", "at")
	}
	if !validTime(input.From, input.Now) || !validTime(input.To, input.Now) || !input.From.Equal(day(input.From)) || !input.To.Equal(day(input.To)) || !input.From.Before(input.To) || input.To.Sub(input.From) > 366*24*time.Hour {
		return Report{}, invalid(errno.ReasonInvalidDateRange, "", "")
	}
	input.From = input.From.UTC()
	input.To = input.To.UTC()
	input.At = input.At.UTC()
	// 统一选择最高修订并排除撤销项；空输入或窗口早于首条事件都直接失败，
	// 不能用零持仓冒充分析结果。
	events, prices, err := e.effective(input)
	if err != nil {
		return Report{}, err
	}
	if len(events) == 0 {
		return Report{}, invalid(errno.ReasonNoEvents, "", "")
	}
	if input.From.Before(day(events[0].OccurredAt)) || input.At.Before(day(events[0].OccurredAt)) {
		return Report{}, invalid(errno.ReasonBeforeAnalysisStart, "", "")
	}
	book := priceBook(prices)
	// 快照边界同时包含估值截止点 At 和每个日边界：前者用于持仓，
	// 后者用于逐日金额和收益。
	cutoffs := []time.Time{input.At}
	for t := input.From; !t.After(input.To); t = t.AddDate(0, 0, 1) {
		cutoffs = append(cutoffs, t)
	}
	var initial map[string]Decimal
	if sparse != nil {
		// 稀疏模式只回放已发布恢复点之后的事件，起始数量来自检查点状态。
		var start time.Time
		start, initial, err = e.sparseStart(*sparse, input.From, input.At)
		if err != nil {
			return Report{}, err
		}
		events = events[sort.Search(len(events), func(i int) bool { return !events[i].OccurredAt.Before(start) }):]
	}
	// 真实余额回放：每个边界保存数量快照，并收集外部流与已估值成交。
	h, err := e.replayFrom(events, book, cutoffs, initial)
	if err != nil {
		return Report{}, err
	}
	// 持仓使用 At 时点的实时估值；日收益使用各日边界的日终估值。
	positions, err := e.value(h.snapshots[input.At], book, input.At, false)
	if err != nil {
		return Report{}, err
	}
	boundaries := make(map[time.Time]Valuation)
	for t := input.From; !t.After(input.To); t = t.AddDate(0, 0, 1) {
		v, err := e.value(h.snapshots[t], book, t, true)
		if err != nil {
			return Report{}, err
		}
		boundaries[t] = v
	}
	r := Report{RulesVersion: e.rules.Version, AssetBasis: enum.MetricBasisAssetChange, TradeBasis: enum.MetricBasisPeriodAggregate, Positions: positions,
		Daily: []DailyPoint{}, AssetDaily: make(map[string][]DailyPoint), Trades: []TradePNL{}, Allocation: []Allocation{}}
	m := new(arithmetic)
	initialProduct := One()
	cumulative := &initialProduct
	assetCumulative := make(map[string]*Decimal)
	for _, asset := range e.assets {
		assetProduct := One()
		assetCumulative[asset] = &assetProduct
		r.AssetDaily[asset] = []DailyPoint{}
	}
	allIssues := []Issue{}
	// 每个 UTC 日都重新估值，包括无交易日；行情可能已过期，不能沿用昨日市值。
	// 日收益率以“期初权益 + 当日流入”为分母，再按日链接成累计收益率。
	for t := input.From; t.Before(input.To); t = t.AddDate(0, 0, 1) {
		next := t.AddDate(0, 0, 1)
		start, end := boundaries[t], boundaries[next]
		in, out := flowValues(m, h.flows, t, next, "")
		point := periodPoint(m, t, start.Equity, end.Equity, in, out, mergeIssues(start.Issues, end.Issues))
		cumulative = linkRate(m, cumulative, point.Rate)
		point.CumulativeRate = linkedValue(m, cumulative)
		r.Daily = append(r.Daily, point)
		allIssues = mergeIssues(allIssues, point.Issues)
		// 单资产序列独立估值、独立链接；账户收益率不能由资产收益率汇总得到。
		for i, asset := range e.assets {
			in, out := flowValues(m, h.flows, t, next, asset)
			sp, ep := start.Items[i], end.Items[i]
			issues := []Issue{}
			if sp.Status != enum.StatusComplete {
				issues = append(issues, Issue{asset, t, sp.Status})
			}
			if ep.Status != enum.StatusComplete {
				issues = append(issues, Issue{asset, next, ep.Status})
			}
			p := periodPoint(m, t, sp.Value, ep.Value, in, out, issues)
			assetCumulative[asset] = linkRate(m, assetCumulative[asset], p.Rate)
			p.CumulativeRate = linkedValue(m, assetCumulative[asset])
			r.AssetDaily[asset] = append(r.AssetDaily[asset], p)
		}
	}
	// 区间收益 = 期末 - 期初 - 流入 + 流出；累计收益率来自日收益链接，
	// 不是简单的期末/期初比值。
	start, end := boundaries[input.From], boundaries[input.To]
	in, out := flowValues(m, h.flows, input.From, input.To, "")
	r.Summary = Summary{From: input.From.Format(time.DateOnly), To: input.To.Format(time.DateOnly), Opening: start.Equity, Closing: end.Equity, In: in, Out: out,
		PNL: periodPNL(m, start.Equity, end.Equity, in, out), CumulativeRate: linkedValue(m, cumulative), RateMethod: enum.RateMethodDailyLinked, Issues: mergeIssues(allIssues, start.Issues, end.Issues)}
	r.Allocation, err = Allocations(positions)
	if err != nil {
		return Report{}, err
	}
	// 基准、交易统计和资产占比在账户收益之外独立计算；
	// 交易资产维度只汇总已算好的币对结果，不重新配对买卖。
	dailyAge := time.Duration(e.rules.DailyPriceMaxAgeSeconds) * time.Second
	r.BTC = benchmark(m, book, input.From, input.To, dailyAge)
	r.Trades, r.TradeTotals, err = e.tradePNL(h, book, start, input.From, input.To)
	if err != nil {
		return Report{}, err
	}

	r.RulesDigest, err = RulesDigest(e.rules)
	if err != nil {
		return Report{}, err
	}
	r.AllocationPolicy = e.rules.TradeAllocation.Policy
	r.ValueBasis = enum.ValueBasisQuoteConverted
	r.AssetTrades, err = AggregateTradesByAsset(r.Trades)
	if err != nil {
		return Report{}, err
	}

	if m.err != nil {
		return Report{}, fmt.Errorf("calculate report: %w", m.err)
	}
	return r, nil
}

func flowValues(m *arithmetic, flows []flow, from, to time.Time, asset string) (Decimal, Decimal) {
	var in, out Decimal
	for _, f := range flows {
		if f.at.Before(from) || !f.at.Before(to) || (asset != "" && f.asset != asset) {
			continue
		}
		if f.in {
			in = m.add(in, f.market)
		} else {
			out = m.add(out, f.market)
		}
	}
	return in, out
}

// periodPNL 计算期末减期初，再扣外部流入、加回外部流出，避免充提被误计为收益。
func periodPNL(m *arithmetic, start, end *Decimal, in, out Decimal) *Decimal {
	if start == nil || end == nil {
		return nil
	}
	pnl := m.add(m.sub(m.sub(*end, *start), in), out)
	return &pnl
}
func periodPoint(m *arithmetic, t time.Time, start, end *Decimal, in, out Decimal, issues []Issue) DailyPoint {
	p := DailyPoint{Date: t.Format(time.DateOnly), Opening: start, Closing: end, In: in, Out: out, PNL: periodPNL(m, start, end, in, out), Issues: issues}
	if p.PNL != nil && start != nil {
		// 日收益率分母为期初权益加当日流入；已知且为零时日收益率为零，未知仍为 nil。
		denom := m.add(*start, in)
		rate := Decimal{}
		if denom.Sign() > 0 {
			rate = m.quo(*p.PNL, denom)
		}
		p.Rate = &rate
	}
	return p
}

// linkRate 按日相乘累计收益因子；链中任何一天未知，后续同起点累计率也保持未知。
// 后续新查询窗口可从自己的起点重新链接，不能静默修复旧链。
func linkRate(m *arithmetic, product, rate *Decimal) *Decimal {
	if product == nil || rate == nil {
		return nil
	}
	linkedProduct := m.mul(*product, m.add(One(), *rate))
	return &linkedProduct
}
func linkedValue(m *arithmetic, product *Decimal) *Decimal {
	if product == nil {
		return nil
	}
	rate := m.sub(*product, One())
	return &rate
}
func mergeIssues(groups ...[]Issue) []Issue {
	out := []Issue{}
	seen := make(map[Issue]bool)
	for _, g := range groups {
		for _, i := range g {
			if !seen[i] {
				out = append(out, i)
				seen[i] = true
			}
		}
	}
	return out
}
func benchmark(m *arithmetic, book priceBook, from, to time.Time, age time.Duration) Benchmark {
	r := Benchmark{Issues: []Issue{}}
	start, _, s := book.lookup("BTC", from, age)
	end, _, t := book.lookup("BTC", to, age)
	if s == enum.StatusComplete {
		r.StartPrice = start
	} else {
		r.Issues = append(r.Issues, Issue{"BTC", from, s})
	}
	if t == enum.StatusComplete {
		r.EndPrice = end
	} else {
		r.Issues = append(r.Issues, Issue{"BTC", to, t})
	}
	if r.StartPrice != nil && r.EndPrice != nil {
		rate := m.quo(m.sub(*end, *start), *start)
		r.Rate = &rate
	}
	return r
}

// Allocations 只依赖一个时点的估值，也适用于空账户或仅有当日事件的账户。
func Allocations(positions Valuation) ([]Allocation, error) {
	m := new(arithmetic)
	rows := []Allocation{}
	for _, p := range positions.Items {
		row := Allocation{Asset: p.Asset, Value: p.Value}
		if positions.Equity != nil && positions.Equity.Sign() > 0 && p.Value != nil {
			ratio := m.quo(*p.Value, *positions.Equity)
			row.Ratio = &ratio
		}
		rows = append(rows, row)
	}
	return rows, m.err
}
