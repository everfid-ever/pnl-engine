package service

import (
	"context"

	"github.com/everfid-ever/pnl-engine/biz/application/convert"
	"github.com/everfid-ever/pnl-engine/biz/application/dto"
	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
)

type IAccountService interface {
	CreateAccount(context.Context, string, string) (dto.Account, bool, error)
	ListAccounts(context.Context) ([]dto.Account, error)
}
type AccountService struct{ Domain portfolio.IPortfolioDomain }

var _ IAccountService = (*AccountService)(nil)

func (s *AccountService) CreateAccount(ctx context.Context, id, name string) (dto.Account, bool, error) {
	v, created, err := s.Domain.CreateAccount(ctx, id, name)
	if err != nil {
		return dto.Account{}, false, err
	}
	out, err := convert.FromAccount(v)
	return out, created, err
}
func (s *AccountService) ListAccounts(ctx context.Context) ([]dto.Account, error) {
	v, err := s.Domain.ListAccounts(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]dto.Account, len(v))
	for i, row := range v {
		out[i], err = convert.FromAccount(row)
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}
