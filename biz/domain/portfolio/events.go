package portfolio

import (
	"context"
	"regexp"
	"sort"

	"github.com/everfid-ever/pnl-engine/pkg/errorx"
	"github.com/everfid-ever/pnl-engine/types/errno"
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

// Events 返回事件修订列表。默认只展示每个身份的最新修订，
// History 才展开旧修订；翻页超过第一页必须携带同一 data_version。
func (s *PortfolioDomain) Events(ctx context.Context, id string, q EventQuery) (EventPage, error) {
	if q.Page < 1 || q.PageSize < 1 || q.PageSize > 500 || (q.Page > 1 && q.Version == nil) || (q.ID != "" && !eventIDSyntax.MatchString(q.ID)) {
		return EventPage{}, errorx.New(errno.CodeInvalidRequest, errno.ReasonInvalidPagination, "", "")
	}
	snap, err := s.snapshot(ctx, id)
	if err != nil {
		return EventPage{}, err
	}
	// 版本不一致说明翻页期间有新提交，继续拼接会产生跨版本的结果。
	if q.Version != nil && *q.Version != snap.Account.DataVersion {
		return EventPage{}, errorx.New(errno.CodeDataChanged, errno.ReasonSnapshotVersion, "data_version", "")
	}
	// 先找出每个身份的最大修订号，后面的过滤和 IsLatest 标记都依赖它。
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
	// 只在页起点有效时切片；超出范围的页返回空 items，但 Total 仍反映当前版本总量。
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
