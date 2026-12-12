package mysql

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
)

func resultHash(id string, version uint64, rules, kind string, row any) []byte {
	b, _ := json.Marshal(struct {
		ID          string
		Version     uint64
		Rules, Kind string
		Row         any
	}{id, version, rules, kind, row})
	sum := sha256.Sum256(b)
	return sum[:]
}
func publicationHash(a portfolio.Account, m manifest) []byte {
	format := "publication-v2"
	if m.format == 3 {
		format = "publication-v3-sparse"
	}
	b, _ := json.Marshal(struct {
		Format                         string
		Account                        portfolio.Account
		From, Through                  sql.NullTime
		Events, Prices, Assets, Trades int
		Input                          []byte
	}{format, a, m.from, m.through, m.events, m.prices, m.assets, m.trades, m.inputRoot})
	sum := sha256.Sum256(b)
	return sum[:]
}
func publishFormat(ctx context.Context, tx *sql.Tx, id, root string, accepted time.Time, format int) error {
	if root == "" {
		_, err := tx.ExecContext(ctx, "UPDATE accounts SET projection_format=1,input_chain_hash=NULL,input_accepted_at=? WHERE account_id=?", accepted, id)
		return err
	}
	raw, err := hex.DecodeString(root)
	if err != nil || len(raw) != 32 {
		return corrupt("input publication root")
	}
	if _, err = tx.ExecContext(ctx, "UPDATE accounts SET projection_format=?,input_chain_hash=?,input_accepted_at=? WHERE account_id=?", format, raw, accepted, id); err != nil {
		return err
	}
	snap, m, err := loadHeader(ctx, tx, id, false)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "UPDATE accounts SET projection_hash=? WHERE account_id=?", publicationHash(snap.Account, m), id)
	return err
}
func fullPublication(ctx context.Context, tx *sql.Tx, snap portfolio.Snapshot, c portfolio.Change) error {
	events := append(append([]portfolio.EventRecord{}, snap.Events...), c.Events...)
	prices := append(append([]portfolio.PriceRecord{}, snap.Prices...), c.Prices...)
	p, err := portfolio.BindProjection(c.Projection, c.TargetVersion, events, prices)
	if err != nil {
		return err
	}
	accepted := snap.Account.CreatedAt
	for _, v := range events {
		if v.CreatedAt.After(accepted) {
			accepted = v.CreatedAt
		}
	}
	for _, v := range prices {
		if v.CreatedAt.After(accepted) {
			accepted = v.CreatedAt
		}
	}
	if p.SchemaVersion == 2 && p.Through.After(accepted) {
		accepted = p.Through
	}
	if err = writeProjection(ctx, tx, snap.Account.ID, p, c.TargetVersion, c.RulesVersion, len(events), len(prices)); err != nil {
		return err
	}
	return publishFormat(ctx, tx, snap.Account.ID, p.InputRoot, accepted, 3)
}
