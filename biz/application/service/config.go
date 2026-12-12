package service

import (
	"context"
	"sort"

	"github.com/google/wire"

	"github.com/everfid-ever/pnl-engine/biz/application/dto/base"
	api "github.com/everfid-ever/pnl-engine/biz/application/dto/config"
	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
)

type IConfigService interface {
	GetConfig(context.Context, *api.GetConfigReq) (*api.GetConfigResp, error)
	Ready(context.Context) error
}
type ConfigService struct{ PortfolioDomain portfolio.IPortfolioDomain }

var _ IConfigService = (*ConfigService)(nil)
var ConfigServiceSet = wire.NewSet(wire.Struct(new(ConfigService), "*"), wire.Bind(new(IConfigService), new(*ConfigService)))

func (s *ConfigService) GetConfig(ctx context.Context, req *api.GetConfigReq) (*api.GetConfigResp, error) {
	if _, err := parameters(req, ""); err != nil {
		return nil, err
	}
	rules, limits := s.PortfolioDomain.Configuration()
	assets := make([]*api.AssetRule, 0, len(rules.Assets))
	symbols := make([]*api.SymbolRule, 0, len(rules.Symbols))
	for name, cfg := range rules.Assets {
		assets = append(assets, &api.AssetRule{Asset: name, QuantityScale: int64(cfg.QuantityScale)})
	}
	for name, cfg := range rules.Symbols {
		symbols = append(symbols, &api.SymbolRule{Symbol: name, Base: cfg.Base, Quote: cfg.Quote, PriceScale: int64(cfg.PriceScale), SettlementScale: int64(cfg.SettlementScale)})
	}
	sort.Slice(assets, func(i, j int) bool { return assets[i].Asset < assets[j].Asset })
	sort.Slice(symbols, func(i, j int) bool { return symbols[i].Symbol < symbols[j].Symbol })
	resp := &api.GetConfigResp{
		Data: &api.ConfigData{
			Stage: "M1_P07", Capabilities: &api.Capabilities{RestOperations: 14, Csv: true},
			ValuationAsset: "USDT", RulesVersion: rules.Version, RateMethod: "ZENG_DAILY_LINKED",
			Assets: assets, Symbols: symbols, PriceMaxAgeSeconds: rules.PriceMaxAgeSeconds,
			DailyPriceMaxAgeSeconds: rules.DailyPriceMaxAgeSeconds,
			Limits: &api.Limits{
				Accounts: int32(limits.Accounts), Assets: 100,
				EventsPerBatch: int32(limits.EventsPerBatch), PricesPerBatch: int32(limits.PricesPerBatch),
				BodyBytes: int32(BodyBytes), EventRecordsPerAccount: int32(limits.EventRecordsPerAccount),
				PriceRecordsPerAccount: int32(limits.PriceRecordsPerAccount), QueryDays: 366,
				ProjectionRowsPerAccount: int32(limits.ProjectionRowsPerAccount),
			},
		},
		Meta: &base.Meta{},
	}
	if rules.TradeAllocation != nil {
		resp.Data.Stage = "MULTI_QUOTE"
		resp.Data.Capabilities.MultiQuote = true
		resp.Data.Capabilities.Incremental = s.PortfolioDomain.SupportsIncremental()
		normalized, err := pnl.NormalizedRules(rules)
		if err != nil {
			return nil, err
		}
		digest, err := pnl.RulesDigest(normalized)
		if err != nil {
			return nil, err
		}
		resp.Data.RulesDigest = &digest
		resp.Data.TradeAllocation = &api.TradeAllocation{Policy: normalized.TradeAllocation.Policy, WeightsByBase: normalized.TradeAllocation.WeightsByBase}
	}
	return resp, nil
}

func (s *ConfigService) Ready(ctx context.Context) error { return s.PortfolioDomain.Ready(ctx) }
