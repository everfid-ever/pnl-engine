package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/application/dto"
	"github.com/everfid-ever/pnl-engine/biz/application/service"
	"github.com/everfid-ever/pnl-engine/pkg/jsonstrict"
)

const maxFileBytes = 32 << 20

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

// Scan before decoding: encoding/json's unknown-field option does not reject
// duplicate keys. Input nulls are forbidden; expected results can contain null.
func validateJSON(b []byte, allowNull bool) error { return jsonstrict.Validate(b, allowNull) }
func decodeStrict(b []byte, v any) error {
	if err := jsonstrict.Decode(b, v); err != nil {
		return err
	}
	switch value := v.(type) {
	case *dto.Holding:
		return service.ValidateHolding(*value)
	case *dto.Trade:
		return service.ValidateTrade(*value)
	case *struct {
		Holdings []dto.Holding `json:"holdings"`
	}:
		for _, holding := range value.Holdings {
			if err := service.ValidateHolding(holding); err != nil {
				return err
			}
		}
	}
	return nil
}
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
	Type     dto.EventType   `json:"type"`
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

func parseInput(b []byte) (dto.Input, error) {
	var raw replayInput
	if err := decodeStrict(b, &raw); err != nil {
		return dto.Input{}, err
	}
	var input dto.Input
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
	for i, v := range raw.Events {
		e := dto.Event{ID: v.ID, Revision: v.Revision, Type: v.Type}
		if v.Type == dto.Void {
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
			case dto.Opening:
				var body struct {
					Holdings []dto.Holding `json:"holdings"`
				}
				err = decodeStrict(v.Payload, &body)
				e.Opening = body.Holdings
			case dto.TransferIn, dto.TransferOut:
				err = required(v.Payload, "asset", "quantity", "basis_mode")
				if err == nil {
					e.Transfer = new(dto.Holding)
					err = decodeStrict(v.Payload, e.Transfer)
				}
			case dto.TradeEvent:
				err = required(v.Payload, "symbol", "side", "quantity", "price", "quote_amount", "fee_asset", "fee_amount")
				if err == nil {
					e.Trade = new(dto.Trade)
					err = decodeStrict(v.Payload, e.Trade)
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
	for i, v := range raw.Prices {
		p := dto.Price{Asset: v.Asset, Revision: v.Revision, Voided: v.Voided}
		p.ObservedAt, err = parseTime(v.At)
		if err != nil {
			return input, fmt.Errorf("prices[%d]: %w", i, err)
		}
		if v.Voided {
			if len(v.Price) != 0 {
				return input, fmt.Errorf("prices[%d]: voided price must omit price_usdt", i)
			}
		} else {
			p.Value = new(dto.Decimal)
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
