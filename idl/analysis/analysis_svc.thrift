namespace go analysis

include "analysis.thrift"

service AnalysisService {
    analysis.GetPositionsResp GetPositions(1: analysis.GetPositionsReq req) (api.get = "/analysis/balances"),
    analysis.GetSummaryResp GetSummary(1: analysis.GetSummaryReq req) (api.get = "/analysis/asset_summary"),
    analysis.GetDailyResp GetDaily(1: analysis.GetDailyReq req) (api.get = "/analysis/asset_daily"),
    analysis.GetTradePNLResp GetTradePNL(1: analysis.GetTradePNLReq req) (api.get = "/analysis/trade_pnl"),
    analysis.GetAllocationResp GetAllocation(1: analysis.GetAllocationReq req) (api.get = "/analysis/asset_allocation"),
    analysis.GetBTCBenchmarkResp GetBTCBenchmark(1: analysis.GetBTCBenchmarkReq req) (api.get = "/analysis/btc_benchmark"),
}
