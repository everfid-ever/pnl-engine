package mysql

import (
	"encoding/hex"
	"regexp"
	"strings"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
	"github.com/everfid-ever/pnl-engine/types/enum"
)

func validDigest(s string) bool {
	if len(s) != 64 || s != strings.ToLower(s) {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}
func stateSchema(version uint32, m *manifest) bool {
	if version != 2 {
		return false
	}
	if m.schema == 0 {
		m.schema = version
	}
	return m.schema == version
}

var stateNumber = regexp.MustCompile(`^(0|[1-9][0-9]*)(\.[0-9]*[1-9])?$`)

// exactStateNumbers 只接受规范十进制文本：无指数、无前导零、无多余的尾零。
// 非规范表示视为存储损坏，避免同一数值出现多种持久化身份。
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

// validAssetState 校验资产派生状态的模式版本、规则摘要、问题列表和数值文本，
// 防止把不同规则或非法精度写入同一投影。
func validAssetState(s pnl.AssetState, digest string, m *manifest) bool {
	if !stateSchema(s.SchemaVersion, m) {
		return false
	}
	return validDigest(digest) && s.RulesDigest == digest && s.Issues != nil &&
		exactStateNumbers(s.Quantity, s.InAmount, s.OutAmount, s.InValue, s.OutValue) && optionalStateNumbers(s.Value, s.MarkPrice)
}

// validTradeState 额外要求固定权重分配策略和非空的分币种费用/分配流，
// 因为多 quote 计算必须在持久化状态中保留完整分配结果。
func validTradeState(s pnl.TradeState, digest string, m *manifest) bool {
	if !stateSchema(s.SchemaVersion, m) {
		return false
	}
	if !validDigest(digest) || s.RulesDigest != digest || s.AllocationPolicy != enum.FixedWeightV1 || s.AllocatedFlows == nil || s.Fees == nil || s.BaseValueIssues == nil {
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
