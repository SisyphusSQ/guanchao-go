package model_test

import (
	"encoding/json"
	"errors"
	"math/big"
	"strings"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func decimalSample(t *testing.T, text string) model.Decimal {
	t.Helper()
	value, err := model.ParseDecimal(text)
	if err != nil {
		t.Fatalf("ParseDecimal(%q): %v", text, err)
	}
	return value
}

func TestDecimalRoundTrip(t *testing.T) {
	for _, tc := range []struct {
		input, want string
		scale, sign int
	}{
		{"0", "0", 0, 0},
		{"-00.000", "0.000", 3, 0},
		{"+0012.3400", "12.3400", 4, 1},
		{"-9007199254740993.25", "-9007199254740993.25", 2, -1},
		{"-0.000000000000000001", "-0.000000000000000001", 18, -1},
		{"99999999999999999999.999999999999999999", "99999999999999999999.999999999999999999", 18, 1},
	} {
		t.Run(tc.input, func(t *testing.T) {
			d := decimalSample(t, tc.input)
			if d.String() != tc.want || d.Scale() != tc.scale || d.Sign() != tc.sign {
				t.Fatalf("got %s, scale=%d, sign=%d", d, d.Scale(), d.Sign())
			}
			data, err := json.Marshal(d)
			if err != nil || string(data) != `"`+tc.want+`"` {
				t.Fatalf("encode: %s, %v", data, err)
			}
			var decoded model.Decimal
			if err := json.Unmarshal(data, &decoded); err != nil || decoded != d {
				t.Fatalf("decode: %s, %v", decoded, err)
			}
		})
	}
	var zero model.Decimal
	if zero != decimalSample(t, "0") || zero.Cmp(decimalSample(t, "0.00")) != 0 {
		t.Fatal("default decimal must equal numeric zero")
	}
}

func TestDecimalInputErrors(t *testing.T) {
	for _, input := range []string{"", " ", "-", ".5", "1.", "1.2.3", "1,000", "1e2", "NaN", "2.5%", "1/2"} {
		if _, err := model.ParseDecimal(input); !errors.Is(err, model.ErrInvalidDecimal) {
			t.Errorf("ParseDecimal(%q): %v", input, err)
		}
	}
	for _, input := range []string{strings.Repeat("9", 39), "0.0000000000000000001", strings.Repeat("1", 38) + ".0"} {
		if _, err := model.ParseDecimal(input); !errors.Is(err, model.ErrDecimalOverflow) {
			t.Errorf("ParseDecimal(%q): %v", input, err)
		}
	}
	d := model.DecimalFromInt(7)
	for _, raw := range []string{`null`, `1.00`, `"bad"`} {
		if err := json.Unmarshal([]byte(raw), &d); !errors.Is(err, model.ErrInvalidDecimal) || d.String() != "7" {
			t.Errorf("decode %s: %s, %v", raw, d, err)
		}
	}
}

func TestDecimalArithmetic(t *testing.T) {
	a, b := decimalSample(t, "-12.30"), decimalSample(t, "0.075")
	if sum, err := a.Add(b); err != nil || sum.String() != "-12.225" {
		t.Errorf("sum = %s, %v", sum, err)
	}
	if diff, err := a.Sub(b); err != nil || diff.String() != "-12.375" {
		t.Errorf("difference = %s, %v", diff, err)
	}
	if product, err := a.Mul(b); err != nil || product.String() != "-0.92250" {
		t.Errorf("product = %s, %v", product, err)
	}
	if quotient, err := a.Quo(b, 2, model.RoundExact); err != nil || quotient.String() != "-164.00" {
		t.Errorf("quotient = %s, %v", quotient, err)
	}
	if _, err := a.Quo(decimalSample(t, "-0.00"), 2, model.RoundExact); !errors.Is(err, model.ErrDivisionByZero) {
		t.Errorf("zero denominator: %v", err)
	}
	if _, err := decimalSample(t, strings.Repeat("9", 38)).Add(model.DecimalFromInt(1)); !errors.Is(err, model.ErrDecimalOverflow) {
		t.Errorf("carry beyond 38 digits: %v", err)
	}
	if _, err := decimalSample(t, "0.000000000000000001").Mul(b); !errors.Is(err, model.ErrDecimalOverflow) {
		t.Errorf("product precision: %v", err)
	}
	// 延迟到最后一次舍入。(1 / 3) × 3 应为 1.00，逐步取两位小数会丢失 0.01。
	one := model.DecimalFromInt(1)
	r := one.Rat()
	r.Quo(r, big.NewRat(3, 1)).Mul(r, big.NewRat(3, 1))
	got, err := model.FromRat(r, 2, model.RoundExact)
	if err != nil || got.String() != "1.00" || one.String() != "1" {
		t.Errorf("multi-step result = %s, %v", got, err)
	}
}

func TestDecimalRounding(t *testing.T) {
	for _, tc := range []struct {
		input string
		mode  model.Rounding
		want  string
	}{
		{"1.125", model.RoundHalfEven, "1.12"},
		{"1.135", model.RoundHalfEven, "1.14"},
		{"-1.125", model.RoundHalfEven, "-1.12"},
		{"-1.135", model.RoundHalfEven, "-1.14"},
		{"1.125", model.RoundHalfAway, "1.13"},
		{"-0.005", model.RoundHalfAway, "-0.01"},
		{"-0.004", model.RoundHalfAway, "0.00"},
		{"-1.239", model.RoundTowardZero, "-1.23"},
		{"9.999", model.RoundHalfEven, "10.00"},
		{"2.500", model.RoundExact, "2.50"},
	} {
		got, err := decimalSample(t, tc.input).Round(2, tc.mode)
		if err != nil || got.String() != tc.want {
			t.Errorf("%s mode %d: got %s, %v, want %s", tc.input, tc.mode, got, err, tc.want)
		}
	}
	third := big.NewRat(1, 3)
	if _, err := model.FromRat(third, 2, model.RoundExact); !errors.Is(err, model.ErrInexact) {
		t.Errorf("inexact division: %v", err)
	}
	if _, err := model.FromRat(third, 19, model.RoundHalfAway); !errors.Is(err, model.ErrDecimalOverflow) {
		t.Errorf("unexpected scale: %v", err)
	}
	if _, err := model.FromRat(third, 2, model.Rounding(99)); !errors.Is(err, model.ErrInvalidRounding) {
		t.Errorf("unknown rounding mode: %v", err)
	}
	if third.RatString() != "1/3" {
		t.Errorf("caller input changed: %v", third)
	}
}
