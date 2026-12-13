package pnl

import (
	"encoding/json"
	"fmt"
	"math/big"
	"regexp"
	"strings"

	"github.com/cockroachdb/apd/v3"
)

// Decimal 是不可变数值，零值表示零，不向调用方暴露可变的 apd 对象。
type Decimal struct {
	value *apd.Decimal
}

var decimalSyntax = regexp.MustCompile(`^-?(0|[1-9][0-9]*)(\.[0-9]+)?$`)

func decimalContext() apd.Context {
	return apd.Context{Precision: 80, MaxExponent: 100000, MinExponent: -100000,
		Traps: apd.DefaultTraps, Rounding: apd.RoundHalfEven}
}

// ParseDecimal 解析业务输入；任意精度的内部状态使用专用解析入口。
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

// One 返回精确的乘法单位值。
func One() Decimal { return decimalValue(apd.New(1, 0)) }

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

// String 返回完整内部精度；显示和 JSON 仅在输出时舍入。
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
	// 整数部分较长时增加显示运算精度，避免影响小数输出；内部状态不参与舍入。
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

// ParseState 只接受规范化的完整精度状态字符串。
// 业务输入和显示 JSON 继续使用最多 18 位小数的解析规则。
func ParseState(s string) (Decimal, error) {
	if len(s) == 0 || len(s) > 1024 || !decimalSyntax.MatchString(s) {
		return Decimal{}, fmt.Errorf("invalid state decimal")
	}
	d, _, err := apd.NewFromString(s)
	if err != nil || d.Form != apd.Finite {
		return Decimal{}, fmt.Errorf("invalid state decimal")
	}
	value := decimalValue(d)
	if value.String() != s || value.raw().NumDigits() > 80 {
		return Decimal{}, fmt.Errorf("noncanonical state decimal")
	}
	return value, nil
}

// FromUnits 从按精度缩放的整数恢复精确数量。
func FromUnits(units *big.Int, scale uint32) (Decimal, error) {
	d, _, err := apd.NewFromString(units.String())
	if err != nil {
		return Decimal{}, err
	}
	d.Exponent = -int32(scale)
	return decimalValue(d), nil
}
