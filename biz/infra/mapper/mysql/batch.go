package mysql

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
	"github.com/everfid-ever/pnl-engine/biz/infra/readmodel"
)

var _ portfolio.IBatchRepository = (*Store)(nil)

// CompareProjection 在同一只读视图中取得输入、实时结果和检查点。
// 提交后才执行全量计算，在线导入无需等待批作业释放账户锁。
func (s *Store) CompareProjection(ctx context.Context, id string, replay func(portfolio.CheckpointSnapshot) (pnl.Projection, error)) (err error) {
	if err := s.Check(ctx); err != nil {
		return err
	}
	defer func() { err = storageError(err) }()
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var image readmodel.Image
	snap, err := loadSnapshot(ctx, tx, id, false, true, &image)
	if err != nil {
		return err
	}
	read, err := readCheckpoints(ctx, tx, snap)
	if err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	full, err := replay(read)
	if err != nil {
		return err
	}
	// 物理行版本允许保留旧前缀，已在 verifyProjection 中校验。
	// 比较精确字段及空值，避免用展示精度或总额相等掩盖局部差异。
	assets, trades := projectionRows(full)
	if len(assets)+len(trades) != len(image.Rows) {
		return fmt.Errorf("batch projection row count mismatch")
	}
	for i, row := range image.Rows {
		if err := ctx.Err(); err != nil {
			return err
		}
		var expected any
		if i < len(assets) {
			expected = assets[i]
		} else {
			expected = trades[i-len(assets)]
		}
		data, err := json.Marshal(expected)
		if err != nil {
			return err
		}
		if row.Payload != string(data) {
			return fmt.Errorf("batch %s mismatch: %s at %s", row.Kind, row.Entity, row.AsOf)
		}
	}
	return ctx.Err()
}
