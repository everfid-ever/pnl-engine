//go:build integration

package mysql

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
)

func appendApp(t *testing.T, s portfolio.IPortfolioRepository, clock *time.Time) *portfolio.PortfolioDomain {
	t.Helper()
	a, err := portfolio.New(s, multiRules(t), portfolio.DefaultLimits(), func() time.Time { return *clock })
	must(t, err)
	return a
}
func appendTrades() ([]pnl.Event, []pnl.Price, []pnl.Price) {
	events := []pnl.Event{}
	prices := []pnl.Price{}
	closing := []pnl.Price{}
	for i := 0; i < 100; i++ {
		stamp := at("2026-12-09T09:00:00Z").Add(time.Duration(i) * time.Minute)
		symbol, price, quote := "ETH-USDT", "100", "100"
		if i%4 < 2 {
			symbol, price, quote = "ETH-BTC", "0.005", "0.005"
		}
		side := "BUY"
		if i%2 == 1 {
			side = "SELL"
		}
		events = append(events, pnl.Event{ID: fmt.Sprintf("append-%03d", i), Revision: 1, Type: pnl.TradeEvent, OccurredAt: stamp, Sequence: 1, Trade: &pnl.Trade{Symbol: symbol, Side: side, Quantity: dec("1"), Price: dec(price), QuoteAmount: dec(quote), FeeAsset: "BNB", FeeAmount: dec("0.001"), FeeCategory: "PT"}})
		for _, p := range []struct{ a, v string }{{"ETH", "100"}, {"BTC", "20000"}, {"BNB", "100"}} {
			prices = append(prices, pnl.Price{Asset: p.a, ObservedAt: stamp, Revision: 1, Value: ptr(p.v)})
		}
	}
	for _, p := range []struct{ a, v string }{{"ETH", "160"}, {"BTC", "20000"}, {"BNB", "100"}} {
		closing = append(closing, pnl.Price{Asset: p.a, ObservedAt: at("2026-12-09T23:59:00Z"), Revision: 1, Value: ptr(p.v)})
	}
	return events, prices, closing
}
func prefixBytes(t *testing.T, s *Store, through time.Time) []byte {
	t.Helper()
	records := [][]any{}
	for _, q := range []string{`SELECT asset,as_of,asset_amount,asset_value,daily_pnl,CAST(state AS CHAR),data_version,rules_version,HEX(state_hash) FROM asset_pnl WHERE account_id='demo' AND as_of<=? ORDER BY asset,as_of`, `SELECT symbol,as_of,base_asset,quote_asset,CAST(state AS CHAR),data_version,rules_version,HEX(state_hash) FROM trade_pnl WHERE account_id='demo' AND as_of<=? ORDER BY symbol,as_of`} {
		rows, err := s.db.Query(q, through)
		must(t, err)
		cols, err := rows.Columns()
		must(t, err)
		for rows.Next() {
			values := make([]any, len(cols))
			dest := make([]any, len(cols))
			for i := range values {
				dest[i] = &values[i]
			}
			must(t, rows.Scan(dest...))
			records = append(records, values)
		}
		must(t, rows.Err())
		must(t, rows.Close())
	}
	b, err := json.Marshal(records)
	must(t, err)
	return b
}
func assertPublishedReference(t *testing.T, s *Store, clock time.Time) {
	t.Helper()
	snap, err := s.Snapshot(ctx, "demo")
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
	expected, err := engine.Project(events, prices, clock, 100000)
	must(t, err)
	// Verify every persisted row against the independent dense calculation;
	// also require the canonical compact representation, rather than accepting
	// arbitrary row loss. VerifyRecovery below compares dense checkpoints too.
	if snap.Sparse {
		expected = compactProjection(expected, nil)
	}
	assets := []assetRow{}
	trades := []tradeRow{}
	for _, v := range expected.Assets {
		assets = append(assets, assetRow{v.Asset, v.AsOf, v.Quantity.String(), decimalPtr(v.Value), decimalPtr(v.DailyPNL), v.State})
	}
	for _, v := range expected.Trades {
		trades = append(trades, tradeRow{v.Symbol, v.Base, v.Quote, v.AsOf, v.State})
	}
	sort.Slice(assets, func(i, j int) bool {
		if assets[i].Asset == assets[j].Asset {
			return assets[i].At.Before(assets[j].At)
		}
		return assets[i].Asset < assets[j].Asset
	})
	sort.Slice(trades, func(i, j int) bool {
		if trades[i].Symbol == trades[j].Symbol {
			return trades[i].At.Before(trades[j].At)
		}
		return trades[i].Symbol < trades[j].Symbol
	})
	rows, err := s.db.Query(`SELECT asset,as_of,asset_amount,asset_value,daily_pnl,state FROM asset_pnl WHERE account_id='demo' ORDER BY asset,as_of`)
	must(t, err)
	actualAssets := []assetRow{}
	for rows.Next() {
		var row assetRow
		var value, daily *string
		var state []byte
		must(t, rows.Scan(&row.Asset, &row.At, &row.Amount, &value, &daily, &state))
		row.Amount = trimDecimal(row.Amount)
		row.Value, row.Daily = value, daily
		must(t, decode(state, &row.State))
		actualAssets = append(actualAssets, row)
	}
	must(t, rows.Err())
	must(t, rows.Close())
	rows, err = s.db.Query(`SELECT symbol,base_asset,quote_asset,as_of,state FROM trade_pnl WHERE account_id='demo' ORDER BY symbol,as_of`)
	must(t, err)
	actualTrades := []tradeRow{}
	for rows.Next() {
		var row tradeRow
		var state []byte
		must(t, rows.Scan(&row.Symbol, &row.Base, &row.Quote, &row.At, &state))
		must(t, decode(state, &row.State))
		actualTrades = append(actualTrades, row)
	}
	must(t, rows.Err())
	must(t, rows.Close())
	if !reflect.DeepEqual(assets, actualAssets) || !reflect.DeepEqual(trades, actualTrades) {
		t.Fatal("persisted incremental states differ from full reference")
	}
	report, err := appendApp(t, s, &clock).VerifyRecovery(ctx, "demo")
	must(t, err)
	if !report.Verified || report.FullReplay {
		t.Fatal("incremental checkpoint cannot recover", report)
	}
}
func TestOrdinaryAppendUsesRangesAndPreservesPrefix(t *testing.T) {
	d := newDatabase(t, true)
	seedCheckpoints(t, d.s)
	clock := now()
	a := appendApp(t, d.s, &clock)
	before := prefixBytes(t, d.s, at("2026-12-09T00:00:00Z"))
	events, prices, closing := appendTrades()
	pr, err := a.ImportPrices(ctx, "demo", prices)
	must(t, err)
	r, err := a.ImportEvents(ctx, "demo", events)
	must(t, err)
	if pr.Execution.Mode != "append" || r.Execution.Mode != "append" || r.Execution.EventRows != 0 || r.Execution.AppliedEvents != 100 || r.Execution.CheckpointRows > 2 || r.Execution.WrittenAssetRows != 0 {
		t.Fatal("did not use bounded append", pr.Execution, r.Execution)
	}
	if !reflect.DeepEqual(before, prefixBytes(t, d.s, at("2026-12-09T00:00:00Z"))) {
		t.Fatal("unchanged prefix rewritten")
	}
	clock = at("2026-12-10T12:00:00Z")
	closed, err := a.ImportPrices(ctx, "demo", closing)
	must(t, err)
	if closed.Execution.Mode != "append" || closed.Execution.EventRows != 100 || closed.Execution.RecomputedBoundaries != 1 || closed.Execution.WrittenAssetRows != 3 || closed.Execution.WrittenTradeRows != 3 {
		t.Fatal("full history recalculated", closed.Execution)
	}
	assertPublishedReference(t, d.s, clock)
	from, to := at("2026-12-08T00:00:00Z"), at("2026-12-10T00:00:00Z")
	report, err := a.Analyze(ctx, "demo", portfolio.Query{From: &from, To: &to})
	must(t, err)
	// 100 closed trades have zero gross cash change and deduct 0.1 BNB=10 USDT.
	if report.Report.Summary.PNL == nil || report.Report.Summary.PNL.String() != "313" {
		t.Fatal("independent appended-fee expectation failed", report.Report.Summary.PNL)
	}
	reopened, err := Open(ctx, d.dsn)
	must(t, err)
	defer reopened.Close()
	assertPublishedReference(t, reopened, clock)
	beforeRetry, err := d.s.RecoverySnapshot(ctx, "demo")
	must(t, err)
	retry, err := a.ImportEvents(ctx, "demo", events)
	must(t, err)
	afterRetry, err := d.s.RecoverySnapshot(ctx, "demo")
	must(t, err)
	if retry.Execution.Mode != "duplicate" || retry.Added != 0 || retry.Duplicates != 100 || retry.DataVersion != closed.DataVersion || !reflect.DeepEqual(beforeRetry, afterRetry) {
		t.Fatal("retry modified publication")
	}
	if path := os.Getenv("PNL_APPEND_SQL_REPORT"); path != "" {
		b, err := json.MarshalIndent(map[string]any{"prices": pr.Execution, "events": r.Execution, "close_day": closed.Execution, "independent_period_pnl": "313", "prefix_bytes_unchanged": true, "restart_verified": true, "duplicate_does_not_write": true}, "", "  ")
		must(t, err)
		must(t, os.WriteFile(path, b, 0644))
	}
}
func TestHistoricalChangesUseTailAndUntrustedHeadsUseFullReplay(t *testing.T) {
	for _, kind := range []string{"historical_event", "event_revision", "void", "historical_price", "price_revision", "price_void", "bad_checkpoint", "missing_checkpoint"} {
		t.Run(kind, func(t *testing.T) {
			d := newDatabase(t, true)
			seedCheckpoints(t, d.s)
			clock := now()
			a := appendApp(t, d.s, &clock)
			var result portfolio.WriteResult
			var err error
			switch kind {
			case "historical_event":
				result, err = a.ImportEvents(ctx, "demo", []pnl.Event{inflow("backfill", 80)})
			case "event_revision":
				e := inflow("new-current-day", 80)
				e.OccurredAt = at("2026-12-09T09:00:00Z")
				_, err = a.ImportEvents(ctx, "demo", []pnl.Event{e})
				must(t, err)
				e.Revision = 2
				result, err = a.ImportEvents(ctx, "demo", []pnl.Event{e})
			case "void":
				result, err = a.ImportEvents(ctx, "demo", []pnl.Event{{ID: "btc-sell", Revision: 2, Type: pnl.Void}})
			case "historical_price":
				result, err = a.ImportPrices(ctx, "demo", []pnl.Price{{Asset: "ETH", ObservedAt: at("2026-12-08T23:58:00Z"), Revision: 1, Value: ptr("160")}})
			case "price_revision":
				result, err = a.ImportPrices(ctx, "demo", []pnl.Price{{Asset: "BTC", ObservedAt: at("2026-12-08T11:00:00Z"), Revision: 2, Value: ptr("21000")}})
			case "price_void":
				result, err = a.ImportPrices(ctx, "demo", []pnl.Price{{Asset: "ETH", ObservedAt: at("2026-12-08T23:59:00Z"), Revision: 2, Voided: true}})
			default:
				q := "DELETE FROM projection_checkpoints WHERE account_id='demo' AND as_of='2026-12-09'"
				if kind == "bad_checkpoint" {
					q = "UPDATE projection_checkpoints SET state=JSON_SET(state,'$.input_digest','bad') WHERE account_id='demo' AND as_of='2026-12-09'"
				}
				_, err = d.s.db.Exec(q)
				must(t, err)
				e := inflow("after-bad-head", 81)
				e.OccurredAt = at("2026-12-09T09:00:00Z")
				result, err = a.ImportEvents(ctx, "demo", []pnl.Event{e})
			}
			must(t, err)
			expected := "tail_replay"
			if kind == "bad_checkpoint" || kind == "missing_checkpoint" {
				expected = "full_replay"
			}
			if result.Execution.Mode != expected || (expected == "full_replay" && result.Execution.FallbackReason == "") || (expected == "tail_replay" && result.Execution.ReplayFrom == nil) {
				t.Fatal("wrong range/fallback path", result.Execution)
			}
			assertPublishedReference(t, d.s, clock)
		})
	}
}
func TestOrdinaryAppendFailureIsAtomicAndBalanceChecked(t *testing.T) {
	for _, fault := range []string{"append-input", "checkpoint-update", "checkpoint-insert", "asset-insert", "account-update", "cancel", "commit", "insufficient"} {
		t.Run(fault, func(t *testing.T) {
			d := newDatabase(t, true)
			seedCheckpoints(t, d.s)
			clock := now()
			a := appendApp(t, d.s, &clock)
			event := inflow("append-fault", 99)
			event.OccurredAt = at("2026-12-09T09:00:00Z")
			clock = at("2026-12-10T12:00:00Z")
			before, err := d.s.RecoverySnapshot(ctx, "demo")
			must(t, err)
			prefix := prefixBytes(t, d.s, at("2026-12-09T00:00:00Z"))
			c, cancel := context.WithCancel(ctx)
			defer cancel()
			targets := map[string]string{"append-input": "INSERT INTO events", "checkpoint-update": "UPDATE projection_checkpoints", "checkpoint-insert": "INSERT INTO projection_checkpoints", "asset-insert": "INSERT INTO asset_pnl", "account-update": "UPDATE accounts SET data_version"}
			observer := &observedConnector{beforeExec: func(q string) error {
				if target := targets[fault]; target != "" && strings.HasPrefix(q, target) {
					return errors.New("test append interruption")
				}
				if fault == "cancel" && strings.HasPrefix(q, "UPDATE projection_checkpoints") {
					cancel()
					return context.Canceled
				}
				return nil
			}}
			if fault == "commit" {
				observer.beforeCommit = func() error { return errors.New("interrupted commit") }
			}
			if fault == "insufficient" {
				event.Type = pnl.TransferOut
				h := *event.Transfer
				h.Quantity = dec("999999")
				h.TotalCost = ptr("999999")
				event.Transfer = &h
			} else {
				a = appendApp(t, observedStore(t, d, observer), &clock)
			}
			if _, err = a.ImportEvents(c, "demo", []pnl.Event{event}); err == nil {
				t.Fatal("invalid append committed")
			}
			after, err := d.s.RecoverySnapshot(ctx, "demo")
			must(t, err)
			if !reflect.DeepEqual(before, after) || !reflect.DeepEqual(prefix, prefixBytes(t, d.s, at("2026-12-09T00:00:00Z"))) {
				t.Fatal("append publication split or prefix changed")
			}
		})
	}
}

func TestOrdinaryAppendSerializesAccountAndRetriesLostCommit(t *testing.T) {
	d := newDatabase(t, true)
	seedCheckpoints(t, d.s)
	clock := now()
	a := appendApp(t, d.s, &clock)
	first, second := inflow("first-append", 1), inflow("second-append", 1)
	first.OccurredAt = at("2026-12-09T09:00:00Z")
	second.OccurredAt = at("2026-12-09T09:01:00Z")
	reached, release := make(chan struct{}), make(chan struct{})
	observer := &observedConnector{beforeExec: func(q string) error {
		if strings.HasPrefix(q, "UPDATE projection_checkpoints") {
			close(reached)
			select {
			case <-release:
				return nil
			case <-time.After(5 * time.Second):
				return errors.New("append barrier timeout")
			}
		}
		return nil
	}}
	left := appendApp(t, observedStore(t, d, observer), &clock)
	type outcome struct {
		r   portfolio.WriteResult
		err error
	}
	one, two := make(chan outcome, 1), make(chan outcome, 1)
	go func() { r, err := left.ImportEvents(ctx, "demo", []pnl.Event{first}); one <- outcome{r, err} }()
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	select {
	case <-reached:
	case <-time.After(5 * time.Second):
		t.Fatal("append barrier not reached")
	}
	go func() { r, err := a.ImportEvents(ctx, "demo", []pnl.Event{second}); two <- outcome{r, err} }()
	awaitAccountLockWait(t, d)
	close(release)
	for _, c := range []chan outcome{one, two} {
		select {
		case got := <-c:
			must(t, got.err)
			if got.r.Execution.Mode != "append" {
				t.Fatal("waiter did not use latest committed checkpoint", got.r.Execution)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("append did not commit")
		}
	}
	assertPublishedReference(t, d.s, clock)
	third := inflow("lost-append-ack", 1)
	third.OccurredAt = at("2026-12-09T09:02:00Z")
	ambiguous := appendApp(t, observedStore(t, d, &observedConnector{afterCommit: func() error { return errors.New("lost append acknowledgement") }}), &clock)
	if _, err := ambiguous.ImportEvents(ctx, "demo", []pnl.Event{third}); err == nil {
		t.Fatal("lost commit acknowledgement hidden")
	}
	before, err := d.s.RecoverySnapshot(ctx, "demo")
	must(t, err)
	r, err := a.ImportEvents(ctx, "demo", []pnl.Event{third})
	must(t, err)
	after, err := d.s.RecoverySnapshot(ctx, "demo")
	must(t, err)
	if r.DataVersion != 5 || r.Duplicates != 1 || !reflect.DeepEqual(before, after) {
		t.Fatal("ambiguous append retry advanced version or repaired checkpoints")
	}
	assertPublishedReference(t, d.s, clock)
}

func TestOrdinaryAppendBoundaryOrderingAndCoverage(t *testing.T) {
	for _, kind := range []string{"same_timestamp_later_sequence", "same_timestamp_conflict", "older_clock", "missing_diagnostic", "same_boundary_price"} {
		t.Run(kind, func(t *testing.T) {
			d := newDatabase(t, true)
			seedCheckpoints(t, d.s)
			clock := now()
			a := appendApp(t, d.s, &clock)
			event := inflow("ordered-one", 1)
			event.OccurredAt = at("2026-12-09T09:00:00Z")
			_, err := a.ImportEvents(ctx, "demo", []pnl.Event{event})
			must(t, err)
			second := event
			second.ID = "ordered-two"
			second.Sequence = 2
			switch kind {
			case "older_clock":
				clock = at("2026-12-09T10:00:00Z")
				second.OccurredAt = at("2026-12-09T09:01:00Z")
			case "same_timestamp_conflict":
				second.Sequence = 1
			case "same_boundary_price":
				r, err := a.ImportPrices(ctx, "demo", []pnl.Price{{Asset: "ETH", ObservedAt: at("2026-12-09T00:00:00Z"), Revision: 1, Value: ptr("160")}})
				must(t, err)
				if r.Execution.Mode != "tail_replay" || r.Execution.ReplayFrom == nil || !r.Execution.ReplayFrom.Before(at("2026-12-09T00:00:00Z")) {
					t.Fatal("price at boundary reused stale valuation", r.Execution)
				}
				assertPublishedReference(t, d.s, clock)
				return
			case "missing_diagnostic":
				second.Type = pnl.TradeEvent
				second.Transfer = nil
				second.Trade = &pnl.Trade{Symbol: "ETH-USDT", Side: "BUY", Quantity: dec("1"), Price: dec("100"), QuoteAmount: dec("100"), FeeAsset: "USDT", FeeAmount: dec("0")}
			}
			r, err := a.ImportEvents(ctx, "demo", []pnl.Event{second})
			if kind == "same_timestamp_conflict" {
				if err == nil {
					t.Fatal("ambiguous event order accepted")
				}
				return
			}
			must(t, err)
			if r.Execution.Mode != "append" {
				t.Fatal("valid ordered append fell back", r.Execution)
			}
			assertPublishedReference(t, d.s, clock)
		})
	}
}

func TestAppendAuditRejectsReSignedCoverageMetadata(t *testing.T) {
	for _, field := range []string{"root", "event_count", "price_count", "epoch"} {
		t.Run(field, func(t *testing.T) {
			d := newDatabase(t, true)
			a := seedCheckpoints(t, d.s)
			read, err := d.s.RecoverySnapshot(ctx, "demo")
			must(t, err)
			cp := read.Checkpoints[len(read.Checkpoints)-1]
			switch field {
			case "root":
				cp.InputDigest = strings.Repeat("a", 64)
			case "event_count":
				cp.EventRecords++
			case "price_count":
				cp.PriceRecords++
			case "epoch":
				source := *cp.Source
				source.BaseVersion = 0
				cp.Source = &source
			}
			cp.Digest, _, err = pnl.CheckpointDigest(cp)
			must(t, err)
			state, err := json.Marshal(cp)
			must(t, err)
			hash := checkpointHash("demo", read.Snapshot.Account.DataVersion, cp.Digest)
			_, err = d.s.db.Exec("UPDATE projection_checkpoints SET state=?,state_hash=? WHERE account_id='demo' AND as_of=?", state, hash, cp.AsOf)
			must(t, err)
			_, err = d.s.db.Exec("UPDATE accounts SET checkpoint_head_hash=? WHERE account_id='demo'", hash)
			must(t, err)
			result, err := a.VerifyRecovery(ctx, "demo")
			must(t, err)
			if !result.Verified || result.RecoveredFrom == nil || !result.RecoveredFrom.Equal(at("2026-12-08T00:00:00Z")) {
				t.Fatal("unproven input coverage accepted", result)
			}
			found := false
			for _, v := range result.Rejected {
				if (field == "epoch" && v.Reason == "IDENTITY") || (field != "epoch" && v.Reason == "INPUT_COVERAGE") {
					found = true
				}
			}
			if !found {
				t.Fatal("coverage rejection not explained", result)
			}
		})
	}
}

func TestAppendCanContinueAfterExplicitRebuildResetsCoverageEpoch(t *testing.T) {
	d := newDatabase(t, true)
	seedCheckpoints(t, d.s)
	clock := now()
	a := appendApp(t, d.s, &clock)
	first := inflow("before-rebuild", 1)
	first.OccurredAt = at("2026-12-09T09:00:00Z")
	r, err := a.ImportEvents(ctx, "demo", []pnl.Event{first})
	must(t, err)
	if r.Execution.Mode != "append" {
		t.Fatal(r.Execution)
	}
	before, err := d.s.Snapshot(ctx, "demo")
	must(t, err)
	rebuilt, err := a.RebuildProjection(ctx, "demo")
	must(t, err)
	after, err := d.s.RecoverySnapshot(ctx, "demo")
	must(t, err)
	if rebuilt.DataVersion != before.Account.DataVersion || !reflect.DeepEqual(before.Events, after.Snapshot.Events) || !reflect.DeepEqual(before.Prices, after.Snapshot.Prices) {
		t.Fatal("rebuild changed immutable input or version")
	}
	for _, cp := range after.Checkpoints {
		if cp.Source.BaseVersion != rebuilt.DataVersion {
			t.Fatal("rebuild did not establish a new auditable epoch")
		}
	}
	second := first
	second.ID = "after-rebuild"
	second.OccurredAt = second.OccurredAt.Add(time.Minute)
	r, err = a.ImportEvents(ctx, "demo", []pnl.Event{second})
	must(t, err)
	if r.Execution.Mode != "append" {
		t.Fatal("rebuild disabled ordinary append", r.Execution)
	}
	assertPublishedReference(t, d.s, clock)
}

func TestExactAllocatedFlowsSurviveAppendAndHistoricalSQLContinuation(t *testing.T) {
	d := newDatabase(t, true)
	seedCheckpoints(t, d.s)
	clock := now()
	rules := multiRules(t)
	rules.Version = "append-precision"
	rules.TradeAllocation.WeightsByBase["ETH"] = map[string]int64{"ETH-BTC": 1, "ETH-USDT": 2}
	a, err := portfolio.New(d.s, rules, portfolio.DefaultLimits(), func() time.Time { return clock })
	must(t, err)
	_, err = a.RebuildProjection(ctx, "demo")
	must(t, err)
	flow := pnl.Event{ID: "tiny-past", Revision: 1, Type: pnl.TransferIn, OccurredAt: at("2026-12-07T23:59:00Z"), Sequence: 99, Transfer: &pnl.Holding{Asset: "ETH", Quantity: dec("0.00000003"), BasisMode: pnl.Provided, TotalCost: ptr("1")}}
	_, err = a.ImportEvents(ctx, "demo", []pnl.Event{flow})
	must(t, err)
	_, err = a.ImportPrices(ctx, "demo", []pnl.Price{{Asset: "ETH", ObservedAt: at("2026-12-09T09:00:00Z"), Revision: 1, Value: ptr("100")}})
	must(t, err)
	flow.ID = "tiny-current-in"
	flow.OccurredAt = at("2026-12-09T09:00:00Z")
	flow.Sequence = 1
	r, err := a.ImportEvents(ctx, "demo", []pnl.Event{flow})
	must(t, err)
	if r.Execution.Mode != "append" {
		t.Fatal(r.Execution)
	}
	flow.ID = "tiny-current-out"
	flow.Type = pnl.TransferOut
	flow.OccurredAt = flow.OccurredAt.Add(time.Minute)
	r, err = a.ImportEvents(ctx, "demo", []pnl.Event{flow})
	must(t, err)
	if r.Execution.Mode != "append" {
		t.Fatal(r.Execution)
	}
	clock = at("2026-12-10T12:00:00Z")
	r, err = a.ImportPrices(ctx, "demo", []pnl.Price{{Asset: "ETH", ObservedAt: at("2026-12-09T23:59:00Z"), Revision: 1, Value: ptr("160")}})
	must(t, err)
	if r.Execution.Mode != "append" {
		t.Fatal(r.Execution)
	}
	correction := revisionOf(t, d.s, "usdt-buy")
	correction.Trade.Price = dec("129")
	correction.Trade.QuoteAmount = dec("129")
	r, err = a.ImportEvents(ctx, "demo", []pnl.Event{correction})
	must(t, err)
	if r.Execution.Mode != "tail_replay" || r.Execution.ReplayFrom == nil || !r.Execution.ReplayFrom.Equal(at("2026-12-08T00:00:00Z")) {
		t.Fatal("80-digit historical state did not resume from old checkpoint", r.Execution)
	}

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
	engine, err := pnl.New(rules)
	must(t, err)
	full, err := engine.Project(events, prices, clock, 1000)
	must(t, err)
	var expected pnl.TradeState
	for _, v := range full.Trades {
		if v.Symbol == "ETH-BTC" && v.AsOf.Equal(at("2026-12-10T00:00:00Z")) {
			expected = v.State
		}
	}
	var raw []byte
	must(t, d.s.db.QueryRow("SELECT state FROM trade_pnl WHERE account_id='demo' AND symbol='ETH-BTC' AND as_of='2026-12-10'").Scan(&raw))
	var actual pnl.TradeState
	must(t, json.Unmarshal(raw, &actual))
	if !reflect.DeepEqual(actual, expected) || len(actual.AllocatedFlows.InValue) < 70 || len(actual.AllocatedFlows.OutValue) < 70 {
		t.Fatal("incremental SQL state lost 80-digit flow precision")
	}
	recovered, err := a.VerifyRecovery(ctx, "demo")
	must(t, err)
	if !recovered.Verified || recovered.FullReplay {
		t.Fatal("exact cumulative flow checkpoint failed recovery", recovered)
	}
}

func TestAppendDoesNotRegressBoundaryAfterLaterRebuild(t *testing.T) {
	d := newDatabase(t, true)
	seedCheckpoints(t, d.s)
	clock := at("2026-12-10T12:00:00Z")
	a := appendApp(t, d.s, &clock)
	_, err := a.RebuildProjection(ctx, "demo")
	must(t, err)
	clock = now()
	event := inflow("queued-before-rebuild", 1)
	event.OccurredAt = at("2026-12-09T09:00:00Z")
	r, err := a.ImportEvents(ctx, "demo", []pnl.Event{event})
	must(t, err)
	if r.Execution.Mode != "tail_replay" {
		t.Fatal("pre-boundary queued input did not take tail validation", r.Execution)
	}
	snap, err := d.s.Snapshot(ctx, "demo")
	must(t, err)
	if !snap.Projection.Through.Equal(at("2026-12-10T00:00:00Z")) {
		t.Fatal("older captured clock regressed published boundary", snap.Projection.Through)
	}
	clock = at("2026-12-10T12:00:00Z")
	event.ID = "after-later-rebuild"
	event.OccurredAt = at("2026-12-10T09:00:00Z")
	r, err = a.ImportEvents(ctx, "demo", []pnl.Event{event})
	must(t, err)
	if r.Execution.Mode != "append" {
		t.Fatal("cannot resume after rebuilt boundary", r.Execution)
	}
	assertPublishedReference(t, d.s, clock)
}

func TestDefaultSingleQuoteUsesCurrentAppendAndRecovery(t *testing.T) {
	d := newDatabase(t, true)
	clock := at("2026-12-08T12:00:00Z")
	rules := pnl.DefaultRules()
	a, err := portfolio.New(d.s, rules, portfolio.DefaultLimits(), func() time.Time { return clock })
	must(t, err)
	_, _, err = a.CreateAccount(ctx, "demo", "single quote")
	must(t, err)
	_, err = a.ImportPrices(ctx, "demo", []pnl.Price{{Asset: "BTC", ObservedAt: at("2026-12-08T10:00:00Z"), Revision: 1, Value: ptr("100")}})
	must(t, err)
	_, err = a.ImportEvents(ctx, "demo", eventsG())
	must(t, err)
	clock = at("2026-12-09T12:00:00Z")
	result, err := a.ImportPrices(ctx, "demo", []pnl.Price{{Asset: "BTC", ObservedAt: at("2026-12-08T23:59:00Z"), Revision: 1, Value: ptr("110")}})
	must(t, err)
	if !a.SupportsIncremental() || result.Execution.Mode != "append" {
		t.Fatal("single quote did not use current append", result.Execution)
	}
	snap, err := d.s.Snapshot(ctx, "demo")
	must(t, err)
	if !snap.Sparse || snap.Projection.SchemaVersion != 2 {
		t.Fatal("default publication format")
	}
	from, to := at("2026-12-08T00:00:00Z"), at("2026-12-09T00:00:00Z")
	got, err := a.Analyze(ctx, "demo", portfolio.Query{From: &from, To: &to})
	must(t, err)
	if got.Report.Summary.PNL == nil || got.Report.Summary.PNL.String() != "9" || got.Report.Trades[0].TotalPNL.String() != "9" {
		t.Fatal("independent financial expectation")
	}
	events := []pnl.Event{}
	prices := []pnl.Price{}
	for _, e := range snap.Events {
		events = append(events, e.Event)
	}
	for _, p := range snap.Prices {
		prices = append(prices, p.Price)
	}
	engine, err := pnl.New(rules)
	must(t, err)
	full, err := engine.Analyze(pnl.Input{Now: clock, From: from, To: to, At: clock, Events: events, Prices: prices})
	must(t, err)
	if !reflect.DeepEqual(full, got.Report) {
		t.Fatal("single quote sparse query differs from full reference")
	}
	requireRecovery(t, a, "2026-12-09T00:00:00Z", false)
	// A checksum-consistent legacy schema must still never become a trusted point.
	_, err = d.s.db.Exec("UPDATE projection_checkpoints SET checkpoint_schema=1 WHERE account_id='demo'")
	must(t, err)
	r := requireRecovery(t, a, "", true)
	if len(r.Rejected) < 2 || r.Rejected[0].Reason != "IDENTITY" {
		t.Fatal("legacy checkpoint was trusted", r)
	}
	before := snap.Account.DataVersion
	_, err = a.RebuildProjection(ctx, "demo")
	must(t, err)
	after, err := d.s.Snapshot(ctx, "demo")
	must(t, err)
	if after.Account.DataVersion != before || !reflect.DeepEqual(snap.Events, after.Events) || !reflect.DeepEqual(snap.Prices, after.Prices) {
		t.Fatal("rebuild changed authoritative input")
	}
	requireRecovery(t, a, "2026-12-09T00:00:00Z", false)
}
