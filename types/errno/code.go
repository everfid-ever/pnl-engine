package errno

type Code string

// 稳定的错误分类码。HTTP 状态和对外消息由 pkg/httpx 按这些码统一映射。
const (
	CodeInvalidRequest       = "INVALID_REQUEST"
	CodeUnauthorized         = "UNAUTHORIZED"
	CodeRouteNotFound        = "ROUTE_NOT_FOUND"
	CodeNotFound             = "NOT_FOUND"
	CodeAccountConflict      = "ACCOUNT_CONFLICT"
	CodeInputConflict        = "INPUT_CONFLICT"
	CodeRevisionConflict     = "REVISION_CONFLICT"
	CodeDataChanged          = "DATA_CHANGED"
	CodeUnsupportedData      = "UNSUPPORTED_DATA"
	CodePayloadTooLarge      = "PAYLOAD_TOO_LARGE"
	CodeValidationFailed     = "VALIDATION_FAILED"
	CodeLimitExceeded        = "LIMIT_EXCEEDED"
	CodeBatchLimitExceeded   = "BATCH_LIMIT_EXCEEDED"
	CodeInternalError        = "INTERNAL_ERROR"
	CodeIntegrity            = "INTEGRITY"
	CodeUnsupportedOperation = "UNSUPPORTED_OPERATION"
	CodeNotImplemented       = "NOT_IMPLEMENTED"
	CodeUnavailable          = "UNAVAILABLE"
)
