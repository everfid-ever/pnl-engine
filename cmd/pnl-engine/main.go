package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/everfid-ever/pnl-engine/internal/httpapi"
	"github.com/everfid-ever/pnl-engine/internal/service"
	"github.com/everfid-ever/pnl-engine/internal/store"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if len(os.Args) != 1 {
		fmt.Fprintln(os.Stderr, "usage: pnl-engine (configuration via PNL_* environment variables)")
		os.Exit(1)
	}
	c, err := loadConfig(os.Getenv)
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
func run(ctx context.Context, c config, logger *slog.Logger) error {
	connectCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	s, err := store.Open(connectCtx, c.DSN)
	cancel()
	if err != nil {
		return fmt.Errorf("cannot connect MySQL; check PNL_MYSQL_DSN and database availability")
	}
	defer s.Close()
	svc, err := service.New(s, c.Rules, service.DefaultLimits(), time.Now)
	if err != nil {
		return fmt.Errorf("invalid service configuration")
	}
	api, err := httpapi.New(svc, c.Token, logger)
	if err != nil {
		return err
	}
	listener, err := net.Listen("tcp", c.Address)
	if err != nil {
		return fmt.Errorf("cannot listen on PNL_ADDR")
	}
	defer listener.Close()
	base, cancelRequests := context.WithCancel(context.Background())
	defer cancelRequests()
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestCtx, cancel := context.WithTimeout(r.Context(), c.RequestTimeout)
		defer cancel()
		api.ServeHTTP(w, r.WithContext(requestCtx))
	}), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: c.RequestTimeout + 5*time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 32 << 10, BaseContext: func(net.Listener) context.Context { return base }, ErrorLog: slog.NewLogLogger(logger.Handler(), slog.LevelError)}
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	logger.Info("http server started", "address", listener.Addr().String(), "rules_version", c.Rules.Version)
	select {
	case err := <-done:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return fmt.Errorf("HTTP server failed")
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), c.ShutdownTimeout)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			cancelRequests()
			_ = server.Close()
			<-done
			return fmt.Errorf("HTTP shutdown deadline exceeded")
		}
		<-done
		logger.Info("http server stopped")
		return nil
	}
}
