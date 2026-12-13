//go:build integration

package mysql

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
)

func seedCheckpoints(t *testing.T, s *Store) *portfolio.PortfolioDomain {
	t.Helper()
	a := rulesApp(t, s, multiRules(t))
	_, _, err := a.CreateAccount(ctx, "demo", "checkpoint fixture")
	must(t, err)
	data, err := os.ReadFile("../../../../testdata/multi-quote/input.json")
	must(t, err)
	var fixture struct {
		Events []struct {
			ID       string `json:"event_id"`
			Revision uint32
			Type     pnl.EventType
			At       time.Time `json:"occurred_at"`
			Sequence string
			Payload  json.RawMessage
		}
		Prices []struct {
			Asset    string
			At       time.Time `json:"observed_at"`
			Revision uint32
			Value    pnl.Decimal `json:"price_usdt"`
		}
	}
	must(t, json.Unmarshal(data, &fixture))
	prices := []pnl.Price{}
	events := []pnl.Event{}
	for _, p := range fixture.Prices {
		v := p.Value
		prices = append(prices, pnl.Price{Asset: p.Asset, ObservedAt: p.At, Revision: p.Revision, Value: &v})
	}
	for _, r := range fixture.Events {
		seq, err := strconv.ParseUint(r.Sequence, 10, 64)
		must(t, err)
		e := pnl.Event{ID: r.ID, Revision: r.Revision, Type: r.Type, OccurredAt: r.At, Sequence: seq}
		must(t, readPayload(&e, r.Payload))
		events = append(events, e)
	}
	_, err = a.ImportPrices(ctx, "demo", prices)
	must(t, err)
	_, err = a.ImportEvents(ctx, "demo", events)
	must(t, err)
	return a
}
func requireRecovery(t *testing.T, a *portfolio.PortfolioDomain, boundary string, fallback bool) portfolio.RecoveryResult {
	t.Helper()
	r, err := a.VerifyRecovery(ctx, "demo")
	must(t, err)
	if !r.Verified || r.FullReplay != fallback || (boundary == "" && r.RecoveredFrom != nil) || (boundary != "" && (r.RecoveredFrom == nil || !r.RecoveredFrom.Equal(at(boundary)))) {
		t.Fatalf("unexpected recovery: %+v", r)
	}
	return r
}
func TestCheckpointRestartContinuationAndExplicitRebuild(t *testing.T) {
	d := newDatabase(t, true)
	a := seedCheckpoints(t, d.s)
	before, err := d.s.RecoverySnapshot(ctx, "demo")
	must(t, err)
	if len(before.Checkpoints) != 3 || len(before.Rejected) != 0 {
		t.Fatal("checkpoints not atomically published", before)
	}
	requireRecovery(t, a, "2026-12-09T00:00:00Z", false)
	reopened, err := Open(ctx, d.dsn)
	must(t, err)
	defer reopened.Close()
	next := rulesApp(t, reopened, multiRules(t))
	requireRecovery(t, next, "2026-12-09T00:00:00Z", false)
	// Drop the latest derived point: the intact prefix resumes all Dec 8 trades,
	// fixed allocations, quote conversion, third-asset/PT fees and daily returns.
	_, err = reopened.db.Exec("DELETE FROM projection_checkpoints WHERE account_id='demo' AND as_of='2026-12-09'")
	must(t, err)
	r := requireRecovery(t, next, "2026-12-08T00:00:00Z", false)
	if r.AssetRows != 4 || r.TradeRows != 3 || len(r.Rejected) < 2 {
		t.Fatal("did not replay/diagnose missing suffix", r)
	}
	_, err = next.RebuildProjection(ctx, "demo")
	must(t, err)
	after, err := reopened.RecoverySnapshot(ctx, "demo")
	must(t, err)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("rebuild changed input, version or exact checkpoints")
	}
}
func TestCheckpointCorruptionFallsBackWithoutRepairing(t *testing.T) {
	for _, tc := range []struct {
		name, sql, boundary string
		full                bool
	}{
		{"latest_checksum", `UPDATE projection_checkpoints SET state=JSON_SET(state,'$.assets[0].state.cum_external_in_value_usdt','999') WHERE account_id='demo' AND as_of='2026-12-09'`, "2026-12-08T00:00:00Z", false},
		{"first_checksum", `UPDATE projection_checkpoints SET state=JSON_SET(state,'$.input_digest','broken') WHERE account_id='demo' AND as_of='2026-12-07'`, "", true},
		{"unknown_schema", `UPDATE projection_checkpoints SET checkpoint_schema=99 WHERE account_id='demo' AND as_of='2026-12-09'`, "2026-12-08T00:00:00Z", false},
		{"wrong_rules", `UPDATE projection_checkpoints SET rules_digest=REPEAT('a',64) WHERE account_id='demo' AND as_of='2026-12-09'`, "2026-12-08T00:00:00Z", false},
		{"stale_version", `UPDATE projection_checkpoints SET data_version=1 WHERE account_id='demo' AND as_of='2026-12-09'`, "2026-12-08T00:00:00Z", false},
		{"chain", `UPDATE projection_checkpoints SET previous_hash=REPEAT('x',32) WHERE account_id='demo' AND as_of='2026-12-08'`, "2026-12-07T00:00:00Z", false},
		{"unknown_json_field", `UPDATE projection_checkpoints SET state=JSON_SET(state,'$.future_field',1) WHERE account_id='demo' AND as_of='2026-12-09'`, "2026-12-08T00:00:00Z", false},
		{"manifest_head", `UPDATE accounts SET checkpoint_head_hash=REPEAT('x',32) WHERE account_id='demo'`, "", true},
		{"oversized_json", `UPDATE projection_checkpoints SET state=JSON_SET(state,'$.padding',REPEAT('x',2097153)) WHERE account_id='demo' AND as_of='2026-12-09'`, "2026-12-08T00:00:00Z", false},
		{"missing_all", `DELETE FROM projection_checkpoints WHERE account_id='demo'`, "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := newDatabase(t, true)
			a := seedCheckpoints(t, d.s)
			_, err := d.s.db.Exec(tc.sql)
			must(t, err)
			before, err := d.s.RecoverySnapshot(ctx, "demo")
			must(t, err)
			r := requireRecovery(t, a, tc.boundary, tc.full)
			if len(r.Rejected) == 0 {
				t.Fatal("fallback not diagnosed")
			}
			after, err := d.s.RecoverySnapshot(ctx, "demo")
			must(t, err)
			if !reflect.DeepEqual(before, after) {
				t.Fatal("read repaired checkpoints")
			}
			// Existing API/domain read remains the full reference and ignores corrupt
			// optional checkpoints. It must preserve the independently reviewed PNL323.
			from, to := at("2026-12-08T00:00:00Z"), at("2026-12-09T00:00:00Z")
			report, err := a.Analyze(ctx, "demo", portfolio.Query{From: &from, To: &to})
			must(t, err)
			if report.Report.Summary.PNL == nil || report.Report.Summary.PNL.String() != "323" {
				t.Fatal("checkpoint altered financial results")
			}
		})
	}
}
func TestCheckpointSemanticCorruptionEvenWithRecomputedHashIsRejected(t *testing.T) {
	d := newDatabase(t, true)
	a := seedCheckpoints(t, d.s)
	read, err := d.s.RecoverySnapshot(ctx, "demo")
	must(t, err)
	cp := read.Checkpoints[len(read.Checkpoints)-1]
	cp.Trades[0].State.BuyQuantity = "999"
	cp.Digest, _, err = pnl.CheckpointDigest(cp)
	must(t, err)
	state, err := json.Marshal(cp)
	must(t, err)
	hash := checkpointHash("demo", read.Snapshot.Account.DataVersion, cp.Digest)
	_, err = d.s.db.Exec("UPDATE projection_checkpoints SET state=?,state_hash=? WHERE account_id='demo' AND as_of=?", state, hash, cp.AsOf)
	must(t, err)
	_, err = d.s.db.Exec("UPDATE accounts SET checkpoint_head_hash=? WHERE account_id='demo'", hash)
	must(t, err)
	r := requireRecovery(t, a, "2026-12-08T00:00:00Z", false)
	if len(r.Rejected) != 1 || r.Rejected[0].Reason != "reference_mismatch" {
		t.Fatal("semantic corruption escaped reference oracle", r)
	}
}
func TestCheckpointPublicationRollsBackWithInputsAndProjection(t *testing.T) {
	for _, fault := range []string{"DELETE FROM projection_checkpoints", "INSERT INTO projection_checkpoints", "UPDATE accounts SET checkpoint_count", "commit", "cancel"} {
		t.Run(fault, func(t *testing.T) {
			d := newDatabase(t, true)
			seedCheckpoints(t, d.s)
			before, err := d.s.RecoverySnapshot(ctx, "demo")
			must(t, err)
			c, cancel := context.WithCancel(ctx)
			defer cancel()
			observer := &observedConnector{beforeExec: func(q string) error {
				if strings.HasPrefix(q, fault) || (fault == "UPDATE accounts SET checkpoint_count" && strings.HasPrefix(q, "UPDATE accounts SET data_version") && strings.Contains(q, "checkpoint_count=")) {
					return errors.New("checkpoint transaction interruption")
				}
				if fault == "cancel" && strings.HasPrefix(q, "INSERT INTO projection_checkpoints") {
					cancel()
					return context.Canceled
				}
				return nil
			}}
			if fault == "commit" {
				observer.beforeCommit = func() error { return errors.New("interrupted commit") }
			}
			s := observedStore(t, d, observer)
			a := rulesApp(t, s, multiRules(t))
			_, err = a.ImportEvents(c, "demo", []pnl.Event{inflow("append-checkpoint", 80)})
			if err == nil {
				t.Fatal("fault hidden")
			}
			after, err := d.s.RecoverySnapshot(ctx, "demo")
			must(t, err)
			if !reflect.DeepEqual(before, after) {
				t.Fatal("input/projection/checkpoint/version publication split")
			}
		})
	}
}
func TestCheckpointRecoveryRejectsDamagedInputsAndWrongAccountRules(t *testing.T) {
	d := newDatabase(t, true)
	a := seedCheckpoints(t, d.s)
	changed := multiRules(t)
	changed.PriceMaxAgeSeconds++
	if _, err := rulesApp(t, d.s, changed).VerifyRecovery(ctx, "demo"); err == nil {
		t.Fatal("same-version rule drift accepted")
	}
	_, err := d.s.db.Exec("UPDATE events SET content_hash=REPEAT('x',32) WHERE account_id='demo' LIMIT 1")
	must(t, err)
	if _, err := a.VerifyRecovery(ctx, "demo"); err == nil {
		t.Fatal("full fallback masked damaged authority")
	}
}
func TestCheckpointRecoveryBypassesDamagedDerivedRowsAndDefaultHasPoints(t *testing.T) {
	d := newDatabase(t, true)
	a := seedCheckpoints(t, d.s)
	_, err := d.s.db.Exec("UPDATE trade_pnl SET state=JSON_SET(state,'$.cum_fee_value_usdt','999') WHERE account_id='demo' LIMIT 1")
	must(t, err)
	if _, err := d.s.Snapshot(ctx, "demo"); err == nil {
		t.Fatal("fixture not damaged")
	}
	requireRecovery(t, a, "2026-12-09T00:00:00Z", false)
	_, err = a.RebuildProjection(ctx, "demo")
	must(t, err)
	must(t, a.Ready(ctx))
	m1 := newDatabase(t, true)
	old := seed(t, m1.s)
	r := requireRecovery(t, old, "2026-12-09T00:00:00Z", false)
	read, err := m1.s.RecoverySnapshot(ctx, "demo")
	must(t, err)
	if len(read.Checkpoints) == 0 || !r.Verified {
		t.Fatal("default single quote lacks current checkpoints")
	}

}
func TestCheckpointMigrationUpgradeEmptyAndDirty(t *testing.T) {
	t.Run("upgrade", func(t *testing.T) {
		d := newDatabase(t, true)
		a := seedCheckpoints(t, d.s)
		before, err := d.s.Snapshot(ctx, "demo")
		must(t, err)
		dropAppendMigration(t, d)
		_, err = d.s.db.Exec("DROP TABLE projection_checkpoints")
		must(t, err)
		_, err = d.s.db.Exec("ALTER TABLE accounts DROP COLUMN checkpoint_count,DROP COLUMN checkpoint_head_hash")
		must(t, err)
		_, err = d.s.db.Exec("DELETE FROM schema_migrations WHERE version>=3")
		must(t, err)
		if d.s.Check(ctx) == nil {
			t.Fatal("unmigrated storage accepted")
		}
		must(t, d.s.Migrate(ctx))
		must(t, d.s.Migrate(ctx))
		if _, err := d.s.Snapshot(ctx, "demo"); err == nil {
			t.Fatal("legacy publication served after DDL alone")
		}
		read, err := d.s.RecoverySnapshot(ctx, "demo")
		must(t, err)
		if !reflect.DeepEqual(before.Account, read.Snapshot.Account) || !reflect.DeepEqual(before.Events, read.Snapshot.Events) || !reflect.DeepEqual(before.Prices, read.Snapshot.Prices) {
			t.Fatal("migration rewrote authoritative inputs")
		}
		requireRecovery(t, a, "", true)
		_, err = a.RebuildProjection(ctx, "demo")
		must(t, err)
		requireRecovery(t, a, "2026-12-09T00:00:00Z", false)
	})
	t.Run("failed_ddl", func(t *testing.T) {
		d := newDatabase(t, true)
		_, err := d.s.db.Exec("DELETE FROM schema_migrations WHERE version>=3")
		must(t, err)
		if d.s.Migrate(ctx) == nil {
			t.Fatal("preexisting unversioned checkpoint schema adopted")
		}
		var dirty bool
		must(t, d.s.db.QueryRow("SELECT dirty FROM schema_migrations WHERE version=3").Scan(&dirty))
		if !dirty || d.s.Check(ctx) == nil || d.s.Migrate(ctx) == nil {
			t.Fatal("dirty migration silently resumed")
		}
	})
	for _, priceOnly := range []bool{false, true} {
		t.Run("empty_"+strconv.FormatBool(priceOnly), func(t *testing.T) {
			d := newDatabase(t, true)
			a := rulesApp(t, d.s, multiRules(t))
			_, _, err := a.CreateAccount(ctx, "demo", "empty")
			must(t, err)
			if priceOnly {
				_, err = a.ImportPrices(ctx, "demo", pricesG())
				must(t, err)
			}
			requireRecovery(t, a, "", true)
			read, err := d.s.RecoverySnapshot(ctx, "demo")
			must(t, err)
			if len(read.Checkpoints) != 0 {
				t.Fatal("empty history acquired checkpoint")
			}
		})
	}
}

func TestCheckpointHistoricalCorrectionsAndLostAcknowledgement(t *testing.T) {
	d := newDatabase(t, true)
	a := seedCheckpoints(t, d.s)
	before, err := d.s.RecoverySnapshot(ctx, "demo")
	must(t, err)
	_, err = a.ImportPrices(ctx, "demo", []pnl.Price{{Asset: "BTC", ObservedAt: at("2026-12-08T11:00:00Z"), Revision: 2, Value: ptr("21000")}})
	must(t, err)
	_, err = a.ImportEvents(ctx, "demo", []pnl.Event{{ID: "btc-sell", Revision: 2, Type: pnl.Void}})
	must(t, err)
	requireRecovery(t, a, "2026-12-09T00:00:00Z", false)
	after, err := d.s.RecoverySnapshot(ctx, "demo")
	must(t, err)
	if after.Snapshot.Account.DataVersion != 4 || before.Checkpoints[len(before.Checkpoints)-1].InputDigest == after.Checkpoints[len(after.Checkpoints)-1].InputDigest || !reflect.DeepEqual(before.Checkpoints[0], after.Checkpoints[0]) || after.Checkpoints[2].EffectiveEvents != 6 {
		t.Fatal("history correction/VOID retained stale coverage")
	}
	event := inflow("lost-checkpoint-ack", 90)
	observer := &observedConnector{afterCommit: func() error { return errors.New("lost acknowledgement") }}
	ambiguous := rulesApp(t, observedStore(t, d, observer), multiRules(t))
	if _, err := ambiguous.ImportEvents(ctx, "demo", []pnl.Event{event}); err == nil {
		t.Fatal("commit ambiguity hidden")
	}
	committed, err := d.s.RecoverySnapshot(ctx, "demo")
	must(t, err)
	result, err := a.ImportEvents(ctx, "demo", []pnl.Event{event})
	must(t, err)
	retried, err := d.s.RecoverySnapshot(ctx, "demo")
	must(t, err)
	if result.Duplicates != 1 || result.Added != 0 || result.DataVersion != 5 || !reflect.DeepEqual(committed, retried) {
		t.Fatal("retry republished checkpoint or advanced version")
	}
	requireRecovery(t, a, "2026-12-09T00:00:00Z", false)
}

func TestCheckpointEnvelopeRejectsForeignAccount(t *testing.T) {
	d := newDatabase(t, true)
	a := seedCheckpoints(t, d.s)
	_, _, err := a.CreateAccount(ctx, "other", "other")
	must(t, err)
	_, err = a.ImportEvents(ctx, "other", []pnl.Event{inflow("other-funding", 70)})
	must(t, err)
	// Even a payload with an intact checksum cannot carry another account's
	// SQL envelope. It must never be returned as a trusted recovery candidate.
	_, err = d.s.db.Exec(`UPDATE projection_checkpoints target JOIN projection_checkpoints source ON source.account_id='other' AND source.as_of=target.as_of SET target.state=source.state,target.state_hash=source.state_hash,target.previous_hash=source.previous_hash WHERE target.account_id='demo' AND target.as_of='2026-12-09'`)
	must(t, err)
	requireRecovery(t, a, "2026-12-08T00:00:00Z", false)
}

func TestCheckpointFullPrecisionSurvivesSQLAndContinuation(t *testing.T) {
	d := newDatabase(t, true)
	seedCheckpoints(t, d.s)
	rules := multiRules(t)
	rules.Version = "checkpoint-precision"
	rules.TradeAllocation.WeightsByBase["ETH"] = map[string]int64{"ETH-BTC": 1, "ETH-USDT": 2}
	a := rulesApp(t, d.s, rules)
	_, err := a.RebuildProjection(ctx, "demo")
	must(t, err)
	_, err = a.ImportEvents(ctx, "demo", []pnl.Event{{ID: "precision-flow", Revision: 1, Type: pnl.TransferIn, OccurredAt: at("2026-12-07T23:59:00Z"), Sequence: 99, Transfer: &pnl.Holding{Asset: "ETH", Quantity: dec("0.00000003"), BasisMode: pnl.Provided, TotalCost: ptr("1")}}})
	must(t, err)
	read, err := d.s.RecoverySnapshot(ctx, "demo")
	must(t, err)
	exact := false
	for _, cp := range read.Checkpoints {
		for _, tr := range cp.Trades {
			if len(tr.State.AllocatedFlows.InValue) > 70 {
				exact = true
			}
		}
	}
	if !exact {
		t.Fatal("fixture did not exercise 80-digit state")
	}
	requireRecovery(t, a, "2026-12-09T00:00:00Z", false)
	_, err = d.s.db.Exec("DELETE FROM projection_checkpoints WHERE account_id='demo' AND as_of='2026-12-09'")
	must(t, err)
	requireRecovery(t, a, "2026-12-08T00:00:00Z", false)
}

func TestCheckpointRecoveryUsesOneConsistentReadAcrossPublication(t *testing.T) {
	d := newDatabase(t, true)
	a := seedCheckpoints(t, d.s)
	reached, release := make(chan struct{}), make(chan struct{})
	observer := &observedConnector{afterQuery: func(c context.Context, q string) error {
		if strings.HasPrefix(q, "SELECT "+accountColumns+",") {
			close(reached)
			select {
			case <-release:
				return nil
			case <-c.Done():
				return c.Err()
			}
		}
		return nil
	}}
	reader := rulesApp(t, observedStore(t, d, observer), multiRules(t))
	type outcome struct {
		result portfolio.RecoveryResult
		err    error
	}
	done := make(chan outcome, 1)
	go func() { r, err := reader.VerifyRecovery(ctx, "demo"); done <- outcome{r, err} }()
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
		t.Fatal("recovery read barrier not reached")
	}
	_, err := a.ImportEvents(ctx, "demo", []pnl.Event{inflow("concurrent-checkpoint", 91)})
	must(t, err)
	close(release)
	select {
	case got := <-done:
		must(t, got.err)
		if !got.result.Verified || got.result.FullReplay || got.result.DataVersion != 2 {
			t.Fatal("mixed snapshot/version/checkpoint", got.result)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("recovery did not finish")
	}
	current := requireRecovery(t, a, "2026-12-09T00:00:00Z", false)
	if current.DataVersion != 3 {
		t.Fatal("new publication lost")
	}
}
