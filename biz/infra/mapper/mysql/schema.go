package mysql

import (
	"context"
	"database/sql"

	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
	"github.com/everfid-ever/pnl-engine/biz/infra/mapper/mysql/internal/migration"
)

var _ portfolio.IReadinessRepository = (*Store)(nil)

// Check 只读；普通请求不执行 DDL，也不修复投影。
func (s *Store) Check(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	err := migration.CheckHistory(ctx, s.db)
	if err := ctx.Err(); err != nil {
		return err
	}
	if err != nil {
		return portfolio.ErrUnavailable
	}
	var tables int
	err = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.tables WHERE table_schema=DATABASE() AND engine='InnoDB' AND table_name IN ('accounts','events','prices','asset_pnl','trade_pnl','projection_checkpoints')`).Scan(&tables)
	if err := ctx.Err(); err != nil {
		return err
	}
	if err != nil || tables != 6 {
		return portfolio.ErrUnavailable
	}
	return nil
}

// Migrate 在同一物理连接持锁并执行 DDL。
func (s *Store) Migrate(ctx context.Context) error {
	return s.withLock(ctx, "migrations", func(conn *sql.Conn) error {
		return migration.Apply(ctx, conn)
	})
}
