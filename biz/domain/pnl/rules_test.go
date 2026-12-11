package pnl

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
)

func contractRules(t *testing.T) Rules {
	t.Helper()
	b, err := os.ReadFile("../../../testdata/rules/v2.json")
	if err != nil {
		t.Fatal(err)
	}
	var r Rules
	if err = json.Unmarshal(b, &r); err != nil {
		t.Fatal(err)
	}
	return r
}
func TestAllocationRulesValidationAndExecutionGate(t *testing.T) {
	original := contractRules(t)
	if err := ValidateRules(original); err != nil {
		t.Fatal(err)
	}
	if _, err := New(original); !errors.Is(err, ErrRulesNotImplemented) {
		t.Fatalf("v2 accidentally executable: %v", err)
	}
	cases := []struct {
		name   string
		change func(*Rules)
	}{
		{"legacy_version", func(r *Rules) { r.Version = "zeng-pnl-v1" }},
		{"missing_policy", func(r *Rules) { r.TradeAllocation.Policy = "" }},
		{"unknown_policy", func(r *Rules) { r.TradeAllocation.Policy = "BY_VOLUME" }},
		{"missing_weights", func(r *Rules) { delete(r.TradeAllocation.WeightsByBase, "ETH") }},
		{"missing_symbol", func(r *Rules) { delete(r.TradeAllocation.WeightsByBase["ETH"], "ETH-BTC") }},
		{"unknown_symbol", func(r *Rules) {
			delete(r.TradeAllocation.WeightsByBase["ETH"], "ETH-BTC")
			r.TradeAllocation.WeightsByBase["ETH"]["ETH-DOGE"] = 1
		}},
		{"wrong_base", func(r *Rules) { r.TradeAllocation.WeightsByBase["BNB"] = map[string]int64{"ETH-BTC": 1} }},
		{"negative", func(r *Rules) { r.TradeAllocation.WeightsByBase["ETH"]["ETH-BTC"] = -1 }},
		{"too_large", func(r *Rules) { r.TradeAllocation.WeightsByBase["ETH"]["ETH-BTC"] = 1000000001 }},
		{"all_zero", func(r *Rules) { r.TradeAllocation.WeightsByBase["ETH"] = map[string]int64{"ETH-BTC": 0, "ETH-USDT": 0} }},
		{"unconfigured_quote", func(r *Rules) { delete(r.Assets, "BTC") }},
		{"self_pair", func(r *Rules) { r.Symbols["ETH-ETH"] = SymbolRules{Base: "ETH", Quote: "ETH"} }},
		{"usdt_base", func(r *Rules) { r.Symbols["USDT-BTC"] = SymbolRules{Base: "USDT", Quote: "BTC"} }},
		{"bad_symbol_name", func(r *Rules) { r.Symbols["ethbtc"] = SymbolRules{Base: "ETH", Quote: "BTC"} }},
		{"precision", func(r *Rules) { r.Assets["ETH"] = AssetRules{19} }},
		{"bad_age", func(r *Rules) { r.PriceMaxAgeSeconds = 0 }},
		{"duration_overflow", func(r *Rules) { r.DailyPriceMaxAgeSeconds = 1<<63 - 1 }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := CloneRules(original)
			c.change(&r)
			if ValidateRules(r) == nil {
				t.Fatal("invalid rules accepted")
			}
		})
	}
	r := CloneRules(original)
	r.TradeAllocation.WeightsByBase["ETH"]["ETH-BTC"] = 0
	if err := ValidateRules(r); err != nil {
		t.Fatal("zero weight should be valid alongside positive weight", err)
	}
	if _, err := New(r); !errors.Is(err, ErrRulesNotImplemented) {
		t.Fatal("zero allocation bypassed gate", err)
	}
	r = CloneRules(original)
	r.TradeAllocation.WeightsByBase["ETH"] = map[string]int64{"ETH-USDT": 1000000000, "ETH-BTC": 0}
	if err := ValidateRules(r); err != nil {
		t.Fatal("maximum valid weight rejected", err)
	}
	legacy := DefaultRules()
	legacy.Version = "zeng-pnl-v2"
	if ValidateRules(legacy) == nil {
		t.Fatal("reserved v2 version lacks its policy")
	}
	if _, err := New(DefaultRules()); err != nil {
		t.Fatal(err)
	}
	legacy = DefaultRules()
	legacy.Version = "custom-legacy-version"
	if _, err := New(legacy); err != nil {
		t.Fatal("legacy custom version compatibility", err)
	}
}
func TestRulesDigestAndIdentity(t *testing.T) {
	r := contractRules(t)
	digest, err := RulesDigest(r)
	if err != nil {
		t.Fatal(err)
	}
	expected, err := os.ReadFile("../../../testdata/rules/v2.sha256")
	if err != nil {
		t.Fatal(err)
	}
	if digest != strings.TrimSpace(string(expected)) {
		t.Fatalf("digest changed: %s", digest)
	}
	// The independent byte fixture pins format and all canonical fields, not only hash length.
	normalized, err := NormalizedRules(r)
	if err != nil {
		t.Fatal(err)
	}
	bytes, err := json.Marshal(struct {
		Format string `json:"format"`
		Rules  Rules  `json:"rules"`
	}{"pnl-rules-v1", normalized})
	if err != nil {
		t.Fatal(err)
	}
	canonical, err := os.ReadFile("../../../testdata/rules/v2-canonical.json")
	if err != nil {
		t.Fatal(err)
	}
	if string(bytes) != strings.TrimSpace(string(canonical)) {
		t.Fatalf("canonical bytes differ:\n%s", bytes)
	}
	if err := CheckRulesIdentity(r, r.Version, digest); err != nil {
		t.Fatal(err)
	}
	mutations := []func(*Rules){
		func(r *Rules) { r.TradeAllocation.WeightsByBase["ETH"]["ETH-USDT"] = 4 },
		func(r *Rules) { r.PriceMaxAgeSeconds++ }, func(r *Rules) { r.DailyPriceMaxAgeSeconds++ },
		func(r *Rules) { r.Assets["BNB"] = AssetRules{7} },
		func(r *Rules) { s := r.Symbols["ETH-BTC"]; s.SettlementScale = 7; r.Symbols["ETH-BTC"] = s },
		func(r *Rules) { r.Version = "zeng-pnl-v3" },
	}
	for i, change := range mutations {
		next := CloneRules(r)
		change(&next)
		if CheckRulesIdentity(next, r.Version, digest) == nil {
			t.Fatalf("identity mismatch accepted %d", i)
		}
	}
	for _, bad := range []string{"", strings.Repeat("0", 64), strings.ToUpper(digest)} {
		if CheckRulesIdentity(r, r.Version, bad) == nil {
			t.Fatal("invalid stored identity accepted")
		}
	}
	explicit := CloneRules(r)
	explicit.TradeAllocation.WeightsByBase["BTC"] = map[string]int64{"BTC-USDT": 1}
	d, err := RulesDigest(explicit)
	if err != nil || d != digest {
		t.Fatal("implicit default is not normalized", d, err)
	}
	reordered := CloneRules(r)
	reordered.TradeAllocation.WeightsByBase["ETH"] = map[string]int64{"ETH-BTC": 1, "ETH-USDT": 3}
	d, err = RulesDigest(reordered)
	if err != nil || d != digest {
		t.Fatal("map order affected identity")
	}
}
func TestRulesOwnershipAndNormalization(t *testing.T) {
	r := contractRules(t)
	before, err := RulesDigest(r)
	if err != nil {
		t.Fatal(err)
	}
	normalized, err := NormalizedRules(r)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := r.TradeAllocation.WeightsByBase["BTC"]; ok {
		t.Fatal("normalization mutated caller")
	}
	normalized.TradeAllocation.WeightsByBase["ETH"]["ETH-BTC"] = 9
	normalized.TradeAllocation.Policy = "CHANGED"
	delete(normalized.Assets, "BNB")
	delete(normalized.Symbols, "ETH-BTC")
	after, err := RulesDigest(r)
	if err != nil || before != after {
		t.Fatal("nested rule aliasing", err)
	}
	clone := CloneRules(r)
	clone.TradeAllocation.WeightsByBase["ETH"]["ETH-USDT"] = 0
	after, err = RulesDigest(r)
	if err != nil || before != after {
		t.Fatal("cloned weights alias caller", err)
	}
}
