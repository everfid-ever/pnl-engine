package conf

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
)

func TestV2RulesParsingAndStartupGate(t *testing.T) {
	b, err := os.ReadFile("../../testdata/rules/v2.json")
	if err != nil {
		t.Fatal(err)
	}
	r, err := ParseRules(b)
	if err != nil {
		t.Fatal(err)
	}
	if r.TradeAllocation.Policy != pnl.FixedWeightV1 {
		t.Fatal("allocation policy lost")
	}
	// Also reject integer-like exponents/fractions and nested duplicate keys at the raw JSON boundary.
	for _, bad := range []string{
		strings.Replace(string(b), `"ETH-USDT": 3`, `"ETH-USDT": 3.0`, 1),
		strings.Replace(string(b), `"ETH-USDT": 3`, `"ETH-USDT": 3e0`, 1),
		strings.Replace(string(b), `"ETH-USDT": 3`, `"ETH-USDT": 3, "ETH-USDT": 3`, 1),
		strings.Replace(string(b), `"policy":`, `"POLICY":`, 1),
		strings.Replace(string(b), `"trade_allocation":`, `"TRADE_ALLOCATION":`, 1),
		strings.Replace(string(b), `"weights_by_base":`, `"weights_by_base": null, "unused":`, 1),
		strings.Replace(string(b), `"ETH-USDT": 3`, `"ETH-USDT": "3"`, 1),
		strings.Replace(string(b), `"ETH-USDT": 3`, `"ETH-USDT": 9223372036854775808`, 1),
		strings.Replace(string(b), `"ETH-USDT": 3`, `"ETH-USDT": null`, 1),
		strings.Replace(string(b), `"ETH": {`, `"ETH": {}, "ETH": {`, 1),
	} {
		if bad == string(b) {
			t.Fatal("invalid JSON mutation did not apply")
		}
		if _, err := ParseRules([]byte(bad)); err == nil {
			t.Fatalf("bad rules accepted: %s", bad)
		}
	}
	file := filepath.Join(t.TempDir(), "v2.json")
	if err = os.WriteFile(file, b, 0600); err != nil {
		t.Fatal(err)
	}
	_, err = Load(func(k string) string {
		return map[string]string{"PNL_RULES_FILE": file, "PNL_MYSQL_DSN": "private-dsn", "PNL_OPERATOR_TOKEN": "private-operator-token-0123456789abcdef"}[k]
	})
	if err == nil || !strings.Contains(err.Error(), "not enabled") || strings.Contains(err.Error(), "private") {
		t.Fatal("v2 startup gate missing or disclosed secrets", err)
	}
	legacy, err := os.ReadFile("../../config/rules.json")
	if err != nil {
		t.Fatal(err)
	}
	old, err := ParseRules(legacy)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(old)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "trade_allocation") {
		t.Fatal("legacy serialization changed")
	}
}
