package pnl

import (
	"fmt"
	"sort"
	"time"
)

// Analyze is a deterministic offline reference. No data/version is persisted.
func (e *Engine) Analyze(input Input) (Report, error) { return e.analyze(input, nil) }
func (e *Engine) AnalyzeSparse(input Input, state SparseState) (Report, error) {
	return e.analyze(input, &state)
}
func (e *Engine) analyze(input Input, sparse *SparseState) (Report, error) {
	if !validTime(input.Now, input.Now) {
		return Report{}, invalid("INVALID_AT", "", "now")
	}
	if input.At.IsZero() {
		input.At = input.Now
	}
	input.Now = input.Now.UTC()
	if !validTime(input.At, input.Now) {
		return Report{}, invalid("INVALID_AT", "", "at")
	}
	if !validTime(input.From, input.Now) || !validTime(input.To, input.Now) || !input.From.Equal(day(input.From)) || !input.To.Equal(day(input.To)) || !input.From.Before(input.To) || input.To.Sub(input.From) > 366*24*time.Hour {
		return Report{}, invalid("INVALID_DATE_RANGE", "", "")
	}
	input.From = input.From.UTC()
	input.To = input.To.UTC()
	input.At = input.At.UTC()
	events, prices, err := e.effective(input)
	if err != nil {
		return Report{}, err
	}
	if len(events) == 0 {
		return Report{}, invalid("NO_EVENTS", "", "")
	}
	if input.From.Before(day(events[0].OccurredAt)) || input.At.Before(day(events[0].OccurredAt)) {
		return Report{}, invalid("BEFORE_ANALYSIS_START", "", "")
	}
	book := priceBook(prices)
	cutoffs := []time.Time{input.At}
	for t := input.From; !t.After(input.To); t = t.AddDate(0, 0, 1) {
		cutoffs = append(cutoffs, t)
	}
	var initial map[string]Decimal
	if sparse != nil {
		var start time.Time
		start, initial, err = e.sparseStart(*sparse, input.From, input.At)
		if err != nil {
			return Report{}, err
		}
		events = events[sort.Search(len(events), func(i int) bool { return !events[i].OccurredAt.Before(start) }):]
	}
	h, err := e.replayFrom(events, book, cutoffs, initial)
	if err != nil {
		return Report{}, err
	}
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
	r := Report{RulesVersion: e.rules.Version, AssetBasis: "ZENG_ASSET_CHANGE", TradeBasis: "ZENG_PERIOD_AGGREGATE", Positions: positions,
		Daily: []DailyPoint{}, AssetDaily: make(map[string][]DailyPoint), Trades: []TradePNL{}, Allocation: []Allocation{}}
	m := new(arithmetic)
	cumulative := amount(one())
	assetCumulative := make(map[string]*Decimal)
	for _, asset := range e.assets {
		assetCumulative[asset] = amount(one())
		r.AssetDaily[asset] = []DailyPoint{}
	}
	allIssues := []Issue{}
	for t := input.From; t.Before(input.To); t = t.AddDate(0, 0, 1) {
		next := t.AddDate(0, 0, 1)
		start, end := boundaries[t], boundaries[next]
		in, out := flowValues(m, h.flows, t, next, "")
		point := periodPoint(m, t, start.Equity, end.Equity, in, out, mergeIssues(start.Issues, end.Issues))
		cumulative = linkRate(m, cumulative, point.Rate)
		point.CumulativeRate = linkedValue(m, cumulative)
		r.Daily = append(r.Daily, point)
		allIssues = mergeIssues(allIssues, point.Issues)
		for i, asset := range e.assets {
			in, out := flowValues(m, h.flows, t, next, asset)
			sp, ep := start.Items[i], end.Items[i]
			issues := []Issue{}
			if sp.Status != "COMPLETE" {
				issues = append(issues, Issue{asset, t, sp.Status})
			}
			if ep.Status != "COMPLETE" {
				issues = append(issues, Issue{asset, next, ep.Status})
			}
			p := periodPoint(m, t, sp.Value, ep.Value, in, out, issues)
			assetCumulative[asset] = linkRate(m, assetCumulative[asset], p.Rate)
			p.CumulativeRate = linkedValue(m, assetCumulative[asset])
			r.AssetDaily[asset] = append(r.AssetDaily[asset], p)
		}
	}
	start, end := boundaries[input.From], boundaries[input.To]
	in, out := flowValues(m, h.flows, input.From, input.To, "")
	r.Summary = Summary{From: input.From.Format(time.DateOnly), To: input.To.Format(time.DateOnly), Opening: start.Equity, Closing: end.Equity, In: in, Out: out,
		PNL: periodPNL(m, start.Equity, end.Equity, in, out), CumulativeRate: linkedValue(m, cumulative), RateMethod: "ZENG_DAILY_LINKED", Issues: mergeIssues(allIssues, start.Issues, end.Issues)}
	r.Allocation, err = Allocations(positions)
	if err != nil {
		return Report{}, err
	}
	r.BTC = benchmark(m, book, input.From, input.To, e.age(true))
	r.Trades, r.TradeTotals, err = e.tradePNL(h, book, start, input.From, input.To)
	if err != nil {
		return Report{}, err
	}
	if e.rules.TradeAllocation != nil {
		r.RulesDigest, err = RulesDigest(e.rules)
		if err != nil {
			return Report{}, err
		}
		r.AllocationPolicy = e.rules.TradeAllocation.Policy
		r.ValueBasis = "QUOTE_CONVERTED"
		r.AssetTrades, err = AggregateTradesByAsset(r.Trades)
		if err != nil {
			return Report{}, err
		}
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
func periodPNL(m *arithmetic, start, end *Decimal, in, out Decimal) *Decimal {
	if start == nil || end == nil {
		return nil
	}
	return amount(m.add(m.sub(m.sub(*end, *start), in), out))
}
func periodPoint(m *arithmetic, t time.Time, start, end *Decimal, in, out Decimal, issues []Issue) DailyPoint {
	p := DailyPoint{Date: t.Format(time.DateOnly), Opening: start, Closing: end, In: in, Out: out, PNL: periodPNL(m, start, end, in, out), Issues: issues}
	if p.PNL != nil && start != nil {
		denom := m.add(*start, in)
		rate := Decimal{}
		if denom.Sign() > 0 {
			rate = m.quo(*p.PNL, denom)
		}
		p.Rate = amount(rate)
	}
	return p
}
func linkRate(m *arithmetic, product, rate *Decimal) *Decimal {
	if product == nil || rate == nil {
		return nil
	}
	return amount(m.mul(*product, m.add(one(), *rate)))
}
func linkedValue(m *arithmetic, product *Decimal) *Decimal {
	if product == nil {
		return nil
	}
	return amount(m.sub(*product, one()))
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
	if s == "COMPLETE" {
		r.StartPrice = start
	} else {
		r.Issues = append(r.Issues, Issue{"BTC", from, s})
	}
	if t == "COMPLETE" {
		r.EndPrice = end
	} else {
		r.Issues = append(r.Issues, Issue{"BTC", to, t})
	}
	if r.StartPrice != nil && r.EndPrice != nil {
		r.Rate = amount(m.quo(m.sub(*end, *start), *start))
	}
	return r
}

// Allocations needs only one point valuation, including empty/current-day accounts.
func Allocations(positions Valuation) ([]Allocation, error) {
	m := new(arithmetic)
	rows := []Allocation{}
	for _, p := range positions.Items {
		row := Allocation{Asset: p.Asset, Value: p.Value}
		if positions.Equity != nil && positions.Equity.Sign() > 0 && p.Value != nil {
			row.Ratio = amount(m.quo(*p.Value, *positions.Equity))
		}
		rows = append(rows, row)
	}
	return rows, m.err
}
