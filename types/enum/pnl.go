package enum

// 交易方向、费用分类、估值状态和指标口径的稳定取值。
// 这些字符串同时出现在持久化状态和 API 字段中，集中定义避免各层漂移。
const (
	SideBuy  = "BUY"
	SideSell = "SELL"
)

const (
	FeeStandard = "STANDARD"
	FeePT       = "PT"
)

const (
	StatusComplete     = "COMPLETE"
	StatusMissingPrice = "MISSING_PRICE"
	StatusStalePrice   = "STALE_PRICE"
)

const (
	RateMethodDailyLinked      = "ZENG_DAILY_LINKED"
	MetricBasisAssetChange     = "ZENG_ASSET_CHANGE"
	MetricBasisPeriodAggregate = "ZENG_PERIOD_AGGREGATE"
	ValueBasisQuoteConverted   = "QUOTE_CONVERTED"
)

// FixedWeightV1 是当前多币统计归因策略。
const FixedWeightV1 = "FIXED_WEIGHT_V1"

type Basis string

const (
	Provided     Basis = "PROVIDED"
	RebaseAtMark Basis = "REBASE_AT_MARK"
)

type EventType string

const (
	Opening     EventType = "OPENING"
	TransferIn  EventType = "TRANSFER_IN"
	TransferOut EventType = "TRANSFER_OUT"
	TradeEvent  EventType = "TRADE"
	Void        EventType = "VOID"
)

// 交易统计返回的聚合维度。
const (
	ScopeAll    = "all"
	ScopeAsset  = "asset"
	ScopeSymbol = "symbol"
)

// 交易统计请求模式。
const (
	ModePeriod     = "period"
	ModeCumulative = "cumulative"
)
