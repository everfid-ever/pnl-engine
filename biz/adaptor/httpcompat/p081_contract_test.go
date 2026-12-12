package httpcompat

import (
	"context"
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/apache/thrift/lib/go/thrift"
	api "github.com/everfid-ever/pnl-engine/biz/application/dto/analysis"
	configdto "github.com/everfid-ever/pnl-engine/biz/application/dto/config"
	"github.com/everfid-ever/pnl-engine/biz/application/service"
	"github.com/everfid-ever/pnl-engine/biz/conf"
	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
)

type configContractDomain struct {
	portfolio.IPortfolioDomain
	rules pnl.Rules
}

// Serialization-only fixture has no incremental repository.
func (d configContractDomain) SupportsIncremental() bool { return false }
func (d configContractDomain) Configuration() (pnl.Rules, portfolio.Limits) {
	return pnl.CloneRules(d.rules), portfolio.DefaultLimits()
}

type analysisContractService struct {
	service.IAnalysisService
	result *api.GetTradePNLResp
}

func (s analysisContractService) GetTradePNL(context.Context, *api.GetTradePNLReq) (*api.GetTradePNLResp, error) {
	return s.result, nil
}

// This test verifies Controller/PostProcess and native Thrift serialization of
// declared v2 DTOs. The business result is a D05 contract fixture, not v2 computation.
func TestP081OptionalHTTPAndThriftContracts(t *testing.T) {
	b, err := os.ReadFile("../../../testdata/contract/p081.json")
	if err != nil {
		t.Fatal(err)
	}
	var examples map[string]json.RawMessage
	if err = json.Unmarshal(b, &examples); err != nil {
		t.Fatal(err)
	}
	a, _ := newAPI(t)
	rulesBytes, err := os.ReadFile("../../../testdata/rules/v2.json")
	if err != nil {
		t.Fatal(err)
	}
	rules, err := conf.ParseRules(rulesBytes)
	if err != nil {
		t.Fatal(err)
	}
	a.provider.ConfigService = &service.ConfigService{PortfolioDomain: configContractDomain{rules: rules}}
	compare := func(t *testing.T, key string, r response) {
		t.Helper()
		if r.status != 200 {
			t.Fatal(r.raw)
		}
		r.body["meta"].(map[string]any)["request_id"] = "<request_id>"
		var want any
		if err := json.Unmarshal(examples[key], &want); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(r.body, want) {
			t.Fatalf("%s complete JSON mismatch: %s", key, r.raw)
		}
	}
	compare(t, "config", request(t, a, "GET", "/config/get", "", true))
	var config configdto.GetConfigResp
	if err = json.Unmarshal(examples["config"], &config); err != nil {
		t.Fatal(err)
	}
	assertThriftContract(t, &config, new(configdto.GetConfigResp), examples["config"])
	for _, key := range []string{"symbol", "missing_base_market", "asset"} {
		t.Run(key, func(t *testing.T) {
			var value api.GetTradePNLResp
			if err := json.Unmarshal(examples[key], &value); err != nil {
				t.Fatal(err)
			}
			assertThriftContract(t, &value, new(api.GetTradePNLResp), examples[key])
			a.provider.AnalysisService = analysisContractService{result: &value}
			compare(t, key, request(t, a, "GET", "/analysis/trade_pnl?account_id=demo", "", true))
		})
	}
}
func assertThriftContract(t *testing.T, source, target thrift.TStruct, expected json.RawMessage) {
	t.Helper()
	b, err := thrift.NewTSerializer().Write(context.Background(), source)
	if err != nil {
		t.Fatal(err)
	}
	if err = thrift.NewTDeserializer().Read(target, b); err != nil {
		t.Fatal(err)
	}
	actual, err := json.Marshal(target)
	if err != nil {
		t.Fatal(err)
	}
	var got, want any
	if json.Unmarshal(actual, &got) != nil || json.Unmarshal(expected, &want) != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("Thrift/JSON contract changed: %s", actual)
	}
}
