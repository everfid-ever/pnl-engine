package portfolio

import (
	"context"
	"fmt"
	"reflect"
	"sync"
	"sync/atomic"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
)

// Contract test double only. Its mutex does not prove SQL locks or isolation.
type memory struct {
	mu            sync.Mutex
	states        map[string]*memoryAccount
	reads         atomic.Int64
	failCommit    error
	beforeCommit  func()
	afterSnapshot func()
	retryCallback bool
}
type memoryAccount struct {
	snapshot   Snapshot
	projection pnl.Projection
}

func newMemory() *memory { return &memory{states: make(map[string]*memoryAccount)} }

func copyEvent(e pnl.Event) pnl.Event {
	e.Opening = append([]pnl.Holding{}, e.Opening...)
	for i := range e.Opening {
		if e.Opening[i].TotalCost != nil {
			d := *e.Opening[i].TotalCost
			e.Opening[i].TotalCost = &d
		}
	}
	if e.Transfer != nil {
		h := *e.Transfer
		if h.TotalCost != nil {
			d := *h.TotalCost
			h.TotalCost = &d
		}
		e.Transfer = &h
	}
	if e.Trade != nil {
		t := *e.Trade
		e.Trade = &t
	}
	return e
}
func copySnapshot(s Snapshot) Snapshot {
	s.Events = append([]EventRecord{}, s.Events...)
	for i := range s.Events {
		s.Events[i].Event = copyEvent(s.Events[i].Event)
	}
	s.Prices = append([]PriceRecord{}, s.Prices...)
	for i := range s.Prices {
		p := s.Prices[i].Price
		if p.Value != nil {
			d := *p.Value
			p.Value = &d
		}
		s.Prices[i].Price = p
	}
	if s.Projection.From != nil {
		t := *s.Projection.From
		s.Projection.From = &t
	}
	return s
}
func (m *memory) CreateAccount(ctx context.Context, a Account, limit int) (Account, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return Account{}, false, err
	}
	if old, ok := m.states[a.ID]; ok {
		if old.snapshot.Account.Name != a.Name {
			return Account{}, false, ErrAccountExists
		}
		return old.snapshot.Account, false, nil
	}
	if len(m.states) >= limit {
		return Account{}, false, ErrAccountLimit
	}
	m.states[a.ID] = &memoryAccount{snapshot: Snapshot{Account: a}}
	return a, true, nil
}
func (m *memory) ListAccounts(ctx context.Context) ([]Account, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	result := []Account{}
	for _, s := range m.states {
		result = append(result, s.snapshot.Account)
	}
	return result, nil
}
func (m *memory) Snapshot(ctx context.Context, id string) (Snapshot, error) {
	m.reads.Add(1)
	m.mu.Lock()
	if err := ctx.Err(); err != nil {
		m.mu.Unlock()
		return Snapshot{}, err
	}
	state, ok := m.states[id]
	if !ok {
		m.mu.Unlock()
		return Snapshot{}, ErrNotFound
	}
	snapshot := copySnapshot(state.snapshot)
	hook := m.afterSnapshot
	m.afterSnapshot = nil
	m.mu.Unlock()
	if hook != nil {
		hook()
	}
	return snapshot, nil
}
func (m *memory) Update(ctx context.Context, id string, fn func(Snapshot) (Change, error)) (WriteResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return WriteResult{}, err
	}
	state, ok := m.states[id]
	if !ok {
		return WriteResult{}, ErrNotFound
	}
	invoke := func() (Change, error) {
		snapshot := copySnapshot(state.snapshot)
		before := copySnapshot(snapshot)
		change, err := fn(snapshot)
		if !reflect.DeepEqual(snapshot, before) {
			return Change{}, fmt.Errorf("callback modified snapshot")
		}
		return change, err
	}
	change, err := invoke()
	if err != nil {
		return WriteResult{}, err
	}
	if m.retryCallback {
		change, err = invoke()
		if err != nil {
			return WriteResult{}, err
		}
	}
	if m.beforeCommit != nil {
		m.beforeCommit()
	}
	if err := ctx.Err(); err != nil {
		return WriteResult{}, err
	}
	if m.failCommit != nil {
		err := m.failCommit
		m.failCommit = nil
		return WriteResult{}, err
	}
	added := len(change.Events) + len(change.Prices)
	if added == 0 {
		if change.ReplaceProjection || change.TargetVersion != state.snapshot.Account.DataVersion {
			return WriteResult{}, fmt.Errorf("invalid no-op change")
		}
		return WriteResult{Duplicates: change.Duplicates, DataVersion: state.snapshot.Account.DataVersion, RulesVersion: state.snapshot.Account.RulesVersion}, nil
	}
	if !change.ReplaceProjection || change.TargetVersion != state.snapshot.Account.DataVersion+1 {
		return WriteResult{}, fmt.Errorf("invalid version/replacement")
	}
	for _, e := range change.Events {
		if e.DataVersion != change.TargetVersion || e.CreatedAt.IsZero() {
			return WriteResult{}, fmt.Errorf("unstamped event")
		}
	}
	for _, p := range change.Prices {
		if p.DataVersion != change.TargetVersion || p.CreatedAt.IsZero() {
			return WriteResult{}, fmt.Errorf("unstamped price")
		}
	}
	state.snapshot.Events = append(state.snapshot.Events, change.Events...)
	state.snapshot.Prices = append(state.snapshot.Prices, change.Prices...)
	state.snapshot.Account.DataVersion = change.TargetVersion
	state.snapshot.Account.ProjectedVersion = change.TargetVersion
	state.snapshot.Account.RulesVersion = change.RulesVersion
	state.snapshot.Account.RulesDigest = change.Projection.RulesDigest
	state.projection = change.Projection
	state.snapshot.Projection = ProjectionHeader{From: change.Projection.From, Through: change.Projection.Through, SchemaVersion: change.Projection.SchemaVersion}
	return WriteResult{Added: added, Duplicates: change.Duplicates, DataVersion: change.TargetVersion, RulesVersion: change.RulesVersion}, nil
}
