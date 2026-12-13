package analysis

import (
	"context"

	"github.com/google/wire"

	api "github.com/everfid-ever/pnl-engine/biz/application/dto/analysis"
	"github.com/everfid-ever/pnl-engine/biz/application/internal"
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

// AnalysisService 只负责参数解析、领域查询和响应展示适配；
// 金融计算、日期窗口和稀疏恢复均由 PortfolioDomain/pnl.Engine 完成。
type AnalysisService struct{ PortfolioDomain portfolio.IPortfolioDomain }

var _ IAnalysisService = (*AnalysisService)(nil)
var AnalysisServiceSet = wire.NewSet(wire.Struct(new(AnalysisService), "*"), wire.Bind(new(IAnalysisService), new(*AnalysisService)))

func (s *AnalysisService) GetPositions(ctx context.Context, req *api.GetPositionsReq) (*api.GetPositionsResp, error) {
	v, err := internal.Parameters(req, "account_id at")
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
		At:         internal.UTC(valuation.At),
		EquityUsdt: m.FormatOptionalAmount(valuation.Equity),
		Issues:     m.issues(valuation.Issues),
	}
	if valuation.Items != nil {
		data.Items = make([]*api.Position, len(valuation.Items))
		for i, position := range valuation.Items {
			var markAt *string
			if position.MarkAt != nil {
				at := internal.UTC(*position.MarkAt)
				markAt = &at
			}
			data.Items[i] = &api.Position{
				Asset:           position.Asset,
				Quantity:        m.FormatAmount(position.Quantity),
				MarketValueUsdt: m.FormatOptionalAmount(position.Value),
				MarkPriceUsdt:   m.FormatOptionalAmount(position.Mark),
				MarkAt:          markAt,
				ValuationStatus: position.Status,
			}
		}
	}
	if m.Err != nil {
		return nil, m.Err
	}
	return &api.GetPositionsResp{Data: data, Meta: internal.ReadMeta(result.Meta, "ZENG_ASSET_CHANGE")}, nil
}

func (s *AnalysisService) GetSummary(ctx context.Context, req *api.GetSummaryReq) (*api.GetSummaryResp, error) {
	v, err := internal.Parameters(req, "account_id from_date to_date")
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
		StartEquityUsdt:   m.FormatOptionalAmount(summary.Opening),
		EndEquityUsdt:     m.FormatOptionalAmount(summary.Closing),
		ExternalInUsdt:    m.FormatAmount(summary.In),
		ExternalOutUsdt:   m.FormatAmount(summary.Out),
		PnlUsdt:           m.FormatOptionalAmount(summary.PNL),
		CumulativePnlRate: m.FormatOptionalAmount(summary.CumulativeRate),
		RateMethod:        summary.RateMethod,
		Issues:            m.issues(summary.Issues),
	}
	if m.Err != nil {
		return nil, m.Err
	}
	return &api.GetSummaryResp{Data: data, Meta: internal.ReadMeta(result.Meta, "ZENG_ASSET_CHANGE")}, nil
}

func (s *AnalysisService) GetDaily(ctx context.Context, req *api.GetDailyReq) (*api.GetDailyResp, error) {
	v, err := internal.Parameters(req, "account_id from_date to_date asset")
	if err != nil {
		return nil, err
	}
	q, err := dateQuery(v)
	if err != nil {
		return nil, err
	}
	// asset 只切换返回的日序列维度，不改变账户级汇总口径。
	asset, err := internal.Filter(v, "asset", internal.MatchAsset)
	if err != nil {
		return nil, err
	}
	result, err := s.PortfolioDomain.Daily(ctx, v.Get("account_id"), q, asset)
	if err != nil {
		return nil, err
	}
	// 累计收益率由每日收益率链接得到，因此链中任意一天未知都会向后传播。
	data := &api.DailyData{FromDate: result.From, ToDate: result.To, Asset: result.Asset, RateMethod: "ZENG_DAILY_LINKED"}
	m := new(presentation)
	if result.Items != nil {
		data.Items = make([]*api.DailyPoint, len(result.Items))
		for i, day := range result.Items {
			data.Items[i] = &api.DailyPoint{
				Date:              day.Date,
				OpeningValueUsdt:  m.FormatOptionalAmount(day.Opening),
				ClosingValueUsdt:  m.FormatOptionalAmount(day.Closing),
				ExternalInUsdt:    m.FormatAmount(day.In),
				ExternalOutUsdt:   m.FormatAmount(day.Out),
				PnlUsdt:           m.FormatOptionalAmount(day.PNL),
				DailyPnlRate:      m.FormatOptionalAmount(day.Rate),
				CumulativePnlRate: m.FormatOptionalAmount(day.CumulativeRate),
				Issues:            m.issues(day.Issues),
			}
		}
	}
	if m.Err != nil {
		return nil, m.Err
	}
	return &api.GetDailyResp{Data: data, Meta: internal.ReadMeta(result.Meta, "ZENG_ASSET_CHANGE")}, nil
}

func (s *AnalysisService) GetTradePNL(ctx context.Context, req *api.GetTradePNLReq) (*api.GetTradePNLResp, error) {
	v, err := internal.Parameters(req, "account_id from_date to_date asset symbol mode")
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
		case "period":
		case "cumulative":
			q.Cumulative = true
		default:
			return nil, internal.Invalid("mode")
		}
	}
	// asset 与 symbol 互斥：前者看单资产跨币对，后者看单币对跨资产。
	asset, err := internal.Filter(v, "asset", internal.MatchAsset)
	if err != nil {
		return nil, err
	}
	symbol, err := internal.Filter(v, "symbol", internal.MatchSymbol)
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
					BuyAmount:  m.FormatAmount(trade.RawQuote.BuyAmount),
					SellAmount: m.FormatAmount(trade.RawQuote.SellAmount),
				}
			}
			item := &api.TradePNL{
				RawQuote:             rawQuote,
				BaseMarketValues:     m.baseMarketValues(trade.BaseMarketValues),
				TotalBuyBaseAmount:   m.FormatAmount(trade.BuyQuantity),
				TotalBuyValueUsdt:    m.FormatOptionalAmount(trade.BuyValue),
				TotalSellBaseAmount:  m.FormatAmount(trade.SellQuantity),
				TotalSellValueUsdt:   m.FormatAmount(trade.SellValue),
				AverageBuyPriceUsdt:  m.FormatOptionalAmount(trade.AverageBuy),
				AverageSellPriceUsdt: m.FormatOptionalAmount(trade.AverageSell),
				MatchedBaseAmount:    m.FormatAmount(trade.Matched),
				HoldingBaseAmount:    m.FormatAmount(trade.Holding),
			}
			if trade.Fees != nil {
				item.FeeByAsset = make(map[string]string, len(trade.Fees))
				for asset, fee := range trade.Fees {
					item.FeeByAsset[asset] = m.FormatAmount(fee)
				}
			}
			item.TotalFeeValueUsdt = m.FormatAmount(trade.FeeValue)
			item.PtFeeValueUsdt = m.FormatAmount(trade.PTFeeValue)
			item.ClosingPnlUsdt = m.FormatOptionalAmount(trade.ClosingPNL)
			item.UnrealizedPnlUsdt = m.FormatOptionalAmount(trade.UnrealizedPNL)
			item.TotalPnlUsdt = m.FormatOptionalAmount(trade.TotalPNL)
			item.Roi = m.FormatOptionalAmount(trade.ROI)
			item.DilutedCostUsdt = m.FormatOptionalAmount(trade.DilutedCost)
			item.LastPriceUsdt = m.FormatOptionalAmount(trade.LastPrice)
			item.Issues = m.issues(trade.Issues)
			if result.Scope == "asset" {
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
		TotalBuyValueUsdt:  m.FormatOptionalAmount(totals.BuyValue),
		TotalSellValueUsdt: m.FormatAmount(totals.SellValue),
		TotalFeeValueUsdt:  m.FormatAmount(totals.FeeValue),
		PtFeeValueUsdt:     m.FormatAmount(totals.PTFeeValue),
		ClosingPnlUsdt:     m.FormatOptionalAmount(totals.ClosingPNL),
		UnrealizedPnlUsdt:  m.FormatOptionalAmount(totals.UnrealizedPNL),
		TotalPnlUsdt:       m.FormatOptionalAmount(totals.TotalPNL),
		Roi:                m.FormatOptionalAmount(totals.ROI),
	}
	data.Issues = m.issues(result.Issues)
	if m.Err != nil {
		return nil, m.Err
	}
	meta := internal.ReadMeta(result.Meta, "ZENG_PERIOD_AGGREGATE")
	meta.ValueBasis = "QUOTE_CONVERTED"
	return &api.GetTradePNLResp{Data: data, Meta: meta}, nil
}

func (s *AnalysisService) GetAllocation(ctx context.Context, req *api.GetAllocationReq) (*api.GetAllocationResp, error) {
	v, err := internal.Parameters(req, "account_id at")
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
	data := &api.AllocationData{At: internal.UTC(result.At)}
	m := new(presentation)
	data.EquityUsdt = m.FormatOptionalAmount(result.Equity)
	if result.Items != nil {
		data.Items = make([]*api.Allocation, len(result.Items))
		for i, allocation := range result.Items {
			data.Items[i] = &api.Allocation{
				Asset:           allocation.Asset,
				MarketValueUsdt: m.FormatOptionalAmount(allocation.Value),
				Ratio:           m.FormatOptionalAmount(allocation.Ratio),
			}
		}
	}
	data.Issues = m.issues(result.Issues)
	if m.Err != nil {
		return nil, m.Err
	}
	return &api.GetAllocationResp{Data: data, Meta: internal.ReadMeta(result.Meta, "ZENG_ASSET_CHANGE")}, nil
}

func (s *AnalysisService) GetBTCBenchmark(ctx context.Context, req *api.GetBTCBenchmarkReq) (*api.GetBTCBenchmarkResp, error) {
	v, err := internal.Parameters(req, "account_id from_date to_date")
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
		StartPriceUsdt: m.FormatOptionalAmount(benchmark.StartPrice),
		EndPriceUsdt:   m.FormatOptionalAmount(benchmark.EndPrice),
		BtcReturnRate:  m.FormatOptionalAmount(benchmark.Rate),
		Issues:         m.issues(benchmark.Issues),
	}
	if m.Err != nil {
		return nil, m.Err
	}
	return &api.GetBTCBenchmarkResp{Data: data, Meta: internal.ReadMeta(result.Meta, "ZENG_ASSET_CHANGE")}, nil
}
