package service

import (
	"context"

	"github.com/google/wire"

	api "github.com/everfid-ever/pnl-engine/biz/application/dto/account"
	"github.com/everfid-ever/pnl-engine/biz/application/dto/base"
	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
)

type IAccountService interface {
	CreateAccount(context.Context, *api.CreateAccountReq) (*api.CreateAccountResp, error)
	ListAccounts(context.Context, *api.ListAccountsReq) (*api.ListAccountsResp, error)
}
type AccountService struct{ PortfolioDomain portfolio.IPortfolioDomain }

var _ IAccountService = (*AccountService)(nil)
var AccountServiceSet = wire.NewSet(wire.Struct(new(AccountService), "*"), wire.Bind(new(IAccountService), new(*AccountService)))

func (s *AccountService) CreateAccount(ctx context.Context, req *api.CreateAccountReq) (*api.CreateAccountResp, error) {
	if _, err := parameters(req, ""); err != nil {
		return nil, err
	}
	b, err := requestBody(req)
	if err != nil {
		return nil, err
	}
	m, err := object(b, "account_id name", "account_id name", "")
	if err != nil {
		return nil, err
	}
	id, err := stringField(m, "account_id", "")
	if err != nil {
		return nil, err
	}
	name, err := stringField(m, "name", "")
	if err != nil {
		return nil, err
	}
	account, created, err := s.PortfolioDomain.CreateAccount(ctx, id, name)
	if err != nil {
		return nil, err
	}
	status := int32(200)
	if created {
		status = 201
	}
	meta := versionMeta(account.DataVersion, account.RulesVersion, "")
	rules, _ := s.PortfolioDomain.Configuration()
	if rules.TradeAllocation != nil {
		meta.RulesDigest = &account.RulesDigest
		policy := rules.TradeAllocation.Policy
		meta.AllocationPolicy = &policy
	}
	return &api.CreateAccountResp{Data: accountDTO(account), Meta: meta, HTTPStatus: status}, nil
}

func (s *AccountService) ListAccounts(ctx context.Context, req *api.ListAccountsReq) (*api.ListAccountsResp, error) {
	if _, err := parameters(req, ""); err != nil {
		return nil, err
	}
	accounts, err := s.PortfolioDomain.ListAccounts(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]*api.Account, 0, len(accounts))
	for _, account := range accounts {
		items = append(items, accountDTO(account))
	}
	return &api.ListAccountsResp{Data: &api.AccountListData{Items: items}, Meta: &base.Meta{}}, nil
}
