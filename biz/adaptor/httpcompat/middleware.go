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

	"github.com/everfid-ever/pnl-engine/pkg/errorx"
	"github.com/everfid-ever/pnl-engine/pkg/httpx"
	"github.com/everfid-ever/pnl-engine/provider"
)

func (a *API) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	started := time.Now()
	id := make([]byte, 16)
	_, _ = rand.Read(id)
	w.Header().Set("X-Request-ID", "req-"+hex.EncodeToString(id))
	w.Header().Set("Cache-Control", "no-store")
	writer := &observedWriter{ResponseWriter: w}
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
	if path.Clean(r.URL.Path) != r.URL.Path || (r.URL.Path != "/" && strings.HasSuffix(r.URL.Path, "/")) {
		a.failure(writer, errorx.New("NOT_FOUND", "ROUTE", "", ""))
		return
	}
	a.dispatch(writer, r)
}

var regexpAccount = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)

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
