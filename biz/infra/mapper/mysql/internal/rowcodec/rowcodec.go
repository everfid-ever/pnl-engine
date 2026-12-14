package rowcodec

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
	"github.com/everfid-ever/pnl-engine/types/enum"
)

func Corrupt(what string) error {
	return fmt.Errorf("%w: invalid stored %s", portfolio.ErrUnavailable, what)
}

// Decode 严格解码单个 JSON 值：拒绝未知字段和尾随内容，
// 让模式漂移或损坏的持久化数据尽早暴露，而不是被静默忽略。
func Decode(data []byte, out any) error {
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(out); err != nil {
		return err
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return fmt.Errorf("extra JSON value")
	}
	return nil
}

// EncodeEventPayload 按事件类型序列化业务载荷；VOID 没有载荷，
// 未知类型视为损坏而不是退回通用 JSON。
func EncodeEventPayload(e pnl.Event) (any, error) {
	switch e.Type {
	case enum.Void:
		return nil, nil
	case enum.Opening:
		return json.Marshal(struct {
			Holdings []pnl.Holding `json:"holdings"`
		}{e.Opening})
	case enum.TransferIn, enum.TransferOut:
		return json.Marshal(e.Transfer)
	case enum.TradeEvent:
		return json.Marshal(e.Trade)
	default:
		return nil, Corrupt("event type")
	}
}

// DecodeEventPayload 根据事件类型还原载荷，并校验 VOID 必须为空载荷。
func DecodeEventPayload(e *pnl.Event, b []byte) error {
	switch e.Type {
	case enum.Void:
		if len(b) != 0 {
			return Corrupt("VOID payload")
		}
		return nil
	case enum.Opening:
		var v struct {
			Holdings []pnl.Holding `json:"holdings"`
		}
		if err := Decode(b, &v); err != nil {
			return err
		}
		e.Opening = v.Holdings
		return nil
	case enum.TransferIn, enum.TransferOut:
		e.Transfer = new(pnl.Holding)
		return Decode(b, e.Transfer)
	case enum.TradeEvent:
		e.Trade = new(pnl.Trade)
		return Decode(b, e.Trade)
	default:
		return Corrupt("event type")
	}
}

// TrimDecimal 去掉 MySQL 定点列补齐的尾零和负零，把存储表示还原为规范十进制文本。
func TrimDecimal(s string) string {
	if strings.Contains(s, ".") {
		s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	}
	if s == "-0" {
		return "0"
	}
	return s
}
