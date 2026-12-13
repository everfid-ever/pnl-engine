package mysql

import (
	"reflect"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
)

// 估值持续缺失且状态未变化时，仅边界标签不同。
// 存储行保留原时刻；查询逐边界重新估值，不沿用旧的每日盈亏或估值问题。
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

// compactProjection 只判断持久化状态是否相同，不改变金融计算。
// Engine 的密集投影和逐日检查点仍作为独立参考。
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
	// 每个维度保留首行，之后只省略与最近已存状态相同的行；
	// 数量、累计流、费用或估值状态改变都必须落库。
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
