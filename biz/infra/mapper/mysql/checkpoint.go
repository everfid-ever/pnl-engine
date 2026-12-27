package mysql

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
	"github.com/everfid-ever/pnl-engine/biz/infra/mapper/mysql/internal/rowcodec"
)

var _ portfolio.ICheckpointRepository = (*Store)(nil)

// 外层摘要将相同金融状态绑定到不同账户和发布版本，防止跨账户复用。
func checkpointHash(id string, version uint64, digest string) []byte {
	b, _ := json.Marshal(struct {
		Kind, Account string
		Version       uint64
		Digest        string
	}{"checkpoint-envelope-v1", id, version, digest})
	sum := sha256.Sum256(b)
	return sum[:]
}

// writeCheckpoints 整体替换账户检查点链：先校验数量、逐点元数据和摘要链，
// 再按日序插入，最后把链头、计数和总字节数写回账户发布头。
func writeCheckpoints(ctx context.Context, tx *sql.Tx, id string, p pnl.Projection, version uint64, rules string, events, prices int) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM projection_checkpoints WHERE account_id=?", id); err != nil {
		return err
	}
	expected := 0
	if p.SchemaVersion == 2 && p.From != nil {
		expected = int(p.Through.Sub(*p.From)/(24*time.Hour)) + 1
	}
	if len(p.Checkpoints) != expected {
		return rowcodec.Corrupt("checkpoint count")
	}
	var previous []byte
	previousDigest := ""
	var previousAt time.Time
	total := 0
	// 每个检查点必须严格递增到日边界、覆盖同一输入根和规则身份，
	// 并将摘要绑定到前一点，形成不可跳过的链。
	for _, cp := range p.Checkpoints {
		digest, size, err := pnl.CheckpointDigest(cp)
		total += size
		if err != nil || size > pnl.MaxCheckpointBytes || total > pnl.MaxCheckpointTotalBytes || cp.Digest != digest || cp.EventRecords != events || cp.PriceRecords != prices || cp.PreviousDigest != previousDigest || cp.SchemaVersion != pnl.CheckpointSchema || cp.Source == nil || cp.Source.Version != version || cp.Source.BaseVersion != version || cp.Source.Format != pnl.AppendCoverageFormat || cp.InputDigest != p.InputRoot || cp.ProjectionSchema != p.SchemaVersion || p.SchemaVersion != 2 || cp.RulesVersion != rules || cp.RulesDigest != p.RulesDigest || p.From == nil || !cp.From.Equal(*p.From) || !cp.AsOf.After(previousAt) || cp.AsOf.Before(*p.From) || cp.AsOf.After(p.Through) || !cp.AsOf.Equal(time.Date(cp.AsOf.Year(), cp.AsOf.Month(), cp.AsOf.Day(), 0, 0, 0, 0, time.UTC)) {
			return rowcodec.Corrupt("checkpoint publication")
		}
		state, err := json.Marshal(cp)
		if err != nil {
			return err
		}
		hash := checkpointHash(id, version, digest)
		_, err = tx.ExecContext(ctx, `INSERT INTO projection_checkpoints(account_id,as_of,data_version,rules_version,rules_digest,checkpoint_schema,state,previous_hash,state_hash) VALUES(?,?,?,?,?,?,?,?,?)`, id, cp.AsOf, version, rules, p.RulesDigest, cp.SchemaVersion, state, previous, hash)
		if err != nil {
			return err
		}
		previous, previousDigest, previousAt = hash, digest, cp.AsOf
	}
	_, err := tx.ExecContext(ctx, "UPDATE accounts SET checkpoint_count=?,checkpoint_head_hash=?,checkpoint_bytes=? WHERE account_id=?", len(p.Checkpoints), previous, total, id)
	return err
}

// RecoverySnapshot 使用一次 RR 一致性读取，允许绕过已损坏的派生结果。
// 原始输入的哈希与数量仍必须校验。
func (s *Store) RecoverySnapshot(ctx context.Context, id string) (_ portfolio.CheckpointSnapshot, err error) {
	if err = s.Check(ctx); err != nil {
		return portfolio.CheckpointSnapshot{}, err
	}
	defer func() { err = storageError(err) }()
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return portfolio.CheckpointSnapshot{}, err
	}
	defer tx.Rollback()
	snap, err := loadSnapshot(ctx, tx, id, false, false, nil)
	if err != nil {
		return portfolio.CheckpointSnapshot{}, err
	}
	result, err := readCheckpoints(ctx, tx, snap)
	if err != nil {
		return result, err
	}
	if err := tx.Commit(); err != nil {
		return result, err
	}
	return result, nil
}

// readCheckpoints 与调用方的输入、投影读取共享同一 RR 视图。
func readCheckpoints(ctx context.Context, tx *sql.Tx, snap portfolio.Snapshot) (portfolio.CheckpointSnapshot, error) {
	id := snap.Account.ID
	result := portfolio.CheckpointSnapshot{Snapshot: snap, Checkpoints: []pnl.Checkpoint{}, Rejected: []portfolio.CheckpointRejection{}}
	var count int
	var head, publication, root []byte
	if err := tx.QueryRowContext(ctx, "SELECT checkpoint_count,checkpoint_head_hash,projection_hash,input_chain_hash FROM accounts WHERE account_id=?", id).Scan(&count, &head, &publication, &root); err != nil {
		return result, err
	}
	result.PublicationHash = hex.EncodeToString(publication)
	result.InputRoot = hex.EncodeToString(root)
	rows, err := tx.QueryContext(ctx, `SELECT as_of,data_version,rules_version,rules_digest,checkpoint_schema,OCTET_LENGTH(CAST(state AS CHAR)),CASE WHEN OCTET_LENGTH(CAST(state AS CHAR))<=? THEN state ELSE NULL END,previous_hash,state_hash FROM projection_checkpoints WHERE account_id=? ORDER BY as_of`, pnl.MaxCheckpointBytes*2, id)
	if err != nil {
		return result, err
	}
	var previous []byte
	previousDigest := ""
	// 每个来源基版本只重建一次输入覆盖链；检查点必须与该链上的
	// digest/计数完全对应，否则说明检查点声称覆盖了不存在的输入。
	coverage := map[uint64]map[uint64]portfolio.InputCoverage{}
	broken := false
	actual, total := 0, 0
	for rows.Next() {
		var at time.Time
		var version uint64
		var rules, digest string
		var schema uint32
		var size int
		var state, prev, hash []byte
		if err := rows.Scan(&at, &version, &rules, &digest, &schema, &size, &state, &prev, &hash); err != nil {
			rows.Close()
			return result, err
		}
		actual++
		total += size
		cp := pnl.Checkpoint{}
		reason := ""
		// 逐点校验大小/JSON、身份、摘要和链；一旦某点损坏，
		// 后续点即使内容正确也标记为不可信，不能越过断链继续恢复。
		switch {
		case broken:
			reason = "CHAIN_AFTER_INVALID_POINT"
		case size > pnl.MaxCheckpointBytes*2 || total > pnl.MaxCheckpointTotalBytes*2:
			reason = "SIZE"
		case rowcodec.Decode(state, &cp) != nil:
			reason = "JSON"
		case version > snap.Account.DataVersion || version == 0 || rules != snap.Account.RulesVersion || digest != snap.Account.RulesDigest || schema != pnl.CheckpointSchema || cp.SchemaVersion != schema || (cp.Source == nil || cp.Source.Version != version || cp.Source.BaseVersion == 0 || cp.Source.BaseVersion > version || cp.Source.Format != pnl.AppendCoverageFormat) || cp.RulesVersion != rules || cp.RulesDigest != digest || !cp.AsOf.Equal(at):
			reason = "IDENTITY"
		default:
			want, n, err := pnl.CheckpointDigest(cp)
			if err != nil || n > pnl.MaxCheckpointBytes || cp.Digest != want || !bytes.Equal(hash, checkpointHash(id, version, want)) {
				reason = "CHECKSUM"
			} else if !bytes.Equal(prev, previous) || cp.PreviousDigest != previousDigest {
				reason = "CHAIN"
			}
		}
		if reason == "" {
			if _, ok := coverage[cp.Source.BaseVersion]; !ok {
				coverage[cp.Source.BaseVersion] = portfolio.InputCoverageAudit(snap, cp.Source.BaseVersion)
			}
			expected, ok := coverage[cp.Source.BaseVersion][cp.Source.Version]
			if !ok || expected.Digest != cp.InputDigest || expected.Events != cp.EventRecords || expected.Prices != cp.PriceRecords {
				reason = "INPUT_COVERAGE"
			}
		}
		if reason != "" {
			stamp := at
			result.Rejected = append(result.Rejected, portfolio.CheckpointRejection{AsOf: &stamp, Reason: reason})
			broken = true
		} else {
			result.Checkpoints = append(result.Checkpoints, cp)
			previous, previousDigest = hash, cp.Digest
		}
	}
	readErr, closeErr := rows.Err(), rows.Close()
	if readErr != nil {
		return result, readErr
	}
	if closeErr != nil {
		return result, closeErr
	}
	if actual != count {
		result.Rejected = append(result.Rejected, portfolio.CheckpointRejection{Reason: "MANIFEST_COUNT"})
	}
	if !broken && !bytes.Equal(head, previous) {
		result.Rejected = append(result.Rejected, portfolio.CheckpointRejection{Reason: "MANIFEST_HEAD"})
		if actual == count {
			result.Checkpoints = nil
		}
	}
	return result, nil
}
