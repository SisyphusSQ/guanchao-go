package finance_test

import (
	"errors"
	"testing"

	f "github.com/SisyphusSQ/guanchao-go/finance"
	"github.com/SisyphusSQ/guanchao-go/model"
)

func TestBalanceComparison(t *testing.T) {
	a, l, e := amount(f.Assets, "250"), amount(f.Liabilities, "200"), amount(f.Equity, "50")
	for _, line := range []*f.Line{&a, &l, &e} {
		line.Column = f.Comparative
		line.Period = model.DateRange{Start: "2022-12-31", End: "2022-12-31"}
	}
	read := func(lines ...f.Line) (model.Decimal, error) {
		b := newBook(t, sheet(f.BalanceSheet, lines...))
		r, err := b.Statement(t.Context(), f.FilingQuery{Report: report(), Kind: f.BalanceSheet, Latest: true})
		if err != nil {
			t.Fatal(err)
		}
		return r.Records[0].Value.BalanceDifference(f.Comparative)
	}
	if d, err := read(a, l, e); err != nil || d.String() != "0" {
		t.Fatal(d, err)
	}
	if _, err := read(a, l); !errors.Is(err, f.ErrMissingLine) {
		t.Fatal(err)
	}
	e.Raw = ""
	if _, err := read(a, l, e); !errors.Is(err, f.ErrMissingAmount) {
		t.Fatal(err)
	}
	e.Raw = "50"
	e.Period = model.DateRange{Start: "2022-06-30", End: "2022-06-30"}
	if _, err := read(a, l, e); !errors.Is(err, f.ErrIncomparable) {
		t.Fatal(err)
	}
}
