package pnlapi

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/everfid-ever/pnl-engine/biz/application/dto"
	"github.com/everfid-ever/pnl-engine/biz/application/service"
)

func importReply(result dto.WriteResult) reply {
	return reply{data: struct {
		Added      int `json:"added"`
		Duplicates int `json:"duplicates"`
	}{result.Added, result.Duplicates}, meta: versionMeta(result.DataVersion, result.RulesVersion, "")}
}

func inputFailure(err error, kind string, events []dto.Event) error {
	var e *service.Error
	if !errors.As(err, &e) || e.Code == "INTERNAL_ERROR" || e.Code == "UNAVAILABLE" || e.Code == "NOT_FOUND" {
		return err
	}
	field := "/" + kind
	for i, v := range events {
		if v.ID == e.EventID {
			field = fmt.Sprintf("/events/%d", i)
			break
		}
	}
	return &apiError{e.Code, e.Reason, field, e.EventID}
}

func (a *API) importEvents(w http.ResponseWriter, r *http.Request) (reply, error) {
	if _, err := parameters(r, ""); err != nil {
		return reply{}, err
	}
	b, err := readBody(w, r)
	if err != nil {
		return reply{}, err
	}
	_, limits := a.service.Configuration()
	raw, err := batch(b, "events", limits.EventsPerBatch)
	if err != nil {
		return reply{}, err
	}
	rows := make([]dto.Event, 0, len(raw))
	for i, b := range raw {
		e, err := event(b, fmt.Sprintf("/events/%d", i))
		if err != nil {
			return reply{}, err
		}
		rows = append(rows, e)
	}
	result, err := a.service.ImportEvents(r.Context(), r.PathValue("id"), rows)
	if err != nil {
		return reply{}, inputFailure(err, "events", rows)
	}
	return importReply(result), nil
}

func (a *API) importPrices(w http.ResponseWriter, r *http.Request) (reply, error) {
	if _, err := parameters(r, ""); err != nil {
		return reply{}, err
	}
	b, err := readBody(w, r)
	if err != nil {
		return reply{}, err
	}
	_, limits := a.service.Configuration()
	raw, err := batch(b, "prices", limits.PricesPerBatch)
	if err != nil {
		return reply{}, err
	}
	rows := make([]dto.Price, 0, len(raw))
	for i, b := range raw {
		p, err := price(b, fmt.Sprintf("/prices/%d", i))
		if err != nil {
			return reply{}, err
		}
		rows = append(rows, p)
	}
	result, err := a.service.ImportPrices(r.Context(), r.PathValue("id"), rows)
	if err != nil {
		return reply{}, inputFailure(err, "prices", nil)
	}
	return importReply(result), nil
}
