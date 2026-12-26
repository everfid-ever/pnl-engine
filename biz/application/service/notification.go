package service

import (
	"context"
	"strconv"
	"time"

	"github.com/google/wire"

	api "github.com/everfid-ever/pnl-engine/biz/application/dto/pnl_api"
	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
)

type INotificationService interface {
	Watch(context.Context, string, func(*api.Notification) error) error
}

type NotificationService struct {
	PortfolioDomain portfolio.IPortfolioDomain
}

var _ INotificationService = (*NotificationService)(nil)
var NotificationServiceSet = wire.NewSet(wire.Struct(new(NotificationService), "*"), wire.Bind(new(INotificationService), new(*NotificationService)))

// Watch 每次连接都先同步当前版本。HTTP、CSV 和独立 Kafka 消费进程
// 共用数据库发布头，漏掉多个版本时合并为一次刷新。
func (s *NotificationService) Watch(ctx context.Context, id string, send func(*api.Notification) error) error {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	var after *uint64
	for {
		readCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		current, err := s.PortfolioDomain.Publication(readCtx, id, after)
		cancel()
		if err != nil {
			return err
		}
		version := current.Account.DataVersion
		if after == nil || version > *after {
			message := &api.Notification{
				Type:         "pnl_snapshot",
				AccountID:    current.Account.ID,
				DataVersion:  strconv.FormatUint(version, 10),
				RulesVersion: current.Account.RulesVersion,
			}
			if after != nil {
				message.Type = "pnl_changed"
				if current.AffectedFrom != nil {
					from := utc(*current.AffectedFrom)
					message.AffectedFrom = &from
				}
			}
			if err := send(message); err != nil {
				return err
			}
			// 只有写帧成功才推进本连接的游标。
			after = &version
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}
