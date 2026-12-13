package provider

import (
	"context"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/google/wire"

	"github.com/everfid-ever/pnl-engine/biz/application/service/account"
	"github.com/everfid-ever/pnl-engine/biz/application/service/analysis"
	"github.com/everfid-ever/pnl-engine/biz/application/service/config"
	"github.com/everfid-ever/pnl-engine/biz/application/service/ingest"
	"github.com/everfid-ever/pnl-engine/biz/application/service/maintenance"
	"github.com/everfid-ever/pnl-engine/biz/conf"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
	"github.com/everfid-ever/pnl-engine/biz/infra/mapper/mysql"
)

type Provider struct {
	Config             conf.Config
	Mapper             *mysql.Store
	AccountService     account.IAccountService
	ConfigService      config.IConfigService
	IngestService      ingest.IIngestService
	AnalysisService    analysis.IAnalysisService
	MaintenanceService maintenance.IMaintenanceService
}

var active atomic.Pointer[Provider]

// Init 发布启动时构建的依赖图，只在开始处理请求前调用一次。
func Init(p *Provider) {
	if p == nil {
		panic("provider is required")
	}
	active.Store(p)
}

func Get() *Provider {
	p := active.Load()
	if p == nil {
		panic("provider not initialized")
	}
	return p
}

func OpenMapper(ctx context.Context, c conf.Config) (*mysql.Store, func(), error) {
	s, err := mysql.Open(ctx, c.DSN)
	if err != nil {
		return nil, nil, fmt.Errorf("cannot connect MySQL; check PNL_MYSQL_DSN and database availability")
	}
	return s, func() { _ = s.Close() }, nil
}
func Rules(c conf.Config) pnl.Rules { return c.Rules }
func Limits() portfolio.Limits      { return portfolio.DefaultLimits() }
func Clock() func() time.Time       { return time.Now }

var ApplicationSet = wire.NewSet(account.AccountServiceSet, config.ConfigServiceSet, ingest.IngestServiceSet, analysis.AnalysisServiceSet, maintenance.MaintenanceServiceSet)
var DomainSet = portfolio.DomainSet
var InfrastructureSet = wire.NewSet(OpenMapper, Rules, Limits, Clock, wire.Bind(new(portfolio.IPortfolioRepository), new(*mysql.Store)), wire.Bind(new(maintenance.IMaintenanceMapper), new(*mysql.Store)))
var AllProvider = wire.NewSet(ApplicationSet, DomainSet, InfrastructureSet, wire.Struct(new(Provider), "*"))
