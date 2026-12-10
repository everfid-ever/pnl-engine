package dto

import "time"

type Decimal string
type Basis string
type EventType string

const (
	Provided     Basis     = "PROVIDED"
	RebaseAtMark Basis     = "REBASE_AT_MARK"
	Opening      EventType = "OPENING"
	TransferIn   EventType = "TRANSFER_IN"
	TransferOut  EventType = "TRANSFER_OUT"
	TradeEvent   EventType = "TRADE"
	Void         EventType = "VOID"
)

type Holding struct {
	Asset     string   `json:"asset"`
	Quantity  Decimal  `json:"quantity"`
	BasisMode Basis    `json:"basis_mode"`
	TotalCost *Decimal `json:"total_cost_usdt,omitempty"`
}

type Trade struct {
	Symbol      string  `json:"symbol"`
	Side        string  `json:"side"`
	Quantity    Decimal `json:"quantity"`
	Price       Decimal `json:"price"`
	QuoteAmount Decimal `json:"quote_amount"`
	FeeAsset    string  `json:"fee_asset"`
	FeeAmount   Decimal `json:"fee_amount"`
	FeeCategory string  `json:"fee_category"`
}

type Event struct {
	ID         string
	Revision   uint32
	Type       EventType
	OccurredAt time.Time
	Sequence   uint64
	Opening    []Holding
	Transfer   *Holding
	Trade      *Trade
}

type Price struct {
	Asset      string
	ObservedAt time.Time
	Revision   uint32
	Voided     bool
	Value      *Decimal
}

type Input struct {
	Now    time.Time
	From   time.Time
	To     time.Time
	At     time.Time
	Events []Event
	Prices []Price
}
