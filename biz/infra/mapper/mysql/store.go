// Package store implements SQL persistence, never financial calculations.
package mysql

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"net"
	"time"

	"github.com/go-sql-driver/mysql"

	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
)

type Store struct {
	db       *sql.DB
	database string
}

var _ portfolio.IPortfolioRepository = (*Store)(nil)
var _ portfolio.IProjectionRepository = (*Store)(nil)

// Open owns a pool. UTC and strict SQL apply on EVERY physical connection.
// The caller must explicitly Migrate before using a new database.
func Open(ctx context.Context, dsn string) (*Store, error) {
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil || cfg.DBName == "" {
		return nil, fmt.Errorf("invalid MySQL configuration")
	}
	cfg.ParseTime, cfg.Loc = true, time.UTC
	cfg.MultiStatements, cfg.InterpolateParams = false, false
	cfg.AllowAllFiles, cfg.AllowCleartextPasswords, cfg.AllowFallbackToPlaintext = false, false, false
	cfg.RejectReadOnly = true
	if cfg.Timeout == 0 {
		cfg.Timeout = 5 * time.Second
	}
	if cfg.ReadTimeout == 0 {
		cfg.ReadTimeout = 30 * time.Second
	}
	if cfg.WriteTimeout == 0 {
		cfg.WriteTimeout = 30 * time.Second
	}
	if cfg.Params == nil {
		cfg.Params = make(map[string]string)
	}
	cfg.Params["time_zone"] = "'+00:00'"
	if err := cfg.Apply(mysql.Charset("utf8mb4", "utf8mb4_0900_ai_ci"), mysql.TimeTruncate(time.Microsecond)); err != nil {
		return nil, fmt.Errorf("invalid MySQL charset")
	}
	cfg.Params["sql_mode"] = "'STRICT_ALL_TABLES,NO_ZERO_DATE,NO_ZERO_IN_DATE,ERROR_FOR_DIVISION_BY_ZERO,NO_ENGINE_SUBSTITUTION'"
	connector, err := mysql.NewConnector(cfg)
	if err != nil {
		return nil, fmt.Errorf("invalid MySQL configuration")
	}
	db := sql.OpenDB(connector)
	db.SetMaxOpenConns(20)
	db.SetMaxIdleConns(10)
	db.SetConnMaxLifetime(5 * time.Minute)
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("%w: connect MySQL", portfolio.ErrUnavailable)
	}
	return &Store{db: db, database: cfg.DBName}, nil
}
func (s *Store) Close() error { return s.db.Close() }

// MySQL named locks are connection-owned, so pin a connection until release.
// Failed release discards it instead of returning a lock-owning session to pool.
func (s *Store) withLock(ctx context.Context, purpose string, fn func(*sql.Conn) error) (err error) {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	name := fmt.Sprintf("pnl:%x", sha256.Sum256([]byte(s.database+":"+purpose)))[:64]
	var acquired sql.NullInt64
	if err = conn.QueryRowContext(ctx, "SELECT GET_LOCK(?, 10)", name).Scan(&acquired); err != nil {
		return err
	}
	if !acquired.Valid || acquired.Int64 != 1 {
		return portfolio.ErrUnavailable
	}
	defer func() {
		releaseCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		var released sql.NullInt64
		releaseErr := conn.QueryRowContext(releaseCtx, "SELECT RELEASE_LOCK(?)", name).Scan(&released)
		if releaseErr != nil || !released.Valid || released.Int64 != 1 {
			_ = conn.Raw(func(any) error { return driver.ErrBadConn })
			if err == nil {
				err = portfolio.ErrUnavailable
			}
		}
	}()
	return fn(conn)
}

func notFound(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return portfolio.ErrNotFound
	}
	return err
}

func storageError(err error) error {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	var network net.Error
	var server *mysql.MySQLError
	transient := errors.Is(err, driver.ErrBadConn) || errors.Is(err, sql.ErrConnDone) || errors.As(err, &network)
	if errors.As(err, &server) {
		switch server.Number {
		case 1040, 1042, 1053, 1203, 1205, 1213, 1290:
			transient = true
		}
	}
	if transient {
		return fmt.Errorf("%w: %w", portfolio.ErrUnavailable, err)
	}
	return err
}
