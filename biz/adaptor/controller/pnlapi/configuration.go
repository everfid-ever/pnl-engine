package pnlapi

import (
	"net/http"
	"sort"

	"github.com/everfid-ever/pnl-engine/biz/application/dto"
)

func (a *API) config(_ http.ResponseWriter, r *http.Request) (reply, error) {
	if _, err := parameters(r, ""); err != nil {
		return reply{}, err
	}
	rules, limits := a.service.Configuration()
	type asset struct {
		Asset string `json:"asset"`
		Scale uint32 `json:"quantity_scale"`
	}
	type symbol struct {
		Symbol string `json:"symbol"`
		dto.SymbolRules
	}
	assets := []asset{}
	symbols := []symbol{}
	for name, cfg := range rules.Assets {
		assets = append(assets, asset{name, cfg.QuantityScale})
	}
	for name, cfg := range rules.Symbols {
		symbols = append(symbols, symbol{name, cfg})
	}
	sort.Slice(assets, func(i, j int) bool { return assets[i].Asset < assets[j].Asset })
	sort.Slice(symbols, func(i, j int) bool { return symbols[i].Symbol < symbols[j].Symbol })
	return reply{data: map[string]any{"stage": "M1_P07", "capabilities": map[string]any{"rest_operations": 14, "csv": true, "web": false, "multi_quote": false, "incremental": false, "kafka": false, "websocket": false, "redis": false, "clickhouse": false}, "valuation_asset": "USDT", "rules_version": rules.Version, "rate_method": "ZENG_DAILY_LINKED", "assets": assets, "symbols": symbols, "price_max_age_seconds": rules.PriceMaxAgeSeconds, "daily_price_max_age_seconds": rules.DailyPriceMaxAgeSeconds, "limits": map[string]any{"accounts": limits.Accounts, "assets": 100, "events_per_batch": limits.EventsPerBatch, "prices_per_batch": limits.PricesPerBatch, "body_bytes": BodyBytes, "event_records_per_account": limits.EventRecordsPerAccount, "price_records_per_account": limits.PriceRecordsPerAccount, "query_days": 366, "projection_rows_per_account": limits.ProjectionRowsPerAccount}}}, nil
}
