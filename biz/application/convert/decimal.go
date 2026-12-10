package convert

import (
	"github.com/everfid-ever/pnl-engine/biz/application/dto"
	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
)

type mapper struct{ err error }

func (m *mapper) amount(v pnl.Decimal) dto.Decimal {
	s, err := v.Format(18)
	if m.err == nil {
		m.err = err
	}
	return dto.Decimal(s)
}

func (m *mapper) parse(v dto.Decimal) pnl.Decimal {
	d, err := pnl.ParseDecimal(string(v))
	if m.err == nil {
		m.err = err
	}
	return d
}
