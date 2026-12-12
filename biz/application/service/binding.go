package service

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
	"github.com/everfid-ever/pnl-engine/pkg/errorx"
	"github.com/everfid-ever/pnl-engine/pkg/jsonstrict"
)

const BodyBytes int64 = 2 << 20

var ordinary = regexp.MustCompile(`^-?(0|[1-9][0-9]*)(\.[0-9]+)?$`)
var digits = regexp.MustCompile(`^[0-9]+$`)
var assetSyntax = regexp.MustCompile(`^[A-Z][A-Z0-9]{0,15}$`)
var eventSyntax = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,95}$`)
var symbolSyntax = regexp.MustCompile(`^[A-Z][A-Z0-9]{0,15}-[A-Z][A-Z0-9]{0,15}$`)
var timestamp = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(\.[0-9]{1,6})?Z$`)

func invalid(field string) error {
	return errorx.New("INVALID_REQUEST", "INVALID_FORMAT", field, "")
}
func business(reason, field string) error {
	return errorx.New("VALIDATION_FAILED", reason, field, "")
}
func object(b []byte, allowed, required string, field string) (map[string]json.RawMessage, error) {
	m, err := jsonstrict.Object(b, strings.Fields(allowed), strings.Fields(required))
	if err != nil {
		return nil, invalid(field)
	}
	return m, nil
}
func stringValue(b []byte, field string) (string, error) {
	var v string
	if len(b) == 0 || json.Unmarshal(b, &v) != nil {
		return "", invalid(field)
	}
	return v, nil
}
func stringField(m map[string]json.RawMessage, k, field string) (string, error) {
	return stringValue(m[k], field+"/"+k)
}
func decimalField(m map[string]json.RawMessage, k, field string) (pnl.Decimal, error) {
	s, err := stringField(m, k, field)
	if err != nil {
		return pnl.Decimal{}, err
	}
	if !ordinary.MatchString(s) {
		return pnl.Decimal{}, invalid(field + "/" + k)
	}
	d, err := pnl.ParseDecimal(s)
	if err != nil {
		return pnl.Decimal{}, business("PRECISION_EXCEEDED", field+"/"+k)
	}
	return d, nil
}
func unsigned(s, field string, bits int, zero bool) (uint64, error) {
	if !digits.MatchString(s) {
		return 0, invalid(field)
	}
	v, err := strconv.ParseUint(s, 10, bits)
	if err != nil || (!zero && v == 0) {
		return 0, invalid(field)
	}
	return v, nil
}
func revision(b []byte, field string) (uint32, error) {
	v, err := unsigned(string(b), field, 32, false)
	return uint32(v), err
}
func parseTime(s, field string) (time.Time, error) {
	if !timestamp.MatchString(s) {
		return time.Time{}, invalid(field)
	}
	v, err := time.Parse(time.RFC3339Nano, s)
	if err != nil || v.Year() < 1000 {
		return time.Time{}, invalid(field)
	}
	return v.UTC(), nil
}
func codedString(m map[string]json.RawMessage, k, field string, pattern *regexp.Regexp) (string, error) {
	s, err := stringField(m, k, field)
	if err == nil && !pattern.MatchString(s) {
		err = invalid(field + "/" + k)
	}
	return s, err
}

func holding(b []byte, field string) (pnl.Holding, error) {
	m, err := object(b, "asset quantity basis_mode total_cost_usdt", "asset quantity basis_mode", field)
	if err != nil {
		return pnl.Holding{}, err
	}
	h := pnl.Holding{}
	h.Asset, err = codedString(m, "asset", field, assetSyntax)
	if err != nil {
		return h, err
	}
	h.Quantity, err = decimalField(m, "quantity", field)
	if err != nil {
		return h, err
	}
	s, err := stringField(m, "basis_mode", field)
	if err != nil {
		return h, err
	}
	h.BasisMode = pnl.Basis(s)
	if _, ok := m["total_cost_usdt"]; ok {
		v, err := decimalField(m, "total_cost_usdt", field)
		if err != nil {
			return h, err
		}
		h.TotalCost = &v
	}
	return h, nil
}
func trade(b []byte, field string) (pnl.Trade, error) {
	m, err := object(b, "symbol side quantity price quote_amount fee_asset fee_amount fee_category", "symbol side quantity price quote_amount fee_asset fee_amount", field)
	if err != nil {
		return pnl.Trade{}, err
	}
	t := pnl.Trade{}
	t.Symbol, err = codedString(m, "symbol", field, symbolSyntax)
	if err != nil {
		return t, err
	}
	t.Side, err = stringField(m, "side", field)
	if err != nil {
		return t, err
	}
	t.Quantity, err = decimalField(m, "quantity", field)
	if err != nil {
		return t, err
	}
	t.Price, err = decimalField(m, "price", field)
	if err != nil {
		return t, err
	}
	t.QuoteAmount, err = decimalField(m, "quote_amount", field)
	if err != nil {
		return t, err
	}
	t.FeeAsset, err = codedString(m, "fee_asset", field, assetSyntax)
	if err != nil {
		return t, err
	}
	t.FeeAmount, err = decimalField(m, "fee_amount", field)
	if err != nil {
		return t, err
	}
	if _, ok := m["fee_category"]; ok {
		t.FeeCategory, err = stringField(m, "fee_category", field)
	}
	return t, err
}
func event(b []byte, field string) (pnl.Event, error) {
	m, err := object(b, "event_id revision type occurred_at sequence payload", "event_id revision type", field)
	if err != nil {
		return pnl.Event{}, err
	}
	e := pnl.Event{}
	e.ID, err = codedString(m, "event_id", field, eventSyntax)
	if err != nil {
		return e, err
	}
	e.Revision, err = revision(m["revision"], field+"/revision")
	if err != nil {
		return e, err
	}
	s, err := stringField(m, "type", field)
	if err != nil {
		return e, err
	}
	e.Type = pnl.EventType(s)
	if e.Type == pnl.Void {
		if len(m) != 3 {
			return e, invalid(field)
		}
		return e, nil
	}
	s, err = stringField(m, "occurred_at", field)
	if err != nil {
		return e, err
	}
	e.OccurredAt, err = parseTime(s, field+"/occurred_at")
	if err != nil {
		return e, err
	}
	s, err = stringField(m, "sequence", field)
	if err != nil {
		return e, err
	}
	e.Sequence, err = unsigned(s, field+"/sequence", 64, false)
	if err != nil {
		return e, err
	}
	switch e.Type {
	case pnl.Opening:
		v, err := object(m["payload"], "holdings", "holdings", field+"/payload")
		if err != nil {
			return e, err
		}
		var rows []json.RawMessage
		if json.Unmarshal(v["holdings"], &rows) != nil {
			return e, invalid(field + "/payload/holdings")
		}
		if len(rows) > 100 {
			return e, business("INVALID_OPENING", field+"/payload/holdings")
		}
		for i, b := range rows {
			h, err := holding(b, fmt.Sprintf("%s/payload/holdings/%d", field, i))
			if err != nil {
				return e, err
			}
			e.Opening = append(e.Opening, h)
		}
	case pnl.TransferIn, pnl.TransferOut:
		h, err := holding(m["payload"], field+"/payload")
		if err != nil {
			return e, err
		}
		e.Transfer = &h
	case pnl.TradeEvent:
		t, err := trade(m["payload"], field+"/payload")
		if err != nil {
			return e, err
		}
		e.Trade = &t
	default:
		return e, business("INVALID_EVENT", field+"/type")
	}
	return e, nil
}
func price(b []byte, field string) (pnl.Price, error) {
	m, err := object(b, "asset observed_at revision voided price_usdt", "asset observed_at revision", field)
	if err != nil {
		return pnl.Price{}, err
	}
	p := pnl.Price{}
	p.Asset, err = codedString(m, "asset", field, assetSyntax)
	if err != nil {
		return p, err
	}
	s, err := stringField(m, "observed_at", field)
	if err != nil {
		return p, err
	}
	p.ObservedAt, err = parseTime(s, field+"/observed_at")
	if err != nil {
		return p, err
	}
	p.Revision, err = revision(m["revision"], field+"/revision")
	if err != nil {
		return p, err
	}
	if b, ok := m["voided"]; ok {
		if json.Unmarshal(b, &p.Voided) != nil {
			return p, invalid(field + "/voided")
		}
	}
	_, hasPrice := m["price_usdt"]
	if p.Voided {
		if hasPrice {
			return p, invalid(field + "/price_usdt")
		}
	} else {
		v, err := decimalField(m, "price_usdt", field)
		if err != nil {
			return p, err
		}
		p.Value = &v
	}
	return p, nil
}
func batch(b []byte, name string, limit int) (string, []json.RawMessage, error) {
	m, err := object(b, "account_id "+name, name, "")
	if err != nil {
		return "", nil, err
	}
	id, err := stringField(m, "account_id", "")
	if err != nil {
		return "", nil, err
	}
	if id == "" {
		return "", nil, invalid("/account_id")
	}
	var rows []json.RawMessage
	if json.Unmarshal(m[name], &rows) != nil {
		return "", nil, invalid("/" + name)
	}
	if len(rows) > limit {
		return "", nil, errorx.New("BATCH_TOO_LARGE", strings.ToUpper(name), "/"+name, "")
	}
	return id, rows, nil
}
