package dto

import "time"

type Issue struct {
	Asset  string    `json:"asset"`
	At     time.Time `json:"at"`
	Reason string    `json:"reason"`
}

type Position struct {
	Asset    string     `json:"asset"`
	Quantity Decimal    `json:"quantity"`
	Value    *Decimal   `json:"market_value_usdt"`
	Mark     *Decimal   `json:"mark_price_usdt"`
	MarkAt   *time.Time `json:"mark_at"`
	Status   string     `json:"valuation_status"`
}

type Valuation struct {
	At     time.Time  `json:"at"`
	Equity *Decimal   `json:"equity_usdt"`
	Items  []Position `json:"items"`
	Issues []Issue    `json:"issues"`
}

type DailyPoint struct {
	Date           string   `json:"date"`
	Opening        *Decimal `json:"opening_value_usdt"`
	Closing        *Decimal `json:"closing_value_usdt"`
	In             Decimal  `json:"external_in_usdt"`
	Out            Decimal  `json:"external_out_usdt"`
	PNL            *Decimal `json:"pnl_usdt"`
	Rate           *Decimal `json:"daily_pnl_rate"`
	CumulativeRate *Decimal `json:"cumulative_pnl_rate"`
	Issues         []Issue  `json:"issues"`
}

type Summary struct {
	From           string   `json:"from_date"`
	To             string   `json:"to_date"`
	Opening        *Decimal `json:"start_equity_usdt"`
	Closing        *Decimal `json:"end_equity_usdt"`
	In             Decimal  `json:"external_in_usdt"`
	Out            Decimal  `json:"external_out_usdt"`
	PNL            *Decimal `json:"pnl_usdt"`
	CumulativeRate *Decimal `json:"cumulative_pnl_rate"`
	RateMethod     string   `json:"rate_method"`
	Issues         []Issue  `json:"issues"`
}

type TradePNL struct {
	Asset         string             `json:"asset"`
	Symbol        string             `json:"symbol"`
	BuyQuantity   Decimal            `json:"total_buy_base_amount"`
	BuyValue      *Decimal           `json:"total_buy_value_usdt"`
	SellQuantity  Decimal            `json:"total_sell_base_amount"`
	SellValue     Decimal            `json:"total_sell_value_usdt"`
	AverageBuy    *Decimal           `json:"average_buy_price_usdt"`
	AverageSell   *Decimal           `json:"average_sell_price_usdt"`
	Matched       Decimal            `json:"matched_base_amount"`
	Holding       Decimal            `json:"holding_base_amount"`
	Fees          map[string]Decimal `json:"fee_by_asset"`
	FeeValue      Decimal            `json:"total_fee_value_usdt"`
	PTFeeValue    Decimal            `json:"pt_fee_value_usdt"`
	ClosingPNL    *Decimal           `json:"closing_pnl_usdt"`
	UnrealizedPNL *Decimal           `json:"unrealized_pnl_usdt"`
	TotalPNL      *Decimal           `json:"total_pnl_usdt"`
	ROI           *Decimal           `json:"roi"`
	DilutedCost   *Decimal           `json:"diluted_cost_usdt"`
	LastPrice     *Decimal           `json:"last_price_usdt"`
	Issues        []Issue            `json:"issues"`
}

type TradeTotals struct {
	BuyValue      *Decimal `json:"total_buy_value_usdt"`
	SellValue     Decimal  `json:"total_sell_value_usdt"`
	FeeValue      Decimal  `json:"total_fee_value_usdt"`
	PTFeeValue    Decimal  `json:"pt_fee_value_usdt"`
	ClosingPNL    *Decimal `json:"closing_pnl_usdt"`
	UnrealizedPNL *Decimal `json:"unrealized_pnl_usdt"`
	TotalPNL      *Decimal `json:"total_pnl_usdt"`
	ROI           *Decimal `json:"roi"`
}

type Allocation struct {
	Asset string   `json:"asset"`
	Value *Decimal `json:"market_value_usdt"`
	Ratio *Decimal `json:"ratio"`
}

type Benchmark struct {
	StartPrice *Decimal `json:"start_price_usdt"`
	EndPrice   *Decimal `json:"end_price_usdt"`
	Rate       *Decimal `json:"btc_return_rate"`
	Issues     []Issue  `json:"issues"`
}

type Report struct {
	RulesVersion string    `json:"rules_version"`
	AssetBasis   string    `json:"asset_metric_basis"`
	TradeBasis   string    `json:"trade_metric_basis"`
	Positions    Valuation `json:"positions"`
	Summary      `json:"summary"`
	Daily        []DailyPoint            `json:"daily"`
	AssetDaily   map[string][]DailyPoint `json:"asset_daily"`
	Trades       []TradePNL              `json:"trades"`
	TradeTotals  `json:"trade_totals"`
	Allocation   []Allocation `json:"allocation"`
	BTC          Benchmark    `json:"btc_benchmark"`
}
