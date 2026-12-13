package httpcompat

import (
	"net/http"

	"github.com/everfid-ever/pnl-engine/biz/adaptor/internal/httpx"
)

// failure 把错误转换为统一 JSON 响应，并把错误分类回填到日志 writer。
func (a *API) failure(w http.ResponseWriter, err error) {
	status, value, code, reason := httpx.ErrorResponse(err, w.Header().Get("X-Request-ID"))
	if ow, ok := w.(*observedWriter); ok {
		ow.code = code
		ow.reason = reason
	}
	httpx.Write(w, status, value)
}

const BodyBytes = httpx.BodyBytes
