package mysql

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"fmt"
	"strings"
)

//go:embed migrations/001_init.sql
var initialSchema string

//go:embed migrations/002_rules_identity.sql
var rulesIdentitySchema string

//go:embed migrations/003_checkpoints.sql
var checkpointSchema string

//go:embed migrations/004_append.sql
var appendSchema string

func migrations() []string {
	return []string{initialSchema, rulesIdentitySchema, checkpointSchema, appendSchema}
}

// migrationVersion verifies the entire ordered history, including older checksums.
func migrationVersion(ctx context.Context, q interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}) (int, error) {
	rows, err := q.QueryContext(ctx, "SELECT version,checksum,dirty FROM schema_migrations ORDER BY version")
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	version := 0
	steps := migrations()
	for rows.Next() {
		var n int
		var checksum []byte
		var dirty bool
		if err := rows.Scan(&n, &checksum, &dirty); err != nil {
			return 0, err
		}
		if n != version+1 || n > len(steps) || dirty {
			return 0, fmt.Errorf("migration version/checksum/dirty state mismatch; manual recovery required")
		}
		want := sha256.Sum256([]byte(steps[n-1]))
		if !bytes.Equal(checksum, want[:]) {
			return 0, fmt.Errorf("migration version/checksum/dirty state mismatch; manual recovery required")
		}
		version = n
	}
	return version, rows.Err()
}

// Migrate applies only a verified prefix. MySQL DDL implicitly commits; a failed
// step stays dirty and is never automatically retried or silently adopted.
func (s *Store) Migrate(ctx context.Context) error {
	return s.withLock(ctx, "migrations", func(conn *sql.Conn) error {
		var server string
		if err := conn.QueryRowContext(ctx, "SELECT VERSION()").Scan(&server); err != nil {
			return err
		}
		if !strings.HasPrefix(server, "8.4.") {
			return fmt.Errorf("MySQL 8.4.x is required")
		}
		var metadata int
		if err := conn.QueryRowContext(ctx, "SELECT COUNT(*) FROM information_schema.tables WHERE table_schema=DATABASE() AND table_name='schema_migrations'").Scan(&metadata); err != nil {
			return err
		}
		if metadata == 0 {
			var count int
			if err := conn.QueryRowContext(ctx, "SELECT COUNT(*) FROM information_schema.tables WHERE table_schema=DATABASE()").Scan(&count); err != nil {
				return err
			}
			if count != 0 {
				return fmt.Errorf("initial migration requires an empty database")
			}
		}
		if _, err := conn.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (version INT UNSIGNED PRIMARY KEY,checksum BINARY(32) NOT NULL,dirty BOOLEAN NOT NULL,applied_at DATETIME(6) NULL) ENGINE=InnoDB`); err != nil {
			return err
		}
		version, err := migrationVersion(ctx, conn)
		if err != nil {
			return err
		}
		if version == 0 {
			var count int
			if err := conn.QueryRowContext(ctx, "SELECT COUNT(*) FROM information_schema.tables WHERE table_schema=DATABASE() AND table_name <> 'schema_migrations'").Scan(&count); err != nil {
				return err
			}
			if count != 0 {
				return fmt.Errorf("initial migration requires an empty database")
			}
		}
		for i, script := range migrations() {
			n := i + 1
			if n <= version {
				continue
			}
			want := sha256.Sum256([]byte(script))
			if _, err := conn.ExecContext(ctx, "INSERT INTO schema_migrations(version,checksum,dirty) VALUES(?,?,TRUE)", n, want[:]); err != nil {
				return err
			}
			lines := []string{}
			for _, line := range strings.Split(script, "\n") {
				if !strings.HasPrefix(strings.TrimSpace(line), "--") {
					lines = append(lines, line)
				}
			}
			for _, statement := range strings.Split(strings.Join(lines, "\n"), ";") {
				query := strings.TrimSpace(statement)
				if query == "" {
					continue
				}
				if _, err := conn.ExecContext(ctx, query); err != nil {
					return fmt.Errorf("migration %03d failed (dirty): %w", n, err)
				}
			}
			if _, err := conn.ExecContext(ctx, "UPDATE schema_migrations SET dirty=FALSE,applied_at=UTC_TIMESTAMP(6) WHERE version=?", n); err != nil {
				return err
			}
		}
		return nil
	})
}
