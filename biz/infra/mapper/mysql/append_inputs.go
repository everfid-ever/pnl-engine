package mysql

import (
	"context"
	"database/sql"
	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
	"strconv"
)

const eventColumns = "e.event_id,e.revision,e.event_type,e.occurred_at,e.event_order,e.payload,e.content_hash,e.data_version,e.created_at"
const priceColumns = "p.asset,p.observed_at,p.revision,p.voided,p.price_usdt,p.content_hash,p.data_version,p.created_at"

func queryEvents(ctx context.Context, tx *sql.Tx, snap *portfolio.Snapshot, query string, args ...any) error {
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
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
	return rows.Err()
}
func queryPrices(ctx context.Context, tx *sql.Tx, snap *portfolio.Snapshot, query string, args ...any) error {
	rows, err := tx.QueryContext(ctx, query, args...)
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
	return rows.Err()
}
