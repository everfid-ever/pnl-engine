package mysql

import (
	"context"
	"database/sql"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
	"github.com/everfid-ever/pnl-engine/biz/infra/mapper/mysql/internal/ledger"
	"github.com/everfid-ever/pnl-engine/biz/infra/mapper/mysql/internal/rowcodec"
)

// Update 是完整回放发布路径：锁账户、读取全量输入与派生行、执行纯内存回调，
// 校验版本/规则不变量后，在同一事务内写入新增输入和完整投影。
func (s *Store) Update(ctx context.Context, id string, fn func(portfolio.Snapshot) (portfolio.Change, error)) (_ portfolio.WriteResult, err error) {
	// 迁移检查须在 BeginTx 前完成，避免取得账户锁之前的元数据读取提前建立 RR 快照。
	if err = s.Check(ctx); err != nil {
		return portfolio.WriteResult{}, err
	}
	defer func() { err = storageError(err) }()
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return portfolio.WriteResult{}, err
	}
	defer tx.Rollback()
	// 账户锁与读取在同一事务内；回调只依赖传入快照，可安全重试。
	snap, err := loadSnapshot(ctx, tx, id, true, true, nil)
	if err != nil {
		return portfolio.WriteResult{}, err
	}
	c, err := fn(snap)
	if err != nil {
		return portfolio.WriteResult{}, err
	}
	if err := ctx.Err(); err != nil {
		return portfolio.WriteResult{}, err
	}
	added := len(c.Events) + len(c.Prices)
	if c.Duplicates < 0 {
		return portfolio.WriteResult{}, rowcodec.Corrupt("change duplicates")
	}
	// 无新增输入必须是真正的 no-op：不能顺带改版本、换规则或替换投影。
	if added == 0 {
		if c.ReplaceProjection || c.TargetVersion != snap.Account.DataVersion || c.RulesVersion != snap.Account.RulesVersion {
			return portfolio.WriteResult{}, rowcodec.Corrupt("no-op change")
		}
		if err := tx.Commit(); err != nil {
			return portfolio.WriteResult{}, err
		}
		return portfolio.WriteResult{Duplicates: c.Duplicates, DataVersion: snap.Account.DataVersion, RulesVersion: snap.Account.RulesVersion}, nil
	}
	// 新增输入必须恰好推进一个版本，并沿用账户已发布规则身份；
	// 不满足说明领域回调与持久化状态不一致，拒绝提交而不是掩盖。
	if snap.Account.DataVersion == ^uint64(0) || c.TargetVersion != snap.Account.DataVersion+1 || !c.ReplaceProjection || c.RulesVersion == "" || c.RulesVersion != snap.Account.RulesVersion || c.Projection.RulesDigest != snap.Account.RulesDigest {
		return portfolio.WriteResult{}, rowcodec.Corrupt("change version")
	}
	for _, r := range c.Events {
		if r.DataVersion != c.TargetVersion {
			return portfolio.WriteResult{}, rowcodec.Corrupt("event version")
		}
	}
	for _, r := range c.Prices {
		if r.DataVersion != c.TargetVersion {
			return portfolio.WriteResult{}, rowcodec.Corrupt("price version")
		}
	}
	// 先追加不可变输入，再整体替换派生投影；所有写入共享同一事务，
	// 提交前对外都不可见。
	if err := ledger.Append(ctx, tx, id, c.Events, c.Prices); err != nil {
		return portfolio.WriteResult{}, err
	}
	if err := fullPublication(ctx, tx, snap, c); err != nil {
		return portfolio.WriteResult{}, err
	}
	if err := ctx.Err(); err != nil {
		return portfolio.WriteResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return portfolio.WriteResult{}, err
	}
	return portfolio.WriteResult{Added: added, Duplicates: c.Duplicates, DataVersion: c.TargetVersion, RulesVersion: c.RulesVersion}, nil
}

// RebuildProjection 在账户锁内读取并校验权威输入，再用当前规则完整重建投影。
// 它不改变 data_version，也不追加输入；旧派生行损坏不影响本次重建。
func (s *Store) RebuildProjection(ctx context.Context, id, rules string, fn func(portfolio.Snapshot) (pnl.Projection, error)) (_ portfolio.WriteResult, err error) {
	// 迁移检查须在 BeginTx 前完成，避免取得账户锁之前的元数据读取提前建立 RR 快照。
	if err = s.Check(ctx); err != nil {
		return portfolio.WriteResult{}, err
	}
	defer func() { err = storageError(err) }()
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return portfolio.WriteResult{}, err
	}
	defer tx.Rollback()
	// 重建仍读取并校验不可变输入，但允许绕过已损坏的派生结果。
	snap, err := loadSnapshot(ctx, tx, id, true, false, nil)
	if err != nil {
		return portfolio.WriteResult{}, err
	}
	p, err := fn(snap)
	if err != nil {
		return portfolio.WriteResult{}, err
	}
	if err := ctx.Err(); err != nil {
		return portfolio.WriteResult{}, err
	}
	if rules == snap.Account.RulesVersion && snap.Account.RulesDigest != "" && p.RulesDigest != snap.Account.RulesDigest {
		return portfolio.WriteResult{}, rowcodec.Corrupt("rules version reused")
	}
	if err := fullPublication(ctx, tx, snap, portfolio.Change{Projection: p, TargetVersion: snap.Account.DataVersion, RulesVersion: rules}); err != nil {
		return portfolio.WriteResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return portfolio.WriteResult{}, err
	}
	return portfolio.WriteResult{DataVersion: snap.Account.DataVersion, RulesVersion: rules}, nil
}
