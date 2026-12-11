package pnl

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"time"
)

type AssetRules struct {
	QuantityScale uint32 `json:"quantity_scale"`
}
type SymbolRules struct {
	Base            string `json:"base"`
	Quote           string `json:"quote"`
	PriceScale      uint32 `json:"price_scale"`
	SettlementScale uint32 `json:"settlement_scale"`
}

const FixedWeightV1 = "FIXED_WEIGHT_V1"

// TradeAllocation is a versioned statistical policy, not a wallet balance split.
type TradeAllocation struct {
	Policy        string                      `json:"policy"`
	WeightsByBase map[string]map[string]int64 `json:"weights_by_base"`
}

type Rules struct {
	Version                 string                 `json:"rules_version"`
	Assets                  map[string]AssetRules  `json:"assets"`
	Symbols                 map[string]SymbolRules `json:"symbols"`
	PriceMaxAgeSeconds      int64                  `json:"price_max_age_seconds"`
	DailyPriceMaxAgeSeconds int64                  `json:"daily_price_max_age_seconds"`
	TradeAllocation         *TradeAllocation       `json:"trade_allocation,omitempty"`
}

func DefaultRules() Rules {
	return Rules{Version: "zeng-pnl-v1", Assets: map[string]AssetRules{"USDT": {18}, "BTC": {8}, "ETH": {8}},
		Symbols:            map[string]SymbolRules{"BTC-USDT": {"BTC", "USDT", 8, 8}, "ETH-USDT": {"ETH", "USDT", 8, 8}},
		PriceMaxAgeSeconds: 300, DailyPriceMaxAgeSeconds: 900}
}

type Engine struct {
	rules        Rules
	assets       []string
	symbolByBase map[string]string
}

var assetSyntax = regexp.MustCompile(`^[A-Z][A-Z0-9]{0,15}$`)
var eventSyntax = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,95}$`)

// ErrRulesNotImplemented protects production workflows until v2 persistence is ready.
var ErrRulesNotImplemented = errors.New("multi-quote persistence is not enabled")

func New(r Rules) (*Engine, error) {
	if err := ValidateRules(r); err != nil {
		return nil, err
	}
	if r.TradeAllocation != nil {
		return nil, ErrRulesNotImplemented
	}
	return newEngine(r), nil
}

// NewReference enables full offline calculation without enabling persisted v2
// projections. Production construction keeps using New until schema2 is ready.
func NewReference(r Rules) (*Engine, error) {
	normalized, err := NormalizedRules(r)
	if err != nil {
		return nil, err
	}
	return newEngine(normalized), nil
}

func newEngine(r Rules) *Engine {
	e := &Engine{rules: CloneRules(r), symbolByBase: make(map[string]string)}
	for asset := range r.Assets {
		e.assets = append(e.assets, asset)
	}
	for name, symbol := range r.Symbols {
		e.symbolByBase[symbol.Base] = name
	}
	sort.Strings(e.assets)
	return e
}

// ValidateRules validates both the executable legacy rules and the v2 contract.
// Validation does not imply that the calculator can execute the policy.
func ValidateRules(r Rules) error {
	if r.Version == "" || len(r.Version) > 64 || len(r.Assets) == 0 || len(r.Assets) > 100 ||
		r.PriceMaxAgeSeconds <= 0 || r.DailyPriceMaxAgeSeconds <= 0 ||
		r.PriceMaxAgeSeconds > (1<<63-1)/int64(time.Second) || r.DailyPriceMaxAgeSeconds > (1<<63-1)/int64(time.Second) {
		return fmt.Errorf("invalid calculation rules")
	}
	for name, a := range r.Assets {
		if !assetSyntax.MatchString(name) || a.QuantityScale > 18 {
			return fmt.Errorf("invalid asset %s", name)
		}
	}
	if _, ok := r.Assets["USDT"]; !ok {
		return fmt.Errorf("USDT must be configured")
	}
	if _, ok := r.Assets["BTC"]; !ok {
		return fmt.Errorf("BTC must be configured for the benchmark")
	}
	groups := make(map[string]map[string]bool)
	for name, symbol := range r.Symbols {
		_, baseOK := r.Assets[symbol.Base]
		_, quoteOK := r.Assets[symbol.Quote]
		if !baseOK || !quoteOK || symbol.Base == "USDT" || symbol.Base == symbol.Quote || name != symbol.Base+"-"+symbol.Quote || symbol.PriceScale > 18 || symbol.SettlementScale > 18 {
			return fmt.Errorf("invalid symbol %s", name)
		}
		if groups[symbol.Base] == nil {
			groups[symbol.Base] = make(map[string]bool)
		}
		groups[symbol.Base][name] = true
	}
	if r.TradeAllocation == nil {
		if r.Version == "zeng-pnl-v2" {
			return fmt.Errorf("v2 requires trade_allocation")
		}
		for name, symbol := range r.Symbols {
			if symbol.Quote != "USDT" {
				return fmt.Errorf("M1 supports BASE-USDT only: %s", name)
			}
		}
		for asset := range r.Assets {
			if asset != "USDT" && len(groups[asset]) != 1 {
				return fmt.Errorf("M1 requires one BASE-USDT symbol for %s", asset)
			}
		}
		return nil
	}
	if r.Version == "zeng-pnl-v1" {
		return fmt.Errorf("trade_allocation requires a new rules_version")
	}
	policy := r.TradeAllocation
	if policy.Policy != FixedWeightV1 {
		return fmt.Errorf("invalid allocation policy")
	}
	for base, weights := range policy.WeightsByBase {
		symbols, ok := groups[base]
		if !ok || len(weights) != len(symbols) {
			return fmt.Errorf("invalid allocation symbols for %s", base)
		}
		positive := false
		for symbol, weight := range weights {
			if !symbols[symbol] || weight < 0 || weight > 1000000000 {
				return fmt.Errorf("invalid allocation weight for %s", symbol)
			}
			positive = positive || weight > 0
		}
		if !positive {
			return fmt.Errorf("allocation weights must include a positive value for %s", base)
		}
	}
	for base, symbols := range groups {
		if len(symbols) > 1 {
			if _, ok := policy.WeightsByBase[base]; !ok {
				return fmt.Errorf("allocation weights required for %s", base)
			}
		}
	}
	return nil
}

// CloneRules transfers ownership of all mutable maps, including nested weights.
func CloneRules(r Rules) Rules {
	c := r
	c.Assets = make(map[string]AssetRules, len(r.Assets))
	c.Symbols = make(map[string]SymbolRules, len(r.Symbols))
	for k, v := range r.Assets {
		c.Assets[k] = v
	}
	for k, v := range r.Symbols {
		c.Symbols[k] = v
	}
	if r.TradeAllocation != nil {
		c.TradeAllocation = &TradeAllocation{Policy: r.TradeAllocation.Policy, WeightsByBase: make(map[string]map[string]int64, len(r.TradeAllocation.WeightsByBase))}
		for base, weights := range r.TradeAllocation.WeightsByBase {
			copy := make(map[string]int64, len(weights))
			for symbol, weight := range weights {
				copy[symbol] = weight
			}
			c.TradeAllocation.WeightsByBase[base] = copy
		}
	}
	return c
}

// NormalizedRules expands the unique-symbol default without mutating input.
func NormalizedRules(r Rules) (Rules, error) {
	if err := ValidateRules(r); err != nil {
		return Rules{}, err
	}
	c := CloneRules(r)
	if c.TradeAllocation != nil {
		for symbol, rule := range c.Symbols {
			if _, ok := c.TradeAllocation.WeightsByBase[rule.Base]; !ok {
				c.TradeAllocation.WeightsByBase[rule.Base] = map[string]int64{symbol: 1}
			}
		}
	}
	return c, nil
}

func validTime(t, now time.Time) bool {
	_, offset := t.Zone()
	return t.Year() >= 1000 && t.Year() <= 9999 && offset == 0 && t.Nanosecond()%1000 == 0 && !t.After(now)
}
func day(t time.Time) time.Time { return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC) }
func (e *Engine) age(daily bool) time.Duration {
	if daily {
		return time.Duration(e.rules.DailyPriceMaxAgeSeconds) * time.Second
	}
	return time.Duration(e.rules.PriceMaxAgeSeconds) * time.Second
}
