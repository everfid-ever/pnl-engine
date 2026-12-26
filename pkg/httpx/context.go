package httpx

import "context"

// Hertz RequestContext 中共享的请求元信息键。
// 这些键只在 HTTP 适配层内部传递，不属于对外 API 字段。
const (
	ContextAccountID    = "account_id"
	ContextDataVersion  = "data_version"
	ContextRulesVersion = "rules_version"
	ContextErrorCode    = "error_code"
	ContextErrorReason  = "error_reason"
)

// StreamAccess 只交给已通过握手检查的连接。浏览器在首帧验证令牌，普通客户端已验证 Bearer。
type StreamAccess struct {
	Lifetime context.Context
	Verify   func(string) bool
}

const ContextStreamAccess = "stream_access"
