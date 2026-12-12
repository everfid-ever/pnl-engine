package pnl

import (
	"sort"
	"time"
)

// Project returns a full replacement; AppendProjection returns new daily rows
// plus the rebound seed checkpoint and successors through the current UTC day.
// State strings preserve internal precision; Decimal's JSON output is display-only.
type Projection struct {
	InputRoot     string
	Checkpoints   []Checkpoint
	SchemaVersion uint32
	RulesDigest   string
	From          *time.Time
	Through       time.Time
	Assets        []AssetSnapshot
	Trades        []TradeSnapshot
}
type projectionFlows struct{ inQ, outQ, inV, outV Decimal }
type projectionTrades struct {
	buyQ, buyQuote, buyV, sellQ, sellQuote, sellV, fee, pt Decimal
	buyBase, sellBase                                      *Decimal
	fees                                                   map[string]Decimal
	issues                                                 []Issue
	allocated                                              projectionFlows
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
	return e.project(events, prices, now, maxRows, nil, nil)
}

func (e *Engine) project(events []Event, prices []Price, now time.Time, maxRows int, seed *Checkpoint, tail *AppendInput) (Projection, error) {
	if !validTime(now, now) {
		return Projection{}, invalid("INVALID_AT", "", "now")
	}
	digest, err := RulesDigest(e.rules)
	if err != nil {
		return Projection{}, err
	}
	version := uint32(1)
	multi := e.rules.TradeAllocation != nil
	if multi {
		version = 2
	}
	var ordered []Event
	var raw map[string][]Price
	if tail == nil {
		ordered, raw, err = e.effective(Input{Now: now, Events: events, Prices: prices})
	} else {
		ordered, raw, err = e.effectiveTail(*tail)
	}
	if err != nil {
		return Projection{}, err
	}
	p := Projection{SchemaVersion: version, RulesDigest: digest, Through: day(now), Assets: []AssetSnapshot{}, Trades: []TradeSnapshot{}}
	if len(ordered) == 0 && tail == nil {
		if seed != nil {
			return Projection{}, invalid("INVALID_CHECKPOINT", "", "coverage")
		}
		return p, nil
	}
	var from time.Time
	if tail == nil {
		from = day(ordered[0].OccurredAt)
	} else {
		from = seed.From
	}
	p.From = &from
	width := len(e.assets) + len(e.rules.Symbols)
	if maxRows <= 0 {
		return Projection{}, invalid("PROJECTION_ROWS", "", "")
	}
	cutoffs := []time.Time{}
	first := from
	if tail != nil {
		if int(p.Through.Sub(from)/(24*time.Hour))+1 > maxRows/width {
			return Projection{}, invalid("PROJECTION_ROWS", "", "")
		}
		first = seed.AsOf.AddDate(0, 0, 1)
	}
	for d := first; !d.After(p.Through); d = d.AddDate(0, 0, 1) {
		if len(cutoffs) >= maxRows/width {
			return Projection{}, invalid("PROJECTION_ROWS", "", "")
		}
		cutoffs = append(cutoffs, d)
	}
	book := priceBook(raw)
	fullOrdered := ordered
	var balances map[string]Decimal
	if seed != nil {
		var err error
		if tail == nil {
			err = e.validateCheckpoint(*seed, events, prices, ordered, book, now)
		} else {
			err = e.validateCheckpointState(*seed, book, now)
		}
		if err != nil {
			return Projection{}, err
		}
		balances = make(map[string]Decimal)
		for _, row := range seed.Assets {
			balances[row.Asset], _ = stateDecimal(row.State.Quantity)
		}
		first := sort.Search(len(ordered), func(i int) bool { return !ordered[i].OccurredAt.Before(seed.AsOf) })
		ordered = ordered[first:]
		first = sort.Search(len(cutoffs), func(i int) bool { return cutoffs[i].After(seed.AsOf) })
		cutoffs = cutoffs[first:]
	}
	h, err := e.replayFrom(ordered, book, cutoffs, balances)
	if err != nil {
		return Projection{}, err
	}
	m := new(arithmetic)
	flowIndex, tradeIndex := 0, 0
	flowsByAsset := make(map[string]projectionFlows)
	symbols := make([]string, 0, len(e.rules.Symbols))
	tradesBySymbol := make(map[string]*projectionTrades)
	for symbol := range e.rules.Symbols {
		symbols = append(symbols, symbol)
		tradesBySymbol[symbol] = &projectionTrades{buyBase: amount(Decimal{}), sellBase: amount(Decimal{}), fees: map[string]Decimal{}, issues: []Issue{}}
	}
	sort.Strings(symbols)
	var previous *Valuation
	links := newCheckpointLinks(e.assets)
	previousHash := ""
	if seed != nil {
		previous, err = e.restoreCheckpoint(*seed, flowsByAsset, tradesBySymbol, links)
		if err != nil {
			return Projection{}, err
		}
		previousHash = seed.Digest
	}
	coverage := ""
	if multi && tail == nil {
		coverage, err = inputDigest(events, prices)
		if err != nil {
			return Projection{}, err
		}
	}
	if tail != nil {
		coverage = tail.InputDigest
		p.InputRoot = coverage
		rebound := *seed
		rebound.SchemaVersion = AppendCheckpointSchema
		baseVersion := tail.Version
		if seed.Source != nil {
			baseVersion = seed.Source.BaseVersion
		}
		rebound.Source = &CheckpointSource{Version: tail.Version, BaseVersion: baseVersion, Format: AppendCoverageFormat}
		rebound.InputDigest, rebound.EventRecords, rebound.PriceRecords = coverage, tail.EventRecords, tail.PriceRecords
		rebound.Digest, _, err = CheckpointDigest(rebound)
		if err != nil {
			return Projection{}, err
		}
		p.Checkpoints = []Checkpoint{rebound}
		previousHash = rebound.Digest
	}
	checkpointBytes := 0
	for _, at := range cutoffs {
		previousFlows := make(map[string]projectionFlows, len(flowsByAsset))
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
			if multi {
				parts, err := e.allocate(f.asset, f.quantity, amount(f.statistic))
				if err != nil {
					return Projection{}, err
				}
				for _, symbol := range symbols {
					part, ok := parts[symbol]
					if !ok {
						continue
					}
					sum := &tradesBySymbol[symbol].allocated
					if f.in {
						sum.inQ = m.add(sum.inQ, part.quantity)
						sum.inV = m.add(sum.inV, *part.value)
					} else {
						sum.outQ = m.add(sum.outQ, part.quantity)
						sum.outV = m.add(sum.outV, *part.value)
					}
				}
			}
			flowIndex++
		}
		for tradeIndex < len(h.trades) && h.trades[tradeIndex].at.Before(at) {
			v := h.trades[tradeIndex]
			t := v.trade
			sum := tradesBySymbol[t.Symbol]
			market := v.baseValue
			quoteValue := v.quoteValue
			if multi {
				sum.issues = mergeIssues(sum.issues, v.issues)
			} else {
				quoteValue = t.QuoteAmount
				mark, _, status := book.lookup(v.asset, v.at, e.age(false))
				if status == "COMPLETE" {
					market = amount(m.mul(t.Quantity, *mark))
				} else {
					sum.issues = mergeIssues(sum.issues, []Issue{{v.asset, v.at, status}})
				}
			}
			if t.Side == "BUY" {
				sum.buyQ = m.add(sum.buyQ, t.Quantity)
				sum.buyQuote = m.add(sum.buyQuote, t.QuoteAmount)
				sum.buyV = m.add(sum.buyV, quoteValue)
				sum.buyBase = m.nullableSum(sum.buyBase, market)
			} else {
				sum.sellQ = m.add(sum.sellQ, t.Quantity)
				sum.sellQuote = m.add(sum.sellQuote, t.QuoteAmount)
				sum.sellV = m.add(sum.sellV, quoteValue)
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
			state := AssetState{SchemaVersion: version, RulesVersion: e.rules.Version, AsOf: at, Quantity: pos.Quantity.String(), Value: exact(pos.Value), MarkPrice: exact(pos.Mark), MarkAt: pos.MarkAt, InAmount: f.inQ.String(), OutAmount: f.outQ.String(), InValue: f.inV.String(), OutValue: f.outV.String(), Issues: []Issue{}}
			if multi {
				state.RulesDigest = digest
			}
			if pos.Status != "COMPLETE" {
				state.Issues = append(state.Issues, Issue{pos.Asset, at, pos.Status})
			}
			row := AssetSnapshot{Asset: pos.Asset, AsOf: at, Quantity: pos.Quantity, Value: pos.Value, State: state}
			if previous != nil {
				old := previousFlows[pos.Asset]
				row.DailyPNL = periodPNL(m, previous.Items[i].Value, pos.Value, m.sub(f.inV, old.inV), m.sub(f.outV, old.outV))
			}
			p.Assets = append(p.Assets, row)
		}
		for _, symbol := range symbols {
			cfg := e.rules.Symbols[symbol]
			sum := tradesBySymbol[symbol]
			fees := make(map[string]string, len(sum.fees))
			for a, q := range sum.fees {
				fees[a] = q.String()
			}
			mark, markAt, status := book.lookup(cfg.Base, at, e.age(true))
			if status != "COMPLETE" {
				mark = nil
			}
			state := TradeState{SchemaVersion: version, RulesVersion: e.rules.Version, AsOf: at, BuyQuantity: sum.buyQ.String(), BuyQuoteAmount: sum.buyQuote.String(), BuyQuoteValue: sum.buyV.String(), BuyBaseValue: exact(sum.buyBase), SellQuantity: sum.sellQ.String(), SellQuoteAmount: sum.sellQuote.String(), SellQuoteValue: sum.sellV.String(), SellBaseValue: exact(sum.sellBase), Fees: fees, FeeValue: sum.fee.String(), PTFeeValue: sum.pt.String(), LastPrice: exact(mark), MarkAt: markAt, PriceStatus: status, BaseValueIssues: append([]Issue{}, sum.issues...)}
			if multi {
				f := sum.allocated
				state.RulesDigest = digest
				state.AllocationPolicy = e.rules.TradeAllocation.Policy
				state.AllocatedFlows = &AllocatedFlowsState{InQuantity: f.inQ.String(), InValue: f.inV.String(), OutQuantity: f.outQ.String(), OutValue: f.outV.String()}
			}
			p.Trades = append(p.Trades, TradeSnapshot{Symbol: symbol, Base: cfg.Base, Quote: cfg.Quote, AsOf: at, State: state})
		}
		if multi {
			links.advance(m, previous, valuation, previousFlows, flowsByAsset)
			cp, size, err := e.makeCheckpoint(p, at, fullOrdered, len(events), len(prices), book, coverage, previousHash, links)
			if err != nil {
				return Projection{}, err
			}
			if tail != nil {
				n, cursor := checkpointCursor(fullOrdered, at)
				cp.EffectiveEvents = seed.EffectiveEvents + n
				if cursor == nil {
					cursor = seed.Cursor
				}
				cp.Cursor = cursor
				cp.SchemaVersion = AppendCheckpointSchema
				cp.Source = &CheckpointSource{Version: tail.Version, BaseVersion: p.Checkpoints[0].Source.BaseVersion, Format: AppendCoverageFormat}
				cp.EventRecords, cp.PriceRecords = tail.EventRecords, tail.PriceRecords
				cp.Digest, size, err = CheckpointDigest(cp)
				if err != nil || size > MaxCheckpointBytes {
					return Projection{}, invalid("CHECKPOINT_SIZE", "", "")
				}
			}
			checkpointBytes += size
			if checkpointBytes > MaxCheckpointTotalBytes {
				return Projection{}, invalid("CHECKPOINT_SIZE", "", "")
			}
			p.Checkpoints = append(p.Checkpoints, cp)
			previousHash = cp.Digest
		}
		previous = &valuation
	}
	if m.err != nil {
		return Projection{}, m.err
	}
	return p, nil
}

// Positions supports a point-in-time query without inventing a period or trades.
func (e *Engine) Positions(events []Event, prices []Price, now, at time.Time) (Valuation, error) {
	return e.positions(events, prices, now, at, nil)
}
func (e *Engine) PositionsSparse(events []Event, prices []Price, now, at time.Time, state SparseState) (Valuation, error) {
	return e.positions(events, prices, now, at, &state)
}
func (e *Engine) positions(events []Event, prices []Price, now, at time.Time, sparse *SparseState) (Valuation, error) {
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
	var initial map[string]Decimal
	if sparse != nil {
		start, balances, err := e.sparseStart(*sparse, day(at), at)
		if err != nil {
			return Valuation{}, err
		}
		initial = balances
		ordered = ordered[sort.Search(len(ordered), func(i int) bool { return !ordered[i].OccurredAt.Before(start) }):]
	}
	h, err := e.replayFrom(ordered, book, []time.Time{at}, initial)
	if err != nil {
		return Valuation{}, err
	}
	return e.value(h.snapshots[at.UTC()], book, at, false)
}
