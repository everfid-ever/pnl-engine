// Package provider is the single production composition root.
package provider

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/adaptor/controller/pnlapi"
	"github.com/everfid-ever/pnl-engine/biz/application/convert"
	"github.com/everfid-ever/pnl-engine/biz/application/dto"
	"github.com/everfid-ever/pnl-engine/biz/application/service"
	"github.com/everfid-ever/pnl-engine/biz/conf"
	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
	"github.com/everfid-ever/pnl-engine/biz/infra/mapper/mysql"
)

type Provider struct {
	HTTP     http.Handler
	Services *service.Services
	mapper   *mysql.Store
}

func (p *Provider) Close() error { return p.mapper.Close() }
func New(ctx context.Context, c conf.Config, logger *slog.Logger) (*Provider, error) {
	s, err := mysql.Open(ctx, c.DSN)
	if err != nil {
		return nil, fmt.Errorf("cannot connect MySQL; check PNL_MYSQL_DSN and database availability")
	}
	ok := false
	defer func() {
		if !ok {
			_ = s.Close()
		}
	}()
	domain, err := portfolio.New(s, c.Rules, portfolio.DefaultLimits(), time.Now)
	if err != nil {
		return nil, fmt.Errorf("invalid service configuration")
	}
	services := service.New(domain)
	services.IMaintenanceService = &service.MaintenanceService{Domain: domain, Database: s}
	handler, err := pnlapi.New(services, c.Token, logger)
	if err != nil {
		return nil, err
	}
	ok = true
	return &Provider{handler, services, s}, nil
}

type Maintenance struct {
	Service service.IMaintenanceService
	mapper  *mysql.Store
}

func (p *Maintenance) Close() error { return p.mapper.Close() }
func NewMaintenance(ctx context.Context, dsn string, rules *dto.Rules) (*Maintenance, error) {
	s, err := mysql.Open(ctx, dsn)
	if err != nil {
		return nil, err
	}
	var domain portfolio.IPortfolioDomain
	if rules != nil {
		r, err := convert.ToRules(*rules)
		if err != nil {
			_ = s.Close()
			return nil, err
		}
		domain, err = portfolio.New(s, r, portfolio.DefaultLimits(), time.Now)
		if err != nil {
			_ = s.Close()
			return nil, fmt.Errorf("invalid service configuration")
		}
	}
	return &Maintenance{&service.MaintenanceService{Domain: domain, Database: s}, s}, nil
}
func DefaultRules() dto.Rules { r, _ := convert.FromRules(pnl.DefaultRules()); return r }
func ValidateRules(r dto.Rules) error {
	v, err := convert.ToRules(r)
	if err != nil {
		return err
	}
	_, err = pnl.New(v)
	return err
}
func NewOffline(r dto.Rules) (service.IOfflineService, error) {
	v, err := convert.ToRules(r)
	if err != nil {
		return nil, err
	}
	engine, err := pnl.New(v)
	if err != nil {
		return nil, err
	}
	return &service.OfflineService{Calculator: engine}, nil
}
