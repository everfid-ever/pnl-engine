package mysql

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
	"github.com/everfid-ever/pnl-engine/biz/infra/mapper/mysql/internal/ledger"
	"github.com/everfid-ever/pnl-engine/biz/infra/mapper/mysql/internal/rowcodec"
	"github.com/everfid-ever/pnl-engine/types/enum"
	"github.com/everfid-ever/pnl-engine/types/errno"
)

var _ portfolio.IAppendRepository = (*Store)(nil)

// UpdateAppend 在同一 RR 事务内完成增量发布。执行策略依次降级：
// append（检查点续算）→ tail_replay（历史尾部重算）→ full_replay（完整回放）；
// 纯重复输入进入 duplicate，只做完整性审计，不写入也不推进版本。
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
	// 先锁账户发布头，再按同一事务读取范围数据，避免候选计算与并发版本混用。
	snap, m, err := loadHeader(ctx, tx, id, true)
	if err != nil {
		return portfolio.WriteResult{}, err
	}
	stats := &portfolio.ExecutionStats{Mode: "append"}
	// 读取本批命中的身份、可信检查点和受影响范围；读取过程已校验输入摘要与检查点链。
	partial, err := loadAppendSnapshot(ctx, tx, snap, m, events, prices, stats)
	if err != nil {
		return portfolio.WriteResult{}, err
	}
	// 领域回调只做内存计算，通过 FallbackReason/TailPlan 指示下一步策略。
	c, err := fn(partial)
	if err != nil {
		return portfolio.WriteResult{}, err
	}
	// 若无法直接追加，但领域给出了安全的历史起点，则重读该尾段后再算一次；
	// 读不到安全点或仍无法追加时，下面会退回完整回放。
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
	// 可信条件不足时，在原事务和账户锁内完整读取并回放；不拼接另一快照的历史。
	if c.FallbackReason != "" {
		stats.Mode, stats.FallbackReason = "full_replay", c.FallbackReason
		snap, err = loadSnapshot(ctx, tx, id, false, true, nil)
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
		// 纯重复输入只能返回当前版本；不能借重试修复投影或切换规则。
		if c.ReplaceProjection || c.TargetVersion != snap.Account.DataVersion || c.RulesVersion != snap.Account.RulesVersion || c.Duplicates < 0 {
			return portfolio.WriteResult{}, rowcodec.Corrupt("append no-op")
		}
		// 纯重复也校验已存内容，但不写结果、不修复坏状态、不推进发布版本。
		if stats.Mode == "append" {
			audit, err := loadSnapshot(ctx, tx, id, false, true, nil)
			if err != nil {
				return portfolio.WriteResult{}, err
			}
			stats.EventRows += len(audit.Events)
			stats.PriceRows += len(audit.Prices)
			stats.FallbackReason = "DUPLICATE_FULL_AUDIT"
		}
		stats.Mode = "duplicate"
	} else {
		// 新增输入必须恰好推进一个版本，且投影规则摘要与账户发布头一致；
		// 任何一项不符都说明领域结果与持久化状态不一致。
		if c.TargetVersion != snap.Account.DataVersion+1 || !c.ReplaceProjection || c.RulesVersion != snap.Account.RulesVersion || c.Projection.RulesDigest != snap.Account.RulesDigest {
			return portfolio.WriteResult{}, rowcodec.Corrupt("append publication version")
		}
		for _, v := range c.Events {
			if v.DataVersion != c.TargetVersion {
				return portfolio.WriteResult{}, rowcodec.Corrupt("append event version")
			}
		}
		for _, v := range c.Prices {
			if v.DataVersion != c.TargetVersion {
				return portfolio.WriteResult{}, rowcodec.Corrupt("append price version")
			}
		}
		// 本批输入、受影响结果、检查点链和账户发布头共用一次提交。
		// 其中任意一步失败，事务回滚，不能只发布成功的一部分。
		if err = ledger.Append(ctx, tx, id, c.Events, c.Prices); err != nil {
			return portfolio.WriteResult{}, err
		}
		// 增量/尾部模式只替换检查点之后的受影响行并复用前缀；
		// 完整回放模式整体替换投影和检查点链。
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
	// 只有 COMMIT 返回成功才报告本次写入成功；响应丢失时由相同输入重试确认幂等结果。
	if err = tx.Commit(); err != nil {
		return portfolio.WriteResult{}, err
	}
	return portfolio.WriteResult{Added: added, Duplicates: c.Duplicates, DataVersion: c.TargetVersion, RulesVersion: c.RulesVersion, Execution: stats}, nil
}

// effectiveEventCount 统计最新修订中未被 VOID 的事件数量，仅用于执行统计。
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
		if v.Event.Type != enum.Void {
			count++
		}
	}
	return count
}

// loadAppendSnapshot 组装增量计算所需的受限快照：本批命中的身份、
// 可信检查点、最后事件以及检查点之后的范围内输入。
// 发布头未初始化或任一校验失败时返回 FallbackReason，而不是强行续算。
func loadAppendSnapshot(ctx context.Context, tx *sql.Tx, snap portfolio.Snapshot, m manifest, events []portfolio.EventRecord, prices []portfolio.PriceRecord, stats *portfolio.ExecutionStats) (portfolio.AppendSnapshot, error) {
	p := portfolio.AppendSnapshot{Account: snap.Account, Projection: snap.Projection, EventRecords: m.events, PriceRecords: m.prices}
	known, err := ledger.LoadIdentities(ctx, tx, snap.Account, events, prices)
	if err != nil {
		return p, err
	}
	p.KnownEvents, p.KnownPrices = known.Events, known.Prices
	stats.EventIdentityRows = len(known.Events)
	stats.PriceIdentityRows = len(known.Prices)
	if m.format != 3 || len(m.inputRoot) != 32 || !m.accepted.Valid {
		p.FallbackReason = "PUBLICATION_NOT_INITIALIZED"
		return p, nil
	}
	if !bytes.Equal(publicationHash(snap.Account, m), m.hash) {
		return p, rowcodec.Corrupt("publication checksum")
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
	last, err := ledger.LastEvent(ctx, tx, snap.Account.ID)
	if err != nil {
		return p, err
	}
	if last != nil {
		p.LastEvent = last
		stats.EventIdentityRows++
	}
	tail := portfolio.Snapshot{Account: snap.Account}
	if err = ledger.LoadEffectiveRange(ctx, tx, &tail, cp.AsOf); err != nil {
		return p, err
	}
	if !portfolio.VerifyInputHashes(tail) {
		return p, rowcodec.Corrupt("append range input hash")
	}
	p.Events, p.Prices = tail.Events, tail.Prices
	stats.EventRows = len(tail.Events)
	stats.PriceRows = len(tail.Prices)
	return p, nil
}

// loadAppendHead 读取发布头指向的最新检查点，并验证其摘要、来源身份、
// 输入覆盖计数和前序链。返回空 reason 才表示该检查点可用于续算。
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
	if size > pnl.MaxCheckpointBytes*2 || rowcodec.Decode(state, &cp) != nil {
		return nil, "CHECKPOINT_JSON", nil
	}
	want, n, err := pnl.CheckpointDigest(cp)
	if err != nil || n > pnl.MaxCheckpointBytes || want != cp.Digest || !bytes.Equal(hash, checkpointHash(snap.Account.ID, version, want)) || !bytes.Equal(hash, m.checkpointHead) {
		return nil, errno.ReasonCheckpointChecksum, nil
	}
	if schema != pnl.CheckpointSchema || cp.SchemaVersion != schema || cp.Source == nil || cp.Source.Version != version || cp.Source.BaseVersion == 0 || cp.Source.BaseVersion > version || cp.Source.Format != pnl.AppendCoverageFormat || version != snap.Account.DataVersion || rules != snap.Account.RulesVersion || digest != snap.Account.RulesDigest || cp.RulesVersion != rules || cp.RulesDigest != digest || cp.InputDigest != hex.EncodeToString(m.inputRoot) || cp.EventRecords != m.events || cp.PriceRecords != m.prices || !cp.AsOf.Equal(m.through.Time) || !cp.From.Equal(m.from.Time) {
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

// marshalCheckpoint 只校验状态元数据，金融语义由 Engine 校验。
func marshalCheckpoint(cp pnl.Checkpoint) ([]byte, int, error) {
	digest, size, err := pnl.CheckpointDigest(cp)
	if err != nil {
		return nil, 0, err
	}
	if digest != cp.Digest || size > pnl.MaxCheckpointBytes {
		return nil, 0, rowcodec.Corrupt("checkpoint size/checksum")
	}
	b, err := json.Marshal(cp)
	return b, size, err
}
