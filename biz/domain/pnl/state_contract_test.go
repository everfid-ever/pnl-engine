package pnl

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestStateContractAndDefaultProjection(t *testing.T) {
	b, err := os.ReadFile("../../../testdata/contract/p081-state.json")
	if err != nil {
		t.Fatal(err)
	}
	var expected map[string]json.RawMessage
	if err = json.Unmarshal(b, &expected); err != nil {
		t.Fatal(err)
	}
	var asset AssetState
	var trade TradeState
	if err = json.Unmarshal(expected["asset"], &asset); err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(expected["trade"], &trade); err != nil {
		t.Fatal(err)
	}
	for name, value := range map[string]any{"asset": asset, "trade": trade} {
		actual, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		var got, want any
		if json.Unmarshal(actual, &got) != nil || json.Unmarshal(expected[name], &want) != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("state contract %s differs: %s", name, actual)
		}
	}
	full := "0." + strings.Repeat("3", 80)
	trade.AllocatedFlows.InValue = full
	roundtrip, err := json.Marshal(trade)
	if err != nil {
		t.Fatal(err)
	}
	var decoded TradeState
	if json.Unmarshal(roundtrip, &decoded) != nil || decoded.AllocatedFlows.InValue != full {
		t.Fatal("state precision was displayed/rounded")
	}
	engine, err := New(DefaultRules())
	if err != nil {
		t.Fatal(err)
	}
	p, err := engine.Project([]Event{cash("2026-12-08T09:00:00Z", "101")}, nil, stamp("2026-12-09T12:00:00Z"), 1000)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range p.Assets {
		b, _ := json.Marshal(row.State)
		if row.State.SchemaVersion != 2 || !strings.Contains(string(b), "rules_digest") {
			t.Fatal("default asset state must use current schema")
		}
	}
	for _, row := range p.Trades {
		b, _ := json.Marshal(row.State)
		if row.State.SchemaVersion != 2 || !strings.Contains(string(b), "rules_digest") || !strings.Contains(string(b), "allocated_flows") || !strings.Contains(string(b), "allocation_policy") {
			t.Fatal("default trade state must use current schema")
		}
	}
}
