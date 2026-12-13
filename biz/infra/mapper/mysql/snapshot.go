package mysql

import (
	"context"
	"database/sql"

	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
	"github.com/everfid-ever/pnl-engine/biz/infra/mapper/mysql/internal/ledger"
	"github.com/everfid-ever/pnl-engine/biz/infra/mapper/mysql/internal/rowcodec"
)

type manifest struct {
	schema                         uint32
	events, prices, assets, trades int
	from, through                  sql.NullTime
	hash                           []byte
	format                         int
	inputRoot, checkpointHead      []byte
	accepted                       sql.NullTime
	checkpoints, checkpointBytes   int
}

// loadHeader 读取账户发布头和投影边界；lock=true 时先取账户行锁，
// 保证后续读取和计算看到同一发布版本。
func loadHeader(ctx context.Context, tx *sql.Tx, id string, lock bool) (portfolio.Snapshot, manifest, error) {
	var snap portfolio.Snapshot
	var m manifest
	query := "SELECT " + accountColumns + ",event_records,price_records,projection_from,projection_through,projection_asset_rows,projection_trade_rows,projection_hash,projection_format,input_chain_hash,input_accepted_at,checkpoint_count,checkpoint_head_hash,checkpoint_bytes FROM accounts WHERE account_id=?"
	if lock {
		query += " FOR UPDATE"
	}
	err := tx.QueryRowContext(ctx, query, id).Scan(&snap.Account.ID, &snap.Account.Name, &snap.Account.DataVersion, &snap.Account.ProjectedVersion, &snap.Account.RulesVersion, &snap.Account.CreatedAt, &snap.Account.RulesDigest, &m.events, &m.prices, &m.from, &m.through, &m.assets, &m.trades, &m.hash, &m.format, &m.inputRoot, &m.accepted, &m.checkpoints, &m.checkpointHead, &m.checkpointBytes)
	if err != nil {
		return snap, m, notFound(err)
	}
	snap.Sparse = m.format == 3
	if m.from.Valid {
		t := m.from.Time
		snap.Projection.From = &t
	}
	if m.through.Valid {
		snap.Projection.Through = m.through.Time
	}
	return snap, m, nil
}

// loadSnapshot 读取账户发布头、全部输入修订和派生投影。
// verify=true 时要求投影版本追平数据版本并逐行校验；显式维护可关闭派生校验，
// 但输入数量与内容摘要始终校验。
func loadSnapshot(ctx context.Context, tx *sql.Tx, id string, lock, verify bool) (portfolio.Snapshot, error) {
	snap, m, err := loadHeader(ctx, tx, id, lock)
	if err != nil {
		return snap, err
	}
	if err := ledger.LoadAll(ctx, tx, &snap); err != nil {
		return snap, err
	}
	if len(snap.Events) != m.events || len(snap.Prices) != m.prices {
		return snap, rowcodec.Corrupt("input counts")
	}
	// 普通查询必须校验全历史输入和已存结果内容，不能因窗口较短而跳过窗口外损坏。
	// 显式维护可绕过坏派生行，但前面的权威输入哈希与数量校验仍执行。
	if verify {
		if snap.Account.ProjectedVersion != snap.Account.DataVersion {
			return snap, rowcodec.Corrupt("projection version")
		}
		if err := verifyProjection(ctx, tx, &snap, &m); err != nil {
			return snap, err
		}
	}
	snap.Projection.SchemaVersion = m.schema
	return snap, nil
}

// Snapshot 在只读 RR 事务中返回一致性快照，并校验全部输入和已存投影；
// 查询窗口再小也不能跳过窗口外的完整性检查。
func (s *Store) Snapshot(ctx context.Context, id string) (_ portfolio.Snapshot, err error) {
	// 迁移检查须在 BeginTx 前完成，避免取得账户锁之前的元数据读取提前建立 RR 快照。
	if err = s.Check(ctx); err != nil {
		return portfolio.Snapshot{}, err
	}
	defer func() { err = storageError(err) }()
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return portfolio.Snapshot{}, err
	}
	defer tx.Rollback()
	snap, err := loadSnapshot(ctx, tx, id, false, true)
	if err != nil {
		return portfolio.Snapshot{}, err
	}
	if err := tx.Commit(); err != nil {
		return portfolio.Snapshot{}, err
	}
	return snap, nil
}
