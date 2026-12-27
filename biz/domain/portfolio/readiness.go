package portfolio

import (
	"context"

	"github.com/everfid-ever/pnl-engine/pkg/errorx"
	"github.com/everfid-ever/pnl-engine/types/errno"
)

type IReadinessRepository interface {
	Check(context.Context) error
	ReadinessSnapshot(context.Context, string) (Snapshot, error)
}

// Ready 先确认存储迁移已完成，再逐个账户读取并校验发布头、输入和投影；
// 任一账户未就绪都会让整个实例报告 not_ready，避免把不完整结果暴露给查询。
func (s *PortfolioDomain) Ready(ctx context.Context) error {
	storage, ok := s.storage.(IReadinessRepository)
	if !ok {
		return errorx.New(errno.CodeUnsupportedOperation, errno.ReasonReadinessUnsupported, "", "")
	}
	if err := storage.Check(ctx); err != nil {
		return classify(err)
	}
	accounts, err := s.ListAccounts(ctx)
	if err != nil {
		return err
	}
	for _, a := range accounts {
		if err := checkAccount(a.ID); err != nil {
			return err
		}
		snap, err := storage.ReadinessSnapshot(ctx, a.ID)
		if err != nil {
			return classify(err)
		}
		if err := s.ready(snap, a.ID); err != nil {
			return err
		}
	}
	return ctx.Err()
}
