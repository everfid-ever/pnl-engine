package service

import (
	"github.com/google/wire"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
)

type IOfflineService interface {
	Replay(pnl.Input) (pnl.Report, error)
}
type OfflineService struct{ Calculator pnl.ICalculator }

var _ IOfflineService = (*OfflineService)(nil)
var OfflineServiceSet = wire.NewSet(wire.Struct(new(OfflineService), "*"), wire.Bind(new(IOfflineService), new(*OfflineService)))

func (s *OfflineService) Replay(input pnl.Input) (pnl.Report, error) {
	return s.Calculator.Analyze(input)
}
