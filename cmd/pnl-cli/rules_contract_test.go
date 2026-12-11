package main

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestV2ReplayUsesReferenceCalculator(t *testing.T) {
	var out, stderr bytes.Buffer
	err := run([]string{"replay", "--input", "../../testdata/multi-quote/input.json", "--rules", "../../testdata/rules/v2.json", "--expect", "../../testdata/multi-quote/expected.json"}, &out, &stderr)
	if err != nil {
		t.Fatal(err, stderr.String())
	}
	var report map[string]any
	if err = json.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if report["rules_version"] != "zeng-pnl-v2" || report["allocation_policy"] != "FIXED_WEIGHT_V1" || len(report["asset_trades"].([]any)) != 2 {
		t.Fatal("reference calculator was not used")
	}
	if stderr.String() != "verified expected fields\n" {
		t.Fatal(stderr.String())
	}
}
