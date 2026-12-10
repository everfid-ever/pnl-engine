//go:build integration

package mysql

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
)

func TestFailedDDLStaysDirtyAndConcurrentMigrationSerializes(t *testing.T) {
	t.Run("failed-ddl", func(t *testing.T) {
		d := newDatabase(t, false)
		observer := &observedConnector{beforeExec: func(q string) error {
			if strings.HasPrefix(q, "CREATE TABLE prices") {
				return errors.New("test DDL interruption")
			}
			return nil
		}}
		s := observedStore(t, d, observer)
		if s.Migrate(ctx) == nil {
			t.Fatal("DDL failure was hidden")
		}
		var dirty bool
		must(t, d.s.db.QueryRow("SELECT dirty FROM schema_migrations WHERE version=1").Scan(&dirty))
		if !dirty {
			t.Fatal("partial DDL marked applied")
		}
		var tables int
		must(t, d.s.db.QueryRow("SELECT COUNT(*) FROM information_schema.tables WHERE table_schema=DATABASE()").Scan(&tables))
		if tables != 3 {
			t.Fatal("failure not after partial DDL", tables)
		}
		if d.s.Migrate(ctx) == nil {
			t.Fatal("partial schema auto-adopted")
		}
	})
	t.Run("concurrent", func(t *testing.T) {
		d := newDatabase(t, false)
		second, err := Open(ctx, d.dsn)
		must(t, err)
		defer second.Close()
		one, two := make(chan error, 1), make(chan error, 1)
		go func() { one <- d.s.Migrate(ctx) }()
		go func() { two <- second.Migrate(ctx) }()
		must(t, await(t, one))
		must(t, await(t, two))
	})
}

func TestConnectionPreservesMicrosecondsDespiteDSNOverride(t *testing.T) {
	d := newDatabase(t, true)
	cfg, err := mysql.ParseDSN(d.dsn)
	must(t, err)
	must(t, cfg.Apply(mysql.TimeTruncate(time.Second)))
	s, err := Open(ctx, cfg.FormatDSN())
	must(t, err)
	defer s.Close()
	a := app(t, s)
	_, _, err = a.CreateAccount(ctx, "micro", "微秒")
	must(t, err)
	p := pricesG()[0]
	p.ObservedAt = p.ObservedAt.Add(123456 * time.Microsecond)
	_, err = a.ImportPrices(ctx, "micro", []pnl.Price{p})
	must(t, err)
	e := inflow("micro-event", 1)
	e.OccurredAt = e.OccurredAt.Add(654321 * time.Microsecond)
	_, err = a.ImportEvents(ctx, "micro", []pnl.Event{e})
	must(t, err)
	snap, err := s.Snapshot(ctx, "micro")
	must(t, err)
	if !snap.Events[0].Event.OccurredAt.Equal(e.OccurredAt) || !snap.Prices[0].Price.ObservedAt.Equal(p.ObservedAt) {
		t.Fatal("driver truncated logical timestamps")
	}
	r, err := a.ImportPrices(ctx, "micro", []pnl.Price{p})
	must(t, err)
	if r.Duplicates != 1 || r.DataVersion != 2 {
		t.Fatal(r)
	}
}
func TestEmptyAccountsVoidHistoryAndRecordLimit(t *testing.T) {
	d := newDatabase(t, true)
	a := app(t, d.s)
	_, _, err := a.CreateAccount(ctx, "empty", "空账户")
	must(t, err)
	r, err := a.RebuildProjection(ctx, "empty")
	must(t, err)
	if r.DataVersion != 0 {
		t.Fatal(r)
	}
	positions, err := a.Positions(ctx, "empty", nil)
	must(t, err)
	if len(positions.Valuation.Items) != 0 || positions.Valuation.Equity.String() != "0" {
		t.Fatal(positions)
	}
	a = seed(t, d.s)
	limits := portfolio.DefaultLimits()
	limits.EventRecordsPerAccount = 2
	limited, err := portfolio.New(d.s, pnl.DefaultRules(), limits, now)
	must(t, err)
	r, err = limited.ImportEvents(ctx, "demo", eventsG())
	must(t, err)
	if r.Duplicates != 2 || r.DataVersion != 2 {
		t.Fatal(r)
	}
	if _, err := limited.ImportEvents(ctx, "demo", []pnl.Event{inflow("over-limit", 1)}); err == nil {
		t.Fatal("record cap bypassed")
	}
	_, err = a.ImportEvents(ctx, "demo", []pnl.Event{{ID: "trade-2", Revision: 2, Type: pnl.Void}})
	must(t, err)
	assertPNL(t, a, "0", 3)
	_, err = a.ImportEvents(ctx, "demo", []pnl.Event{{ID: "opening-1", Revision: 2, Type: pnl.Void}})
	must(t, err)
	snap, err := d.s.Snapshot(ctx, "demo")
	must(t, err)
	if len(snap.Events) != 4 || snap.Account.DataVersion != 4 || snap.Projection.From != nil {
		t.Fatal(snap)
	}
	var count int
	must(t, d.s.db.QueryRow("SELECT (SELECT COUNT(*) FROM asset_pnl WHERE account_id='demo')+(SELECT COUNT(*) FROM trade_pnl WHERE account_id='demo')").Scan(&count))
	if count != 0 {
		t.Fatal(count)
	}
	r, err = a.ImportEvents(ctx, "demo", eventsG())
	must(t, err)
	if r.DataVersion != 4 || r.Duplicates != 2 {
		t.Fatal("old revision resurrected", r)
	}
}
func TestRequiredPriceRevocationAndBinaryAccountScope(t *testing.T) {
	d := newDatabase(t, true)
	a := app(t, d.s)
	for _, id := range []string{"Case", "case"} {
		_, _, err := a.CreateAccount(ctx, id, id)
		must(t, err)
	}
	p := pnl.Price{Asset: "BTC", ObservedAt: at("2026-12-08T11:00:00Z"), Revision: 1, Value: ptr("100")}
	_, err := a.ImportPrices(ctx, "Case", []pnl.Price{p})
	must(t, err)
	e := inflow("asset-flow", ^uint64(0))
	e.Transfer = &pnl.Holding{Asset: "BTC", Quantity: dec("1"), BasisMode: pnl.RebaseAtMark}
	_, err = a.ImportEvents(ctx, "Case", []pnl.Event{e})
	must(t, err)
	before, err := d.s.Snapshot(ctx, "Case")
	must(t, err)
	if before.Events[0].Event.Sequence != ^uint64(0) {
		t.Fatal("uint64 sequence lost")
	}
	p.Revision = 2
	p.Voided = true
	p.Value = nil
	if _, err := a.ImportPrices(ctx, "Case", []pnl.Price{p}); err == nil {
		t.Fatal("required historical mark revoked")
	}
	after, err := d.s.Snapshot(ctx, "Case")
	must(t, err)
	if after.Account.DataVersion != 2 || len(after.Prices) != 1 {
		t.Fatal("bad price candidate partially published")
	}
	other, err := d.s.Snapshot(ctx, "case")
	must(t, err)
	if other.Account.DataVersion != 0 || len(other.Events) != 0 {
		t.Fatal("case-insensitive account collision")
	}
	_, err = a.ImportEvents(ctx, "case", []pnl.Event{inflow("asset-flow", 1)})
	must(t, err)
}
