package store

import (
	"context"
	"database/sql"

	"github.com/everfid-ever/pnl-engine/internal/pnl"
	"github.com/everfid-ever/pnl-engine/internal/service"
)

func (s *Store) Update(ctx context.Context, id string, fn func(service.Snapshot) (service.Change, error)) (_ service.WriteResult, err error) {
	defer func() { err = storageError(err) }()
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return service.WriteResult{}, err
	}
	defer tx.Rollback()
	snap, err := loadSnapshot(ctx, tx, id, true, true)
	if err != nil {
		return service.WriteResult{}, err
	}
	c, err := fn(snap)
	if err != nil {
		return service.WriteResult{}, err
	}
	if err := ctx.Err(); err != nil {
		return service.WriteResult{}, err
	}
	added := len(c.Events) + len(c.Prices)
	if c.Duplicates < 0 {
		return service.WriteResult{}, corrupt("change duplicates")
	}
	if added == 0 {
		if c.ReplaceProjection || c.TargetVersion != snap.Account.DataVersion || c.RulesVersion != snap.Account.RulesVersion {
			return service.WriteResult{}, corrupt("no-op change")
		}
		if err := tx.Commit(); err != nil {
			return service.WriteResult{}, err
		}
		return service.WriteResult{Duplicates: c.Duplicates, DataVersion: snap.Account.DataVersion, RulesVersion: snap.Account.RulesVersion}, nil
	}
	if snap.Account.DataVersion == ^uint64(0) || c.TargetVersion != snap.Account.DataVersion+1 || !c.ReplaceProjection || c.RulesVersion == "" || c.RulesVersion != snap.Account.RulesVersion {
		return service.WriteResult{}, corrupt("change version")
	}
	for _, r := range c.Events {
		if r.DataVersion != c.TargetVersion {
			return service.WriteResult{}, corrupt("event version")
		}
	}
	for _, r := range c.Prices {
		if r.DataVersion != c.TargetVersion {
			return service.WriteResult{}, corrupt("price version")
		}
	}
	if err := appendInputs(ctx, tx, id, c); err != nil {
		return service.WriteResult{}, err
	}
	if err := writeProjection(ctx, tx, id, c.Projection, c.TargetVersion, c.RulesVersion, len(snap.Events)+len(c.Events), len(snap.Prices)+len(c.Prices)); err != nil {
		return service.WriteResult{}, err
	}
	if err := ctx.Err(); err != nil {
		return service.WriteResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return service.WriteResult{}, err
	}
	return service.WriteResult{Added: added, Duplicates: c.Duplicates, DataVersion: c.TargetVersion, RulesVersion: c.RulesVersion}, nil
}

func (s *Store) RebuildProjection(ctx context.Context, id, rules string, fn func(service.Snapshot) (pnl.Projection, error)) (_ service.WriteResult, err error) {
	defer func() { err = storageError(err) }()
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return service.WriteResult{}, err
	}
	defer tx.Rollback()
	// Read/verify immutable inputs, deliberately bypass damaged derived rows.
	snap, err := loadSnapshot(ctx, tx, id, true, false)
	if err != nil {
		return service.WriteResult{}, err
	}
	p, err := fn(snap)
	if err != nil {
		return service.WriteResult{}, err
	}
	if err := ctx.Err(); err != nil {
		return service.WriteResult{}, err
	}
	if err := writeProjection(ctx, tx, id, p, snap.Account.DataVersion, rules, len(snap.Events), len(snap.Prices)); err != nil {
		return service.WriteResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return service.WriteResult{}, err
	}
	return service.WriteResult{DataVersion: snap.Account.DataVersion, RulesVersion: rules}, nil
}
