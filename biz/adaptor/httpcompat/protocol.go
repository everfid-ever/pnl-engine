package httpcompat

import (
	"net/http"

	"github.com/everfid-ever/pnl-engine/pkg/httpx"
)

func (a *API) failure(w http.ResponseWriter, err error) {
	status, value, code, reason := httpx.ErrorResponse(err, w.Header().Get("X-Request-ID"))
	if ow, ok := w.(*observedWriter); ok {
		ow.code = code
		ow.reason = reason
	}
	httpx.Write(w, status, value)
}

const BodyBytes = httpx.BodyBytes
