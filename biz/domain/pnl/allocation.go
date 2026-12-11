package pnl

import (
	"fmt"
	"math/big"
	"sort"
	"strings"

	"github.com/cockroachdb/apd/v3"
)

type allocation struct {
	quantity Decimal
	value    *Decimal
}

// allocate uses the complete normalized rule set. No query filter is accepted.
func (e *Engine) allocate(asset string, quantity Decimal, value *Decimal) (map[string]allocation, error) {
	rules, ok := e.rules.Assets[asset]
	if !ok || quantity.Sign() < 0 || !quantity.ScaleOK(rules.QuantityScale) {
		return nil, fmt.Errorf("invalid allocation quantity")
	}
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
		result[symbol] = allocation{value: amount(Decimal{})}
	}
	if quantity.Sign() == 0 {
		return result, nil
	}
	// Ordinary exact strings preserve all native units, including values > uint64.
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
	buckets := make([]bucket, 0, len(symbols))
	assigned := new(big.Int)
	for _, symbol := range symbols {
		product := new(big.Int).Mul(units, big.NewInt(weights[symbol]))
		q, rem := new(big.Int), new(big.Int)
		q.QuoRem(product, total, rem)
		assigned.Add(assigned, q)
		buckets = append(buckets, bucket{symbol, q, rem})
	}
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
		d, _, err := apd.NewFromString(b.units.String())
		if err != nil {
			return nil, err
		}
		d.Exponent = -int32(rules.QuantityScale)
		q := decimalValue(d)
		result[b.symbol] = allocation{q, amount(Decimal{})}
		if q.Sign() > 0 {
			nonzero = append(nonzero, b.symbol)
		}
	}
	sort.Strings(nonzero)
	m := new(arithmetic)
	sum := Decimal{}
	for i, symbol := range nonzero {
		a := result[symbol]
		if value == nil {
			a.value = nil
		} else if i == len(nonzero)-1 {
			a.value = amount(m.sub(*value, sum))
		} else {
			a.value = amount(m.quo(m.mul(*value, a.quantity), quantity))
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
