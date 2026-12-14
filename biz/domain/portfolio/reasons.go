package portfolio

import "github.com/everfid-ever/pnl-engine/types/errno"

// 兼容别名；portfolio 原因码定义以 types/errno 为准。
const (
	ReasonInvalidAccountID            = errno.ReasonInvalidAccountID
	ReasonInvalidAccountName          = errno.ReasonInvalidAccountName
	ReasonInvalidClock                = errno.ReasonInvalidClock
	ReasonRulesOrProjectionNotReady   = errno.ReasonRulesOrProjectionNotReady
	ReasonInvalidSnapshot             = errno.ReasonInvalidSnapshot
	ReasonInvalidPagination           = errno.ReasonInvalidPagination
	ReasonSnapshotVersion             = errno.ReasonSnapshotVersion
	ReasonDuplicateBatchID            = errno.ReasonDuplicateBatchID
	ReasonEmptyBatch                  = errno.ReasonEmptyBatch
	ReasonContentChanged              = errno.ReasonContentChanged
	ReasonNonContiguousRevision       = errno.ReasonNonContiguousRevision
	ReasonVoidWithoutHistory          = errno.ReasonVoidWithoutHistory
	ReasonEventRecords                = errno.ReasonEventRecords
	ReasonPriceRecords                = errno.ReasonPriceRecords
	ReasonDataVersion                 = errno.ReasonDataVersion
	ReasonEvents                      = errno.ReasonEvents
	ReasonPrices                      = errno.ReasonPrices
	ReasonUnsupportedStateSchema      = errno.ReasonUnsupportedStateSchema
	ReasonUnsupportedCheckpointSchema = errno.ReasonUnsupportedCheckpointSchema
	ReasonCheckpointChecksum          = errno.ReasonCheckpointChecksum
	ReasonUnsafeTailEvent             = errno.ReasonUnsafeTailEvent
	ReasonUnsafeTailPrice             = errno.ReasonUnsafeTailPrice
	ReasonRulesVersionReused          = errno.ReasonRulesVersionReused
	ReasonRecoveryUnsupported         = errno.ReasonRecoveryUnsupported
	ReasonRebuildUnsupported          = errno.ReasonRebuildUnsupported
	ReasonReadinessUnsupported        = errno.ReasonReadinessUnsupported
	ReasonMigrationUnsupported        = errno.ReasonMigrationUnsupported
	ReasonMutuallyExclusiveFilters    = errno.ReasonMutuallyExclusiveFilters
	ReasonNoCompleteDays              = errno.ReasonNoCompleteDays
	ReasonStorage                     = errno.ReasonStorage
	ReasonAccount                     = errno.ReasonAccount
	ReasonNameMismatch                = errno.ReasonNameMismatch
	ReasonAccounts                    = errno.ReasonAccounts
	ReasonStorageOrCalculationFailure = errno.ReasonStorageOrCalculationFailure
)
