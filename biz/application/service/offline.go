package service

import (
	"github.com/google/wire"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
)

type IOfflineService interface {
	Replay(pnl.Input) (pnl.Report, error)
}

// OfflineService 是命令行/离线回放的薄入口，直接复用与在线查询相同的纯计算内核。
type OfflineService struct {
	Calculator pnl.ICalculator
}

var _ IOfflineService = (*OfflineService)(nil)
var OfflineServiceSet = wire.NewSet(wire.Struct(new(OfflineService), "*"), wire.Bind(new(IOfflineService), new(*OfflineService)))

func (s *OfflineService) Replay(input pnl.Input) (pnl.Report, error) {
	return s.Calculator.Analyze(input)
}
