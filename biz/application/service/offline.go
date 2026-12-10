package service

import (
	"github.com/everfid-ever/pnl-engine/biz/application/convert"
	"github.com/everfid-ever/pnl-engine/biz/application/dto"
	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
)

type IOfflineService interface {
	Replay(dto.Input) (dto.Report, error)
}
type OfflineService struct{ Calculator pnl.ICalculator }

var _ IOfflineService = (*OfflineService)(nil)

func (s *OfflineService) Replay(input dto.Input) (dto.Report, error) {
	in, err := convert.ToInput(input)
	if err != nil {
		return dto.Report{}, err
	}
	out, err := s.Calculator.Analyze(in)
	if err != nil {
		return dto.Report{}, err
	}
	return convert.FromReport(out)
}
