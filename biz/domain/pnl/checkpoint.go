package pnl

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
	"time"

	"github.com/everfid-ever/pnl-engine/types/enum"
	"github.com/everfid-ever/pnl-engine/types/errno"
)

const (
	CheckpointSchema        = 2
	MaxCheckpointBytes      = 1 << 20
	MaxCheckpointTotalBytes = 16 << 20
)

// Checkpoint 保存可精确续算的派生状态，不作为接口 DTO。
// 持久化时将金融状态绑定到具体的账户输入发布来源。
type Checkpoint struct {
	Source           *CheckpointSource `json:"source,omitempty"`
	SchemaVersion    uint32            `json:"checkpoint_schema"`
	ProjectionSchema uint32            `json:"projection_schema"`
	RulesVersion     string            `json:"rules_version"`
	RulesDigest      string            `json:"rules_digest"`
	From             time.Time         `json:"from"`
	AsOf             time.Time         `json:"as_of"`
	InputDigest      string            `json:"input_digest"`
	EventRecords     int               `json:"event_records"`
	PriceRecords     int               `json:"price_records"`
	EffectiveEvents  int               `json:"effective_events"`
	Cursor           *EventCursor      `json:"cursor"`
	Assets           []CheckpointAsset `json:"assets"`
	Trades           []CheckpointTrade `json:"trades"`
	Prices           []CheckpointPrice `json:"prices"`
	Links            CheckpointLinks   `json:"links"`
	PreviousDigest   string            `json:"previous_digest"`
	Digest           string            `json:"digest,omitempty"`
}
type EventCursor struct {
	ID       string    `json:"event_id"`
	Revision uint32    `json:"revision"`
	At       time.Time `json:"occurred_at"`
	Sequence uint64    `json:"sequence"`
}
type CheckpointAsset struct {
	Asset string     `json:"asset"`
	State AssetState `json:"state"`
}
type CheckpointTrade struct {
	Symbol string     `json:"symbol"`
	State  TradeState `json:"state"`
}
type CheckpointPrice struct {
	Asset    string    `json:"asset"`
	At       time.Time `json:"observed_at"`
	Revision uint32    `json:"revision"`
	Value    string    `json:"value_usdt"`
}
type CheckpointLinks struct {
	Account *string            `json:"account_product"`
	Assets  map[string]*string `json:"asset_products"`
}

// CheckpointDigest 对解码后的类型化 JSON 计算摘要，避免 MySQL 调整键序影响结果。
// 摘要只用于完整性检测，不是身份认证签名。
func CheckpointDigest(cp Checkpoint) (string, int, error) {
	cp.Digest = ""
	b, err := json.Marshal(cp)
	if err != nil {
		return "", 0, err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), len(b) + 76, nil
}

// inputDigest 生成与记录物理顺序无关的输入覆盖摘要。
// 摘要前统一时间精度、持仓顺序和默认费用分类，消除同义表示差异。
func inputDigest(events []Event, prices []Price) (string, error) {
	records := make([]string, 0, len(events)+len(prices))
	for _, e := range events {
		e.OccurredAt = e.OccurredAt.UTC().Round(0)
		// SQL 读取可能把缺省持仓表示为 nil，导入批次则使用空切片。
		// 来源摘要应消除这种表示差异，避免同一业务输入产生不同覆盖结果。
		e.Opening = append([]Holding(nil), e.Opening...)
		sort.Slice(e.Opening, func(i, j int) bool { return e.Opening[i].Asset < e.Opening[j].Asset })
		if e.Trade != nil {
			t := *e.Trade
			if t.FeeCategory == "" {
				t.FeeCategory = enum.FeeStandard
			}
			e.Trade = &t
		}
		b, err := json.Marshal(e)
		if err != nil {
			return "", err
		}
		records = append(records, "event-v1:"+string(b))
	}
	for _, p := range prices {
		p.ObservedAt = p.ObservedAt.UTC().Round(0)
		b, err := json.Marshal(p)
		if err != nil {
			return "", err
		}
		records = append(records, "price-v1:"+string(b))
	}
	sort.Strings(records)
	b, err := json.Marshal(records)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

// checkpointCursor 找到边界之前最后一条有效事件，用于证明增量覆盖到何处；
// 没有事件时返回 nil 游标。
func checkpointCursor(events []Event, at time.Time) (int, *EventCursor) {
	n := sort.Search(len(events), func(i int) bool { return !events[i].OccurredAt.Before(at) })
	if n == 0 {
		return 0, nil
	}
	e := events[n-1]
	return n, &EventCursor{e.ID, e.Revision, e.OccurredAt.UTC(), e.Sequence}
}

// checkpointPrices 记录每个资产在边界时刻之前的最新有效价格锚点；
// 恢复时据此判断边界估值，而不必回读更早行情。
func checkpointPrices(book priceBook, assets []string, at time.Time) []CheckpointPrice {
	result := []CheckpointPrice{}
	for _, asset := range assets {
		prices := book[asset]
		i := sort.Search(len(prices), func(i int) bool { return prices[i].ObservedAt.After(at) }) - 1
		if i >= 0 {
			p := prices[i]
			result = append(result, CheckpointPrice{asset, p.ObservedAt.UTC(), p.Revision, p.Value.String()})
		}
	}
	return result
}

// makeCheckpoint 把某日边界的资产/交易状态、价格锚点、事件游标和收益链接
// 固化为检查点，并校验单点与链接字符串大小；后续检查点通过摘要形成链。
func (e *Engine) makeCheckpoint(p Projection, at time.Time, events []Event, eventRecords, priceRecords int, book priceBook, coverage, previous string, links *checkpointLinks) (Checkpoint, int, error) {
	n, cursor := checkpointCursor(events, at)
	// 纯参考回放没有账户发布来源；BindProjection 在持久化时补入来源信息。
	// 绑定过程不改变状态格式或金融数值。
	cp := Checkpoint{SchemaVersion: CheckpointSchema, ProjectionSchema: 2, RulesVersion: e.rules.Version, RulesDigest: p.RulesDigest,
		From: *p.From, AsOf: at, InputDigest: coverage, EventRecords: eventRecords, PriceRecords: priceRecords, EffectiveEvents: n, Cursor: cursor,
		Assets: []CheckpointAsset{}, Trades: []CheckpointTrade{}, Prices: checkpointPrices(book, e.assets, at), PreviousDigest: previous, Links: links.exact()}
	for _, row := range p.Assets[len(p.Assets)-len(e.assets):] {
		cp.Assets = append(cp.Assets, CheckpointAsset{row.Asset, row.State})
	}
	for _, row := range p.Trades[len(p.Trades)-len(e.rules.Symbols):] {
		cp.Trades = append(cp.Trades, CheckpointTrade{row.Symbol, row.State})
	}
	for _, product := range cp.Links.Assets {
		if product != nil && len(*product) > 1024 {
			return Checkpoint{}, 0, invalid(errno.ReasonCheckpointSize, "", "link_product")
		}
	}
	if cp.Links.Account != nil && len(*cp.Links.Account) > 1024 {
		return Checkpoint{}, 0, invalid(errno.ReasonCheckpointSize, "", "link_product")
	}
	digest, size, err := CheckpointDigest(cp)
	if err != nil {
		return Checkpoint{}, 0, err
	}
	if size > MaxCheckpointBytes {
		return Checkpoint{}, 0, invalid(errno.ReasonCheckpointSize, "", "")
	}
	cp.Digest = digest
	return cp, size, nil
}
