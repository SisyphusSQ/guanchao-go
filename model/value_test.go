package model_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func TestUnitConversion(t *testing.T) {
	lot := func(unit model.Unit, n int64) *model.QuantitySpec {
		return &model.QuantitySpec{Per: model.UnitLot, Unit: unit, Multiplier: model.DecimalFromInt(n)}
	}
	contract := &model.QuantitySpec{
		Per: model.UnitContract, Unit: model.UnitFundShare, Multiplier: model.DecimalFromInt(10234),
	}
	// 期望值手算给出，不能从待测的换算函数或同一套十进制运算生成。
	for _, tc := range []struct {
		raw      string
		from, to model.Unit
		currency model.Currency
		spec     *model.QuantitySpec
		want     string
	}{
		{"1.23456", model.UnitThousand, model.UnitCurrency, model.CurrencyCNY, nil, "1234.56"},
		{"1.2300", model.UnitTenThousand, model.UnitCurrency, model.CurrencyCNY, nil, "12300"},
		{"1230", model.UnitCent, model.UnitCurrency, model.CurrencyCNY, nil, "12.30"},
		{"-123456.70", model.UnitCurrency, model.UnitTenThousand, model.CurrencyHKD, nil, "-12.345670"},
		{"9007199254740993.25", model.UnitCurrency, model.UnitTenThousand, model.CurrencyUSD, nil, "900719925474.099325"},
		{"2.5%", model.UnitPercent, model.UnitRatio, "", nil, "0.025"},
		{"2.5%", model.UnitPercent, model.UnitBasisPoint, "", nil, "250"},
		{"-25", model.UnitBasisPoint, model.UnitRatio, "", nil, "-0.0025"},
		{"13020.9496", model.UnitTenThousandShares, model.UnitShare, "", nil, "130209496"},
		{"-25", model.UnitShare, model.UnitTenThousandShares, "", nil, "-0.0025"},
		{"2", model.UnitLot, model.UnitShare, "", lot(model.UnitShare, 100), "200"},
		{"2", model.UnitLot, model.UnitShare, "", lot(model.UnitShare, 200), "400"},
		{"1.25", model.UnitLot, model.UnitFundShare, "", lot(model.UnitFundShare, 1000), "1250"},
		{"-2", model.UnitLot, model.UnitPiece, "", lot(model.UnitPiece, 10), "-20"},
		{"2", model.UnitContract, model.UnitFundShare, "", contract, "20468"},
	} {
		t.Run(fmt.Sprintf("%s_%s_to_%s", tc.raw, tc.from, tc.to), func(t *testing.T) {
			v, err := model.ParseValue(tc.raw, tc.from, tc.currency)
			if err != nil {
				t.Fatal(err)
			}
			c, err := v.Convert(tc.to, tc.spec)
			if err != nil {
				t.Fatal(err)
			}
			got := c.Normalized
			if got.Unit != tc.to || got.Currency != tc.currency || got.Number == nil || got.Number.String() != tc.want {
				t.Fatalf("got %+v, want %s %s", got, tc.want, tc.to)
			}
			if !reflect.DeepEqual(c.Source, v) || !reflect.DeepEqual(c.Spec, tc.spec) {
				t.Fatalf("lost source or specification: %+v", c)
			}
			back, err := got.Convert(tc.from, tc.spec)
			if err != nil || back.Normalized.Number == nil || back.Normalized.Number.Cmp(*v.Number) != 0 {
				t.Fatalf("reverse conversion: %+v, %v", back, err)
			}
			data, err := json.Marshal(c)
			if err != nil {
				t.Fatal(err)
			}
			var restored model.Conversion
			if err := json.Unmarshal(data, &restored); err != nil || !reflect.DeepEqual(restored, c) {
				t.Fatalf("conversion JSON: %s, %v", data, err)
			}
		})
	}
}

func TestTenThousandSharesIsOnlyAShareScale(t *testing.T) {
	shares, err := model.ParseValue("1", model.UnitTenThousandShares, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, unit := range []model.Unit{model.UnitTenThousand, model.UnitFundShare, model.UnitLot, model.UnitContract} {
		spec := &model.QuantitySpec{Per: unit, Unit: shares.Unit, Multiplier: model.DecimalFromInt(2)}
		if _, err := shares.Convert(unit, spec); !errors.Is(err, model.ErrUnitMismatch) {
			t.Fatalf("万股误转 %s: %v", unit, err)
		}
	}
}

func TestMissingValueAndZero(t *testing.T) {
	for _, tc := range []struct {
		raw     string
		missing model.MissingKind
	}{
		{"0.00", ""},
		{"  ", model.MissingEmpty},
		{"--", model.MissingPlaceholder},
	} {
		v, err := model.ParseValue(tc.raw, model.UnitPercent, "", "--")
		if err != nil {
			t.Fatal(err)
		}
		data, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		var got model.Value
		if err := json.Unmarshal(data, &got); err != nil || got.Missing != tc.missing {
			t.Fatalf("decode %s: %+v, %v", data, got, err)
		}
		c, err := got.Convert(model.UnitRatio, nil)
		if err != nil {
			t.Fatal(err)
		}
		if tc.missing == "" {
			if got.Number == nil || got.Number.String() != "0.00" || c.Normalized.Number == nil || c.Normalized.Number.Sign() != 0 {
				t.Fatalf("lost numeric zero: %s", data)
			}
		} else if got.Number != nil || c.Normalized.Number != nil || c.Normalized.Missing != tc.missing {
			t.Fatalf("missing value became a number: %s", data)
		}
	}
	var v model.Value
	if err := json.Unmarshal([]byte(`{"number":"0","unit":"share","missing":"empty"}`), &v); !errors.Is(err, model.ErrInvalidValue) {
		t.Fatalf("contradictory missing state: %v", err)
	}
}

func TestInvalidValueAndMissingConversionEvidence(t *testing.T) {
	for _, tc := range []struct {
		raw      string
		unit     model.Unit
		currency model.Currency
		want     error
	}{
		{"1", "", "", model.ErrInvalidUnit},
		{"2.5%", model.UnitRatio, "", model.ErrInvalidDecimal},
		{"--", model.UnitShare, "", model.ErrInvalidDecimal},
		{"1", model.UnitCurrency, "", model.ErrInvalidCurrency},
		{"1", model.UnitCurrency, "cny", model.ErrInvalidCurrency},
		{"1", model.UnitLot, "CNY", model.ErrInvalidCurrency},
	} {
		if _, err := model.ParseValue(tc.raw, tc.unit, tc.currency); !errors.Is(err, tc.want) {
			t.Errorf("ParseValue(%q, %q, %q): %v", tc.raw, tc.unit, tc.currency, err)
		}
	}
	v, err := model.ParseValue("1", model.UnitShare, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, spec := range []*model.QuantitySpec{nil, {Per: model.UnitLot, Unit: model.UnitShare, Multiplier: model.DecimalFromInt(-1)}} {
		if _, err := v.Convert(model.UnitLot, spec); !errors.Is(err, model.ErrMissingMultiplier) {
			t.Errorf("without positive multiplier: %v", err)
		}
	}
	spec := &model.QuantitySpec{Per: model.UnitLot, Unit: model.UnitShare, Multiplier: model.DecimalFromInt(3)}
	if _, err := v.Convert(model.UnitLot, spec); !errors.Is(err, model.ErrInexact) {
		t.Errorf("1/3 lot: %v", err)
	}
	for _, unit := range []model.Unit{model.UnitCurrency, model.UnitFundShare} {
		if _, err := v.Convert(unit, spec); !errors.Is(err, model.ErrUnitMismatch) {
			t.Errorf("unrelated target %s: %v", unit, err)
		}
	}
}

func TestSameUnitConversionPreservesSource(t *testing.T) {
	input := model.DecimalFromInt(7)
	v := model.Value{Number: &input, Unit: model.UnitShare}
	c, err := v.Convert(model.UnitShare, nil)
	if err != nil {
		t.Fatal(err)
	}
	input = model.DecimalFromInt(8)
	if c.Normalized.Number.String() != "7" {
		t.Fatal("reusing the input changed the normalized number")
	}
	*c.Normalized.Number = model.DecimalFromInt(9)
	if c.Source.Number.String() != "7" || input.String() != "8" {
		t.Fatal("editing the normalized number changed the source or input")
	}
}

func TestFundSharesDistinctFromStock(t *testing.T) {
	v, err := model.ParseValue("1.234567", model.UnitTenThousandFundShares, "")
	if err != nil {
		t.Fatal(err)
	}
	x, err := v.Convert(model.UnitFundShare, nil)
	if err != nil || x.Normalized.Number.String() != "12345.67" {
		t.Fatal(err)
	}
	again, err := x.Normalized.Convert(model.UnitTenThousandFundShares, nil)
	if err != nil || again.Normalized.Number.String() != "1.234567" {
		t.Fatal(err)
	}
	for _, raw := range []model.Value{v, x.Normalized} {
		for _, unit := range []model.Unit{model.UnitShare, model.UnitTenThousandShares} {
			if _, err = raw.Convert(unit, nil); !errors.Is(err, model.ErrUnitMismatch) {
				t.Fatal("份与股混用", err)
			}
		}
	}
}

func TestExternalConversionEvidence(t *testing.T) {
	value := func(raw string, unit model.Unit, currency model.Currency) model.Value {
		t.Helper()
		v, err := model.ParseValue(raw, unit, currency, "--")
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	lots := value("2.50", model.UnitLot, "")
	shares := value("500", model.UnitShare, "")
	spec := &model.QuantitySpec{Per: model.UnitLot, Unit: model.UnitShare, Multiplier: model.DecimalFromInt(200)}
	cents := value("1230", model.UnitCent, "CNY")
	missing := value("--", model.UnitCurrency, "CNY")
	for _, tc := range []struct {
		name            string
		raw, normalized model.Value
		spec            *model.QuantitySpec
		err             error
	}{
		{"明示股手规格", lots, shares, spec, nil},
		{"缺倍率", lots, shares, nil, model.ErrMissingMultiplier},
		{"错误倍率", lots, value("250", model.UnitShare, ""), spec, model.ErrInvalidValue},
		{"尾零不同", cents, value("12.300", model.UnitCurrency, "CNY"), nil, nil},
		{"不自动换汇", cents, value("12.30", model.UnitCurrency, "USD"), nil, model.ErrUnitMismatch},
		{"不使用额外倍率", cents, value("12.30", model.UnitCurrency, "CNY"), spec, model.ErrUnitMismatch},
		{"真实零", value("0", model.UnitCent, "CNY"), value("0.00", model.UnitCurrency, "CNY"), nil, nil},
		{"缺数补零", missing, value("0", model.UnitCurrency, "CNY"), nil, model.ErrInvalidValue},
		{"改变缺数原因", missing, value("", model.UnitCurrency, "CNY"), nil, model.ErrInvalidValue},
		{"保留占位符", missing, value("--", model.UnitCent, "CNY"), nil, nil},
		{"未知来源单位", model.Value{Number: shares.Number, Unit: "unknown"}, shares, nil, model.ErrInvalidUnit},
	} {
		data := model.Conversion{Source: tc.raw, Normalized: tc.normalized, Spec: tc.spec}
		if err := data.Validate(); !errors.Is(err, tc.err) {
			t.Errorf("%s: %v", tc.name, err)
		}
	}
}
