package pnl

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"github.com/cockroachdb/apd/v3"
)

const (
	CheckpointSchema        = 2
	MaxCheckpointBytes      = 1 << 20
	MaxCheckpointTotalBytes = 16 << 20
)

// Checkpoint is a derived, exact continuation state, never an API DTO.
// The current schema binds exact financial state to a publication epoch.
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

// CheckpointDigest hashes typed canonical JSON, so MySQL JSON key reordering
// cannot change the digest. It is an integrity checksum, not an authentication MAC.
func CheckpointDigest(cp Checkpoint) (string, int, error) {
	cp.Digest = ""
	b, err := json.Marshal(cp)
	if err != nil {
		return "", 0, err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), len(b) + 76, nil
}
func inputDigest(events []Event, prices []Price) (string, error) {
	records := make([]string, 0, len(events)+len(prices))
	for _, e := range events {
		e.OccurredAt = e.OccurredAt.UTC().Round(0)
		// SQL reconstructs absent holdings as nil; accepted batches use an
		// empty slice. Neither incidental representation belongs in coverage.
		e.Opening = append([]Holding(nil), e.Opening...)
		sort.Slice(e.Opening, func(i, j int) bool { return e.Opening[i].Asset < e.Opening[j].Asset })
		if e.Trade != nil {
			t := *e.Trade
			if t.FeeCategory == "" {
				t.FeeCategory = "STANDARD"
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
func checkpointCursor(events []Event, at time.Time) (int, *EventCursor) {
	n := sort.Search(len(events), func(i int) bool { return !events[i].OccurredAt.Before(at) })
	if n == 0 {
		return 0, nil
	}
	e := events[n-1]
	return n, &EventCursor{e.ID, e.Revision, e.OccurredAt.UTC(), e.Sequence}
}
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
func (e *Engine) makeCheckpoint(p Projection, at time.Time, events []Event, eventRecords, priceRecords int, book priceBook, coverage, previous string, links *checkpointLinks) (Checkpoint, int, error) {
	n, cursor := checkpointCursor(events, at)
	// A pure reference replay has no account publication. BindProjection adds
	// its source envelope without changing the schema or financial state.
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
			return Checkpoint{}, 0, invalid("CHECKPOINT_SIZE", "", "link_product")
		}
	}
	if cp.Links.Account != nil && len(*cp.Links.Account) > 1024 {
		return Checkpoint{}, 0, invalid("CHECKPOINT_SIZE", "", "link_product")
	}
	digest, size, err := CheckpointDigest(cp)
	if err != nil {
		return Checkpoint{}, 0, err
	}
	if size > MaxCheckpointBytes {
		return Checkpoint{}, 0, invalid("CHECKPOINT_SIZE", "", "")
	}
	cp.Digest = digest
	return cp, size, nil
}

// stateDecimal accepts canonical full-precision state only. Business input and
// displayed JSON keep their existing 18-fractional-digit parser.
func stateDecimal(s string) (Decimal, error) {
	if len(s) == 0 || len(s) > 1024 || !decimalSyntax.MatchString(s) {
		return Decimal{}, fmt.Errorf("invalid state decimal")
	}
	d, _, err := apd.NewFromString(s)
	if err != nil || d.Form != apd.Finite {
		return Decimal{}, fmt.Errorf("invalid state decimal")
	}
	value := decimalValue(d)
	if value.String() != s || value.raw().NumDigits() > 80 {
		return Decimal{}, fmt.Errorf("noncanonical state decimal")
	}
	return value, nil
}
