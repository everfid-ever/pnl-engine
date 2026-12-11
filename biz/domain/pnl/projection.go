package pnl

import "time"

// Projection is a full replacement of derived rows through the current UTC day.
// State strings preserve internal precision; Decimal's JSON output is display-only.
type Projection struct {
	From    *time.Time
	Through time.Time
	Assets  []AssetSnapshot
	Trades  []TradeSnapshot
}
type AssetSnapshot struct {
	Asset           string
	AsOf            time.Time
	Quantity        Decimal
	Value, DailyPNL *Decimal
	State           AssetState
}
type AssetState struct {
	RulesDigest   string     `json:"rules_digest,omitempty"`
	SchemaVersion uint32     `json:"state_schema_version"`
	RulesVersion  string     `json:"rules_version"`
	AsOf          time.Time  `json:"as_of"`
	Quantity      string     `json:"quantity"`
	Value         *string    `json:"value_usdt"`
	MarkPrice     *string    `json:"mark_price_usdt"`
	MarkAt        *time.Time `json:"mark_at"`
	InAmount      string     `json:"cum_external_in_amount"`
	OutAmount     string     `json:"cum_external_out_amount"`
	InValue       string     `json:"cum_external_in_value_usdt"`
	OutValue      string     `json:"cum_external_out_value_usdt"`
	Issues        []Issue    `json:"issues"`
}
type TradeSnapshot struct {
	Symbol, Base, Quote string
	AsOf                time.Time
	State               TradeState
}

// AllocatedFlowsState contains only cumulative OPENING/transfer statistics.
// Period-opening holdings never enter these counters.
type AllocatedFlowsState struct {
	InQuantity  string `json:"cum_in_base_amount"`
	InValue     string `json:"cum_in_value_usdt"`
	OutQuantity string `json:"cum_out_base_amount"`
	OutValue    string `json:"cum_out_value_usdt"`
}
type TradeState struct {
	RulesDigest      string               `json:"rules_digest,omitempty"`
	AllocationPolicy string               `json:"allocation_policy,omitempty"`
	AllocatedFlows   *AllocatedFlowsState `json:"allocated_flows,omitempty"`
	SchemaVersion    uint32               `json:"state_schema_version"`
	RulesVersion     string               `json:"rules_version"`
	AsOf             time.Time            `json:"as_of"`
	BuyQuantity      string               `json:"cum_buy_base_amount"`
	BuyQuoteAmount   string               `json:"cum_buy_quote_amount"`
	BuyQuoteValue    string               `json:"cum_buy_quote_value_usdt"`
	BuyBaseValue     *string              `json:"cum_buy_base_value_usdt"`
	SellQuantity     string               `json:"cum_sell_base_amount"`
	SellQuoteAmount  string               `json:"cum_sell_quote_amount"`
	SellQuoteValue   string               `json:"cum_sell_quote_value_usdt"`
	SellBaseValue    *string              `json:"cum_sell_base_value_usdt"`
	Fees             map[string]string    `json:"fees_by_asset"`
	FeeValue         string               `json:"cum_fee_value_usdt"`
	PTFeeValue       string               `json:"cum_pt_fee_value_usdt"`
	LastPrice        *string              `json:"last_price_usdt"`
	MarkAt           *time.Time           `json:"mark_at"`
	PriceStatus      string               `json:"price_status"`
	BaseValueIssues  []Issue              `json:"base_value_issues"`
}

func exact(d *Decimal) *string {
	if d == nil {
		return nil
	}
	s := d.String()
	return &s
}

// Project validates the entire candidate, including current-day events. It does
// not require completed days and never applies the 366-day query limit to input.
// maxRows is a caller-owned resource budget, checked before allocating results.
func (e *Engine) Project(events []Event, prices []Price, now time.Time, maxRows int) (Projection, error) {
	if e.rules.TradeAllocation != nil {
		return Projection{}, ErrRulesNotImplemented
	}
	if !validTime(now, now) {
		return Projection{}, invalid("INVALID_AT", "", "now")
	}
	ordered, raw, err := e.effective(Input{Now: now, Events: events, Prices: prices})
	if err != nil {
		return Projection{}, err
	}
	p := Projection{Through: day(now), Assets: []AssetSnapshot{}, Trades: []TradeSnapshot{}}
	if len(ordered) == 0 {
		return p, nil
	}
	from := day(ordered[0].OccurredAt)
	p.From = &from
	width := len(e.assets) + len(e.rules.Symbols)
	if maxRows <= 0 {
		return Projection{}, invalid("PROJECTION_ROWS", "", "")
	}
	cutoffs := []time.Time{}
	for d := from; !d.After(p.Through); d = d.AddDate(0, 0, 1) {
		if len(cutoffs) >= maxRows/width {
			return Projection{}, invalid("PROJECTION_ROWS", "", "")
		}
		cutoffs = append(cutoffs, d)
	}
	book := priceBook(raw)
	h, err := e.replay(ordered, book, cutoffs)
	if err != nil {
		return Projection{}, err
	}
	m := new(arithmetic)
	flowIndex, tradeIndex := 0, 0
	type flows struct{ inQ, outQ, inV, outV Decimal }
	flowsByAsset := make(map[string]flows)
	type trades struct {
		buyQ, buyV, sellQ, sellV, fee, pt Decimal
		buyBase, sellBase                 *Decimal
		fees                              map[string]Decimal
		issues                            []Issue
	}
	tradesByAsset := make(map[string]*trades)
	for _, asset := range e.assets {
		if asset != "USDT" {
			tradesByAsset[asset] = &trades{buyBase: amount(Decimal{}), sellBase: amount(Decimal{}), fees: make(map[string]Decimal), issues: []Issue{}}
		}
	}
	var previous *Valuation
	for _, at := range cutoffs {
		previousFlows := make(map[string]flows, len(flowsByAsset))
		for a, f := range flowsByAsset {
			previousFlows[a] = f
		}
		for flowIndex < len(h.flows) && h.flows[flowIndex].at.Before(at) {
			f := h.flows[flowIndex]
			sum := flowsByAsset[f.asset]
			if f.in {
				sum.inQ = m.add(sum.inQ, f.quantity)
				sum.inV = m.add(sum.inV, f.market)
			} else {
				sum.outQ = m.add(sum.outQ, f.quantity)
				sum.outV = m.add(sum.outV, f.market)
			}
			flowsByAsset[f.asset] = sum
			flowIndex++
		}
		for tradeIndex < len(h.trades) && h.trades[tradeIndex].at.Before(at) {
			v := h.trades[tradeIndex]
			t := v.trade
			sum := tradesByAsset[v.asset]
			mark, _, status := book.lookup(v.asset, v.at, e.age(false))
			var market *Decimal
			if status == "COMPLETE" {
				market = amount(m.mul(t.Quantity, *mark))
			} else {
				sum.issues = mergeIssues(sum.issues, []Issue{{v.asset, v.at, status}})
			}
			if t.Side == "BUY" {
				sum.buyQ = m.add(sum.buyQ, t.Quantity)
				sum.buyV = m.add(sum.buyV, t.QuoteAmount)
				sum.buyBase = m.nullableSum(sum.buyBase, market)
			} else {
				sum.sellQ = m.add(sum.sellQ, t.Quantity)
				sum.sellV = m.add(sum.sellV, t.QuoteAmount)
				sum.sellBase = m.nullableSum(sum.sellBase, market)
			}
			sum.fees[t.FeeAsset] = m.add(sum.fees[t.FeeAsset], t.FeeAmount)
			sum.fee = m.add(sum.fee, v.feeValue)
			if t.FeeCategory == "PT" {
				sum.pt = m.add(sum.pt, v.feeValue)
			}
			tradeIndex++
		}
		valuation, err := e.value(h.snapshots[at], book, at, true)
		if err != nil {
			return Projection{}, err
		}
		for i, pos := range valuation.Items {
			f := flowsByAsset[pos.Asset]
			state := AssetState{SchemaVersion: 1, RulesVersion: e.rules.Version, AsOf: at, Quantity: pos.Quantity.String(), Value: exact(pos.Value), MarkPrice: exact(pos.Mark), MarkAt: pos.MarkAt,
				InAmount: f.inQ.String(), OutAmount: f.outQ.String(), InValue: f.inV.String(), OutValue: f.outV.String(), Issues: []Issue{}}
			if pos.Status != "COMPLETE" {
				state.Issues = append(state.Issues, Issue{pos.Asset, at, pos.Status})
			}
			row := AssetSnapshot{Asset: pos.Asset, AsOf: at, Quantity: pos.Quantity, Value: pos.Value, State: state}
			if previous != nil {
				old := previousFlows[pos.Asset]
				row.DailyPNL = periodPNL(m, previous.Items[i].Value, pos.Value, m.sub(f.inV, old.inV), m.sub(f.outV, old.outV))
			}
			p.Assets = append(p.Assets, row)
			if pos.Asset != "USDT" {
				sum := tradesByAsset[pos.Asset]
				fees := make(map[string]string, len(sum.fees))
				for a, q := range sum.fees {
					fees[a] = q.String()
				}
				mark, markAt, status := book.lookup(pos.Asset, at, e.age(true))
				if status != "COMPLETE" {
					mark = nil
				}
				state := TradeState{SchemaVersion: 1, RulesVersion: e.rules.Version, AsOf: at, BuyQuantity: sum.buyQ.String(), BuyQuoteAmount: sum.buyV.String(), BuyQuoteValue: sum.buyV.String(), BuyBaseValue: exact(sum.buyBase),
					SellQuantity: sum.sellQ.String(), SellQuoteAmount: sum.sellV.String(), SellQuoteValue: sum.sellV.String(), SellBaseValue: exact(sum.sellBase), Fees: fees, FeeValue: sum.fee.String(), PTFeeValue: sum.pt.String(), LastPrice: exact(mark), MarkAt: markAt, PriceStatus: status, BaseValueIssues: append([]Issue{}, sum.issues...)}
				p.Trades = append(p.Trades, TradeSnapshot{Symbol: e.symbolByBase[pos.Asset], Base: pos.Asset, Quote: "USDT", AsOf: at, State: state})
			}
		}
		previous = &valuation
	}
	return p, m.err
}

// Positions supports a point-in-time query without inventing a period or trades.
func (e *Engine) Positions(events []Event, prices []Price, now, at time.Time) (Valuation, error) {
	if !validTime(now, now) || !validTime(at, now) {
		return Valuation{}, invalid("INVALID_AT", "", "")
	}
	ordered, raw, err := e.effective(Input{Now: now, Events: events, Prices: prices})
	if err != nil {
		return Valuation{}, err
	}
	if len(ordered) == 0 {
		return Valuation{At: at, Equity: amount(Decimal{}), Items: []Position{}, Issues: []Issue{}}, nil
	}
	if at.Before(day(ordered[0].OccurredAt)) {
		return Valuation{}, invalid("BEFORE_ANALYSIS_START", "", "")
	}
	book := priceBook(raw)
	h, err := e.replay(ordered, book, []time.Time{at})
	if err != nil {
		return Valuation{}, err
	}
	return e.value(h.snapshots[at.UTC()], book, at, false)
}
