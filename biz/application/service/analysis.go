package service

import (
	"context"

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
	valuation := result.Valuation
	data := &api.Valuation{
		At:         utc(valuation.At),
		EquityUsdt: m.optionalAmount(valuation.Equity),
		Issues:     m.issues(valuation.Issues),
	}
	if valuation.Items != nil {
		data.Items = make([]*api.Position, len(valuation.Items))
		for i, position := range valuation.Items {
			var markAt *string
			if position.MarkAt != nil {
				at := utc(*position.MarkAt)
				markAt = &at
			}
			data.Items[i] = &api.Position{
				Asset:           position.Asset,
				Quantity:        m.amount(position.Quantity),
				MarketValueUsdt: m.optionalAmount(position.Value),
				MarkPriceUsdt:   m.optionalAmount(position.Mark),
				MarkAt:          markAt,
				ValuationStatus: position.Status,
			}
		}
	}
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
	summary := result.Report.Summary
	data := &api.Summary{
		FromDate:          summary.From,
		ToDate:            summary.To,
		StartEquityUsdt:   m.optionalAmount(summary.Opening),
		EndEquityUsdt:     m.optionalAmount(summary.Closing),
		ExternalInUsdt:    m.amount(summary.In),
		ExternalOutUsdt:   m.amount(summary.Out),
		PnlUsdt:           m.optionalAmount(summary.PNL),
		CumulativePnlRate: m.optionalAmount(summary.CumulativeRate),
		RateMethod:        summary.RateMethod,
		Issues:            m.issues(summary.Issues),
	}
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
	asset, err := filter(v, "asset", assetSyntax)
	if err != nil {
		return nil, err
	}
	result, err := s.PortfolioDomain.Daily(ctx, v.Get("account_id"), q, asset)
	if err != nil {
		return nil, err
	}
	data := &api.DailyData{FromDate: result.From, ToDate: result.To, Asset: result.Asset, RateMethod: "ZENG_DAILY_LINKED"}
	m := new(presentation)
	if result.Items != nil {
		data.Items = make([]*api.DailyPoint, len(result.Items))
		for i, day := range result.Items {
			data.Items[i] = &api.DailyPoint{
				Date:              day.Date,
				OpeningValueUsdt:  m.optionalAmount(day.Opening),
				ClosingValueUsdt:  m.optionalAmount(day.Closing),
				ExternalInUsdt:    m.amount(day.In),
				ExternalOutUsdt:   m.amount(day.Out),
				PnlUsdt:           m.optionalAmount(day.PNL),
				DailyPnlRate:      m.optionalAmount(day.Rate),
				CumulativePnlRate: m.optionalAmount(day.CumulativeRate),
				Issues:            m.issues(day.Issues),
			}
		}
	}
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
	asset, err := filter(v, "asset", assetSyntax)
	if err != nil {
		return nil, err
	}
	symbol, err := filter(v, "symbol", symbolSyntax)
	if err != nil {
		return nil, err
	}
	result, err := s.PortfolioDomain.Trades(ctx, v.Get("account_id"), portfolio.TradeQuery{Query: q, Asset: asset, Symbol: symbol})
	if err != nil {
		return nil, err
	}
	m := new(presentation)
	data := &api.TradeData{FromDate: result.From, ToDate: result.To, Scope: result.Scope}
	if result.Items != nil {
		data.Items = make([]*api.TradePNL, len(result.Items))
		for i, trade := range result.Items {
			var rawQuote *api.RawQuote
			if trade.RawQuote != nil {
				rawQuote = &api.RawQuote{
					Asset:      trade.RawQuote.Asset,
					BuyAmount:  m.amount(trade.RawQuote.BuyAmount),
					SellAmount: m.amount(trade.RawQuote.SellAmount),
				}
			}
			item := &api.TradePNL{
				RawQuote:             rawQuote,
				BaseMarketValues:     m.baseMarketValues(trade.BaseMarketValues),
				TotalBuyBaseAmount:   m.amount(trade.BuyQuantity),
				TotalBuyValueUsdt:    m.optionalAmount(trade.BuyValue),
				TotalSellBaseAmount:  m.amount(trade.SellQuantity),
				TotalSellValueUsdt:   m.amount(trade.SellValue),
				AverageBuyPriceUsdt:  m.optionalAmount(trade.AverageBuy),
				AverageSellPriceUsdt: m.optionalAmount(trade.AverageSell),
				MatchedBaseAmount:    m.amount(trade.Matched),
				HoldingBaseAmount:    m.amount(trade.Holding),
				FeeByAsset:           m.fees(trade.Fees),
				TotalFeeValueUsdt:    m.amount(trade.FeeValue),
				PtFeeValueUsdt:       m.amount(trade.PTFeeValue),
				ClosingPnlUsdt:       m.optionalAmount(trade.ClosingPNL),
				UnrealizedPnlUsdt:    m.optionalAmount(trade.UnrealizedPNL),
				TotalPnlUsdt:         m.optionalAmount(trade.TotalPNL),
				Roi:                  m.optionalAmount(trade.ROI),
				DilutedCostUsdt:      m.optionalAmount(trade.DilutedCost),
				LastPriceUsdt:        m.optionalAmount(trade.LastPrice),
				Issues:               m.issues(trade.Issues),
			}
			if result.Scope == "asset" {
				item.Asset = &trade.Asset
			} else {
				item.Symbol = &trade.Symbol
			}
			data.Items[i] = item
		}
	}
	totals := result.Totals
	data.Totals = &api.TradeTotals{
		BaseMarketValues:   m.baseMarketValues(totals.BaseMarketValues),
		TotalBuyValueUsdt:  m.optionalAmount(totals.BuyValue),
		TotalSellValueUsdt: m.amount(totals.SellValue),
		TotalFeeValueUsdt:  m.amount(totals.FeeValue),
		PtFeeValueUsdt:     m.amount(totals.PTFeeValue),
		ClosingPnlUsdt:     m.optionalAmount(totals.ClosingPNL),
		UnrealizedPnlUsdt:  m.optionalAmount(totals.UnrealizedPNL),
		TotalPnlUsdt:       m.optionalAmount(totals.TotalPNL),
		Roi:                m.optionalAmount(totals.ROI),
	}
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
	data := &api.AllocationData{At: utc(result.At)}
	m := new(presentation)
	data.EquityUsdt = m.optionalAmount(result.Equity)
	if result.Items != nil {
		data.Items = make([]*api.Allocation, len(result.Items))
		for i, allocation := range result.Items {
			data.Items[i] = &api.Allocation{
				Asset:           allocation.Asset,
				MarketValueUsdt: m.optionalAmount(allocation.Value),
				Ratio:           m.optionalAmount(allocation.Ratio),
			}
		}
	}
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
	benchmark := result.Report.BTC
	data := &api.BenchmarkData{
		FromDate:       result.Report.Summary.From,
		ToDate:         result.Report.Summary.To,
		StartPriceUsdt: m.optionalAmount(benchmark.StartPrice),
		EndPriceUsdt:   m.optionalAmount(benchmark.EndPrice),
		BtcReturnRate:  m.optionalAmount(benchmark.Rate),
		Issues:         m.issues(benchmark.Issues),
	}
	if m.err != nil {
		return nil, m.err
	}
	return &api.GetBTCBenchmarkResp{Data: data, Meta: readMeta(result.Meta, "ZENG_ASSET_CHANGE")}, nil
}
