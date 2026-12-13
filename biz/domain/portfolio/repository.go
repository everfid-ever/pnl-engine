// Package portfolio 维护账户业务规则，仓储接口由使用方定义。
// 具体仓储负责事务，不能反向调用金融计算器。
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
	// CreateAccount 原子处理同 ID 重试和账户数量上限。
	// 同名账户重试返回 created=false，即使账户总数已满也不算新增。
	CreateAccount(context.Context, Account, int) (account Account, created bool, err error)
	ListAccounts(context.Context) ([]Account, error)
	// Snapshot 返回一次一致性读取的独立数据，调用方可安全读取。
	Snapshot(context.Context, string) (Snapshot, error)
	// Update 先锁账户，再读取快照并执行纯内存回调；回调可重试且不得修改入参。
	// 新增输入、完整投影替换与账户版本在同一事务提交。
	// 没有新增记录时不得改结果、规则或版本；取消/失败不提交，事务对象不穿过仓储接口。
	Update(context.Context, string, func(Snapshot) (Change, error)) (WriteResult, error)
}
