//go:build integration

package mysql

import (
	"strings"
	"testing"
)

func TestM1RejectsV2StateContract(t *testing.T) {
	for _, c := range []struct{ name, table, mutation string }{
		{"asset_schema2", "asset_pnl", "'$.state_schema_version', 2"},
		{"trade_schema2", "trade_pnl", "'$.state_schema_version', 2"},
		{"asset_digest_on_v1", "asset_pnl", "'$.rules_digest', 'not-a-legacy-field'"},
		{"trade_digest_on_v1", "trade_pnl", "'$.rules_digest', 'not-a-legacy-field'"},
		{"trade_policy_on_v1", "trade_pnl", "'$.allocation_policy', 'FIXED_WEIGHT_V1'"},
		{"trade_flows_on_v1", "trade_pnl", "'$.allocated_flows', JSON_OBJECT('cum_in_base_amount','1','cum_in_value_usdt','100','cum_out_base_amount','0','cum_out_value_usdt','0')"},
	} {
		t.Run(c.name, func(t *testing.T) {
			d := newDatabase(t, true)
			seed(t, d.s)
			_, err := d.s.db.ExecContext(ctx, "UPDATE "+c.table+" SET state=JSON_SET(state,"+c.mutation+") WHERE account_id='demo'")
			must(t, err)
			if _, err = d.s.Snapshot(ctx, "demo"); err == nil || !strings.Contains(err.Error(), strings.TrimSuffix(c.table, "_pnl")+" state metadata") {
				t.Fatal("M1 accepted unsupported state")
			}
		})
	}
}
