package mysql

import (
	"context"
	"database/sql"
	"errors"

	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
)

const accountColumns = "account_id,name,data_version,projected_data_version,COALESCE(projection_rules_version,''),created_at,COALESCE(projection_rules_digest,'')"

type scanner interface{ Scan(...any) error }

func scanAccount(row scanner) (a portfolio.Account, err error) {
	err = row.Scan(&a.ID, &a.Name, &a.DataVersion, &a.ProjectedVersion, &a.RulesVersion, &a.CreatedAt, &a.RulesDigest)
	return a, notFound(err)
}

func (s *Store) CreateAccount(ctx context.Context, account portfolio.Account, limit int) (a portfolio.Account, created bool, err error) {
	// Check before BeginTx: a consistent metadata read must not open the RR snapshot before the account lock.
	if err = s.Check(ctx); err != nil {
		return a, false, err
	}
	defer func() { err = storageError(err) }()
	if !validDigest(account.RulesDigest) {
		return a, false, corrupt("account rules digest")
	}
	// Only creation uses this database-scoped cap lock; imports lock one account.
	err = s.withLock(ctx, "account-cap", func(conn *sql.Conn) error {
		tx, err := conn.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead})
		if err != nil {
			return err
		}
		defer tx.Rollback()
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
func (s *Store) ListAccounts(ctx context.Context) (_ []portfolio.Account, err error) {
	// Check before BeginTx: a consistent metadata read must not open the RR snapshot before the account lock.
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
