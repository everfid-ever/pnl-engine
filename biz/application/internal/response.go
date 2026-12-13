package internal

import (
	"strconv"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/application/dto/base"

	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
	"github.com/everfid-ever/pnl-engine/biz/domain/portfolio"
)

func ReadMeta(v portfolio.ReadMeta, basis string) *base.Meta {
	m := &base.Meta{DataVersion: strconv.FormatUint(v.DataVersion, 10), RulesVersion: v.RulesVersion, MetricBasis: basis}
	m.RulesDigest = &v.RulesDigest
	m.AllocationPolicy = &v.AllocationPolicy
	return m
}

func UTC(v time.Time) string {
	return v.UTC().Format(time.RFC3339Nano)
}

// Amounts 统一金额的显示规则，并保留首个格式化错误。
// 只在输出边界舍入，禁止把显示值用作金融计算状态。
type Amounts struct{ Err error }

func (m *Amounts) FormatAmount(v pnl.Decimal) string {
	s, err := v.Format(18)
	if m.Err == nil {
		m.Err = err
	}
	return s
}
func (m *Amounts) FormatOptionalAmount(v *pnl.Decimal) *string {
	if v == nil {
		return nil
	}
	s := m.FormatAmount(*v)
	return &s
}
