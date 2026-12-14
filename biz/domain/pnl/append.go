package pnl

import (
	"encoding/hex"
	"sort"
	"strings"
	"time"

	"github.com/everfid-ever/pnl-engine/types/enum"
	"github.com/everfid-ever/pnl-engine/types/errno"
)

// CheckpointSource 将可续算的状态前缀绑定到已提交的输入发布版本。
// 仓储验证来源信息后，计算器才能按范围接续。
type CheckpointSource struct {
	Version     uint64 `json:"data_version"`
	BaseVersion uint64 `json:"base_version"`
	Format      string `json:"format"`
}

const AppendCoverageFormat = "INPUT_CHAIN_V1"

type AppendInput struct {
	Checkpoint                 Checkpoint
	Events                     []Event // 检查点时刻及之后的有效事件；完整修订历史由仓储校验
	Prices                     []Price // 严格晚于检查点时刻的有效价格观测
	Now                        time.Time
	MaxRows                    int
	InputDigest                string
	Version                    uint64
	PublishedVersion           uint64
	EventRecords, PriceRecords int
}

// AppendProjection 只接受“旧发布版本 + 1”的新覆盖结果：先校验来源版本、
// 输入摘要和记录计数，再把种子检查点与本段范围输入交给共同投影实现。
func (e *Engine) AppendProjection(in AppendInput) (Projection, error) {
	if in.Checkpoint.Source == nil {
		return Projection{}, invalid(errno.ReasonInvalidCheckpoint, "", "append_source")
	}
	previous := in.PublishedVersion
	if previous == 0 {
		previous = in.Checkpoint.Source.Version
	}
	// 摘要必须是 32 字节小写十六进制；版本恰好前进一格；
	// 本段必须确实带来新记录，不能空转推进版本。
	raw, err := hex.DecodeString(in.InputDigest)
	if err != nil || len(raw) != 32 || strings.ToLower(in.InputDigest) != in.InputDigest || in.Version == 0 || (in.EventRecords == in.Checkpoint.EventRecords && in.PriceRecords == in.Checkpoint.PriceRecords) || in.EventRecords < in.Checkpoint.EventRecords || in.PriceRecords < in.Checkpoint.PriceRecords || (previous < in.Checkpoint.Source.Version || previous == ^uint64(0) || in.Version != previous+1) {
		return Projection{}, invalid(errno.ReasonInvalidCheckpoint, "", "append_coverage")
	}
	return e.project(in.Events, in.Prices, in.Now, in.MaxRows, &in.Checkpoint, &in)
}

// effectiveTail 接收仓储已选出的最新有效修订。
// 修订号大于 1 不表示历史缺失，完整修订链由范围读取方负责校验。
func (e *Engine) effectiveTail(in AppendInput) ([]Event, map[string][]Price, error) {
	// 仓储只负责选出最新有效修订；这里仍显式拒绝 VOID、早于检查点的事件
	// 和批内重复身份，防止错误范围输入被当作可追加数据。
	ordered := append([]Event{}, in.Events...)
	seen := map[string]bool{}
	for i, event := range ordered {
		if err := e.ValidateEvent(event, in.Now); err != nil {
			return nil, nil, err
		}
		if event.Type == enum.Void || event.OccurredAt.Before(in.Checkpoint.AsOf) || seen[event.ID] {
			return nil, nil, invalid(errno.ReasonInvalidCheckpoint, "", "tail_event")
		}
		seen[event.ID] = true
		// 与完整路径一致：省略费用分类补 STANDARD，保证增量与全量同语义。
		if event.Trade != nil && event.Trade.FeeCategory == "" {
			t := *event.Trade
			t.FeeCategory = enum.FeeStandard
			ordered[i].Trade = &t
		}
	}
	// 范围输入按发生时间、序号排序；OPENING 只能出现在全局第一天，
	// 同一时刻重复序号会破坏增量与全量的一致性。
	sort.Slice(ordered, func(i, j int) bool {
		if ordered[i].OccurredAt.Equal(ordered[j].OccurredAt) {
			return ordered[i].Sequence < ordered[j].Sequence
		}
		return ordered[i].OccurredAt.Before(ordered[j].OccurredAt)
	})
	for i, event := range ordered {
		if event.Type == enum.Opening && (i != 0 || in.Checkpoint.EffectiveEvents != 0) {
			return nil, nil, invalid(errno.ReasonInvalidOpening, event.ID, "")
		}
		if i > 0 && event.OccurredAt.Equal(ordered[i-1].OccurredAt) && event.Sequence == ordered[i-1].Sequence {
			return nil, nil, invalid(errno.ReasonAmbiguousEventOrder, event.ID, "sequence")
		}
	}
	// 检查点价格锚点只覆盖边界时点，不能据此回查更早价格；
	// 锚点本身也必须满足当前价格规则。
	book := map[string][]Price{}
	for _, p := range in.Checkpoint.Prices {
		value, err := ParseDecimal(p.Value)
		if err != nil {
			return nil, nil, invalid(errno.ReasonInvalidCheckpoint, "", "price_anchor")
		}
		anchor := Price{Asset: p.Asset, ObservedAt: p.At, Revision: p.Revision, Value: &value}
		if err := e.ValidatePrice(anchor, in.Now); err != nil {
			return nil, nil, invalid(errno.ReasonInvalidCheckpoint, "", "price_anchor")
		}
		book[p.Asset] = append(book[p.Asset], anchor)
	}
	// 新增价格必须严格晚于检查点；同一 asset/observed_at 在批内只能出现一次，
	// 作废观测不进入价格簿。
	keys := map[string]map[time.Time]bool{}
	for _, p := range in.Prices {
		if err := e.ValidatePrice(p, in.Now); err != nil {
			return nil, nil, err
		}
		if !p.ObservedAt.After(in.Checkpoint.AsOf) {
			return nil, nil, invalid(errno.ReasonInvalidCheckpoint, "", "tail_price")
		}
		if keys[p.Asset] == nil {
			keys[p.Asset] = map[time.Time]bool{}
		}
		if keys[p.Asset][p.ObservedAt] {
			return nil, nil, invalid(errno.ReasonInvalidCheckpoint, "", "duplicate_price")
		}
		keys[p.Asset][p.ObservedAt] = true
		if !p.Voided {
			book[p.Asset] = append(book[p.Asset], p)
		}
	}
	for a := range book {
		sort.Slice(book[a], func(i, j int) bool { return book[a][i].ObservedAt.Before(book[a][j].ObservedAt) })
	}
	return ordered, book, nil
}
