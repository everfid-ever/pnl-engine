package errorx

// Error is shared classification data, without HTTP status or driver messages.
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
