package ledger

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
	"github.com/everfid-ever/pnl-engine/biz/infra/mapper/mysql/internal/rowcodec"
	"github.com/everfid-ever/pnl-engine/types/enum"
)

// LoadAll 读取全部事件和价格修订，并校验原始输入摘要。
func LoadAll(ctx context.Context, tx *sql.Tx, snap *portfolio.Snapshot) error {
	if err := queryEvents(ctx, tx, snap, `SELECT event_id,revision,event_type,occurred_at,event_order,payload,content_hash,data_version,created_at FROM events WHERE account_id=? ORDER BY event_id,revision`, snap.Account.ID); err != nil {
		return err
	}
	if err := queryPrices(ctx, tx, snap, `SELECT asset,observed_at,revision,voided,price_usdt,content_hash,data_version,created_at FROM prices WHERE account_id=? ORDER BY asset,observed_at,revision`, snap.Account.ID); err != nil {
		return err
	}
	if !portfolio.VerifyInputHashes(*snap) {
		return rowcodec.Corrupt("input hash")
	}
	return nil
}

// LoadIdentities 读取批次命中的指定修订和最新修订。
func LoadIdentities(ctx context.Context, tx *sql.Tx, account portfolio.Account, events []portfolio.EventRecord, prices []portfolio.PriceRecord) (portfolio.Snapshot, error) {
	known := portfolio.Snapshot{Account: account}
	if len(events) > 0 {
		terms := []string{}
		args := []any{account.ID}
		for _, v := range events {
			terms = append(terms, "(e.event_id=? AND (e.revision=? OR e.revision=(SELECT MAX(z.revision) FROM events z WHERE z.account_id=e.account_id AND z.event_id=e.event_id)))")
			args = append(args, v.Event.ID, v.Event.Revision)
		}
		if err := queryEvents(ctx, tx, &known, "SELECT "+eventColumns+" FROM events e WHERE e.account_id=? AND ("+strings.Join(terms, " OR ")+") ORDER BY e.event_id,e.revision", args...); err != nil {
			return known, err
		}
	}
	if len(prices) > 0 {
		terms := []string{}
		args := []any{account.ID}
		for _, v := range prices {
			terms = append(terms, "(p.asset=? AND p.observed_at=? AND (p.revision=? OR p.revision=(SELECT MAX(z.revision) FROM prices z WHERE z.account_id=p.account_id AND z.asset=p.asset AND z.observed_at=p.observed_at)))")
			args = append(args, v.Price.Asset, v.Price.ObservedAt, v.Price.Revision)
		}
		if err := queryPrices(ctx, tx, &known, "SELECT "+priceColumns+" FROM prices p WHERE p.account_id=? AND ("+strings.Join(terms, " OR ")+") ORDER BY p.asset,p.observed_at,p.revision", args...); err != nil {
			return known, err
		}
	}
	if !portfolio.VerifyInputHashes(known) {
		return known, rowcodec.Corrupt("append identity hash")
	}
	return known, nil
}

// LastEvent 查找带发生时间的事件在持久化顺序中的末尾。
func LastEvent(ctx context.Context, tx *sql.Tx, accountID string) (*pnl.EventCursor, error) {
	var last pnl.EventCursor
	err := tx.QueryRowContext(ctx, `SELECT event_id,revision,occurred_at,event_order FROM events FORCE INDEX (idx_event_boundary) WHERE account_id=? AND occurred_at IS NOT NULL ORDER BY occurred_at DESC,event_order DESC LIMIT 1`, accountID).Scan(&last.ID, &last.Revision, &last.At, &last.Sequence)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &last, nil
}

// LoadEffectiveRange 读取检查点之后的“有效输入”：事件包含同一时刻，
// 价格严格更晚；每个身份只取最新修订，VOID 不进入计算输入。
func LoadEffectiveRange(ctx context.Context, tx *sql.Tx, tail *portfolio.Snapshot, at time.Time) error {
	if err := queryEvents(ctx, tx, tail, "SELECT "+eventColumns+` FROM events e FORCE INDEX (idx_event_boundary) WHERE e.account_id=? AND e.occurred_at>=? AND e.event_type<>'VOID' AND NOT EXISTS (SELECT 1 FROM events z FORCE INDEX (PRIMARY) WHERE z.account_id=e.account_id AND z.event_id=e.event_id AND z.revision>e.revision) ORDER BY e.occurred_at,e.event_order`, tail.Account.ID, at); err != nil {
		return err
	}
	return queryPrices(ctx, tx, tail, "SELECT "+priceColumns+` FROM prices p FORCE INDEX (idx_price_boundary) WHERE p.account_id=? AND p.observed_at>? AND NOT EXISTS (SELECT 1 FROM prices z FORCE INDEX (PRIMARY) WHERE z.account_id=p.account_id AND z.asset=p.asset AND z.observed_at=p.observed_at AND z.revision>p.revision) ORDER BY p.asset,p.observed_at`, tail.Account.ID, at)
}

const eventColumns = "e.event_id,e.revision,e.event_type,e.occurred_at,e.event_order,e.payload,e.content_hash,e.data_version,e.created_at"
const priceColumns = "p.asset,p.observed_at,p.revision,p.voided,p.price_usdt,p.content_hash,p.data_version,p.created_at"

// queryEvents 解码事件行并校验摘要长度、版本范围和 VOID 列形态；
// 事件载荷由 rowcodec 严格解码，未知字段视为存储损坏。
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
		// 行版本不能超过账户发布版本，否则说明读取到了未提交或跨账户的数据。
		if len(hash) != 32 || r.DataVersion == 0 || r.DataVersion > snap.Account.DataVersion {
			rows.Close()
			return rowcodec.Corrupt("event metadata")
		}
		copy(r.ContentHash[:], hash)
		if r.Event.Type == enum.Void {
			if at.Valid || seq.Valid {
				rows.Close()
				return rowcodec.Corrupt("VOID columns")
			}
		} else {
			if !at.Valid || !seq.Valid {
				rows.Close()
				return rowcodec.Corrupt("event columns")
			}
			r.Event.OccurredAt = at.Time
			r.Event.Sequence, err = strconv.ParseUint(seq.String, 10, 64)
			if err != nil {
				rows.Close()
				return rowcodec.Corrupt("event order")
			}
		}
		if err := rowcodec.DecodeEventPayload(&r.Event, payload); err != nil {
			rows.Close()
			return rowcodec.Corrupt("event payload")
		}
		snap.Events = append(snap.Events, r)
	}
	return rows.Err()
}

// queryPrices 解码价格行并校验摘要、版本和价格文本；
// 作废观测允许价格列为空，非作废观测必须能解析出精确十进制。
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
			return rowcodec.Corrupt("price metadata")
		}
		copy(r.ContentHash[:], hash)
		if value.Valid {
			d, err := pnl.ParseDecimal(rowcodec.TrimDecimal(value.String))
			if err != nil {
				return rowcodec.Corrupt("price")
			}
			r.Price.Value = &d
		}
		snap.Prices = append(snap.Prices, r)
	}
	return rows.Err()
}
