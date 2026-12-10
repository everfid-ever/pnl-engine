package httpcompat

import (
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"

	routes "github.com/everfid-ever/pnl-engine/biz/adaptor/router"
	"github.com/everfid-ever/pnl-engine/pkg/authn"
	"github.com/everfid-ever/pnl-engine/pkg/errorx"
	"github.com/everfid-ever/pnl-engine/pkg/httpx"
)

type API struct {
	tokenHash [32]byte
	logger    *slog.Logger
	engine    *server.Hertz
}

func ValidateToken(s string) bool { return authn.ValidateToken(s) }

// New uses the process Provider initialized by the entry point.
func New(token string, logger *slog.Logger) (*API, error) {
	if !ValidateToken(token) {
		return nil, errors.New("a 32–256 character operator token is required")
	}
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	h := server.New(server.WithRedirectTrailingSlash(false), server.WithRedirectFixedPath(false), server.WithHandleMethodNotAllowed(false), server.WithUnescapePathValues(true), server.WithDisablePrintRoute(true))
	routes.GeneratedRegister(h)
	h.NoRoute(func(ctx context.Context, c *app.RequestContext) {
		httpx.PostProcess(ctx, c, nil, nil, errorx.New("NOT_FOUND", "ROUTE", "", ""))
	})
	h.GET("/notification/stream", func(ctx context.Context, c *app.RequestContext) {
		source, _ := c.Get("source_request")
		r := source.(*http.Request)
		if r.ContentLength != 0 || len(r.TransferEncoding) > 0 {
			httpx.PostProcess(ctx, c, nil, nil, errorx.New("INVALID_REQUEST", "INVALID_FORMAT", "body", ""))
			return
		}
		v, err := url.ParseQuery(r.URL.RawQuery)
		if err != nil || len(v) > 1 || len(v["account_id"]) > 1 {
			httpx.PostProcess(ctx, c, nil, nil, errorx.New("INVALID_REQUEST", "INVALID_FORMAT", "query", ""))
			return
		}
		for key := range v {
			if key != "account_id" {
				httpx.PostProcess(ctx, c, nil, nil, errorx.New("INVALID_REQUEST", "INVALID_FORMAT", "query", ""))
				return
			}
		}
		httpx.PostProcess(ctx, c, nil, nil, errorx.New("FEATURE_UNAVAILABLE", "M3_REQUIRED", "", ""))
	})
	return &API{tokenHash: sha256.Sum256([]byte(token)), logger: logger, engine: h}, nil
}

func (a *API) dispatch(w http.ResponseWriter, r *http.Request) {
	if r.Method == "HEAD" {
		a.failure(w, &apiError{"NOT_FOUND", "ROUTE", "", ""})
		return
	}
	c := a.engine.NewContext()
	c.Request.SetMethod(r.Method)
	c.Request.SetRequestURI(r.URL.RequestURI())
	for key, values := range r.Header {
		for _, value := range values {
			c.Request.Header.Add(key, value)
		}
	}
	c.Set("source_request", r)
	c.Set("source_writer", w)
	c.Response.Header.Set("X-Request-ID", w.Header().Get("X-Request-ID"))
	c.Response.Header.Set("Cache-Control", "no-store")
	a.engine.ServeHTTP(r.Context(), c)
	c.Response.Header.VisitAll(func(k, v []byte) { w.Header().Set(string(k), string(v)) })
	if ow, ok := w.(*observedWriter); ok {
		if account, ok := c.Get("account_id"); ok {
			ow.account = account.(string)
		}
		if v, ok := c.Get("data_version"); ok {
			ow.version = v.(string)
		}
		if v, ok := c.Get("rules_version"); ok {
			ow.rules = v.(string)
		}
		if v, ok := c.Get("error_code"); ok {
			ow.code = v.(string)
		}
		if v, ok := c.Get("error_reason"); ok {
			ow.reason = v.(string)
		}
	}

	r.Pattern = r.Method + " " + c.FullPath()
	w.WriteHeader(c.Response.StatusCode())
	_, _ = w.Write(c.Response.Body())
}
