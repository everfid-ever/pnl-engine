//go:build integration

package mysql

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"hash"
	"testing"
	"time"
)

// Reconstruct the real pre-004 schema and legacy global hash for upgrade tests.
// No production compatibility switch or automatic migration backfill is added.
func dropAppendMigration(t *testing.T, d database) {
	t.Helper()
	tx, err := d.s.db.BeginTx(ctx, nil)
	must(t, err)
	defer tx.Rollback()
	snap, m, err := loadHeader(ctx, tx, "demo", false)
	must(t, err)
	var from, through *time.Time
	if m.from.Valid {
		from = &m.from.Time
	}
	if m.through.Valid {
		through = &m.through.Time
	}
	h := projectionHash(from, through)
	rows, err := tx.QueryContext(ctx, `SELECT asset,as_of,asset_amount,asset_value,daily_pnl,state FROM asset_pnl WHERE account_id='demo' ORDER BY asset,as_of`)
	must(t, err)
	for rows.Next() {
		var row assetRow
		var value, daily sql.NullString
		var state []byte
		must(t, rows.Scan(&row.Asset, &row.At, &row.Amount, &value, &daily, &state))
		row.Amount = trimDecimal(row.Amount)
		row.Value, row.Daily = nullString(value), nullString(daily)
		must(t, decode(state, &row.State))
		must(t, hashRow(h, "asset-v1", row))
	}
	must(t, rows.Err())
	must(t, rows.Close())
	rows, err = tx.QueryContext(ctx, `SELECT symbol,base_asset,quote_asset,as_of,state FROM trade_pnl WHERE account_id='demo' ORDER BY symbol,as_of`)
	must(t, err)
	for rows.Next() {
		var row tradeRow
		var state []byte
		must(t, rows.Scan(&row.Symbol, &row.Base, &row.Quote, &row.At, &state))
		must(t, decode(state, &row.State))
		must(t, hashRow(h, "trade-v1", row))
	}
	must(t, rows.Err())
	must(t, rows.Close())
	_, err = tx.ExecContext(ctx, "UPDATE accounts SET projection_hash=? WHERE account_id=?", h.Sum(nil), snap.Account.ID)
	must(t, err)
	must(t, tx.Commit())
	for _, q := range []string{"DROP INDEX idx_event_boundary ON events", "DROP INDEX idx_price_boundary ON prices", "ALTER TABLE asset_pnl DROP COLUMN state_hash", "ALTER TABLE trade_pnl DROP COLUMN state_hash", "ALTER TABLE accounts DROP COLUMN projection_format,DROP COLUMN input_chain_hash,DROP COLUMN input_accepted_at,DROP COLUMN checkpoint_bytes", "DELETE FROM schema_migrations WHERE version>=4"} {
		_, err = d.s.db.Exec(q)
		must(t, err)
	}
}
func TestAppendMigrationRequiresExplicitInitialization(t *testing.T) {
	d := newDatabase(t, true)
	a := seedCheckpoints(t, d.s)
	before, err := d.s.Snapshot(ctx, "demo")
	must(t, err)
	dropAppendMigration(t, d)
	if d.s.Check(ctx) == nil {
		t.Fatal("003 database accepted before explicit 004 migration")
	}
	must(t, d.s.Migrate(ctx))
	must(t, d.s.Migrate(ctx))
	if _, err := d.s.Snapshot(ctx, "demo"); err == nil {
		t.Fatal("unsupported migrated publication served")
	}
	read, err := d.s.RecoverySnapshot(ctx, "demo")
	must(t, err)
	after := read.Snapshot
	if before.Account.DataVersion != after.Account.DataVersion || len(before.Events) != len(after.Events) {
		t.Fatal("migration adopted/revised immutable inputs")
	}
	var format int
	var root []byte
	must(t, d.s.db.QueryRow("SELECT projection_format,input_chain_hash FROM accounts WHERE account_id='demo'").Scan(&format, &root))
	if format != 1 || root != nil {
		t.Fatal("migration silently trusted old rows")
	}
	_, err = a.RebuildProjection(ctx, "demo")
	must(t, err)
	must(t, d.s.db.QueryRow("SELECT projection_format,input_chain_hash FROM accounts WHERE account_id='demo'").Scan(&format, &root))
	if format != 3 || len(root) != 32 {
		t.Fatal("explicit rebuild did not initialize range publication")
	}
}

func projectionHash(from, through *time.Time) hash.Hash {
	h := sha256.New()
	// Typed times cannot fail JSON encoding within the accepted SQL range.
	_ = hashRow(h, "projection-v1", struct{ From, Through *time.Time }{from, through})
	return h
}
func hashRow(h hash.Hash, kind string, row any) error {
	return json.NewEncoder(h).Encode(struct {
		Kind string
		Row  any
	}{kind, row})
}
