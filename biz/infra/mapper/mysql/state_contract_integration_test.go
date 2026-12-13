//go:build integration

package mysql

import (
	"strings"
	"testing"
)

func TestDefaultRejectsUnsupportedStateContract(t *testing.T) {
	for _, c := range []struct{ name, table, mutation string }{
		{"asset_schema1", "asset_pnl", "'$.state_schema_version', 1"},
		{"trade_schema1", "trade_pnl", "'$.state_schema_version', 1"},
		{"asset_wrong_digest", "asset_pnl", "'$.rules_digest', 'invalid-digest'"},
		{"trade_wrong_digest", "trade_pnl", "'$.rules_digest', 'invalid-digest'"},
		{"trade_wrong_policy", "trade_pnl", "'$.allocation_policy', 'UNKNOWN'"},
		{"trade_altered_flows", "trade_pnl", "'$.allocated_flows', JSON_OBJECT('cum_in_base_amount','1','cum_in_value_usdt','100','cum_out_base_amount','0','cum_out_value_usdt','0')"},
	} {
		t.Run(c.name, func(t *testing.T) {
			d := newDatabase(t, true)
			seed(t, d.s)
			_, err := d.s.db.ExecContext(ctx, "UPDATE "+c.table+" SET state=JSON_SET(state,"+c.mutation+") WHERE account_id='demo'")
			must(t, err)
			if _, err = d.s.Snapshot(ctx, "demo"); err == nil || !strings.Contains(err.Error(), strings.TrimSuffix(c.table, "_pnl")+" ") {
				t.Fatal("default accepted unsupported or damaged state")
			}
		})
	}
}
