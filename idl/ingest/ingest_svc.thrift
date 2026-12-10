namespace go ingest

include "ingest.thrift"

service IngestService {
    ingest.ImportEventsResp ImportEvents(1: ingest.ImportEventsReq req) (api.post = "/event/import"),
    ingest.GetEventsResp GetEvents(1: ingest.GetEventsReq req) (api.get = "/event/list"),
    ingest.ImportPricesResp ImportPrices(1: ingest.ImportPricesReq req) (api.post = "/valuation_price/import"),
}
