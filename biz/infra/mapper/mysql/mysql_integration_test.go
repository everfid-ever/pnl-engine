//go:build integration

package mysql

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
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
	s   *Store
	dsn string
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
	s, err := Open(ctx, dsn)
	must(t, err)
	t.Cleanup(func() { _ = s.Close() })
	if migrate {
		must(t, s.Migrate(ctx))
	}
	return database{s, dsn}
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
func seed(t *testing.T, s *Store) *portfolio.PortfolioDomain {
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

func TestMigrationAndSession(t *testing.T) {
	d := newDatabase(t, true)
	must(t, d.s.Migrate(ctx))
	var count int
	must(t, d.s.db.QueryRow("SELECT COUNT(*) FROM information_schema.tables WHERE table_schema=DATABASE()").Scan(&count))
	if count != 6 {
		t.Fatal(count)
	}
	connections := []*sql.Conn{}
	for range 3 {
		c, err := d.s.db.Conn(ctx)
		must(t, err)
		connections = append(connections, c)
		var zone, mode string
		must(t, c.QueryRowContext(ctx, "SELECT @@session.time_zone,@@session.sql_mode").Scan(&zone, &mode))
		if zone != "+00:00" || !strings.Contains(mode, "STRICT_ALL_TABLES") {
			t.Fatal(zone, mode)
		}
	}
	for _, c := range connections {
		must(t, c.Close())
	}
	_, err := d.s.db.Exec("UPDATE schema_migrations SET dirty=TRUE WHERE version=1")
	must(t, err)
	if d.s.Migrate(ctx) == nil {
		t.Fatal("dirty migration accepted")
	}
	_, err = d.s.db.Exec("UPDATE schema_migrations SET dirty=FALSE,checksum=REPEAT('x',32) WHERE version=1")
	must(t, err)
	if d.s.Migrate(ctx) == nil {
		t.Fatal("changed checksum accepted")
	}
}
func TestMigrationRejectsExistingUnversionedSchema(t *testing.T) {
	d := newDatabase(t, false)
	_, err := d.s.db.Exec("CREATE TABLE existing_data (id INT PRIMARY KEY)")
	must(t, err)
	if d.s.Migrate(ctx) == nil {
		t.Fatal("adopted unversioned schema")
	}
}
func TestPersistGReopenAndRevisions(t *testing.T) {
	d := newDatabase(t, true)
	a := seed(t, d.s)
	assertPNL(t, a, "9", 2)
	list, err := a.ListAccounts(ctx)
	must(t, err)
	if len(list) != 1 || list[0].Name != "演示账户" {
		t.Fatal(list)
	}
	var raw []byte
	must(t, d.s.db.QueryRow("SELECT state FROM trade_pnl WHERE account_id='demo' AND symbol='BTC-USDT' ORDER BY as_of DESC LIMIT 1").Scan(&raw))
	var state pnl.TradeState
	must(t, json.Unmarshal(raw, &state))
	if state.BuyQuantity != "1" || state.BuyQuoteValue != "100" || state.FeeValue != "1" {
		t.Fatal(state)
	}
	must(t, d.s.Close())
	reopened, err := Open(ctx, d.dsn)
	must(t, err)
	defer reopened.Close()
	a = app(t, reopened)
	assertPNL(t, a, "9", 2)
	r, err := a.ImportEvents(ctx, "demo", eventsG())
	must(t, err)
	if r.Added != 0 || r.Duplicates != 2 || r.DataVersion != 2 {
		t.Fatal(r)
	}
	correction := pricesG()[1]
	correction.Revision = 2
	correction.Value = ptr("115")
	r, err = a.ImportPrices(ctx, "demo", []pnl.Price{correction})
	must(t, err)
	if r.DataVersion != 3 {
		t.Fatal(r)
	}
	assertPNL(t, a, "14", 3)
	r, err = a.ImportPrices(ctx, "demo", pricesG())
	must(t, err)
	if r.DataVersion != 3 || r.Duplicates != 2 {
		t.Fatal(r)
	}
	assertPNL(t, a, "14", 3)
	correction.Value = ptr("120")
	_, err = a.ImportPrices(ctx, "demo", []pnl.Price{correction})
	var e *portfolio.Error
	if !errors.As(err, &e) || e.Code != "INPUT_CONFLICT" {
		t.Fatal(err)
	}
	correction.Revision = 4
	_, err = a.ImportPrices(ctx, "demo", []pnl.Price{correction})
	if !errors.As(err, &e) || e.Code != "REVISION_CONFLICT" {
		t.Fatal(err)
	}
	bad := eventsG()[1]
	bad.ID = "bad-sell"
	bad.Trade.Side = "SELL"
	bad.Trade.Quantity = dec("2")
	bad.Trade.QuoteAmount = dec("200")
	_, err = a.ImportEvents(ctx, "demo", []pnl.Event{inflow("valid-prefix", 1), bad})
	if err == nil {
		t.Fatal("invalid candidate committed")
	}
	assertPNL(t, a, "14", 3)
}
func TestProjectionPrecisionDamageAndRebuild(t *testing.T) {
	d := newDatabase(t, true)
	a := app(t, d.s)
	_, _, err := a.CreateAccount(ctx, "demo", "精度")
	must(t, err)
	prices := []pnl.Price{{Asset: "BTC", ObservedAt: at("2026-12-08T00:00:00Z"), Revision: 1, Value: ptr("0.000000000000000001")}, {Asset: "BTC", ObservedAt: at("2026-12-08T23:59:00Z"), Revision: 1, Value: ptr("0.000000000000000001")}}
	_, err = a.ImportPrices(ctx, "demo", prices)
	must(t, err)
	e := pnl.Event{ID: "tiny", Revision: 1, Type: pnl.Opening, OccurredAt: prices[0].ObservedAt, Sequence: 1, Opening: []pnl.Holding{{Asset: "BTC", Quantity: dec("0.00000001"), BasisMode: pnl.RebaseAtMark}}}
	_, err = a.ImportEvents(ctx, "demo", []pnl.Event{e})
	must(t, err)
	var raw []byte
	var value string
	must(t, d.s.db.QueryRow("SELECT state,asset_value FROM asset_pnl WHERE asset='BTC' ORDER BY as_of DESC LIMIT 1").Scan(&raw, &value))
	var state pnl.AssetState
	must(t, json.Unmarshal(raw, &state))
	if state.Value == nil || *state.Value != "0.00000000000000000000000001" || value != *state.Value {
		t.Fatal(string(raw), value)
	}
	original, err := d.s.Snapshot(ctx, "demo")
	must(t, err)
	for _, damage := range []string{
		"DELETE FROM trade_pnl WHERE account_id='demo'",
		"UPDATE asset_pnl SET daily_pnl='999' WHERE account_id='demo'",
		"UPDATE accounts SET projected_data_version=0 WHERE account_id='demo'",
	} {
		_, err := d.s.db.Exec(damage)
		must(t, err)
		if _, err := d.s.Snapshot(ctx, "demo"); !errors.Is(err, portfolio.ErrUnavailable) {
			t.Fatalf("damage accepted: %v", err)
		}
		if _, err := a.ImportEvents(ctx, "demo", []pnl.Event{e}); err == nil {
			t.Fatal("ordinary retry repaired projection")
		}
		r, err := a.RebuildProjection(ctx, "demo")
		must(t, err)
		if r.DataVersion != 2 || r.Added != 0 {
			t.Fatal(r)
		}
		restored, err := d.s.Snapshot(ctx, "demo")
		must(t, err)
		if !reflect.DeepEqual(original, restored) {
			t.Fatal("rebuild changed immutable input or metadata")
		}
	}
	rules := pnl.DefaultRules()
	rules.Version = "maintenance-test-v2"
	next, err := portfolio.New(d.s, rules, portfolio.DefaultLimits(), now)
	must(t, err)
	if _, err := next.Positions(ctx, "demo", nil); err == nil {
		t.Fatal("old rules served")
	}
	r, err := next.RebuildProjection(ctx, "demo")
	must(t, err)
	if r.DataVersion != 2 || r.RulesVersion != rules.Version {
		t.Fatal(r)
	}
	if _, err := next.Positions(ctx, "demo", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Positions(ctx, "demo", nil); err == nil {
		t.Fatal("old application accepted rebuilt rules")
	}
	_, err = d.s.db.Exec("UPDATE events SET payload=JSON_SET(payload,'$.holdings[0].quantity','0.00000002') WHERE event_id='tiny'")
	must(t, err)
	if _, err := next.RebuildProjection(ctx, "demo"); err == nil {
		t.Fatal("corrupted input rebuilt")
	}
}

func TestSQLFailuresRollbackWholePublication(t *testing.T) {
	for _, point := range []string{"input", "asset", "trade", "version"} {
		t.Run(point, func(t *testing.T) {
			d := newDatabase(t, true)
			a := seed(t, d.s)
			before, err := d.s.Snapshot(ctx, "demo")
			must(t, err)
			query := ""
			switch point {
			case "input":
				query = "CREATE TRIGGER fail_input BEFORE INSERT ON events FOR EACH ROW BEGIN IF NEW.event_id='z-fail' THEN SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT='test input failure'; END IF; END"
			case "asset":
				query = "CREATE TRIGGER fail_asset BEFORE INSERT ON asset_pnl FOR EACH ROW SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT='test asset failure'"
			case "trade":
				query = "CREATE TRIGGER fail_trade BEFORE INSERT ON trade_pnl FOR EACH ROW SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT='test trade failure'"
			case "version":
				query = "CREATE TRIGGER fail_version BEFORE UPDATE ON accounts FOR EACH ROW SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT='test version failure'"
			}
			_, err = d.s.db.Exec(query)
			must(t, err)
			_, err = a.ImportEvents(ctx, "demo", []pnl.Event{inflow("a-good", 1), inflow("z-fail", 2)})
			if err == nil {
				t.Fatal("failure committed")
			}
			after, err := d.s.Snapshot(ctx, "demo")
			must(t, err)
			if !reflect.DeepEqual(before, after) {
				t.Fatal("partial input/version escaped rollback")
			}
			assertPNL(t, a, "9", 2)
		})
	}
}

type gateStorage struct {
	portfolio.IPortfolioRepository
	entered, release chan struct{}
}

func (g gateStorage) Update(c context.Context, id string, fn func(portfolio.Snapshot) (portfolio.Change, error)) (portfolio.WriteResult, error) {
	return g.IPortfolioRepository.Update(c, id, func(s portfolio.Snapshot) (portfolio.Change, error) {
		close(g.entered)
		select {
		case <-g.release:
		case <-c.Done():
			return portfolio.Change{}, c.Err()
		}
		return fn(s)
	})
}
func await[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(10 * time.Second):
		t.Fatal("barrier timeout")
		var z T
		return z
	}
}
func TestConcurrentRevisionAndOtherAccount(t *testing.T) {
	for _, different := range []bool{false, true} {
		t.Run(fmt.Sprint(different), func(t *testing.T) {
			d := newDatabase(t, true)
			seed(t, d.s)
			second, err := Open(ctx, d.dsn)
			must(t, err)
			defer second.Close()
			b := app(t, second)
			_, _, err = b.CreateAccount(ctx, "other", "隔离")
			must(t, err)
			entered, release := make(chan struct{}), make(chan struct{})
			defer func() {
				select {
				case <-release:
				default:
					close(release)
				}
			}()
			first := app(t, gateStorage{d.s, entered, release})
			p := pricesG()[1]
			p.Revision = 2
			p.Value = ptr("115")
			one := make(chan error, 1)
			go func() { _, err := first.ImportPrices(ctx, "demo", []pnl.Price{p}); one <- err }()
			await(t, entered)
			two := make(chan error, 1)
			q := p
			if different {
				q.Value = ptr("116")
			}
			go func() { _, err := b.ImportPrices(ctx, "demo", []pnl.Price{q}); two <- err }()
			other := make(chan error, 1)
			go func() { _, err := b.ImportEvents(ctx, "other", []pnl.Event{inflow("independent", 1)}); other <- err }()
			must(t, await(t, other))
			close(release)
			must(t, await(t, one))
			err = await(t, two)
			if different {
				var e *portfolio.Error
				if !errors.As(err, &e) || e.Code != "INPUT_CONFLICT" {
					t.Fatal(err)
				}
			} else {
				must(t, err)
			}
			assertPNL(t, b, "14", 3)
		})
	}
}
func TestAccountCapAcrossPoolsAndBinaryIdentity(t *testing.T) {
	d := newDatabase(t, true)
	second, err := Open(ctx, d.dsn)
	must(t, err)
	defer second.Close()
	limits := portfolio.DefaultLimits()
	limits.Accounts = 1
	a, err := portfolio.New(d.s, pnl.DefaultRules(), limits, now)
	must(t, err)
	b, err := portfolio.New(second, pnl.DefaultRules(), limits, now)
	must(t, err)
	var group sync.WaitGroup
	success := make(chan string, 20)
	failures := make(chan error, 20)
	for i := range 20 {
		group.Add(1)
		go func() {
			defer group.Done()
			s := a
			if i%2 != 0 {
				s = b
			}
			id := fmt.Sprintf("account-%d", i)
			_, _, err := s.CreateAccount(ctx, id, "账户")
			if err == nil {
				success <- id
			} else {
				failures <- err
			}
		}()
	}
	group.Wait()
	close(success)
	close(failures)
	winners := []string{}
	for id := range success {
		winners = append(winners, id)
	}
	if len(winners) != 1 {
		t.Fatal(winners)
	}
	for err := range failures {
		var e *portfolio.Error
		if !errors.As(err, &e) || e.Code != "LIMIT_EXCEEDED" {
			t.Fatal(err)
		}
	}
	_, created, err := b.CreateAccount(ctx, winners[0], "账户")
	must(t, err)
	if created {
		t.Fatal("retry created account")
	}
	_, _, err = b.CreateAccount(ctx, winners[0], "different")
	var e *portfolio.Error
	if !errors.As(err, &e) || e.Code != "ACCOUNT_EXISTS" {
		t.Fatal(err)
	}
}
