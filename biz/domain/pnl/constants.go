package pnl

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
