package portfolio

import "github.com/everfid-ever/pnl-engine/biz/domain/pnl"

func cloneRules(r pnl.Rules) pnl.Rules                        { return pnl.CloneRules(r) }
func (s *PortfolioDomain) Configuration() (pnl.Rules, Limits) { return cloneRules(s.rules), s.limits }
