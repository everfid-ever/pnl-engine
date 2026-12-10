// Package httpapi adapts HTTP to application use cases; it never calculates PNL.
package httpapi

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"path"
	"regexp"
	"strings"
	"time"

	"github.com/everfid-ever/pnl-engine/internal/service"
	"github.com/everfid-ever/pnl-engine/web"
)

type API struct {
	service   *service.Service
	tokenHash [32]byte
	logger    *slog.Logger
	mux       *http.ServeMux
}

var tokenSyntax = regexp.MustCompile(`^[A-Za-z0-9._~+/=-]{32,256}$`)

func ValidateToken(token string) bool { return tokenSyntax.MatchString(token) }
func New(s *service.Service, token string, logger *slog.Logger) (*API, error) {
	if s == nil || !ValidateToken(token) {
		return nil, errors.New("service and a 32–256 character operator token are required")
	}
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	a := &API{service: s, tokenHash: sha256.Sum256([]byte(token)), logger: logger, mux: http.NewServeMux()}
	a.route("POST /api/v1/accounts", a.createAccount)
	a.route("GET /api/v1/accounts", a.accounts)
	a.route("GET /api/v1/config", a.config)
	a.route("POST /api/v1/accounts/{id}/events", a.importEvents)
	a.route("GET /api/v1/accounts/{id}/events", a.events)
	a.route("POST /api/v1/accounts/{id}/prices", a.importPrices)
	a.route("GET /api/v1/accounts/{id}/positions", a.positions)
	a.route("GET /api/v1/accounts/{id}/summary", a.summary)
	a.route("GET /api/v1/accounts/{id}/daily", a.daily)
	a.route("GET /api/v1/accounts/{id}/trade-pnl", a.trades)
	a.route("GET /api/v1/accounts/{id}/allocation", a.allocation)
	a.route("GET /api/v1/accounts/{id}/benchmark/btc", a.benchmark)
	a.route("GET /api/v1/stream", func(_ http.ResponseWriter, r *http.Request) (reply, error) {
		if _, err := parameters(r, "account_id"); err != nil {
			return reply{}, err
		}
		return reply{}, &apiError{"FEATURE_UNAVAILABLE", "M3_REQUIRED", "", ""}
	})
	a.route("/", func(http.ResponseWriter, *http.Request) (reply, error) {
		return reply{}, &apiError{"NOT_FOUND", "ROUTE", "", ""}
	})
	return a, nil
}

type meta struct {
	RequestID   string `json:"request_id"`
	Version     string `json:"data_version,omitempty"`
	Rules       string `json:"rules_version,omitempty"`
	MetricBasis string `json:"metric_basis,omitempty"`
	ValueBasis  string `json:"value_basis,omitempty"`
}
type reply struct {
	status int
	data   any
	meta   meta
}

func versionMeta(v uint64, rules, basis string) meta {
	return meta{Version: uintString(v), Rules: rules, MetricBasis: basis}
}
func readMeta(m service.ReadMeta, basis string) meta {
	return versionMeta(m.DataVersion, m.RulesVersion, basis)
}

type endpoint func(http.ResponseWriter, *http.Request) (reply, error)

func (a *API) route(pattern string, fn endpoint) {
	a.mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			a.failure(w, &apiError{"NOT_FOUND", "ROUTE", "", ""})
			return
		}
		result, err := fn(w, r)
		if err != nil {
			a.failure(w, err)
			return
		}
		result.meta.RequestID = w.Header().Get("X-Request-ID")
		if writer, ok := w.(*observedWriter); ok {
			writer.version = result.meta.Version
			writer.rules = result.meta.Rules
		}
		if result.status == 0 {
			result.status = 200
		}
		a.write(w, result.status, struct {
			Data any  `json:"data"`
			Meta meta `json:"meta"`
		}{result.data, result.meta})
	})
}
func (a *API) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	started := time.Now()
	id := make([]byte, 16)
	_, _ = rand.Read(id)
	w.Header().Set("X-Request-ID", "req-"+hex.EncodeToString(id))
	w.Header().Set("Cache-Control", "no-store")
	writer := &observedWriter{ResponseWriter: w}
	defer func() {
		if recover() != nil {
			a.failure(writer, &apiError{"INTERNAL_ERROR", "", "", ""})
		}
		account := r.PathValue("id")
		if !regexpAccount.MatchString(account) {
			account = ""
		}
		// No URL/query, headers, bodies, credentials or raw errors enter logs.
		a.logger.Info("http request", "request_id", w.Header().Get("X-Request-ID"), "route", r.Pattern, "account_id", account, "data_version", writer.version, "rules_version", writer.rules, "error_code", writer.code, "error_reason", writer.reason, "status", writer.status, "duration_ms", time.Since(started).Milliseconds())
	}()
	if r.Method == http.MethodGet && (r.URL.Path == "/healthz" || r.URL.Path == "/readyz") {
		r.Pattern = "GET " + r.URL.Path
		if _, err := parameters(r, ""); err != nil {
			a.failure(writer, err)
			return
		}
		status, value := 200, "ok"
		if r.URL.Path == "/readyz" {
			value = "ready"
			ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
			defer cancel()
			if a.service.Ready(ctx) != nil {
				status, value = 503, "not_ready"
			}
		}
		a.write(writer, status, map[string]string{"status": value})
		return
	}
	if web.Serve(writer, r) {
		r.Pattern = "static"
		return
	}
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
		a.failure(writer, &apiError{"UNAUTHORIZED", "", "", ""})
		return
	}
	if path.Clean(r.URL.Path) != r.URL.Path || (r.URL.Path != "/" && strings.HasSuffix(r.URL.Path, "/")) {
		a.failure(writer, &apiError{"NOT_FOUND", "ROUTE", "", ""})
		return
	}
	a.mux.ServeHTTP(writer, r)
}

var regexpAccount = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)

type observedWriter struct {
	http.ResponseWriter
	status         int
	version, rules string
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
func (a *API) write(w http.ResponseWriter, status int, value any) {
	b, err := json.Marshal(value)
	if err != nil {
		status = 500
		b = []byte(`{"error":{"code":"INTERNAL_ERROR","message":"内部错误"},"request_id":"` + w.Header().Get("X-Request-ID") + `"}`)
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(append(b, '\n'))
}

type apiError struct{ Code, Reason, Field, EventID string }

func (e *apiError) Error() string { return e.Code + ": " + e.Reason }

var statuses = map[string]int{"INVALID_REQUEST": 400, "UNAUTHORIZED": 401, "NOT_FOUND": 404, "ACCOUNT_EXISTS": 409, "INPUT_CONFLICT": 409, "REVISION_CONFLICT": 409, "DATA_CHANGED": 409, "BATCH_TOO_LARGE": 413, "VALIDATION_FAILED": 422, "LIMIT_EXCEEDED": 422, "FEATURE_UNAVAILABLE": 503, "UNAVAILABLE": 503, "INTERNAL_ERROR": 500}

type errorDetails struct {
	Reason  string `json:"reason,omitempty"`
	Field   string `json:"field,omitempty"`
	EventID string `json:"event_id,omitempty"`
}
type errorContent struct {
	Code    string        `json:"code"`
	Message string        `json:"message"`
	Details *errorDetails `json:"details,omitempty"`
}
type errorEnvelope struct {
	Error     errorContent `json:"error"`
	RequestID string       `json:"request_id"`
}

func (a *API) failure(w http.ResponseWriter, err error) {
	e := &apiError{Code: "INTERNAL_ERROR"}
	var own *apiError
	var usecase *service.Error
	if errors.As(err, &own) {
		e = own
	} else if errors.As(err, &usecase) {
		e = &apiError{usecase.Code, usecase.Reason, usecase.Field, usecase.EventID}
	} else if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		e = &apiError{Code: "UNAVAILABLE", Reason: "REQUEST_CANCELLED"}
	}
	status, ok := statuses[e.Code]
	if !ok {
		e = &apiError{Code: "INTERNAL_ERROR"}
		status = 500
	}
	if writer, ok := w.(*observedWriter); ok {
		writer.code = e.Code
		writer.reason = e.Reason
	}
	message := map[string]string{"INVALID_REQUEST": "请求格式错误", "UNAUTHORIZED": "认证失败", "NOT_FOUND": "资源不存在", "ACCOUNT_EXISTS": "账户名称冲突", "INPUT_CONFLICT": "输入内容冲突", "REVISION_CONFLICT": "修订号不连续", "DATA_CHANGED": "数据已变化，请从第一页重新查询", "BATCH_TOO_LARGE": "批次或正文超限", "VALIDATION_FAILED": "业务校验失败", "LIMIT_EXCEEDED": "超出配置限额", "FEATURE_UNAVAILABLE": "当前阶段尚未启用", "UNAVAILABLE": "服务暂不可用", "INTERNAL_ERROR": "内部错误"}[e.Code]
	var d *errorDetails
	if e.Code != "INTERNAL_ERROR" && (e.Reason != "" || e.Field != "" || e.EventID != "") {
		d = &errorDetails{e.Reason, e.Field, e.EventID}
	}
	a.write(w, status, errorEnvelope{errorContent{e.Code, message, d}, w.Header().Get("X-Request-ID")})
}
