package dto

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

type Limits struct {
	Accounts                 int
	EventsPerBatch           int
	PricesPerBatch           int
	EventRecordsPerAccount   int
	PriceRecordsPerAccount   int
	ProjectionRowsPerAccount int
}
