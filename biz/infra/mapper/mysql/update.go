package mysql

import (
	"context"
	"database/sql"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
)

func (s *Store) Update(ctx context.Context, id string, fn func(portfolio.Snapshot) (portfolio.Change, error)) (_ portfolio.WriteResult, err error) {
	// Check before BeginTx: a consistent metadata read must not open the RR snapshot before the account lock.
	if err = s.Check(ctx); err != nil {
		return portfolio.WriteResult{}, err
	}
	defer func() { err = storageError(err) }()
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return portfolio.WriteResult{}, err
	}
	defer tx.Rollback()
	snap, err := loadSnapshot(ctx, tx, id, true, true)
	if err != nil {
		return portfolio.WriteResult{}, err
	}
	c, err := fn(snap)
	if err != nil {
		return portfolio.WriteResult{}, err
	}
	if err := ctx.Err(); err != nil {
		return portfolio.WriteResult{}, err
	}
	added := len(c.Events) + len(c.Prices)
	if c.Duplicates < 0 {
		return portfolio.WriteResult{}, corrupt("change duplicates")
	}
	if added == 0 {
		if c.ReplaceProjection || c.TargetVersion != snap.Account.DataVersion || c.RulesVersion != snap.Account.RulesVersion {
			return portfolio.WriteResult{}, corrupt("no-op change")
		}
		if err := tx.Commit(); err != nil {
			return portfolio.WriteResult{}, err
		}
		return portfolio.WriteResult{Duplicates: c.Duplicates, DataVersion: snap.Account.DataVersion, RulesVersion: snap.Account.RulesVersion}, nil
	}
	if snap.Account.DataVersion == ^uint64(0) || c.TargetVersion != snap.Account.DataVersion+1 || !c.ReplaceProjection || c.RulesVersion == "" || c.RulesVersion != snap.Account.RulesVersion || c.Projection.RulesDigest != snap.Account.RulesDigest {
		return portfolio.WriteResult{}, corrupt("change version")
	}
	for _, r := range c.Events {
		if r.DataVersion != c.TargetVersion {
			return portfolio.WriteResult{}, corrupt("event version")
		}
	}
	for _, r := range c.Prices {
		if r.DataVersion != c.TargetVersion {
			return portfolio.WriteResult{}, corrupt("price version")
		}
	}
	if err := appendInputs(ctx, tx, id, c); err != nil {
		return portfolio.WriteResult{}, err
	}
	if err := writeProjection(ctx, tx, id, c.Projection, c.TargetVersion, c.RulesVersion, len(snap.Events)+len(c.Events), len(snap.Prices)+len(c.Prices)); err != nil {
		return portfolio.WriteResult{}, err
	}
	if err := ctx.Err(); err != nil {
		return portfolio.WriteResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return portfolio.WriteResult{}, err
	}
	return portfolio.WriteResult{Added: added, Duplicates: c.Duplicates, DataVersion: c.TargetVersion, RulesVersion: c.RulesVersion}, nil
}

func (s *Store) RebuildProjection(ctx context.Context, id, rules string, fn func(portfolio.Snapshot) (pnl.Projection, error)) (_ portfolio.WriteResult, err error) {
	// Check before BeginTx: a consistent metadata read must not open the RR snapshot before the account lock.
	if err = s.Check(ctx); err != nil {
		return portfolio.WriteResult{}, err
	}
	defer func() { err = storageError(err) }()
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return portfolio.WriteResult{}, err
	}
	defer tx.Rollback()
	// Read/verify immutable inputs, deliberately bypass damaged derived rows.
	snap, err := loadSnapshot(ctx, tx, id, true, false)
	if err != nil {
		return portfolio.WriteResult{}, err
	}
	p, err := fn(snap)
	if err != nil {
		return portfolio.WriteResult{}, err
	}
	if err := ctx.Err(); err != nil {
		return portfolio.WriteResult{}, err
	}
	if rules == snap.Account.RulesVersion && snap.Account.RulesDigest != "" && p.RulesDigest != snap.Account.RulesDigest {
		return portfolio.WriteResult{}, corrupt("rules version reused")
	}
	if err := writeProjection(ctx, tx, id, p, snap.Account.DataVersion, rules, len(snap.Events), len(snap.Prices)); err != nil {
		return portfolio.WriteResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return portfolio.WriteResult{}, err
	}
	return portfolio.WriteResult{DataVersion: snap.Account.DataVersion, RulesVersion: rules}, nil
}
