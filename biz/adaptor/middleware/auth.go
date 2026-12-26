package middleware

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"slices"
	"strings"

	"github.com/cloudwego/hertz/pkg/app"

	"github.com/everfid-ever/pnl-engine/pkg/errorx"
	"github.com/everfid-ever/pnl-engine/pkg/httpx"
	"github.com/everfid-ever/pnl-engine/types/errno"
)

// Auth 校验操作员令牌。普通请求使用 Bearer，可信浏览器可在 WebSocket 首帧认证。
// 令牌比较使用固定时间比较，错误响应不区分“未提供”和“不正确”。
func Auth(tokenHash [32]byte, origins []string, lifetime context.Context) app.HandlerFunc {
	verify := func(token string) bool {
		hash := sha256.Sum256([]byte(token))
		return subtle.ConstantTimeCompare(hash[:], tokenHash[:]) == 1
	}
	return func(ctx context.Context, c *app.RequestContext) {
		if isHealthRequest(c) {
			c.Next(ctx)
			return
		}
		headers := c.Request.Header.PeekAll("Authorization")
		authenticated := false
		if len(headers) == 1 {
			scheme, token, ok := strings.Cut(string(headers[0]), " ")
			if ok && strings.EqualFold(scheme, "Bearer") && token != "" && !strings.ContainsAny(token, " \t\r\n") {
				authenticated = verify(token)
			}
		}
		if c.IsGet() && string(c.Request.URI().Path()) == "/notification/stream" && strings.EqualFold(string(c.GetHeader("Upgrade")), "websocket") {
			// 只有受信任的浏览器来源可以延迟到首帧认证。错误或重复的 Bearer 不降级。
			supplied := c.Request.Header.PeekAll("Origin")
			allowed := len(supplied) == 0
			if len(supplied) == 1 {
				origin := string(supplied[0])
				host := string(c.Request.Header.Host())
				allowed = slices.Contains(origins, origin)
				if len(origins) == 0 && host != "" {
					allowed = origin == "http://"+host || origin == "https://"+host
				}
			}
			if allowed && (authenticated || len(headers) == 0 && len(supplied) == 1) {
				access := httpx.StreamAccess{Lifetime: lifetime}
				if !authenticated {
					access.Verify = verify
				}
				c.Set(httpx.ContextStreamAccess, access)
				c.Next(ctx)
				return
			}
			authenticated = false
		}
		if !authenticated {
			c.Response.Header.Set("WWW-Authenticate", "Bearer")
			httpx.PostProcess(ctx, c, nil, errorx.New(errno.CodeUnauthorized, "", "", ""))
			c.Abort()
			return
		}
		c.Next(ctx)
	}
}

// isHealthRequest 与旧入口一致：只有 GET 的健康路径绕过认证。
func isHealthRequest(c *app.RequestContext) bool {
	if string(c.Request.Method()) != "GET" {
		return false
	}
	switch string(c.Request.URI().Path()) {
	case "/healthz", "/readyz":
		return true
	default:
		return false
	}
}
