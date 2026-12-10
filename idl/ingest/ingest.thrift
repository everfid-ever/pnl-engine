namespace go ingest

include "../base.thrift"

struct Holding {
    1: string asset,
    2: string quantity,
    3: string basis_mode,
    4: optional string total_cost_usdt (go.tag = 'json:"total_cost_usdt,omitempty"'),
}

// Fields are selected by InputEvent.type; strict shape validation belongs to Service.
struct EventPayload {
    1: optional list<Holding> holdings (go.tag = 'json:"holdings,omitempty"'),
    2: optional string asset (go.tag = 'json:"asset,omitempty"'),
    3: optional string quantity (go.tag = 'json:"quantity,omitempty"'),
    4: optional string basis_mode (go.tag = 'json:"basis_mode,omitempty"'),
    5: optional string total_cost_usdt (go.tag = 'json:"total_cost_usdt,omitempty"'),
    6: optional string symbol (go.tag = 'json:"symbol,omitempty"'),
    7: optional string side (go.tag = 'json:"side,omitempty"'),
    8: optional string price (go.tag = 'json:"price,omitempty"'),
    9: optional string quote_amount (go.tag = 'json:"quote_amount,omitempty"'),
    10: optional string fee_asset (go.tag = 'json:"fee_asset,omitempty"'),
    11: optional string fee_amount (go.tag = 'json:"fee_amount,omitempty"'),
    12: optional string fee_category (go.tag = 'json:"fee_category,omitempty"'),
}

struct HistoryEvent {
    1: string event_id (go.tag = 'json:"event_id"'),
    2: i64 revision (go.tag = 'json:"revision"'),
    3: string type (go.tag = 'json:"type"'),
    4: optional string occurred_at (go.tag = 'json:"occurred_at"'),
    5: optional string sequence (go.tag = 'json:"sequence"'),
    6: optional EventPayload payload (go.tag = 'json:"payload"'),
    7: string created_at (go.tag = 'json:"created_at"'),
    8: string data_version (go.tag = 'json:"data_version"'),
    9: bool is_latest (go.tag = 'json:"is_latest"'),
}

struct EventsData {
    1: list<HistoryEvent> items (go.tag = 'json:"items"'),
    2: i32 total (go.tag = 'json:"total"'),
    3: i32 page (go.tag = 'json:"page"'),
    4: i32 page_size (go.tag = 'json:"page_size"'),
}

struct InputEvent {
    1: string event_id (go.tag = 'json:"event_id"'),
    2: i64 revision (go.tag = 'json:"revision"'),
    3: string type (go.tag = 'json:"type"'),
    4: optional string occurred_at (go.tag = 'json:"occurred_at,omitempty"'),
    5: optional string sequence (go.tag = 'json:"sequence,omitempty"'),
    6: optional EventPayload payload (go.tag = 'json:"payload,omitempty"'),
}

struct InputPrice {
    1: string asset (go.tag = 'json:"asset"'),
    2: string observed_at (go.tag = 'json:"observed_at"'),
    3: i64 revision (go.tag = 'json:"revision"'),
    4: bool voided (go.tag = 'json:"voided"'),
    5: optional string price_usdt (go.tag = 'json:"price_usdt,omitempty"'),
}

struct ImportEventsReq {
    1: string account_id (go.tag = 'json:"account_id,omitempty"', api.body = "account_id"),
    2: string raw_query (go.tag = 'json:"-"'),
    3: binary raw_body (go.tag = 'json:"-"'),
    4: list<InputEvent> events (go.tag = 'json:"events"'),
}

struct ImportEventsResp {
    1: base.WriteData data (go.tag = 'json:"data"'),
    2: base.Meta meta (go.tag = 'json:"meta"'),
    3: i32 http_status (go.tag = 'json:"-"'),
}

struct GetEventsReq {
    1: string account_id (go.tag = 'json:"account_id,omitempty"', api.query = "account_id"),
    2: string raw_query (go.tag = 'json:"-"'),
    3: binary raw_body (go.tag = 'json:"-"'),
    4: optional string event_id (go.tag = 'json:"event_id"'),
    5: optional bool history (go.tag = 'json:"history"'),
    6: optional i64 page (go.tag = 'json:"page"'),
    7: optional i64 page_size (go.tag = 'json:"page_size"'),
    8: optional string data_version (go.tag = 'json:"data_version"'),
}

struct GetEventsResp {
    1: EventsData data (go.tag = 'json:"data"'),
    2: base.Meta meta (go.tag = 'json:"meta"'),
    3: i32 http_status (go.tag = 'json:"-"'),
}

struct ImportPricesReq {
    1: string account_id (go.tag = 'json:"account_id,omitempty"', api.body = "account_id"),
    2: string raw_query (go.tag = 'json:"-"'),
    3: binary raw_body (go.tag = 'json:"-"'),
    4: list<InputPrice> prices (go.tag = 'json:"prices"'),
}

struct ImportPricesResp {
    1: base.WriteData data (go.tag = 'json:"data"'),
    2: base.Meta meta (go.tag = 'json:"meta"'),
    3: i32 http_status (go.tag = 'json:"-"'),
}
