package middleware

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"strings"

	"github.com/cloudwego/hertz/pkg/app"

	"github.com/everfid-ever/pnl-engine/pkg/errorx"
	"github.com/everfid-ever/pnl-engine/pkg/httpx"
	"github.com/everfid-ever/pnl-engine/types/errno"
)

// Auth 校验操作员 Bearer 令牌。健康检查是唯一不需要认证的入口；
// 令牌比较使用固定时间比较，错误响应不区分“未提供”和“不正确”。
func Auth(tokenHash [32]byte) app.HandlerFunc {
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
				hash := sha256.Sum256([]byte(token))
				authenticated = subtle.ConstantTimeCompare(hash[:], tokenHash[:]) == 1
			}
		}
		if !authenticated {
			c.Response.Header.Set("WWW-Authenticate", "Bearer")
			httpx.PostProcess(ctx, c, nil, nil, errorx.New(errno.CodeUnauthorized, "", "", ""))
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
