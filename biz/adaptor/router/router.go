package router

type Definition struct{ Pattern, Action string }

// Definitions is the HTTP business/use-case manifest for diagnostics and contract checks.
// Runtime business routes are generated from idl/api.thrift in pnl_api.Register.
func Definitions() []Definition {
	return []Definition{
		{"POST /account/create", "createAccount"},
		{"GET /account/list", "accounts"},
		{"GET /config/get", "config"},
		{"POST /event/import", "importEvents"},
		{"GET /event/list", "events"},
		{"POST /valuation_price/import", "importPrices"},
		{"GET /analysis/balances", "positions"},
		{"GET /analysis/asset_summary", "summary"},
		{"GET /analysis/asset_daily", "daily"},
		{"GET /analysis/trade_pnl", "trades"},
		{"GET /analysis/asset_allocation", "allocation"},
		{"GET /analysis/btc_benchmark", "benchmark"},
		{"GET /notification/stream", "stream"},
		{"/", "notFound"},
	}
}
