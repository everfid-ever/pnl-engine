package portfolio

import (
	"context"
	"time"

	"github.com/everfid-ever/pnl-engine/pkg/errorx"
	"github.com/everfid-ever/pnl-engine/types/errno"
)

// Publication 仅描述已提交版本和相对上次推送的最早影响时点。
type Publication struct {
	Account      Account
	AffectedFrom *time.Time
}

type IPublicationRepository interface {
	Publication(context.Context, string, *uint64) (Publication, error)
}

// Publication 读取通知所需的发布头。分析接口仍通过 Snapshot 校验完整内容。
func (s *PortfolioDomain) Publication(ctx context.Context, id string, after *uint64) (Publication, error) {
	if err := checkAccount(id); err != nil {
		return Publication{}, err
	}
	repo, ok := s.storage.(IPublicationRepository)
	if !ok {
		return Publication{}, errorx.New(errno.CodeUnsupportedOperation, errno.ReasonReadinessUnsupported, "", "")
	}
	current, err := repo.Publication(ctx, id, after)
	if err != nil {
		return Publication{}, classify(err)
	}
	if err := s.readyAccount(current.Account, id); err != nil {
		return Publication{}, err
	}
	if after != nil && current.Account.DataVersion < *after {
		return Publication{}, errorx.New(errno.CodeIntegrity, errno.ReasonInvalidSnapshot, "data_version", "")
	}
	return current, nil
}
