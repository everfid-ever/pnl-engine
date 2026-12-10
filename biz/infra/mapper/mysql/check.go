package mysql

import (
	"bytes"
	"context"
	"crypto/sha256"

	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
)

var _ portfolio.IReadinessRepository = (*Store)(nil)

// Check is read-only: request handling never applies DDL or repairs projections.
func (s *Store) Check(ctx context.Context) error {
	var version uint32
	var hash []byte
	var dirty bool
	err := s.db.QueryRowContext(ctx, "SELECT version,checksum,dirty FROM schema_migrations ORDER BY version DESC LIMIT 1").Scan(&version, &hash, &dirty)
	if err != nil {
		return portfolio.ErrUnavailable
	}
	want := sha256.Sum256([]byte(initialSchema))
	if version != 1 || dirty || !bytes.Equal(hash, want[:]) {
		return portfolio.ErrUnavailable
	}
	var tables int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.tables WHERE table_schema=DATABASE() AND engine='InnoDB' AND table_name IN ('accounts','events','prices','asset_pnl','trade_pnl')`).Scan(&tables); err != nil || tables != 5 {
		return portfolio.ErrUnavailable
	}
	return nil
}
