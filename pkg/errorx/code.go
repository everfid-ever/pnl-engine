package errorx

import "github.com/everfid-ever/pnl-engine/types/errno"

// 兼容别名；错误码定义以 types/errno 为准。
const (
	CodeInvalidRequest       = errno.CodeInvalidRequest
	CodeUnauthorized         = errno.CodeUnauthorized
	CodeRouteNotFound        = errno.CodeRouteNotFound
	CodeNotFound             = errno.CodeNotFound
	CodeAccountConflict      = errno.CodeAccountConflict
	CodeInputConflict        = errno.CodeInputConflict
	CodeRevisionConflict     = errno.CodeRevisionConflict
	CodeDataChanged          = errno.CodeDataChanged
	CodeUnsupportedData      = errno.CodeUnsupportedData
	CodePayloadTooLarge      = errno.CodePayloadTooLarge
	CodeValidationFailed     = errno.CodeValidationFailed
	CodeLimitExceeded        = errno.CodeLimitExceeded
	CodeBatchLimitExceeded   = errno.CodeBatchLimitExceeded
	CodeInternalError        = errno.CodeInternalError
	CodeIntegrity            = errno.CodeIntegrity
	CodeUnsupportedOperation = errno.CodeUnsupportedOperation
	CodeNotImplemented       = errno.CodeNotImplemented
	CodeUnavailable          = errno.CodeUnavailable
)
