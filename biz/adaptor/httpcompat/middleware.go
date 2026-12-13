package httpcompat

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/adaptor/internal/httpx"
	"github.com/everfid-ever/pnl-engine/pkg/errorx"
	"github.com/everfid-ever/pnl-engine/provider"
)

// ServeHTTP 是兼容层的最外层入口：生成请求 ID、处理健康检查、
// 校验 Bearer 令牌、拒绝非规范路径，最后交给 Hertz 路由。
// 所有请求（含失败）都会输出一条带账户/版本/错误分类的审计日志。
func (a *API) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	started := time.Now()
	id := make([]byte, 16)
	_, _ = rand.Read(id)
	w.Header().Set("X-Request-ID", "req-"+hex.EncodeToString(id))
	w.Header().Set("Cache-Control", "no-store")
	writer := &observedWriter{ResponseWriter: w}
	// 无论正常返回还是 panic，都补写一条完整日志；panic 对外只暴露内部错误。
	defer func() {
		if recover() != nil {
			a.failure(writer, errorx.New("INTERNAL_ERROR", "", "", ""))
		}
		account := writer.account
		if !regexpAccount.MatchString(account) {
			account = ""
		}

		a.logger.Info("http request", "request_id", w.Header().Get("X-Request-ID"), "route", r.Pattern, "account_id", account, "data_version", writer.version, "rules_version", writer.rules, "error_code", writer.code, "error_reason", writer.reason, "status", writer.status, "duration_ms", time.Since(started).Milliseconds())
	}()
	// 健康检查不要求认证，但拒绝查询串；readyz 还会在 3 秒内检查存储与全部账户。
	if r.Method == http.MethodGet && (r.URL.Path == "/healthz" || r.URL.Path == "/readyz") {
		r.Pattern = "GET " + r.URL.Path
		if _, err := url.ParseQuery(r.URL.RawQuery); err != nil || r.URL.RawQuery != "" {
			a.failure(writer, errorx.New("INVALID_REQUEST", "INVALID_FORMAT", "query", ""))
			return
		}
		status, value := 200, "ok"
		if r.URL.Path == "/readyz" {
			value = "ready"
			ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
			defer cancel()
			if provider.Get().ConfigService.Ready(ctx) != nil {
				status, value = 503, "not_ready"
			}
		}
		httpx.Write(writer, status, map[string]string{"status": value})
		return
	}
	// 只接受恰好一个 Authorization: Bearer <token>；令牌比较使用固定时间比较，
	// 且不在错误响应中区分“未提供”和“不正确”。
	headers := r.Header.Values("Authorization")
	authenticated := false
	if len(headers) == 1 {
		scheme, token, ok := strings.Cut(headers[0], " ")
		if ok && strings.EqualFold(scheme, "Bearer") && token != "" && !strings.ContainsAny(token, " \t\r\n") {
			hash := sha256.Sum256([]byte(token))
			authenticated = subtle.ConstantTimeCompare(hash[:], a.tokenHash[:]) == 1
		}
	}
	if !authenticated {
		writer.Header().Set("WWW-Authenticate", "Bearer")
		a.failure(writer, errorx.New("UNAUTHORIZED", "", "", ""))
		return
	}
	// 拒绝非规范路径（如 ./、//、尾斜杠），避免同一语义出现多个缓存/审计键。
	if path.Clean(r.URL.Path) != r.URL.Path || (r.URL.Path != "/" && strings.HasSuffix(r.URL.Path, "/")) {
		a.failure(writer, errorx.New("NOT_FOUND", "ROUTE", "", ""))
		return
	}
	a.dispatch(writer, r)
}

var regexpAccount = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)

// observedWriter 记录最终状态码，并保存 PostProcess 回填的账户/版本/错误分类，
// 供请求结束后的审计日志使用；重复 WriteHeader 只生效一次。
type observedWriter struct {
	http.ResponseWriter
	status         int
	version, rules string
	account        string
	code, reason   string
}

func (w *observedWriter) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
		w.ResponseWriter.WriteHeader(status)
	}
}

func (w *observedWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(200)
	}
	return w.ResponseWriter.Write(b)
}
