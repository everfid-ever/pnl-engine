package portfolio

import (
	"context"
	"time"

	"github.com/google/wire"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
)

// IPortfolioDomain is the shared domain boundary consumed by all application services.
type IPortfolioDomain interface {
	CreateAccount(context.Context, string, string) (Account, bool, error)
	ListAccounts(context.Context) ([]Account, error)
	Configuration() (pnl.Rules, Limits)
	SupportsIncremental() bool
	Ready(context.Context) error
	ImportEvents(context.Context, string, []pnl.Event) (WriteResult, error)
	ImportPrices(context.Context, string, []pnl.Price) (WriteResult, error)
	Events(context.Context, string, EventQuery) (EventPage, error)
	Analyze(context.Context, string, Query) (AnalysisResult, error)
	Positions(context.Context, string, *time.Time) (PositionResult, error)
	Allocation(context.Context, string, *time.Time) (AllocationResult, error)
	Trades(context.Context, string, TradeQuery) (TradeResult, error)
	Daily(context.Context, string, Query, string) (DailyResult, error)
	RebuildProjection(context.Context, string) (WriteResult, error)
	VerifyRecovery(context.Context, string) (RecoveryResult, error)
}

var _ IPortfolioDomain = (*PortfolioDomain)(nil)

var DomainSet = wire.NewSet(New, wire.Bind(new(IPortfolioDomain), new(*PortfolioDomain)))
