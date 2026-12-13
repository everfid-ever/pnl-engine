package errorx

// Error 是共用的错误分类，不携带 HTTP 状态或驱动消息。
type Error struct {
	Code, Reason, Field, EventID string
	cause                        error
}

func (e *Error) Error() string { return e.Code + ": " + e.Reason }
func (e *Error) Unwrap() error { return e.cause }
func New(code, reason, field, id string) *Error {
	return &Error{Code: code, Reason: reason, Field: field, EventID: id}
}
func Wrap(code, reason, field, id string, cause error) *Error {
	return &Error{code, reason, field, id, cause}
}
