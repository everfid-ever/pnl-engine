namespace go config

include "config.thrift"

service ConfigService {
    config.GetConfigResp GetConfig(1: config.GetConfigReq req) (api.get = "/config/get"),
}
