package convert

import (
	"time"

	"github.com/everfid-ever/pnl-engine/biz/application/dto"
	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
)

func ToQuery(v dto.Query) (portfolio.Query, error) {
	m := new(mapper)
	r := m.toQuery(v)
	return r, m.err
}

func (m *mapper) toQuery(v dto.Query) portfolio.Query {
	var r portfolio.Query
	if v.From != nil {
		var v110 time.Time
		v110 = *v.From
		r.From = &v110
	}
	if v.To != nil {
		var v111 time.Time
		v111 = *v.To
		r.To = &v111
	}
	if v.At != nil {
		var v112 time.Time
		v112 = *v.At
		r.At = &v112
	}
	r.Cumulative = v.Cumulative
	return r
}

func (m *mapper) fromReadMeta(v portfolio.ReadMeta) dto.ReadMeta {
	var r dto.ReadMeta
	r.AccountID = v.AccountID
	r.DataVersion = v.DataVersion
	r.RulesVersion = v.RulesVersion
	return r
}

func FromAnalysisResult(v portfolio.AnalysisResult) (dto.AnalysisResult, error) {
	m := new(mapper)
	r := m.fromAnalysisResult(v)
	return r, m.err
}

func (m *mapper) fromAnalysisResult(v portfolio.AnalysisResult) dto.AnalysisResult {
	var r dto.AnalysisResult
	r.Meta = m.fromReadMeta(v.Meta)
	r.Report = m.fromReport(v.Report)
	return r
}

func FromPositionResult(v portfolio.PositionResult) (dto.PositionResult, error) {
	m := new(mapper)
	r := m.fromPositionResult(v)
	return r, m.err
}

func (m *mapper) fromPositionResult(v portfolio.PositionResult) dto.PositionResult {
	var r dto.PositionResult
	r.Meta = m.fromReadMeta(v.Meta)
	r.Valuation = m.fromValuation(v.Valuation)
	return r
}

func FromAllocationResult(v portfolio.AllocationResult) (dto.AllocationResult, error) {
	m := new(mapper)
	r := m.fromAllocationResult(v)
	return r, m.err
}

func (m *mapper) fromAllocationResult(v portfolio.AllocationResult) dto.AllocationResult {
	var r dto.AllocationResult
	r.Meta = m.fromReadMeta(v.Meta)
	r.At = v.At
	if v.Equity != nil {
		var v113 dto.Decimal
		v113 = m.amount(*v.Equity)
		r.Equity = &v113
	}
	if v.Items != nil {
		r.Items = make([]dto.Allocation, len(v.Items))
		for k114, item114 := range v.Items {
			var v114 dto.Allocation
			v114 = m.fromAllocation(item114)
			r.Items[k114] = v114
		}
	}
	if v.Issues != nil {
		r.Issues = make([]dto.Issue, len(v.Issues))
		for k115, item115 := range v.Issues {
			var v115 dto.Issue
			v115 = m.fromIssue(item115)
			r.Issues[k115] = v115
		}
	}
	return r
}

func ToTradeQuery(v dto.TradeQuery) (portfolio.TradeQuery, error) {
	m := new(mapper)
	r := m.toTradeQuery(v)
	return r, m.err
}

func (m *mapper) toTradeQuery(v dto.TradeQuery) portfolio.TradeQuery {
	var r portfolio.TradeQuery
	r.Query = m.toQuery(v.Query)
	r.Asset = v.Asset
	r.Symbol = v.Symbol
	return r
}

func FromTradeResult(v portfolio.TradeResult) (dto.TradeResult, error) {
	m := new(mapper)
	r := m.fromTradeResult(v)
	return r, m.err
}

func (m *mapper) fromTradeResult(v portfolio.TradeResult) dto.TradeResult {
	var r dto.TradeResult
	r.Meta = m.fromReadMeta(v.Meta)
	r.From = v.From
	r.To = v.To
	r.Scope = v.Scope
	if v.Items != nil {
		r.Items = make([]dto.TradePNL, len(v.Items))
		for k119, item119 := range v.Items {
			var v119 dto.TradePNL
			v119 = m.fromTradePNL(item119)
			r.Items[k119] = v119
		}
	}
	r.Totals = m.fromTradeTotals(v.Totals)
	if v.Issues != nil {
		r.Issues = make([]dto.Issue, len(v.Issues))
		for k120, item120 := range v.Issues {
			var v120 dto.Issue
			v120 = m.fromIssue(item120)
			r.Issues[k120] = v120
		}
	}
	return r
}

func FromDailyResult(v portfolio.DailyResult) (dto.DailyResult, error) {
	m := new(mapper)
	r := m.fromDailyResult(v)
	return r, m.err
}

func (m *mapper) fromDailyResult(v portfolio.DailyResult) dto.DailyResult {
	var r dto.DailyResult
	r.Meta = m.fromReadMeta(v.Meta)
	r.From = v.From
	r.To = v.To
	if v.Asset != nil {
		var v123 string
		v123 = *v.Asset
		r.Asset = &v123
	}
	if v.Items != nil {
		r.Items = make([]dto.DailyPoint, len(v.Items))
		for k124, item124 := range v.Items {
			var v124 dto.DailyPoint
			v124 = m.fromDailyPoint(item124)
			r.Items[k124] = v124
		}
	}
	return r
}

func ToEventQuery(v dto.EventQuery) (portfolio.EventQuery, error) {
	m := new(mapper)
	r := m.toEventQuery(v)
	return r, m.err
}

func (m *mapper) toEventQuery(v dto.EventQuery) portfolio.EventQuery {
	var r portfolio.EventQuery
	r.ID = v.ID
	r.History = v.History
	r.Page = v.Page
	r.PageSize = v.PageSize
	if v.Version != nil {
		var v128 uint64
		v128 = *v.Version
		r.Version = &v128
	}
	return r
}

func (m *mapper) fromListedEvent(v portfolio.ListedEvent) dto.ListedEvent {
	var r dto.ListedEvent
	r.EventRecord = m.fromEventRecord(v.EventRecord)
	r.IsLatest = v.IsLatest
	return r
}

func FromEventPage(v portfolio.EventPage) (dto.EventPage, error) {
	m := new(mapper)
	r := m.fromEventPage(v)
	return r, m.err
}

func (m *mapper) fromEventPage(v portfolio.EventPage) dto.EventPage {
	var r dto.EventPage
	r.Meta = m.fromReadMeta(v.Meta)
	if v.Items != nil {
		r.Items = make([]dto.ListedEvent, len(v.Items))
		for k129, item129 := range v.Items {
			var v129 dto.ListedEvent
			v129 = m.fromListedEvent(item129)
			r.Items[k129] = v129
		}
	}
	r.Total = v.Total
	r.Page = v.Page
	r.PageSize = v.PageSize
	return r
}

func FromAccount(v portfolio.Account) (dto.Account, error) {
	m := new(mapper)
	r := m.fromAccount(v)
	return r, m.err
}

func (m *mapper) fromAccount(v portfolio.Account) dto.Account {
	var r dto.Account
	r.ID = v.ID
	r.Name = v.Name
	r.DataVersion = v.DataVersion
	r.ProjectedVersion = v.ProjectedVersion
	r.RulesVersion = v.RulesVersion
	r.CreatedAt = v.CreatedAt
	return r
}

func (m *mapper) fromEventRecord(v portfolio.EventRecord) dto.EventRecord {
	var r dto.EventRecord
	r.Event = m.fromEvent(v.Event)
	r.ContentHash = v.ContentHash
	r.DataVersion = v.DataVersion
	r.CreatedAt = v.CreatedAt
	return r
}

func FromWriteResult(v portfolio.WriteResult) (dto.WriteResult, error) {
	m := new(mapper)
	r := m.fromWriteResult(v)
	return r, m.err
}

func (m *mapper) fromWriteResult(v portfolio.WriteResult) dto.WriteResult {
	var r dto.WriteResult
	r.Added = v.Added
	r.Duplicates = v.Duplicates
	r.DataVersion = v.DataVersion
	r.RulesVersion = v.RulesVersion
	return r
}
