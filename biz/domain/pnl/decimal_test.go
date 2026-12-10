package pnl

import (
	"encoding/json"
	"testing"
)

func number(s string) Decimal {
	d, err := ParseDecimal(s)
	if err != nil {
		panic(err)
	}
	return d
}
func assertAmount(t *testing.T, got *Decimal, want string) {
	t.Helper()
	if want == "null" {
		if got != nil {
			t.Fatalf("want null, got %s", got)
		}
		return
	}
	if got == nil {
		t.Fatalf("want %s, got null", want)
	}
	s, err := got.Format(18)
	if err != nil || s != want {
		t.Fatalf("want %s, got %s (%v)", want, s, err)
	}
}

func TestDecimalInputAndJSON(t *testing.T) {
	for _, bad := range []string{"", " 1", "+1", "01", "1e2", "NaN", "Infinity", ".5", "1.", "100000000000000000000", "-100000000000000000000", "0.0000000000000000001"} {
		t.Run(bad, func(t *testing.T) {
			if _, err := ParseDecimal(bad); err == nil {
				t.Fatal("accepted invalid decimal")
			}
		})
	}
	for _, bad := range []string{"1", "null", "true", "\"1e2\""} {
		var d Decimal
		if err := json.Unmarshal([]byte(bad), &d); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	for _, s := range []string{"1.000", "-0.000", "99999999999999999999.999999999999999999"} {
		d := number(s)
		b, err := json.Marshal(d)
		if err != nil {
			t.Fatal(err)
		}
		var again Decimal
		if err := json.Unmarshal(b, &again); err != nil || d.Cmp(again) != 0 {
			t.Fatalf("round trip %s: %s, %v", s, b, err)
		}
	}
}

func TestDecimalPrecisionHalfEvenAndOwnership(t *testing.T) {
	x := number("5")
	copy := x
	y, err := x.Quo(number("3"))
	if err != nil {
		t.Fatal(err)
	}
	assertAmount(t, amount(y), "1.666666666666666667")
	assertAmount(t, amount(x), "5")
	assertAmount(t, amount(copy), "5")
	if len(y.String()) < 70 {
		t.Fatalf("internal precision was display-rounded: %s", y.String())
	}
	for _, tc := range []struct{ price, want string }{{"1.00000001", "0.5"}, {"1.00000003", "0.50000002"}} {
		product, err := number("0.5").Mul(number(tc.price))
		if err != nil {
			t.Fatal(err)
		}
		got, err := product.Format(8)
		if err != nil || got != tc.want {
			t.Fatalf("HalfEven got %s, want %s, err %v", got, tc.want, err)
		}
	}
	if _, err := x.Quo(Decimal{}); err == nil {
		t.Fatal("division by zero was not trapped")
	}
	large, err := number("99999999999999999999").Mul(number("99999999999999999999"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(large)
	if err != nil || string(b) != "\"9999999999999999999800000000000000000001\"" {
		t.Fatalf("large derived result: %s %v", b, err)
	}
}
