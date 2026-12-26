include "./account/account.thrift"
include "./config/config.thrift"
include "./ingest/ingest.thrift"
include "./analysis/analysis.thrift"
include "./notification/notification.thrift"

namespace go pnl_api

service AccountService {
    account.CreateAccountResp CreateAccount(1: account.CreateAccountReq req) (api.post = "/account/create"),
    account.ListAccountsResp ListAccounts(1: account.ListAccountsReq req) (api.get = "/account/list"),
}

service ConfigService {
    config.GetConfigResp GetConfig(1: config.GetConfigReq req) (api.get = "/config/get"),
}

service IngestService {
    ingest.ImportEventsResp ImportEvents(1: ingest.ImportEventsReq req) (api.post = "/event/import"),
    ingest.GetEventsResp GetEvents(1: ingest.GetEventsReq req) (api.get = "/event/list"),
    ingest.ImportPricesResp ImportPrices(1: ingest.ImportPricesReq req) (api.post = "/valuation_price/import"),
}

service AnalysisService {
    analysis.GetPositionsResp GetPositions(1: analysis.GetPositionsReq req) (api.get = "/analysis/balances"),
    analysis.GetSummaryResp GetSummary(1: analysis.GetSummaryReq req) (api.get = "/analysis/asset_summary"),
    analysis.GetDailyResp GetDaily(1: analysis.GetDailyReq req) (api.get = "/analysis/asset_daily"),
    analysis.GetTradePNLResp GetTradePNL(1: analysis.GetTradePNLReq req) (api.get = "/analysis/trade_pnl"),
    analysis.GetAllocationResp GetAllocation(1: analysis.GetAllocationReq req) (api.get = "/analysis/asset_allocation"),
    analysis.GetBTCBenchmarkResp GetBTCBenchmark(1: analysis.GetBTCBenchmarkReq req) (api.get = "/analysis/btc_benchmark"),
}
