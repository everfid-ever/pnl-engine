package portfolio

import (
	"time"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
	"github.com/everfid-ever/pnl-engine/pkg/errorx"
	"github.com/everfid-ever/pnl-engine/types/enum"
	"github.com/everfid-ever/pnl-engine/types/errno"
)

// TailPlan 给出安全检查点的选择边界，不按价格过期时长猜测影响范围。
// 事件可使用同一时刻的检查点，价格修订则必须选择严格更早的检查点。
type TailPlan struct {
	Before    time.Time
	Inclusive bool
}

// historicalPlan 计算历史尾部重算的安全起点：取所有受影响事件/价格中最早的时刻，
// 并区分包含与不包含该时刻。无法证明安全（如改动 OPENING 或首日事件）时返回 nil。
func historicalPlan(snap AppendSnapshot, events []EventRecord, prices []PriceRecord) *TailPlan {
	if snap.Projection.From == nil {
		return nil
	}
	plan := &TailPlan{}
	constrain := func(at time.Time, inclusive bool) {
		if plan.Before.IsZero() || at.Before(plan.Before) {
			plan.Before, plan.Inclusive = at, inclusive
		} else if at.Equal(plan.Before) {
			plan.Inclusive = plan.Inclusive && inclusive
		}
	}
	latest := map[string]pnl.Event{}
	for _, row := range snap.KnownEvents {
		if row.Event.Revision > latest[row.Event.ID].Revision {
			latest[row.Event.ID] = row.Event
		}
	}
	for _, row := range events {
		next := row.Event
		old, exists := latest[next.ID]
		if next.Type == enum.Opening || (exists && old.Type == enum.Opening) {
			return nil
		}
		if exists && old.Type != enum.Void {
			// 删除或移动首日事件可能改变分析起点。
			// 此时使用完整路径重新确定起点，并校验全局 OPENING 约束。
			if utcDay(old.OccurredAt).Equal(*snap.Projection.From) && (next.Type == enum.Void || !utcDay(next.OccurredAt).Equal(*snap.Projection.From)) {
				return nil
			}
			constrain(old.OccurredAt, true)
		}
		if next.Type != enum.Void {
			if next.OccurredAt.Before(*snap.Projection.From) {
				return nil
			}
			constrain(next.OccurredAt, true)
		}
	}
	// 检查点包含边界时刻的价格锚点，修订该时刻价格必须从严格更早的点恢复。
	for _, row := range prices {
		constrain(row.Price.ObservedAt, false)
	}
	if plan.Before.IsZero() {
		return nil
	}
	return plan
}

// overlayTail 把检查点之后的本批修订合入有效输入集：VOID 删除原身份，
// 事件不得早于检查点，价格必须严格晚于检查点（检查点包含边界价格锚点）。
func overlayTail(snap AppendSnapshot, events []EventRecord, prices []PriceRecord) ([]pnl.Event, []pnl.Price, error) {
	at := snap.Checkpoint.AsOf
	effective := map[string]pnl.Event{}
	for _, row := range snap.Events {
		effective[row.Event.ID] = row.Event
	}
	for _, row := range events {
		e := row.Event
		if e.Type == enum.Void {
			delete(effective, e.ID)
			continue
		}
		if e.OccurredAt.Before(at) {
			return nil, nil, errorx.New(errno.CodeIntegrity, errno.ReasonUnsafeTailEvent, "", e.ID)
		}
		effective[e.ID] = e
	}
	observations := map[priceIdentity]pnl.Price{}
	for _, row := range snap.Prices {
		p := row.Price
		observations[priceIdentity{p.Asset, p.ObservedAt}] = p
	}
	for _, row := range prices {
		p := row.Price
		if !p.ObservedAt.After(at) {
			return nil, nil, errorx.New(errno.CodeIntegrity, errno.ReasonUnsafeTailPrice, "", "")
		}
		observations[priceIdentity{p.Asset, p.ObservedAt}] = p
	}
	resultEvents := make([]pnl.Event, 0, len(effective))
	resultPrices := make([]pnl.Price, 0, len(observations))
	for _, e := range effective {
		resultEvents = append(resultEvents, e)
	}
	for _, p := range observations {
		resultPrices = append(resultPrices, p)
	}
	return resultEvents, resultPrices, nil
}
