// Package pnl 实现确定性的现货盈亏计算，不读取外部时钟或执行外部读写。
package pnl

import (
	"time"

	"github.com/everfid-ever/pnl-engine/types/enum"
)

type Error struct{ Reason, EventID, Field string }

func (e *Error) Error() string               { return e.Reason + ": " + e.EventID + " " + e.Field }
func invalid(reason, id, field string) error { return &Error{reason, id, field} }

type Basis = enum.Basis

const (
	Provided     = enum.Provided
	RebaseAtMark = enum.RebaseAtMark
)

type EventType = enum.EventType

const (
	Opening     = enum.Opening
	TransferIn  = enum.TransferIn
	TransferOut = enum.TransferOut
	TradeEvent  = enum.TradeEvent
	Void        = enum.Void
)

type Holding struct {
	Asset     string   `json:"asset"`
	Quantity  Decimal  `json:"quantity"`
	BasisMode Basis    `json:"basis_mode"`
	TotalCost *Decimal `json:"total_cost_usdt,omitempty"`
}
type Trade struct {
	Symbol      string  `json:"symbol"`
	Side        string  `json:"side"`
	Quantity    Decimal `json:"quantity"`
	Price       Decimal `json:"price"`
	QuoteAmount Decimal `json:"quote_amount"`
	FeeAsset    string  `json:"fee_asset"`
	FeeAmount   Decimal `json:"fee_amount"`
	FeeCategory string  `json:"fee_category"`
}
type Event struct {
	ID         string
	Revision   uint32
	Type       EventType
	OccurredAt time.Time
	Sequence   uint64
	Opening    []Holding
	Transfer   *Holding
	Trade      *Trade
}
type Price struct {
	Asset      string
	ObservedAt time.Time
	Revision   uint32
	Voided     bool
	Value      *Decimal
}
type Input struct {
	Now, From, To, At time.Time
	Events            []Event
	Prices            []Price
}
type Issue struct {
	Asset  string    `json:"asset"`
	At     time.Time `json:"at"`
	Reason string    `json:"reason"`
}

// Position 表示真实资产持仓，Quantity 已包含实际费用扣减；与交易统计持有量分开。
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

// RawQuote 仅包含实际成交的原始计价币数量，不包含分配的期初或充提。
type RawQuote struct {
	Asset      string  `json:"asset"`
	BuyAmount  Decimal `json:"buy_amount"`
	SellAmount Decimal `json:"sell_amount"`
}

// BaseMarketValues 保存独立的基础币市场估值诊断，与计价币换算成交价值分开。
type BaseMarketValues struct {
	BuyValue  *Decimal `json:"buy_value_usdt"`
	SellValue *Decimal `json:"sell_value_usdt"`
	Issues    []Issue  `json:"issues"`
}

// TradePNL 是周期聚合的交易统计，包含归属于本桶的期初与充提。
// Holding 用于均价/未实现盈亏公式，不能当作真实余额或替代资产视图。
type TradePNL struct {
	RawQuote         *RawQuote          `json:"raw_quote,omitempty"`
	BaseMarketValues *BaseMarketValues  `json:"base_market_values,omitempty"`
	Asset            string             `json:"asset"`
	Symbol           string             `json:"symbol"`
	BuyQuantity      Decimal            `json:"total_buy_base_amount"`
	BuyValue         *Decimal           `json:"total_buy_value_usdt"`
	SellQuantity     Decimal            `json:"total_sell_base_amount"`
	SellValue        Decimal            `json:"total_sell_value_usdt"`
	AverageBuy       *Decimal           `json:"average_buy_price_usdt"`
	AverageSell      *Decimal           `json:"average_sell_price_usdt"`
	Matched          Decimal            `json:"matched_base_amount"`
	Holding          Decimal            `json:"holding_base_amount"`
	Fees             map[string]Decimal `json:"fee_by_asset"`
	FeeValue         Decimal            `json:"total_fee_value_usdt"`
	PTFeeValue       Decimal            `json:"pt_fee_value_usdt"`
	ClosingPNL       *Decimal           `json:"closing_pnl_usdt"`
	UnrealizedPNL    *Decimal           `json:"unrealized_pnl_usdt"`
	TotalPNL         *Decimal           `json:"total_pnl_usdt"`
	ROI              *Decimal           `json:"roi"`
	DilutedCost      *Decimal           `json:"diluted_cost_usdt"`
	LastPrice        *Decimal           `json:"last_price_usdt"`
	Issues           []Issue            `json:"issues"`
}
type TradeTotals struct {
	BaseMarketValues *BaseMarketValues `json:"base_market_values,omitempty"`
	BuyValue         *Decimal          `json:"total_buy_value_usdt"`
	SellValue        Decimal           `json:"total_sell_value_usdt"`
	FeeValue         Decimal           `json:"total_fee_value_usdt"`
	PTFeeValue       Decimal           `json:"pt_fee_value_usdt"`
	ClosingPNL       *Decimal          `json:"closing_pnl_usdt"`
	UnrealizedPNL    *Decimal          `json:"unrealized_pnl_usdt"`
	TotalPNL         *Decimal          `json:"total_pnl_usdt"`
	ROI              *Decimal          `json:"roi"`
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
	RulesDigest      string                  `json:"rules_digest,omitempty"`
	AllocationPolicy string                  `json:"allocation_policy,omitempty"`
	ValueBasis       string                  `json:"value_basis,omitempty"`
	AssetTrades      []TradePNL              `json:"asset_trades,omitempty"`
	RulesVersion     string                  `json:"rules_version"`
	AssetBasis       string                  `json:"asset_metric_basis"`
	TradeBasis       string                  `json:"trade_metric_basis"`
	Positions        Valuation               `json:"positions"`
	Summary          Summary                 `json:"summary"`
	Daily            []DailyPoint            `json:"daily"`
	AssetDaily       map[string][]DailyPoint `json:"asset_daily"`
	Trades           []TradePNL              `json:"trades"`
	TradeTotals      TradeTotals             `json:"trade_totals"`
	Allocation       []Allocation            `json:"allocation"`
	BTC              Benchmark               `json:"btc_benchmark"`
}
