package pnl

import (
	"reflect"
	"sort"
	"time"

	"github.com/everfid-ever/pnl-engine/types/enum"
	"github.com/everfid-ever/pnl-engine/types/errno"
)

// ResumeProjection 从可信边界接续，只返回该边界之后的结果，并校验当日余额。
// 此入口仍校验完整输入集合，不代表 SQL 范围读取或普通追加优化。
func (e *Engine) ResumeProjection(events []Event, prices []Price, now time.Time, maxRows int, cp Checkpoint) (Projection, error) {
	return e.project(events, prices, now, maxRows, &cp, nil)
}

// validateCheckpoint 校验检查点的摘要、规则身份、日边界、输入覆盖、
// 价格锚点、维度和内部状态；任何一项不符都不能作为接续起点。
func (e *Engine) validateCheckpoint(cp Checkpoint, events []Event, prices []Price, ordered []Event, book priceBook, now time.Time) error {
	bad := func(field string) error { return invalid(errno.ReasonInvalidCheckpoint, "", field) }
	digest, size, err := CheckpointDigest(cp)
	if err != nil || size > MaxCheckpointBytes || cp.Digest != digest {
		return bad("checksum")
	}
	rules, err := RulesDigest(e.rules)
	if err != nil {
		return err
	}
	if cp.Source != nil || cp.SchemaVersion != CheckpointSchema || cp.ProjectionSchema != 2 || cp.RulesVersion != e.rules.Version || cp.RulesDigest != rules {
		return bad("identity")
	}
	if len(ordered) == 0 || !cp.From.Equal(day(ordered[0].OccurredAt)) || !cp.AsOf.Equal(day(cp.AsOf)) || cp.AsOf.Before(cp.From) || cp.AsOf.After(day(now)) {
		return bad("boundary")
	}
	coverage, err := inputDigest(events, prices)
	if err != nil {
		return err
	}
	n, cursor := checkpointCursor(ordered, cp.AsOf)
	if cp.InputDigest != coverage || cp.EventRecords != len(events) || cp.PriceRecords != len(prices) || cp.EffectiveEvents != n || !reflect.DeepEqual(cp.Cursor, cursor) {
		return bad("coverage")
	}
	if !reflect.DeepEqual(cp.Prices, checkpointPrices(book, e.assets, cp.AsOf)) {
		return bad("prices")
	}
	if len(cp.Assets) != len(e.assets) || len(cp.Trades) != len(e.rules.Symbols) || len(cp.Links.Assets) != len(e.assets) {
		return bad("dimensions")
	}
	return e.validateCheckpointState(cp, book, now)
}

// validateCheckpointState 只依赖检查点自身和价格上下文，验证内部自洽：
// 边界、价格锚点、资产/币对维度、游标和收益链接。
func (e *Engine) validateCheckpointState(cp Checkpoint, book priceBook, now time.Time) error {
	bad := func(field string) error { return invalid(errno.ReasonInvalidCheckpoint, "", field) }
	digest, size, err := CheckpointDigest(cp)
	if err != nil || size > MaxCheckpointBytes || digest != cp.Digest {
		return bad("checksum")
	}
	rules, err := RulesDigest(e.rules)
	if err != nil {
		return err
	}
	if cp.SchemaVersion != CheckpointSchema || cp.ProjectionSchema != 2 || cp.RulesDigest != rules || cp.RulesVersion != e.rules.Version {
		return bad("identity")
	}
	if cp.Source != nil && (cp.Source.Version == 0 || cp.Source.BaseVersion == 0 || cp.Source.BaseVersion > cp.Source.Version || cp.Source.Format != AppendCoverageFormat) {
		return bad("coverage")
	}
	if !validTime(cp.From, now) || !cp.From.Equal(day(cp.From)) || !cp.AsOf.Equal(day(cp.AsOf)) || cp.AsOf.Before(cp.From) || cp.AsOf.After(day(now)) {
		return bad("boundary")
	}
	if !reflect.DeepEqual(cp.Prices, checkpointPrices(book, e.assets, cp.AsOf)) {
		return bad("prices")
	}
	if len(cp.Assets) != len(e.assets) || len(cp.Trades) != len(e.rules.Symbols) || len(cp.Links.Assets) != len(e.assets) {
		return bad("dimensions")
	}
	if cp.EventRecords < 0 || cp.PriceRecords < len(cp.Prices) || cp.EffectiveEvents < 0 || cp.EffectiveEvents > cp.EventRecords || (cp.EffectiveEvents == 0) != (cp.Cursor == nil) {
		return bad("cursor")
	}
	if cp.Cursor != nil && (!eventSyntax.MatchString(cp.Cursor.ID) || cp.Cursor.Revision == 0 || cp.Cursor.Sequence == 0 || !validTime(cp.Cursor.At, now) || !cp.Cursor.At.Before(cp.AsOf) || cp.Cursor.At.Before(cp.From)) {
		return bad("cursor")
	}
	// 以下逐维度校验金融状态：资产数量/估值/问题、币对累计量/费用/价格状态，
	// 以及收益链接；任何数值文本都必须可解析且非负。
	d := new(checkpointDecoder)
	d.optional(cp.Links.Account)
	balances := make(map[string]Decimal, len(e.assets))
	// 资产顺序必须与规范化后的规则资产顺序一致。
	for i, a := range cp.Assets {
		s := a.State
		if a.Asset != e.assets[i] || s.SchemaVersion != 2 || s.RulesVersion != cp.RulesVersion || s.RulesDigest != cp.RulesDigest || !s.AsOf.Equal(cp.AsOf) || s.Issues == nil {
			return bad("asset")
		}
		balances[a.Asset] = d.nonnegative(s.Quantity)
		d.nonnegative(s.InAmount)
		d.nonnegative(s.OutAmount)
		d.nonnegative(s.InValue)
		d.nonnegative(s.OutValue)
		d.optionalNonnegative(s.Value)
		d.optionalNonnegative(s.MarkPrice)
		link, ok := cp.Links.Assets[a.Asset]
		if !ok {
			return bad("links")
		}
		d.optional(link)
	}
	// 资产估值、价格锚点和问题列表必须与价格簿在边界时点的结果一致，
	// 防止检查点状态与价格锚点脱节。
	valuation, err := e.value(balances, book, cp.AsOf, true)
	if err != nil {
		return err
	}
	for i, a := range cp.Assets {
		p := valuation.Items[i]
		issues := []Issue{}
		if p.Status != enum.StatusComplete {
			issues = append(issues, Issue{a.Asset, cp.AsOf, p.Status})
		}
		if !reflect.DeepEqual(a.State.Value, exact(p.Value)) || !reflect.DeepEqual(a.State.MarkPrice, exact(p.Mark)) || !reflect.DeepEqual(a.State.MarkAt, p.MarkAt) || !reflect.DeepEqual(a.State.Issues, issues) {
			return bad("valuation")
		}
	}
	// 交易状态必须与规则币对顺序一致；PT 费用是总费用的子集，
	// 费用资产必须仍在规则内，价格锚点/状态必须与边界行情一致。
	dailyAge := time.Duration(e.rules.DailyPriceMaxAgeSeconds) * time.Second
	symbols := make([]string, 0, len(e.rules.Symbols))
	for symbol := range e.rules.Symbols {
		symbols = append(symbols, symbol)
	}
	sort.Strings(symbols)
	for i, t := range cp.Trades {
		s := t.State
		if t.Symbol != symbols[i] || s.SchemaVersion != 2 || s.RulesVersion != cp.RulesVersion || s.RulesDigest != cp.RulesDigest || !s.AsOf.Equal(cp.AsOf) || s.AllocationPolicy != enum.FixedWeightV1 || s.AllocatedFlows == nil || s.Fees == nil || s.BaseValueIssues == nil {
			return bad("trade")
		}
		for _, v := range []string{s.BuyQuantity, s.BuyQuoteAmount, s.BuyQuoteValue, s.SellQuantity, s.SellQuoteAmount, s.SellQuoteValue, s.FeeValue, s.PTFeeValue, s.AllocatedFlows.InQuantity, s.AllocatedFlows.InValue, s.AllocatedFlows.OutQuantity, s.AllocatedFlows.OutValue} {
			d.nonnegative(v)
		}
		d.optionalNonnegative(s.BuyBaseValue)
		d.optionalNonnegative(s.SellBaseValue)
		d.optionalNonnegative(s.LastPrice)
		if d.nonnegative(s.PTFeeValue).Cmp(d.nonnegative(s.FeeValue)) > 0 {
			return bad("pt_fee")
		}
		for asset, value := range s.Fees {
			if _, ok := e.rules.Assets[asset]; !ok {
				return bad("fee_asset")
			}
			d.nonnegative(value)
		}
		mark, markAt, status := book.lookup(e.rules.Symbols[t.Symbol].Base, cp.AsOf, dailyAge)
		if status != enum.StatusComplete {
			mark = nil
		}
		if s.PriceStatus != status || !reflect.DeepEqual(s.LastPrice, exact(mark)) || !reflect.DeepEqual(s.MarkAt, markAt) {
			return bad("trade_mark")
		}
		for _, issue := range s.BaseValueIssues {
			if issue.Asset != e.rules.Symbols[t.Symbol].Base || !issue.At.Before(cp.AsOf) || (issue.Reason != enum.StatusMissingPrice && issue.Reason != enum.StatusStalePrice) {
				return bad("trade_issues")
			}
		}
	}
	// 任一数值解码失败都在这里统一报告，避免把已损坏的检查点当成合法状态。
	if d.err != nil {
		return bad("decimal")
	}
	return nil
}

type checkpointDecoder struct{ err error }

func (d *checkpointDecoder) number(s string) Decimal {
	if d.err != nil {
		return Decimal{}
	}
	v, err := ParseState(s)
	d.err = err
	return v
}
func (d *checkpointDecoder) nonnegative(s string) Decimal {
	v := d.number(s)
	if v.Sign() < 0 {
		d.err = invalid(errno.ReasonInvalidCheckpoint, "", "negative")
	}
	return v
}
func (d *checkpointDecoder) optional(s *string) *Decimal {
	if s == nil {
		return nil
	}
	value := d.number(*s)
	return &value
}
func (d *checkpointDecoder) optionalNonnegative(s *string) *Decimal {
	if s == nil {
		return nil
	}
	value := d.nonnegative(*s)
	return &value
}

// restoreCheckpoint 把检查点解码回累计外部流、交易统计、上一日估值和收益链接，
// 作为后续逐日推进的起点；检查点之前的输入不再重新回放。
func (e *Engine) restoreCheckpoint(cp Checkpoint, flows map[string]projectionFlows, trades map[string]*projectionTrades, links *checkpointLinks) (*Valuation, error) {
	d := new(checkpointDecoder)
	v := &Valuation{At: cp.AsOf, Equity: new(Decimal), Items: []Position{}, Issues: []Issue{}}
	m := new(arithmetic)
	// 先恢复资产数量/估值/外部流与收益链接，再恢复各币对统计桶。
	for _, a := range cp.Assets {
		s := a.State
		flows[a.Asset] = projectionFlows{d.number(s.InAmount), d.number(s.OutAmount), d.number(s.InValue), d.number(s.OutValue)}
		p := Position{Asset: a.Asset, Quantity: d.number(s.Quantity), Value: d.optional(s.Value), Mark: d.optional(s.MarkPrice), MarkAt: s.MarkAt, Status: enum.StatusComplete}
		if len(s.Issues) > 0 {
			p.Status = s.Issues[0].Reason
		}
		v.Items = append(v.Items, p)
		v.Equity = m.nullableSum(v.Equity, p.Value)
		v.Issues = mergeIssues(v.Issues, s.Issues)
		links.assets[a.Asset] = d.optional(cp.Links.Assets[a.Asset])
	}
	links.account = d.optional(cp.Links.Account)
	for _, t := range cp.Trades {
		s := t.State
		f := s.AllocatedFlows
		sum := &projectionTrades{buyQ: d.number(s.BuyQuantity), buyQuote: d.number(s.BuyQuoteAmount), buyV: d.number(s.BuyQuoteValue), buyBase: d.optional(s.BuyBaseValue), sellQ: d.number(s.SellQuantity), sellQuote: d.number(s.SellQuoteAmount), sellV: d.number(s.SellQuoteValue), sellBase: d.optional(s.SellBaseValue), fee: d.number(s.FeeValue), pt: d.number(s.PTFeeValue), fees: map[string]Decimal{}, issues: append([]Issue{}, s.BaseValueIssues...), allocated: projectionFlows{d.number(f.InQuantity), d.number(f.OutQuantity), d.number(f.InValue), d.number(f.OutValue)}}
		for asset, q := range s.Fees {
			sum.fees[asset] = d.number(q)
		}
		trades[t.Symbol] = sum
	}
	if d.err != nil {
		return nil, d.err
	}
	return v, m.err
}
