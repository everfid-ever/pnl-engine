package service

import (
	"strconv"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/application/dto/base"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
)

func readMeta(v portfolio.ReadMeta, basis string) *base.Meta {
	m := &base.Meta{DataVersion: strconv.FormatUint(v.DataVersion, 10), RulesVersion: v.RulesVersion, MetricBasis: basis}
	m.RulesDigest = &v.RulesDigest
	m.AllocationPolicy = &v.AllocationPolicy
	return m
}

func utc(v time.Time) string {
	return v.UTC().Format(time.RFC3339Nano)
}

// amounts 统一金额的显示规则，并保留首个格式化错误。
// 只在输出边界舍入，禁止把显示值用作金融计算状态。
type amounts struct{ err error }

func (m *amounts) formatAmount(v pnl.Decimal) string {
	s, err := v.Format(18)
	if m.err == nil {
		m.err = err
	}
	return s
}
func (m *amounts) formatOptionalAmount(v *pnl.Decimal) *string {
	if v == nil {
		return nil
	}
	s := m.formatAmount(*v)
	return &s
}
