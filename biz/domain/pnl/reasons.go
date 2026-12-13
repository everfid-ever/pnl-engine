package pnl

// pnl.Error 的稳定原因码。portfolio、mapper 等上层用这些常量做分类，
// 避免在多个包重复字符串；这里不依赖通用 HTTP 错误包，保持金融内核纯净。
const (
	ReasonInputConflict          = "INPUT_CONFLICT"
	ReasonRevisionConflict       = "REVISION_CONFLICT"
	ReasonUnsupportedAsset       = "UNSUPPORTED_ASSET"
	ReasonUnsupportedSymbol      = "UNSUPPORTED_SYMBOL"
	ReasonPrecisionExceeded      = "PRECISION_EXCEEDED"
	ReasonInvalidEvent           = "INVALID_EVENT"
	ReasonInvalidOpening         = "INVALID_OPENING"
	ReasonInvalidBasis           = "INVALID_BASIS"
	ReasonInvalidQuoteAmount     = "INVALID_QUOTE_AMOUNT"
	ReasonInvalidFee             = "INVALID_FEE"
	ReasonInsufficientBalance    = "INSUFFICIENT_BALANCE"
	ReasonMissingHistoricalPrice = "MISSING_HISTORICAL_PRICE"
	ReasonInvalidPrice           = "INVALID_PRICE"
	ReasonInvalidAt              = "INVALID_AT"
	ReasonInvalidDateRange       = "INVALID_DATE_RANGE"
	ReasonNoEvents               = "NO_EVENTS"
	ReasonBeforeAnalysisStart    = "BEFORE_ANALYSIS_START"
	ReasonAmbiguousEventOrder    = "AMBIGUOUS_EVENT_ORDER"
	ReasonInvalidTradeAggregate  = "INVALID_TRADE_AGGREGATE"
	ReasonProjectionRows         = "PROJECTION_ROWS"
	ReasonInvalidSparseState     = "INVALID_SPARSE_STATE"
	ReasonInvalidCheckpoint      = "INVALID_CHECKPOINT"
	ReasonCheckpointSize         = "CHECKPOINT_SIZE"
)
