package service

import (
	"context"
	"fmt"
	"strconv"

	"github.com/google/wire"

	"github.com/everfid-ever/pnl-engine/biz/application/dto/base"
	api "github.com/everfid-ever/pnl-engine/biz/application/dto/ingest"
	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
)

type IIngestService interface {
	ImportEvents(context.Context, *api.ImportEventsReq) (*api.ImportEventsResp, error)
	GetEvents(context.Context, *api.GetEventsReq) (*api.GetEventsResp, error)
	ImportPrices(context.Context, *api.ImportPricesReq) (*api.ImportPricesResp, error)
}
type IngestService struct{ PortfolioDomain portfolio.IPortfolioDomain }

var _ IIngestService = (*IngestService)(nil)
var IngestServiceSet = wire.NewSet(wire.Struct(new(IngestService), "*"), wire.Bind(new(IIngestService), new(*IngestService)))

func (s *IngestService) ImportEvents(ctx context.Context, req *api.ImportEventsReq) (*api.ImportEventsResp, error) {
	if _, err := parameters(req, ""); err != nil {
		return nil, err
	}
	b, err := requestBody(req)
	if err != nil {
		return nil, err
	}
	_, limits := s.PortfolioDomain.Configuration()
	accountID, raw, err := batch(b, "events", limits.EventsPerBatch)
	if err != nil {
		return nil, err
	}
	rows := make([]pnl.Event, 0, len(raw))
	for i, b := range raw {
		e, err := event(b, fmt.Sprintf("/events/%d", i))
		if err != nil {
			return nil, err
		}
		rows = append(rows, e)
	}
	result, err := s.PortfolioDomain.ImportEvents(ctx, accountID, rows)
	if err != nil {
		return nil, inputFailure(err, "events", rows)
	}
	return &api.ImportEventsResp{Data: &base.WriteData{Added: int32(result.Added), Duplicates: int32(result.Duplicates)}, Meta: writeMeta(result)}, nil
}

func (s *IngestService) GetEvents(ctx context.Context, req *api.GetEventsReq) (*api.GetEventsResp, error) {
	v, err := parameters(req, "account_id event_id history page page_size data_version")
	if err != nil {
		return nil, err
	}
	q := portfolio.EventQuery{Page: 1, PageSize: 100}
	q.ID, err = filter(v, "event_id", eventSyntax)
	if err != nil {
		return nil, err
	}
	if s, ok := v["history"]; ok {
		if s[0] != "true" && s[0] != "false" {
			return nil, invalid("history")
		}
		q.History = s[0] == "true"
	}
	for _, name := range []string{"page", "page_size"} {
		if s, ok := v[name]; ok {
			n, err := unsigned(s[0], name, 32, false)
			if err != nil {
				return nil, err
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
			return nil, err
		}
		q.Version = &n
	}
	page, err := s.PortfolioDomain.Events(ctx, v.Get("account_id"), q)
	if err != nil {
		return nil, err
	}
	m := new(presentation)
	items := make([]*api.HistoryEvent, 0, len(page.Items))
	for _, row := range page.Items {
		e := row.Event
		item := &api.HistoryEvent{
			EventID:     e.ID,
			Revision:    int64(e.Revision),
			Type:        string(e.Type),
			CreatedAt:   utc(row.CreatedAt),
			DataVersion: strconv.FormatUint(row.DataVersion, 10),
			IsLatest:    row.IsLatest,
		}
		if e.Type != pnl.Void {
			at := utc(e.OccurredAt)
			seq := strconv.FormatUint(e.Sequence, 10)
			item.OccurredAt = &at
			item.Sequence = &seq
			switch e.Type {
			case pnl.Opening:
				var holdings []*api.Holding
				if e.Opening != nil {
					holdings = make([]*api.Holding, len(e.Opening))
					for i, holding := range e.Opening {
						holdings[i] = &api.Holding{
							Asset:         holding.Asset,
							Quantity:      m.amount(holding.Quantity),
							BasisMode:     string(holding.BasisMode),
							TotalCostUsdt: m.optionalAmount(holding.TotalCost),
						}
					}
				}
				item.Payload = &api.EventPayload{Holdings: holdings}
			case pnl.TransferIn, pnl.TransferOut:
				transfer := e.Transfer
				item.Payload = &api.EventPayload{
					Asset:         &transfer.Asset,
					Quantity:      stringPointer(m.amount(transfer.Quantity)),
					BasisMode:     stringPointer(string(transfer.BasisMode)),
					TotalCostUsdt: m.optionalAmount(transfer.TotalCost),
				}
			case pnl.TradeEvent:
				trade := e.Trade
				item.Payload = &api.EventPayload{
					Symbol:      &trade.Symbol,
					Side:        &trade.Side,
					Quantity:    stringPointer(m.amount(trade.Quantity)),
					Price:       stringPointer(m.amount(trade.Price)),
					QuoteAmount: stringPointer(m.amount(trade.QuoteAmount)),
					FeeAsset:    &trade.FeeAsset,
					FeeAmount:   stringPointer(m.amount(trade.FeeAmount)),
					FeeCategory: &trade.FeeCategory,
				}
			}
		}
		items = append(items, item)
	}
	if m.err != nil {
		return nil, m.err
	}
	return &api.GetEventsResp{Data: &api.EventsData{Items: items, Total: int32(page.Total), Page: int32(page.Page), PageSize: int32(page.PageSize)}, Meta: readMeta(page.Meta, "")}, nil
}

func (s *IngestService) ImportPrices(ctx context.Context, req *api.ImportPricesReq) (*api.ImportPricesResp, error) {
	if _, err := parameters(req, ""); err != nil {
		return nil, err
	}
	b, err := requestBody(req)
	if err != nil {
		return nil, err
	}
	_, limits := s.PortfolioDomain.Configuration()
	accountID, raw, err := batch(b, "prices", limits.PricesPerBatch)
	if err != nil {
		return nil, err
	}
	rows := make([]pnl.Price, 0, len(raw))
	for i, b := range raw {
		p, err := price(b, fmt.Sprintf("/prices/%d", i))
		if err != nil {
			return nil, err
		}
		rows = append(rows, p)
	}
	result, err := s.PortfolioDomain.ImportPrices(ctx, accountID, rows)
	if err != nil {
		return nil, inputFailure(err, "prices", nil)
	}
	return &api.ImportPricesResp{Data: &base.WriteData{Added: int32(result.Added), Duplicates: int32(result.Duplicates)}, Meta: writeMeta(result)}, nil
}
