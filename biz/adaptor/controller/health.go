package controller

import (
	"context"
	"time"

	"github.com/cloudwego/hertz/pkg/app"

	"github.com/everfid-ever/pnl-engine/biz/application"
	"github.com/everfid-ever/pnl-engine/pkg/errorx"
	"github.com/everfid-ever/pnl-engine/pkg/httpx"
	"github.com/everfid-ever/pnl-engine/types/errno"
)

// Healthz 返回进程存活状态；健康检查不接受查询参数。
func Healthz(ctx context.Context, c *app.RequestContext) {
	health(ctx, c, false)
}

// Readyz 检查存储与全部账户发布状态；只有完全就绪才返回 200。
func Readyz(ctx context.Context, c *app.RequestContext) {
	health(ctx, c, true)
}

func health(ctx context.Context, c *app.RequestContext, ready bool) {
	if string(c.Request.URI().QueryString()) != "" {
		httpx.PostProcess(ctx, c, nil, errorx.New(errno.CodeInvalidRequest, errno.ReasonInvalidFormat, "query", ""))
		return
	}
	status, value := 200, "ok"
	if ready {
		value = "ready"
		readyCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		if application.Get().ConfigService.Ready(readyCtx) != nil {
			status, value = 503, "not_ready"
		}
	}
	writeStatus(c, status, value)
}

func writeStatus(c *app.RequestContext, status int, value string) {
	_, body := httpx.Marshal(status, map[string]string{"status": value}, string(c.Response.Header.Peek("X-Request-ID")))
	c.Response.Header.Set("Content-Type", "application/json; charset=utf-8")
	c.SetStatusCode(status)
	c.Response.SetBody(body)
}
