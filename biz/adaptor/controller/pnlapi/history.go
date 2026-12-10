package pnlapi

import (
	"net/http"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/application/dto"
)

type eventView struct {
	ID        string        `json:"event_id"`
	Revision  uint32        `json:"revision"`
	Type      dto.EventType `json:"type"`
	At        *time.Time    `json:"occurred_at"`
	Sequence  *string       `json:"sequence"`
	Payload   any           `json:"payload"`
	CreatedAt time.Time     `json:"created_at"`
	Version   string        `json:"data_version"`
	Latest    bool          `json:"is_latest"`
}

func (a *API) events(_ http.ResponseWriter, r *http.Request) (reply, error) {
	v, err := parameters(r, "event_id history page page_size data_version")
	if err != nil {
		return reply{}, err
	}
	q := dto.EventQuery{Page: 1, PageSize: 100}
	q.ID, err = filter(v, "event_id", "event")
	if err != nil {
		return reply{}, err
	}
	if s, ok := v["history"]; ok {
		if s[0] != "true" && s[0] != "false" {
			return reply{}, invalid("history")
		}
		q.History = s[0] == "true"
	}
	for _, name := range []string{"page", "page_size"} {
		if s, ok := v[name]; ok {
			n, err := unsigned(s[0], name, 32, false)
			if err != nil {
				return reply{}, err
			}
			if name == "page" {
				q.Page = int(n)
			} else {
				q.PageSize = int(n)
			}
		}
	}
	if s, ok := v["data_version"]; ok {
		n, err := unsigned(s[0], "data_version", 64, true)
		if err != nil {
			return reply{}, err
		}
		q.Version = &n
	}
	page, err := a.service.Events(r.Context(), r.PathValue("id"), q)
	if err != nil {
		return reply{}, err
	}
	items := []eventView{}
	for _, row := range page.Items {
		e := row.Event
		v := eventView{ID: e.ID, Revision: e.Revision, Type: e.Type, CreatedAt: row.CreatedAt.UTC(), Version: uintString(row.DataVersion), Latest: row.IsLatest}
		if e.Type != dto.Void {
			t := e.OccurredAt.UTC()
			s := uintString(e.Sequence)
			v.At = &t
			v.Sequence = &s
			switch e.Type {
			case dto.Opening:
				v.Payload = struct {
					Holdings []dto.Holding `json:"holdings"`
				}{e.Opening}
			case dto.TransferIn, dto.TransferOut:
				v.Payload = e.Transfer
			case dto.TradeEvent:
				v.Payload = e.Trade
			}
		}
		items = append(items, v)
	}
	return reply{data: struct {
		Items    []eventView `json:"items"`
		Total    int         `json:"total"`
		Page     int         `json:"page"`
		PageSize int         `json:"page_size"`
	}{items, page.Total, page.Page, page.PageSize}, meta: readMeta(page.Meta, "")}, nil
}
