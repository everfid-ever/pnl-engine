package service

import (
	"encoding/json"
	"net/url"
	"strconv"

	"github.com/everfid-ever/pnl-engine/biz/application/dto/account"
	"github.com/everfid-ever/pnl-engine/biz/application/dto/analysis"
	"github.com/everfid-ever/pnl-engine/biz/application/dto/config"
	"github.com/everfid-ever/pnl-engine/biz/application/dto/ingest"
	"github.com/everfid-ever/pnl-engine/pkg/jsonstrict"
)

type requestSource interface {
	GetRawQuery() string
	GetRawBody() []byte
}

func requestValues(req requestSource) (url.Values, error) {
	if raw := req.GetRawQuery(); raw != "" {
		return url.ParseQuery(raw)
	}
	// 直接调用 Service 时读取生成请求字段，并保留显式空字符串、false 和零值。
	// 所有入口仍经过同一套字段名、类型和业务校验。
	values := url.Values{}
	set := func(name string, value *string) {
		if value != nil {
			values.Set(name, *value)
		}
	}
	switch v := req.(type) {
	case *account.CreateAccountReq, *account.ListAccountsReq, *config.GetConfigReq,
		*ingest.ImportEventsReq, *ingest.ImportPricesReq:
		// POST 正文字段不能从查询参数中补取。
	case *analysis.GetPositionsReq:
		if v == nil {
			break
		}
		values.Set("account_id", v.AccountID)
		set("at", v.At)
	case *analysis.GetSummaryReq:
		if v == nil {
			break
		}
		values.Set("account_id", v.AccountID)
		set("from_date", v.FromDate)
		set("to_date", v.ToDate)
	case *analysis.GetDailyReq:
		if v == nil {
			break
		}
		values.Set("account_id", v.AccountID)
		set("from_date", v.FromDate)
		set("to_date", v.ToDate)
		set("asset", v.Asset)
	case *analysis.GetTradePNLReq:
		if v == nil {
			break
		}
		values.Set("account_id", v.AccountID)
		set("from_date", v.FromDate)
		set("to_date", v.ToDate)
		set("asset", v.Asset)
		set("symbol", v.Symbol)
		set("mode", v.Mode)
	case *analysis.GetAllocationReq:
		if v == nil {
			break
		}
		values.Set("account_id", v.AccountID)
		set("at", v.At)
	case *analysis.GetBTCBenchmarkReq:
		if v == nil {
			break
		}
		values.Set("account_id", v.AccountID)
		set("from_date", v.FromDate)
		set("to_date", v.ToDate)
	case *ingest.GetEventsReq:
		if v == nil {
			break
		}
		values.Set("account_id", v.AccountID)
		set("event_id", v.EventID)
		set("data_version", v.DataVersion)
		if v.History != nil {
			values.Set("history", strconv.FormatBool(*v.History))
		}
		if v.Page != nil {
			values.Set("page", strconv.FormatInt(*v.Page, 10))
		}
		if v.PageSize != nil {
			values.Set("page_size", strconv.FormatInt(*v.PageSize, 10))
		}
	default:
		return nil, invalid("query")
	}
	return values, nil
}

func body(req requestSource) ([]byte, error) {
	rawBody := req.GetRawBody()
	if rawBody == nil {
		// 生成请求已用 json:"-" 排除运输元信息，此处只序列化业务字段。
		var err error
		rawBody, err = json.Marshal(req)
		if err != nil {
			return nil, err
		}
	}
	if err := jsonstrict.Validate(rawBody, false); err != nil {
		return nil, invalid("body")
	}
	return rawBody, nil
}
