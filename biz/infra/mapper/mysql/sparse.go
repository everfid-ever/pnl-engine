package mysql

import (
	"reflect"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
)

// Only the boundary label changes when an unchanged valuation remains missing.
// Persisted rows retain their actual timestamps; queries always value each new
// boundary and never carry forward cached daily PNL or valuation issues.
func sameAssetState(a, b pnl.AssetState) bool {
	a.AsOf, b.AsOf = time.Time{}, time.Time{}
	a.Issues = append([]pnl.Issue{}, a.Issues...)
	b.Issues = append([]pnl.Issue{}, b.Issues...)
	for i := range a.Issues {
		a.Issues[i].At = time.Time{}
	}
	for i := range b.Issues {
		b.Issues[i].At = time.Time{}
	}
	return reflect.DeepEqual(a, b)
}
func sameTradeState(a, b pnl.TradeState) bool {
	a.AsOf, b.AsOf = time.Time{}, time.Time{}
	return reflect.DeepEqual(a, b)
}

// Compaction is persistence equality, not financial calculation. The dense
// Engine projection/checkpoint chain remains the independent reference.
func compactProjection(p pnl.Projection, seed *pnl.Checkpoint) pnl.Projection {
	assets := map[string]pnl.AssetState{}
	trades := map[string]pnl.TradeState{}
	if seed != nil {
		for _, v := range seed.Assets {
			assets[v.Asset] = v.State
		}
		for _, v := range seed.Trades {
			trades[v.Symbol] = v.State
		}
	}
	compact := p
	compact.Assets = []pnl.AssetSnapshot{}
	compact.Trades = []pnl.TradeSnapshot{}
	for _, v := range p.Assets {
		old, ok := assets[v.Asset]
		if !ok || !sameAssetState(old, v.State) {
			compact.Assets = append(compact.Assets, v)
		}
		assets[v.Asset] = v.State
	}
	for _, v := range p.Trades {
		old, ok := trades[v.Symbol]
		if !ok || !sameTradeState(old, v.State) {
			compact.Trades = append(compact.Trades, v)
		}
		trades[v.Symbol] = v.State
	}
	return compact
}
func checkpointAssets(cp pnl.Checkpoint) []pnl.AssetSnapshot {
	rows := make([]pnl.AssetSnapshot, 0, len(cp.Assets))
	for _, v := range cp.Assets {
		rows = append(rows, pnl.AssetSnapshot{Asset: v.Asset, AsOf: cp.AsOf, State: v.State})
	}
	return rows
}
func checkpointTrades(cp pnl.Checkpoint) []pnl.TradeSnapshot {
	rows := make([]pnl.TradeSnapshot, 0, len(cp.Trades))
	for _, v := range cp.Trades {
		rows = append(rows, pnl.TradeSnapshot{Symbol: v.Symbol, AsOf: cp.AsOf, State: v.State})
	}
	return rows
}
