namespace go config

include "../base.thrift"

struct AssetRule {
    1: string asset (go.tag = 'json:"asset"'),
    2: i64 quantity_scale (go.tag = 'json:"quantity_scale"'),
}

struct SymbolRule {
    1: string symbol (go.tag = 'json:"symbol"'),
    2: string base (go.tag = 'json:"base"'),
    3: string quote (go.tag = 'json:"quote"'),
    4: i64 price_scale (go.tag = 'json:"price_scale"'),
    5: i64 settlement_scale (go.tag = 'json:"settlement_scale"'),
}

struct Capabilities {
    1: i32 rest_operations (go.tag = 'json:"rest_operations"'),
    2: bool csv (go.tag = 'json:"csv"'),
    3: bool web (go.tag = 'json:"web"'),
    4: bool multi_quote (go.tag = 'json:"multi_quote"'),
    5: bool incremental (go.tag = 'json:"incremental"'),
    6: bool kafka (go.tag = 'json:"kafka"'),
    7: bool websocket (go.tag = 'json:"websocket"'),
    8: bool redis (go.tag = 'json:"redis"'),
    9: bool clickhouse (go.tag = 'json:"clickhouse"'),
}

struct Limits {
    1: i32 accounts (go.tag = 'json:"accounts"'),
    2: i32 assets (go.tag = 'json:"assets"'),
    3: i32 events_per_batch (go.tag = 'json:"events_per_batch"'),
    4: i32 prices_per_batch (go.tag = 'json:"prices_per_batch"'),
    5: i32 body_bytes (go.tag = 'json:"body_bytes"'),
    6: i32 event_records_per_account (go.tag = 'json:"event_records_per_account"'),
    7: i32 price_records_per_account (go.tag = 'json:"price_records_per_account"'),
    8: i32 query_days (go.tag = 'json:"query_days"'),
    9: i32 projection_rows_per_account (go.tag = 'json:"projection_rows_per_account"'),
}

struct TradeAllocation {
    1: string policy (go.tag = 'json:"policy"'),
    2: map<string, map<string, i64>> weights_by_base (go.tag = 'json:"weights_by_base"'),
}

struct ConfigData {
    // Field 1 (stage) retired; IDs are not reused.
    2: Capabilities capabilities (go.tag = 'json:"capabilities"'),
    3: string valuation_asset (go.tag = 'json:"valuation_asset"'),
    4: string rules_version (go.tag = 'json:"rules_version"'),
    5: string rate_method (go.tag = 'json:"rate_method"'),
    6: list<AssetRule> assets (go.tag = 'json:"assets"'),
    7: list<SymbolRule> symbols (go.tag = 'json:"symbols"'),
    8: i64 price_max_age_seconds (go.tag = 'json:"price_max_age_seconds"'),
    9: i64 daily_price_max_age_seconds (go.tag = 'json:"daily_price_max_age_seconds"'),
    10: Limits limits (go.tag = 'json:"limits"'),
    11: optional string rules_digest (go.tag = 'json:"rules_digest,omitempty"'),
    12: optional TradeAllocation trade_allocation (go.tag = 'json:"trade_allocation,omitempty"'),
}

struct GetConfigReq {
    2: string raw_query (go.tag = 'json:"-"'),
    3: binary raw_body (go.tag = 'json:"-"'),
}

struct GetConfigResp {
    1: ConfigData data (go.tag = 'json:"data"'),
    2: base.Meta meta (go.tag = 'json:"meta"'),
    3: i32 http_status (go.tag = 'json:"-"'),
}
