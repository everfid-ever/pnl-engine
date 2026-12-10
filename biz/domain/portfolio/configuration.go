package portfolio

import "github.com/everfid-ever/pnl-engine/biz/domain/pnl"

func cloneRules(r pnl.Rules) pnl.Rules {
	c := r
	c.Assets = make(map[string]pnl.AssetRules, len(r.Assets))
	c.Symbols = make(map[string]pnl.SymbolRules, len(r.Symbols))
	for k, v := range r.Assets {
		c.Assets[k] = v
	}
	for k, v := range r.Symbols {
		c.Symbols[k] = v
	}
	return c
}
func (s *PortfolioDomain) Configuration() (pnl.Rules, Limits) { return cloneRules(s.rules), s.limits }
