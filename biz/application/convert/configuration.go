package convert

import (
	"github.com/everfid-ever/pnl-engine/biz/application/dto"
	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
)

func (m *mapper) fromAssetRules(v pnl.AssetRules) dto.AssetRules {
	var r dto.AssetRules
	r.QuantityScale = v.QuantityScale
	return r
}

func (m *mapper) toAssetRules(v dto.AssetRules) pnl.AssetRules {
	var r pnl.AssetRules
	r.QuantityScale = v.QuantityScale
	return r
}

func (m *mapper) fromSymbolRules(v pnl.SymbolRules) dto.SymbolRules {
	var r dto.SymbolRules
	r.Base = v.Base
	r.Quote = v.Quote
	r.PriceScale = v.PriceScale
	r.SettlementScale = v.SettlementScale
	return r
}

func (m *mapper) toSymbolRules(v dto.SymbolRules) pnl.SymbolRules {
	var r pnl.SymbolRules
	r.Base = v.Base
	r.Quote = v.Quote
	r.PriceScale = v.PriceScale
	r.SettlementScale = v.SettlementScale
	return r
}

func FromRules(v pnl.Rules) (dto.Rules, error) {
	m := new(mapper)
	r := m.fromRules(v)
	return r, m.err
}

func (m *mapper) fromRules(v pnl.Rules) dto.Rules {
	var r dto.Rules
	r.Version = v.Version
	if v.Assets != nil {
		r.Assets = make(map[string]dto.AssetRules, len(v.Assets))
		for k103, item103 := range v.Assets {
			var v103 dto.AssetRules
			v103 = m.fromAssetRules(item103)
			r.Assets[k103] = v103
		}
	}
	if v.Symbols != nil {
		r.Symbols = make(map[string]dto.SymbolRules, len(v.Symbols))
		for k104, item104 := range v.Symbols {
			var v104 dto.SymbolRules
			v104 = m.fromSymbolRules(item104)
			r.Symbols[k104] = v104
		}
	}
	r.PriceMaxAgeSeconds = v.PriceMaxAgeSeconds
	r.DailyPriceMaxAgeSeconds = v.DailyPriceMaxAgeSeconds
	return r
}

func ToRules(v dto.Rules) (pnl.Rules, error) { m := new(mapper); r := m.toRules(v); return r, m.err }

func (m *mapper) toRules(v dto.Rules) pnl.Rules {
	var r pnl.Rules
	r.Version = v.Version
	if v.Assets != nil {
		r.Assets = make(map[string]pnl.AssetRules, len(v.Assets))
		for k105, item105 := range v.Assets {
			var v105 pnl.AssetRules
			v105 = m.toAssetRules(item105)
			r.Assets[k105] = v105
		}
	}
	if v.Symbols != nil {
		r.Symbols = make(map[string]pnl.SymbolRules, len(v.Symbols))
		for k106, item106 := range v.Symbols {
			var v106 pnl.SymbolRules
			v106 = m.toSymbolRules(item106)
			r.Symbols[k106] = v106
		}
	}
	r.PriceMaxAgeSeconds = v.PriceMaxAgeSeconds
	r.DailyPriceMaxAgeSeconds = v.DailyPriceMaxAgeSeconds
	return r
}

func FromLimits(v portfolio.Limits) (dto.Limits, error) {
	m := new(mapper)
	r := m.fromLimits(v)
	return r, m.err
}

func (m *mapper) fromLimits(v portfolio.Limits) dto.Limits {
	var r dto.Limits
	r.Accounts = v.Accounts
	r.EventsPerBatch = v.EventsPerBatch
	r.PricesPerBatch = v.PricesPerBatch
	r.EventRecordsPerAccount = v.EventRecordsPerAccount
	r.PriceRecordsPerAccount = v.PriceRecordsPerAccount
	r.ProjectionRowsPerAccount = v.ProjectionRowsPerAccount
	return r
}
