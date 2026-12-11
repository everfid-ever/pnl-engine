namespace go base

struct Meta {
    1: string request_id (go.tag = 'json:"request_id"'),
    2: string data_version (go.tag = 'json:"data_version,omitempty"'),
    3: string rules_version (go.tag = 'json:"rules_version,omitempty"'),
    4: string metric_basis (go.tag = 'json:"metric_basis,omitempty"'),
    5: string value_basis (go.tag = 'json:"value_basis,omitempty"'),
    6: optional string rules_digest (go.tag = 'json:"rules_digest,omitempty"'),
    7: optional string allocation_policy (go.tag = 'json:"allocation_policy,omitempty"'),
}

struct WriteData {
    1: i32 added (go.tag = 'json:"added"'),
    2: i32 duplicates (go.tag = 'json:"duplicates"'),
}
