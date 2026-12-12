package service

import (
	"time"

	api "github.com/everfid-ever/pnl-engine/biz/application/dto/analysis"
	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
)

// presentation applies shared display rules while Services assemble generated DTOs.
// Rounding happens only here; no display value is used as calculation state.
type presentation struct{ err error }

func (m *presentation) amount(v pnl.Decimal) string {
	s, err := v.Format(18)
	if m.err == nil {
		m.err = err
	}
	return s
}
func (m *presentation) optionalAmount(v *pnl.Decimal) *string {
	if v == nil {
		return nil
	}
	s := m.amount(*v)
	return &s
}
func utc(v time.Time) string         { return v.UTC().Format(time.RFC3339Nano) }
func stringPointer(v string) *string { return &v }
func (m *presentation) fees(v map[string]pnl.Decimal) map[string]string {
	if v == nil {
		return nil
	}
	out := make(map[string]string, len(v))
	for k, x := range v {
		out[k] = m.amount(x)
	}
	return out
}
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
		BuyValueUsdt:  m.optionalAmount(v.BuyValue),
		SellValueUsdt: m.optionalAmount(v.SellValue),
		Issues:        m.issues(v.Issues),
	}
}
