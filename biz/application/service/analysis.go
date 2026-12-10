package service

import (
	"context"
	"time"

	"github.com/google/wire"

	api "github.com/everfid-ever/pnl-engine/biz/application/dto/analysis"
	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
)

type IAnalysisService interface {
	GetPositions(context.Context, *api.GetPositionsReq) (*api.GetPositionsResp, error)
	GetSummary(context.Context, *api.GetSummaryReq) (*api.GetSummaryResp, error)
	GetDaily(context.Context, *api.GetDailyReq) (*api.GetDailyResp, error)
	GetTradePNL(context.Context, *api.GetTradePNLReq) (*api.GetTradePNLResp, error)
	GetAllocation(context.Context, *api.GetAllocationReq) (*api.GetAllocationResp, error)
	GetBTCBenchmark(context.Context, *api.GetBTCBenchmarkReq) (*api.GetBTCBenchmarkResp, error)
}
type AnalysisService struct{ PortfolioDomain portfolio.IPortfolioDomain }

var _ IAnalysisService = (*AnalysisService)(nil)
var AnalysisServiceSet = wire.NewSet(wire.Struct(new(AnalysisService), "*"), wire.Bind(new(IAnalysisService), new(*AnalysisService)))

func (s *AnalysisService) GetPositions(ctx context.Context, req *api.GetPositionsReq) (*api.GetPositionsResp, error) {
	v, err := parameters(req, "account_id at")
	if err != nil {
		return nil, err
	}
	at, err := cutoff(v)
	if err != nil {
		return nil, err
	}
	result, err := s.PortfolioDomain.Positions(ctx, v.Get("account_id"), at)
	if err != nil {
		return nil, err
	}
	m := new(presentation)
	data := m.valuation(result.Valuation)
	if m.err != nil {
		return nil, m.err
	}
	return &api.GetPositionsResp{Data: data, Meta: readMeta(result.Meta, "ZENG_ASSET_CHANGE")}, nil
}

func (s *AnalysisService) GetSummary(ctx context.Context, req *api.GetSummaryReq) (*api.GetSummaryResp, error) {
	v, err := parameters(req, "account_id from_date to_date")
	if err != nil {
		return nil, err
	}
	q, err := dateQuery(v)
	if err != nil {
		return nil, err
	}
	result, err := s.PortfolioDomain.Analyze(ctx, v.Get("account_id"), q)
	if err != nil {
		return nil, err
	}
	m := new(presentation)
	data := m.summary(result.Report.Summary)
	if m.err != nil {
		return nil, m.err
	}
	return &api.GetSummaryResp{Data: data, Meta: readMeta(result.Meta, "ZENG_ASSET_CHANGE")}, nil
}

func (s *AnalysisService) GetDaily(ctx context.Context, req *api.GetDailyReq) (*api.GetDailyResp, error) {
	v, err := parameters(req, "account_id from_date to_date asset")
	if err != nil {
		return nil, err
	}
	q, err := dateQuery(v)
	if err != nil {
		return nil, err
	}
	asset, err := filter(v, "asset", "asset")
	if err != nil {
		return nil, err
	}
	result, err := s.PortfolioDomain.Daily(ctx, v.Get("account_id"), q, asset)
	if err != nil {
		return nil, err
	}
	data := &api.DailyData{FromDate: result.From, ToDate: result.To, Asset: result.Asset, RateMethod: "ZENG_DAILY_LINKED"}
	m := new(presentation)
	data.Items = m.days(result.Items)
	if m.err != nil {
		return nil, m.err
	}
	return &api.GetDailyResp{Data: data, Meta: readMeta(result.Meta, "ZENG_ASSET_CHANGE")}, nil
}

func (s *AnalysisService) GetTradePNL(ctx context.Context, req *api.GetTradePNLReq) (*api.GetTradePNLResp, error) {
	v, err := parameters(req, "account_id from_date to_date asset symbol mode")
	if err != nil {
		return nil, err
	}
	q, err := dateQuery(v)
	if err != nil {
		return nil, err
	}
	if mode, ok := v["mode"]; ok {
		switch mode[0] {
		case "period":
		case "cumulative":
			q.Cumulative = true
		default:
			return nil, invalid("mode")
		}
	}
	asset, err := filter(v, "asset", "asset")
	if err != nil {
		return nil, err
	}
	symbol, err := filter(v, "symbol", "symbol")
	if err != nil {
		return nil, err
	}
	result, err := s.PortfolioDomain.Trades(ctx, v.Get("account_id"), portfolio.TradeQuery{Query: q, Asset: asset, Symbol: symbol})
	if err != nil {
		return nil, err
	}
	data := &api.TradeData{FromDate: result.From, ToDate: result.To, Scope: result.Scope, Totals: new(api.TradeTotals)}
	m := new(presentation)
	data.Items = m.trades(result.Items)
	for _, item := range data.Items {
		if result.Scope == "asset" {
			item.Symbol = nil
		} else {
			item.Asset = nil
		}
	}
	data.Totals = m.tradeTotals(result.Totals)
	data.Issues = m.issues(result.Issues)
	if m.err != nil {
		return nil, m.err
	}
	meta := readMeta(result.Meta, "ZENG_PERIOD_AGGREGATE")
	meta.ValueBasis = "QUOTE_CONVERTED"
	return &api.GetTradePNLResp{Data: data, Meta: meta}, nil
}

func (s *AnalysisService) GetAllocation(ctx context.Context, req *api.GetAllocationReq) (*api.GetAllocationResp, error) {
	v, err := parameters(req, "account_id at")
	if err != nil {
		return nil, err
	}
	at, err := cutoff(v)
	if err != nil {
		return nil, err
	}
	result, err := s.PortfolioDomain.Allocation(ctx, v.Get("account_id"), at)
	if err != nil {
		return nil, err
	}
	data := &api.AllocationData{At: result.At.UTC().Format(time.RFC3339Nano)}
	m := new(presentation)
	data.EquityUsdt = m.optionalAmount(result.Equity)
	data.Items = m.allocations(result.Items)
	data.Issues = m.issues(result.Issues)
	if m.err != nil {
		return nil, m.err
	}
	return &api.GetAllocationResp{Data: data, Meta: readMeta(result.Meta, "ZENG_ASSET_CHANGE")}, nil
}

func (s *AnalysisService) GetBTCBenchmark(ctx context.Context, req *api.GetBTCBenchmarkReq) (*api.GetBTCBenchmarkResp, error) {
	v, err := parameters(req, "account_id from_date to_date")
	if err != nil {
		return nil, err
	}
	q, err := dateQuery(v)
	if err != nil {
		return nil, err
	}
	result, err := s.PortfolioDomain.Analyze(ctx, v.Get("account_id"), q)
	if err != nil {
		return nil, err
	}
	m := new(presentation)
	data := m.benchmark(result.Report.BTC)
	if m.err != nil {
		return nil, m.err
	}
	data.FromDate = result.Report.Summary.From
	data.ToDate = result.Report.Summary.To
	return &api.GetBTCBenchmarkResp{Data: data, Meta: readMeta(result.Meta, "ZENG_ASSET_CHANGE")}, nil
}
