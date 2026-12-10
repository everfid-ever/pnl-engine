package service

import (
	"context"

	"github.com/everfid-ever/pnl-engine/biz/application/convert"
	"github.com/everfid-ever/pnl-engine/biz/application/dto"
	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
)

type IIngestService interface {
	ImportEvents(context.Context, string, []dto.Event) (dto.WriteResult, error)
	ImportPrices(context.Context, string, []dto.Price) (dto.WriteResult, error)
	Events(context.Context, string, dto.EventQuery) (dto.EventPage, error)
}
type IngestService struct{ Domain portfolio.IPortfolioDomain }

var _ IIngestService = (*IngestService)(nil)

func (s *IngestService) ImportEvents(ctx context.Context, id string, rows []dto.Event) (dto.WriteResult, error) {
	events := make([]pnl.Event, len(rows))
	for i, row := range rows {
		v, err := convert.ToEvent(row)
		if err != nil {
			return dto.WriteResult{}, err
		}
		events[i] = v
	}
	v, err := s.Domain.ImportEvents(ctx, id, events)
	if err != nil {
		return dto.WriteResult{}, err
	}
	return convert.FromWriteResult(v)
}
func (s *IngestService) ImportPrices(ctx context.Context, id string, rows []dto.Price) (dto.WriteResult, error) {
	prices := make([]pnl.Price, len(rows))
	for i, row := range rows {
		v, err := convert.ToPrice(row)
		if err != nil {
			return dto.WriteResult{}, err
		}
		prices[i] = v
	}
	v, err := s.Domain.ImportPrices(ctx, id, prices)
	if err != nil {
		return dto.WriteResult{}, err
	}
	return convert.FromWriteResult(v)
}
func (s *IngestService) Events(ctx context.Context, id string, q dto.EventQuery) (dto.EventPage, error) {
	query, err := convert.ToEventQuery(q)
	if err != nil {
		return dto.EventPage{}, err
	}
	v, err := s.Domain.Events(ctx, id, query)
	if err != nil {
		return dto.EventPage{}, err
	}
	return convert.FromEventPage(v)
}
