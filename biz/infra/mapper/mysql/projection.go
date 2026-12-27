package mysql

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"sort"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
	"github.com/everfid-ever/pnl-engine/biz/infra/mapper/mysql/internal/rowcodec"
	"github.com/everfid-ever/pnl-engine/biz/infra/readmodel"
)

// 先把 MySQL JSON 解码为类型化行，再验证规范内容摘要。
type assetRow struct {
	Asset        string
	At           time.Time
	Amount       string
	Value, Daily *string
	State        pnl.AssetState
}
type tradeRow struct {
	Symbol, Base, Quote string
	At                  time.Time
	State               pnl.TradeState
}

func decimalPtr(v *pnl.Decimal) *string {
	if v == nil {
		return nil
	}
	s := v.String()
	return &s
}
func nullString(v sql.NullString) *string {
	if !v.Valid {
		return nil
	}
	s := v.String
	return &s
}

// verifyPublicationHeader 只验证发布头，供通知读取和完整查询共享。
func verifyPublicationHeader(account portfolio.Account, m manifest) error {
	if account.ProjectedVersion != account.DataVersion {
		return rowcodec.Corrupt("projection version")
	}
	if !bytes.Equal(publicationHash(account, m), m.hash) {
		return rowcodec.Corrupt("projection checksum/counts")
	}
	if m.format != 3 {
		return rowcodec.Corrupt("unsupported projection format; explicit rebuild required")
	}
	if m.from.Valid && (!m.through.Valid || m.from.Time.After(m.through.Time)) {
		return rowcodec.Corrupt("projection boundaries")
	}
	if !m.from.Valid && (m.assets != 0 || m.trades != 0) {
		return rowcodec.Corrupt("empty projection")
	}
	if m.from.Valid && m.assets == 0 {
		return rowcodec.Corrupt("missing projection")
	}
	return nil
}

// verifyProjection 逐行解码并校验已存投影：格式与边界、行版本/规则身份、
// 状态元数据、行摘要，以及发布头摘要和行数。普通查询不能跳过全量校验。
func verifyProjection(ctx context.Context, tx *sql.Tx, snap *portfolio.Snapshot, m *manifest, image *readmodel.Image) error {
	if err := verifyPublicationHeader(snap.Account, *m); err != nil {
		return err
	}
	assets, trades := 0, 0
	rows, err := tx.QueryContext(ctx, `SELECT asset,as_of,asset_amount,asset_value,daily_pnl,state,data_version,rules_version,state_hash FROM asset_pnl WHERE account_id=? ORDER BY asset,as_of`, snap.Account.ID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var r assetRow
		var value, daily sql.NullString
		var state, rowHash []byte
		var version uint64
		var rules string
		if err := rows.Scan(&r.Asset, &r.At, &r.Amount, &value, &daily, &state, &version, &rules, &rowHash); err != nil {
			rows.Close()
			return err
		}
		r.Amount = rowcodec.TrimDecimal(r.Amount)
		r.Value, r.Daily = nullString(value), nullString(daily)
		if err := rowcodec.Decode(state, &r.State); err != nil {
			rows.Close()
			return rowcodec.Corrupt("asset state")
		}
		if !validRow(*snap, *m, r.At, version, rules) || !validAssetState(r.State, snap.Account.RulesDigest, m) || r.State.RulesVersion != rules || !r.State.AsOf.Equal(r.At) || r.State.Quantity != r.Amount {
			rows.Close()
			return rowcodec.Corrupt("asset state metadata")
		}
		if !bytes.Equal(rowHash, resultHash(snap.Account.ID, version, rules, "asset-v2", r)) {
			rows.Close()
			return rowcodec.Corrupt("asset row checksum")
		}
		snap.AssetStates = append(snap.AssetStates, pnl.CheckpointAsset{Asset: r.Asset, State: r.State})
		// 使用已校验的存储行，保留状态中的精确字符串和缺价空值。
		if image != nil {
			payload, err := json.Marshal(r)
			if err != nil {
				rows.Close()
				return err
			}
			image.Rows = append(image.Rows, readmodel.Row{Kind: "asset", Entity: r.Asset, AsOf: r.At.UTC().Format(time.RFC3339Nano), RowVersion: version, Payload: string(payload)})
		}
		assets++
	}
	err = rows.Err()
	closeErr := rows.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	rows, err = tx.QueryContext(ctx, `SELECT symbol,base_asset,quote_asset,as_of,state,data_version,rules_version,state_hash FROM trade_pnl WHERE account_id=? ORDER BY symbol,as_of`, snap.Account.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var r tradeRow
		var state, rowHash []byte
		var version uint64
		var rules string
		if err := rows.Scan(&r.Symbol, &r.Base, &r.Quote, &r.At, &state, &version, &rules, &rowHash); err != nil {
			return err
		}
		if err := rowcodec.Decode(state, &r.State); err != nil {
			return rowcodec.Corrupt("trade state")
		}
		if !validRow(*snap, *m, r.At, version, rules) || !validTradeState(r.State, snap.Account.RulesDigest, m) || r.State.RulesVersion != rules || !r.State.AsOf.Equal(r.At) {
			return rowcodec.Corrupt("trade state metadata")
		}
		if !bytes.Equal(rowHash, resultHash(snap.Account.ID, version, rules, "trade-v2", r)) {
			return rowcodec.Corrupt("trade row checksum")
		}
		if image != nil {
			payload, err := json.Marshal(r)
			if err != nil {
				return err
			}
			image.Rows = append(image.Rows, readmodel.Row{Kind: "trade", Entity: r.Symbol, AsOf: r.At.UTC().Format(time.RFC3339Nano), RowVersion: version, Payload: string(payload)})
		}
		trades++
	}
	if err := rows.Err(); err != nil {
		return err
	}
	// 逐行校验后核对实际数量与已验证的发布头。
	if assets != m.assets || trades != m.trades {
		return rowcodec.Corrupt("projection checksum/counts")
	}
	return nil
}
func validRow(s portfolio.Snapshot, m manifest, at time.Time, v uint64, rules string) bool {
	return m.from.Valid && m.through.Valid && !at.Before(m.from.Time) && !at.After(m.through.Time) && (v > 0 && v <= s.Account.DataVersion) && rules == s.Account.RulesVersion
}

// writeProjection 验证待写投影的元数据后，整体替换资产行、交易行、
// 账户发布头和检查点链。调用方事务负责原子提交，失败时全部回滚。
func writeProjection(ctx context.Context, tx *sql.Tx, id string, p pnl.Projection, v uint64, rules string, eventCount, priceCount int) error {
	if !validDigest(p.RulesDigest) || p.SchemaVersion != 2 {
		return rowcodec.Corrupt("projection identity")
	}
	m := &manifest{}
	for _, row := range p.Assets {
		if row.State.SchemaVersion != p.SchemaVersion || !validAssetState(row.State, p.RulesDigest, m) || row.State.RulesVersion != rules || !row.State.AsOf.Equal(row.AsOf) {
			return rowcodec.Corrupt("asset state metadata")
		}
	}
	for _, row := range p.Trades {
		if row.State.SchemaVersion != p.SchemaVersion || !validTradeState(row.State, p.RulesDigest, m) || row.State.RulesVersion != rules || !row.State.AsOf.Equal(row.AsOf) {
			return rowcodec.Corrupt("trade state metadata")
		}
	}
	// 压缩只省略与最近已存状态相同的行；任何数量、累计流、费用或估值变化都会落库。
	assets, trades := projectionRows(p)
	// 完整发布采用整体替换：先删旧派生行，再按确定顺序重写。
	for _, table := range []string{"asset_pnl", "trade_pnl"} {
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+table+" WHERE account_id=?", id); err != nil {
			return err
		}
	}
	for _, r := range assets {
		state, err := json.Marshal(r.State)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO asset_pnl(account_id,asset,as_of,asset_amount,asset_value,daily_pnl,state,data_version,rules_version,state_hash) VALUES(?,?,?,?,?,?,?,?,?,?)`, id, r.Asset, r.At, r.Amount, r.Value, r.Daily, state, v, rules, resultHash(id, v, rules, "asset-v2", r))
		if err != nil {
			return err
		}
	}
	for _, r := range trades {
		state, err := json.Marshal(r.State)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO trade_pnl(account_id,symbol,base_asset,quote_asset,as_of,state,data_version,rules_version,state_hash) VALUES(?,?,?,?,?,?,?,?,?)`, id, r.Symbol, r.Base, r.Quote, r.At, state, v, rules, resultHash(id, v, rules, "trade-v2", r))
		if err != nil {
			return err
		}
	}
	// 行写完后更新账户发布头：数据/投影版本、规则身份、边界、输入计数和行数；
	// 随后写入检查点链，二者都仍在同一事务中。
	var from, through any
	if p.From != nil {
		from = p.From.UTC()
	}
	if !p.Through.IsZero() {
		through = p.Through.UTC()
	}
	_, err := tx.ExecContext(ctx, `UPDATE accounts SET data_version=?,projected_data_version=?,projection_rules_version=?,projection_rules_digest=?,event_records=?,price_records=?,projection_from=?,projection_through=?,projection_asset_rows=?,projection_trade_rows=? WHERE account_id=?`, v, v, rules, p.RulesDigest, eventCount, priceCount, from, through, len(assets), len(trades), id)
	if err != nil {
		return err
	}
	return writeCheckpoints(ctx, tx, id, p, v, rules, eventCount, priceCount)
}

// projectionRows 使用与完整发布一致的压缩、精确数值和排序规则，供批处理逐行核对。
func projectionRows(p pnl.Projection) ([]assetRow, []tradeRow) {
	p = compactProjection(p, nil)
	assets := make([]assetRow, 0, len(p.Assets))
	trades := make([]tradeRow, 0, len(p.Trades))
	for _, r := range p.Assets {
		assets = append(assets, assetRow{r.Asset, r.AsOf.UTC(), r.Quantity.String(), decimalPtr(r.Value), decimalPtr(r.DailyPNL), r.State})
	}
	for _, r := range p.Trades {
		trades = append(trades, tradeRow{r.Symbol, r.Base, r.Quote, r.AsOf.UTC(), r.State})
	}
	sort.Slice(assets, func(i, j int) bool {
		if assets[i].Asset == assets[j].Asset {
			return assets[i].At.Before(assets[j].At)
		}
		return assets[i].Asset < assets[j].Asset
	})
	sort.Slice(trades, func(i, j int) bool {
		if trades[i].Symbol == trades[j].Symbol {
			return trades[i].At.Before(trades[j].At)
		}
		return trades[i].Symbol < trades[j].Symbol
	})
	return assets, trades
}
