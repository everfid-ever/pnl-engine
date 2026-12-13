//go:build integration

package mysql

import (
	"context"
	"errors"
	"os"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/conf"
	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
)

func multiRules(t *testing.T) pnl.Rules {
	t.Helper()
	b, err := os.ReadFile("../../../../testdata/rules/v2.json")
	must(t, err)
	r, err := conf.ParseRules(b)
	must(t, err)
	return r
}
func rulesApp(t *testing.T, s portfolio.IPortfolioRepository, r pnl.Rules) *portfolio.PortfolioDomain {
	t.Helper()
	a, err := portfolio.New(s, r, portfolio.DefaultLimits(), now)
	must(t, err)
	return a
}

func TestMigrationFrom001RequiresExplicitBinding(t *testing.T) {
	d := newDatabase(t, true)
	seed(t, d.s)
	before, err := d.s.Snapshot(ctx, "demo")
	must(t, err)
	dropAppendMigration(t, d)
	// Recreate the pre-002 metadata shape around immutable inputs.
	// Derived rows remain untrusted until an explicit rebuild.
	_, err = d.s.db.Exec("ALTER TABLE accounts DROP COLUMN projection_rules_digest")
	must(t, err)
	_, err = d.s.db.Exec("DROP TABLE projection_checkpoints")
	must(t, err)
	_, err = d.s.db.Exec("ALTER TABLE accounts DROP COLUMN checkpoint_count, DROP COLUMN checkpoint_head_hash")
	must(t, err)
	_, err = d.s.db.Exec("DELETE FROM schema_migrations WHERE version>=2")
	must(t, err)
	if d.s.Check(ctx) == nil {
		t.Fatal("old migration accepted as ready")
	}
	must(t, d.s.Migrate(ctx))
	must(t, d.s.Migrate(ctx))
	if _, err := d.s.Snapshot(ctx, "demo"); err == nil {
		t.Fatal("unsupported migrated publication served")
	}
	read, err := d.s.RecoverySnapshot(ctx, "demo")
	must(t, err)
	migrated := read.Snapshot
	if migrated.Account.RulesDigest != "" || !reflect.DeepEqual(before.Events, migrated.Events) || !reflect.DeepEqual(before.Prices, migrated.Prices) {
		t.Fatal("migration adopted rules or changed input")
	}
	a := app(t, d.s)
	if _, err = a.Positions(ctx, "demo", nil); err == nil {
		t.Fatal("legacy NULL identity served")
	}
	if _, err = a.ImportEvents(ctx, "demo", eventsG()); err == nil {
		t.Fatal("duplicate import silently rebound rules")
	}
	if _, err = a.RebuildProjection(ctx, "demo"); err != nil {
		t.Fatal(err)
	}
	after, err := d.s.Snapshot(ctx, "demo")
	must(t, err)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("explicit same-rule binding changed inputs/version/state header")
	}
	must(t, a.Ready(ctx))
}

func TestRulesContentCannotChangeUnderSameVersionAcrossRestart(t *testing.T) {
	d := newDatabase(t, true)
	seed(t, d.s)
	before, err := d.s.Snapshot(ctx, "demo")
	must(t, err)
	changed := pnl.DefaultRules()
	changed.PriceMaxAgeSeconds++
	next := rulesApp(t, d.s, changed)
	if _, err = next.Positions(ctx, "demo", nil); err == nil {
		t.Fatal("same version different content served")
	}
	if _, err = next.ImportEvents(ctx, "demo", eventsG()); err == nil {
		t.Fatal("duplicate import repaired identity")
	}
	if _, err = next.RebuildProjection(ctx, "demo"); err == nil {
		t.Fatal("same version different content rebuilt")
	}
	unchanged, err := d.s.Snapshot(ctx, "demo")
	must(t, err)
	if !reflect.DeepEqual(before, unchanged) {
		t.Fatal("failed rules change modified publication")
	}
	changed.Version = "new-valuation-rules"
	next = rulesApp(t, d.s, changed)
	result, err := next.RebuildProjection(ctx, "demo")
	must(t, err)
	if result.DataVersion != 2 {
		t.Fatal("rebuild advanced inputs")
	}
	reopened, err := Open(ctx, d.dsn)
	must(t, err)
	defer reopened.Close()
	must(t, rulesApp(t, reopened, changed).Ready(ctx))
	if app(t, reopened).Ready(ctx) == nil {
		t.Fatal("old process accepted changed published rules")
	}
}

func TestExplicitRulesRebuildAndUnsupportedSymbols(t *testing.T) {
	d := newDatabase(t, true)
	seed(t, d.s)
	before, err := d.s.Snapshot(ctx, "demo")
	must(t, err)
	rules := multiRules(t)
	a := rulesApp(t, d.s, rules)
	if a.Ready(ctx) == nil {
		t.Fatal("different rule configuration served without rebuild")
	}
	result, err := a.RebuildProjection(ctx, "demo")
	must(t, err)
	snap, err := d.s.Snapshot(ctx, "demo")
	must(t, err)
	if result.DataVersion != before.Account.DataVersion || snap.Projection.SchemaVersion != 2 || snap.Account.RulesDigest == "" || !reflect.DeepEqual(before.Events, snap.Events) || !reflect.DeepEqual(before.Prices, snap.Prices) {
		t.Fatal("schema2 rebuild mutated inputs or lost identity")
	}
	must(t, a.Ready(ctx))
	// Persist a third-asset funding record and a genuinely multi-quote trade.
	funding := pnl.Event{ID: "fund-bnb", Revision: 1, Type: pnl.TransferIn, OccurredAt: at("2026-12-08T10:01:00Z"), Sequence: 1, Transfer: &pnl.Holding{Asset: "BNB", Quantity: dec("1"), BasisMode: pnl.Provided, TotalCost: ptr("1")}}
	_, err = a.ImportPrices(ctx, "demo", []pnl.Price{{Asset: "BNB", ObservedAt: funding.OccurredAt, Revision: 1, Value: ptr("1")}, {Asset: "ETH", ObservedAt: funding.OccurredAt, Revision: 1, Value: ptr("100")}})
	must(t, err)
	_, err = a.ImportEvents(ctx, "demo", []pnl.Event{funding})
	must(t, err)
	trade := pnl.Event{ID: "multi-buy", Revision: 1, Type: pnl.TradeEvent, OccurredAt: at("2026-12-08T10:02:00Z"), Sequence: 1, Trade: &pnl.Trade{Symbol: "ETH-BTC", Side: "BUY", Quantity: dec("0.1"), Price: dec("0.1"), QuoteAmount: dec("0.01"), FeeAsset: "BNB", FeeAmount: dec("0.01")}}
	_, err = a.ImportEvents(ctx, "demo", []pnl.Event{trade})
	must(t, err)
	latest, err := d.s.Snapshot(ctx, "demo")
	must(t, err)
	if _, err = app(t, d.s).RebuildProjection(ctx, "demo"); err == nil {
		t.Fatal("rules without configured symbols accepted multi-quote input")
	}
	after, err := d.s.Snapshot(ctx, "demo")
	must(t, err)
	if !reflect.DeepEqual(latest, after) {
		t.Fatal("failed downgrade changed data")
	}
}

func TestSchema2RebuildRollsBackEveryPublicationBoundary(t *testing.T) {
	for _, point := range []string{"asset", "trade", "account"} {
		t.Run(point, func(t *testing.T) {
			d := newDatabase(t, true)
			seed(t, d.s)
			before, err := d.s.Snapshot(ctx, "demo")
			must(t, err)
			observer := &observedConnector{beforeExec: func(q string) error {
				if (point == "asset" && strings.HasPrefix(q, "INSERT INTO asset_pnl")) || (point == "trade" && strings.HasPrefix(q, "INSERT INTO trade_pnl")) || (point == "account" && strings.HasPrefix(q, "UPDATE accounts SET data_version")) {
					return errors.New("test rebuild publication fault")
				}
				return nil
			}}
			a := rulesApp(t, observedStore(t, d, observer), multiRules(t))
			if _, err = a.RebuildProjection(ctx, "demo"); err == nil {
				t.Fatal("fault hidden")
			}
			after, err := d.s.Snapshot(ctx, "demo")
			must(t, err)
			if !reflect.DeepEqual(before, after) {
				t.Fatal("partial schema/rules transition committed")
			}
		})
	}
}

func TestRebuildAndOldRuleWriterSerialize(t *testing.T) {
	for _, rebuildFirst := range []bool{false, true} {
		t.Run(map[bool]string{false: "writer_first", true: "rebuild_first"}[rebuildFirst], func(t *testing.T) {
			d := newDatabase(t, true)
			seed(t, d.s)
			locked, release := make(chan struct{}), make(chan struct{})
			var releaseOnce sync.Once
			defer releaseOnce.Do(func() { close(release) })
			var once atomic.Bool
			observer := &observedConnector{afterQuery: func(_ context.Context, q string) error {
				if strings.HasSuffix(q, " FOR UPDATE") && once.CompareAndSwap(false, true) {
					close(locked)
					<-release
				}
				return nil
			}}
			observed := observedStore(t, d, observer)
			oldStore, newStore := d.s, observed
			if !rebuildFirst {
				oldStore, newStore = observed, d.s
			}
			old, next := app(t, oldStore), rulesApp(t, newStore, multiRules(t))
			first, second := make(chan error, 1), make(chan error, 1)
			write := func() error { _, err := old.ImportEvents(ctx, "demo", []pnl.Event{inflow("racing", 1)}); return err }
			rebuild := func() error { _, err := next.RebuildProjection(ctx, "demo"); return err }
			if rebuildFirst {
				go func() { first <- rebuild() }()
			} else {
				go func() { first <- write() }()
			}
			await(t, locked)
			if rebuildFirst {
				go func() { second <- write() }()
			} else {
				go func() { second <- rebuild() }()
			}
			awaitAccountLockWait(t, d)
			releaseOnce.Do(func() { close(release) })
			must(t, await(t, first))
			err := await(t, second)
			if rebuildFirst && err == nil {
				t.Fatal("old rule write accepted after rebuild")
			}
			if !rebuildFirst {
				must(t, err)
			}
			snap, err := d.s.Snapshot(ctx, "demo")
			must(t, err)
			want := uint64(3)
			if rebuildFirst {
				want = 2
			}
			if snap.Account.DataVersion != want || snap.Projection.SchemaVersion != 2 {
				t.Fatal("mixed publication after race", snap.Account)
			}
			must(t, next.Ready(ctx))
		})
	}
}

func TestFailedIdentityMigrationStaysDirty(t *testing.T) {
	d := newDatabase(t, true)
	_, err := d.s.db.Exec("DELETE FROM schema_migrations WHERE version>=2")
	must(t, err)
	if d.s.Migrate(ctx) == nil {
		t.Fatal("preexisting unversioned column silently adopted")
	}
	var dirty bool
	must(t, d.s.db.QueryRow("SELECT dirty FROM schema_migrations WHERE version=2").Scan(&dirty))
	if !dirty {
		t.Fatal("failed ALTER not dirty")
	}
	if d.s.Migrate(ctx) == nil || d.s.Check(ctx) == nil {
		t.Fatal("partial identity migration accepted")
	}
}

func awaitAccountLockWait(t *testing.T, d database) {
	t.Helper()
	deadline := time.After(5 * time.Second)
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	for {
		var count int
		err := d.s.db.QueryRow(`SELECT COUNT(*) FROM performance_schema.data_lock_waits w JOIN performance_schema.data_locks l ON w.REQUESTING_ENGINE_LOCK_ID=l.ENGINE_LOCK_ID WHERE l.OBJECT_SCHEMA=?`, d.s.database).Scan(&count)
		must(t, err)
		if count > 0 {
			return
		}
		select {
		case <-ticker.C:
		case <-deadline:
			t.Fatal("InnoDB account-lock wait did not appear")
		}
	}
}

func TestEmptyAndPriceOnlyAccountsKeepRulesIdentity(t *testing.T) {
	d := newDatabase(t, true)
	rules := multiRules(t)
	a := rulesApp(t, d.s, rules)
	for _, id := range []string{"empty", "prices"} {
		_, _, err := a.CreateAccount(ctx, id, id)
		must(t, err)
	}
	_, err := a.ImportPrices(ctx, "prices", pricesG())
	must(t, err)
	reopened, err := Open(ctx, d.dsn)
	must(t, err)
	defer reopened.Close()
	changed := pnl.CloneRules(rules)
	changed.TradeAllocation.WeightsByBase["ETH"]["ETH-USDT"] = 4
	next := rulesApp(t, reopened, changed)
	for _, id := range []string{"empty", "prices"} {
		if _, err := next.Positions(ctx, id, nil); err == nil {
			t.Fatal("empty account accepted changed rule contents")
		}
		if _, err := next.RebuildProjection(ctx, id); err == nil {
			t.Fatal("empty account silently rebound same version")
		}
	}
	changed.Version = "changed-empty-rules"
	next = rulesApp(t, reopened, changed)
	for _, id := range []string{"empty", "prices"} {
		r, err := next.RebuildProjection(ctx, id)
		must(t, err)
		want := uint64(0)
		if id == "prices" {
			want = 1
		}
		if r.DataVersion != want {
			t.Fatal("empty rebuild changed input version")
		}
		snap, err := d.s.Snapshot(ctx, id)
		must(t, err)
		if snap.Account.RulesDigest == "" || snap.Projection.From != nil {
			t.Fatal("empty identity/publication invalid")
		}
	}
	must(t, next.Ready(ctx))
}

func TestSchema2StateCorruptionRequiresExplicitRebuild(t *testing.T) {
	for _, c := range []struct{ name, table, expr, condition string }{
		{"asset_digest", "asset_pnl", "JSON_SET(state,'$.rules_digest',REPEAT('0',64))", ""},
		{"trade_digest", "trade_pnl", "JSON_SET(state,'$.rules_digest',REPEAT('0',64))", ""},
		{"missing_flow", "trade_pnl", "JSON_REMOVE(state,'$.allocated_flows')", ""},
		{"invalid_exact_flow", "trade_pnl", "JSON_SET(state,'$.allocated_flows.cum_in_value_usdt','1.000')", ""},
		{"missing_quote_value", "trade_pnl", "JSON_REMOVE(state,'$.cum_buy_quote_value_usdt')", ""},
		{"wrong_policy", "trade_pnl", "JSON_SET(state,'$.allocation_policy','OTHER')", ""},
		{"mixed_schema", "asset_pnl", "JSON_REMOVE(JSON_SET(state,'$.state_schema_version',1),'$.rules_digest')", " AND asset='BTC'"},
	} {
		t.Run(c.name, func(t *testing.T) {
			d := newDatabase(t, true)
			seed(t, d.s)
			a := rulesApp(t, d.s, multiRules(t))
			_, err := a.RebuildProjection(ctx, "demo")
			must(t, err)
			before, err := d.s.Snapshot(ctx, "demo")
			must(t, err)
			_, err = d.s.db.Exec("UPDATE " + c.table + " SET state=" + c.expr + " WHERE account_id='demo'" + c.condition)
			must(t, err)
			if _, err = d.s.Snapshot(ctx, "demo"); err == nil {
				t.Fatal("invalid schema2 state served")
			}
			if _, err = a.ImportEvents(ctx, "demo", eventsG()); err == nil {
				t.Fatal("duplicate import repaired invalid projection")
			}
			_, err = a.RebuildProjection(ctx, "demo")
			must(t, err)
			after, err := d.s.Snapshot(ctx, "demo")
			must(t, err)
			if !reflect.DeepEqual(before, after) {
				t.Fatal("repair changed immutable inputs or versions")
			}
		})
	}
}

func TestSchema2NewInputPublicationFailure(t *testing.T) {
	for _, point := range []string{"input", "asset", "trade", "account"} {
		t.Run(point, func(t *testing.T) {
			d := newDatabase(t, true)
			seed(t, d.s)
			rules := multiRules(t)
			_, err := rulesApp(t, d.s, rules).RebuildProjection(ctx, "demo")
			must(t, err)
			before, err := d.s.Snapshot(ctx, "demo")
			must(t, err)
			observer := &observedConnector{beforeExec: func(q string) error {
				if (point == "input" && strings.HasPrefix(q, "INSERT INTO events")) || (point == "asset" && strings.HasPrefix(q, "INSERT INTO asset_pnl")) || (point == "trade" && strings.HasPrefix(q, "INSERT INTO trade_pnl")) || (point == "account" && strings.HasPrefix(q, "UPDATE accounts SET data_version")) {
					return errors.New("test schema2 atomic input/publication fault")
				}
				return nil
			}}
			_, err = rulesApp(t, observedStore(t, d, observer), rules).ImportEvents(ctx, "demo", []pnl.Event{inflow("new-flow", 1)})
			if err == nil {
				t.Fatal("publication fault hidden")
			}
			after, err := d.s.Snapshot(ctx, "demo")
			must(t, err)
			if !reflect.DeepEqual(before, after) {
				t.Fatal("partial new inputs/state/identity/version committed")
			}
		})
	}
}

func TestSchema2AllocatedPrecisionSurvivesSQLRebuild(t *testing.T) {
	d := newDatabase(t, true)
	rules := multiRules(t)
	rules.Version = "precision-v2"
	rules.TradeAllocation.WeightsByBase["ETH"] = map[string]int64{"ETH-USDT": 2, "ETH-BTC": 1}
	a := rulesApp(t, d.s, rules)
	_, _, err := a.CreateAccount(ctx, "tiny", "tiny")
	must(t, err)
	_, err = a.ImportPrices(ctx, "tiny", []pnl.Price{{Asset: "ETH", ObservedAt: at("2026-12-08T09:00:00Z"), Revision: 1, Value: ptr("125")}, {Asset: "ETH", ObservedAt: at("2026-12-08T23:59:00Z"), Revision: 1, Value: ptr("160")}})
	must(t, err)
	_, err = a.ImportEvents(ctx, "tiny", []pnl.Event{{ID: "tiny", Revision: 1, Type: pnl.Opening, OccurredAt: at("2026-12-08T09:00:00Z"), Sequence: 1, Opening: []pnl.Holding{{Asset: "ETH", Quantity: dec("0.00000003"), BasisMode: pnl.Provided, TotalCost: ptr("1")}}}})
	must(t, err)
	read := func() string {
		var exact string
		must(t, d.s.db.QueryRow("SELECT state->>'$.allocated_flows.cum_in_value_usdt' FROM trade_pnl WHERE account_id='tiny' AND symbol='ETH-BTC' AND as_of='2026-12-09 00:00:00'").Scan(&exact))
		return exact
	}
	before := read()
	if len(before) < 70 {
		t.Fatal("SQL state rounded to display precision", before)
	}
	_, err = a.RebuildProjection(ctx, "tiny")
	must(t, err)
	if read() != before {
		t.Fatal("explicit rebuild lost exact residual")
	}
	snap, err := d.s.Snapshot(ctx, "tiny")
	must(t, err)
	if snap.Account.DataVersion != 2 {
		t.Fatal("precision rebuild changed inputs")
	}
	result, err := a.Analyze(ctx, "tiny", portfolio.Query{})
	must(t, err)
	formatted, err := result.Report.TradeTotals.TotalPNL.Format(18)
	must(t, err)
	if formatted != "-0.9999952" {
		t.Fatal("independent tiny quantity/cost expectation failed", formatted)
	}
}
