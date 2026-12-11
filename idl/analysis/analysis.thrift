namespace go analysis

include "../base.thrift"

struct Issue {
    1: string asset (go.tag = 'json:"asset"'),
    2: string at (go.tag = 'json:"at"'),
    3: string reason (go.tag = 'json:"reason"'),
}

struct Position {
    1: string asset (go.tag = 'json:"asset"'),
    2: string quantity (go.tag = 'json:"quantity"'),
    3: optional string market_value_usdt (go.tag = 'json:"market_value_usdt"'),
    4: optional string mark_price_usdt (go.tag = 'json:"mark_price_usdt"'),
    5: optional string mark_at (go.tag = 'json:"mark_at"'),
    6: string valuation_status (go.tag = 'json:"valuation_status"'),
}

struct Valuation {
    1: string at (go.tag = 'json:"at"'),
    2: optional string equity_usdt (go.tag = 'json:"equity_usdt"'),
    3: list<Position> items (go.tag = 'json:"items"'),
    4: list<Issue> issues (go.tag = 'json:"issues"'),
}

struct DailyPoint {
    1: string date (go.tag = 'json:"date"'),
    2: optional string opening_value_usdt (go.tag = 'json:"opening_value_usdt"'),
    3: optional string closing_value_usdt (go.tag = 'json:"closing_value_usdt"'),
    4: string external_in_usdt (go.tag = 'json:"external_in_usdt"'),
    5: string external_out_usdt (go.tag = 'json:"external_out_usdt"'),
    6: optional string pnl_usdt (go.tag = 'json:"pnl_usdt"'),
    7: optional string daily_pnl_rate (go.tag = 'json:"daily_pnl_rate"'),
    8: optional string cumulative_pnl_rate (go.tag = 'json:"cumulative_pnl_rate"'),
    9: list<Issue> issues (go.tag = 'json:"issues"'),
}

struct Summary {
    1: string from_date (go.tag = 'json:"from_date"'),
    2: string to_date (go.tag = 'json:"to_date"'),
    3: optional string start_equity_usdt (go.tag = 'json:"start_equity_usdt"'),
    4: optional string end_equity_usdt (go.tag = 'json:"end_equity_usdt"'),
    5: string external_in_usdt (go.tag = 'json:"external_in_usdt"'),
    6: string external_out_usdt (go.tag = 'json:"external_out_usdt"'),
    7: optional string pnl_usdt (go.tag = 'json:"pnl_usdt"'),
    8: optional string cumulative_pnl_rate (go.tag = 'json:"cumulative_pnl_rate"'),
    9: string rate_method (go.tag = 'json:"rate_method"'),
    10: list<Issue> issues (go.tag = 'json:"issues"'),
}

// Raw execution quote amounts only; opening/transfers are not invented quote trades.
struct RawQuote {
    1: string asset (go.tag = 'json:"asset"'),
    2: string buy_amount (go.tag = 'json:"buy_amount"'),
    3: string sell_amount (go.tag = 'json:"sell_amount"'),
}

// Object absent in v1. In v2, nullable values preserve missing market observations.
struct BaseMarketValues {
    1: optional string buy_value_usdt (go.tag = 'json:"buy_value_usdt"'),
    2: optional string sell_value_usdt (go.tag = 'json:"sell_value_usdt"'),
    3: list<Issue> issues (go.tag = 'json:"issues"'),
}

struct TradePNL {
    1: optional string asset (go.tag = 'json:"asset"'),
    2: optional string symbol (go.tag = 'json:"symbol"'),
    3: string total_buy_base_amount (go.tag = 'json:"total_buy_base_amount"'),
    4: optional string total_buy_value_usdt (go.tag = 'json:"total_buy_value_usdt"'),
    5: string total_sell_base_amount (go.tag = 'json:"total_sell_base_amount"'),
    6: string total_sell_value_usdt (go.tag = 'json:"total_sell_value_usdt"'),
    7: optional string average_buy_price_usdt (go.tag = 'json:"average_buy_price_usdt"'),
    8: optional string average_sell_price_usdt (go.tag = 'json:"average_sell_price_usdt"'),
    9: string matched_base_amount (go.tag = 'json:"matched_base_amount"'),
    10: string holding_base_amount (go.tag = 'json:"holding_base_amount"'),
    11: map<string, string> fee_by_asset (go.tag = 'json:"fee_by_asset"'),
    12: string total_fee_value_usdt (go.tag = 'json:"total_fee_value_usdt"'),
    13: string pt_fee_value_usdt (go.tag = 'json:"pt_fee_value_usdt"'),
    14: optional string closing_pnl_usdt (go.tag = 'json:"closing_pnl_usdt"'),
    15: optional string unrealized_pnl_usdt (go.tag = 'json:"unrealized_pnl_usdt"'),
    16: optional string total_pnl_usdt (go.tag = 'json:"total_pnl_usdt"'),
    17: optional string roi (go.tag = 'json:"roi"'),
    18: optional string diluted_cost_usdt (go.tag = 'json:"diluted_cost_usdt"'),
    19: optional string last_price_usdt (go.tag = 'json:"last_price_usdt"'),
    20: list<Issue> issues (go.tag = 'json:"issues"'),
    21: optional RawQuote raw_quote (go.tag = 'json:"raw_quote,omitempty"'),
    22: optional BaseMarketValues base_market_values (go.tag = 'json:"base_market_values,omitempty"'),
}

struct TradeTotals {
    1: optional string total_buy_value_usdt (go.tag = 'json:"total_buy_value_usdt"'),
    2: string total_sell_value_usdt (go.tag = 'json:"total_sell_value_usdt"'),
    3: string total_fee_value_usdt (go.tag = 'json:"total_fee_value_usdt"'),
    4: string pt_fee_value_usdt (go.tag = 'json:"pt_fee_value_usdt"'),
    5: optional string closing_pnl_usdt (go.tag = 'json:"closing_pnl_usdt"'),
    6: optional string unrealized_pnl_usdt (go.tag = 'json:"unrealized_pnl_usdt"'),
    7: optional string total_pnl_usdt (go.tag = 'json:"total_pnl_usdt"'),
    8: optional string roi (go.tag = 'json:"roi"'),
    9: optional BaseMarketValues base_market_values (go.tag = 'json:"base_market_values,omitempty"'),
}

struct Allocation {
    1: string asset (go.tag = 'json:"asset"'),
    2: optional string market_value_usdt (go.tag = 'json:"market_value_usdt"'),
    3: optional string ratio (go.tag = 'json:"ratio"'),
}

struct DailyData {
    1: string from_date (go.tag = 'json:"from_date"'),
    2: string to_date (go.tag = 'json:"to_date"'),
    3: optional string asset (go.tag = 'json:"asset"'),
    4: list<DailyPoint> items (go.tag = 'json:"items"'),
    5: string rate_method (go.tag = 'json:"rate_method"'),
}

struct TradeData {
    1: string from_date (go.tag = 'json:"from_date"'),
    2: string to_date (go.tag = 'json:"to_date"'),
    3: string scope (go.tag = 'json:"scope"'),
    4: list<TradePNL> items (go.tag = 'json:"items"'),
    5: TradeTotals totals (go.tag = 'json:"totals"'),
    6: list<Issue> issues (go.tag = 'json:"issues"'),
}

struct AllocationData {
    1: string at (go.tag = 'json:"at"'),
    2: optional string equity_usdt (go.tag = 'json:"equity_usdt"'),
    3: list<Allocation> items (go.tag = 'json:"items"'),
    4: list<Issue> issues (go.tag = 'json:"issues"'),
}

struct BenchmarkData {
    1: string from_date (go.tag = 'json:"from_date"'),
    2: string to_date (go.tag = 'json:"to_date"'),
    3: optional string start_price_usdt (go.tag = 'json:"start_price_usdt"'),
    4: optional string end_price_usdt (go.tag = 'json:"end_price_usdt"'),
    5: optional string btc_return_rate (go.tag = 'json:"btc_return_rate"'),
    6: list<Issue> issues (go.tag = 'json:"issues"'),
}

struct GetPositionsReq {
    1: string account_id (go.tag = 'json:"account_id,omitempty"', api.query = "account_id"),
    2: string raw_query (go.tag = 'json:"-"'),
    3: binary raw_body (go.tag = 'json:"-"'),
    4: optional string at (go.tag = 'json:"at"'),
}

struct GetPositionsResp {
    1: Valuation data (go.tag = 'json:"data"'),
    2: base.Meta meta (go.tag = 'json:"meta"'),
    3: i32 http_status (go.tag = 'json:"-"'),
}

struct GetSummaryReq {
    1: string account_id (go.tag = 'json:"account_id,omitempty"', api.query = "account_id"),
    2: string raw_query (go.tag = 'json:"-"'),
    3: binary raw_body (go.tag = 'json:"-"'),
    4: optional string from_date (go.tag = 'json:"from_date"'),
    5: optional string to_date (go.tag = 'json:"to_date"'),
}

struct GetSummaryResp {
    1: Summary data (go.tag = 'json:"data"'),
    2: base.Meta meta (go.tag = 'json:"meta"'),
    3: i32 http_status (go.tag = 'json:"-"'),
}

struct GetDailyReq {
    1: string account_id (go.tag = 'json:"account_id,omitempty"', api.query = "account_id"),
    2: string raw_query (go.tag = 'json:"-"'),
    3: binary raw_body (go.tag = 'json:"-"'),
    4: optional string from_date (go.tag = 'json:"from_date"'),
    5: optional string to_date (go.tag = 'json:"to_date"'),
    6: optional string asset (go.tag = 'json:"asset"'),
}

struct GetDailyResp {
    1: DailyData data (go.tag = 'json:"data"'),
    2: base.Meta meta (go.tag = 'json:"meta"'),
    3: i32 http_status (go.tag = 'json:"-"'),
}

struct GetTradePNLReq {
    1: string account_id (go.tag = 'json:"account_id,omitempty"', api.query = "account_id"),
    2: string raw_query (go.tag = 'json:"-"'),
    3: binary raw_body (go.tag = 'json:"-"'),
    4: optional string from_date (go.tag = 'json:"from_date"'),
    5: optional string to_date (go.tag = 'json:"to_date"'),
    6: optional string asset (go.tag = 'json:"asset"'),
    7: optional string symbol (go.tag = 'json:"symbol"'),
    8: optional string mode (go.tag = 'json:"mode"'),
}

struct GetTradePNLResp {
    1: TradeData data (go.tag = 'json:"data"'),
    2: base.Meta meta (go.tag = 'json:"meta"'),
    3: i32 http_status (go.tag = 'json:"-"'),
}

struct GetAllocationReq {
    1: string account_id (go.tag = 'json:"account_id,omitempty"', api.query = "account_id"),
    2: string raw_query (go.tag = 'json:"-"'),
    3: binary raw_body (go.tag = 'json:"-"'),
    4: optional string at (go.tag = 'json:"at"'),
}

struct GetAllocationResp {
    1: AllocationData data (go.tag = 'json:"data"'),
    2: base.Meta meta (go.tag = 'json:"meta"'),
    3: i32 http_status (go.tag = 'json:"-"'),
}

struct GetBTCBenchmarkReq {
    1: string account_id (go.tag = 'json:"account_id,omitempty"', api.query = "account_id"),
    2: string raw_query (go.tag = 'json:"-"'),
    3: binary raw_body (go.tag = 'json:"-"'),
    4: optional string from_date (go.tag = 'json:"from_date"'),
    5: optional string to_date (go.tag = 'json:"to_date"'),
}

struct GetBTCBenchmarkResp {
    1: BenchmarkData data (go.tag = 'json:"data"'),
    2: base.Meta meta (go.tag = 'json:"meta"'),
    3: i32 http_status (go.tag = 'json:"-"'),
}
