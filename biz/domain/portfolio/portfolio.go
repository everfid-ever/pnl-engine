package portfolio

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
	"github.com/everfid-ever/pnl-engine/pkg/errorx"
	"github.com/everfid-ever/pnl-engine/types/errno"
)

type Limits struct {
	Accounts, EventsPerBatch, PricesPerBatch       int
	EventRecordsPerAccount, PriceRecordsPerAccount int
	ProjectionRowsPerAccount                       int
}

func DefaultLimits() Limits { return Limits{100, 500, 1000, 10000, 100000, 100000} }

// 领域错误只携带业务分类，不包含 HTTP 状态或数据库驱动消息。
type Error = errorx.Error

// classify 把仓储/计算内核错误归并为稳定的领域错误码。
// 已经带业务分类的错误原样返回，上下文取消也保留，其余统一映射为内部或可用性错误。
func classify(err error) error {
	if err == nil {
		return nil
	}
	var own *Error
	if errors.As(err, &own) {
		return err
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	var core *pnl.Error
	if errors.As(err, &core) {
		code := errno.Code(errno.CodeValidationFailed)
		switch core.Reason {
		case errno.ReasonInputConflict:
			code = errno.CodeInputConflict
		case errno.ReasonRevisionConflict:
			code = errno.CodeRevisionConflict
		case errno.ReasonInvalidSparseState:
			code = errno.CodeIntegrity
		case errno.ReasonProjectionRows, errno.ReasonCheckpointSize:
			code = errno.CodeLimitExceeded
		}
		return errorx.Wrap(code, core.Reason, core.Field, core.EventID, err)
	}
	code, reason := errno.Code(errno.CodeInternalError), errno.Reason(errno.ReasonStorageOrCalculationFailure)
	switch {
	case errors.Is(err, ErrNotFound):
		code, reason = errno.CodeNotFound, errno.ReasonAccount
	case errors.Is(err, ErrAccountExists):
		code, reason = errno.CodeAccountConflict, errno.ReasonNameMismatch
	case errors.Is(err, ErrAccountLimit):
		code, reason = errno.CodeLimitExceeded, errno.ReasonAccounts
	case errors.Is(err, ErrUnavailable):
		code, reason = errno.CodeUnavailable, errno.ReasonStorage
	}
	return errorx.Wrap(code, reason, "", "", err)
}

type PortfolioDomain struct {
	storage      IPortfolioRepository
	engine       pnl.ICalculator
	limits       Limits
	rulesVersion string
	rulesDigest  string
	rules        pnl.Rules
	now          func() time.Time
}

func New(storage IPortfolioRepository, rules pnl.Rules, limits Limits, now func() time.Time) (*PortfolioDomain, error) {
	if storage == nil || now == nil {
		return nil, fmt.Errorf("storage and clock are required")
	}
	if limits.Accounts <= 0 || limits.EventsPerBatch <= 0 || limits.PricesPerBatch <= 0 || limits.EventRecordsPerAccount <= 0 || limits.PriceRecordsPerAccount <= 0 || limits.ProjectionRowsPerAccount <= 0 {
		return nil, fmt.Errorf("limits must be positive")
	}
	normalized, err := pnl.NormalizedRules(rules)
	if err != nil {
		return nil, err
	}
	engine, err := pnl.New(normalized)
	if err != nil {
		return nil, err
	}
	digest, err := pnl.RulesDigest(normalized)
	if err != nil {
		return nil, err
	}
	return &PortfolioDomain{storage: storage, engine: engine, limits: limits, rulesVersion: normalized.Version, rulesDigest: digest, rules: normalized, now: now}, nil
}

var accountSyntax = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)

func checkAccount(id string) error {
	if !accountSyntax.MatchString(id) {
		return errorx.New(errno.CodeInvalidRequest, errno.ReasonInvalidAccountID, "account_id", "")
	}
	return nil
}
func (s *PortfolioDomain) clock() (time.Time, error) {
	t := s.now().UTC().Truncate(time.Microsecond)
	if t.Year() < 1000 || t.Year() > 9999 {
		return time.Time{}, errorx.New(errno.CodeInternalError, errno.ReasonInvalidClock, "", "")
	}
	return t, nil
}

// CreateAccount 幂等创建账户：仓储原子处理同 ID 重试和全局数量上限，
// 领域层只校验标识/名称并确认新快照已达到可查询状态。
func (s *PortfolioDomain) CreateAccount(ctx context.Context, id, name string) (Account, bool, error) {
	if err := ctx.Err(); err != nil {
		return Account{}, false, err
	}
	if err := checkAccount(id); err != nil {
		return Account{}, false, err
	}
	name = strings.TrimSpace(name)
	if !utf8.ValidString(name) || utf8.RuneCountInString(name) < 1 || utf8.RuneCountInString(name) > 128 {
		return Account{}, false, errorx.New(errno.CodeInvalidRequest, errno.ReasonInvalidAccountName, "name", "")
	}
	now, err := s.clock()
	if err != nil {
		return Account{}, false, err
	}
	a, created, err := s.storage.CreateAccount(ctx, Account{ID: id, Name: name, RulesVersion: s.rulesVersion, RulesDigest: s.rulesDigest, CreatedAt: now}, s.limits.Accounts)
	if err != nil {
		return a, created, classify(err)
	}
	if err := s.ready(Snapshot{Account: a}, id); err != nil {
		return Account{}, false, err
	}
	return a, created, nil
}
func (s *PortfolioDomain) ListAccounts(ctx context.Context) ([]Account, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	accounts, err := s.storage.ListAccounts(ctx)
	if err != nil {
		return nil, classify(err)
	}
	copy := append([]Account{}, accounts...)
	sort.Slice(copy, func(i, j int) bool { return copy[i].ID < copy[j].ID })
	return copy, nil
}
func (s *PortfolioDomain) readyAccount(account Account, id string) error {
	if account.ID != id {
		return errorx.New(errno.CodeInternalError, errno.ReasonInvalidSnapshot, "account_id", "")
	}
	if account.DataVersion != account.ProjectedVersion || account.RulesVersion != s.rulesVersion || account.RulesDigest != s.rulesDigest {
		return errorx.New(errno.CodeUnavailable, errno.ReasonRulesOrProjectionNotReady, "", "")
	}
	return nil
}

// ready 校验账户是否可安全查询：投影版本必须追平数据版本，
// 规则身份必须与当前进程一致；稀疏投影还要求每个已配置资产都有初始边界状态。
func (s *PortfolioDomain) ready(snapshot Snapshot, id string) error {
	if err := s.readyAccount(snapshot.Account, id); err != nil {
		return err
	}
	if snapshot.Projection.From != nil {
		if snapshot.Projection.SchemaVersion != 2 {
			return errorx.New(errno.CodeUnavailable, errno.ReasonRulesOrProjectionNotReady, "", "")
		}
		if snapshot.Sparse {
			initial := map[string]bool{}
			for _, v := range snapshot.AssetStates {
				if _, ok := s.rules.Assets[v.Asset]; !ok {
					return errorx.New(errno.CodeUnavailable, errno.ReasonRulesOrProjectionNotReady, "", "")
				}
				if v.State.AsOf.Equal(*snapshot.Projection.From) {
					initial[v.Asset] = true
				}
			}
			if len(initial) != len(s.rules.Assets) {
				return errorx.New(errno.CodeUnavailable, errno.ReasonRulesOrProjectionNotReady, "", "")
			}
		}

	}
	return nil
}

// snapshot 是所有读取路径的统一入口；仓储负责一致性读取，这里补业务就绪校验。
func (s *PortfolioDomain) snapshot(ctx context.Context, id string) (Snapshot, error) {
	if err := checkAccount(id); err != nil {
		return Snapshot{}, err
	}
	snap, err := s.storage.Snapshot(ctx, id)
	if err != nil {
		return Snapshot{}, classify(err)
	}
	if err := s.ready(snap, id); err != nil {
		return Snapshot{}, err
	}
	return snap, nil
}

// rawInput 把已存记录和本批新增记录摊平成纯计算输入；
// 它只读取内容，不改变记录顺序或身份。
func rawInput(snapshot Snapshot, events []EventRecord, prices []PriceRecord) ([]pnl.Event, []pnl.Price) {
	ev := make([]pnl.Event, 0, len(snapshot.Events)+len(events))
	for _, r := range snapshot.Events {
		ev = append(ev, r.Event)
	}
	for _, r := range events {
		ev = append(ev, r.Event)
	}
	pr := make([]pnl.Price, 0, len(snapshot.Prices)+len(prices))
	for _, r := range snapshot.Prices {
		pr = append(pr, r.Price)
	}
	for _, r := range prices {
		pr = append(pr, r.Price)
	}
	return ev, pr
}
