// Package testutil provides fixtures for tests only; production must not import it.
package testutil

import (
	"net/http"
	"sync"

	"github.com/everfid-ever/pnl-engine/biz/application/service"
	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
	"github.com/everfid-ever/pnl-engine/provider"
)

// Provider builds memory/SQL test services around the fixture's Domain.
func Provider(d portfolio.IPortfolioDomain) *provider.Provider {
	return &provider.Provider{
		AccountService:  &service.AccountService{PortfolioDomain: d},
		ConfigService:   &service.ConfigService{PortfolioDomain: d},
		IngestService:   &service.IngestService{PortfolioDomain: d},
		AnalysisService: &service.AnalysisService{PortfolioDomain: d},
	}
}

var providerMu sync.Mutex

// Handler serializes fixture swaps so distinct test servers can use the process
// singleton without adding request-scoped lookup to production. Production
// initializes its Provider once and serves concurrent requests directly.
func Handler(p *provider.Provider, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		providerMu.Lock()
		defer providerMu.Unlock()
		provider.Init(p)
		h.ServeHTTP(w, r)
	})
}
