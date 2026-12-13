package pnl

import (
	"fmt"
	"math/big"
	"sort"
	"strings"
)

type allocation struct {
	quantity Decimal
	value    *Decimal
}

// allocate 把一份资产数量按固定权重拆到多个币对，并同步分配估值。
// 数量以整数最小单位计算并严格守恒；估值尾差由最后一个非零桶承接。
// 它始终使用完整的规范化权重集合，不接收查询筛选条件。
func (e *Engine) allocate(asset string, quantity Decimal, value *Decimal) (map[string]allocation, error) {
	// 数量和精度必须满足资产规则，否则无法无歧义地换算成最小单位。
	rules, ok := e.rules.Assets[asset]
	if !ok || quantity.Sign() < 0 || !quantity.ScaleOK(rules.QuantityScale) {
		return nil, fmt.Errorf("invalid allocation quantity")
	}
	// 权重集合由规范化规则保证覆盖该资产的全部币对；排序保证结果确定。
	weights := e.rules.TradeAllocation.WeightsByBase[asset]
	symbols := make([]string, 0, len(weights))
	total := new(big.Int)
	for symbol, weight := range weights {
		symbols = append(symbols, symbol)
		total.Add(total, big.NewInt(weight))
	}
	sort.Strings(symbols)
	result := make(map[string]allocation, len(symbols))
	if len(symbols) == 0 {
		return result, nil
	}
	for _, symbol := range symbols {
		result[symbol] = allocation{value: new(Decimal)}
	}
	// 零数量仍返回全零桶，保持币对集合完整，避免调用方区分“无分配”和“全零”。
	if quantity.Sign() == 0 {
		return result, nil
	}
	// 按资产精度把数量转换为整数最小单位；使用大整数，避免超出 uint64 后丢失单位。
	parts := strings.Split(quantity.String(), ".")
	digits := parts[0]
	fraction := ""
	if len(parts) == 2 {
		fraction = parts[1]
	}
	digits += fraction + strings.Repeat("0", int(rules.QuantityScale)-len(fraction))
	units, ok := new(big.Int).SetString(digits, 10)
	if !ok {
		return nil, fmt.Errorf("invalid allocation units")
	}
	type bucket struct {
		symbol           string
		units, remainder *big.Int
	}
	// 按权重做整数除法：先记录每个桶的商和余数，余数稍后按规则补回最小单位。
	buckets := make([]bucket, 0, len(symbols))
	assigned := new(big.Int)
	for _, symbol := range symbols {
		product := new(big.Int).Mul(units, big.NewInt(weights[symbol]))
		q, rem := new(big.Int), new(big.Int)
		q.QuoRem(product, total, rem)
		assigned.Add(assigned, q)
		buckets = append(buckets, bucket{symbol, q, rem})
	}
	// 先向下取整，再按余数从大到小补最小单位；余数相同按币对名排序，
	// 保证数量严格守恒，且结果不受映射遍历顺序影响。
	sort.Slice(buckets, func(i, j int) bool {
		if c := buckets[i].remainder.Cmp(buckets[j].remainder); c != 0 {
			return c > 0
		}
		return buckets[i].symbol < buckets[j].symbol
	})
	left := new(big.Int).Sub(units, assigned)
	if !left.IsInt64() || left.Sign() < 0 || left.Int64() >= int64(len(symbols)) {
		return nil, fmt.Errorf("invalid allocation remainder")
	}
	for i := int64(0); i < left.Int64(); i++ {
		if weights[buckets[i].symbol] == 0 {
			return nil, fmt.Errorf("zero-weight allocation remainder")
		}
		buckets[i].units.Add(buckets[i].units, big.NewInt(1))
	}
	nonzero := []string{}
	for _, b := range buckets {
		q, err := FromUnits(b.units, rules.QuantityScale)
		if err != nil {
			return nil, err
		}
		result[b.symbol] = allocation{q, new(Decimal)}
		if q.Sign() > 0 {
			nonzero = append(nonzero, b.symbol)
		}
	}
	// 价值按实际分到的数量计算；按币对名排序后，由最后一个非零桶承接尾差。
	// 未知估值只传给实际分到数量的桶，零数量桶仍为零，避免扩大缺价影响。
	sort.Strings(nonzero)
	m := new(arithmetic)
	sum := Decimal{}
	for i, symbol := range nonzero {
		a := result[symbol]
		if value == nil {
			a.value = nil
		} else if i == len(nonzero)-1 {
			residualValue := m.sub(*value, sum)
			a.value = &residualValue
		} else {
			allocatedValue := m.quo(m.mul(*value, a.quantity), quantity)
			a.value = &allocatedValue
		}
		if a.value != nil {
			if a.value.Sign() < 0 {
				return nil, fmt.Errorf("negative allocation residual")
			}
			sum = m.add(sum, *a.value)
		}
		result[symbol] = a
	}
	if m.err != nil {
		return nil, m.err
	}
	if value != nil && sum.Cmp(*value) != 0 {
		return nil, fmt.Errorf("allocation value is not conserved")
	}
	return result, nil
}
