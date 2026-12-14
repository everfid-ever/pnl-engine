package httpx

import "github.com/everfid-ever/pnl-engine/types/errno"

// 兼容别名；HTTP 原因码定义以 types/errno 为准。
const (
	ReasonRoute            = errno.ReasonRoute
	ReasonBodyBytes        = errno.ReasonBodyBytes
	ReasonRequestCancelled = errno.ReasonRequestCancelled
)
