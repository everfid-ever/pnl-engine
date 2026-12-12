package mysql

import (
	"context"
	"database/sql"
	"encoding/json"
	"reflect"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
)

func seedState(cp pnl.Checkpoint) pnl.Checkpoint {
	cp.Source = nil
	cp.InputDigest = ""
	cp.EventRecords = 0
	cp.PriceRecords = 0
	cp.Digest = ""
	return cp
}
func writeAppendProjection(ctx context.Context, tx *sql.Tx, snap portfolio.Snapshot, m manifest, partial portfolio.AppendSnapshot, c portfolio.Change) error {
	p := c.Projection
	seed := partial.Checkpoint
	if seed == nil || len(p.Checkpoints) == 0 || p.From == nil || !p.From.Equal(seed.From) || p.SchemaVersion != 2 || p.Through.Before(seed.AsOf) || p.InputRoot == "" || !reflect.DeepEqual(seedState(p.Checkpoints[0]), seedState(*seed)) {
		return corrupt("append seed")
	}
	days := int(p.Through.Sub(seed.AsOf) / (24 * time.Hour))
	if len(p.Assets) != days*len(seed.Assets) || len(p.Trades) != days*len(seed.Trades) || len(p.Checkpoints) != days+1 {
		return corrupt("append row counts")
	}
	stateManifest := &manifest{}
	for _, r := range p.Assets {
		if !r.AsOf.After(seed.AsOf) || r.AsOf.After(p.Through) || !validAssetState(r.State, p.RulesDigest, stateManifest) || r.State.SchemaVersion != 2 || !r.State.AsOf.Equal(r.AsOf) || r.State.RulesVersion != c.RulesVersion || r.State.Quantity != r.Quantity.String() {
			return corrupt("append asset state")
		}
		row := assetRow{r.Asset, r.AsOf.UTC(), r.Quantity.String(), decimalPtr(r.Value), decimalPtr(r.DailyPNL), r.State}
		state, err := json.Marshal(r.State)
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO asset_pnl(account_id,asset,as_of,asset_amount,asset_value,daily_pnl,state,data_version,rules_version,state_hash) VALUES(?,?,?,?,?,?,?,?,?,?)`, snap.Account.ID, r.Asset, r.AsOf, row.Amount, row.Value, row.Daily, state, c.TargetVersion, c.RulesVersion, resultHash(snap.Account.ID, c.TargetVersion, c.RulesVersion, "asset-v2", row)); err != nil {
			return err
		}
	}
	for _, r := range p.Trades {
		if !r.AsOf.After(seed.AsOf) || r.AsOf.After(p.Through) || !validTradeState(r.State, p.RulesDigest, stateManifest) || r.State.SchemaVersion != 2 || !r.State.AsOf.Equal(r.AsOf) || r.State.RulesVersion != c.RulesVersion {
			return corrupt("append trade state")
		}
		row := tradeRow{r.Symbol, r.Base, r.Quote, r.AsOf.UTC(), r.State}
		state, err := json.Marshal(r.State)
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO trade_pnl(account_id,symbol,base_asset,quote_asset,as_of,state,data_version,rules_version,state_hash) VALUES(?,?,?,?,?,?,?,?,?)`, snap.Account.ID, r.Symbol, r.Base, r.Quote, r.AsOf, state, c.TargetVersion, c.RulesVersion, resultHash(snap.Account.ID, c.TargetVersion, c.RulesVersion, "trade-v2", row)); err != nil {
			return err
		}
	}
	_, oldSize, err := pnl.CheckpointDigest(*seed)
	if err != nil {
		return err
	}
	total := m.checkpointBytes - oldSize
	previousDigest := seed.PreviousDigest
	previousHash := checkpointHash(snap.Account.ID, snap.Account.DataVersion, seed.Digest)
	for i, cp := range p.Checkpoints {
		if cp.SchemaVersion != pnl.AppendCheckpointSchema || cp.ProjectionSchema != p.SchemaVersion || cp.Source == nil || cp.Source.Version != c.TargetVersion || cp.Source.BaseVersion != seed.Source.BaseVersion || cp.Source.Format != pnl.AppendCoverageFormat || cp.InputDigest != p.InputRoot || cp.EventRecords != m.events+len(c.Events) || cp.PriceRecords != m.prices+len(c.Prices) || cp.PreviousDigest != previousDigest || !cp.AsOf.Equal(seed.AsOf.AddDate(0, 0, i)) || !cp.From.Equal(seed.From) || cp.RulesDigest != p.RulesDigest || cp.RulesVersion != c.RulesVersion {
			return corrupt("append checkpoint metadata")
		}
		state, size, err := marshalCheckpoint(cp)
		if err != nil {
			return err
		}
		total += size
		if total > pnl.MaxCheckpointTotalBytes {
			return &pnl.Error{Reason: "CHECKPOINT_SIZE"}
		}
		if total < 0 {
			return corrupt("checkpoint total size")
		}
		hash := checkpointHash(snap.Account.ID, c.TargetVersion, cp.Digest)
		if i == 0 {
			result, err := tx.ExecContext(ctx, `UPDATE projection_checkpoints SET data_version=?,state=?,state_hash=? WHERE account_id=? AND as_of=? AND state_hash=?`, c.TargetVersion, state, hash, snap.Account.ID, cp.AsOf, previousHash)
			if err != nil {
				return err
			}
			n, err := result.RowsAffected()
			if err != nil {
				return err
			}
			if n != 1 {
				return corrupt("checkpoint head changed")
			}
		} else {
			if _, err = tx.ExecContext(ctx, `INSERT INTO projection_checkpoints(account_id,as_of,data_version,rules_version,rules_digest,checkpoint_schema,state,previous_hash,state_hash) VALUES(?,?,?,?,?,?,?,?,?)`, snap.Account.ID, cp.AsOf, c.TargetVersion, c.RulesVersion, p.RulesDigest, cp.SchemaVersion, state, previousHash, hash); err != nil {
				return err
			}
		}
		previousHash, previousDigest = hash, cp.Digest
	}
	if _, err = tx.ExecContext(ctx, `UPDATE accounts SET data_version=?,projected_data_version=?,event_records=?,price_records=?,projection_through=?,projection_asset_rows=?,projection_trade_rows=?,checkpoint_count=?,checkpoint_head_hash=?,checkpoint_bytes=? WHERE account_id=?`, c.TargetVersion, c.TargetVersion, m.events+len(c.Events), m.prices+len(c.Prices), p.Through, m.assets+len(p.Assets), m.trades+len(p.Trades), m.checkpoints+days, previousHash, total, snap.Account.ID); err != nil {
		return err
	}
	return publishFormat(ctx, tx, snap.Account.ID, p.InputRoot, c.AcceptedAt)
}
