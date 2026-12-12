// Package service owns application use cases. IPortfolioRepository is defined by its consumer;
// implementations own transactions and must never invoke financial calculators.
package portfolio

import (
	"context"
	"errors"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
)

var (
	ErrNotFound      = errors.New("account not found")
	ErrAccountExists = errors.New("account ID has a different name")
	ErrAccountLimit  = errors.New("account limit reached")
	ErrUnavailable   = errors.New("storage unavailable")
)

type Account struct {
	ID, Name                      string
	DataVersion, ProjectedVersion uint64
	RulesVersion                  string
	RulesDigest                   string
	CreatedAt                     time.Time
}
type EventRecord struct {
	Event       pnl.Event
	ContentHash [32]byte
	DataVersion uint64
	CreatedAt   time.Time
}
type PriceRecord struct {
	Price       pnl.Price
	ContentHash [32]byte
	DataVersion uint64
	CreatedAt   time.Time
}
type ProjectionHeader struct {
	SchemaVersion uint32
	From          *time.Time
	Through       time.Time
}
type Snapshot struct {
	Sparse      bool
	AssetStates []pnl.CheckpointAsset
	Account     Account
	Events      []EventRecord
	Prices      []PriceRecord
	Projection  ProjectionHeader
}
type Change struct {
	TailPlan          *TailPlan
	FallbackReason    string
	AcceptedAt        time.Time
	Events            []EventRecord
	Prices            []PriceRecord
	Duplicates        int
	TargetVersion     uint64
	RulesVersion      string
	ReplaceProjection bool
	Projection        pnl.Projection
}
type WriteResult struct {
	Execution                     *ExecutionStats
	RulesDigest, AllocationPolicy string
	Added, Duplicates             int
	DataVersion                   uint64
	RulesVersion                  string
}

type IPortfolioRepository interface {
	// CreateAccount resolves same-ID retries and checks the cap atomically.
	// Existing identical names return created=false even when the cap is full.
	CreateAccount(context.Context, Account, int) (account Account, created bool, err error)
	ListAccounts(context.Context) ([]Account, error)
	// Snapshot is one consistent read; it owns its data and is safe to read.
	Snapshot(context.Context, string) (Snapshot, error)
	// Update locks the account before loading the snapshot and running fn.
	// fn is pure memory work, may be retried, and must not modify its argument.
	// New inputs + full projection replacement + account versions commit together.
	// A no-new-record Change is a no-op: do not replace rows, advance versions, or
	// change rules. On cancellation/error nothing is committed. Never expose sql.Tx.
	Update(context.Context, string, func(Snapshot) (Change, error)) (WriteResult, error)
}
