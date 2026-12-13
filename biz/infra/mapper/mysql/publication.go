package mysql

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
	"github.com/everfid-ever/pnl-engine/biz/infra/mapper/mysql/internal/rowcodec"
)

// resultHash 为单行派生结果生成摘要，绑定账户、版本、规则和行类型，
// 防止旧版本或跨账户的行被误认为当前结果。
func resultHash(id string, version uint64, rules, kind string, row any) []byte {
	b, _ := json.Marshal(struct {
		ID          string
		Version     uint64
		Rules, Kind string
		Row         any
	}{id, version, rules, kind, row})
	sum := sha256.Sum256(b)
	return sum[:]
}

// publicationHash 汇总发布边界、输入根和各类行数，用于整体检测投影与账户头不一致。
func publicationHash(a portfolio.Account, m manifest) []byte {
	b, _ := json.Marshal(struct {
		Format                         string
		Account                        portfolio.Account
		From, Through                  sql.NullTime
		Events, Prices, Assets, Trades int
		Input                          []byte
	}{"publication-v3-sparse", a, m.from, m.through, m.events, m.prices, m.assets, m.trades, m.inputRoot})
	sum := sha256.Sum256(b)
	return sum[:]
}

// publishFormat 最后发布输入来源根和接受时间，并重算账户投影摘要。
// 它把本次写入标记为 format3（稀疏发布）；调用方仍在事务内，提交后才对外可见。
func publishFormat(ctx context.Context, tx *sql.Tx, id, root string, accepted time.Time) error {
	raw, err := hex.DecodeString(root)
	if err != nil || len(raw) != 32 {
		return rowcodec.Corrupt("input publication root")
	}
	if _, err = tx.ExecContext(ctx, "UPDATE accounts SET projection_format=3,input_chain_hash=?,input_accepted_at=? WHERE account_id=?", raw, accepted, id); err != nil {
		return err
	}
	snap, m, err := loadHeader(ctx, tx, id, false)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "UPDATE accounts SET projection_hash=? WHERE account_id=?", publicationHash(snap.Account, m), id)
	return err
}

// fullPublication 把完整参考投影绑定到账户的真实输入来源链后整体持久化。
// 不通过修改版本标签来“认领”旧状态；接受时间取账户、输入和投影边界的最大值。
func fullPublication(ctx context.Context, tx *sql.Tx, snap portfolio.Snapshot, c portfolio.Change) error {
	events := append(append([]portfolio.EventRecord{}, snap.Events...), c.Events...)
	prices := append(append([]portfolio.PriceRecord{}, snap.Prices...), c.Prices...)
	// 将完整参考结果绑定到真实账户来源链，再持久化；不靠修改版本标签认领旧状态。
	p, err := portfolio.BindProjection(c.Projection, c.TargetVersion, events, prices)
	if err != nil {
		return err
	}
	accepted := snap.Account.CreatedAt
	for _, v := range events {
		if v.CreatedAt.After(accepted) {
			accepted = v.CreatedAt
		}
	}
	for _, v := range prices {
		if v.CreatedAt.After(accepted) {
			accepted = v.CreatedAt
		}
	}
	if p.SchemaVersion == 2 && p.Through.After(accepted) {
		accepted = p.Through
	}
	if err = writeProjection(ctx, tx, snap.Account.ID, p, c.TargetVersion, c.RulesVersion, len(events), len(prices)); err != nil {
		return err
	}
	// 所有结果与检查点写完后，最后更新发布格式、来源根及汇总摘要。
	// 这些更新仍在调用方事务中，对外只在提交后一起可见。
	return publishFormat(ctx, tx, snap.Account.ID, p.InputRoot, accepted)
}
