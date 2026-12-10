package service

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/everfid-ever/pnl-engine/internal/pnl"
)

type Limits struct {
	Accounts, EventsPerBatch, PricesPerBatch       int
	EventRecordsPerAccount, PriceRecordsPerAccount int
	ProjectionRowsPerAccount                       int
}

func DefaultLimits() Limits { return Limits{100, 500, 1000, 10000, 100000, 100000} }

// Error carries business classification, never an HTTP status or driver message.
type Error struct {
	Code, Reason, Field, EventID string
	cause                        error
}

func (e *Error) Error() string { return e.Code + ": " + e.Reason }
func (e *Error) Unwrap() error { return e.cause }
func problem(code, reason, field, id string) error {
	return &Error{Code: code, Reason: reason, Field: field, EventID: id}
}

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
		case "PROJECTION_ROWS":
			code = "LIMIT_EXCEEDED"
		}
		return &Error{Code: code, Reason: core.Reason, Field: core.Field, EventID: core.EventID, cause: err}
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
	return &Error{Code: code, Reason: reason, cause: err}
}

type Service struct {
	storage      Storage
	engine       *pnl.Engine
	limits       Limits
	rulesVersion string
	rules        pnl.Rules
	now          func() time.Time
}

func New(storage Storage, rules pnl.Rules, limits Limits, now func() time.Time) (*Service, error) {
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
	return &Service{storage: storage, engine: engine, limits: limits, rulesVersion: rules.Version, rules: cloneRules(rules), now: now}, nil
}

var accountSyntax = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)

func checkAccount(id string) error {
	if !accountSyntax.MatchString(id) {
		return problem("INVALID_REQUEST", "INVALID_ACCOUNT_ID", "account_id", "")
	}
	return nil
}
func (s *Service) clock() (time.Time, error) {
	t := s.now().UTC().Truncate(time.Microsecond)
	if t.Year() < 1000 || t.Year() > 9999 {
		return time.Time{}, problem("UNAVAILABLE", "INVALID_CLOCK", "", "")
	}
	return t, nil
}

func (s *Service) CreateAccount(ctx context.Context, id, name string) (Account, bool, error) {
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
	a, created, err := s.storage.CreateAccount(ctx, Account{ID: id, Name: name, RulesVersion: s.rulesVersion, CreatedAt: now}, s.limits.Accounts)
	return a, created, classify(err)
}
func (s *Service) ListAccounts(ctx context.Context) ([]Account, error) {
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
func (s *Service) ready(snapshot Snapshot, id string) error {
	if snapshot.Account.ID != id {
		return problem("INTERNAL_ERROR", "INVALID_SNAPSHOT", "account_id", "")
	}
	if snapshot.Account.DataVersion != snapshot.Account.ProjectedVersion || snapshot.Account.RulesVersion != s.rulesVersion {
		return problem("UNAVAILABLE", "RULES_OR_PROJECTION_NOT_READY", "", "")
	}
	return nil
}
func (s *Service) snapshot(ctx context.Context, id string) (Snapshot, error) {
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
