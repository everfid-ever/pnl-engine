package mysql

import (
	"context"
	"database/sql"

	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
)

var _ portfolio.IPublicationRepository = (*Store)(nil)

// Publication 在同一只读视图内取得已提交版本及其影响范围。
// 首次订阅核验迁移。空闲轮询只按主键读取发布头，版本推进时才查输入索引。
func (s *Store) Publication(ctx context.Context, id string, after *uint64) (_ portfolio.Publication, err error) {
	if after == nil {
		if err := s.Check(ctx); err != nil {
			return portfolio.Publication{}, err
		}
	}
	defer func() { err = storageError(err) }()
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return portfolio.Publication{}, err
	}
	defer tx.Rollback()
	snap, header, err := loadHeader(ctx, tx, id, false)
	if err != nil {
		return portfolio.Publication{}, err
	}
	if err := verifyPublicationHeader(snap.Account, header); err != nil {
		return portfolio.Publication{}, err
	}
	current := portfolio.Publication{Account: snap.Account}
	if after != nil && current.Account.DataVersion > *after {
		// 事件改时或撤销时，旧时点同样受影响。合并多个漏掉的版本，
		// 取整个区间的最早时点，避免只刷新最新一笔输入的日期。
		const query = `
			SELECT MIN(changed_at) FROM (
				SELECT MIN(e.occurred_at) AS changed_at
				FROM events e WHERE e.account_id=? AND e.data_version>?
				UNION ALL
				SELECT MIN(prev.occurred_at)
				FROM events e JOIN events prev
				  ON prev.account_id=e.account_id AND prev.event_id=e.event_id AND prev.revision=e.revision-1
				WHERE e.account_id=? AND e.data_version>? AND e.revision>1
				UNION ALL
				SELECT MIN(observed_at) FROM prices WHERE account_id=? AND data_version>?
			) changes`
		var first sql.NullTime
		if err := tx.QueryRowContext(ctx, query, id, *after, id, *after, id, *after).Scan(&first); err != nil {
			return portfolio.Publication{}, err
		}
		if first.Valid {
			current.AffectedFrom = &first.Time
		}
	}
	if err := tx.Commit(); err != nil {
		return portfolio.Publication{}, err
	}
	return current, nil
}
