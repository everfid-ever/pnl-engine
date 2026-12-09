package pnl

import (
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
type Rules struct {
	Version                 string                 `json:"rules_version"`
	Assets                  map[string]AssetRules  `json:"assets"`
	Symbols                 map[string]SymbolRules `json:"symbols"`
	PriceMaxAgeSeconds      int64                  `json:"price_max_age_seconds"`
	DailyPriceMaxAgeSeconds int64                  `json:"daily_price_max_age_seconds"`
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

func New(r Rules) (*Engine, error) {
	if r.Version == "" || len(r.Version) > 64 || len(r.Assets) == 0 || len(r.Assets) > 100 ||
		r.PriceMaxAgeSeconds <= 0 || r.DailyPriceMaxAgeSeconds <= 0 ||
		r.PriceMaxAgeSeconds > (1<<63-1)/int64(time.Second) || r.DailyPriceMaxAgeSeconds > (1<<63-1)/int64(time.Second) {
		return nil, fmt.Errorf("invalid calculation rules")
	}
	copy := r
	copy.Assets = make(map[string]AssetRules)
	copy.Symbols = make(map[string]SymbolRules)
	e := &Engine{rules: copy, symbolByBase: make(map[string]string)}
	for name, a := range r.Assets {
		if !assetSyntax.MatchString(name) || a.QuantityScale > 18 {
			return nil, fmt.Errorf("invalid asset %s", name)
		}
		e.rules.Assets[name] = a
		e.assets = append(e.assets, name)
	}
	if _, ok := r.Assets["USDT"]; !ok {
		return nil, fmt.Errorf("USDT must be configured")
	}
	if _, ok := r.Assets["BTC"]; !ok {
		return nil, fmt.Errorf("BTC must be configured for the benchmark")
	}
	for name, s := range r.Symbols {
		_, baseOK := r.Assets[s.Base]
		_, quoteOK := r.Assets[s.Quote]
		if !baseOK || !quoteOK || s.Base == "USDT" || s.Quote != "USDT" || name != s.Base+"-"+s.Quote || s.PriceScale > 18 || s.SettlementScale > 18 {
			return nil, fmt.Errorf("M0 supports configured BASE-USDT only: %s", name)
		}
		if _, ok := e.symbolByBase[s.Base]; ok {
			return nil, fmt.Errorf("ambiguous base allocation: %s", s.Base)
		}
		e.rules.Symbols[name] = s
		e.symbolByBase[s.Base] = name
	}
	for asset := range e.rules.Assets {
		if asset != "USDT" && e.symbolByBase[asset] == "" {
			return nil, fmt.Errorf("M0 requires a BASE-USDT symbol for %s", asset)
		}
	}
	sort.Strings(e.assets)
	return e, nil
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
