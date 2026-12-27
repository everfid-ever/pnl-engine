package portfolio

import (
	"context"
	"time"

	"github.com/google/wire"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
)

// IPortfolioDomain 是各业务 Service 共用的账户领域边界。
type IPortfolioDomain interface {
	CreateAccount(context.Context, string, string) (Account, bool, error)
	ListAccounts(context.Context) ([]Account, error)
	Publication(context.Context, string, *uint64) (Publication, error)
	Configuration() (pnl.Rules, Limits)
	RulesDigest() string
	Limits() Limits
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
	Batch(context.Context, string) (BatchResult, error)
}

var _ IPortfolioDomain = (*PortfolioDomain)(nil)

var DomainSet = wire.NewSet(New, wire.Bind(new(IPortfolioDomain), new(*PortfolioDomain)))
