package ingest

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/everfid-ever/pnl-engine/biz/application/internal"
	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"

	"github.com/everfid-ever/pnl-engine/pkg/errorx"
)

var ordinary = regexp.MustCompile(`^-?(0|[1-9][0-9]*)(\.[0-9]+)?$`)
var digits = regexp.MustCompile(`^[0-9]+$`)
var eventSyntax = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,95}$`)

func business(reason, field string) error {
	return errorx.New("VALIDATION_FAILED", reason, field, "")
}

// decimalField 先用正则限制十进制文本形式，再解析为定点数；
// 全程不经过 float，避免精度和科学计数法带来的歧义。
func decimalField(m map[string]json.RawMessage, k, field string) (pnl.Decimal, error) {
	s, err := internal.StringField(m, k, field)
	if err != nil {
		return pnl.Decimal{}, err
	}
	if !ordinary.MatchString(s) {
		return pnl.Decimal{}, internal.Invalid(field + "/" + k)
	}
	d, err := pnl.ParseDecimal(s)
	if err != nil {
		return pnl.Decimal{}, business("PRECISION_EXCEEDED", field+"/"+k)
	}
	return d, nil
}

// unsigned 只接受纯数字串；修订号、序号等业务标识不允许前导零或符号。
func unsigned(s, field string, bits int, zero bool) (uint64, error) {
	if !digits.MatchString(s) {
		return 0, internal.Invalid(field)
	}
	v, err := strconv.ParseUint(s, 10, bits)
	if err != nil || (!zero && v == 0) {
		return 0, internal.Invalid(field)
	}
	return v, nil
}
func revision(b []byte, field string) (uint32, error) {
	v, err := unsigned(string(b), field, 32, false)
	return uint32(v), err
}
func codedString(m map[string]json.RawMessage, k, field string, match func(string) bool) (string, error) {
	s, err := internal.StringField(m, k, field)
	if err == nil && !match(s) {
		err = internal.Invalid(field + "/" + k)
	}
	return s, err
}

// holding 解析期初/充提共用的持仓结构；total_cost_usdt 可选，
// 其含义由 basis_mode 决定，解析阶段不做金融解释。
func holding(b []byte, field string) (pnl.Holding, error) {
	m, err := internal.Object(b, "asset quantity basis_mode total_cost_usdt", "asset quantity basis_mode", field)
	if err != nil {
		return pnl.Holding{}, err
	}
	h := pnl.Holding{}
	h.Asset, err = codedString(m, "asset", field, internal.MatchAsset)
	if err != nil {
		return h, err
	}
	h.Quantity, err = decimalField(m, "quantity", field)
	if err != nil {
		return h, err
	}
	s, err := internal.StringField(m, "basis_mode", field)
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

// trade 保留原始成交数量/金额、quote 换算值和费用分类；
// 费用资产可以与交易资产不同，估值由后续计算统一处理。
func trade(b []byte, field string) (pnl.Trade, error) {
	m, err := internal.Object(b, "symbol side quantity price quote_amount fee_asset fee_amount fee_category", "symbol side quantity price quote_amount fee_asset fee_amount", field)
	if err != nil {
		return pnl.Trade{}, err
	}
	t := pnl.Trade{}
	t.Symbol, err = codedString(m, "symbol", field, internal.MatchSymbol)
	if err != nil {
		return t, err
	}
	t.Side, err = internal.StringField(m, "side", field)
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
	t.FeeAsset, err = codedString(m, "fee_asset", field, internal.MatchAsset)
	if err != nil {
		return t, err
	}
	t.FeeAmount, err = decimalField(m, "fee_amount", field)
	if err != nil {
		return t, err
	}
	if _, ok := m["fee_category"]; ok {
		t.FeeCategory, err = internal.StringField(m, "fee_category", field)
	}
	return t, err
}

// event 按类型解析载荷：VOID 只允许身份和修订，OPENING/充提/成交
// 各自有独立字段集；未知类型直接拒绝，避免宽松透传。
func event(b []byte, field string) (pnl.Event, error) {
	m, err := internal.Object(b, "event_id revision type occurred_at sequence payload", "event_id revision type", field)
	if err != nil {
		return pnl.Event{}, err
	}
	e := pnl.Event{}
	e.ID, err = codedString(m, "event_id", field, eventSyntax.MatchString)
	if err != nil {
		return e, err
	}
	e.Revision, err = revision(m["revision"], field+"/revision")
	if err != nil {
		return e, err
	}
	s, err := internal.StringField(m, "type", field)
	if err != nil {
		return e, err
	}
	e.Type = pnl.EventType(s)
	// 删除事件不携带发生时间/序号/载荷，防止同一删除被解释成不同业务时点。
	if e.Type == pnl.Void {
		if len(m) != 3 {
			return e, internal.Invalid(field)
		}
		return e, nil
	}
	s, err = internal.StringField(m, "occurred_at", field)
	if err != nil {
		return e, err
	}
	e.OccurredAt, err = internal.ParseTime(s, field+"/occurred_at")
	if err != nil {
		return e, err
	}
	s, err = internal.StringField(m, "sequence", field)
	if err != nil {
		return e, err
	}
	e.Sequence, err = unsigned(s, field+"/sequence", 64, false)
	if err != nil {
		return e, err
	}
	switch e.Type {
	case pnl.Opening:
		v, err := internal.Object(m["payload"], "holdings", "holdings", field+"/payload")
		if err != nil {
			return e, err
		}
		var rows []json.RawMessage
		if json.Unmarshal(v["holdings"], &rows) != nil {
			return e, internal.Invalid(field + "/payload/holdings")
		}
		// 期初持仓数量上限同时约束请求体大小和后续分配计算量。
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

// price 解析价格观测；voided=true 表示该观测作废，此时必须没有价格值。
func price(b []byte, field string) (pnl.Price, error) {
	m, err := internal.Object(b, "asset observed_at revision voided price_usdt", "asset observed_at revision", field)
	if err != nil {
		return pnl.Price{}, err
	}
	p := pnl.Price{}
	p.Asset, err = codedString(m, "asset", field, internal.MatchAsset)
	if err != nil {
		return p, err
	}
	s, err := internal.StringField(m, "observed_at", field)
	if err != nil {
		return p, err
	}
	p.ObservedAt, err = internal.ParseTime(s, field+"/observed_at")
	if err != nil {
		return p, err
	}
	p.Revision, err = revision(m["revision"], field+"/revision")
	if err != nil {
		return p, err
	}
	if b, ok := m["voided"]; ok {
		if json.Unmarshal(b, &p.Voided) != nil {
			return p, internal.Invalid(field + "/voided")
		}
	}
	_, hasPrice := m["price_usdt"]
	if p.Voided {
		if hasPrice {
			return p, internal.Invalid(field + "/price_usdt")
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

// batch 提取 account_id 和记录数组，并执行批次数量上限检查；
// 严格解析放在调用方逐条进行，便于返回精确的失败位置。
func batch(b []byte, name string, limit int) (string, []json.RawMessage, error) {
	m, err := internal.Object(b, "account_id "+name, name, "")
	if err != nil {
		return "", nil, err
	}
	id, err := internal.StringField(m, "account_id", "")
	if err != nil {
		return "", nil, err
	}
	if id == "" {
		return "", nil, internal.Invalid("/account_id")
	}
	var rows []json.RawMessage
	if json.Unmarshal(m[name], &rows) != nil {
		return "", nil, internal.Invalid("/" + name)
	}
	if len(rows) > limit {
		return "", nil, errorx.New("BATCH_TOO_LARGE", strings.ToUpper(name), "/"+name, "")
	}
	return id, rows, nil
}
