//go:build wireinject

package provider

import (
	"context"

	"github.com/google/wire"

	"github.com/everfid-ever/pnl-engine/biz/application/service"
	"github.com/everfid-ever/pnl-engine/biz/conf"
	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
)

func NewProvider(ctx context.Context, c conf.Config) (*Provider, func(), error) {
	wire.Build(AllProvider)
	return nil, nil, nil
}
func NewOfflineService(r pnl.Rules) (service.IOfflineService, error) {
	wire.Build(pnl.NewReference, wire.Bind(new(pnl.ICalculator), new(*pnl.Engine)), service.OfflineServiceSet)
	return nil, nil
}
