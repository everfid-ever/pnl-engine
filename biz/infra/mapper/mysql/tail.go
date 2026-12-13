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
	"github.com/everfid-ever/pnl-engine/biz/infra/mapper/mysql/internal/ledger"
	"github.com/everfid-ever/pnl-engine/biz/infra/mapper/mysql/internal/rowcodec"
)

// loadHistoricalTail 校验候选检查点到已发布链头的连续链，
// 并把读取范围收缩到安全边界之后；不重算未受影响的全局摘要。
// 任一点缺失、摘要/身份/链不一致都会返回原因，由调用方退回完整回放。
func loadHistoricalTail(ctx context.Context, tx *sql.Tx, snap portfolio.Snapshot, m manifest, current portfolio.AppendSnapshot, plan portfolio.TailPlan, stats *portfolio.ExecutionStats) (portfolio.AppendSnapshot, string, error) {
	// 当前检查点已经严格早于受影响时刻时可直接复用，只需标记 Recompute。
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
	// 在计划边界之前（或包含边界）找最新的检查点作为重算起点；
	// 找不到说明没有可证明安全的前缀，必须完整回放。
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
		if size > pnl.MaxCheckpointBytes*2 || rowcodec.Decode(state, &cp) != nil {
			reason = "TAIL_CHECKPOINT_JSON"
			break
		}
		want, n, err := pnl.CheckpointDigest(cp)
		if err != nil || n > pnl.MaxCheckpointBytes || cp.Digest != want || !bytes.Equal(hash, checkpointHash(snap.Account.ID, version, want)) {
			reason = "TAIL_CHECKPOINT_CHECKSUM"
			break
		}
		if schema != pnl.CheckpointSchema || cp.SchemaVersion != schema || cp.ProjectionSchema != 2 || cp.Source == nil || cp.Source.Version != version || version == 0 || version > snap.Account.DataVersion || cp.Source.BaseVersion != current.Checkpoint.Source.BaseVersion || cp.Source.Format != pnl.AppendCoverageFormat || cp.EventRecords < cp.EffectiveEvents || cp.EventRecords > m.events || cp.PriceRecords > m.prices || rules != snap.Account.RulesVersion || digest != snap.Account.RulesDigest || cp.RulesVersion != rules || cp.RulesDigest != digest || !cp.AsOf.Equal(at) || !cp.From.Equal(m.from.Time) || !at.Equal(boundary.AddDate(0, 0, count)) || at.After(m.through.Time) {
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
			// 按上一检查点判断当前状态实际新增的稀疏行数。
			candidate := pnl.Projection{
				Assets: make([]pnl.AssetSnapshot, 0, len(cp.Assets)),
				Trades: make([]pnl.TradeSnapshot, 0, len(cp.Trades)),
			}
			for _, asset := range cp.Assets {
				candidate.Assets = append(candidate.Assets, pnl.AssetSnapshot{Asset: asset.Asset, AsOf: cp.AsOf, State: asset.State})
			}
			for _, trade := range cp.Trades {
				candidate.Trades = append(candidate.Trades, pnl.TradeSnapshot{Symbol: trade.Symbol, AsOf: cp.AsOf, State: trade.State})
			}
			delta := compactProjection(candidate, &last)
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
	// 读到的链必须恰好覆盖边界到已发布链头，且链头身份/输入根/计数
	// 与账户发布头完全一致，才允许复用这段前缀。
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
	if err = ledger.LoadEffectiveRange(ctx, tx, &tail, boundary); err != nil {
		return p, "", err
	}
	if !portfolio.VerifyInputHashes(tail) {
		return p, "", rowcodec.Corrupt("historical range input hash")
	}
	p.Events, p.Prices = tail.Events, tail.Prices
	stats.EventRows += len(tail.Events)
	stats.PriceRows += len(tail.Prices)
	return p, "", nil
}
