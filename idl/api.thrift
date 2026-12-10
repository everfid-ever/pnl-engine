include "./account/account_svc.thrift"
include "./config/config_svc.thrift"
include "./ingest/ingest_svc.thrift"
include "./analysis/analysis_svc.thrift"

namespace go pnl_api

service AccountService extends account_svc.AccountService {}
service ConfigService extends config_svc.ConfigService {}
service IngestService extends ingest_svc.IngestService {}
service AnalysisService extends analysis_svc.AnalysisService {}
