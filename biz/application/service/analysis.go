package service

import (
	"context"

	"github.com/google/wire"

	api "github.com/everfid-ever/pnl-engine/biz/application/dto/pnl_api"
	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
	"github.com/everfid-ever/pnl-engine/types/enum"
)

const (
	modePeriod     = enum.ModePeriod
	modeCumulative = enum.ModeCumulative
)

type IAnalysisService interface {
	GetPositions(context.Context, *api.GetPositionsReq) (*api.GetPositionsResp, error)
	GetSummary(context.Context, *api.GetSummaryReq) (*api.GetSummaryResp, error)
	GetDaily(context.Context, *api.GetDailyReq) (*api.GetDailyResp, error)
	GetTradePNL(context.Context, *api.GetTradePNLReq) (*api.GetTradePNLResp, error)
	GetAllocation(context.Context, *api.GetAllocationReq) (*api.GetAllocationResp, error)
	GetBTCBenchmark(context.Context, *api.GetBTCBenchmarkReq) (*api.GetBTCBenchmarkResp, error)
}

// AnalysisService 只负责参数解析、领域查询和响应展示适配；
// 金融计算、日期窗口和稀疏恢复均由 PortfolioDomain/pnl.Engine 完成。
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
	// 读取一次一致性快照，计算截止时点的真实持仓与估值；
	// 稀疏发布从边界状态恢复，结果必须与完整回放同口径。
	result, err := s.PortfolioDomain.Positions(ctx, v.Get("account_id"), at)
	if err != nil {
		return nil, err
	}
	// 展示层只格式化金额和估值状态：未知值保持缺失，不能用 0 掩盖缺价。
	m := new(presentation)
	valuation := result.Valuation
	data := &api.Valuation{
		At:         utc(valuation.At),
		EquityUsdt: m.formatOptionalAmount(valuation.Equity),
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
				Quantity:        m.formatAmount(position.Quantity),
				MarketValueUsdt: m.formatOptionalAmount(position.Value),
				MarkPriceUsdt:   m.formatOptionalAmount(position.Mark),
				MarkAt:          markAt,
				ValuationStatus: position.Status,
			}
		}
	}
	if m.err != nil {
		return nil, m.err
	}
	return &api.GetPositionsResp{Data: data, Meta: readMeta(result.Meta, pnl.MetricBasisAssetChange)}, nil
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
	// 资产收益按市值变化扣除外部流入/流出计算；from/to 省略时由领域层
	// 取最近完整 UTC 日窗口，单边日期会被拒绝。
	result, err := s.PortfolioDomain.Analyze(ctx, v.Get("account_id"), q)
	if err != nil {
		return nil, err
	}
	// PNL 和累计收益率可能因缺价保持未知，响应中保留为空而不是补零。
	m := new(presentation)
	summary := result.Report.Summary
	data := &api.Summary{
		FromDate:          summary.From,
		ToDate:            summary.To,
		StartEquityUsdt:   m.formatOptionalAmount(summary.Opening),
		EndEquityUsdt:     m.formatOptionalAmount(summary.Closing),
		ExternalInUsdt:    m.formatAmount(summary.In),
		ExternalOutUsdt:   m.formatAmount(summary.Out),
		PnlUsdt:           m.formatOptionalAmount(summary.PNL),
		CumulativePnlRate: m.formatOptionalAmount(summary.CumulativeRate),
		RateMethod:        summary.RateMethod,
		Issues:            m.issues(summary.Issues),
	}
	if m.err != nil {
		return nil, m.err
	}
	return &api.GetSummaryResp{Data: data, Meta: readMeta(result.Meta, pnl.MetricBasisAssetChange)}, nil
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
	// asset 只切换返回的日序列维度，不改变账户级汇总口径。
	asset, err := filter(v, "asset", matchAsset)
	if err != nil {
		return nil, err
	}
	result, err := s.PortfolioDomain.Daily(ctx, v.Get("account_id"), q, asset)
	if err != nil {
		return nil, err
	}
	// 累计收益率由每日收益率链接得到，因此链中任意一天未知都会向后传播。
	data := &api.DailyData{FromDate: result.From, ToDate: result.To, Asset: result.Asset, RateMethod: pnl.RateMethodDailyLinked}
	m := new(presentation)
	if result.Items != nil {
		data.Items = make([]*api.DailyPoint, len(result.Items))
		for i, day := range result.Items {
			data.Items[i] = &api.DailyPoint{
				Date:              day.Date,
				OpeningValueUsdt:  m.formatOptionalAmount(day.Opening),
				ClosingValueUsdt:  m.formatOptionalAmount(day.Closing),
				ExternalInUsdt:    m.formatAmount(day.In),
				ExternalOutUsdt:   m.formatAmount(day.Out),
				PnlUsdt:           m.formatOptionalAmount(day.PNL),
				DailyPnlRate:      m.formatOptionalAmount(day.Rate),
				CumulativePnlRate: m.formatOptionalAmount(day.CumulativeRate),
				Issues:            m.issues(day.Issues),
			}
		}
	}
	if m.err != nil {
		return nil, m.err
	}
	return &api.GetDailyResp{Data: data, Meta: readMeta(result.Meta, pnl.MetricBasisAssetChange)}, nil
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
	// mode 缺省为区间统计；cumulative 从投影起点累计到 to_date。
	if mode, ok := v["mode"]; ok {
		switch mode[0] {
		case modePeriod:
		case modeCumulative:
			q.Cumulative = true
		default:
			return nil, invalid("mode")
		}
	}
	// asset 与 symbol 互斥：前者看单资产跨币对，后者看单币对跨资产。
	asset, err := filter(v, "asset", matchAsset)
	if err != nil {
		return nil, err
	}
	symbol, err := filter(v, "symbol", matchSymbol)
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
					BuyAmount:  m.formatAmount(trade.RawQuote.BuyAmount),
					SellAmount: m.formatAmount(trade.RawQuote.SellAmount),
				}
			}
			item := &api.TradePNL{
				RawQuote:             rawQuote,
				BaseMarketValues:     m.baseMarketValues(trade.BaseMarketValues),
				TotalBuyBaseAmount:   m.formatAmount(trade.BuyQuantity),
				TotalBuyValueUsdt:    m.formatOptionalAmount(trade.BuyValue),
				TotalSellBaseAmount:  m.formatAmount(trade.SellQuantity),
				TotalSellValueUsdt:   m.formatAmount(trade.SellValue),
				AverageBuyPriceUsdt:  m.formatOptionalAmount(trade.AverageBuy),
				AverageSellPriceUsdt: m.formatOptionalAmount(trade.AverageSell),
				MatchedBaseAmount:    m.formatAmount(trade.Matched),
				HoldingBaseAmount:    m.formatAmount(trade.Holding),
			}
			if trade.Fees != nil {
				item.FeeByAsset = make(map[string]string, len(trade.Fees))
				for asset, fee := range trade.Fees {
					item.FeeByAsset[asset] = m.formatAmount(fee)
				}
			}
			item.TotalFeeValueUsdt = m.formatAmount(trade.FeeValue)
			item.PtFeeValueUsdt = m.formatAmount(trade.PTFeeValue)
			item.ClosingPnlUsdt = m.formatOptionalAmount(trade.ClosingPNL)
			item.UnrealizedPnlUsdt = m.formatOptionalAmount(trade.UnrealizedPNL)
			item.TotalPnlUsdt = m.formatOptionalAmount(trade.TotalPNL)
			item.Roi = m.formatOptionalAmount(trade.ROI)
			item.DilutedCostUsdt = m.formatOptionalAmount(trade.DilutedCost)
			item.LastPriceUsdt = m.formatOptionalAmount(trade.LastPrice)
			item.Issues = m.issues(trade.Issues)
			if result.Scope == portfolio.ScopeAsset {
				item.Asset = &trade.Asset
			} else {
				item.Symbol = &trade.Symbol
			}
			data.Items[i] = item
		}
	}
	// 总计按筛选后的行重新汇总，不能直接沿用未筛选的账户总计。
	totals := result.Totals
	data.Totals = &api.TradeTotals{
		BaseMarketValues:   m.baseMarketValues(totals.BaseMarketValues),
		TotalBuyValueUsdt:  m.formatOptionalAmount(totals.BuyValue),
		TotalSellValueUsdt: m.formatAmount(totals.SellValue),
		TotalFeeValueUsdt:  m.formatAmount(totals.FeeValue),
		PtFeeValueUsdt:     m.formatAmount(totals.PTFeeValue),
		ClosingPnlUsdt:     m.formatOptionalAmount(totals.ClosingPNL),
		UnrealizedPnlUsdt:  m.formatOptionalAmount(totals.UnrealizedPNL),
		TotalPnlUsdt:       m.formatOptionalAmount(totals.TotalPNL),
		Roi:                m.formatOptionalAmount(totals.ROI),
	}
	data.Issues = m.issues(result.Issues)
	if m.err != nil {
		return nil, m.err
	}
	meta := readMeta(result.Meta, pnl.MetricBasisPeriodAggregate)
	meta.ValueBasis = pnl.ValueBasisQuoteConverted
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
	// 占比复用同一时点的持仓估值；缺价资产保留问题标记，不以零值参与权益。
	result, err := s.PortfolioDomain.Allocation(ctx, v.Get("account_id"), at)
	if err != nil {
		return nil, err
	}
	data := &api.AllocationData{At: utc(result.At)}
	m := new(presentation)
	data.EquityUsdt = m.formatOptionalAmount(result.Equity)
	if result.Items != nil {
		data.Items = make([]*api.Allocation, len(result.Items))
		for i, allocation := range result.Items {
			data.Items[i] = &api.Allocation{
				Asset:           allocation.Asset,
				MarketValueUsdt: m.formatOptionalAmount(allocation.Value),
				Ratio:           m.formatOptionalAmount(allocation.Ratio),
			}
		}
	}
	data.Issues = m.issues(result.Issues)
	if m.err != nil {
		return nil, m.err
	}
	return &api.GetAllocationResp{Data: data, Meta: readMeta(result.Meta, pnl.MetricBasisAssetChange)}, nil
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
	// 基准收益表示 BTC 在查询窗口内的价格涨跌幅，不是账户收益；
	// 与账户分析共用同一快照和日期窗口，便于直接比较。
	result, err := s.PortfolioDomain.Analyze(ctx, v.Get("account_id"), q)
	if err != nil {
		return nil, err
	}
	m := new(presentation)
	benchmark := result.Report.BTC
	data := &api.BenchmarkData{
		FromDate:       result.Report.Summary.From,
		ToDate:         result.Report.Summary.To,
		StartPriceUsdt: m.formatOptionalAmount(benchmark.StartPrice),
		EndPriceUsdt:   m.formatOptionalAmount(benchmark.EndPrice),
		BtcReturnRate:  m.formatOptionalAmount(benchmark.Rate),
		Issues:         m.issues(benchmark.Issues),
	}
	if m.err != nil {
		return nil, m.err
	}
	return &api.GetBTCBenchmarkResp{Data: data, Meta: readMeta(result.Meta, pnl.MetricBasisAssetChange)}, nil
}
