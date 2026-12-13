package portfolio

import "github.com/everfid-ever/pnl-engine/biz/domain/pnl"

// Configuration 返回规则副本和限制；调用方修改返回值不会影响领域内部状态。
func (s *PortfolioDomain) Configuration() (pnl.Rules, Limits) {
	return pnl.CloneRules(s.rules), s.limits
}

// SupportsIncremental 表示仓储支持范围写策略，不代表所有账户已经就绪，
// 也不承诺每次请求都跳过全量完整性校验或安全回放。
func (s *PortfolioDomain) SupportsIncremental() bool {
	_, supported := s.storage.(IAppendRepository)
	return supported
}
