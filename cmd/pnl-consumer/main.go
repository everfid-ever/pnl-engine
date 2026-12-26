package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/adaptor/kafka"
	"github.com/everfid-ever/pnl-engine/biz/application"
	"github.com/everfid-ever/pnl-engine/biz/conf"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := run(ctx, logger); err != nil && !errors.Is(err, context.Canceled) {
		logger.Error("consumer stopped", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, logger *slog.Logger) error {
	brokers := strings.Split(os.Getenv("PNL_KAFKA_BROKERS"), ",")
	for i, broker := range brokers {
		brokers[i] = strings.TrimSpace(broker)
		if brokers[i] == "" {
			return fmt.Errorf("PNL_KAFKA_BROKERS requires a comma-separated list of brokers")
		}
	}
	dsn := os.Getenv("PNL_MYSQL_DSN")
	if dsn == "" {
		return fmt.Errorf("PNL_MYSQL_DSN is required")
	}
	rules, err := conf.LoadRules(os.Getenv("PNL_RULES_FILE"))
	if err != nil {
		return err
	}

	// 独立消费者只需要已装配的导入服务，无需启动 HTTP 或发布进程单例。
	connectCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	provider, cleanup, err := application.NewProvider(connectCtx, conf.Config{DSN: dsn, Rules: rules})
	cancel()
	if err != nil {
		return err
	}
	defer cleanup()
	return kafka.Run(ctx, brokers, provider.IngestService, logger)
}
