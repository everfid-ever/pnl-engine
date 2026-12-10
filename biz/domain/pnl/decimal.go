package pnl

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/cockroachdb/apd/v3"
)

// Decimal is immutable. Its zero value is zero; no mutable apd value escapes.
type Decimal struct{ value *apd.Decimal }

var decimalSyntax = regexp.MustCompile(`^-?(0|[1-9][0-9]*)(\.[0-9]+)?$`)

func decimalContext() apd.Context {
	return apd.Context{Precision: 80, MaxExponent: 100000, MinExponent: -100000,
		Traps: apd.DefaultTraps, Rounding: apd.RoundHalfEven}
}

// ParseDecimal accepts business inputs, not arbitrary precision state strings.
func ParseDecimal(s string) (Decimal, error) {
	if len(s) > 40 || !decimalSyntax.MatchString(s) {
		return Decimal{}, fmt.Errorf("invalid ordinary decimal %q", s)
	}
	if dot := strings.IndexByte(s, '.'); dot >= 0 && len(s)-dot-1 > 18 {
		return Decimal{}, fmt.Errorf("decimal exceeds 18 fractional digits")
	}
	d, _, err := apd.NewFromString(s)
	if err != nil {
		return Decimal{}, err
	}
	limit := apd.New(1, 20)
	if new(apd.Decimal).Abs(d).Cmp(limit) >= 0 {
		return Decimal{}, fmt.Errorf("decimal magnitude must be below 10^20")
	}
	return decimalValue(d), nil
}

func decimalValue(d *apd.Decimal) Decimal {
	if d.IsZero() {
		return Decimal{}
	}
	copy := new(apd.Decimal)
	copy.Reduce(d)
	return Decimal{value: copy}
}

func (d Decimal) raw() *apd.Decimal {
	if d.value == nil {
		return apd.New(0, 0)
	}
	return d.value
}

// String returns full internal precision. Display and JSON round only at output.
func (d Decimal) String() string            { return d.raw().Text('f') }
func (d Decimal) Sign() int                 { return d.raw().Sign() }
func (d Decimal) Cmp(other Decimal) int     { return d.raw().Cmp(other.raw()) }
func (d Decimal) ScaleOK(scale uint32) bool { return d.raw().Exponent >= -int32(scale) }

func (d Decimal) Add(other Decimal) (Decimal, error) {
	c := decimalContext()
	out := new(apd.Decimal)
	_, err := c.Add(out, d.raw(), other.raw())
	if err != nil {
		return Decimal{}, err
	}
	return decimalValue(out), nil
}
func (d Decimal) Sub(other Decimal) (Decimal, error) {
	c := decimalContext()
	out := new(apd.Decimal)
	_, err := c.Sub(out, d.raw(), other.raw())
	if err != nil {
		return Decimal{}, err
	}
	return decimalValue(out), nil
}
func (d Decimal) Mul(other Decimal) (Decimal, error) {
	c := decimalContext()
	out := new(apd.Decimal)
	_, err := c.Mul(out, d.raw(), other.raw())
	if err != nil {
		return Decimal{}, err
	}
	return decimalValue(out), nil
}
func (d Decimal) Quo(other Decimal) (Decimal, error) {
	c := decimalContext()
	out := new(apd.Decimal)
	_, err := c.Quo(out, d.raw(), other.raw())
	if err != nil {
		return Decimal{}, err
	}
	return decimalValue(out), nil
}

func (d Decimal) Format(scale uint32) (string, error) {
	if scale > 18 {
		return "", fmt.Errorf("display scale exceeds 18")
	}
	c := decimalContext()
	// Large integer parts need extra display precision, without rounding state.
	needed := d.raw().NumDigits() + int64(d.raw().Exponent) + int64(scale) + 2
	if needed > int64(c.Precision) {
		c.Precision = uint32(needed)
	}
	out := new(apd.Decimal)
	if _, err := c.Quantize(out, d.raw(), -int32(scale)); err != nil {
		return "", err
	}
	return decimalValue(out).String(), nil
}

func (d Decimal) MarshalJSON() ([]byte, error) {
	s, err := d.Format(18)
	if err != nil {
		return nil, err
	}
	return json.Marshal(s)
}
func (d *Decimal) UnmarshalJSON(b []byte) error {
	var s string
	if string(b) == "null" {
		return fmt.Errorf("decimal cannot be null")
	}
	if err := json.Unmarshal(b, &s); err != nil {
		return fmt.Errorf("decimal must be a string: %w", err)
	}
	v, err := ParseDecimal(s)
	if err != nil {
		return err
	}
	*d = v
	return nil
}

// arithmetic accumulates errors within one calculation. Every caller checks err.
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
func amount(d Decimal) *Decimal { return &d }
func one() Decimal              { return decimalValue(apd.New(1, 0)) }
func (a *arithmetic) nullableSum(x, y *Decimal) *Decimal {
	if x == nil || y == nil {
		return nil
	}
	return amount(a.add(*x, *y))
}
