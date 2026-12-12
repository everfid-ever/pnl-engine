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
	// Direct Service calls use generated fields. Preserve explicit empty/false/zero
	// values; all requests still pass the same name, type and business validation.
	values := url.Values{}
	set := func(name string, value *string) {
		if value != nil {
			values.Set(name, *value)
		}
	}
	switch v := req.(type) {
	case *account.CreateAccountReq, *account.ListAccountsReq, *config.GetConfigReq,
		*ingest.ImportEventsReq, *ingest.ImportPricesReq:
		// POST body fields are never accepted as query parameters.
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

func requestBody(req requestSource) ([]byte, error) {
	body := req.GetRawBody()
	if body == nil {
		// Generated requests already exclude transport metadata with json:"-".
		var err error
		body, err = json.Marshal(req)
		if err != nil {
			return nil, err
		}
	}
	if err := jsonstrict.Validate(body, false); err != nil {
		return nil, invalid("body")
	}
	return body, nil
}
