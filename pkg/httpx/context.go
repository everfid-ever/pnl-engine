package httpx

// Hertz RequestContext 中共享的请求元信息键。
// 这些键只在 HTTP 适配层内部传递，不属于对外 API 字段。
const (
	ContextAccountID    = "account_id"
	ContextDataVersion  = "data_version"
	ContextRulesVersion = "rules_version"
	ContextErrorCode    = "error_code"
	ContextErrorReason  = "error_reason"
)
