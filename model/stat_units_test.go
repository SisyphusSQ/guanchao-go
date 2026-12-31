package model_test

import (
	"errors"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"testing"
)

func TestStatisticalUnits(t *testing.T) {
	for _, tc := range []struct {
		raw      string
		from, to model.Unit
		cc       model.Currency
		want     string
	}{
		{"1.25", model.UnitTrillion, model.UnitHundredMillion, "CNY", "12500"},
		{"1.20", model.UnitHundredMillion, model.UnitTenThousand, "USD", "12000"},
		{"2.0456", model.UnitTenThousandPeople, model.UnitPerson, "", "20456"},
	} {
		v, err := model.ParseValue(tc.raw, tc.from, tc.cc)
		if err != nil {
			t.Fatal(err)
		}
		x, err := v.Convert(tc.to, nil)
		if err != nil || x.Normalized.Number.String() != tc.want || x.Normalized.Currency != tc.cc {
			t.Fatal(x, err)
		}
	}
	for _, unit := range []model.Unit{model.UnitIndexPoint, model.UnitPercentagePoint, model.UnitPerson} {
		v, err := model.ParseValue("1.2", unit, "")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = v.Convert(model.UnitPercent, nil); !errors.Is(err, model.ErrUnitMismatch) {
			t.Fatal(err)
		}
	}
}
