package portfolio

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
	"github.com/everfid-ever/pnl-engine/pkg/errorx"
	"github.com/everfid-ever/pnl-engine/types/enum"
	"github.com/everfid-ever/pnl-engine/types/errno"
)

// IAppendRepository 负责账户锁与范围读取，两个计算回调都只做内存运算。
// 需要完整回退时仍使用同一事务，不释放账户锁或切换快照。
type IAppendRepository interface {
	UpdateAppend(context.Context, string, []EventRecord, []PriceRecord, func(AppendSnapshot) (Change, error), func(Snapshot) (Change, error)) (WriteResult, error)
}
type AppendSnapshot struct {
	Recompute                    bool
	TailCheckpointBytes          int
	TailAssetRows, TailTradeRows int
	Account                      Account
	Projection                   ProjectionHeader
	KnownEvents                  []EventRecord
	KnownPrices                  []PriceRecord
	Events                       []EventRecord
	Prices                       []PriceRecord
	Checkpoint                   *pnl.Checkpoint
	InputRoot                    string
	AcceptedAt                   time.Time
	EventRecords, PriceRecords   int
	LastEvent                    *pnl.EventCursor
	FallbackReason               string
}
type ExecutionStats struct {
	AffectedAt           *time.Time `json:"affected_at,omitempty"`
	ReplayFrom           *time.Time `json:"replay_from,omitempty"`
	DeletedAssetRows     int        `json:"deleted_asset_rows,omitempty"`
	DeletedTradeRows     int        `json:"deleted_trade_rows,omitempty"`
	DeletedCheckpoints   int        `json:"deleted_checkpoints,omitempty"`
	Mode                 string     `json:"mode"`
	FallbackReason       string     `json:"fallback_reason,omitempty"`
	EventIdentityRows    int        `json:"event_identity_rows"`
	PriceIdentityRows    int        `json:"price_identity_rows"`
	EventRows            int        `json:"event_rows"`
	PriceRows            int        `json:"price_rows"`
	CheckpointRows       int        `json:"checkpoint_rows"`
	AppliedEvents        int        `json:"applied_events"`
	RecomputedBoundaries int        `json:"recomputed_boundaries"`
	WrittenAssetRows     int        `json:"written_asset_rows"`
	WrittenTradeRows     int        `json:"written_trade_rows"`
}

// sourceDigest 把上一版来源根、目标版本和本批输入摘要串成新的来源链。
// 记录顺序不影响结果；链用于证明发布状态覆盖了哪些权威输入。
func sourceDigest(previous string, version uint64, events []EventRecord, prices []PriceRecord) string {
	records := make([]string, 0, len(events)+len(prices))
	for _, e := range events {
		records = append(records, "event:"+hex.EncodeToString(e.ContentHash[:]))
	}
	for _, p := range prices {
		records = append(records, "price:"+hex.EncodeToString(p.ContentHash[:]))
	}
	sort.Strings(records)
	b, _ := json.Marshal(struct {
		Format, Previous string
		Version          uint64
		Records          []string
	}{pnl.AppendCoverageFormat, previous, version, records})
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// BindProjection 只绑定发布来源元数据，不修改金融状态。
func BindProjection(p pnl.Projection, version uint64, events []EventRecord, prices []PriceRecord) (pnl.Projection, error) {
	if p.SchemaVersion != 2 {
		return pnl.Projection{}, errorx.New(errno.CodeUnsupportedData, errno.ReasonUnsupportedStateSchema, "", "")
	}
	p.InputRoot = sourceDigest("", version, events, prices)
	p.Checkpoints = append([]pnl.Checkpoint(nil), p.Checkpoints...)
	previous := ""
	for i, cp := range p.Checkpoints {
		digest, _, err := pnl.CheckpointDigest(cp)
		if err != nil || digest != cp.Digest {
			return pnl.Projection{}, errorx.New(errno.CodeIntegrity, errno.ReasonCheckpointChecksum, "", "")
		}
		if cp.SchemaVersion != pnl.CheckpointSchema || cp.ProjectionSchema != 2 {
			return pnl.Projection{}, errorx.New(errno.CodeUnsupportedData, errno.ReasonUnsupportedCheckpointSchema, "", "")
		}
		cp.Source = &pnl.CheckpointSource{Version: version, BaseVersion: version, Format: pnl.AppendCoverageFormat}
		cp.InputDigest = p.InputRoot
		cp.PreviousDigest = previous
		cp.Digest, _, err = pnl.CheckpointDigest(cp)
		if err != nil {
			return pnl.Projection{}, err
		}
		p.Checkpoints[i] = cp
		previous = cp.Digest
	}
	return p, nil
}

// incrementalChange 尝试从可信检查点续算本批追加。
// 它只接受可证明安全的追加；任何越界、乱序或状态不可信都会返回
// FallbackReason（或 TailPlan），由仓储在原事务内改走历史尾部/完整回放。
func (s *PortfolioDomain) incrementalChange(ctx context.Context, snap AppendSnapshot, now time.Time, events []EventRecord, prices []PriceRecord) (Change, error) {
	if err := ctx.Err(); err != nil {
		return Change{}, err
	}
	if err := s.readyAccount(snap.Account, snap.Account.ID); err != nil {
		return Change{}, err
	}
	known := Snapshot{Account: snap.Account, Events: snap.KnownEvents, Prices: snap.KnownPrices}
	ev, ed, err := stageEvents(known, events)
	if err != nil {
		return Change{}, err
	}
	pr, pd, err := stagePrices(known, prices)
	if err != nil {
		return Change{}, err
	}
	c := Change{Events: ev, Prices: pr, Duplicates: ed + pd, TargetVersion: snap.Account.DataVersion, RulesVersion: s.rulesVersion}
	// 纯重复批次不推进版本；但发布尚未初始化时仍要上报原因，
	// 让仓储用完整回放建立首个发布头，而不是永久停留在不可增量状态。
	if len(ev)+len(pr) == 0 {
		if snap.FallbackReason == "PUBLICATION_NOT_INITIALIZED" {
			c.FallbackReason = snap.FallbackReason
		}
		return c, nil
	}
	if snap.FallbackReason != "" {
		c.FallbackReason = snap.FallbackReason
		return c, nil
	}
	// 没有可信检查点就无法证明续算起点；交给完整回放而不是猜一个边界。
	if snap.Checkpoint == nil {
		c.FallbackReason = "NO_TRUSTED_CHECKPOINT"
		return c, nil
	}
	cp := *snap.Checkpoint
	// 普通追加不能修改已消费历史、插入 OPENING 或打乱事件顺序。
	// 一旦越界，先规划可信的历史重算起点；无法证明安全时交回完整回放。
	if !snap.Recompute {
		for _, e := range ev {
			v := e.Event
			if v.Revision != 1 || v.Type == enum.Void || v.Type == enum.Opening || v.OccurredAt.Before(cp.AsOf) || (snap.LastEvent != nil && (v.OccurredAt.Before(snap.LastEvent.At) || (v.OccurredAt.Equal(snap.LastEvent.At) && v.Sequence <= snap.LastEvent.Sequence))) {
				c.FallbackReason = "EVENT_NOT_APPEND"
				c.TailPlan = historicalPlan(snap, ev, pr)
				return c, nil
			}
		}
		latest := map[string]time.Time{}
		for _, p := range cp.Prices {
			latest[p.Asset] = p.At
		}
		for _, p := range snap.Prices {
			if p.Price.ObservedAt.After(latest[p.Price.Asset]) {
				latest[p.Price.Asset] = p.Price.ObservedAt
			}
		}
		// 同一批次的多条价格观测可以按任意物理顺序到达。
		for _, p := range pr {
			v := p.Price
			if v.Revision != 1 || v.Voided || !v.ObservedAt.After(cp.AsOf) || !v.ObservedAt.After(latest[v.Asset]) {
				c.FallbackReason = "PRICE_NOT_APPEND"
				c.TailPlan = historicalPlan(snap, ev, pr)
				return c, nil
			}
		}

	}
	// 追加前同时检查记录上限和版本上限，避免提交后才在持久层失败。
	if snap.EventRecords > s.limits.EventRecordsPerAccount-len(ev) {
		return Change{}, errorx.New(errno.CodeLimitExceeded, errno.ReasonEventRecords, "events", "")
	}
	if snap.PriceRecords > s.limits.PriceRecordsPerAccount-len(pr) {
		return Change{}, errorx.New(errno.CodeLimitExceeded, errno.ReasonPriceRecords, "prices", "")
	}
	if c.TargetVersion == ^uint64(0) {
		return Change{}, errorx.New(errno.CodeLimitExceeded, errno.ReasonDataVersion, "data_version", "")
	}
	// 本批新增记录与目标版本绑定；版本只在确有新增时前进一步。
	c.TargetVersion++
	for i := range c.Events {
		c.Events[i].DataVersion = c.TargetVersion
		c.Events[i].CreatedAt = now
	}
	for i := range c.Prices {
		c.Prices[i].DataVersion = c.TargetVersion
		c.Prices[i].CreatedAt = now
	}
	input := Snapshot{Account: snap.Account, Events: snap.Events, Prices: snap.Prices}
	allEvents, allPrices := rawInput(input, c.Events, c.Prices)
	if snap.Recompute {
		// 历史尾部重算时，把本批修订覆盖到检查点之后的范围内；
		// 检查点之前的已发布前缀保持原样，不重新拼接另一份快照。
		allEvents, allPrices, err = overlayTail(snap, c.Events, c.Prices)
		if err != nil {
			return Change{}, err
		}
	}
	calculationAt := acceptedTime(now, input)
	if snap.AcceptedAt.After(calculationAt) {
		calculationAt = snap.AcceptedAt
	}
	// 新发布根把旧来源根、本批新增记录和目标版本串联起来；规则摘要与输入身份分别校验。
	root := sourceDigest(snap.InputRoot, c.TargetVersion, c.Events, c.Prices)
	// 引擎从检查点接续计算密集投影；检查点本身不合法时退化为完整回放，
	// 其余错误（行数、算术等）直接失败，不能静默产出不完整结果。
	c.Projection, err = s.engine.AppendProjection(pnl.AppendInput{Checkpoint: cp, Events: allEvents, Prices: allPrices, Now: calculationAt, MaxRows: s.limits.ProjectionRowsPerAccount, InputDigest: root, Version: c.TargetVersion, PublishedVersion: snap.Account.DataVersion, EventRecords: snap.EventRecords + len(ev), PriceRecords: snap.PriceRecords + len(pr)})
	if err != nil {
		if core, ok := err.(*pnl.Error); ok && core.Reason == errno.ReasonInvalidCheckpoint {
			c.FallbackReason = "INVALID_CHECKPOINT_" + core.Field
			return c, nil
		}
		return Change{}, classify(err)
	}
	c.AcceptedAt = calculationAt
	c.ReplaceProjection = true
	return c, ctx.Err()
}

// InputCoverageAudit 根据不可变记录的发布版本重建输入来源链。
// 这是显式全量审计，不进入普通追加的常规计算路径。
type InputCoverage struct {
	Digest         string
	Events, Prices int
}

func InputCoverageAudit(snap Snapshot, base uint64) map[uint64]InputCoverage {
	result := map[uint64]InputCoverage{}
	if base == 0 || base > snap.Account.DataVersion {
		return result
	}
	// 以 base 为起点，把之后的输入按 data_version 分组重建来源链；
	// 版本必须连续，遇到断档即停止，不猜测缺失批次。
	initialEvents := []EventRecord{}
	initialPrices := []PriceRecord{}
	eventGroups := map[uint64][]EventRecord{}
	priceGroups := map[uint64][]PriceRecord{}
	versions := map[uint64]bool{}
	for _, v := range snap.Events {
		if v.DataVersion <= base {
			initialEvents = append(initialEvents, v)
		} else {
			eventGroups[v.DataVersion] = append(eventGroups[v.DataVersion], v)
			versions[v.DataVersion] = true
		}
	}
	for _, v := range snap.Prices {
		if v.DataVersion <= base {
			initialPrices = append(initialPrices, v)
		} else {
			priceGroups[v.DataVersion] = append(priceGroups[v.DataVersion], v)
			versions[v.DataVersion] = true
		}
	}
	root := sourceDigest("", base, initialEvents, initialPrices)
	events, prices := len(initialEvents), len(initialPrices)
	result[base] = InputCoverage{root, events, prices}
	ordered := make([]uint64, 0, len(versions))
	for v := range versions {
		ordered = append(ordered, v)
	}
	sort.Slice(ordered, func(i, j int) bool { return ordered[i] < ordered[j] })
	previous := base
	for _, v := range ordered {
		if previous == ^uint64(0) || v != previous+1 {
			break
		}
		root = sourceDigest(root, v, eventGroups[v], priceGroups[v])
		events += len(eventGroups[v])
		prices += len(priceGroups[v])
		result[v] = InputCoverage{root, events, prices}
		previous = v
	}
	return result
}
