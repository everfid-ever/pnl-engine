package service

import (
	"encoding/json"
	"net/url"

	"github.com/everfid-ever/pnl-engine/biz/application/dto/account"
	"github.com/everfid-ever/pnl-engine/biz/application/dto/ingest"
	"github.com/everfid-ever/pnl-engine/pkg/jsonstrict"
)

type requestSource interface {
	GetRawQuery() string
	GetRawBody() []byte
}

func requestQuery(req requestSource) string {
	if s := req.GetRawQuery(); s != "" {
		return s
	}
	switch req.(type) {
	case *account.CreateAccountReq, *ingest.ImportEventsReq, *ingest.ImportPricesReq:
		return ""
	}
	// Generated optional fields preserve presence. RawMessage avoids numeric coercion.
	data, err := json.Marshal(req)
	if err != nil {
		return ""
	}
	fields := map[string]json.RawMessage{}
	if json.Unmarshal(data, &fields) != nil {
		return ""
	}
	v := url.Values{}
	for key, raw := range fields {
		if string(raw) == "null" {
			continue
		}
		var value string
		if len(raw) > 0 && raw[0] == '"' {
			if json.Unmarshal(raw, &value) != nil {
				continue
			}
		} else {
			value = string(raw)
		}
		v.Set(key, value)
	}
	return v.Encode()
}
func requestBody(req requestSource) ([]byte, error) {
	b := req.GetRawBody()
	if b == nil {
		all, err := json.Marshal(req)
		if err != nil {
			return nil, err
		}
		var fields map[string]json.RawMessage
		if err = json.Unmarshal(all, &fields); err != nil {
			return nil, err
		}
		for key := range fields {
			keep := false
			switch req.(type) {
			case *account.CreateAccountReq:
				keep = key == "account_id" || key == "name"
			case *ingest.ImportEventsReq:
				keep = key == "account_id" || key == "events"
			case *ingest.ImportPricesReq:
				keep = key == "account_id" || key == "prices"
			}
			if !keep {
				delete(fields, key)
			}
		}
		b, err = json.Marshal(fields)
		if err != nil {
			return nil, err
		}
	}
	if err := jsonstrict.Validate(b, false); err != nil {
		return nil, invalid("body")
	}
	return b, nil
}
