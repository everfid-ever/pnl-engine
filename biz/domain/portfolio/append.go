package portfolio

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
)

// IAppendRepository owns range selection and the account lock. Both callbacks
// are pure; fallback executes in the same transaction and never loses the lock.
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

// BindProjection changes only publication metadata, never financial state.
func BindProjection(p pnl.Projection, version uint64, events []EventRecord, prices []PriceRecord) (pnl.Projection, error) {
	if p.SchemaVersion != 2 {
		return pnl.Projection{}, problem("UNAVAILABLE", "UNSUPPORTED_STATE_SCHEMA", "", "")
	}
	p.InputRoot = sourceDigest("", version, events, prices)
	p.Checkpoints = append([]pnl.Checkpoint(nil), p.Checkpoints...)
	previous := ""
	for i, cp := range p.Checkpoints {
		digest, _, err := pnl.CheckpointDigest(cp)
		if err != nil || digest != cp.Digest {
			return pnl.Projection{}, problem("UNAVAILABLE", "CHECKPOINT_CHECKSUM", "", "")
		}
		if cp.SchemaVersion != pnl.CheckpointSchema || cp.ProjectionSchema != 2 {
			return pnl.Projection{}, problem("UNAVAILABLE", "UNSUPPORTED_CHECKPOINT_SCHEMA", "", "")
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
	if snap.Checkpoint == nil {
		c.FallbackReason = "NO_TRUSTED_CHECKPOINT"
		return c, nil
	}
	cp := *snap.Checkpoint
	if !snap.Recompute {
		for _, e := range ev {
			v := e.Event
			if v.Revision != 1 || v.Type == pnl.Void || v.Type == pnl.Opening || v.OccurredAt.Before(cp.AsOf) || (snap.LastEvent != nil && (v.OccurredAt.Before(snap.LastEvent.At) || (v.OccurredAt.Equal(snap.LastEvent.At) && v.Sequence <= snap.LastEvent.Sequence))) {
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
		// Multiple observations in the same batch may arrive in any physical order.
		for _, p := range pr {
			v := p.Price
			if v.Revision != 1 || v.Voided || !v.ObservedAt.After(cp.AsOf) || !v.ObservedAt.After(latest[v.Asset]) {
				c.FallbackReason = "PRICE_NOT_APPEND"
				c.TailPlan = historicalPlan(snap, ev, pr)
				return c, nil
			}
		}

	}
	if snap.EventRecords > s.limits.EventRecordsPerAccount-len(ev) {
		return Change{}, problem("LIMIT_EXCEEDED", "EVENT_RECORDS", "events", "")
	}
	if snap.PriceRecords > s.limits.PriceRecordsPerAccount-len(pr) {
		return Change{}, problem("LIMIT_EXCEEDED", "PRICE_RECORDS", "prices", "")
	}
	if c.TargetVersion == ^uint64(0) {
		return Change{}, problem("LIMIT_EXCEEDED", "DATA_VERSION", "data_version", "")
	}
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
		allEvents, allPrices, err = overlayTail(snap, c.Events, c.Prices)
		if err != nil {
			return Change{}, err
		}
	}
	calculationAt := acceptedTime(now, input)
	if snap.AcceptedAt.After(calculationAt) {
		calculationAt = snap.AcceptedAt
	}
	root := sourceDigest(snap.InputRoot, c.TargetVersion, c.Events, c.Prices)
	c.Projection, err = s.engine.AppendProjection(pnl.AppendInput{Checkpoint: cp, Events: allEvents, Prices: allPrices, Now: calculationAt, MaxRows: s.limits.ProjectionRowsPerAccount, InputDigest: root, Version: c.TargetVersion, PublishedVersion: snap.Account.DataVersion, EventRecords: snap.EventRecords + len(ev), PriceRecords: snap.PriceRecords + len(pr)})
	if err != nil {
		if core, ok := err.(*pnl.Error); ok && core.Reason == "INVALID_CHECKPOINT" {
			c.FallbackReason = "INVALID_CHECKPOINT_" + core.Field
			return c, nil
		}
		return Change{}, classify(err)
	}
	c.AcceptedAt = calculationAt
	c.ReplaceProjection = true
	return c, ctx.Err()
}

// InputCoverageAudit reconstructs a publication epoch from immutable record
// versions. It is explicit full-audit work, never part of the ordinary append.
type InputCoverage struct {
	Digest         string
	Events, Prices int
}

func InputCoverageAudit(snap Snapshot, base uint64) map[uint64]InputCoverage {
	result := map[uint64]InputCoverage{}
	if base == 0 || base > snap.Account.DataVersion {
		return result
	}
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
