package pnl

import (
	"fmt"
	"regexp"
	"time"

	"github.com/everfid-ever/pnl-engine/types/enum"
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

const FixedWeightV1 = enum.FixedWeightV1

// TradeAllocation 是带版本的统计归因策略，不改变真实资产余额。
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
	return Rules{Version: "zeng-pnl-v3", Assets: map[string]AssetRules{"USDT": {18}, "BTC": {8}, "ETH": {8}},
		Symbols:            map[string]SymbolRules{"BTC-USDT": {"BTC", "USDT", 8, 8}, "ETH-USDT": {"ETH", "USDT", 8, 8}},
		PriceMaxAgeSeconds: 300, DailyPriceMaxAgeSeconds: 900, TradeAllocation: &TradeAllocation{Policy: FixedWeightV1, WeightsByBase: map[string]map[string]int64{}}}
}

var assetSyntax = regexp.MustCompile(`^[A-Z][A-Z0-9]{0,15}$`)

// ValidateRules 只校验当前固定权重规则，不执行外部读写。
func ValidateRules(r Rules) error {
	if r.Version == "" || len(r.Version) > 64 || len(r.Assets) == 0 || len(r.Assets) > 100 ||
		r.PriceMaxAgeSeconds <= 0 || r.DailyPriceMaxAgeSeconds <= 0 ||
		r.PriceMaxAgeSeconds > (1<<63-1)/int64(time.Second) || r.DailyPriceMaxAgeSeconds > (1<<63-1)/int64(time.Second) {
		return fmt.Errorf("invalid calculation rules")
	}
	// 资产名和数量精度必须有界；USDT 是估值单位，BTC 是基准资产，二者必须存在。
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
	// 币对名必须严格等于 Base-Quote，基础币不能是 USDT；同时按 base 分组，
	// 稍后校验多币对权重。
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
	// 分配策略必须显式声明；旧版 zeng-pnl-v1 不允许原地加入分配字段，
	// 必须使用新规则版本并显式重建派生数据。
	if r.TradeAllocation == nil {
		return fmt.Errorf("trade_allocation is required; use current rules and rebuild derived data")
	}

	if r.Version == "zeng-pnl-v1" {
		return fmt.Errorf("trade_allocation requires a new rules_version")
	}
	policy := r.TradeAllocation
	if policy.Policy != FixedWeightV1 {
		return fmt.Errorf("invalid allocation policy")
	}
	// 每个 base 的权重集合必须与该 base 的币对集合完全一致，
	// 权重有界且至少一个为正，否则分配无法守恒。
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
	// 同一 base 有多个币对时必须显式配置权重；单币对在 NormalizedRules 中补 1。
	for base, symbols := range groups {
		if len(symbols) > 1 {
			if _, ok := policy.WeightsByBase[base]; !ok {
				return fmt.Errorf("allocation weights required for %s", base)
			}
		}
	}
	return nil
}

// CloneRules 深拷贝全部可变映射，包括嵌套权重，避免配置别名修改影响计算。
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

// NormalizedRules 为唯一币对补权重 1，使单币与多币走同一计算路径；
// 返回深拷贝，不修改调用方传入的配置。
func NormalizedRules(r Rules) (Rules, error) {
	if err := ValidateRules(r); err != nil {
		return Rules{}, err
	}
	c := CloneRules(r)
	for symbol, rule := range c.Symbols {
		if _, ok := c.TradeAllocation.WeightsByBase[rule.Base]; !ok {
			c.TradeAllocation.WeightsByBase[rule.Base] = map[string]int64{symbol: 1}
		}
	}

	return c, nil
}
