package pnl

// 检查点收益链接从投影初始边界开始累计。
// 接口查询保留自己的区间起点，不直接复用这里的累计乘积。
type checkpointLinks struct {
	account *Decimal
	assets  map[string]*Decimal
}

func newCheckpointLinks(assets []string) *checkpointLinks {
	accountProduct := One()
	l := &checkpointLinks{&accountProduct, make(map[string]*Decimal, len(assets))}
	for _, a := range assets {
		assetProduct := One()
		l.assets[a] = &assetProduct
	}
	return l
}
func (l *checkpointLinks) exact() CheckpointLinks {
	s := CheckpointLinks{Account: exact(l.account), Assets: make(map[string]*string, len(l.assets))}
	for a, q := range l.assets {
		s.Assets[a] = exact(q)
	}
	return s
}

// advance 按日推进收益链接：资产链接只使用该资产自身估值和外部流，
// 账户链接使用汇总权益；两者独立累计，不能互相推导。
func (l *checkpointLinks) advance(m *arithmetic, previous *Valuation, current Valuation, before, after map[string]projectionFlows) {
	if previous == nil {
		return
	}
	var in, out Decimal
	for i, p := range current.Items {
		a, b := before[p.Asset], after[p.Asset]
		di, do := m.sub(b.inV, a.inV), m.sub(b.outV, a.outV)
		in, out = m.add(in, di), m.add(out, do)
		point := periodPoint(m, previous.At, previous.Items[i].Value, p.Value, di, do, nil)
		l.assets[p.Asset] = linkRate(m, l.assets[p.Asset], point.Rate)
	}
	point := periodPoint(m, previous.At, previous.Equity, current.Equity, in, out, nil)
	l.account = linkRate(m, l.account, point.Rate)
}
