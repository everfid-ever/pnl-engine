//go:build integration

package integration

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
	mapper "github.com/everfid-ever/pnl-engine/biz/infra/mapper/mysql"
)

var ctx = context.Background()

func TestMain(m *testing.M) {
	if os.Getenv("PNL_TEST_MYSQL_DSN") == "" {
		fmt.Fprintln(os.Stderr, "BLOCKED: PNL_TEST_MYSQL_DSN is required; integration tests create fresh databases and never use the configured database")
		os.Exit(1)
	}
	os.Exit(m.Run())
}

type database struct {
	s   *mapper.Store
	dsn string
	db  *sql.DB
}

func newDatabase(t *testing.T, migrate bool) database {
	t.Helper()
	cfg, err := mysql.ParseDSN(os.Getenv("PNL_TEST_MYSQL_DSN"))
	must(t, err)
	cfg.DBName = ""
	cfg.ParseTime = true
	cfg.Loc = time.UTC
	connector, err := mysql.NewConnector(cfg)
	must(t, err)
	admin := sql.OpenDB(connector)
	var nonce [12]byte
	_, err = rand.Read(nonce[:])
	must(t, err)
	name := "pnl_test_" + hex.EncodeToString(nonce[:])
	_, err = admin.ExecContext(ctx, "CREATE DATABASE `"+name+"` CHARACTER SET utf8mb4")
	must(t, err)
	// Drop only this successfully created, randomly named database.
	t.Cleanup(func() {
		defer admin.Close()
		_, err := admin.ExecContext(ctx, "DROP DATABASE `"+name+"`")
		if err != nil {
			t.Error("cleanup own test database:", err)
		}
	})
	cfg.DBName = name
	dsn := cfg.FormatDSN()
	s, err := mapper.Open(ctx, dsn)
	must(t, err)
	t.Cleanup(func() { _ = s.Close() })
	if migrate {
		must(t, s.Migrate(ctx))
	}
	connector, err = mysql.NewConnector(cfg)
	must(t, err)
	db := sql.OpenDB(connector)
	t.Cleanup(func() { _ = db.Close() })
	return database{s: s, dsn: dsn, db: db}
}
func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func dec(s string) pnl.Decimal {
	d, err := pnl.ParseDecimal(s)
	if err != nil {
		panic(err)
	}
	return d
}
func ptr(s string) *pnl.Decimal { d := dec(s); return &d }
func at(s string) time.Time {
	d, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		panic(err)
	}
	return d
}
func now() time.Time { return at("2026-12-09T12:00:00Z") }
func app(t *testing.T, s portfolio.IPortfolioRepository) *portfolio.PortfolioDomain {
	t.Helper()
	a, err := portfolio.New(s, pnl.DefaultRules(), portfolio.DefaultLimits(), now)
	must(t, err)
	return a
}
func pricesG() []pnl.Price {
	return []pnl.Price{{Asset: "BTC", ObservedAt: at("2026-12-08T10:00:00Z"), Revision: 1, Value: ptr("100")}, {Asset: "BTC", ObservedAt: at("2026-12-08T23:59:00Z"), Revision: 1, Value: ptr("110")}}
}
func eventsG() []pnl.Event {
	return []pnl.Event{
		{ID: "opening-1", Revision: 1, Type: pnl.Opening, OccurredAt: at("2026-12-08T09:00:00Z"), Sequence: 1, Opening: []pnl.Holding{{Asset: "USDT", Quantity: dec("101"), BasisMode: pnl.Provided, TotalCost: ptr("101")}}},
		{ID: "trade-2", Revision: 1, Type: pnl.TradeEvent, OccurredAt: at("2026-12-08T10:00:00Z"), Sequence: 1, Trade: &pnl.Trade{Symbol: "BTC-USDT", Side: "BUY", Quantity: dec("1"), Price: dec("100"), QuoteAmount: dec("100"), FeeAsset: "USDT", FeeAmount: dec("1")}},
	}
}
func inflow(id string, seq uint64) pnl.Event {
	return pnl.Event{ID: id, Revision: 1, Type: pnl.TransferIn, OccurredAt: at("2026-12-08T11:00:00Z"), Sequence: seq, Transfer: &pnl.Holding{Asset: "USDT", Quantity: dec("1"), BasisMode: pnl.Provided, TotalCost: ptr("1")}}
}
func seed(t *testing.T, s *mapper.Store) *portfolio.PortfolioDomain {
	t.Helper()
	a := app(t, s)
	_, _, err := a.CreateAccount(ctx, "demo", "演示账户")
	must(t, err)
	r, err := a.ImportPrices(ctx, "demo", pricesG())
	must(t, err)
	if r.DataVersion != 1 {
		t.Fatal(r)
	}
	r, err = a.ImportEvents(ctx, "demo", eventsG())
	must(t, err)
	if r.DataVersion != 2 {
		t.Fatal(r)
	}
	return a
}
func assertPNL(t *testing.T, a *portfolio.PortfolioDomain, want string, v uint64) {
	t.Helper()
	cutoff := at("2026-12-08T23:59:01Z")
	r, err := a.Analyze(ctx, "demo", portfolio.Query{At: &cutoff})
	must(t, err)
	if r.Meta.DataVersion != v || r.Report.Summary.PNL == nil || r.Report.Summary.PNL.String() != want {
		t.Fatalf("PNL/version: %+v %+v", r.Meta, r.Report.Summary)
	}
}
