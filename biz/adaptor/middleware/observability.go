package middleware

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"path"
	"regexp"
	"strings"
	"time"

	"github.com/cloudwego/hertz/pkg/app"

	"github.com/everfid-ever/pnl-engine/pkg/errorx"
	"github.com/everfid-ever/pnl-engine/pkg/httpx"
	"github.com/everfid-ever/pnl-engine/types/errno"
)

var accountPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)

// RequestID 为每个请求生成并回写 X-Request-ID，同时禁止缓存 API 响应。
func RequestID() app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		id := make([]byte, 16)
		_, _ = rand.Read(id)
		c.Response.Header.Set("X-Request-ID", "req-"+hex.EncodeToString(id))
		c.Response.Header.Set("Cache-Control", "no-store")
		c.Next(ctx)
	}
}

// Timeout 把请求处理限制在给定时间内；具体错误分类仍由 Service/PostProcess 决定。
func Timeout(d time.Duration) app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		ctx, cancel := context.WithTimeout(ctx, d)
		defer cancel()
		c.Next(ctx)
	}
}

// Recover 把 panic 收敛为统一内部错误响应，避免连接被直接中断。
func Recover() app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		defer func() {
			if recover() != nil {
				httpx.PostProcess(ctx, c, nil, nil, errorx.New(errno.CodeInternalError, "", "", ""))
			}
		}()
		c.Next(ctx)
	}
}

// AccessLog 在请求结束后输出一条带账户、版本和错误分类的审计日志。
func AccessLog(logger *slog.Logger) app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		started := time.Now()
		c.Next(ctx)

		account := ""
		if v, ok := c.Get(httpx.ContextAccountID); ok {
			if s, ok := v.(string); ok && accountPattern.MatchString(s) {
				account = s
			}
		}
		route := c.FullPath()
		if route == "" {
			route = string(c.Request.URI().Path())
		}
		errorCode := contextString(c, httpx.ContextErrorCode)
		logger.Info("http request",
			"request_id", string(c.Response.Header.Peek("X-Request-ID")),
			"route", string(c.Request.Method())+" "+route,
			"account_id", account,
			"data_version", contextString(c, httpx.ContextDataVersion),
			"rules_version", contextString(c, httpx.ContextRulesVersion),
			"error_code", errorCode,
			"error_reason", contextString(c, httpx.ContextErrorReason),
			"retryable", httpx.Retryable(errorCode),
			"status", c.Response.StatusCode(),
			"duration_ms", time.Since(started).Milliseconds(),
		)
	}
}

func contextString(c *app.RequestContext, key string) string {
	v, ok := c.Get(key)
	if !ok {
		return ""
	}
	s, _ := v.(string)
	return s
}

// Guard 拒绝非规范路径和 HEAD，避免同一语义出现多个缓存/审计键。
func Guard() app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		p := string(c.Request.URI().Path())
		if path.Clean(p) != p || (p != "/" && strings.HasSuffix(p, "/")) {
			httpx.PostProcess(ctx, c, nil, nil, errorx.New(errno.CodeRouteNotFound, errno.ReasonRoute, "", ""))
			c.Abort()
			return
		}
		if string(c.Request.Method()) == "HEAD" {
			httpx.PostProcess(ctx, c, nil, nil, errorx.New(errno.CodeRouteNotFound, errno.ReasonRoute, "", ""))
			c.Abort()
			return
		}
		c.Next(ctx)
	}
}
