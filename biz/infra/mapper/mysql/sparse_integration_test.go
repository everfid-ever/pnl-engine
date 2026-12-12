//go:build integration

package mysql

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
)

func sparseGapFixture(t *testing.T, s *Store) (*portfolio.PortfolioDomain, *time.Time) {
	t.Helper()
	clock := at("2026-12-07T12:00:00Z")
	a := appendApp(t, s, &clock)
	_, _, err := a.CreateAccount(ctx, "demo", "sparse gaps")
	must(t, err)
	prices := []pnl.Price{}
	for _, v := range []struct{ at, value string }{{"2026-12-01T08:59:00Z", "100"}, {"2026-12-01T23:59:00Z", "110"}, {"2026-12-02T23:59:00Z", "120"}, {"2026-12-05T23:59:00Z", "150"}, {"2026-12-06T23:59:00Z", "160"}} {
		prices = append(prices, pnl.Price{Asset: "ETH", ObservedAt: at(v.at), Revision: 1, Value: ptr(v.value)})
	}
	_, err = a.ImportPrices(ctx, "demo", prices)
	must(t, err)
	_, err = a.ImportEvents(ctx, "demo", []pnl.Event{{ID: "opening", Revision: 1, Type: pnl.Opening, OccurredAt: at("2026-12-01T09:00:00Z"), Sequence: 1, Opening: []pnl.Holding{{Asset: "ETH", Quantity: dec("1"), BasisMode: pnl.Provided, TotalCost: ptr("100")}, {Asset: "USDT", Quantity: dec("100"), BasisMode: pnl.Provided, TotalCost: ptr("100")}}}})
	must(t, err)
	return a, &clock
}
func TestSparsePublicationFillsGapsAndDoesNotWriteOnQueries(t *testing.T) {
	d := newDatabase(t, true)
	a, clock := sparseGapFixture(t, d.s)
	var assets, trades, points, format int
	must(t, d.s.db.QueryRow(`SELECT projection_asset_rows,projection_trade_rows,checkpoint_count,projection_format FROM accounts WHERE account_id='demo'`).Scan(&assets, &trades, &points, &format))
	if assets != 10 || trades != 13 || points != 7 || format != 3 {
		t.Fatal("independent sparse storage counts", assets, trades, points, format)
	}
	var omitted int
	must(t, d.s.db.QueryRow(`SELECT COUNT(*) FROM asset_pnl WHERE account_id='demo' AND asset='ETH' AND as_of='2026-12-05'`).Scan(&omitted))
	if omitted != 0 {
		t.Fatal("repeated expired state was saved")
	}
	before, err := d.s.RecoverySnapshot(ctx, "demo")
	must(t, err)
	rows := prefixBytes(t, d.s, *clock)
	from, to := at("2026-12-02T00:00:00Z"), at("2026-12-07T00:00:00Z")
	got, err := a.Analyze(ctx, "demo", portfolio.Query{From: &from, To: &to, At: &to})
	must(t, err)
	if got.Report.Summary.PNL == nil || got.Report.Summary.PNL.String() != "50" || got.Report.Summary.CumulativeRate != nil || len(got.Report.Daily) != 5 {
		t.Fatal(got.Report.Summary)
	}
	engine, err := pnl.New(multiRules(t))
	must(t, err)
	ev, pr := []pnl.Event{}, []pnl.Price{}
	for _, v := range before.Snapshot.Events {
		ev = append(ev, v.Event)
	}
	for _, v := range before.Snapshot.Prices {
		pr = append(pr, v.Price)
	}
	want, err := engine.Analyze(pnl.Input{Now: *clock, From: from, To: to, At: to, Events: ev, Prices: pr})
	must(t, err)
	if !reflect.DeepEqual(got.Report, want) {
		t.Fatal("sparse SQL query differs from full reference")
	}
	*clock = at("2026-12-10T12:00:00Z")
	from = at("2026-12-08T00:00:00Z")
	to = at("2026-12-10T00:00:00Z")
	late, err := a.Daily(ctx, "demo", portfolio.Query{From: &from, To: &to}, "")
	must(t, err)
	if len(late.Items) != 2 || late.Items[0].PNL != nil || late.Items[1].Rate != nil {
		t.Fatal("unpublished days not filled with expired valuation")
	}
	after, err := d.s.RecoverySnapshot(ctx, "demo")
	must(t, err)
	if !reflect.DeepEqual(before, after) || !reflect.DeepEqual(rows, prefixBytes(t, d.s, *clock)) {
		t.Fatal("query wrote publication or sparse rows")
	}
	if path := os.Getenv("PNL_SPARSE_SQL_REPORT"); path != "" {
		b, err := json.MarshalIndent(map[string]any{"stored_asset_rows": assets, "dense_asset_rows": 28, "stored_trade_rows": trades, "dense_trade_rows": 21, "daily_checkpoints": points, "publication_format": format, "expected_period_pnl": "50", "cumulative_rate": nil, "query_days": 5, "after_publication_filled_days": 2, "query_is_read_only": true, "exact_full_reference_match": true, "report": got.Report}, "", "  ")
		must(t, err)
		must(t, os.WriteFile(path, b, 0644))
	}
}
func TestSparseAppendAndHistoricalReplacementKeepCanonicalRows(t *testing.T) {
	d := newDatabase(t, true)
	a, clock := sparseGapFixture(t, d.s)
	prefix := prefixBytes(t, d.s, at("2026-12-03T00:00:00Z"))
	// Fill the previously expired day. It changes marks and links without any
	// transaction; the remaining sparse suffix may grow or shrink independently.
	r, err := a.ImportPrices(ctx, "demo", []pnl.Price{{Asset: "ETH", ObservedAt: at("2026-12-03T23:59:00Z"), Revision: 1, Value: ptr("130")}})
	must(t, err)
	if r.Execution.Mode != "tail_replay" || r.Execution.DeletedAssetRows != 3 || r.Execution.DeletedTradeRows != 6 {
		t.Fatal(r.Execution)
	}
	if !reflect.DeepEqual(prefix, prefixBytes(t, d.s, at("2026-12-03T00:00:00Z"))) {
		t.Fatal("unaffected prefix rewritten")
	}
	assertPublishedReference(t, d.s, *clock)
	*clock = at("2026-12-09T12:00:00Z")
	r, err = a.ImportPrices(ctx, "demo", []pnl.Price{{Asset: "ETH", ObservedAt: at("2026-12-08T23:59:00Z"), Revision: 1, Value: ptr("170")}})
	must(t, err)
	if r.Execution.Mode != "append" || r.Execution.RecomputedBoundaries != 2 || r.Execution.WrittenAssetRows != 2 || r.Execution.WrittenTradeRows != 4 {
		t.Fatal("sparse append geometry", r.Execution)
	}
	assertPublishedReference(t, d.s, *clock)
	// Withdraw the first new mark: a previous sparse row may now disappear.
	r, err = a.ImportPrices(ctx, "demo", []pnl.Price{{Asset: "ETH", ObservedAt: at("2026-12-03T23:59:00Z"), Revision: 2, Voided: true}})
	must(t, err)
	if r.Execution.Mode != "tail_replay" {
		t.Fatal(r.Execution)
	}
	assertPublishedReference(t, d.s, *clock)
	before, err := d.s.RecoverySnapshot(ctx, "demo")
	must(t, err)
	_, err = a.ImportPrices(ctx, "demo", []pnl.Price{{Asset: "ETH", ObservedAt: at("2026-12-01T08:59:00Z"), Revision: 2, Voided: true}})
	if err == nil {
		t.Fatal("required opening price withdrawal accepted")
	}
	after, err := d.s.RecoverySnapshot(ctx, "demo")
	must(t, err)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("rejected sparse change published")
	}
}

// Reconstruct the already deployed dense v2 representation without adding a
// production switch. Immutable input and checkpoint source identity stay intact.
func legacyDensePublication(t *testing.T, d database, clock time.Time) {
	t.Helper()
	snap, err := d.s.Snapshot(ctx, "demo")
	must(t, err)
	events := []pnl.Event{}
	prices := []pnl.Price{}
	for _, v := range snap.Events {
		events = append(events, v.Event)
	}
	for _, v := range snap.Prices {
		prices = append(prices, v.Price)
	}
	engine, err := pnl.New(multiRules(t))
	must(t, err)
	full, err := engine.Project(events, prices, clock, 10000)
	must(t, err)
	tx, err := d.s.db.BeginTx(ctx, nil)
	must(t, err)
	defer tx.Rollback()
	for _, v := range full.Assets {
		row := assetRow{v.Asset, v.AsOf, v.Quantity.String(), decimalPtr(v.Value), decimalPtr(v.DailyPNL), v.State}
		b, err := json.Marshal(v.State)
		must(t, err)
		_, err = tx.ExecContext(ctx, `INSERT IGNORE INTO asset_pnl(account_id,asset,as_of,asset_amount,asset_value,daily_pnl,state,data_version,rules_version,state_hash) VALUES('demo',?,?,?,?,?,?,?,?,?)`, v.Asset, v.AsOf, row.Amount, row.Value, row.Daily, b, snap.Account.DataVersion, snap.Account.RulesVersion, resultHash("demo", snap.Account.DataVersion, snap.Account.RulesVersion, "asset-v2", row))
		must(t, err)
	}
	for _, v := range full.Trades {
		row := tradeRow{v.Symbol, v.Base, v.Quote, v.AsOf, v.State}
		b, err := json.Marshal(v.State)
		must(t, err)
		_, err = tx.ExecContext(ctx, `INSERT IGNORE INTO trade_pnl(account_id,symbol,base_asset,quote_asset,as_of,state,data_version,rules_version,state_hash) VALUES('demo',?,?,?,?,?,?,?,?)`, v.Symbol, v.Base, v.Quote, v.AsOf, b, snap.Account.DataVersion, snap.Account.RulesVersion, resultHash("demo", snap.Account.DataVersion, snap.Account.RulesVersion, "trade-v2", row))
		must(t, err)
	}
	_, err = tx.ExecContext(ctx, `UPDATE accounts SET projection_asset_rows=?,projection_trade_rows=? WHERE account_id='demo'`, len(full.Assets), len(full.Trades))
	must(t, err)
	_, m, err := loadHeader(ctx, tx, "demo", false)
	must(t, err)
	must(t, publishFormat(ctx, tx, "demo", fmt.Sprintf("%x", m.inputRoot), m.accepted.Time, 2))
	must(t, tx.Commit())
}
func TestSparseAdoptionKeepsDenseCompatibilityAndRequiresPublication(t *testing.T) {
	d := newDatabase(t, true)
	a, clock := sparseGapFixture(t, d.s)
	legacyDensePublication(t, d, *clock)
	before, err := d.s.Snapshot(ctx, "demo")
	must(t, err)
	if before.Sparse {
		t.Fatal("legacy dense publication adopted implicitly")
	}
	from, to := at("2026-12-02T00:00:00Z"), at("2026-12-07T00:00:00Z")
	original, err := a.Analyze(ctx, "demo", portfolio.Query{From: &from, To: &to})
	must(t, err)
	duplicate := before.Events[0].Event
	r, err := a.ImportEvents(ctx, "demo", []pnl.Event{duplicate})
	must(t, err)
	after, err := d.s.Snapshot(ctx, "demo")
	must(t, err)
	if r.Execution.Mode != "duplicate" || !reflect.DeepEqual(before, after) {
		t.Fatal("duplicate adopted or changed dense state")
	}
	ordinary := pnl.Event{ID: "legacy-ordinary", Revision: 1, Type: pnl.TransferIn, OccurredAt: at("2026-12-07T09:00:00Z"), Sequence: 1, Transfer: &pnl.Holding{Asset: "USDT", Quantity: dec("1"), BasisMode: pnl.Provided, TotalCost: ptr("1")}}
	appended, err := a.ImportEvents(ctx, "demo", []pnl.Event{ordinary})
	must(t, err)
	before, err = d.s.Snapshot(ctx, "demo")
	must(t, err)
	if before.Sparse || appended.Execution.Mode != "append" {
		t.Fatal("legacy ordinary append changed storage format")
	}
	original, err = a.Analyze(ctx, "demo", portfolio.Query{From: &from, To: &to})
	must(t, err)

	_, err = a.RebuildProjection(ctx, "demo")
	must(t, err)
	adopted, err := d.s.Snapshot(ctx, "demo")
	must(t, err)
	got, err := a.Analyze(ctx, "demo", portfolio.Query{From: &from, To: &to})
	must(t, err)
	if !adopted.Sparse || !reflect.DeepEqual(before.Account, adopted.Account) || !reflect.DeepEqual(before.Events, adopted.Events) || !reflect.DeepEqual(original, got) {
		t.Fatal("explicit sparse rebuild changed input/version/API")
	}
}
func TestSparseCorruptRowsAndFailedPublicationAreNotHidden(t *testing.T) {
	for _, kind := range []string{"deleted", "checksum", "missing_initial", "cancel", "commit"} {
		t.Run(kind, func(t *testing.T) {
			d := newDatabase(t, true)
			a, clock := sparseGapFixture(t, d.s)
			if kind == "deleted" || kind == "checksum" || kind == "missing_initial" {
				if kind == "checksum" {
					_, err := d.s.db.Exec(`UPDATE asset_pnl SET asset_amount=2 WHERE account_id='demo' AND asset='ETH' AND as_of='2026-12-03'`)
					must(t, err)
				} else {
					_, err := d.s.db.Exec(`DELETE FROM asset_pnl WHERE account_id='demo' AND asset='ETH' AND as_of='2026-12-01'`)
					must(t, err)
				}
				if kind == "missing_initial" {
					tx, err := d.s.db.BeginTx(ctx, nil)
					must(t, err)
					_, err = tx.Exec(`UPDATE accounts SET projection_asset_rows=projection_asset_rows-1 WHERE account_id='demo'`)
					must(t, err)
					snap, m, err := loadHeader(ctx, tx, "demo", false)
					must(t, err)
					_, err = tx.Exec(`UPDATE accounts SET projection_hash=? WHERE account_id='demo'`, publicationHash(snap.Account, m))
					must(t, err)
					must(t, tx.Commit())
				}
				if _, err := a.Positions(ctx, "demo", nil); err == nil {
					t.Fatal("damaged sparse source returned query result")
				}
				return
			}
			before, err := d.s.RecoverySnapshot(ctx, "demo")
			must(t, err)
			prefix := prefixBytes(t, d.s, *clock)
			cancelCtx, cancel := context.WithCancel(ctx)
			defer cancel()
			observer := &observedConnector{}
			if kind == "commit" {
				observer.beforeCommit = func() error { return errors.New("test sparse commit failure") }
			} else {
				observer.beforeExec = func(q string) error {
					if strings.HasPrefix(q, "DELETE FROM asset_pnl") {
						cancel()
					}
					return nil
				}
			}
			store := observedStore(t, d, observer)
			writer := appendApp(t, store, clock)
			if _, err := writer.RebuildProjection(cancelCtx, "demo"); err == nil {
				t.Fatal("failed sparse publication committed")
			}
			after, err := d.s.RecoverySnapshot(ctx, "demo")
			must(t, err)
			if !reflect.DeepEqual(before, after) || !reflect.DeepEqual(prefix, prefixBytes(t, d.s, *clock)) {
				t.Fatal("failed sparse replacement changed publication")
			}
		})
	}
}

type invalidSparseCandidate struct{ *Store }

func (s invalidSparseCandidate) UpdateAppend(ctx context.Context, id string, events []portfolio.EventRecord, prices []portfolio.PriceRecord, fn func(portfolio.AppendSnapshot) (portfolio.Change, error), full func(portfolio.Snapshot) (portfolio.Change, error)) (portfolio.WriteResult, error) {
	return s.Store.UpdateAppend(ctx, id, events, prices, func(snap portfolio.AppendSnapshot) (portfolio.Change, error) {
		c, err := fn(snap)
		for i := range c.Projection.Assets {
			if c.Projection.Assets[i].Asset == "USDT" {
				c.Projection.Assets[i].State.Issues = nil
			}
		}
		return c, err
	}, full)
}
func TestSparseCompactionCannotHideInvalidCandidateMetadata(t *testing.T) {
	d := newDatabase(t, true)
	_, clock := sparseGapFixture(t, d.s)
	*clock = at("2026-12-08T12:00:00Z")
	a, err := portfolio.New(invalidSparseCandidate{d.s}, multiRules(t), portfolio.DefaultLimits(), func() time.Time { return *clock })
	must(t, err)
	before, err := d.s.RecoverySnapshot(ctx, "demo")
	must(t, err)
	rows := prefixBytes(t, d.s, *clock)
	_, err = a.ImportPrices(ctx, "demo", []pnl.Price{{Asset: "ETH", ObservedAt: at("2026-12-07T23:59:00Z"), Revision: 1, Value: ptr("170")}})
	if err == nil {
		t.Fatal("compaction hid invalid metadata on an unchanged row")
	}
	after, err := d.s.RecoverySnapshot(ctx, "demo")
	must(t, err)
	if !reflect.DeepEqual(before, after) || !reflect.DeepEqual(rows, prefixBytes(t, d.s, *clock)) {
		t.Fatal("invalid candidate partly published")
	}
}
