package pnl

import "time"

// SparseState comes from an audited publication in the same consistent read as
// its raw inputs. Its marks are historical metadata, never query valuation.
type SparseState struct {
	From, Through time.Time
	Assets        []CheckpointAsset
}

func (e *Engine) sparseStart(state SparseState, from, at time.Time) (time.Time, map[string]Decimal, error) {
	bad := func() (time.Time, map[string]Decimal, error) {
		return time.Time{}, nil, invalid("INVALID_SPARSE_STATE", "", "")
	}
	if e.rules.TradeAllocation == nil || !state.From.Equal(day(state.From)) || !state.Through.Equal(day(state.Through)) || state.Through.Before(state.From) {
		return bad()
	}
	start := from
	if day(at).Before(start) {
		start = day(at)
	}
	if state.Through.Before(start) {
		start = state.Through
	}
	if start.Before(state.From) {
		return bad()
	}
	digest, err := RulesDigest(e.rules)
	if err != nil {
		return time.Time{}, nil, err
	}
	latest := map[string]AssetState{}
	initial := map[string]bool{}
	for _, v := range state.Assets {
		s := v.State
		if _, ok := e.rules.Assets[v.Asset]; !ok {
			return bad()
		}
		if s.SchemaVersion != 2 || s.RulesDigest != digest || s.RulesVersion != e.rules.Version || !s.AsOf.Equal(day(s.AsOf)) || s.AsOf.Before(state.From) || s.AsOf.After(state.Through) {
			return bad()
		}
		if s.AsOf.Equal(state.From) {
			initial[v.Asset] = true
		}
		if s.AsOf.After(start) {
			continue
		}
		old, exists := latest[v.Asset]
		if !exists || old.AsOf.Before(s.AsOf) {
			latest[v.Asset] = s
		}
	}
	balances := map[string]Decimal{}
	for _, asset := range e.assets {
		s, ok := latest[asset]
		if !ok || !initial[asset] {
			return bad()
		}
		q, err := stateDecimal(s.Quantity)
		if err != nil || q.Sign() < 0 {
			return bad()
		}
		balances[asset] = q
	}
	return start, balances, nil
}
