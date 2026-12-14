package pnl

import "github.com/everfid-ever/pnl-engine/types/enum"

// 兼容别名；枚举定义以 types/enum 为准。
const (
	SideBuy  = enum.SideBuy
	SideSell = enum.SideSell

	FeeStandard = enum.FeeStandard
	FeePT       = enum.FeePT

	StatusComplete     = enum.StatusComplete
	StatusMissingPrice = enum.StatusMissingPrice
	StatusStalePrice   = enum.StatusStalePrice

	RateMethodDailyLinked      = enum.RateMethodDailyLinked
	MetricBasisAssetChange     = enum.MetricBasisAssetChange
	MetricBasisPeriodAggregate = enum.MetricBasisPeriodAggregate
	ValueBasisQuoteConverted   = enum.ValueBasisQuoteConverted
)
