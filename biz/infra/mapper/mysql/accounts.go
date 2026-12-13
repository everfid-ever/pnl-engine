package mysql

import (
	"context"
	"database/sql"
	"errors"

	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
	"github.com/everfid-ever/pnl-engine/biz/infra/mapper/mysql/internal/rowcodec"
)

const accountColumns = "account_id,name,data_version,projected_data_version,COALESCE(projection_rules_version,''),created_at,COALESCE(projection_rules_digest,'')"

type scanner interface{ Scan(...any) error }

// scanAccount 读取账户发布头的公共列；无行时转换为领域 ErrNotFound。
func scanAccount(row scanner) (a portfolio.Account, err error) {
	err = row.Scan(&a.ID, &a.Name, &a.DataVersion, &a.ProjectedVersion, &a.RulesVersion, &a.CreatedAt, &a.RulesDigest)
	return a, notFound(err)
}

// CreateAccount 在数据库范围命名锁内原子处理同 ID 重试和账户上限：
// 已存在且名称相同返回 created=false；名称不同或超过上限返回领域错误。
func (s *Store) CreateAccount(ctx context.Context, account portfolio.Account, limit int) (a portfolio.Account, created bool, err error) {
	// 迁移检查须在 BeginTx 前完成，避免取得账户锁之前的元数据读取提前建立 RR 快照。
	if err = s.Check(ctx); err != nil {
		return a, false, err
	}
	defer func() { err = storageError(err) }()
	if !validDigest(account.RulesDigest) {
		return a, false, rowcodec.Corrupt("account rules digest")
	}
	// 只有创建账户需要数据库范围的数量上限锁；导入只锁目标账户。
	err = s.withLock(ctx, "account-cap", func(conn *sql.Conn) error {
		tx, err := conn.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead})
		if err != nil {
			return err
		}
		defer tx.Rollback()
		// 同 ID 重试不占新增名额；名称不同说明同一标识被用于另一个账户，必须拒绝。
		existing, err := scanAccount(tx.QueryRowContext(ctx, "SELECT "+accountColumns+" FROM accounts WHERE account_id=?", account.ID))
		if err == nil {
			if existing.Name != account.Name {
				return portfolio.ErrAccountExists
			}
			a = existing
			return tx.Commit()
		}
		if !errors.Is(err, portfolio.ErrNotFound) {
			return err
		}
		// 只有真正新建才检查并占用账户上限；命名锁保证计数与插入之间无并发窗口。
		var count int
		if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM accounts").Scan(&count); err != nil {
			return err
		}
		if limit <= 0 || count >= limit {
			return portfolio.ErrAccountLimit
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO accounts(account_id,name,projection_rules_version,projection_rules_digest,projection_hash,created_at,projection_format) VALUES(?,?,?,?,?,?,3)`, account.ID, account.Name, account.RulesVersion, account.RulesDigest, publicationHash(account, manifest{format: 3}), account.CreatedAt.UTC())
		if err != nil {
			return err
		}
		if err = tx.Commit(); err != nil {
			return err
		}
		a, created = account, true
		return nil
	})
	return a, created, err
}

// ListAccounts 按 account_id 稳定排序返回账户发布头，供配置与就绪检查使用。
func (s *Store) ListAccounts(ctx context.Context) (_ []portfolio.Account, err error) {
	// 迁移检查须在 BeginTx 前完成，避免取得账户锁之前的元数据读取提前建立 RR 快照。
	if err = s.Check(ctx); err != nil {
		return nil, err
	}
	defer func() { err = storageError(err) }()
	rows, err := s.db.QueryContext(ctx, "SELECT "+accountColumns+" FROM accounts ORDER BY account_id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	accounts := []portfolio.Account{}
	for rows.Next() {
		a, err := scanAccount(rows)
		if err != nil {
			return nil, err
		}
		accounts = append(accounts, a)
	}
	return accounts, rows.Err()
}
