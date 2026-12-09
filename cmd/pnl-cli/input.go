package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/everfid-ever/pnl-engine/internal/pnl"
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
func validateJSON(b []byte, allowNull bool) error {
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	var value func(int) error
	value = func(depth int) error {
		if depth > 64 {
			return fmt.Errorf("JSON nesting exceeds 64")
		}
		t, err := d.Token()
		if err != nil {
			return err
		}
		if t == nil && !allowNull {
			return fmt.Errorf("input null is not allowed")
		}
		if delim, ok := t.(json.Delim); ok {
			switch delim {
			case '{':
				seen := make(map[string]bool)
				for d.More() {
					key, err := d.Token()
					if err != nil {
						return err
					}
					name, ok := key.(string)
					if !ok || seen[name] {
						return fmt.Errorf("duplicate or invalid JSON key: %v", key)
					}
					seen[name] = true
					if err := value(depth + 1); err != nil {
						return err
					}
				}
			case '[':
				for d.More() {
					if err := value(depth + 1); err != nil {
						return err
					}
				}
			default:
				return fmt.Errorf("unexpected JSON delimiter")
			}
			_, err = d.Token()
			return err
		}
		return nil
	}
	if err := value(0); err != nil {
		return err
	}
	if _, err := d.Token(); err != io.EOF {
		return fmt.Errorf("expected exactly one JSON value")
	}
	return nil
}
func decodeStrict(b []byte, v any) error {
	if err := validateJSON(b, false); err != nil {
		return err
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	return d.Decode(v)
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

func parseInput(b []byte) (pnl.Input, error) {
	var raw replayInput
	if err := decodeStrict(b, &raw); err != nil {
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
	for i, v := range raw.Events {
		e := pnl.Event{ID: v.ID, Revision: v.Revision, Type: v.Type}
		if v.Type == pnl.Void {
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
			case pnl.Opening:
				var body struct {
					Holdings []pnl.Holding `json:"holdings"`
				}
				err = decodeStrict(v.Payload, &body)
				e.Opening = body.Holdings
			case pnl.TransferIn, pnl.TransferOut:
				err = required(v.Payload, "asset", "quantity", "basis_mode")
				if err == nil {
					e.Transfer = new(pnl.Holding)
					err = decodeStrict(v.Payload, e.Transfer)
				}
			case pnl.TradeEvent:
				err = required(v.Payload, "symbol", "side", "quantity", "price", "quote_amount", "fee_asset", "fee_amount")
				if err == nil {
					e.Trade = new(pnl.Trade)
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
