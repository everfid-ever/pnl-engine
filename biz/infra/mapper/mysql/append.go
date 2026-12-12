package mysql

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
)

var _ portfolio.IAppendRepository = (*Store)(nil)

func (s *Store) UpdateAppend(ctx context.Context, id string, events []portfolio.EventRecord, prices []portfolio.PriceRecord, fn func(portfolio.AppendSnapshot) (portfolio.Change, error), full func(portfolio.Snapshot) (portfolio.Change, error)) (_ portfolio.WriteResult, err error) {
	if err = s.Check(ctx); err != nil {
		return portfolio.WriteResult{}, err
	}
	defer func() { err = storageError(err) }()
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return portfolio.WriteResult{}, err
	}
	defer tx.Rollback()
	snap, m, err := loadHeader(ctx, tx, id, true)
	if err != nil {
		return portfolio.WriteResult{}, err
	}
	stats := &portfolio.ExecutionStats{Mode: "append"}
	partial, err := loadAppendSnapshot(ctx, tx, snap, m, events, prices, stats)
	if err != nil {
		return portfolio.WriteResult{}, err
	}
	c, err := fn(partial)
	if err != nil {
		return portfolio.WriteResult{}, err
	}
	if c.TailPlan != nil && partial.FallbackReason == "" {
		plan := *c.TailPlan
		historical, reason, readErr := loadHistoricalTail(ctx, tx, snap, m, partial, plan, stats)
		if readErr != nil {
			return portfolio.WriteResult{}, readErr
		}
		if reason == "" {
			c, err = fn(historical)
			if err != nil {
				return portfolio.WriteResult{}, err
			}
			if c.FallbackReason == "" {
				partial = historical
				stats.Mode = "tail_replay"
				affected, from := plan.Before, historical.Checkpoint.AsOf
				stats.AffectedAt = &affected
				stats.ReplayFrom = &from
			}
		} else {
			c.FallbackReason = reason
		}
	}
	if c.FallbackReason != "" {
		stats.Mode, stats.FallbackReason = "full_replay", c.FallbackReason
		snap, err = loadSnapshot(ctx, tx, id, false, true)
		if err != nil {
			return portfolio.WriteResult{}, err
		}
		stats.EventRows += len(snap.Events)
		stats.PriceRows += len(snap.Prices)
		c, err = full(snap)
		if err != nil {
			return portfolio.WriteResult{}, err
		}
	}
	if err = ctx.Err(); err != nil {
		return portfolio.WriteResult{}, err
	}
	added := len(c.Events) + len(c.Prices)
	if added == 0 {
		if c.ReplaceProjection || c.TargetVersion != snap.Account.DataVersion || c.RulesVersion != snap.Account.RulesVersion || c.Duplicates < 0 {
			return portfolio.WriteResult{}, corrupt("append no-op")
		}
		if stats.Mode == "append" {
			audit, err := loadSnapshot(ctx, tx, id, false, true)
			if err != nil {
				return portfolio.WriteResult{}, err
			}
			stats.EventRows += len(audit.Events)
			stats.PriceRows += len(audit.Prices)
			stats.FallbackReason = "DUPLICATE_FULL_AUDIT"
		}
		stats.Mode = "duplicate"
	} else {
		if c.TargetVersion != snap.Account.DataVersion+1 || !c.ReplaceProjection || c.RulesVersion != snap.Account.RulesVersion || c.Projection.RulesDigest != snap.Account.RulesDigest {
			return portfolio.WriteResult{}, corrupt("append publication version")
		}
		for _, v := range c.Events {
			if v.DataVersion != c.TargetVersion {
				return portfolio.WriteResult{}, corrupt("append event version")
			}
		}
		for _, v := range c.Prices {
			if v.DataVersion != c.TargetVersion {
				return portfolio.WriteResult{}, corrupt("append price version")
			}
		}
		if err = appendInputs(ctx, tx, id, c); err != nil {
			return portfolio.WriteResult{}, err
		}
		if stats.Mode == "append" || stats.Mode == "tail_replay" {
			err = writeAppendProjection(ctx, tx, snap, m, partial, c, stats)
			stats.AppliedEvents = effectiveEventCount(partial.Events, c.Events)
		} else {
			err = fullPublication(ctx, tx, snap, c)
			stats.AppliedEvents = effectiveEventCount(snap.Events, c.Events)
		}
		if err != nil {
			return portfolio.WriteResult{}, err
		}
		if stats.Mode == "full_replay" {
			stored := compactProjection(c.Projection, nil)
			stats.WrittenAssetRows, stats.WrittenTradeRows = len(stored.Assets), len(stored.Trades)
		}
		if len(c.Projection.Checkpoints) > 0 {
			width := len(c.Projection.Checkpoints[0].Assets)
			if width > 0 {
				stats.RecomputedBoundaries = len(c.Projection.Assets) / width
			}
		}
	}
	if err = ctx.Err(); err != nil {
		return portfolio.WriteResult{}, err
	}
	if err = tx.Commit(); err != nil {
		return portfolio.WriteResult{}, err
	}
	return portfolio.WriteResult{Added: added, Duplicates: c.Duplicates, DataVersion: c.TargetVersion, RulesVersion: c.RulesVersion, Execution: stats}, nil
}
func effectiveEventCount(before, after []portfolio.EventRecord) int {
	latest := map[string]portfolio.EventRecord{}
	for _, group := range [][]portfolio.EventRecord{before, after} {
		for _, v := range group {
			if v.Event.Revision > latest[v.Event.ID].Event.Revision {
				latest[v.Event.ID] = v
			}
		}
	}
	count := 0
	for _, v := range latest {
		if v.Event.Type != pnl.Void {
			count++
		}
	}
	return count
}
func loadAppendSnapshot(ctx context.Context, tx *sql.Tx, snap portfolio.Snapshot, m manifest, events []portfolio.EventRecord, prices []portfolio.PriceRecord, stats *portfolio.ExecutionStats) (portfolio.AppendSnapshot, error) {
	p := portfolio.AppendSnapshot{Account: snap.Account, Projection: snap.Projection, EventRecords: m.events, PriceRecords: m.prices}
	known := portfolio.Snapshot{Account: snap.Account}
	if len(events) > 0 {
		terms := []string{}
		args := []any{snap.Account.ID}
		for _, v := range events {
			terms = append(terms, "(e.event_id=? AND (e.revision=? OR e.revision=(SELECT MAX(z.revision) FROM events z WHERE z.account_id=e.account_id AND z.event_id=e.event_id)))")
			args = append(args, v.Event.ID, v.Event.Revision)
		}
		if err := queryEvents(ctx, tx, &known, "SELECT "+eventColumns+" FROM events e WHERE e.account_id=? AND ("+strings.Join(terms, " OR ")+") ORDER BY e.event_id,e.revision", args...); err != nil {
			return p, err
		}
	}
	if len(prices) > 0 {
		terms := []string{}
		args := []any{snap.Account.ID}
		for _, v := range prices {
			terms = append(terms, "(p.asset=? AND p.observed_at=? AND (p.revision=? OR p.revision=(SELECT MAX(z.revision) FROM prices z WHERE z.account_id=p.account_id AND z.asset=p.asset AND z.observed_at=p.observed_at)))")
			args = append(args, v.Price.Asset, v.Price.ObservedAt, v.Price.Revision)
		}
		if err := queryPrices(ctx, tx, &known, "SELECT "+priceColumns+" FROM prices p WHERE p.account_id=? AND ("+strings.Join(terms, " OR ")+") ORDER BY p.asset,p.observed_at,p.revision", args...); err != nil {
			return p, err
		}
	}
	if !portfolio.VerifyInputHashes(known) {
		return p, corrupt("append identity hash")
	}
	p.KnownEvents, p.KnownPrices = known.Events, known.Prices
	stats.EventIdentityRows = len(known.Events)
	stats.PriceIdentityRows = len(known.Prices)
	if (m.format != 2 && m.format != 3) || len(m.inputRoot) != 32 || !m.accepted.Valid {
		p.FallbackReason = "PUBLICATION_NOT_INITIALIZED"
		return p, nil
	}
	if !bytes.Equal(publicationHash(snap.Account, m), m.hash) {
		return p, corrupt("publication checksum")
	}
	p.InputRoot, p.AcceptedAt = hex.EncodeToString(m.inputRoot), m.accepted.Time
	cp, reason, err := loadAppendHead(ctx, tx, snap, m, stats)
	if err != nil {
		return p, err
	}
	p.FallbackReason = reason
	p.Checkpoint = cp
	if reason != "" {
		return p, nil
	}
	var last pnl.EventCursor
	err = tx.QueryRowContext(ctx, `SELECT event_id,revision,occurred_at,event_order FROM events FORCE INDEX (idx_event_boundary) WHERE account_id=? AND occurred_at IS NOT NULL ORDER BY occurred_at DESC,event_order DESC LIMIT 1`, snap.Account.ID).Scan(&last.ID, &last.Revision, &last.At, &last.Sequence)
	if err == nil {
		p.LastEvent = &last
		stats.EventIdentityRows++
	} else if !errors.Is(err, sql.ErrNoRows) {
		return p, err
	}
	tail := portfolio.Snapshot{Account: snap.Account}
	if err = loadEffectiveRange(ctx, tx, &tail, cp.AsOf); err != nil {
		return p, err
	}
	if !portfolio.VerifyInputHashes(tail) {
		return p, corrupt("append range input hash")
	}
	p.Events, p.Prices = tail.Events, tail.Prices
	stats.EventRows = len(tail.Events)
	stats.PriceRows = len(tail.Prices)
	return p, nil
}
func loadAppendHead(ctx context.Context, tx *sql.Tx, snap portfolio.Snapshot, m manifest, stats *portfolio.ExecutionStats) (*pnl.Checkpoint, string, error) {
	if !m.from.Valid || !m.through.Valid || m.checkpoints == 0 {
		return nil, "NO_CHECKPOINT", nil
	}
	if m.checkpoints != int(m.through.Time.Sub(m.from.Time)/(24*time.Hour))+1 || m.checkpointBytes <= 0 || m.checkpointBytes > pnl.MaxCheckpointTotalBytes {
		return nil, "CHECKPOINT_MANIFEST", nil
	}
	var version uint64
	var rules, digest string
	var schema uint32
	var state, previous, hash []byte
	var size int
	err := tx.QueryRowContext(ctx, `SELECT data_version,rules_version,rules_digest,checkpoint_schema,OCTET_LENGTH(CAST(state AS CHAR)),CASE WHEN OCTET_LENGTH(CAST(state AS CHAR))<=? THEN state ELSE NULL END,previous_hash,state_hash FROM projection_checkpoints WHERE account_id=? AND as_of=?`, pnl.MaxCheckpointBytes*2, snap.Account.ID, m.through.Time).Scan(&version, &rules, &digest, &schema, &size, &state, &previous, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, "MISSING_CHECKPOINT_HEAD", nil
	}
	if err != nil {
		return nil, "", err
	}
	stats.CheckpointRows++
	cp := pnl.Checkpoint{}
	if size > pnl.MaxCheckpointBytes*2 || decode(state, &cp) != nil {
		return nil, "CHECKPOINT_JSON", nil
	}
	want, n, err := pnl.CheckpointDigest(cp)
	if err != nil || n > pnl.MaxCheckpointBytes || want != cp.Digest || !bytes.Equal(hash, checkpointHash(snap.Account.ID, version, want)) || !bytes.Equal(hash, m.checkpointHead) {
		return nil, "CHECKPOINT_CHECKSUM", nil
	}
	if schema != pnl.AppendCheckpointSchema || cp.SchemaVersion != schema || cp.Source == nil || cp.Source.Version != version || cp.Source.BaseVersion == 0 || cp.Source.BaseVersion > version || cp.Source.Format != pnl.AppendCoverageFormat || version != snap.Account.DataVersion || rules != snap.Account.RulesVersion || digest != snap.Account.RulesDigest || cp.RulesVersion != rules || cp.RulesDigest != digest || cp.InputDigest != hex.EncodeToString(m.inputRoot) || cp.EventRecords != m.events || cp.PriceRecords != m.prices || !cp.AsOf.Equal(m.through.Time) || !cp.From.Equal(m.from.Time) {
		return nil, "CHECKPOINT_IDENTITY", nil
	}
	if cp.PreviousDigest == "" {
		if len(previous) != 0 || m.checkpoints != 1 {
			return nil, "CHECKPOINT_CHAIN", nil
		}
	} else {
		var previousHash []byte
		var previousDigest string
		err = tx.QueryRowContext(ctx, `SELECT state_hash,state->>'$.digest' FROM projection_checkpoints WHERE account_id=? AND as_of<? ORDER BY as_of DESC LIMIT 1`, snap.Account.ID, cp.AsOf).Scan(&previousHash, &previousDigest)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, "CHECKPOINT_CHAIN", nil
		}
		if err != nil {
			return nil, "", err
		}
		stats.CheckpointRows++
		if !bytes.Equal(previousHash, previous) || previousDigest != cp.PreviousDigest {
			return nil, "CHECKPOINT_CHAIN", nil
		}
	}
	return &cp, "", nil
}

// marshalCheckpoint checks metadata only; financial validation belongs to Engine.
func marshalCheckpoint(cp pnl.Checkpoint) ([]byte, int, error) {
	digest, size, err := pnl.CheckpointDigest(cp)
	if err != nil {
		return nil, 0, err
	}
	if digest != cp.Digest || size > pnl.MaxCheckpointBytes {
		return nil, 0, corrupt("checkpoint size/checksum")
	}
	b, err := json.Marshal(cp)
	return b, size, err
}
