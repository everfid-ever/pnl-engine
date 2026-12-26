package controller

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"sync"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/hertz-contrib/websocket"

	"github.com/everfid-ever/pnl-engine/biz/application"
	api "github.com/everfid-ever/pnl-engine/biz/application/dto/pnl_api"
	"github.com/everfid-ever/pnl-engine/pkg/errorx"
	"github.com/everfid-ever/pnl-engine/pkg/httpx"
	"github.com/everfid-ever/pnl-engine/pkg/jsonstrict"
	"github.com/everfid-ever/pnl-engine/types/errno"
)

// NotificationStream 保留普通 GET 的原有响应。只有通过握手检查的连接才可升级。
func NotificationStream(ctx context.Context, c *app.RequestContext) {
	if len(c.Request.Body()) != 0 || len(c.Request.Header.Peek("Transfer-Encoding")) > 0 {
		httpx.PostProcess(ctx, c, nil, errorx.New(errno.CodeInvalidRequest, errno.ReasonInvalidFormat, "body", ""))
		return
	}
	query, err := url.ParseQuery(string(c.Request.URI().QueryString()))
	value, upgrade := c.Get(httpx.ContextStreamAccess)
	id := query.Get("account_id")
	if err != nil || len(query) > 1 || len(query) == 1 && len(query["account_id"]) != 1 || upgrade && id == "" {
		httpx.PostProcess(ctx, c, nil, errorx.New(errno.CodeInvalidRequest, errno.ReasonInvalidFormat, "query", ""))
		return
	}
	if !upgrade {
		httpx.PostProcess(ctx, c, nil, errorx.New(errno.CodeNotImplemented, "M3_REQUIRED", "", ""))
		return
	}

	// Hertz 在 handler 返回后才执行 hijack。只捕获独立值，避免访问已回收的请求上下文。
	access := value.(httpx.StreamAccess)
	transport := c.GetConn()
	notifications := application.Get().NotificationService
	upgrader := websocket.HertzUpgrader{
		CheckOrigin: func(*app.RequestContext) bool { return true }, // Auth 已校验完整 Origin。
		Error: func(c *app.RequestContext, _ int, _ error) {
			httpx.PostProcess(ctx, c, nil, errorx.New(errno.CodeInvalidRequest, errno.ReasonInvalidFormat, "upgrade", ""))
		},
	}
	_ = upgrader.Upgrade(c, func(conn *websocket.Conn) {
		ctx, cancel := context.WithCancel(access.Lifetime)
		defer cancel()
		// netpoll 的 SetReadDeadline 不可用，使用 Hertz 原生超时与绝对认证期限。
		if err := transport.SetWriteTimeout(5 * time.Second); err != nil {
			return
		}
		conn.SetReadLimit(1024)
		if access.Verify != nil {
			if err := transport.SetReadTimeout(5 * time.Second); err != nil {
				return
			}
			timer := time.AfterFunc(5*time.Second, func() { _ = transport.Close() })
			ok := authenticate(conn, access.Verify)
			if !timer.Stop() || !ok {
				_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.ClosePolicyViolation, ""), time.Now().Add(time.Second))
				return
			}
		}
		if err := transport.SetReadTimeout(45 * time.Second); err != nil {
			return
		}

		// 读循环处理控制帧和断线。业务帧只由 Watch 写入，避免并发写。
		var workers sync.WaitGroup
		workers.Add(2)
		defer func() {
			// 先停止心跳并解除阻塞的读，再允许 Hertz 回收 hijack 连接。
			cancel()
			_ = transport.Close()
			workers.Wait()
		}()
		go func() {
			defer workers.Done()
			defer cancel()
			// ReadMessage 内部处理 Ping/Pong，返回业务帧表示客户端违反订阅协议。
			if _, _, err := conn.ReadMessage(); err == nil {
				_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.ClosePolicyViolation, ""), time.Now().Add(time.Second))
			}
		}()
		go func() {
			defer workers.Done()
			heartbeat := time.NewTicker(20 * time.Second)
			defer heartbeat.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-heartbeat.C:
					if err := conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(5*time.Second)); err != nil {
						cancel()
						return
					}
				}
			}
		}()
		err := notifications.Watch(ctx, id, func(message *api.Notification) error {
			return conn.WriteJSON(message)
		})
		if ctx.Err() != nil {
			return
		}
		code := websocket.CloseInternalServerErr
		var failure *errorx.Error
		if errors.As(err, &failure) && (failure.Code == errno.CodeInvalidRequest || failure.Code == errno.CodeNotFound) {
			code = websocket.ClosePolicyViolation
		}
		_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(code, ""), time.Now().Add(time.Second))
	})
}

func authenticate(conn *websocket.Conn, verify func(string) bool) bool {
	kind, body, err := conn.ReadMessage()
	if err != nil || kind != websocket.TextMessage || jsonstrict.Validate(body, false) != nil {
		return false
	}
	fields, err := jsonstrict.Object(body, []string{"type", "token"}, []string{"type", "token"})
	if err != nil {
		return false
	}
	var msg api.Authenticate
	return json.Unmarshal(fields["type"], &msg.Type) == nil && msg.Type == "authenticate" &&
		json.Unmarshal(fields["token"], &msg.Token) == nil && verify(msg.Token)
}
