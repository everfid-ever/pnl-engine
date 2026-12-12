package pnl

import (
	"reflect"
	"sort"
	"time"
)

// ResumeProjection replays only events at/after a trusted boundary. It returns
// rows strictly after that boundary and validates current-day solvency too.
// It still validates the full input set: no range-read/incremental claim is made.
func (e *Engine) ResumeProjection(events []Event, prices []Price, now time.Time, maxRows int, cp Checkpoint) (Projection, error) {
	return e.project(events, prices, now, maxRows, &cp, nil)
}

func (e *Engine) validateCheckpoint(cp Checkpoint, events []Event, prices []Price, ordered []Event, book priceBook, now time.Time) error {
	bad := func(field string) error { return invalid("INVALID_CHECKPOINT", "", field) }
	digest, size, err := CheckpointDigest(cp)
	if err != nil || size > MaxCheckpointBytes || cp.Digest != digest {
		return bad("checksum")
	}
	rules, err := RulesDigest(e.rules)
	if err != nil {
		return err
	}
	if e.rules.TradeAllocation == nil || cp.SchemaVersion != CheckpointSchema || cp.ProjectionSchema != 2 || cp.RulesVersion != e.rules.Version || cp.RulesDigest != rules {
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
func (e *Engine) validateCheckpointState(cp Checkpoint, book priceBook, now time.Time) error {
	bad := func(field string) error { return invalid("INVALID_CHECKPOINT", "", field) }
	digest, size, err := CheckpointDigest(cp)
	if err != nil || size > MaxCheckpointBytes || digest != cp.Digest {
		return bad("checksum")
	}
	rules, err := RulesDigest(e.rules)
	if err != nil {
		return err
	}
	if e.rules.TradeAllocation == nil || (cp.SchemaVersion != CheckpointSchema && cp.SchemaVersion != AppendCheckpointSchema) || cp.ProjectionSchema != 2 || cp.RulesDigest != rules || cp.RulesVersion != e.rules.Version {
		return bad("identity")
	}
	if cp.SchemaVersion == AppendCheckpointSchema && (cp.Source == nil || cp.Source.Version == 0 || cp.Source.BaseVersion == 0 || cp.Source.BaseVersion > cp.Source.Version || cp.Source.Format != AppendCoverageFormat) {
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
	d := new(checkpointDecoder)
	d.optional(cp.Links.Account)
	balances := make(map[string]Decimal, len(e.assets))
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
	valuation, err := e.value(balances, book, cp.AsOf, true)
	if err != nil {
		return err
	}
	for i, a := range cp.Assets {
		p := valuation.Items[i]
		issues := []Issue{}
		if p.Status != "COMPLETE" {
			issues = append(issues, Issue{a.Asset, cp.AsOf, p.Status})
		}
		if !reflect.DeepEqual(a.State.Value, exact(p.Value)) || !reflect.DeepEqual(a.State.MarkPrice, exact(p.Mark)) || !reflect.DeepEqual(a.State.MarkAt, p.MarkAt) || !reflect.DeepEqual(a.State.Issues, issues) {
			return bad("valuation")
		}
	}
	symbols := make([]string, 0, len(e.rules.Symbols))
	for symbol := range e.rules.Symbols {
		symbols = append(symbols, symbol)
	}
	sort.Strings(symbols)
	for i, t := range cp.Trades {
		s := t.State
		if t.Symbol != symbols[i] || s.SchemaVersion != 2 || s.RulesVersion != cp.RulesVersion || s.RulesDigest != cp.RulesDigest || !s.AsOf.Equal(cp.AsOf) || s.AllocationPolicy != FixedWeightV1 || s.AllocatedFlows == nil || s.Fees == nil || s.BaseValueIssues == nil {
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
		mark, markAt, status := book.lookup(e.rules.Symbols[t.Symbol].Base, cp.AsOf, e.age(true))
		if status != "COMPLETE" {
			mark = nil
		}
		if s.PriceStatus != status || !reflect.DeepEqual(s.LastPrice, exact(mark)) || !reflect.DeepEqual(s.MarkAt, markAt) {
			return bad("trade_mark")
		}
		for _, issue := range s.BaseValueIssues {
			if issue.Asset != e.rules.Symbols[t.Symbol].Base || !issue.At.Before(cp.AsOf) || (issue.Reason != "MISSING_PRICE" && issue.Reason != "STALE_PRICE") {
				return bad("trade_issues")
			}
		}
	}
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
	v, err := stateDecimal(s)
	d.err = err
	return v
}
func (d *checkpointDecoder) nonnegative(s string) Decimal {
	v := d.number(s)
	if v.Sign() < 0 {
		d.err = invalid("INVALID_CHECKPOINT", "", "negative")
	}
	return v
}
func (d *checkpointDecoder) optional(s *string) *Decimal {
	if s == nil {
		return nil
	}
	return amount(d.number(*s))
}
func (d *checkpointDecoder) optionalNonnegative(s *string) *Decimal {
	if s == nil {
		return nil
	}
	return amount(d.nonnegative(*s))
}
func (e *Engine) restoreCheckpoint(cp Checkpoint, flows map[string]projectionFlows, trades map[string]*projectionTrades, links *checkpointLinks) (*Valuation, error) {
	d := new(checkpointDecoder)
	v := &Valuation{At: cp.AsOf, Equity: amount(Decimal{}), Items: []Position{}, Issues: []Issue{}}
	m := new(arithmetic)
	for _, a := range cp.Assets {
		s := a.State
		flows[a.Asset] = projectionFlows{d.number(s.InAmount), d.number(s.OutAmount), d.number(s.InValue), d.number(s.OutValue)}
		p := Position{Asset: a.Asset, Quantity: d.number(s.Quantity), Value: d.optional(s.Value), Mark: d.optional(s.MarkPrice), MarkAt: s.MarkAt, Status: "COMPLETE"}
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
