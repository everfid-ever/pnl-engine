package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/wire"

	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
	"github.com/everfid-ever/pnl-engine/pkg/errorx"
	"github.com/everfid-ever/pnl-engine/types/errno"
)

type IMaintenanceService interface {
	Migrate(context.Context) error
	RebuildProjection(context.Context, string) (portfolio.WriteResult, error)
	VerifyRecovery(context.Context, string) (portfolio.RecoveryResult, error)
	Batch(context.Context, string, func(portfolio.BatchResult) error) error
}

// MaintenanceService 提供显式维护入口：迁移、重建投影和恢复校验。
// 这些操作不进入普通查询/导入路径，也不会自动清理或静默修复数据。
type MaintenanceService struct {
	Domain   portfolio.IPortfolioDomain
	Database IMaintenanceMapper
}

var _ IMaintenanceService = (*MaintenanceService)(nil)

func (s *MaintenanceService) RebuildProjection(ctx context.Context, id string) (portfolio.WriteResult, error) {
	return s.Domain.RebuildProjection(ctx, id)
}

type IMaintenanceMapper interface{ Migrate(context.Context) error }

func (s *MaintenanceService) Migrate(ctx context.Context) error {
	if s.Database == nil {
		return errorx.New(errno.CodeUnsupportedOperation, errno.ReasonMigrationUnsupported, "", "")
	}
	return s.Database.Migrate(ctx)
}

var MaintenanceServiceSet = wire.NewSet(wire.Struct(new(MaintenanceService), "*"), wire.Bind(new(IMaintenanceService), new(*MaintenanceService)))

func (s *MaintenanceService) VerifyRecovery(ctx context.Context, id string) (portfolio.RecoveryResult, error) {
	return s.Domain.VerifyRecovery(ctx, id)
}

// Batch 按账户逐份提交，某个账户失败时继续处理其他账户。
// 输出失败也计入本轮错误，调度器下轮可安全重试。
func (s *MaintenanceService) Batch(ctx context.Context, account string, save func(portfolio.BatchResult) error) error {
	accounts := []portfolio.Account{{ID: account}}
	if account == "" {
		var err error
		accounts, err = s.Domain.ListAccounts(ctx)
		if err != nil {
			return err
		}
	}
	var failed []error
	for _, a := range accounts {
		if err := ctx.Err(); err != nil {
			return err
		}
		result, err := s.Domain.Batch(ctx, a.ID)
		if err == nil {
			err = save(result)
		}
		if err != nil {
			failed = append(failed, fmt.Errorf("batch account_id=%q: %w", a.ID, err))
		}
	}
	return errors.Join(failed...)
}
