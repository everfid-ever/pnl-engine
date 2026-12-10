package mysql

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"strconv"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
)

func corrupt(what string) error {
	return fmt.Errorf("%w: invalid stored %s", portfolio.ErrUnavailable, what)
}
func decode(data []byte, out any) error {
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
func eventPayload(e pnl.Event) (any, error) {
	switch e.Type {
	case pnl.Void:
		return nil, nil
	case pnl.Opening:
		return json.Marshal(struct {
			Holdings []pnl.Holding `json:"holdings"`
		}{e.Opening})
	case pnl.TransferIn, pnl.TransferOut:
		return json.Marshal(e.Transfer)
	case pnl.TradeEvent:
		return json.Marshal(e.Trade)
	default:
		return nil, corrupt("event type")
	}
}
func readPayload(e *pnl.Event, b []byte) error {
	switch e.Type {
	case pnl.Void:
		if len(b) != 0 {
			return corrupt("VOID payload")
		}
		return nil
	case pnl.Opening:
		var v struct {
			Holdings []pnl.Holding `json:"holdings"`
		}
		if err := decode(b, &v); err != nil {
			return err
		}
		e.Opening = v.Holdings
		return nil
	case pnl.TransferIn, pnl.TransferOut:
		e.Transfer = new(pnl.Holding)
		return decode(b, e.Transfer)
	case pnl.TradeEvent:
		e.Trade = new(pnl.Trade)
		return decode(b, e.Trade)
	default:
		return corrupt("event type")
	}
}

func loadInputs(ctx context.Context, tx *sql.Tx, snap *portfolio.Snapshot) error {
	rows, err := tx.QueryContext(ctx, `SELECT event_id,revision,event_type,occurred_at,event_order,payload,content_hash,data_version,created_at FROM events WHERE account_id=? ORDER BY event_id,revision`, snap.Account.ID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var r portfolio.EventRecord
		var at sql.NullTime
		var seq sql.NullString
		var payload, hash []byte
		if err := rows.Scan(&r.Event.ID, &r.Event.Revision, &r.Event.Type, &at, &seq, &payload, &hash, &r.DataVersion, &r.CreatedAt); err != nil {
			rows.Close()
			return err
		}
		if len(hash) != 32 || r.DataVersion == 0 || r.DataVersion > snap.Account.DataVersion {
			rows.Close()
			return corrupt("event metadata")
		}
		copy(r.ContentHash[:], hash)
		if r.Event.Type == pnl.Void {
			if at.Valid || seq.Valid {
				rows.Close()
				return corrupt("VOID columns")
			}
		} else {
			if !at.Valid || !seq.Valid {
				rows.Close()
				return corrupt("event columns")
			}
			r.Event.OccurredAt = at.Time
			r.Event.Sequence, err = strconv.ParseUint(seq.String, 10, 64)
			if err != nil {
				rows.Close()
				return corrupt("event order")
			}
		}
		if err := readPayload(&r.Event, payload); err != nil {
			rows.Close()
			return corrupt("event payload")
		}
		snap.Events = append(snap.Events, r)
	}
	err = rows.Err()
	closeErr := rows.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	rows, err = tx.QueryContext(ctx, `SELECT asset,observed_at,revision,voided,price_usdt,content_hash,data_version,created_at FROM prices WHERE account_id=? ORDER BY asset,observed_at,revision`, snap.Account.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var r portfolio.PriceRecord
		var value sql.NullString
		var hash []byte
		if err := rows.Scan(&r.Price.Asset, &r.Price.ObservedAt, &r.Price.Revision, &r.Price.Voided, &value, &hash, &r.DataVersion, &r.CreatedAt); err != nil {
			return err
		}
		if len(hash) != 32 || r.DataVersion == 0 || r.DataVersion > snap.Account.DataVersion {
			return corrupt("price metadata")
		}
		copy(r.ContentHash[:], hash)
		if value.Valid {
			d, err := pnl.ParseDecimal(trimDecimal(value.String))
			if err != nil {
				return corrupt("price")
			}
			r.Price.Value = &d
		}
		snap.Prices = append(snap.Prices, r)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if !portfolio.VerifyInputHashes(*snap) {
		return corrupt("input hash")
	}
	return nil
}

func appendInputs(ctx context.Context, tx *sql.Tx, id string, c portfolio.Change) error {
	for _, r := range c.Events {
		payload, err := eventPayload(r.Event)
		if err != nil {
			return err
		}
		var at, seq any
		if r.Event.Type != pnl.Void {
			at, seq = r.Event.OccurredAt.UTC(), r.Event.Sequence
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO events(account_id,event_id,revision,event_type,occurred_at,event_order,payload,content_hash,data_version,created_at) VALUES(?,?,?,?,?,?,?,?,?,?)`, id, r.Event.ID, r.Event.Revision, r.Event.Type, at, seq, payload, r.ContentHash[:], r.DataVersion, r.CreatedAt.UTC())
		if err != nil {
			return err
		}
	}
	for _, r := range c.Prices {
		var value any
		if r.Price.Value != nil {
			value = r.Price.Value.String()
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO prices(account_id,asset,observed_at,revision,voided,price_usdt,content_hash,data_version,created_at) VALUES(?,?,?,?,?,?,?,?,?)`, id, r.Price.Asset, r.Price.ObservedAt.UTC(), r.Price.Revision, r.Price.Voided, value, r.ContentHash[:], r.DataVersion, r.CreatedAt.UTC())
		if err != nil {
			return err
		}
	}
	return nil
}
