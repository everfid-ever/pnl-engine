package mysql

import (
	"context"
	"database/sql"
	"encoding/json"
	"reflect"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
	"github.com/everfid-ever/pnl-engine/biz/infra/mapper/mysql/internal/rowcodec"
	"github.com/everfid-ever/pnl-engine/types/errno"
)

// seedState 去掉来源/覆盖/摘要等发布元数据，只保留可比较的金融状态，
// 用于确认候选投影确实从种子检查点出发。
func seedState(cp pnl.Checkpoint) pnl.Checkpoint {
	cp.Source = nil
	cp.InputDigest = ""
	cp.EventRecords = 0
	cp.PriceRecords = 0
	cp.Digest = ""
	return cp
}

// writeAppendProjection 只重写检查点之后的受影响尾部：
// 先验证候选投影与种子检查点同源，再压缩相同行、删除旧尾部、写入新行和检查点链，
// 最后更新账户发布头。检查点之前的前缀保持原字节不动。
func writeAppendProjection(ctx context.Context, tx *sql.Tx, snap portfolio.Snapshot, m manifest, partial portfolio.AppendSnapshot, c portfolio.Change, stats *portfolio.ExecutionStats) error {
	p := c.Projection
	// 种子检查点必须是候选投影的起点，且未受影响的元数据必须完全一致；
	// 否则无法安全复用已发布前缀。
	seed := partial.Checkpoint
	if seed == nil || len(p.Checkpoints) == 0 || p.From == nil || !p.From.Equal(seed.From) || p.SchemaVersion != 2 || p.Through.Before(seed.AsOf) || p.InputRoot == "" || !reflect.DeepEqual(seedState(p.Checkpoints[0]), seedState(*seed)) {
		return rowcodec.Corrupt("append seed")
	}
	// 先验证密集候选的行数结构：每个新增日边界都必须覆盖全部资产/币对，
	// 并产生对应的逐日检查点。
	days := int(p.Through.Sub(seed.AsOf) / (24 * time.Hour))
	if len(p.Assets) != days*len(seed.Assets) || len(p.Trades) != days*len(seed.Trades) || len(p.Checkpoints) != days+1 {
		return rowcodec.Corrupt("append row counts")
	}
	oldDays := int(m.through.Time.Sub(seed.AsOf) / (24 * time.Hour))
	if oldDays < 0 || (oldDays > 0 && !partial.Recompute) {
		return rowcodec.Corrupt("tail publication bounds")
	}
	// 先校验完整密集候选结果，再省略相同行。
	// 不能因为某行即将被压缩，就跳过其中非法元数据的校验。
	stateManifest := &manifest{}
	for _, r := range p.Assets {
		if !r.AsOf.After(seed.AsOf) || r.AsOf.After(p.Through) || !validAssetState(r.State, p.RulesDigest, stateManifest) || r.State.SchemaVersion != 2 || !r.State.AsOf.Equal(r.AsOf) || r.State.RulesVersion != c.RulesVersion || r.State.Quantity != r.Quantity.String() {
			return rowcodec.Corrupt("append asset state")
		}
	}
	for _, r := range p.Trades {
		if !r.AsOf.After(seed.AsOf) || r.AsOf.After(p.Through) || !validTradeState(r.State, p.RulesDigest, stateManifest) || r.State.SchemaVersion != 2 || !r.State.AsOf.Equal(r.AsOf) || r.State.RulesVersion != c.RulesVersion {
			return rowcodec.Corrupt("append trade state")
		}
	}

	// 尾部删除数来自已验证的稀疏状态变化，不能用天数乘维度估算。
	// 删除和补写范围均严格晚于种子边界，未受影响前缀保留原字节。
	oldAssetRows, oldTradeRows := partial.TailAssetRows, partial.TailTradeRows
	p = compactProjection(p, seed)
	stats.WrittenAssetRows, stats.WrittenTradeRows = len(p.Assets), len(p.Trades)
	// 尾部删除必须精确匹配已知行数；数量不符说明已有发布链与本次候选不一致。
	if oldDays > 0 {
		for _, item := range []struct {
			table    string
			expected int
			counter  *int
		}{{"asset_pnl", oldAssetRows, &stats.DeletedAssetRows}, {"trade_pnl", oldTradeRows, &stats.DeletedTradeRows}, {"projection_checkpoints", oldDays, &stats.DeletedCheckpoints}} {
			result, err := tx.ExecContext(ctx, "DELETE FROM "+item.table+" WHERE account_id=? AND as_of>?", snap.Account.ID, seed.AsOf)
			if err != nil {
				return err
			}
			count, err := result.RowsAffected()
			if err != nil {
				return err
			}
			if count != int64(item.expected) {
				return rowcodec.Corrupt("tail deleted counts")
			}
			*item.counter = int(count)
		}
	}
	for _, r := range p.Assets {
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
	removedBytes := oldSize
	if partial.Recompute {
		removedBytes = partial.TailCheckpointBytes
	}
	total := m.checkpointBytes - removedBytes
	if total < 0 {
		return rowcodec.Corrupt("tail checkpoint bytes")
	}
	// 检查点链从种子之后逐日重建：首行原地更新，其余插入；
	// 每个检查点的 previous 都绑定上一版摘要，最后把新链头写回账户发布头。
	previousDigest := seed.PreviousDigest
	previousHash := checkpointHash(snap.Account.ID, seed.Source.Version, seed.Digest)
	for i, cp := range p.Checkpoints {
		if cp.SchemaVersion != pnl.CheckpointSchema || cp.ProjectionSchema != p.SchemaVersion || cp.Source == nil || cp.Source.Version != c.TargetVersion || cp.Source.BaseVersion != seed.Source.BaseVersion || cp.Source.Format != pnl.AppendCoverageFormat || cp.InputDigest != p.InputRoot || cp.EventRecords != m.events+len(c.Events) || cp.PriceRecords != m.prices+len(c.Prices) || cp.PreviousDigest != previousDigest || !cp.AsOf.Equal(seed.AsOf.AddDate(0, 0, i)) || !cp.From.Equal(seed.From) || cp.RulesDigest != p.RulesDigest || cp.RulesVersion != c.RulesVersion {
			return rowcodec.Corrupt("append checkpoint metadata")
		}
		state, size, err := marshalCheckpoint(cp)
		if err != nil {
			return err
		}
		total += size
		if total > pnl.MaxCheckpointTotalBytes {
			return &pnl.Error{Reason: errno.ReasonCheckpointSize}
		}
		if total < 0 {
			return rowcodec.Corrupt("checkpoint total size")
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
				return rowcodec.Corrupt("checkpoint head changed")
			}
		} else {
			if _, err = tx.ExecContext(ctx, `INSERT INTO projection_checkpoints(account_id,as_of,data_version,rules_version,rules_digest,checkpoint_schema,state,previous_hash,state_hash) VALUES(?,?,?,?,?,?,?,?,?)`, snap.Account.ID, cp.AsOf, c.TargetVersion, c.RulesVersion, p.RulesDigest, cp.SchemaVersion, state, previousHash, hash); err != nil {
				return err
			}
		}
		previousHash, previousDigest = hash, cp.Digest
	}
	if _, err = tx.ExecContext(ctx, `UPDATE accounts SET data_version=?,projected_data_version=?,event_records=?,price_records=?,projection_through=?,projection_asset_rows=?,projection_trade_rows=?,checkpoint_count=?,checkpoint_head_hash=?,checkpoint_bytes=? WHERE account_id=?`, c.TargetVersion, c.TargetVersion, m.events+len(c.Events), m.prices+len(c.Prices), p.Through, m.assets-oldAssetRows+len(p.Assets), m.trades-oldTradeRows+len(p.Trades), m.checkpoints-oldDays+days, previousHash, total, snap.Account.ID); err != nil {
		return err
	}
	return publishFormat(ctx, tx, snap.Account.ID, p.InputRoot, c.AcceptedAt)
}
