package pnl

import (
	"encoding/hex"
	"sort"
	"strings"
	"time"
)

// Source binds a resumable prefix to its committed input publication. The
// repository verifies this envelope before bounded financial continuation.
type CheckpointSource struct {
	Version     uint64 `json:"data_version"`
	BaseVersion uint64 `json:"base_version"`
	Format      string `json:"format"`
}

const AppendCoverageFormat = "INPUT_CHAIN_V1"

type AppendInput struct {
	Checkpoint                 Checkpoint
	Events                     []Event // effective records at/after checkpoint; histories checked by repository
	Prices                     []Price // effective observations strictly after checkpoint
	Now                        time.Time
	MaxRows                    int
	InputDigest                string
	Version                    uint64
	PublishedVersion           uint64
	EventRecords, PriceRecords int
}

func (e *Engine) AppendProjection(in AppendInput) (Projection, error) {
	if in.Checkpoint.Source == nil {
		return Projection{}, invalid("INVALID_CHECKPOINT", "", "append_source")
	}
	previous := in.PublishedVersion
	if previous == 0 {
		previous = in.Checkpoint.Source.Version
	}
	raw, err := hex.DecodeString(in.InputDigest)
	if err != nil || len(raw) != 32 || strings.ToLower(in.InputDigest) != in.InputDigest || in.Version == 0 || (in.EventRecords == in.Checkpoint.EventRecords && in.PriceRecords == in.Checkpoint.PriceRecords) || in.EventRecords < in.Checkpoint.EventRecords || in.PriceRecords < in.Checkpoint.PriceRecords || (previous < in.Checkpoint.Source.Version || previous == ^uint64(0) || in.Version != previous+1) {
		return Projection{}, invalid("INVALID_CHECKPOINT", "", "append_coverage")
	}
	return e.project(in.Events, in.Prices, in.Now, in.MaxRows, &in.Checkpoint, &in)
}

// effectiveTail receives latest revisions only. It never mistakes a revision
// number >1 for an incomplete history: selection belongs to the range reader.
func (e *Engine) effectiveTail(in AppendInput) ([]Event, map[string][]Price, error) {
	ordered := append([]Event{}, in.Events...)
	seen := map[string]bool{}
	for i, event := range ordered {
		if err := e.ValidateEvent(event, in.Now); err != nil {
			return nil, nil, err
		}
		if event.Type == Void || event.OccurredAt.Before(in.Checkpoint.AsOf) || seen[event.ID] {
			return nil, nil, invalid("INVALID_CHECKPOINT", "", "tail_event")
		}
		seen[event.ID] = true
		if event.Trade != nil && event.Trade.FeeCategory == "" {
			t := *event.Trade
			t.FeeCategory = "STANDARD"
			ordered[i].Trade = &t
		}
	}
	sort.Slice(ordered, func(i, j int) bool {
		if ordered[i].OccurredAt.Equal(ordered[j].OccurredAt) {
			return ordered[i].Sequence < ordered[j].Sequence
		}
		return ordered[i].OccurredAt.Before(ordered[j].OccurredAt)
	})
	for i, event := range ordered {
		if event.Type == Opening && (i != 0 || in.Checkpoint.EffectiveEvents != 0) {
			return nil, nil, invalid("INVALID_OPENING", event.ID, "")
		}
		if i > 0 && event.OccurredAt.Equal(ordered[i-1].OccurredAt) && event.Sequence == ordered[i-1].Sequence {
			return nil, nil, invalid("AMBIGUOUS_EVENT_ORDER", event.ID, "sequence")
		}
	}
	book := map[string][]Price{}
	for _, p := range in.Checkpoint.Prices {
		value, err := ParseDecimal(p.Value)
		if err != nil {
			return nil, nil, invalid("INVALID_CHECKPOINT", "", "price_anchor")
		}
		anchor := Price{Asset: p.Asset, ObservedAt: p.At, Revision: p.Revision, Value: &value}
		if err := e.ValidatePrice(anchor, in.Now); err != nil {
			return nil, nil, invalid("INVALID_CHECKPOINT", "", "price_anchor")
		}
		book[p.Asset] = append(book[p.Asset], anchor)
	}
	keys := map[string]map[time.Time]bool{}
	for _, p := range in.Prices {
		if err := e.ValidatePrice(p, in.Now); err != nil {
			return nil, nil, err
		}
		if !p.ObservedAt.After(in.Checkpoint.AsOf) {
			return nil, nil, invalid("INVALID_CHECKPOINT", "", "tail_price")
		}
		if keys[p.Asset] == nil {
			keys[p.Asset] = map[time.Time]bool{}
		}
		if keys[p.Asset][p.ObservedAt] {
			return nil, nil, invalid("INVALID_CHECKPOINT", "", "duplicate_price")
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
