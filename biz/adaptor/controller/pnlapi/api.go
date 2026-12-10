package pnlapi

import (
	"crypto/sha256"
	"errors"
	"io"
	"log/slog"
	"net/http"

	"github.com/everfid-ever/pnl-engine/biz/adaptor/router"
	"github.com/everfid-ever/pnl-engine/biz/application/service"
	"github.com/everfid-ever/pnl-engine/pkg/authn"
)

type API struct {
	service   service.IAPIService
	tokenHash [32]byte
	logger    *slog.Logger
	mux       *http.ServeMux
}

func ValidateToken(token string) bool { return authn.ValidateToken(token) }

func New(s service.IAPIService, token string, logger *slog.Logger) (*API, error) {
	if s == nil || !ValidateToken(token) {
		return nil, errors.New("service and a 32–256 character operator token are required")
	}
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	a := &API{service: s, tokenHash: sha256.Sum256([]byte(token)), logger: logger, mux: http.NewServeMux()}
	handlers := map[string]endpoint{"createAccount": a.createAccount, "accounts": a.accounts, "config": a.config, "importEvents": a.importEvents, "events": a.events, "importPrices": a.importPrices, "positions": a.positions, "summary": a.summary, "daily": a.daily, "trades": a.trades, "allocation": a.allocation, "benchmark": a.benchmark, "stream": a.stream, "notFound": a.notFound}
	for _, definition := range router.Definitions() {
		a.route(definition.Pattern, handlers[definition.Action])
	}
	return a, nil
}

func (a *API) stream(_ http.ResponseWriter, r *http.Request) (reply, error) {
	if _, err := parameters(r, "account_id"); err != nil {
		return reply{}, err
	}
	return reply{}, &apiError{"FEATURE_UNAVAILABLE", "M3_REQUIRED", "", ""}
}
func (a *API) notFound(http.ResponseWriter, *http.Request) (reply, error) {
	return reply{}, &apiError{"NOT_FOUND", "ROUTE", "", ""}
}
