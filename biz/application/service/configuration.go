package service

import (
	"context"

	"github.com/everfid-ever/pnl-engine/biz/application/convert"
	"github.com/everfid-ever/pnl-engine/biz/application/dto"
	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
)

type IConfigService interface {
	Configuration() (dto.Rules, dto.Limits)
	Ready(context.Context) error
}
type ConfigService struct{ Domain portfolio.IPortfolioDomain }

var _ IConfigService = (*ConfigService)(nil)

func (s *ConfigService) Configuration() (dto.Rules, dto.Limits) {
	r, l := s.Domain.Configuration()
	out, _ := convert.FromRules(r)
	limits, _ := convert.FromLimits(l)
	return out, limits
}
func (s *ConfigService) Ready(ctx context.Context) error { return s.Domain.Ready(ctx) }
