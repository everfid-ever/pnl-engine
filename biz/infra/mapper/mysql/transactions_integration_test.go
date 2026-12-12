//go:build integration

package mysql

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
)

// Test-only driver decorators put barriers at real SQL boundaries. There are no
// injectable production faults or alternate transaction paths in Store.
type observedConnector struct {
	driver.Connector
	afterQuery                func(context.Context, string) error
	afterNext                 func(string)
	beforeExec                func(string) error
	beforeCommit, afterCommit func() error
}

func (c *observedConnector) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := c.Connector.Connect(ctx)
	if err != nil {
		return nil, err
	}
	return &observedConn{conn, c}, nil
}

type observedConn struct {
	driver.Conn
	owner *observedConnector
}

func (c *observedConn) BeginTx(ctx context.Context, o driver.TxOptions) (driver.Tx, error) {
	tx, err := c.Conn.(driver.ConnBeginTx).BeginTx(ctx, o)
	if err != nil {
		return nil, err
	}
	return &observedTx{tx, c.owner}, nil
}
func (c *observedConn) QueryContext(ctx context.Context, q string, args []driver.NamedValue) (driver.Rows, error) {
	rows, err := c.Conn.(driver.QueryerContext).QueryContext(ctx, q, args)
	if err != nil {
		return nil, err
	}
	if c.owner.afterQuery != nil {
		if err := c.owner.afterQuery(ctx, q); err != nil {
			rows.Close()
			return nil, err
		}
	}
	if c.owner.afterNext != nil {
		return &observedRows{Rows: rows, query: q, after: c.owner.afterNext}, nil
	}
	return rows, nil
}

type observedRows struct {
	driver.Rows
	query string
	after func(string)
}

func (r *observedRows) Next(values []driver.Value) error {
	err := r.Rows.Next(values)
	if err == nil {
		r.after(r.query)
	}
	return err
}

func (c *observedConn) ExecContext(ctx context.Context, q string, args []driver.NamedValue) (driver.Result, error) {
	if c.owner.beforeExec != nil {
		if err := c.owner.beforeExec(q); err != nil {
			return nil, err
		}
	}
	return c.Conn.(driver.ExecerContext).ExecContext(ctx, q, args)
}
func (c *observedConn) ResetSession(ctx context.Context) error {
	return c.Conn.(driver.SessionResetter).ResetSession(ctx)
}
func (c *observedConn) IsValid() bool { return c.Conn.(driver.Validator).IsValid() }
func (c *observedConn) CheckNamedValue(v *driver.NamedValue) error {
	if checker, ok := c.Conn.(driver.NamedValueChecker); ok {
		return checker.CheckNamedValue(v)
	}
	return driver.ErrSkip
}
func (c *observedConn) PrepareContext(ctx context.Context, q string) (driver.Stmt, error) {
	stmt, err := c.Conn.(driver.ConnPrepareContext).PrepareContext(ctx, q)
	if err != nil {
		return nil, err
	}
	return &observedStmt{stmt, c.owner, q}, nil
}

type observedStmt struct {
	driver.Stmt
	owner *observedConnector
	query string
}

func (s *observedStmt) QueryContext(ctx context.Context, args []driver.NamedValue) (driver.Rows, error) {
	rows, err := s.Stmt.(driver.StmtQueryContext).QueryContext(ctx, args)
	if err != nil {
		return nil, err
	}
	if s.owner.afterQuery != nil {
		if err := s.owner.afterQuery(ctx, s.query); err != nil {
			rows.Close()
			return nil, err
		}
	}
	if s.owner.afterNext != nil {
		return &observedRows{Rows: rows, query: s.query, after: s.owner.afterNext}, nil
	}
	return rows, nil
}
func (s *observedStmt) ExecContext(ctx context.Context, args []driver.NamedValue) (driver.Result, error) {
	return s.Stmt.(driver.StmtExecContext).ExecContext(ctx, args)
}

type observedTx struct {
	driver.Tx
	owner *observedConnector
}

func (t *observedTx) Commit() error {
	if t.owner.beforeCommit != nil {
		if err := t.owner.beforeCommit(); err != nil {
			_ = t.Tx.Rollback()
			return err
		}
	}
	if err := t.Tx.Commit(); err != nil {
		return err
	}
	if t.owner.afterCommit != nil {
		return t.owner.afterCommit()
	}
	return nil
}
func observedStore(t *testing.T, d database, c *observedConnector) *Store {
	t.Helper()
	cfg, err := mysql.ParseDSN(d.dsn)
	must(t, err)
	cfg.ParseTime = true
	cfg.Loc = now().Location()
	cfg.Params = map[string]string{"time_zone": "'+00:00'"}
	c.Connector, err = mysql.NewConnector(cfg)
	must(t, err)
	s := &Store{db: sql.OpenDB(c), database: cfg.DBName}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func TestRepeatableSnapshotAcrossConcurrentCommit(t *testing.T) {
	d := newDatabase(t, true)
	a := seed(t, d.s)
	read, release := make(chan struct{}), make(chan struct{})
	var once atomic.Bool
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	observer := &observedConnector{afterQuery: func(c context.Context, q string) error {
		if strings.HasPrefix(q, "SELECT "+accountColumns+",") && once.CompareAndSwap(false, true) {
			close(read)
			select {
			case <-release:
				return nil
			case <-c.Done():
				return c.Err()
			}
		}
		return nil
	}}
	s := observedStore(t, d, observer)
	type outcome struct {
		snap portfolio.Snapshot
		err  error
	}
	result := make(chan outcome, 1)
	go func() { snap, err := s.Snapshot(ctx, "demo"); result <- outcome{snap, err} }()
	await(t, read)
	r, err := a.ImportEvents(ctx, "demo", []pnl.Event{inflow("later", 1)})
	must(t, err)
	if r.DataVersion != 3 {
		t.Fatal(r)
	}
	close(release)
	old := await(t, result)
	must(t, old.err)
	if old.snap.Account.DataVersion != 2 || len(old.snap.Events) != 2 {
		t.Fatal("mixed read", old.snap)
	}
	current, err := s.Snapshot(ctx, "demo")
	must(t, err)
	if current.Account.DataVersion != 3 || len(current.Events) != 3 {
		t.Fatal(current)
	}
}

func TestBeforeCommitFailureAndLostCommitResponse(t *testing.T) {
	for _, lost := range []bool{false, true} {
		t.Run(map[bool]string{false: "before-commit", true: "lost-response"}[lost], func(t *testing.T) {
			d := newDatabase(t, true)
			normal := seed(t, d.s)
			fault := errors.New("test commit response failure")
			var armed atomic.Bool
			armed.Store(true)
			hook := func() error {
				if armed.CompareAndSwap(true, false) {
					return fault
				}
				return nil
			}
			observer := &observedConnector{}
			if lost {
				observer.afterCommit = hook
			} else {
				observer.beforeCommit = hook
			}
			broken := app(t, observedStore(t, d, observer))
			events := []pnl.Event{inflow("unknown-outcome", 1)}
			if _, err := broken.ImportEvents(ctx, "demo", events); err == nil {
				t.Fatal("failure was hidden")
			}
			snap, err := d.s.Snapshot(ctx, "demo")
			must(t, err)
			wantVersion, wantCount := uint64(2), 2
			if lost {
				wantVersion, wantCount = 3, 3
			}
			if snap.Account.DataVersion != wantVersion || len(snap.Events) != wantCount {
				t.Fatal(snap)
			}
			r, err := normal.ImportEvents(ctx, "demo", events)
			must(t, err)
			if r.DataVersion != 3 {
				t.Fatal(r)
			}
			if lost && (r.Added != 0 || r.Duplicates != 1) {
				t.Fatal("unknown committed retry changed input", r)
			}
			if !lost && (r.Added != 1 || r.Duplicates != 0) {
				t.Fatal(r)
			}
			assertPNL(t, normal, "9", 3)
		})
	}
}

func TestCancellationWhileWaitingForAccountLock(t *testing.T) {
	d := newDatabase(t, true)
	seed(t, d.s)
	entered, release := make(chan struct{}), make(chan struct{})
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	gated := app(t, gateStorage{d.s, entered, release})
	done := make(chan error, 1)
	go func() { _, err := gated.ImportEvents(ctx, "demo", []pnl.Event{inflow("lock-owner", 1)}); done <- err }()
	await(t, entered)
	cancelCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	cancelled := make(chan error, 1)
	go func() {
		_, err := app(t, d.s).ImportEvents(cancelCtx, "demo", []pnl.Event{inflow("cancelled", 2)})
		cancelled <- err
	}()
	// Observe the actual InnoDB wait, rather than assuming a sleep acquired a lock.
	deadline := time.After(5 * time.Second)
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	waiting := false
	for !waiting {
		var count int
		err := d.s.db.QueryRow(`SELECT COUNT(*) FROM performance_schema.data_lock_waits w JOIN performance_schema.data_locks l ON w.REQUESTING_ENGINE_LOCK_ID=l.ENGINE_LOCK_ID WHERE l.OBJECT_SCHEMA=?`, d.s.database).Scan(&count)
		must(t, err)
		if count > 0 {
			waiting = true
			break
		}
		select {
		case <-ticker.C:
		case <-deadline:
			t.Fatal("InnoDB wait did not appear")
		}
	}
	cancel()
	err := await(t, cancelled)
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	close(release)
	must(t, await(t, done))
	snap, err := d.s.Snapshot(ctx, "demo")
	must(t, err)
	if len(snap.Events) != 3 || snap.Account.DataVersion != 3 {
		t.Fatal(snap)
	}
}
