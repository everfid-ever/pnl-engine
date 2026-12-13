package ingest

import (
	"context"
	"fmt"
	"strconv"

	"github.com/google/wire"

	"github.com/everfid-ever/pnl-engine/biz/application/dto/base"
	api "github.com/everfid-ever/pnl-engine/biz/application/dto/ingest"
	"github.com/everfid-ever/pnl-engine/biz/application/internal"
	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
)

type IIngestService interface {
	ImportEvents(context.Context, *api.ImportEventsReq) (*api.ImportEventsResp, error)
	GetEvents(context.Context, *api.GetEventsReq) (*api.GetEventsResp, error)
	ImportPrices(context.Context, *api.ImportPricesReq) (*api.ImportPricesResp, error)
}

// IngestService 负责严格解析批量事件/价格并转交领域层；
// 重复判定、修订链校验和事务提交由领域层与仓储共同保证。
type IngestService struct{ PortfolioDomain portfolio.IPortfolioDomain }

var _ IIngestService = (*IngestService)(nil)
var IngestServiceSet = wire.NewSet(wire.Struct(new(IngestService), "*"), wire.Bind(new(IIngestService), new(*IngestService)))

func (s *IngestService) ImportEvents(ctx context.Context, req *api.ImportEventsReq) (*api.ImportEventsResp, error) {
	if _, err := internal.Parameters(req, ""); err != nil {
		return nil, err
	}
	b, err := internal.Body(req)
	if err != nil {
		return nil, err
	}
	// 先按配置的批次上限取出账户和原始记录，再逐条做严格业务解析；
	// 任一条失败都整批拒绝，不会先写一半。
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
	// 领域层负责批内去重、修订连续性和与已存输入的冲突判定。
	result, err := s.PortfolioDomain.ImportEvents(ctx, accountID, rows)
	if err != nil {
		return nil, inputFailure(err, "events", rows)
	}
	return &api.ImportEventsResp{Data: &base.WriteData{Added: int32(result.Added), Duplicates: int32(result.Duplicates)}, Meta: writeMeta(result)}, nil
}

func (s *IngestService) GetEvents(ctx context.Context, req *api.GetEventsReq) (*api.GetEventsResp, error) {
	v, err := internal.Parameters(req, "account_id event_id history page page_size data_version")
	if err != nil {
		return nil, err
	}
	// 默认只返回每条事件的最新修订；history=true 才展开完整修订历史。
	q := portfolio.EventQuery{Page: 1, PageSize: 100}
	q.ID, err = internal.Filter(v, "event_id", eventSyntax.MatchString)
	if err != nil {
		return nil, err
	}
	if s, ok := v["history"]; ok {
		if s[0] != "true" && s[0] != "false" {
			return nil, internal.Invalid("history")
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
	// 客户端翻页时可携带首屏的 data_version；若期间有新提交，
	// 领域层返回 DATA_CHANGED，避免跨版本拼接分页结果。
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
	m := new(internal.Amounts)
	items := make([]*api.HistoryEvent, 0, len(page.Items))
	for _, row := range page.Items {
		e := row.Event
		item := &api.HistoryEvent{
			EventID:     e.ID,
			Revision:    int64(e.Revision),
			Type:        string(e.Type),
			CreatedAt:   internal.UTC(row.CreatedAt),
			DataVersion: strconv.FormatUint(row.DataVersion, 10),
			IsLatest:    row.IsLatest,
		}
		// VOID 只表示“删除该身份”，没有发生时间、序号和业务载荷。
		if e.Type != pnl.Void {
			at := internal.UTC(e.OccurredAt)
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
							Quantity:      m.FormatAmount(holding.Quantity),
							BasisMode:     string(holding.BasisMode),
							TotalCostUsdt: m.FormatOptionalAmount(holding.TotalCost),
						}
					}
				}
				item.Payload = &api.EventPayload{Holdings: holdings}
			case pnl.TransferIn, pnl.TransferOut:
				transfer := e.Transfer
				quantity := m.FormatAmount(transfer.Quantity)
				basisMode := string(transfer.BasisMode)
				item.Payload = &api.EventPayload{
					Asset:         &transfer.Asset,
					Quantity:      &quantity,
					BasisMode:     &basisMode,
					TotalCostUsdt: m.FormatOptionalAmount(transfer.TotalCost),
				}
			case pnl.TradeEvent:
				trade := e.Trade
				quantity := m.FormatAmount(trade.Quantity)
				price := m.FormatAmount(trade.Price)
				quoteAmount := m.FormatAmount(trade.QuoteAmount)
				feeAmount := m.FormatAmount(trade.FeeAmount)
				item.Payload = &api.EventPayload{
					Symbol:      &trade.Symbol,
					Side:        &trade.Side,
					Quantity:    &quantity,
					Price:       &price,
					QuoteAmount: &quoteAmount,
					FeeAsset:    &trade.FeeAsset,
					FeeAmount:   &feeAmount,
					FeeCategory: &trade.FeeCategory,
				}
			}
		}
		items = append(items, item)
	}
	if m.Err != nil {
		return nil, m.Err
	}
	return &api.GetEventsResp{Data: &api.EventsData{Items: items, Total: int32(page.Total), Page: int32(page.Page), PageSize: int32(page.PageSize)}, Meta: internal.ReadMeta(page.Meta, "")}, nil
}

func (s *IngestService) ImportPrices(ctx context.Context, req *api.ImportPricesReq) (*api.ImportPricesResp, error) {
	if _, err := internal.Parameters(req, ""); err != nil {
		return nil, err
	}
	b, err := internal.Body(req)
	if err != nil {
		return nil, err
	}
	// 价格批次与事件批次同样整批解析；批内同一 asset/observed_at
	// 只能出现一次，修订连续性由领域层校验。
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
