package mysql

import (
	"context"
	"database/sql"

	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
)

type manifest struct {
	schema                         uint32
	events, prices, assets, trades int
	from, through                  sql.NullTime
	hash                           []byte
	format                         int
	inputRoot, checkpointHead      []byte
	accepted                       sql.NullTime
	checkpoints, checkpointBytes   int
}

func loadHeader(ctx context.Context, tx *sql.Tx, id string, lock bool) (portfolio.Snapshot, manifest, error) {
	var snap portfolio.Snapshot
	var m manifest
	query := "SELECT " + accountColumns + ",event_records,price_records,projection_from,projection_through,projection_asset_rows,projection_trade_rows,projection_hash,projection_format,input_chain_hash,input_accepted_at,checkpoint_count,checkpoint_head_hash,checkpoint_bytes FROM accounts WHERE account_id=?"
	if lock {
		query += " FOR UPDATE"
	}
	err := tx.QueryRowContext(ctx, query, id).Scan(&snap.Account.ID, &snap.Account.Name, &snap.Account.DataVersion, &snap.Account.ProjectedVersion, &snap.Account.RulesVersion, &snap.Account.CreatedAt, &snap.Account.RulesDigest, &m.events, &m.prices, &m.from, &m.through, &m.assets, &m.trades, &m.hash, &m.format, &m.inputRoot, &m.accepted, &m.checkpoints, &m.checkpointHead, &m.checkpointBytes)
	if err != nil {
		return snap, m, notFound(err)
	}
	snap.Sparse = m.format == 3
	if m.from.Valid {
		t := m.from.Time
		snap.Projection.From = &t
	}
	if m.through.Valid {
		snap.Projection.Through = m.through.Time
	}
	return snap, m, nil
}

func loadSnapshot(ctx context.Context, tx *sql.Tx, id string, lock, verify bool) (portfolio.Snapshot, error) {
	snap, m, err := loadHeader(ctx, tx, id, lock)
	if err != nil {
		return snap, err
	}
	if err := loadInputs(ctx, tx, &snap); err != nil {
		return snap, err
	}
	if len(snap.Events) != m.events || len(snap.Prices) != m.prices {
		return snap, corrupt("input counts")
	}
	if verify {
		if snap.Account.ProjectedVersion != snap.Account.DataVersion {
			return snap, corrupt("projection version")
		}
		if err := verifyProjection(ctx, tx, &snap, &m); err != nil {
			return snap, err
		}
	}
	snap.Projection.SchemaVersion = m.schema
	return snap, nil
}

func (s *Store) Snapshot(ctx context.Context, id string) (_ portfolio.Snapshot, err error) {
	// Check before BeginTx: a consistent metadata read must not open the RR snapshot before the account lock.
	if err = s.Check(ctx); err != nil {
		return portfolio.Snapshot{}, err
	}
	defer func() { err = storageError(err) }()
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return portfolio.Snapshot{}, err
	}
	defer tx.Rollback()
	snap, err := loadSnapshot(ctx, tx, id, false, true)
	if err != nil {
		return portfolio.Snapshot{}, err
	}
	if err := tx.Commit(); err != nil {
		return portfolio.Snapshot{}, err
	}
	return snap, nil
}
