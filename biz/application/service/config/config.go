package config

import (
	"context"
	"sort"

	"github.com/google/wire"

	"github.com/everfid-ever/pnl-engine/biz/application/dto/base"
	api "github.com/everfid-ever/pnl-engine/biz/application/dto/config"
	"github.com/everfid-ever/pnl-engine/biz/application/internal"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
)

const bodyBytes int64 = 2 << 20

type IConfigService interface {
	GetConfig(context.Context, *api.GetConfigReq) (*api.GetConfigResp, error)
	Ready(context.Context) error
}

// ConfigService 对外发布当前规则身份、能力边界和硬限制；
// 能力字段必须反映真实实现，不能用开发阶段标签冒充运行能力。
type ConfigService struct{ PortfolioDomain portfolio.IPortfolioDomain }

var _ IConfigService = (*ConfigService)(nil)
var ConfigServiceSet = wire.NewSet(wire.Struct(new(ConfigService), "*"), wire.Bind(new(IConfigService), new(*ConfigService)))

func (s *ConfigService) GetConfig(ctx context.Context, req *api.GetConfigReq) (*api.GetConfigResp, error) {
	if _, err := internal.Parameters(req, ""); err != nil {
		return nil, err
	}
	rules, limits := s.PortfolioDomain.Configuration()
	// 规则映射转列表后必须显式排序，保证同一配置每次返回相同顺序。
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
			Capabilities:   &api.Capabilities{RestOperations: 14, Csv: true, MultiQuote: true, Incremental: s.PortfolioDomain.SupportsIncremental()},
			ValuationAsset: "USDT", RulesVersion: rules.Version, RateMethod: "ZENG_DAILY_LINKED",
			Assets: assets, Symbols: symbols, PriceMaxAgeSeconds: rules.PriceMaxAgeSeconds,
			DailyPriceMaxAgeSeconds: rules.DailyPriceMaxAgeSeconds,
			Limits: &api.Limits{
				Accounts: int32(limits.Accounts), Assets: 100,
				EventsPerBatch: int32(limits.EventsPerBatch), PricesPerBatch: int32(limits.PricesPerBatch),
				BodyBytes: int32(bodyBytes), EventRecordsPerAccount: int32(limits.EventRecordsPerAccount),
				PriceRecordsPerAccount: int32(limits.PriceRecordsPerAccount), QueryDays: 366,
				ProjectionRowsPerAccount: int32(limits.ProjectionRowsPerAccount),
			},
		},
		Meta: &base.Meta{},
	}

	// 摘要基于规范化后的规则计算；客户端可用 digest 固定本次计算身份，
	// 避免同版本号但内容不同的规则被误认为等价。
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

	return resp, nil
}

func (s *ConfigService) Ready(ctx context.Context) error { return s.PortfolioDomain.Ready(ctx) }
