package service

import (
	api "github.com/everfid-ever/pnl-engine/biz/application/dto/analysis"
	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
)

// presentation 集中处理金额精度和问题列表的展示转换。
// 它只影响响应文本，不参与任何金融计算或未知值判定。
type presentation struct{ amounts }

// issues 保留缺价/缺估值原因，让调用方区分“结果为零”和“结果未知”。
func (m *presentation) issues(v []pnl.Issue) []*api.Issue {
	if v == nil {
		return nil
	}
	out := make([]*api.Issue, len(v))
	for i, x := range v {
		out[i] = &api.Issue{
			Asset:  x.Asset,
			At:     utc(x.At),
			Reason: x.Reason,
		}
	}
	return out
}

func (m *presentation) baseMarketValues(v *pnl.BaseMarketValues) *api.BaseMarketValues {
	if v == nil {
		return nil
	}
	return &api.BaseMarketValues{
		BuyValueUsdt:  m.formatOptionalAmount(v.BuyValue),
		SellValueUsdt: m.formatOptionalAmount(v.SellValue),
		Issues:        m.issues(v.Issues),
	}
}
