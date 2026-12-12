package portfolio

import (
	"context"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
)

func (s *PortfolioDomain) ImportEvents(ctx context.Context, id string, events []pnl.Event) (WriteResult, error) {
	if err := ctx.Err(); err != nil {
		return WriteResult{}, err
	}
	if err := checkAccount(id); err != nil {
		return WriteResult{}, err
	}
	if len(events) == 0 {
		return WriteResult{}, problem("INVALID_REQUEST", "EMPTY_BATCH", "events", "")
	}
	if len(events) > s.limits.EventsPerBatch {
		return WriteResult{}, problem("BATCH_TOO_LARGE", "EVENTS", "events", "")
	}
	now, err := s.clock()
	if err != nil {
		return WriteResult{}, err
	}
	rows := make([]EventRecord, 0, len(events))
	seen := make(map[string]bool)
	for _, event := range events {
		row, err := s.normalizeEvent(id, event, now)
		if err != nil {
			return WriteResult{}, err
		}
		if seen[row.Event.ID] {
			return WriteResult{}, problem("VALIDATION_FAILED", "DUPLICATE_BATCH_ID", "event_id", row.Event.ID)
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

func (s *PortfolioDomain) ImportPrices(ctx context.Context, id string, prices []pnl.Price) (WriteResult, error) {
	if err := ctx.Err(); err != nil {
		return WriteResult{}, err
	}
	if err := checkAccount(id); err != nil {
		return WriteResult{}, err
	}
	if len(prices) == 0 {
		return WriteResult{}, problem("INVALID_REQUEST", "EMPTY_BATCH", "prices", "")
	}
	if len(prices) > s.limits.PricesPerBatch {
		return WriteResult{}, problem("BATCH_TOO_LARGE", "PRICES", "prices", "")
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
			return WriteResult{}, problem("VALIDATION_FAILED", "DUPLICATE_BATCH_ID", "observed_at", "")
		}
		seen[identity] = true
		rows = append(rows, row)
	}
	return s.update(ctx, id, now, nil, rows)
}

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
		if hash, ok := existing[eventKey{r.Event.ID, r.Event.Revision}]; ok {
			if hash != r.ContentHash {
				return nil, 0, problem("INPUT_CONFLICT", "CONTENT_CHANGED", "event_id", r.Event.ID)
			}
			duplicates++
			continue
		}
		if uint64(r.Event.Revision) != uint64(latest[r.Event.ID])+1 {
			return nil, 0, problem("REVISION_CONFLICT", "NON_CONTIGUOUS_REVISION", "revision", r.Event.ID)
		}
		if latest[r.Event.ID] == 0 && r.Event.Type == pnl.Void {
			return nil, 0, problem("REVISION_CONFLICT", "VOID_WITHOUT_HISTORY", "revision", r.Event.ID)
		}
		added = append(added, r)
	}
	return added, duplicates, nil
}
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
				return nil, 0, problem("INPUT_CONFLICT", "CONTENT_CHANGED", "observed_at", "")
			}
			duplicates++
			continue
		}
		if uint64(r.Price.Revision) != uint64(latest[identity])+1 {
			return nil, 0, problem("REVISION_CONFLICT", "NON_CONTIGUOUS_REVISION", "revision", "")
		}
		if latest[identity] == 0 && r.Price.Voided {
			return nil, 0, problem("REVISION_CONFLICT", "VOID_WITHOUT_HISTORY", "revision", "")
		}
		added = append(added, r)
	}
	return added, duplicates, nil
}

func (s *PortfolioDomain) update(ctx context.Context, id string, now time.Time, events []EventRecord, prices []PriceRecord) (WriteResult, error) {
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
		if len(ev)+len(pr) == 0 {
			return change, nil
		}
		if len(snapshot.Events) > s.limits.EventRecordsPerAccount-len(ev) {
			return Change{}, problem("LIMIT_EXCEEDED", "EVENT_RECORDS", "events", "")
		}
		if len(snapshot.Prices) > s.limits.PriceRecordsPerAccount-len(pr) {
			return Change{}, problem("LIMIT_EXCEEDED", "PRICE_RECORDS", "prices", "")
		}
		if snapshot.Account.DataVersion == ^uint64(0) {
			return Change{}, problem("LIMIT_EXCEEDED", "DATA_VERSION", "data_version", "")
		}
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
		// A request may wait behind a later request's commit. Newly submitted
		// records were checked against this request's captured clock already;
		// accepted snapshot records must not become "future input" merely because
		// the waiting request captured an earlier time. No new clock read in fn.
		calculationAt := acceptedTime(now, snapshot)
		if s.rules.TradeAllocation != nil && snapshot.Projection.Through.After(calculationAt) {
			calculationAt = snapshot.Projection.Through
		}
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
	var result WriteResult
	var err error
	if storage, ok := s.storage.(IAppendRepository); ok && s.rules.TradeAllocation != nil {
		result, err = storage.UpdateAppend(ctx, id, events, prices, func(snap AppendSnapshot) (Change, error) {
			if snap.Account.ID != id {
				return Change{}, problem("INTERNAL_ERROR", "INVALID_SNAPSHOT", "account_id", "")
			}
			return s.incrementalChange(ctx, snap, now, events, prices)
		}, full)
	} else {
		result, err = s.storage.Update(ctx, id, full)
	}
	if err != nil {
		return WriteResult{}, classify(err)
	}
	if s.rules.TradeAllocation != nil {
		result.RulesDigest = s.rulesDigest
		result.AllocationPolicy = s.rules.TradeAllocation.Policy
	}
	return result, nil
}
