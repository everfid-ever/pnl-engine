package pnl

import "time"

// ICalculator 是离线回放、在线查询和持久化投影共用的纯计算边界。
// 实现只接收输入并返回结果，不得读写存储、时钟或外部状态。
type ICalculator interface {
	AppendProjection(AppendInput) (Projection, error)
	Analyze(Input) (Report, error)
	AnalyzeSparse(Input, SparseState) (Report, error)
	PositionsSparse([]Event, []Price, time.Time, time.Time, SparseState) (Valuation, error)
	Project([]Event, []Price, time.Time, int) (Projection, error)
	ResumeProjection([]Event, []Price, time.Time, int, Checkpoint) (Projection, error)
	Positions([]Event, []Price, time.Time, time.Time) (Valuation, error)
	ValidateEvent(Event, time.Time) error
	ValidatePrice(Price, time.Time) error
}

var _ ICalculator = (*Engine)(nil)
