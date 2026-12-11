package portfolio

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
)

type maintenanceMemory struct{ *memory }

func (m maintenanceMemory) RebuildProjection(ctx context.Context, id, rules string, fn func(Snapshot) (pnl.Projection, error)) (WriteResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	state := m.states[id]
	if state == nil {
		return WriteResult{}, ErrNotFound
	}
	p, err := fn(copySnapshot(state.snapshot))
	if err != nil {
		return WriteResult{}, err
	}
	state.projection = p
	state.snapshot.Projection = ProjectionHeader{From: p.From, Through: p.Through, SchemaVersion: p.SchemaVersion}
	state.snapshot.Account.ProjectedVersion = state.snapshot.Account.DataVersion
	state.snapshot.Account.RulesVersion = rules
	state.snapshot.Account.RulesDigest = p.RulesDigest
	return WriteResult{DataVersion: state.snapshot.Account.DataVersion, RulesVersion: rules}, nil
}
func TestMaintenanceIsExplicitAndPreservesInputVersion(t *testing.T) {
	s, m := newService(t, DefaultLimits())
	loadG(t, s)
	if _, err := s.RebuildProjection(context.Background(), "demo"); err == nil {
		t.Fatal("unsupported maintenance silently succeeded")
	}
	before := copySnapshot(m.states["demo"].snapshot)
	m.states["demo"].snapshot.Account.RulesVersion = "old-rules"
	m.states["demo"].snapshot.Account.ProjectedVersion = 0
	count := 0
	maintainer, err := New(maintenanceMemory{m}, pnl.DefaultRules(), DefaultLimits(), func() time.Time { count++; return fixedNow() })
	if err != nil {
		t.Fatal(err)
	}
	r, err := maintainer.RebuildProjection(context.Background(), "demo")
	if err != nil {
		t.Fatal(err)
	}
	if r.DataVersion != 2 || r.Added != 0 || count != 1 {
		t.Fatal(r, count)
	}
	after := m.states["demo"].snapshot
	if !reflect.DeepEqual(before.Events, after.Events) || !reflect.DeepEqual(before.Prices, after.Prices) || !reflect.DeepEqual(before.Account, after.Account) {
		t.Fatal("maintenance changed immutable data/version")
	}
	if !VerifyInputHashes(after) {
		t.Fatal("stored normalized inputs failed their hashes")
	}
	corrupt := copySnapshot(after)
	corrupt.Events[0].Event.Opening[0].Quantity = dec("999")
	if VerifyInputHashes(corrupt) {
		t.Fatal("tampered input hash accepted")
	}
}
