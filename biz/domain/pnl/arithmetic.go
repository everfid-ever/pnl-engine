package pnl

// arithmetic 在一次计算中收集首个算术错误，调用方返回结果前必须检查 err。
type arithmetic struct{ err error }

func (a *arithmetic) add(x, y Decimal) Decimal {
	if a.err != nil {
		return Decimal{}
	}
	var d Decimal
	d, a.err = x.Add(y)
	return d
}
func (a *arithmetic) sub(x, y Decimal) Decimal {
	if a.err != nil {
		return Decimal{}
	}
	var d Decimal
	d, a.err = x.Sub(y)
	return d
}
func (a *arithmetic) mul(x, y Decimal) Decimal {
	if a.err != nil {
		return Decimal{}
	}
	var d Decimal
	d, a.err = x.Mul(y)
	return d
}
func (a *arithmetic) quo(x, y Decimal) Decimal {
	if a.err != nil {
		return Decimal{}
	}
	var d Decimal
	d, a.err = x.Quo(y)
	return d
}
func (a *arithmetic) nullableSum(x, y *Decimal) *Decimal {
	if x == nil || y == nil {
		return nil
	}
	sum := a.add(*x, *y)
	return &sum
}
