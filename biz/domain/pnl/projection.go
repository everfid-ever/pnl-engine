package pnl

import (
	"sort"
	"time"

	"github.com/everfid-ever/pnl-engine/types/enum"
	"github.com/everfid-ever/pnl-engine/types/errno"
)

// Project 返回完整替换结果；AppendProjection 返回新增日结果、重新绑定的种子检查点
// 及截至当前 UTC 日的后续检查点。状态字符串保留完整精度，Decimal 的 JSON 仅用于显示。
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

// AllocatedFlowsState 只累计 OPENING 和充提的统计流量。
// 查询周期开始时的已有持仓不进入这些计数，避免重复计入期初。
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

// Project 校验全部候选输入，包括尚未完成的当日事件。
// 输入历史不受 366 日查询上限截断；分配结果内存前先检查调用方的 maxRows 预算。
func (e *Engine) Project(events []Event, prices []Price, now time.Time, maxRows int) (Projection, error) {
	return e.project(events, prices, now, maxRows, nil, nil)
}

// project 是 Project/AppendProjection/ResumeProjection 的共同实现：
// 先确定有效修订和日边界，再回放真实余额，最后逐日估值并生成检查点。
// seed 非空时只计算检查点之后的区间；tail 非空表示持久化增量接续。
func (e *Engine) project(events []Event, prices []Price, now time.Time, maxRows int, seed *Checkpoint, tail *AppendInput) (Projection, error) {
	if !validTime(now, now) {
		return Projection{}, invalid(errno.ReasonInvalidAt, "", "now")
	}
	digest, err := RulesDigest(e.rules)
	if err != nil {
		return Projection{}, err
	}
	version := uint32(2)

	// 完整模式自行校验全部修订历史；增量模式接收仓储已选出的范围输入，
	// 但仍会校验撤销、时间边界和价格锚点。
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
		// 没有有效事件时返回空投影；若同时给了种子，说明覆盖范围自相矛盾。
		if seed != nil {
			return Projection{}, invalid(errno.ReasonInvalidCheckpoint, "", "coverage")
		}
		return p, nil
	}
	var from time.Time
	if tail == nil {
		// 完整投影从首条有效事件所在 UTC 日开始。
		from = day(ordered[0].OccurredAt)
	} else {
		// 增量投影沿用种子检查点的起点，保证发布边界连续。
		from = seed.From
	}
	p.From = &from
	width := len(e.assets) + len(e.rules.Symbols)
	if maxRows <= 0 {
		return Projection{}, invalid(errno.ReasonProjectionRows, "", "")
	}
	// 行预算按“日边界 × (资产 + 币对)”换算成最大日数，超限直接失败。
	cutoffs := []time.Time{}
	first := from
	if tail != nil {
		if int(p.Through.Sub(from)/(24*time.Hour))+1 > maxRows/width {
			return Projection{}, invalid(errno.ReasonProjectionRows, "", "")
		}
		// 增量只生成种子边界之后的日边界，不重算已发布前缀。
		first = seed.AsOf.AddDate(0, 0, 1)
	}
	for d := first; !d.After(p.Through); d = d.AddDate(0, 0, 1) {
		if len(cutoffs) >= maxRows/width {
			return Projection{}, invalid(errno.ReasonProjectionRows, "", "")
		}
		cutoffs = append(cutoffs, d)
	}
	book := priceBook(raw)
	fullOrdered := ordered
	var balances map[string]Decimal
	if seed != nil {
		// 接续前先证明种子可信：完整模式核对输入覆盖，尾部模式核对内部自洽；
		// 然后从检查点数量恢复起始余额。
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
			balances[row.Asset], _ = ParseState(row.State.Quantity)
		}
		// 只保留种子边界及之后的事件和日边界。
		first := sort.Search(len(ordered), func(i int) bool { return !ordered[i].OccurredAt.Before(seed.AsOf) })
		ordered = ordered[first:]
		first = sort.Search(len(cutoffs), func(i int) bool { return cutoffs[i].After(seed.AsOf) })
		cutoffs = cutoffs[first:]
	}
	// 回放得到每个日边界的真实余额快照，以及按时间排序的外部流和已估值成交。
	h, err := e.replayFrom(ordered, book, cutoffs, balances)
	if err != nil {
		return Projection{}, err
	}
	m := new(arithmetic)
	flowIndex, tradeIndex := 0, 0
	flowsByAsset := make(map[string]projectionFlows)
	symbols := make([]string, 0, len(e.rules.Symbols))
	// 每个币对维护独立统计桶；资产外部流稍后按固定权重分配进币对桶。
	tradesBySymbol := make(map[string]*projectionTrades)
	for symbol := range e.rules.Symbols {
		symbols = append(symbols, symbol)
		tradesBySymbol[symbol] = &projectionTrades{buyBase: new(Decimal), sellBase: new(Decimal), fees: map[string]Decimal{}, issues: []Issue{}}
	}
	sort.Strings(symbols)
	var previous *Valuation
	links := newCheckpointLinks(e.assets)
	previousHash := ""
	if seed != nil {
		// 从种子恢复累计流、上一日估值和收益链接，后续只推进增量。
		previous, err = e.restoreCheckpoint(*seed, flowsByAsset, tradesBySymbol, links)
		if err != nil {
			return Projection{}, err
		}
		previousHash = seed.Digest
	}
	coverage := ""
	if tail == nil {
		coverage, err = inputDigest(events, prices)
		if err != nil {
			return Projection{}, err
		}
	}
	if tail != nil {
		// 增量模式沿用仓储给出的新来源根，并把种子检查点重绑到目标版本和输入计数；
		// 金融状态本身仍由下方逐日推进得到。
		coverage = tail.InputDigest
		p.InputRoot = coverage
		rebound := *seed
		baseVersion := seed.Source.BaseVersion
		rebound.Source = &CheckpointSource{Version: tail.Version, BaseVersion: baseVersion, Format: AppendCoverageFormat}
		rebound.InputDigest, rebound.EventRecords, rebound.PriceRecords = coverage, tail.EventRecords, tail.PriceRecords
		rebound.Digest, _, err = CheckpointDigest(rebound)
		if err != nil {
			return Projection{}, err
		}
		p.Checkpoints = []Checkpoint{rebound}
		previousHash = rebound.Digest
	}
	// 投影按日终价格口径估值。
	dailyAge := time.Duration(e.rules.DailyPriceMaxAgeSeconds) * time.Second
	checkpointBytes := 0
	for _, at := range cutoffs {
		// 每个边界的累计状态 = 上一日累计 + 严格早于该边界的事件/成交；
		// 保存上一日流值用于计算当日差。
		previousFlows := make(map[string]projectionFlows, len(flowsByAsset))
		for a, f := range flowsByAsset {
			previousFlows[a] = f
		}
		// 先吸收外部流：资产层保存实际市值，交易统计层保存固定权重分配后的成本。
		// 查询时取累计差，再加一次查询期初持仓，避免逐日重复注入期初。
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

			flowValue := f.statistic
			parts, err := e.allocate(f.asset, f.quantity, &flowValue)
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

			flowIndex++
		}
		// 再吸收成交：只进入所属币对，买卖数量、原币成交额和基础币诊断
		// 分别累计，不能跨币对重新配对。
		for tradeIndex < len(h.trades) && h.trades[tradeIndex].at.Before(at) {
			v := h.trades[tradeIndex]
			t := v.trade
			sum := tradesBySymbol[t.Symbol]
			market := v.baseValue
			quoteValue := v.quoteValue

			sum.issues = mergeIssues(sum.issues, v.issues)

			if t.Side == enum.SideBuy {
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
			if t.FeeCategory == enum.FeePT {
				sum.pt = m.add(sum.pt, v.feeValue)
			}
			tradeIndex++
		}
		// 每个日边界都重新估值；缺价只标记问题，不能沿用昨日市值或补零。
		valuation, err := e.value(h.snapshots[at], book, at, true)
		if err != nil {
			return Projection{}, err
		}
		for i, pos := range valuation.Items {
			f := flowsByAsset[pos.Asset]
			state := AssetState{SchemaVersion: version, RulesVersion: e.rules.Version, AsOf: at, Quantity: pos.Quantity.String(), Value: exact(pos.Value), MarkPrice: exact(pos.Mark), MarkAt: pos.MarkAt, InAmount: f.inQ.String(), OutAmount: f.outQ.String(), InValue: f.inV.String(), OutValue: f.outV.String(), Issues: []Issue{}}

			state.RulesDigest = digest

			if pos.Status != enum.StatusComplete {
				state.Issues = append(state.Issues, Issue{pos.Asset, at, pos.Status})
			}
			row := AssetSnapshot{Asset: pos.Asset, AsOf: at, Quantity: pos.Quantity, Value: pos.Value, State: state}
			if previous != nil {
				// 资产日收益 = 期末市值 - 期初市值 - 当日净流入；
				// 它用于资产序列，和账户日收益链接口径不同。
				old := previousFlows[pos.Asset]
				row.DailyPNL = periodPNL(m, previous.Items[i].Value, pos.Value, m.sub(f.inV, old.inV), m.sub(f.outV, old.outV))
			}
			p.Assets = append(p.Assets, row)
		}
		// 交易状态保存累计统计量、分币种费用、价格状态和分配流，
		// 使增量接续无需重新读取全部历史成交。
		for _, symbol := range symbols {
			cfg := e.rules.Symbols[symbol]
			sum := tradesBySymbol[symbol]
			fees := make(map[string]string, len(sum.fees))
			for a, q := range sum.fees {
				fees[a] = q.String()
			}
			mark, markAt, status := book.lookup(cfg.Base, at, dailyAge)
			if status != enum.StatusComplete {
				mark = nil
			}
			state := TradeState{SchemaVersion: version, RulesVersion: e.rules.Version, AsOf: at, BuyQuantity: sum.buyQ.String(), BuyQuoteAmount: sum.buyQuote.String(), BuyQuoteValue: sum.buyV.String(), BuyBaseValue: exact(sum.buyBase), SellQuantity: sum.sellQ.String(), SellQuoteAmount: sum.sellQuote.String(), SellQuoteValue: sum.sellV.String(), SellBaseValue: exact(sum.sellBase), Fees: fees, FeeValue: sum.fee.String(), PTFeeValue: sum.pt.String(), LastPrice: exact(mark), MarkAt: markAt, PriceStatus: status, BaseValueIssues: append([]Issue{}, sum.issues...)}

			f := sum.allocated
			state.RulesDigest = digest
			state.AllocationPolicy = e.rules.TradeAllocation.Policy
			state.AllocatedFlows = &AllocatedFlowsState{InQuantity: f.inQ.String(), InValue: f.inV.String(), OutQuantity: f.outQ.String(), OutValue: f.outV.String()}

			p.Trades = append(p.Trades, TradeSnapshot{Symbol: symbol, Base: cfg.Base, Quote: cfg.Quote, AsOf: at, State: state})
		}

		// 收益链接按日推进；结果行允许稀疏压缩，但每个日边界的精确状态、
		// 游标和收益链接都会进入检查点，保证可精确恢复。
		links.advance(m, previous, valuation, previousFlows, flowsByAsset)
		cp, size, err := e.makeCheckpoint(p, at, fullOrdered, len(events), len(prices), book, coverage, previousHash, links)
		if err != nil {
			return Projection{}, err
		}
		if tail != nil {
			// 增量检查点的覆盖计数 = 种子计数 + 本段新增有效事件，
			// 并绑定到本次目标发布版本。
			n, cursor := checkpointCursor(fullOrdered, at)
			cp.EffectiveEvents = seed.EffectiveEvents + n
			if cursor == nil {
				cursor = seed.Cursor
			}
			cp.Cursor = cursor
			cp.Source = &CheckpointSource{Version: tail.Version, BaseVersion: p.Checkpoints[0].Source.BaseVersion, Format: AppendCoverageFormat}
			cp.EventRecords, cp.PriceRecords = tail.EventRecords, tail.PriceRecords
			cp.Digest, size, err = CheckpointDigest(cp)
			if err != nil || size > MaxCheckpointBytes {
				return Projection{}, invalid(errno.ReasonCheckpointSize, "", "")
			}
		}
		checkpointBytes += size
		if checkpointBytes > MaxCheckpointTotalBytes {
			return Projection{}, invalid(errno.ReasonCheckpointSize, "", "")
		}
		p.Checkpoints = append(p.Checkpoints, cp)
		previousHash = cp.Digest

		previous = &valuation
	}
	if m.err != nil {
		return Projection{}, m.err
	}
	return p, nil
}

// Positions 只计算指定时点持仓，不虚构查询周期或交易统计。
func (e *Engine) Positions(events []Event, prices []Price, now, at time.Time) (Valuation, error) {
	return e.positions(events, prices, now, at, nil)
}
func (e *Engine) PositionsSparse(events []Event, prices []Price, now, at time.Time, state SparseState) (Valuation, error) {
	return e.positions(events, prices, now, at, &state)
}

// positions 是 Positions/PositionsSparse 的共同实现：只计算指定时点持仓，
// 不构造查询周期或交易统计。稀疏模式从已发布状态恢复起始数量。
func (e *Engine) positions(events []Event, prices []Price, now, at time.Time, sparse *SparseState) (Valuation, error) {
	if !validTime(now, now) || !validTime(at, now) {
		return Valuation{}, invalid(errno.ReasonInvalidAt, "", "")
	}
	// 先做全量修订校验，得到有效事件和价格簿。
	ordered, raw, err := e.effective(Input{Now: now, Events: events, Prices: prices})
	if err != nil {
		return Valuation{}, err
	}
	if len(ordered) == 0 {
		return Valuation{At: at, Equity: new(Decimal), Items: []Position{}, Issues: []Issue{}}, nil
	}
	// 截止点早于首条事件时没有可回放的余额起点，不能返回零持仓。
	if at.Before(day(ordered[0].OccurredAt)) {
		return Valuation{}, invalid(errno.ReasonBeforeAnalysisStart, "", "")
	}
	book := priceBook(raw)
	var initial map[string]Decimal
	if sparse != nil {
		// 从已发布边界恢复到不晚于 at 的数量，只回放恢复点之后的事件。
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
