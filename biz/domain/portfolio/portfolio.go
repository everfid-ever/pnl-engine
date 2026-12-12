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
)

type Limits struct {
	Accounts, EventsPerBatch, PricesPerBatch       int
	EventRecordsPerAccount, PriceRecordsPerAccount int
	ProjectionRowsPerAccount                       int
}

func DefaultLimits() Limits { return Limits{100, 500, 1000, 10000, 100000, 100000} }

// Error carries business classification, never an HTTP status or driver message.
type Error = errorx.Error

func problem(code, reason, field, id string) error { return errorx.New(code, reason, field, id) }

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
		code := "VALIDATION_FAILED"
		switch core.Reason {
		case "INPUT_CONFLICT", "REVISION_CONFLICT":
			code = core.Reason
		case "INVALID_SPARSE_STATE":
			code = "UNAVAILABLE"
		case "PROJECTION_ROWS", "CHECKPOINT_SIZE":
			code = "LIMIT_EXCEEDED"
		}
		return errorx.Wrap(code, core.Reason, core.Field, core.EventID, err)
	}
	code, reason := "INTERNAL_ERROR", "STORAGE_OR_CALCULATION_FAILURE"
	switch {
	case errors.Is(err, ErrNotFound):
		code, reason = "NOT_FOUND", "ACCOUNT"
	case errors.Is(err, ErrAccountExists):
		code, reason = "ACCOUNT_EXISTS", "NAME_MISMATCH"
	case errors.Is(err, ErrAccountLimit):
		code, reason = "LIMIT_EXCEEDED", "ACCOUNTS"
	case errors.Is(err, ErrUnavailable):
		code, reason = "UNAVAILABLE", "STORAGE"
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
	engine, err := pnl.New(rules)
	if err != nil {
		return nil, err
	}
	digest, err := pnl.RulesDigest(rules)
	if err != nil {
		return nil, err
	}
	return &PortfolioDomain{storage: storage, engine: engine, limits: limits, rulesVersion: rules.Version, rulesDigest: digest, rules: pnl.CloneRules(rules), now: now}, nil
}

var accountSyntax = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)

func checkAccount(id string) error {
	if !accountSyntax.MatchString(id) {
		return problem("INVALID_REQUEST", "INVALID_ACCOUNT_ID", "account_id", "")
	}
	return nil
}
func (s *PortfolioDomain) clock() (time.Time, error) {
	t := s.now().UTC().Truncate(time.Microsecond)
	if t.Year() < 1000 || t.Year() > 9999 {
		return time.Time{}, problem("UNAVAILABLE", "INVALID_CLOCK", "", "")
	}
	return t, nil
}

func (s *PortfolioDomain) CreateAccount(ctx context.Context, id, name string) (Account, bool, error) {
	if err := ctx.Err(); err != nil {
		return Account{}, false, err
	}
	if err := checkAccount(id); err != nil {
		return Account{}, false, err
	}
	name = strings.TrimSpace(name)
	if !utf8.ValidString(name) || utf8.RuneCountInString(name) < 1 || utf8.RuneCountInString(name) > 128 {
		return Account{}, false, problem("INVALID_REQUEST", "INVALID_ACCOUNT_NAME", "name", "")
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
		return problem("INTERNAL_ERROR", "INVALID_SNAPSHOT", "account_id", "")
	}
	if account.DataVersion != account.ProjectedVersion || account.RulesVersion != s.rulesVersion || account.RulesDigest != s.rulesDigest {
		return problem("UNAVAILABLE", "RULES_OR_PROJECTION_NOT_READY", "", "")
	}
	return nil
}
func (s *PortfolioDomain) ready(snapshot Snapshot, id string) error {
	if err := s.readyAccount(snapshot.Account, id); err != nil {
		return err
	}
	if snapshot.Projection.From != nil {
		expected := uint32(1)
		if s.rules.TradeAllocation != nil {
			expected = 2
		}
		if snapshot.Projection.SchemaVersion != expected {
			return problem("UNAVAILABLE", "RULES_OR_PROJECTION_NOT_READY", "", "")
		}
		if snapshot.Sparse {
			if expected != 2 {
				return problem("UNAVAILABLE", "RULES_OR_PROJECTION_NOT_READY", "", "")
			}
			initial := map[string]bool{}
			for _, v := range snapshot.AssetStates {
				if _, ok := s.rules.Assets[v.Asset]; !ok {
					return problem("UNAVAILABLE", "RULES_OR_PROJECTION_NOT_READY", "", "")
				}
				if v.State.AsOf.Equal(*snapshot.Projection.From) {
					initial[v.Asset] = true
				}
			}
			if len(initial) != len(s.rules.Assets) {
				return problem("UNAVAILABLE", "RULES_OR_PROJECTION_NOT_READY", "", "")
			}
		}

	}
	return nil
}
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
