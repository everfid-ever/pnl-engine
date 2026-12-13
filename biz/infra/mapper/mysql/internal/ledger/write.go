package ledger

import (
	"context"
	"database/sql"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
	"github.com/everfid-ever/pnl-engine/biz/infra/mapper/mysql/internal/rowcodec"
)

// Append 写入已校验的输入修订，提交由仓储调用方负责。
func Append(ctx context.Context, tx *sql.Tx, id string, events []portfolio.EventRecord, prices []portfolio.PriceRecord) error {
	for _, r := range events {
		payload, err := rowcodec.EncodeEventPayload(r.Event)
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
	for _, r := range prices {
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
