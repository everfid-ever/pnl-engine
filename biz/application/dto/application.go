package dto

import "time"

type Account struct {
	ID               string
	Name             string
	DataVersion      uint64
	ProjectedVersion uint64
	RulesVersion     string
	CreatedAt        time.Time
}

type EventRecord struct {
	Event
	ContentHash [32]byte
	DataVersion uint64
	CreatedAt   time.Time
}

type PriceRecord struct {
	Price
	ContentHash [32]byte
	DataVersion uint64
	CreatedAt   time.Time
}

type WriteResult struct {
	Added        int
	Duplicates   int
	DataVersion  uint64
	RulesVersion string
}

type Query struct {
	From       *time.Time
	To         *time.Time
	At         *time.Time
	Cumulative bool
}

type ReadMeta struct {
	AccountID    string
	DataVersion  uint64
	RulesVersion string
}

type AnalysisResult struct {
	Meta ReadMeta
	Report
}

type PositionResult struct {
	Meta ReadMeta
	Valuation
}

type EventQuery struct {
	ID       string
	History  bool
	Page     int
	PageSize int
	Version  *uint64
}

type ListedEvent struct {
	EventRecord
	IsLatest bool
}

type EventPage struct {
	Meta     ReadMeta
	Items    []ListedEvent
	Total    int
	Page     int
	PageSize int
}

type AllocationResult struct {
	Meta   ReadMeta
	At     time.Time
	Equity *Decimal
	Items  []Allocation
	Issues []Issue
}

type TradeQuery struct {
	Query
	Asset  string
	Symbol string
}

type TradeResult struct {
	Meta   ReadMeta
	From   string
	To     string
	Scope  string
	Items  []TradePNL
	Totals TradeTotals
	Issues []Issue
}

type DailyResult struct {
	Meta  ReadMeta
	From  string
	To    string
	Asset *string
	Items []DailyPoint
}
