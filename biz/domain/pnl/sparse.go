package pnl

import (
	"time"

	"github.com/everfid-ever/pnl-engine/types/errno"
)

// SparseState 与原始输入来自同一次一致性读取，发布内容已经校验。
// 其中保存的价格是历史元数据，不能直接当作本次查询估值。
type SparseState struct {
	From, Through time.Time
	Assets        []CheckpointAsset
}

// sparseStart 为稀疏查询选择恢复点，并返回该点的资产数量。
// 它只信任与当前规则、发布边界一致的状态；存储的日收益/价格不会直接复用。
func (e *Engine) sparseStart(state SparseState, from, at time.Time) (time.Time, map[string]Decimal, error) {
	bad := func() (time.Time, map[string]Decimal, error) {
		return time.Time{}, nil, invalid(errno.ReasonInvalidSparseState, "", "")
	}
	// 发布边界必须对齐 UTC 日，且 Through 不早于 From。
	if !state.From.Equal(day(state.From)) || !state.Through.Equal(day(state.Through)) || state.Through.Before(state.From) {
		return bad()
	}
	// 恢复点不能晚于查询区间或持仓截止日，也不能越过已发布边界；
	// 发布之后的无交易日仍由原始价格重新估值。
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
	// 每个资产状态必须属于当前规则、同一规则摘要，并且日期落在发布范围内；
	// 初始边界（From）的状态必须齐全，否则无法恢复起点余额。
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
		// 只保留不晚于恢复点的最新状态；恢复点之后的状态留给本次回放重算。
		if s.AsOf.After(start) {
			continue
		}
		old, exists := latest[v.Asset]
		if !exists || old.AsOf.Before(s.AsOf) {
			latest[v.Asset] = s
		}
	}
	// 稀疏状态只提供数量起点，不复用存储的日收益或价格；后续统一按查询边界回放估值。
	balances := map[string]Decimal{}
	for _, asset := range e.assets {
		s, ok := latest[asset]
		if !ok || !initial[asset] {
			return bad()
		}
		q, err := ParseState(s.Quantity)
		if err != nil || q.Sign() < 0 {
			return bad()
		}
		balances[asset] = q
	}
	return start, balances, nil
}
