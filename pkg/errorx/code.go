package errorx

// 稳定的错误分类码。HTTP 状态和对外消息由 pkg/httpx 按这些码统一映射。
const (
	CodeInvalidRequest     = "INVALID_REQUEST"
	CodeUnauthorized       = "UNAUTHORIZED"
	CodeNotFound           = "NOT_FOUND"
	CodeAccountExists      = "ACCOUNT_EXISTS"
	CodeInputConflict      = "INPUT_CONFLICT"
	CodeRevisionConflict   = "REVISION_CONFLICT"
	CodeDataChanged        = "DATA_CHANGED"
	CodeBatchTooLarge      = "BATCH_TOO_LARGE"
	CodeValidationFailed   = "VALIDATION_FAILED"
	CodeLimitExceeded      = "LIMIT_EXCEEDED"
	CodeFeatureUnavailable = "FEATURE_UNAVAILABLE"
	CodeUnavailable        = "UNAVAILABLE"
	CodeInternalError      = "INTERNAL_ERROR"
)
