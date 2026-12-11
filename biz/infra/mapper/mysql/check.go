package mysql

import (
	"context"

	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
)

var _ portfolio.IReadinessRepository = (*Store)(nil)

// Check is read-only: request handling never applies DDL or repairs projections.
func (s *Store) Check(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	version, err := migrationVersion(ctx, s.db)
	if err := ctx.Err(); err != nil {
		return err
	}
	if err != nil || version != len(migrations()) {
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
