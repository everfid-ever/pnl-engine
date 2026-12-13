//go:build integration

package integration

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
)

func TestCapabilityMatchesActualRepository(t *testing.T) {
	d := newDatabase(t, true)
	results := map[string]any{}
	for _, version := range []string{"single_quote", "multi_quote"} {
		rules := pnl.DefaultRules()
		want := true
		if version == "multi_quote" {
			rules = persistenceRules(t)
			want = true
		}
		domain, err := portfolio.New(d.s, rules, portfolio.DefaultLimits(), now)
		must(t, err)
		handler, err := newHTTPAPI(domain)
		must(t, err)
		server := httptest.NewServer(handler)
		response := httpCall(t, server, "GET", "/config/get", "", 200)
		if httpField(response, "data.capabilities.incremental") != want || domain.SupportsIncremental() != want {
			t.Fatal("capability does not reflect rule + repository support", version, response)
		}
		if httpField(response, "data.capabilities.multi_quote") != want {
			t.Fatal(response)
		}
		response["meta"].(map[string]any)["request_id"] = "<request_id>"
		results[version] = response
		server.Close()
	}
	if path := os.Getenv("PNL_M2_CAPABILITY_REPORT"); path != "" {
		b, err := json.MarshalIndent(map[string]any{"requests": map[string]any{"method": "GET", "path": "/config/get"}, "responses": results, "definition": "bounded append and historical-tail write capability with safe full fallback; readiness is separate; queries retain full input/result integrity reads; single quote and multi quote both supported"}, "", "  ")
		must(t, err)
		must(t, os.WriteFile(path, b, 0644))
	}
}
