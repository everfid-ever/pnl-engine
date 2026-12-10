package service

import (
	"context"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/application/convert"
	"github.com/everfid-ever/pnl-engine/biz/application/dto"
	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
)

type IAnalysisService interface {
	Analyze(context.Context, string, dto.Query) (dto.AnalysisResult, error)
	Positions(context.Context, string, *time.Time) (dto.PositionResult, error)
	Allocation(context.Context, string, *time.Time) (dto.AllocationResult, error)
	Trades(context.Context, string, dto.TradeQuery) (dto.TradeResult, error)
	Daily(context.Context, string, dto.Query, string) (dto.DailyResult, error)
}
type AnalysisService struct{ Domain portfolio.IPortfolioDomain }

var _ IAnalysisService = (*AnalysisService)(nil)

func (s *AnalysisService) Analyze(ctx context.Context, id string, q dto.Query) (dto.AnalysisResult, error) {
	query, err := convert.ToQuery(q)
	if err != nil {
		return dto.AnalysisResult{}, err
	}
	v, err := s.Domain.Analyze(ctx, id, query)
	if err != nil {
		return dto.AnalysisResult{}, err
	}
	return convert.FromAnalysisResult(v)
}
func (s *AnalysisService) Positions(ctx context.Context, id string, at *time.Time) (dto.PositionResult, error) {
	v, err := s.Domain.Positions(ctx, id, at)
	if err != nil {
		return dto.PositionResult{}, err
	}
	return convert.FromPositionResult(v)
}
func (s *AnalysisService) Allocation(ctx context.Context, id string, at *time.Time) (dto.AllocationResult, error) {
	v, err := s.Domain.Allocation(ctx, id, at)
	if err != nil {
		return dto.AllocationResult{}, err
	}
	return convert.FromAllocationResult(v)
}
func (s *AnalysisService) Trades(ctx context.Context, id string, q dto.TradeQuery) (dto.TradeResult, error) {
	query, err := convert.ToTradeQuery(q)
	if err != nil {
		return dto.TradeResult{}, err
	}
	v, err := s.Domain.Trades(ctx, id, query)
	if err != nil {
		return dto.TradeResult{}, err
	}
	return convert.FromTradeResult(v)
}
func (s *AnalysisService) Daily(ctx context.Context, id string, q dto.Query, asset string) (dto.DailyResult, error) {
	query, err := convert.ToQuery(q)
	if err != nil {
		return dto.DailyResult{}, err
	}
	v, err := s.Domain.Daily(ctx, id, query, asset)
	if err != nil {
		return dto.DailyResult{}, err
	}
	return convert.FromDailyResult(v)
}
