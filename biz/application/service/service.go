package service

import (
	"github.com/everfid-ever/pnl-engine/biz/application/convert"
	"github.com/everfid-ever/pnl-engine/biz/application/dto"
	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
	"github.com/everfid-ever/pnl-engine/pkg/errorx"
)

type Error = errorx.Error
type IAPIService interface {
	IAccountService
	IConfigService
	IIngestService
	IAnalysisService
}
type Services struct {
	IAccountService
	IConfigService
	IIngestService
	IAnalysisService
	IMaintenanceService
}

var _ IAPIService = (*Services)(nil)

// New assembles the application service group. Production callers use Provider.
func New(d portfolio.IPortfolioDomain) *Services {
	return &Services{&AccountService{d}, &ConfigService{d}, &IngestService{d}, &AnalysisService{d}, &MaintenanceService{Domain: d}}
}

// ParseDecimal adapts a validated wire string without exposing a domain type.
func ParseDecimal(s string) (dto.Decimal, error) {
	d, err := pnl.ParseDecimal(s)
	return dto.Decimal(d.String()), err
}

func ValidateHolding(v dto.Holding) error { _, err := convert.ToHolding(v); return err }
func ValidateTrade(v dto.Trade) error     { _, err := convert.ToTrade(v); return err }
