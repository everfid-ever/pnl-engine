namespace go account

include "../base.thrift"

struct Account {
    1: string account_id (go.tag = 'json:"account_id"'),
    2: string name (go.tag = 'json:"name"'),
    3: string data_version (go.tag = 'json:"data_version"'),
    4: string created_at (go.tag = 'json:"created_at"'),
}

struct AccountListData {
    1: list<Account> items (go.tag = 'json:"items"'),
}

struct CreateAccountReq {
    1: string account_id (go.tag = 'json:"account_id,omitempty"', api.body = "account_id"),
    2: string raw_query (go.tag = 'json:"-"'),
    3: binary raw_body (go.tag = 'json:"-"'),
    4: string name (go.tag = 'json:"name"'),
}

struct CreateAccountResp {
    1: Account data (go.tag = 'json:"data"'),
    2: base.Meta meta (go.tag = 'json:"meta"'),
    3: i32 http_status (go.tag = 'json:"-"'),
}

struct ListAccountsReq {
    2: string raw_query (go.tag = 'json:"-"'),
    3: binary raw_body (go.tag = 'json:"-"'),
}

struct ListAccountsResp {
    1: AccountListData data (go.tag = 'json:"data"'),
    2: base.Meta meta (go.tag = 'json:"meta"'),
    3: i32 http_status (go.tag = 'json:"-"'),
}
