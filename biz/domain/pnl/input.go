package pnl

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"github.com/everfid-ever/pnl-engine/types/enum"
	"github.com/everfid-ever/pnl-engine/types/errno"
)

// effective 先校验不可变修订历史，再选最高修订，最后排除撤销项，避免旧记录复活。
func (e *Engine) effective(input Input) ([]Event, map[string][]Price, error) {
	// 第一步：按事件身份和修订号建立历史；同身份同修订内容不同即输入冲突。
	events := make(map[string]map[uint32]Event)
	for _, event := range input.Events {
		if err := e.ValidateEvent(event, input.Now); err != nil {
			return nil, nil, err
		}
		// 省略费用分类统一补成 STANDARD，确保同一语义产生同一规范和摘要。
		if event.Type == enum.TradeEvent && event.Trade.FeeCategory == "" {
			t := *event.Trade
			t.FeeCategory = enum.FeeStandard
			event.Trade = &t
		}
		if events[event.ID] == nil {
			events[event.ID] = make(map[uint32]Event)
		}
		if old, ok := events[event.ID][event.Revision]; ok && !sameInput(old, event) {
			return nil, nil, invalid(errno.ReasonInputConflict, event.ID, "")
		}
		events[event.ID][event.Revision] = event
	}
	// 第二步：每个身份取最高修订；修订必须从 1 连续，首个修订不能是 VOID，
	// 最新修订是 VOID 表示该事件被整体撤销，不进入有效集合。
	ordered := make([]Event, 0, len(events))
	for id, history := range events {
		if err := continuous(history); err != nil {
			return nil, nil, invalid(errno.ReasonRevisionConflict, id, "")
		}
		first := history[1]
		if first.Type == enum.Void {
			return nil, nil, invalid(errno.ReasonRevisionConflict, id, "type")
		}
		latest := history[uint32(len(history))]
		if latest.Type != enum.Void {
			ordered = append(ordered, latest)
		}
	}
	// 有效事件按发生时间、序号排序；同一时刻重复序号会破坏回放确定性。
	sort.Slice(ordered, func(i, j int) bool {
		if ordered[i].OccurredAt.Equal(ordered[j].OccurredAt) {
			return ordered[i].Sequence < ordered[j].Sequence
		}
		return ordered[i].OccurredAt.Before(ordered[j].OccurredAt)
	})
	for i, event := range ordered {
		// 期初持仓只能出现在全局第一条；否则无法定义“之前”的余额。
		if event.Type == enum.Opening && i != 0 {
			return nil, nil, invalid(errno.ReasonInvalidOpening, event.ID, "")
		}
		if i > 0 && event.OccurredAt.Equal(ordered[i-1].OccurredAt) && event.Sequence == ordered[i-1].Sequence {
			return nil, nil, invalid(errno.ReasonAmbiguousEventOrder, event.ID, "sequence")
		}
	}
	// 价格同理：身份是 asset/observed_at，修订必须连续；
	// 最新修订为 VOID 表示该观测作废，不进入价格簿。
	type priceKey struct {
		asset string
		at    time.Time
	}
	histories := make(map[priceKey]map[uint32]Price)
	for _, price := range input.Prices {
		if err := e.ValidatePrice(price, input.Now); err != nil {
			return nil, nil, err
		}
		key := priceKey{price.Asset, price.ObservedAt.UTC()}
		if histories[key] == nil {
			histories[key] = make(map[uint32]Price)
		}
		if old, ok := histories[key][price.Revision]; ok && !sameInput(old, price) {
			return nil, nil, invalid(errno.ReasonInputConflict, "", price.Asset)
		}
		histories[key][price.Revision] = price
	}
	// 每个资产只保留最新非撤销观测，并按观测时间排序供二分查找。
	book := make(map[string][]Price)
	for key, history := range histories {
		if err := continuous(history); err != nil || history[1].Voided {
			return nil, nil, invalid(errno.ReasonRevisionConflict, "", key.asset)
		}
		latest := history[uint32(len(history))]
		if !latest.Voided {
			book[key.asset] = append(book[key.asset], latest)
		}
	}
	for asset := range book {
		sort.Slice(book[asset], func(i, j int) bool { return book[asset][i].ObservedAt.Before(book[asset][j].ObservedAt) })
	}
	return ordered, book, nil
}

func continuous[T any](history map[uint32]T) error {
	// 按实际记录数校验连续修订，避免按外部传入的大修订号执行无界循环。
	for i := 1; i <= len(history); i++ {
		if _, ok := history[uint32(i)]; !ok {
			return fmt.Errorf("non-contiguous revisions")
		}
	}
	return nil
}
func sameInput(a, b any) bool {
	x, err := json.Marshal(a)
	if err != nil {
		return false
	}
	y, err := json.Marshal(b)
	return err == nil && bytes.Equal(x, y)
}

func (e *Engine) validateHolding(h Holding, id string) error {
	a, ok := e.rules.Assets[h.Asset]
	if !ok {
		return invalid(errno.ReasonUnsupportedAsset, id, h.Asset)
	}
	if h.Quantity.Sign() <= 0 || !businessNumber(h.Quantity, a.QuantityScale) {
		return invalid(errno.ReasonPrecisionExceeded, id, "quantity")
	}
	if h.BasisMode != enum.Provided && h.BasisMode != enum.RebaseAtMark {
		return invalid(errno.ReasonInvalidBasis, id, "basis_mode")
	}
	if (h.BasisMode == enum.Provided && (h.TotalCost == nil || h.TotalCost.Sign() < 0 || !businessNumber(*h.TotalCost, 18))) || (h.BasisMode == enum.RebaseAtMark && h.TotalCost != nil) {
		return invalid(errno.ReasonInvalidBasis, id, "total_cost_usdt")
	}
	if h.Asset == "USDT" && (h.BasisMode != enum.Provided || h.TotalCost == nil || h.TotalCost.Cmp(h.Quantity) != 0) {
		return invalid(errno.ReasonInvalidBasis, id, "total_cost_usdt")
	}
	return nil
}

// ValidateEvent 校验单条事件语义；修订历史与余额合法性由 Project 统一校验。
func (e *Engine) ValidateEvent(event Event, now time.Time) error {
	if !eventSyntax.MatchString(event.ID) || event.Revision == 0 {
		return invalid(errno.ReasonInvalidEvent, event.ID, "identity")
	}
	// VOID 只表示撤销身份，不能携带发生时间、序号或任何业务载荷。
	if event.Type == enum.Void {
		if !event.OccurredAt.IsZero() || event.Sequence != 0 || len(event.Opening) > 0 || event.Transfer != nil || event.Trade != nil {
			return invalid(errno.ReasonInvalidEvent, event.ID, "VOID")
		}
		return nil
	}
	if !validTime(event.OccurredAt, now) || event.Sequence == 0 {
		return invalid(errno.ReasonInvalidEvent, event.ID, "occurred_at/sequence")
	}
	switch event.Type {
	case enum.Opening:
		if event.Trade != nil || event.Transfer != nil || len(event.Opening) == 0 || len(event.Opening) > 100 {
			return invalid(errno.ReasonInvalidOpening, event.ID, "")
		}
		seen := make(map[string]bool)
		for _, h := range event.Opening {
			if seen[h.Asset] {
				return invalid(errno.ReasonInvalidOpening, event.ID, h.Asset)
			}
			seen[h.Asset] = true
			if err := e.validateHolding(h, event.ID); err != nil {
				return err
			}
		}
	case enum.TransferIn, enum.TransferOut:
		if event.Transfer == nil || event.Trade != nil || len(event.Opening) > 0 {
			return invalid(errno.ReasonInvalidEvent, event.ID, "payload")
		}
		return e.validateHolding(*event.Transfer, event.ID)
	case enum.TradeEvent:
		if event.Trade == nil || event.Transfer != nil || len(event.Opening) > 0 {
			return invalid(errno.ReasonInvalidEvent, event.ID, "payload")
		}
		t := event.Trade
		s, ok := e.rules.Symbols[t.Symbol]
		if !ok {
			return invalid(errno.ReasonUnsupportedSymbol, event.ID, "symbol")
		}
		if t.Side != enum.SideBuy && t.Side != enum.SideSell {
			return invalid(errno.ReasonInvalidEvent, event.ID, "side")
		}
		if t.Quantity.Sign() <= 0 || t.Price.Sign() <= 0 || t.QuoteAmount.Sign() <= 0 {
			return invalid(errno.ReasonInvalidEvent, event.ID, "trade amounts")
		}
		if !businessNumber(t.Quantity, e.rules.Assets[s.Base].QuantityScale) || !businessNumber(t.Price, s.PriceScale) || !businessNumber(t.QuoteAmount, s.SettlementScale) {
			return invalid(errno.ReasonPrecisionExceeded, event.ID, "")
		}
		feeAsset, ok := e.rules.Assets[t.FeeAsset]
		if !ok || t.FeeAmount.Sign() < 0 || !businessNumber(t.FeeAmount, feeAsset.QuantityScale) || (t.FeeCategory != "" && t.FeeCategory != enum.FeeStandard && t.FeeCategory != enum.FeePT) {
			return invalid(errno.ReasonInvalidFee, event.ID, "")
		}
		// quote_amount 必须等于 quantity × price 按结算精度格式化后的值，
		// 避免同一成交出现两套互相矛盾的数量/金额。
		product, err := t.Quantity.Mul(t.Price)
		if err != nil {
			return err
		}
		expected, err := product.Format(s.SettlementScale)
		if err != nil {
			return err
		}
		if expected != t.QuoteAmount.String() {
			return invalid(errno.ReasonInvalidQuoteAmount, event.ID, "quote_amount")
		}
	default:
		return invalid(errno.ReasonInvalidEvent, event.ID, "type")
	}
	return nil
}

// ValidatePrice 校验单条价格，不要求账户已有事件或提供查询区间。
func (e *Engine) ValidatePrice(price Price, now time.Time) error {
	if _, ok := e.rules.Assets[price.Asset]; !ok || price.Asset == "USDT" {
		return invalid(errno.ReasonUnsupportedAsset, "", price.Asset)
	}
	if price.Revision == 0 || !validTime(price.ObservedAt, now) {
		return invalid(errno.ReasonInvalidPrice, "", price.Asset)
	}
	if (price.Voided && price.Value != nil) || (!price.Voided && (price.Value == nil || price.Value.Sign() <= 0 || !businessNumber(*price.Value, 18))) {
		return invalid(errno.ReasonInvalidPrice, "", price.Asset)
	}
	return nil
}

type priceBook map[string][]Price

func (book priceBook) lookup(asset string, at time.Time, maxAge time.Duration) (*Decimal, *time.Time, string) {
	// USDT 是统一估值单位，无需外部行情，也不受价格年龄限制。
	if asset == "USDT" {
		value := One()
		return &value, nil, enum.StatusComplete
	}
	prices := book[asset]
	// 取目标时刻之前或恰好同一时刻的最新有效观测，再判断价格年龄；不向未来取价。
	i := sort.Search(len(prices), func(i int) bool { return prices[i].ObservedAt.After(at) }) - 1
	if i < 0 {
		return nil, nil, enum.StatusMissingPrice
	}
	p := prices[i]
	stamp := p.ObservedAt.UTC()
	status := enum.StatusComplete
	if at.Sub(p.ObservedAt) > maxAge {
		status = enum.StatusStalePrice
	}
	mark := *p.Value
	return &mark, &stamp, status
}

func businessNumber(d Decimal, scale uint32) bool {
	_, err := ParseDecimal(d.String())
	return err == nil && d.ScaleOK(scale)
}
