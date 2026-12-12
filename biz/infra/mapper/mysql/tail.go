package mysql

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
)

// loadHistoricalTail verifies the candidate-to-head chain rather than loading
// unaffected checkpoint/input history to recompute a global checksum.
func loadHistoricalTail(ctx context.Context, tx *sql.Tx, snap portfolio.Snapshot, m manifest, current portfolio.AppendSnapshot, plan portfolio.TailPlan, stats *portfolio.ExecutionStats) (portfolio.AppendSnapshot, string, error) {
	safe := func(at time.Time) bool { return at.Before(plan.Before) || (plan.Inclusive && at.Equal(plan.Before)) }
	if current.Checkpoint != nil && safe(current.Checkpoint.AsOf) {
		current.Recompute = true
		_, current.TailCheckpointBytes, _ = pnl.CheckpointDigest(*current.Checkpoint)
		return current, "", nil
	}
	p := current
	p.Recompute = true
	p.Events = nil
	p.Prices = nil
	p.Checkpoint = nil
	p.TailCheckpointBytes = 0
	op := "<"
	if plan.Inclusive {
		op = "<="
	}
	var boundary time.Time
	err := tx.QueryRowContext(ctx, "SELECT as_of FROM projection_checkpoints WHERE account_id=? AND as_of"+op+"? ORDER BY as_of DESC LIMIT 1", snap.Account.ID, plan.Before).Scan(&boundary)
	if errors.Is(err, sql.ErrNoRows) {
		return p, "NO_SAFE_TAIL_CHECKPOINT", nil
	}
	if err != nil {
		return p, "", err
	}
	stats.CheckpointRows++
	rows, err := tx.QueryContext(ctx, `SELECT as_of,data_version,rules_version,rules_digest,checkpoint_schema,OCTET_LENGTH(CAST(state AS CHAR)),CASE WHEN OCTET_LENGTH(CAST(state AS CHAR))<=? THEN state ELSE NULL END,previous_hash,state_hash FROM projection_checkpoints WHERE account_id=? AND as_of>=? ORDER BY as_of`, pnl.MaxCheckpointBytes*2, snap.Account.ID, boundary)
	if err != nil {
		return p, "", err
	}
	var previousHash []byte
	previousDigest := ""
	var firstPrevious []byte
	count := 0
	reason := ""
	var last pnl.Checkpoint
	for rows.Next() {
		var at time.Time
		var version uint64
		var rules, digest string
		var schema uint32
		var size int
		var state, prev, hash []byte
		if err = rows.Scan(&at, &version, &rules, &digest, &schema, &size, &state, &prev, &hash); err != nil {
			rows.Close()
			return p, "", err
		}
		stats.CheckpointRows++
		cp := pnl.Checkpoint{}
		if size > pnl.MaxCheckpointBytes*2 || decode(state, &cp) != nil {
			reason = "TAIL_CHECKPOINT_JSON"
			break
		}
		want, n, err := pnl.CheckpointDigest(cp)
		if err != nil || n > pnl.MaxCheckpointBytes || cp.Digest != want || !bytes.Equal(hash, checkpointHash(snap.Account.ID, version, want)) {
			reason = "TAIL_CHECKPOINT_CHECKSUM"
			break
		}
		if schema != pnl.AppendCheckpointSchema || cp.SchemaVersion != schema || cp.ProjectionSchema != 2 || cp.Source == nil || cp.Source.Version != version || version == 0 || version > snap.Account.DataVersion || cp.Source.BaseVersion != current.Checkpoint.Source.BaseVersion || cp.Source.Format != pnl.AppendCoverageFormat || cp.EventRecords < cp.EffectiveEvents || cp.EventRecords > m.events || cp.PriceRecords > m.prices || rules != snap.Account.RulesVersion || digest != snap.Account.RulesDigest || cp.RulesVersion != rules || cp.RulesDigest != digest || !cp.AsOf.Equal(at) || !cp.From.Equal(m.from.Time) || !at.Equal(boundary.AddDate(0, 0, count)) || at.After(m.through.Time) {
			reason = "TAIL_CHECKPOINT_IDENTITY"
			break
		}
		if count == 0 {
			firstPrevious = append([]byte(nil), prev...)
			copy := cp
			p.Checkpoint = &copy
		} else if !bytes.Equal(prev, previousHash) || cp.PreviousDigest != previousDigest {
			reason = "TAIL_CHECKPOINT_CHAIN"
			break
		}
		if count > 0 && m.format == 3 {
			delta := compactProjection(pnl.Projection{Assets: checkpointAssets(cp), Trades: checkpointTrades(cp)}, &last)
			p.TailAssetRows += len(delta.Assets)
			p.TailTradeRows += len(delta.Trades)
		}
		p.TailCheckpointBytes += n
		if p.TailCheckpointBytes > m.checkpointBytes || p.TailCheckpointBytes > pnl.MaxCheckpointTotalBytes {
			reason = "TAIL_CHECKPOINT_SIZE"
			break
		}
		previousHash, previousDigest = hash, cp.Digest
		last = cp
		count++
	}
	readErr, closeErr := rows.Err(), rows.Close()
	if readErr != nil {
		return p, "", readErr
	}
	if closeErr != nil {
		return p, "", closeErr
	}
	if reason != "" {
		return p, reason, nil
	}
	expected := int(m.through.Time.Sub(boundary)/(24*time.Hour)) + 1
	if count != expected || p.Checkpoint == nil || !last.AsOf.Equal(m.through.Time) || !bytes.Equal(previousHash, m.checkpointHead) || last.Source.Version != snap.Account.DataVersion || last.InputDigest != hex.EncodeToString(m.inputRoot) || last.EventRecords != m.events || last.PriceRecords != m.prices {
		return p, "TAIL_CHECKPOINT_HEAD", nil
	}
	if boundary.Equal(m.from.Time) {
		if len(firstPrevious) != 0 || p.Checkpoint.PreviousDigest != "" {
			return p, "TAIL_CHECKPOINT_PREFIX", nil
		}
	} else {
		var prevHash []byte
		var prevDigest string
		var prevAt time.Time
		err = tx.QueryRowContext(ctx, `SELECT as_of,state_hash,state->>'$.digest' FROM projection_checkpoints WHERE account_id=? AND as_of<? ORDER BY as_of DESC LIMIT 1`, snap.Account.ID, boundary).Scan(&prevAt, &prevHash, &prevDigest)
		if errors.Is(err, sql.ErrNoRows) {
			return p, "TAIL_CHECKPOINT_PREFIX", nil
		}
		if err != nil {
			return p, "", err
		}
		stats.CheckpointRows++
		if !prevAt.Equal(boundary.AddDate(0, 0, -1)) || !bytes.Equal(prevHash, firstPrevious) || prevDigest != p.Checkpoint.PreviousDigest {
			return p, "TAIL_CHECKPOINT_PREFIX", nil
		}
	}
	tail := portfolio.Snapshot{Account: snap.Account}
	if err = loadEffectiveRange(ctx, tx, &tail, boundary); err != nil {
		return p, "", err
	}
	if !portfolio.VerifyInputHashes(tail) {
		return p, "", corrupt("historical range input hash")
	}
	p.Events, p.Prices = tail.Events, tail.Prices
	stats.EventRows += len(tail.Events)
	stats.PriceRows += len(tail.Prices)
	return p, "", nil
}

func loadEffectiveRange(ctx context.Context, tx *sql.Tx, tail *portfolio.Snapshot, at time.Time) error {
	if err := queryEvents(ctx, tx, tail, "SELECT "+eventColumns+` FROM events e FORCE INDEX (idx_event_boundary) WHERE e.account_id=? AND e.occurred_at>=? AND e.event_type<>'VOID' AND NOT EXISTS (SELECT 1 FROM events z FORCE INDEX (PRIMARY) WHERE z.account_id=e.account_id AND z.event_id=e.event_id AND z.revision>e.revision) ORDER BY e.occurred_at,e.event_order`, tail.Account.ID, at); err != nil {
		return err
	}
	return queryPrices(ctx, tx, tail, "SELECT "+priceColumns+` FROM prices p FORCE INDEX (idx_price_boundary) WHERE p.account_id=? AND p.observed_at>? AND NOT EXISTS (SELECT 1 FROM prices z FORCE INDEX (PRIMARY) WHERE z.account_id=p.account_id AND z.asset=p.asset AND z.observed_at=p.observed_at AND z.revision>p.revision) ORDER BY p.asset,p.observed_at`, tail.Account.ID, at)
}
