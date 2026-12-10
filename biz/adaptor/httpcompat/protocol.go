package httpcompat

import (
	"net/http"

	"github.com/everfid-ever/pnl-engine/pkg/errorx"
	"github.com/everfid-ever/pnl-engine/pkg/httpx"
)

type apiError struct{ Code, Reason, Field, EventID string }

func (e *apiError) Error() string { return e.Code + ": " + e.Reason }
func (e *apiError) Classification() *errorx.Error {
	return errorx.New(e.Code, e.Reason, e.Field, e.EventID)
}
func (a *API) write(w http.ResponseWriter, status int, value any) { httpx.Write(w, status, value) }
func (a *API) failure(w http.ResponseWriter, err error) {
	status, value, code, reason := httpx.ErrorResponse(err, w.Header().Get("X-Request-ID"))
	if ow, ok := w.(*observedWriter); ok {
		ow.code = code
		ow.reason = reason
	}
	httpx.Write(w, status, value)
}

const BodyBytes = httpx.BodyBytes
