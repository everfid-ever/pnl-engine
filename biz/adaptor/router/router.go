package router

type Definition struct{ Pattern, Action string }

func Definitions() []Definition {
	return []Definition{{"POST /api/v1/accounts", "createAccount"}, {"GET /api/v1/accounts", "accounts"}, {"GET /api/v1/config", "config"}, {"POST /api/v1/accounts/{id}/events", "importEvents"}, {"GET /api/v1/accounts/{id}/events", "events"}, {"POST /api/v1/accounts/{id}/prices", "importPrices"}, {"GET /api/v1/accounts/{id}/positions", "positions"}, {"GET /api/v1/accounts/{id}/summary", "summary"}, {"GET /api/v1/accounts/{id}/daily", "daily"}, {"GET /api/v1/accounts/{id}/trade-pnl", "trades"}, {"GET /api/v1/accounts/{id}/allocation", "allocation"}, {"GET /api/v1/accounts/{id}/benchmark/btc", "benchmark"}, {"GET /api/v1/stream", "stream"}, {"/", "notFound"}}
}
