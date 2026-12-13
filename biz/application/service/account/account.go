package account

import (
	"context"
	"strconv"

	"github.com/google/wire"

	api "github.com/everfid-ever/pnl-engine/biz/application/dto/account"
	"github.com/everfid-ever/pnl-engine/biz/application/dto/base"
	"github.com/everfid-ever/pnl-engine/biz/application/internal"
	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
)

type IAccountService interface {
	CreateAccount(context.Context, *api.CreateAccountReq) (*api.CreateAccountResp, error)
	ListAccounts(context.Context, *api.ListAccountsReq) (*api.ListAccountsResp, error)
}

// AccountService 只做账户请求绑定和响应组装，账户唯一性与上限由仓储原子处理。
type AccountService struct{ PortfolioDomain portfolio.IPortfolioDomain }

var _ IAccountService = (*AccountService)(nil)
var AccountServiceSet = wire.NewSet(wire.Struct(new(AccountService), "*"), wire.Bind(new(IAccountService), new(*AccountService)))

func (s *AccountService) CreateAccount(ctx context.Context, req *api.CreateAccountReq) (*api.CreateAccountResp, error) {
	if _, err := internal.Parameters(req, ""); err != nil {
		return nil, err
	}
	b, err := internal.Body(req)
	if err != nil {
		return nil, err
	}
	m, err := internal.Object(b, "account_id name", "account_id name", "")
	if err != nil {
		return nil, err
	}
	id, err := internal.StringField(m, "account_id", "")
	if err != nil {
		return nil, err
	}
	name, err := internal.StringField(m, "name", "")
	if err != nil {
		return nil, err
	}
	// 创建按 account_id 幂等：同名重试返回已有账户（200），
	// 新账户返回 201；是否计入账户上限由领域/仓储统一判断。
	account, created, err := s.PortfolioDomain.CreateAccount(ctx, id, name)
	if err != nil {
		return nil, err
	}
	status := int32(200)
	if created {
		status = 201
	}
	// Meta 携带当前数据/规则版本和分配策略，客户端可据此判断是否需要重新取配置。
	meta := &base.Meta{DataVersion: strconv.FormatUint(account.DataVersion, 10), RulesVersion: account.RulesVersion}
	rules, _ := s.PortfolioDomain.Configuration()

	meta.RulesDigest = &account.RulesDigest
	policy := rules.TradeAllocation.Policy
	meta.AllocationPolicy = &policy

	return &api.CreateAccountResp{
		Data: &api.Account{
			AccountID:   account.ID,
			Name:        account.Name,
			DataVersion: strconv.FormatUint(account.DataVersion, 10),
			CreatedAt:   internal.UTC(account.CreatedAt),
		},
		Meta:       meta,
		HTTPStatus: status,
	}, nil
}

func (s *AccountService) ListAccounts(ctx context.Context, req *api.ListAccountsReq) (*api.ListAccountsResp, error) {
	if _, err := internal.Parameters(req, ""); err != nil {
		return nil, err
	}
	accounts, err := s.PortfolioDomain.ListAccounts(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]*api.Account, 0, len(accounts))
	for _, account := range accounts {
		items = append(items, &api.Account{
			AccountID:   account.ID,
			Name:        account.Name,
			DataVersion: strconv.FormatUint(account.DataVersion, 10),
			CreatedAt:   internal.UTC(account.CreatedAt),
		})
	}
	return &api.ListAccountsResp{Data: &api.AccountListData{Items: items}, Meta: &base.Meta{}}, nil
}
