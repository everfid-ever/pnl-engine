package pnl

import "github.com/everfid-ever/pnl-engine/types/errno"

// 兼容别名；pnl 原因码定义以 types/errno 为准，保持金融内核不直接依赖上层包。
const (
	ReasonInputConflict          = errno.ReasonInputConflict
	ReasonRevisionConflict       = errno.ReasonRevisionConflict
	ReasonUnsupportedAsset       = errno.ReasonUnsupportedAsset
	ReasonUnsupportedSymbol      = errno.ReasonUnsupportedSymbol
	ReasonPrecisionExceeded      = errno.ReasonPrecisionExceeded
	ReasonInvalidEvent           = errno.ReasonInvalidEvent
	ReasonInvalidOpening         = errno.ReasonInvalidOpening
	ReasonInvalidBasis           = errno.ReasonInvalidBasis
	ReasonInvalidQuoteAmount     = errno.ReasonInvalidQuoteAmount
	ReasonInvalidFee             = errno.ReasonInvalidFee
	ReasonInsufficientBalance    = errno.ReasonInsufficientBalance
	ReasonMissingHistoricalPrice = errno.ReasonMissingHistoricalPrice
	ReasonInvalidPrice           = errno.ReasonInvalidPrice
	ReasonInvalidAt              = errno.ReasonInvalidAt
	ReasonInvalidDateRange       = errno.ReasonInvalidDateRange
	ReasonNoEvents               = errno.ReasonNoEvents
	ReasonBeforeAnalysisStart    = errno.ReasonBeforeAnalysisStart
	ReasonAmbiguousEventOrder    = errno.ReasonAmbiguousEventOrder
	ReasonInvalidTradeAggregate  = errno.ReasonInvalidTradeAggregate
	ReasonProjectionRows         = errno.ReasonProjectionRows
	ReasonInvalidSparseState     = errno.ReasonInvalidSparseState
	ReasonInvalidCheckpoint      = errno.ReasonInvalidCheckpoint
	ReasonCheckpointSize         = errno.ReasonCheckpointSize
)
