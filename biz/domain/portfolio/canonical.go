package portfolio

import (
	"crypto/sha256"
	"encoding/json"
	"sort"
	"strconv"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
	"github.com/everfid-ever/pnl-engine/types/enum"
)

// canonicalFormat 是输入内容摘要的格式身份；改变规范化规则必须升版本，
// 否则同一业务输入会被误判为重复或冲突。
const canonicalFormat = "pnl-input-v1"

// VerifyInputHashes 在不调用金融计算器的情况下检测已存输入损坏。
// 仓储返回的记录已规范化，包括持仓排序和缺省费用类别。
func VerifyInputHashes(snapshot Snapshot) bool {
	for _, row := range snapshot.Events {
		b, err := canonicalEvent(snapshot.Account.ID, row.Event)
		if err != nil || sha256.Sum256(b) != row.ContentHash {
			return false
		}
	}
	for _, row := range snapshot.Prices {
		b, err := canonicalPrice(snapshot.Account.ID, row.Price)
		if err != nil || sha256.Sum256(b) != row.ContentHash {
			return false
		}
	}
	return true
}

type canonicalHolding struct {
	Asset    string    `json:"asset"`
	Quantity string    `json:"quantity"`
	Basis    pnl.Basis `json:"basis_mode"`
	Cost     *string   `json:"total_cost_usdt,omitempty"`
}

func holdingValue(h pnl.Holding) canonicalHolding {
	v := canonicalHolding{Asset: h.Asset, Quantity: h.Quantity.String(), Basis: h.BasisMode}
	if h.TotalCost != nil {
		s := h.TotalCost.String()
		v.Cost = &s
	}
	return v
}
func cloneHolding(h pnl.Holding) pnl.Holding {
	if h.TotalCost != nil {
		d := *h.TotalCost
		h.TotalCost = &d
	}
	return h
}

// normalizeEvent 先做金融输入校验，再统一时间精度、持仓顺序和默认费用分类，
// 最后计算内容摘要。相同业务内容必须产生相同摘要，才能支持幂等重试。
func (s *PortfolioDomain) normalizeEvent(id string, event pnl.Event, now time.Time) (EventRecord, error) {
	if err := s.engine.ValidateEvent(event, now); err != nil {
		return EventRecord{}, classify(err)
	}
	e := event
	e.OccurredAt = e.OccurredAt.UTC().Round(0)
	// 期初持仓顺序不承载业务含义，排序后摘要才不会受客户端顺序影响。
	e.Opening = make([]pnl.Holding, len(event.Opening))
	for i, h := range event.Opening {
		e.Opening[i] = cloneHolding(h)
	}
	sort.Slice(e.Opening, func(i, j int) bool { return e.Opening[i].Asset < e.Opening[j].Asset })
	if event.Transfer != nil {
		h := cloneHolding(*event.Transfer)
		e.Transfer = &h
	}
	if event.Trade != nil {
		t := *event.Trade
		// 省略费用分类等价于 STANDARD；先补默认值再摘要，避免同一语义产生两个身份。
		if t.FeeCategory == "" {
			t.FeeCategory = enum.FeeStandard
		}
		e.Trade = &t
	}
	data, err := canonicalEvent(id, e)
	if err != nil {
		return EventRecord{}, classify(err)
	}
	return EventRecord{Event: e, ContentHash: sha256.Sum256(data)}, nil
}

// canonicalEvent 生成与 MySQL JSON 键序无关的稳定字节序列。
// 摘要绑定账户和事件身份，防止同一内容跨账户复用；VOID 不包含发生时点与载荷。
func canonicalEvent(id string, e pnl.Event) ([]byte, error) {
	var payload any
	switch e.Type {
	case enum.Opening:
		h := make([]canonicalHolding, len(e.Opening))
		for i, v := range e.Opening {
			h[i] = holdingValue(v)
		}
		payload = struct {
			Holdings []canonicalHolding `json:"holdings"`
		}{h}
	case enum.TransferIn, enum.TransferOut:
		payload = holdingValue(*e.Transfer)
	case enum.TradeEvent:
		t := e.Trade
		payload = struct {
			Symbol   string `json:"symbol"`
			Side     string `json:"side"`
			Quantity string `json:"quantity"`
			Price    string `json:"price"`
			Quote    string `json:"quote_amount"`
			FeeAsset string `json:"fee_asset"`
			Fee      string `json:"fee_amount"`
			Category string `json:"fee_category"`
		}{t.Symbol, t.Side, t.Quantity.String(), t.Price.String(), t.QuoteAmount.String(), t.FeeAsset, t.FeeAmount.String(), t.FeeCategory}
	}
	at, sequence := "", ""
	if e.Type != enum.Void {
		at = e.OccurredAt.Format(time.RFC3339Nano)
		sequence = strconv.FormatUint(e.Sequence, 10)
	}
	return json.Marshal(struct {
		Format   string        `json:"format"`
		Kind     string        `json:"kind"`
		Account  string        `json:"account_id"`
		ID       string        `json:"event_id"`
		Revision uint32        `json:"revision"`
		Type     pnl.EventType `json:"type"`
		At       string        `json:"occurred_at,omitempty"`
		Sequence string        `json:"sequence,omitempty"`
		Payload  any           `json:"payload,omitempty"`
	}{canonicalFormat, "event", id, e.ID, e.Revision, e.Type, at, sequence, payload})
}

// normalizePrice 校验价格观测并统一 UTC 微秒精度；
// 是否作废由 Voided 表达，作废修订不携带价格值。
func (s *PortfolioDomain) normalizePrice(id string, price pnl.Price, now time.Time) (PriceRecord, error) {
	if err := s.engine.ValidatePrice(price, now); err != nil {
		return PriceRecord{}, classify(err)
	}
	p := price
	p.ObservedAt = p.ObservedAt.UTC().Round(0)
	if p.Value != nil {
		d := *p.Value
		p.Value = &d
	}
	data, err := canonicalPrice(id, p)
	if err != nil {
		return PriceRecord{}, classify(err)
	}
	return PriceRecord{Price: p, ContentHash: sha256.Sum256(data)}, nil
}

// canonicalPrice 生成价格观测的稳定摘要；身份是 asset/observed_at/revision。
func canonicalPrice(id string, p pnl.Price) ([]byte, error) {
	var value *string
	if p.Value != nil {
		v := p.Value.String()
		value = &v
	}
	return json.Marshal(struct {
		Format   string  `json:"format"`
		Kind     string  `json:"kind"`
		Account  string  `json:"account_id"`
		Asset    string  `json:"asset"`
		At       string  `json:"observed_at"`
		Revision uint32  `json:"revision"`
		Voided   bool    `json:"voided"`
		Value    *string `json:"price_usdt,omitempty"`
	}{canonicalFormat, "price", id, p.Asset, p.ObservedAt.Format(time.RFC3339Nano), p.Revision, p.Voided, value})
}
