package portfolio

import (
	"context"
	"regexp"
	"sort"
)

type EventQuery struct {
	ID             string
	History        bool
	Page, PageSize int
	Version        *uint64
}
type ListedEvent struct {
	EventRecord
	IsLatest bool
}
type EventPage struct {
	Meta                  ReadMeta
	Items                 []ListedEvent
	Total, Page, PageSize int
}

var eventIDSyntax = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,95}$`)

func (s *PortfolioDomain) Events(ctx context.Context, id string, q EventQuery) (EventPage, error) {
	if q.Page < 1 || q.PageSize < 1 || q.PageSize > 500 || (q.Page > 1 && q.Version == nil) || (q.ID != "" && !eventIDSyntax.MatchString(q.ID)) {
		return EventPage{}, problem("INVALID_REQUEST", "INVALID_PAGINATION", "", "")
	}
	snap, err := s.snapshot(ctx, id)
	if err != nil {
		return EventPage{}, err
	}
	if q.Version != nil && *q.Version != snap.Account.DataVersion {
		return EventPage{}, problem("DATA_CHANGED", "SNAPSHOT_VERSION", "data_version", "")
	}
	latest := make(map[string]uint32)
	for _, r := range snap.Events {
		if r.Event.Revision > latest[r.Event.ID] {
			latest[r.Event.ID] = r.Event.Revision
		}
	}
	rows := []ListedEvent{}
	for _, r := range snap.Events {
		isLatest := r.Event.Revision == latest[r.Event.ID]
		if (q.ID == "" || q.ID == r.Event.ID) && (q.History || isLatest) {
			rows = append(rows, ListedEvent{r, isLatest})
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		a, b := rows[i].Event, rows[j].Event
		if a.ID == b.ID {
			return a.Revision < b.Revision
		}
		return a.ID < b.ID
	})
	page := EventPage{Meta: s.meta(snap), Items: []ListedEvent{}, Total: len(rows), Page: q.Page, PageSize: q.PageSize}
	if q.Page-1 <= len(rows)/q.PageSize {
		start := (q.Page - 1) * q.PageSize
		if start < len(rows) {
			end := min(start+q.PageSize, len(rows))
			page.Items = rows[start:end]
		}
	}
	if err := ctx.Err(); err != nil {
		return EventPage{}, err
	}
	return page, nil
}
