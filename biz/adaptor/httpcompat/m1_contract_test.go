package httpcompat

import (
	"context"
	"errors"
	"testing"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
	"github.com/everfid-ever/pnl-engine/tests/testutil"
)

type contractStorage struct {
	*memory
	failWrites bool
}

func (m *contractStorage) Update(ctx context.Context, id string, fn func(portfolio.Snapshot) (portfolio.Change, error)) (portfolio.WriteResult, error) {
	m.mu.Lock()
	failed := m.failWrites
	m.mu.Unlock()
	if failed {
		return portfolio.WriteResult{}, errors.New("SECRET_CONTRACT_STORAGE_FAILURE")
	}
	return m.memory.Update(ctx, id, fn)
}
func TestM1APIContracts(t *testing.T) {
	testutil.RunM1APIContracts(t, "../../../testdata/contract/m1", testToken, "memory+TCP", func(t *testing.T) testutil.M1Fixture {
		m := &contractStorage{memory: newMemory()}
		d, err := portfolio.New(m, pnl.DefaultRules(), portfolio.DefaultLimits(), fixedNow)
		if err != nil {
			t.Fatal(err)
		}
		a, err := newTestAPI(d, nil)
		if err != nil {
			t.Fatal(err)
		}
		return testutil.M1Fixture{Handler: a, MakeUnavailable: func() error {
			m.mu.Lock()
			defer m.mu.Unlock()
			m.checkErr = errors.New("fixture dependency unavailable")
			return nil
		}, MakeWriteFail: func() error {
			m.mu.Lock()
			defer m.mu.Unlock()
			m.failWrites = true
			return nil
		}}
	})
}
