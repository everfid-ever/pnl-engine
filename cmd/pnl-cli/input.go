package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
	"github.com/everfid-ever/pnl-engine/pkg/jsonstrict"
	"github.com/everfid-ever/pnl-engine/types/enum"
)

const maxFileBytes = 32 << 20

// readFile 读取离线输入并硬性限制 32MiB，防止误传超大文件耗尽内存。
func readFile(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxFileBytes+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxFileBytes {
		return nil, fmt.Errorf("file exceeds 32 MiB: %s", path)
	}
	return b, nil
}

// required 检查载荷中必须出现的顶层字段；额外字段由后续严格解码拒绝。
func required(b []byte, names ...string) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(b, &fields); err != nil {
		return err
	}
	for _, name := range names {
		if _, ok := fields[name]; !ok {
			return fmt.Errorf("missing field %s", name)
		}
	}
	return nil
}

// parseTime 只接受以 Z 结尾的 UTC 时间，且小数位不超过微秒，
// 与服务端持久化精度保持一致。
func parseTime(s string) (time.Time, error) {
	if !strings.HasSuffix(s, "Z") {
		return time.Time{}, fmt.Errorf("time must end in Z: %s", s)
	}
	if i := strings.IndexByte(s, '.'); i >= 0 && len(s)-i-2 > 6 {
		return time.Time{}, fmt.Errorf("time exceeds microsecond precision")
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}, err
	}
	return t.UTC(), nil
}

type eventInput struct {
	ID       string          `json:"event_id"`
	Revision uint32          `json:"revision"`
	Type     pnl.EventType   `json:"type"`
	At       *string         `json:"occurred_at"`
	Sequence *string         `json:"sequence"`
	Payload  json.RawMessage `json:"payload"`
}
type priceInput struct {
	Asset    string          `json:"asset"`
	At       string          `json:"observed_at"`
	Revision uint32          `json:"revision"`
	Voided   bool            `json:"voided"`
	Price    json.RawMessage `json:"price_usdt"`
}
type replayInput struct {
	Now    string       `json:"now"`
	From   string       `json:"from_date"`
	To     string       `json:"to_date"`
	At     *string      `json:"at"`
	Events []eventInput `json:"events"`
	Prices []priceInput `json:"prices"`
}

// parseInput 把离线回放 JSON 严格解析为纯计算输入。
// 解析阶段只做形状/精度校验，金融规则校验由后续 pnl.Engine 执行。
func parseInput(b []byte) (pnl.Input, error) {
	var raw replayInput
	if err := jsonstrict.Decode(b, &raw); err != nil {
		return pnl.Input{}, err
	}
	var input pnl.Input
	var err error
	input.Now, err = parseTime(raw.Now)
	if err != nil {
		return input, err
	}
	input.From, err = time.Parse(time.DateOnly, raw.From)
	if err != nil {
		return input, err
	}
	input.To, err = time.Parse(time.DateOnly, raw.To)
	if err != nil {
		return input, err
	}
	if raw.At != nil {
		input.At, err = parseTime(*raw.At)
		if err != nil {
			return input, err
		}
	}
	// VOID 只保留身份和修订；其他事件必须同时提供时点、序号和对应类型载荷。
	for i, v := range raw.Events {
		e := pnl.Event{ID: v.ID, Revision: v.Revision, Type: v.Type}
		if v.Type == enum.Void {
			if v.At != nil || v.Sequence != nil || len(v.Payload) != 0 {
				return input, fmt.Errorf("events[%d]: VOID must omit time, sequence and payload", i)
			}
		} else {
			if v.At == nil || v.Sequence == nil || len(v.Payload) == 0 {
				return input, fmt.Errorf("events[%d]: missing time, sequence or payload", i)
			}
			e.OccurredAt, err = parseTime(*v.At)
			if err != nil {
				return input, fmt.Errorf("events[%d]: %w", i, err)
			}
			if *v.Sequence == "" || strings.TrimLeft(*v.Sequence, "0123456789") != "" {
				return input, fmt.Errorf("events[%d]: sequence must be an unsigned integer string", i)
			}
			e.Sequence, err = strconv.ParseUint(*v.Sequence, 10, 64)
			if err != nil {
				return input, err
			}
			switch v.Type {
			case enum.Opening:
				var body struct {
					Holdings []pnl.Holding `json:"holdings"`
				}
				err = jsonstrict.Decode(v.Payload, &body)
				e.Opening = body.Holdings
			case enum.TransferIn, enum.TransferOut:
				err = required(v.Payload, "asset", "quantity", "basis_mode")
				if err == nil {
					e.Transfer = new(pnl.Holding)
					err = jsonstrict.Decode(v.Payload, e.Transfer)
				}
			case enum.TradeEvent:
				err = required(v.Payload, "symbol", "side", "quantity", "price", "quote_amount", "fee_asset", "fee_amount")
				if err == nil {
					e.Trade = new(pnl.Trade)
					err = jsonstrict.Decode(v.Payload, e.Trade)
				}
			default:
				return input, fmt.Errorf("events[%d]: unsupported type", i)
			}
			if err != nil {
				return input, fmt.Errorf("events[%d]: %w", i, err)
			}
		}
		input.Events = append(input.Events, e)
	}
	// 价格身份是 asset/observed_at；作废修订必须没有价格值，
	// 非作废修订必须提供可解析的精确十进制。
	for i, v := range raw.Prices {
		p := pnl.Price{Asset: v.Asset, Revision: v.Revision, Voided: v.Voided}
		p.ObservedAt, err = parseTime(v.At)
		if err != nil {
			return input, fmt.Errorf("prices[%d]: %w", i, err)
		}
		if v.Voided {
			if len(v.Price) != 0 {
				return input, fmt.Errorf("prices[%d]: voided price must omit price_usdt", i)
			}
		} else {
			p.Value = new(pnl.Decimal)
			if len(v.Price) == 0 {
				return input, fmt.Errorf("prices[%d]: price_usdt required", i)
			}
			if err := json.Unmarshal(v.Price, p.Value); err != nil {
				return input, err
			}
		}
		input.Prices = append(input.Prices, p)
	}
	return input, nil
}
