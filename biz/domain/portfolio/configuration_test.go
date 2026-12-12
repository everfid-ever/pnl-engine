package portfolio

import (
	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
	"testing"
)

func TestIncrementalCapabilityDoesNotAdvertiseFullReplayOnlyStorage(t *testing.T) {
	rules := pnl.DefaultRules()
	rules.Version = "audit-v2"
	rules.TradeAllocation = &pnl.TradeAllocation{Policy: pnl.FixedWeightV1, WeightsByBase: map[string]map[string]int64{"BTC": {"BTC-USDT": 1}, "ETH": {"ETH-USDT": 1}}}
	domain, err := New(newMemory(), rules, DefaultLimits(), fixedNow)
	if err != nil {
		t.Fatal(err)
	}
	if domain.SupportsIncremental() {
		t.Fatal("full replay-only memory repository advertised incremental")
	}
	legacy, err := New(newMemory(), pnl.DefaultRules(), DefaultLimits(), fixedNow)
	if err != nil {
		t.Fatal(err)
	}
	if legacy.SupportsIncremental() {
		t.Fatal("M1 capability changed")
	}
}
