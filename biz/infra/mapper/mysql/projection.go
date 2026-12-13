package mysql

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"sort"
	"strings"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
)

// Typed rows normalize MySQL JSON before content checksum verification.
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

func trimDecimal(s string) string {
	if strings.Contains(s, ".") {
		s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	}
	if s == "-0" {
		return "0"
	}
	return s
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
func verifyProjection(ctx context.Context, tx *sql.Tx, snap *portfolio.Snapshot, m *manifest) error {
	if m.format != 3 {
		return corrupt("unsupported projection format; explicit rebuild required")
	}
	if m.from.Valid && (!m.through.Valid || m.from.Time.After(m.through.Time)) {
		return corrupt("projection boundaries")
	}
	if !m.from.Valid && (m.assets != 0 || m.trades != 0) {
		return corrupt("empty projection")
	}
	if m.from.Valid && m.assets == 0 {
		return corrupt("missing projection")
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
		r.Amount = trimDecimal(r.Amount)
		r.Value, r.Daily = nullString(value), nullString(daily)
		if err := decode(state, &r.State); err != nil {
			rows.Close()
			return corrupt("asset state")
		}
		if !validRow(*snap, *m, r.At, version, rules) || !validAssetState(r.State, snap.Account.RulesDigest, m) || r.State.RulesVersion != rules || !r.State.AsOf.Equal(r.At) || r.State.Quantity != r.Amount {
			rows.Close()
			return corrupt("asset state metadata")
		}
		if !bytes.Equal(rowHash, resultHash(snap.Account.ID, version, rules, "asset-v2", r)) {
			rows.Close()
			return corrupt("asset row checksum")
		}
		snap.AssetStates = append(snap.AssetStates, pnl.CheckpointAsset{Asset: r.Asset, State: r.State})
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
		if err := decode(state, &r.State); err != nil {
			return corrupt("trade state")
		}
		if !validRow(*snap, *m, r.At, version, rules) || !validTradeState(r.State, snap.Account.RulesDigest, m) || r.State.RulesVersion != rules || !r.State.AsOf.Equal(r.At) {
			return corrupt("trade state metadata")
		}
		if !bytes.Equal(rowHash, resultHash(snap.Account.ID, version, rules, "trade-v2", r)) {
			return corrupt("trade row checksum")
		}
		trades++
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if assets != m.assets || trades != m.trades || !bytes.Equal(publicationHash(snap.Account, *m), m.hash) {
		return corrupt("projection checksum/counts")
	}
	return nil
}
func validRow(s portfolio.Snapshot, m manifest, at time.Time, v uint64, rules string) bool {
	return m.from.Valid && m.through.Valid && !at.Before(m.from.Time) && !at.After(m.through.Time) && (v > 0 && v <= s.Account.DataVersion) && rules == s.Account.RulesVersion
}

func writeProjection(ctx context.Context, tx *sql.Tx, id string, p pnl.Projection, v uint64, rules string, eventCount, priceCount int) error {
	if !validDigest(p.RulesDigest) || p.SchemaVersion != 2 {
		return corrupt("projection identity")
	}
	m := &manifest{}
	for _, row := range p.Assets {
		if row.State.SchemaVersion != p.SchemaVersion || !validAssetState(row.State, p.RulesDigest, m) || row.State.RulesVersion != rules || !row.State.AsOf.Equal(row.AsOf) {
			return corrupt("asset state metadata")
		}
	}
	for _, row := range p.Trades {
		if row.State.SchemaVersion != p.SchemaVersion || !validTradeState(row.State, p.RulesDigest, m) || row.State.RulesVersion != rules || !row.State.AsOf.Equal(row.AsOf) {
			return corrupt("trade state metadata")
		}
	}
	p = compactProjection(p, nil)
	for _, table := range []string{"asset_pnl", "trade_pnl"} {
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+table+" WHERE account_id=?", id); err != nil {
			return err
		}
	}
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
