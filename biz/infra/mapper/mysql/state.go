package mysql

import (
	"encoding/hex"
	"regexp"
	"strings"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
)

func validDigest(s string) bool {
	if len(s) != 64 || s != strings.ToLower(s) {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}
func stateSchema(version uint32, m *manifest) bool {
	if version != 1 && version != 2 {
		return false
	}
	if m.schema == 0 {
		m.schema = version
	}
	return m.schema == version
}

var stateNumber = regexp.MustCompile(`^(0|[1-9][0-9]*)(\.[0-9]*[1-9])?$`)

func exactStateNumbers(values ...string) bool {
	for _, s := range values {
		if len(s) > 1024 || !stateNumber.MatchString(s) {
			return false
		}
	}
	return true
}
func optionalStateNumbers(values ...*string) bool {
	for _, s := range values {
		if s != nil && !exactStateNumbers(*s) {
			return false
		}
	}
	return true
}
func validAssetState(s pnl.AssetState, digest string, m *manifest) bool {
	if !stateSchema(s.SchemaVersion, m) {
		return false
	}
	if s.SchemaVersion == 1 {
		return s.RulesDigest == ""
	}
	return validDigest(digest) && s.RulesDigest == digest && s.Issues != nil &&
		exactStateNumbers(s.Quantity, s.InAmount, s.OutAmount, s.InValue, s.OutValue) && optionalStateNumbers(s.Value, s.MarkPrice)
}
func validTradeState(s pnl.TradeState, digest string, m *manifest) bool {
	if !stateSchema(s.SchemaVersion, m) {
		return false
	}
	if s.SchemaVersion == 1 {
		return s.RulesDigest == "" && s.AllocationPolicy == "" && s.AllocatedFlows == nil
	}
	if !validDigest(digest) || s.RulesDigest != digest || s.AllocationPolicy != pnl.FixedWeightV1 || s.AllocatedFlows == nil || s.Fees == nil || s.BaseValueIssues == nil {
		return false
	}
	f := s.AllocatedFlows
	if !exactStateNumbers(s.BuyQuantity, s.BuyQuoteAmount, s.BuyQuoteValue, s.SellQuantity, s.SellQuoteAmount, s.SellQuoteValue, s.FeeValue, s.PTFeeValue, f.InQuantity, f.InValue, f.OutQuantity, f.OutValue) || !optionalStateNumbers(s.BuyBaseValue, s.SellBaseValue, s.LastPrice) {
		return false
	}
	for _, fee := range s.Fees {
		if !exactStateNumbers(fee) {
			return false
		}
	}
	return true
}
