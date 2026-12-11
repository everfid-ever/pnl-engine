package pnl

// Link products start at the first projection boundary; API queries retain
// their own requested origin and do not read these products yet.
type checkpointLinks struct {
	account *Decimal
	assets  map[string]*Decimal
}

func newCheckpointLinks(assets []string) *checkpointLinks {
	l := &checkpointLinks{amount(one()), make(map[string]*Decimal, len(assets))}
	for _, a := range assets {
		l.assets[a] = amount(one())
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
