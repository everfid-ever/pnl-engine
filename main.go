package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"

	"github.com/everfid-ever/pnl-engine/biz/adaptor/middleware"
	"github.com/everfid-ever/pnl-engine/biz/conf"
	"github.com/everfid-ever/pnl-engine/pkg/errorx"
	"github.com/everfid-ever/pnl-engine/pkg/httpx"
	"github.com/everfid-ever/pnl-engine/provider"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if len(os.Args) != 1 {
		fmt.Fprintln(os.Stderr, "usage: pnl-engine (configuration via PNL_* environment variables)")
		os.Exit(1)
	}
	c, err := conf.Load(os.Getenv)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := run(ctx, c, logger); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// run 装配 Provider 与 Hertz 服务器，并在收到终止信号时优雅关闭。
func run(ctx context.Context, c conf.Config, logger *slog.Logger) error {
	connectCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	p, cleanup, err := provider.NewProvider(connectCtx, c)
	cancel()
	if err != nil {
		return err
	}
	defer cleanup()
	provider.Init(p)

	h := server.New(
		server.WithHostPorts(c.Address),
		server.WithRedirectTrailingSlash(false),
		server.WithRedirectFixedPath(false),
		server.WithHandleMethodNotAllowed(false),
		server.WithUnescapePathValues(true),
		server.WithDisablePrintRoute(true),
		server.WithReadTimeout(10*time.Second),
		server.WithWriteTimeout(c.RequestTimeout+5*time.Second),
		server.WithIdleTimeout(60*time.Second),
		server.WithExitWaitTime(c.ShutdownTimeout),
		// 请求体业务上限由 httpx.BindAndValidate 按统一错误信封拒绝；
		// Hertz 层保留更宽的上限，避免先于业务校验返回非契约响应。
		server.WithMaxRequestBodySize(int(httpx.BodyBytes)*4),
	)
	h.NoRoute(func(ctx context.Context, c *app.RequestContext) {
		httpx.PostProcess(ctx, c, nil, nil, errorx.New(errorx.CodeRouteNotFound, httpx.ReasonRoute, "", ""))
	})
	// 中间件顺序：请求 ID → 超时 → 审计 → panic 恢复 → 认证 → 路径守卫。
	// 审计位于外层，能够记录认证失败或 panic 之后的最终响应。
	h.Use(
		middleware.RequestID(),
		middleware.Timeout(c.RequestTimeout),
		middleware.AccessLog(logger),
		middleware.Recover(),
		middleware.Auth(sha256.Sum256([]byte(c.Token))),
		middleware.Guard(),
	)
	register(h)

	logger.Info("http server started", "address", c.Address, "rules_version", c.Rules.Version)
	errCh := make(chan error, 1)
	started := make(chan struct{})
	h.OnRun = append(h.OnRun, func(context.Context) error {
		close(started)
		return nil
	})
	go func() { errCh <- h.Run() }()

	select {
	case <-started:
	case err := <-errCh:
		if err != nil {
			return fmt.Errorf("HTTP server failed")
		}
		return nil
	}

	select {
	case err := <-errCh:
		if err != nil {
			return fmt.Errorf("HTTP server failed")
		}
		return nil
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), c.ShutdownTimeout)
		defer cancel()
		if err := h.Shutdown(shutdownCtx); err != nil {
			_ = h.Close()
			<-errCh
			return fmt.Errorf("HTTP shutdown deadline exceeded")
		}
		<-errCh
		logger.Info("http server stopped")
		return nil
	}
}
