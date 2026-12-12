package portfolio

import "github.com/everfid-ever/pnl-engine/biz/domain/pnl"

func (s *PortfolioDomain) Configuration() (pnl.Rules, Limits) {
	return pnl.CloneRules(s.rules), s.limits
}

// SupportsIncremental describes the available write strategy, not readiness or
// a promise that every request avoids full integrity scans / safe replay.
func (s *PortfolioDomain) SupportsIncremental() bool {
	_, supported := s.storage.(IAppendRepository)
	return s.rules.TradeAllocation != nil && supported
}
