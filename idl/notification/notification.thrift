namespace go pnl_api

// 认证成功后发送当前发布版本，后续消息只提示客户端刷新。
struct Notification {
    1: string type,
    2: string account_id,
    3: string data_version,
    4: string rules_version,
    5: optional string affected_from (go.tag = 'json:"affected_from,omitempty"'),
}

// 浏览器仅在升级后发送一次认证帧。
struct Authenticate {
    1: string type,
    2: string token,
}
