package errorx

import "github.com/everfid-ever/pnl-engine/types/errno"

// Error 是共用的错误分类，不携带 HTTP 状态或驱动消息。
type Error struct {
	Code    errno.Code
	Reason  errno.Reason
	Field   string
	EventID string
	cause   error
}

func (e *Error) Error() string { return string(e.Code) + ": " + string(e.Reason) }
func (e *Error) Unwrap() error { return e.cause }
func New(code errno.Code, reason errno.Reason, field, id string) *Error {
	return &Error{Code: code, Reason: reason, Field: field, EventID: id}
}
func Wrap(code errno.Code, reason errno.Reason, field, id string, cause error) *Error {
	return &Error{code, reason, field, id, cause}
}
