package portfolio

import (
	"context"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
	"github.com/everfid-ever/pnl-engine/pkg/errorx"
	"github.com/everfid-ever/pnl-engine/types/enum"
	"github.com/everfid-ever/pnl-engine/types/errno"
)

// ImportEvents 先整批规范化和校验，再进入账户锁内的事务更新。
// 任何一条事件非法都会在写库前失败，不会产生部分批次。
func (s *PortfolioDomain) ImportEvents(ctx context.Context, id string, events []pnl.Event) (WriteResult, error) {
	if err := ctx.Err(); err != nil {
		return WriteResult{}, err
	}
	if err := checkAccount(id); err != nil {
		return WriteResult{}, err
	}
	if len(events) == 0 {
		return WriteResult{}, errorx.New(errno.CodeInvalidRequest, errno.ReasonEmptyBatch, "events", "")
	}
	if len(events) > s.limits.EventsPerBatch {
		return WriteResult{}, errorx.New(errno.CodeBatchLimitExceeded, errno.ReasonEvents, "events", "")
	}
	now, err := s.clock()
	if err != nil {
		return WriteResult{}, err
	}
	// 规范化生成内容摘要；批内同一 event_id 只能出现一次，
	// 否则无法判断两行是重复提交还是互相冲突。
	rows := make([]EventRecord, 0, len(events))
	seen := make(map[string]bool)
	for _, event := range events {
		row, err := s.normalizeEvent(id, event, now)
		if err != nil {
			return WriteResult{}, err
		}
		if seen[row.Event.ID] {
			return WriteResult{}, errorx.New(errno.CodeValidationFailed, errno.ReasonDuplicateBatchID, "event_id", row.Event.ID)
		}
		seen[row.Event.ID] = true
		rows = append(rows, row)
	}
	return s.update(ctx, id, now, rows, nil)
}

type priceIdentity struct {
	asset string
	at    time.Time
}
type priceKey struct {
	identity priceIdentity
	revision uint32
}
type eventKey struct {
	id       string
	revision uint32
}

// ImportPrices 与事件导入同构：价格身份是 asset/observed_at，
// 同一身份的修订必须连续，批内重复身份直接拒绝。
func (s *PortfolioDomain) ImportPrices(ctx context.Context, id string, prices []pnl.Price) (WriteResult, error) {
	if err := ctx.Err(); err != nil {
		return WriteResult{}, err
	}
	if err := checkAccount(id); err != nil {
		return WriteResult{}, err
	}
	if len(prices) == 0 {
		return WriteResult{}, errorx.New(errno.CodeInvalidRequest, errno.ReasonEmptyBatch, "prices", "")
	}
	if len(prices) > s.limits.PricesPerBatch {
		return WriteResult{}, errorx.New(errno.CodeBatchLimitExceeded, errno.ReasonPrices, "prices", "")
	}
	now, err := s.clock()
	if err != nil {
		return WriteResult{}, err
	}
	rows := make([]PriceRecord, 0, len(prices))
	seen := make(map[priceIdentity]bool)
	for _, price := range prices {
		row, err := s.normalizePrice(id, price, now)
		if err != nil {
			return WriteResult{}, err
		}
		identity := priceIdentity{row.Price.Asset, row.Price.ObservedAt}
		if seen[identity] {
			return WriteResult{}, errorx.New(errno.CodeValidationFailed, errno.ReasonDuplicateBatchID, "observed_at", "")
		}
		seen[identity] = true
		rows = append(rows, row)
	}
	return s.update(ctx, id, now, nil, rows)
}

// stageEvents 在已存快照上判定本批事件是新增、重复还是冲突：
// 身份+修订相同且摘要一致才算重复；修订必须紧接已发布的最新修订。
func stageEvents(snapshot Snapshot, rows []EventRecord) ([]EventRecord, int, error) {
	existing := make(map[eventKey][32]byte)
	latest := make(map[string]uint32)
	for _, r := range snapshot.Events {
		existing[eventKey{r.Event.ID, r.Event.Revision}] = r.ContentHash
		if r.Event.Revision > latest[r.Event.ID] {
			latest[r.Event.ID] = r.Event.Revision
		}
	}
	added := []EventRecord{}
	duplicates := 0
	for _, r := range rows {
		// 同一身份和修订的规范内容一致才算重复；内容变化是冲突，不允许覆盖旧输入。
		if hash, ok := existing[eventKey{r.Event.ID, r.Event.Revision}]; ok {
			if hash != r.ContentHash {
				return nil, 0, errorx.New(errno.CodeInputConflict, errno.ReasonContentChanged, "event_id", r.Event.ID)
			}
			duplicates++
			continue
		}
		// 只有新修订才进入候选集，且必须紧接已发布修订；同批身份已由入口去重。
		if uint64(r.Event.Revision) != uint64(latest[r.Event.ID])+1 {
			return nil, 0, errorx.New(errno.CodeRevisionConflict, errno.ReasonNonContiguousRevision, "revision", r.Event.ID)
		}
		if latest[r.Event.ID] == 0 && r.Event.Type == enum.Void {
			return nil, 0, errorx.New(errno.CodeRevisionConflict, errno.ReasonVoidWithoutHistory, "revision", r.Event.ID)
		}
		added = append(added, r)
	}
	return added, duplicates, nil
}

// stagePrices 的重复身份是 asset/observed_at；修订号同样必须连续，
// VOID 价格不能成为某身份的第一个修订。
func stagePrices(snapshot Snapshot, rows []PriceRecord) ([]PriceRecord, int, error) {
	existing := make(map[priceKey][32]byte)
	latest := make(map[priceIdentity]uint32)
	for _, r := range snapshot.Prices {
		identity := priceIdentity{r.Price.Asset, r.Price.ObservedAt.UTC().Round(0)}
		existing[priceKey{identity, r.Price.Revision}] = r.ContentHash
		if r.Price.Revision > latest[identity] {
			latest[identity] = r.Price.Revision
		}
	}
	added := []PriceRecord{}
	duplicates := 0
	for _, r := range rows {
		identity := priceIdentity{r.Price.Asset, r.Price.ObservedAt}
		if hash, ok := existing[priceKey{identity, r.Price.Revision}]; ok {
			if hash != r.ContentHash {
				return nil, 0, errorx.New(errno.CodeInputConflict, errno.ReasonContentChanged, "observed_at", "")
			}
			duplicates++
			continue
		}
		if uint64(r.Price.Revision) != uint64(latest[identity])+1 {
			return nil, 0, errorx.New(errno.CodeRevisionConflict, errno.ReasonNonContiguousRevision, "revision", "")
		}
		if latest[identity] == 0 && r.Price.Voided {
			return nil, 0, errorx.New(errno.CodeRevisionConflict, errno.ReasonVoidWithoutHistory, "revision", "")
		}
		added = append(added, r)
	}
	return added, duplicates, nil
}

// update 在账户锁内执行一次发布变更：支持增量的仓储走 incrementalChange，
// 否则用 full 完整回放。回调可能因事务重试被多次调用，必须保持纯函数语义。
func (s *PortfolioDomain) update(ctx context.Context, id string, now time.Time, events []EventRecord, prices []PriceRecord) (WriteResult, error) {
	// full 基于完整快照重新校验并重算全部投影，是增量不可用时的安全回退路径。
	full := func(snapshot Snapshot) (Change, error) {
		if err := ctx.Err(); err != nil {
			return Change{}, err
		}
		if err := s.ready(snapshot, id); err != nil {
			return Change{}, err
		}
		ev, ed, err := stageEvents(snapshot, events)
		if err != nil {
			return Change{}, err
		}
		pr, pd, err := stagePrices(snapshot, prices)
		if err != nil {
			return Change{}, err
		}
		change := Change{Events: ev, Prices: pr, Duplicates: ed + pd, TargetVersion: snapshot.Account.DataVersion, RulesVersion: s.rulesVersion}
		// 纯重复批次只返回当前版本，不推进版本，也不借重试修复投影或切换规则。
		if len(ev)+len(pr) == 0 {
			return change, nil
		}
		if len(snapshot.Events) > s.limits.EventRecordsPerAccount-len(ev) {
			return Change{}, errorx.New(errno.CodeLimitExceeded, errno.ReasonEventRecords, "events", "")
		}
		if len(snapshot.Prices) > s.limits.PriceRecordsPerAccount-len(pr) {
			return Change{}, errorx.New(errno.CodeLimitExceeded, errno.ReasonPriceRecords, "prices", "")
		}
		if snapshot.Account.DataVersion == ^uint64(0) {
			return Change{}, errorx.New(errno.CodeLimitExceeded, errno.ReasonDataVersion, "data_version", "")
		}
		// 只有真正新增输入才推进版本；新增记录与目标版本、创建时间绑定后一起提交。
		change.TargetVersion++
		for i := range change.Events {
			change.Events[i].DataVersion = change.TargetVersion
			change.Events[i].CreatedAt = now
		}
		for i := range change.Prices {
			change.Prices[i].DataVersion = change.TargetVersion
			change.Prices[i].CreatedAt = now
		}
		allEvents, allPrices := rawInput(snapshot, change.Events, change.Prices)
		// 请求可能等待一个捕获时钟更晚的请求先提交。
		// 本批新增输入已按自己的请求时钟校验；已接受的快照记录不能因等待而被误判为未来输入。
		// 回调中不重新读取时钟，避免重试时计算边界漂移。
		calculationAt := acceptedTime(now, snapshot)
		if snapshot.Projection.Through.After(calculationAt) {
			calculationAt = snapshot.Projection.Through
		}
		// 完整重算所有日边界并检查行数上限，避免单账户投影无限增长。
		change.Projection, err = s.engine.Project(allEvents, allPrices, calculationAt, s.limits.ProjectionRowsPerAccount)
		if err != nil {
			return Change{}, classify(err)
		}
		if err := ctx.Err(); err != nil {
			return Change{}, err
		}
		change.ReplaceProjection = true
		return change, nil
	}
	// 增量仓储在同一事务内先尝试可信检查点续算；
	// 只有无法证明追加安全时，才由仓储回调 full 完成完整回放。
	var result WriteResult
	var err error
	if storage, ok := s.storage.(IAppendRepository); ok {
		result, err = storage.UpdateAppend(ctx, id, events, prices, func(snap AppendSnapshot) (Change, error) {
			if snap.Account.ID != id {
				return Change{}, errorx.New(errno.CodeInternalError, errno.ReasonInvalidSnapshot, "account_id", "")
			}
			return s.incrementalChange(ctx, snap, now, events, prices)
		}, full)
	} else {
		result, err = s.storage.Update(ctx, id, full)
	}
	if err != nil {
		return WriteResult{}, classify(err)
	}

	// 响应补充进程当前规则身份，客户端可据此确认发布结果使用的规则。
	result.RulesDigest = s.rulesDigest
	result.AllocationPolicy = s.rules.TradeAllocation.Policy

	return result, nil
}
