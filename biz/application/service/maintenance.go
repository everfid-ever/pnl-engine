package service

import (
	"context"

	"github.com/google/wire"

	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
	"github.com/everfid-ever/pnl-engine/pkg/errorx"
)

type IMaintenanceService interface {
	Migrate(context.Context) error
	RebuildProjection(context.Context, string) (portfolio.WriteResult, error)
	VerifyRecovery(context.Context, string) (portfolio.RecoveryResult, error)
}
type MaintenanceService struct {
	Domain   portfolio.IPortfolioDomain
	Database IMaintenanceMapper
}

var _ IMaintenanceService = (*MaintenanceService)(nil)

func (s *MaintenanceService) RebuildProjection(ctx context.Context, id string) (portfolio.WriteResult, error) {
	v, err := s.Domain.RebuildProjection(ctx, id)
	if err != nil {
		return portfolio.WriteResult{}, err
	}
	return v, nil
}

type IMaintenanceMapper interface{ Migrate(context.Context) error }

func (s *MaintenanceService) Migrate(ctx context.Context) error {
	if s.Database == nil {
		return errorx.New("UNAVAILABLE", "MIGRATION_UNSUPPORTED", "", "")
	}
	return s.Database.Migrate(ctx)
}

var MaintenanceServiceSet = wire.NewSet(wire.Struct(new(MaintenanceService), "*"), wire.Bind(new(IMaintenanceService), new(*MaintenanceService)))

func (s *MaintenanceService) VerifyRecovery(ctx context.Context, id string) (portfolio.RecoveryResult, error) {
	return s.Domain.VerifyRecovery(ctx, id)
}
