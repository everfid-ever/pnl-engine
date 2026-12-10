package mysql

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"strings"
)

//go:embed migrations/001_init.sql
var initialSchema string

// Migrate only initializes an empty database or verifies this exact migration.
// MySQL DDL implicitly commits: a failed migration stays dirty and fails closed.
// It never silently adopts an unversioned schema or retries partial DDL.
func (s *Store) Migrate(ctx context.Context) error {
	return s.withLock(ctx, "migrations", func(conn *sql.Conn) error {
		var version string
		if err := conn.QueryRowContext(ctx, "SELECT VERSION()").Scan(&version); err != nil {
			return err
		}
		if !strings.HasPrefix(version, "8.4.") {
			return fmt.Errorf("MySQL 8.4.x is required")
		}
		var metadata int
		if err := conn.QueryRowContext(ctx, "SELECT COUNT(*) FROM information_schema.tables WHERE table_schema=DATABASE() AND table_name='schema_migrations'").Scan(&metadata); err != nil {
			return err
		}
		if metadata == 0 {
			var existing int
			if err := conn.QueryRowContext(ctx, "SELECT COUNT(*) FROM information_schema.tables WHERE table_schema=DATABASE()").Scan(&existing); err != nil {
				return err
			}
			if existing != 0 {
				return fmt.Errorf("initial migration requires an empty database")
			}
		}
		_, err := conn.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
			version INT UNSIGNED PRIMARY KEY, checksum BINARY(32) NOT NULL,
			dirty BOOLEAN NOT NULL, applied_at DATETIME(6) NULL
		) ENGINE=InnoDB`)
		if err != nil {
			return err
		}
		var v uint32
		var checksum []byte
		var dirty bool
		err = conn.QueryRowContext(ctx, "SELECT version,checksum,dirty FROM schema_migrations ORDER BY version DESC LIMIT 1").Scan(&v, &checksum, &dirty)
		want := sha256.Sum256([]byte(initialSchema))
		if err == nil {
			if v != 1 || dirty || !bytes.Equal(checksum, want[:]) {
				return fmt.Errorf("migration version/checksum/dirty state mismatch; manual recovery required")
			}
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		var existing int
		if err := conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.tables
			WHERE table_schema=DATABASE() AND table_name <> 'schema_migrations'`).Scan(&existing); err != nil {
			return err
		}
		if existing != 0 {
			return fmt.Errorf("initial migration requires an empty database")
		}
		if _, err := conn.ExecContext(ctx, "INSERT INTO schema_migrations(version,checksum,dirty) VALUES(1,?,TRUE)", want[:]); err != nil {
			return err
		}
		lines := []string{}
		for _, line := range strings.Split(initialSchema, "\n") {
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
				return fmt.Errorf("migration 001 failed (dirty): %w", err)
			}
		}
		_, err = conn.ExecContext(ctx, "UPDATE schema_migrations SET dirty=FALSE,applied_at=UTC_TIMESTAMP(6) WHERE version=1")
		return err
	})
}
