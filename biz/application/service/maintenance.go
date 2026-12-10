package service

import (
	"context"

	"github.com/everfid-ever/pnl-engine/biz/application/convert"
	"github.com/everfid-ever/pnl-engine/biz/application/dto"
	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
	"github.com/everfid-ever/pnl-engine/pkg/errorx"
)

type IMaintenanceService interface {
	Migrate(context.Context) error
	RebuildProjection(context.Context, string) (dto.WriteResult, error)
}
type MaintenanceService struct {
	Domain   portfolio.IPortfolioDomain
	Database IMaintenanceMapper
}

var _ IMaintenanceService = (*MaintenanceService)(nil)

func (s *MaintenanceService) RebuildProjection(ctx context.Context, id string) (dto.WriteResult, error) {
	v, err := s.Domain.RebuildProjection(ctx, id)
	if err != nil {
		return dto.WriteResult{}, err
	}
	return convert.FromWriteResult(v)
}

type IMaintenanceMapper interface{ Migrate(context.Context) error }

func (s *MaintenanceService) Migrate(ctx context.Context) error {
	if s.Database == nil {
		return errorx.New("UNAVAILABLE", "MIGRATION_UNSUPPORTED", "", "")
	}
	return s.Database.Migrate(ctx)
}
