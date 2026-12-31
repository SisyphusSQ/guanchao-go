package finance_test

import (
	"errors"
	"testing"

	f "github.com/SisyphusSQ/guanchao-go/v2/finance"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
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

func TestComparativeCashPeriods(t *testing.T) {
	var lines []f.Line
	period := model.DateRange{Start: "2022-01-01", End: "2022-12-31"}
	for i, a := range []f.Account{f.OperatingCash, f.InvestingCash, f.FinancingCash, f.ExchangeEffect, f.NetCashChange, f.OpeningCash, f.ClosingCash} {
		l := amount(a, []string{"100", "-80", "-25", "0", "-5", "40", "35"}[i])
		l.Column = f.Comparative
		l.Period = period
		switch a.Nature() {
		case f.Opening:
			l.Period.End = period.Start
		case f.Closing:
			l.Period.Start = period.End
		}
		lines = append(lines, l)
	}
	read := func() f.Statement {
		b := newBook(t, sheet(f.CashFlowStatement, lines...))
		r, err := b.Statement(t.Context(), f.FilingQuery{Report: report(), Kind: f.CashFlowStatement, Latest: true})
		if err != nil {
			t.Fatal(err)
		}
		return r.Records[0].Value
	}
	st := read()
	if d, err := st.CashFlowDifference(f.Comparative); err != nil || d.Sign() != 0 {
		t.Fatal(d, err)
	}
	if d, err := st.CashBalanceDifference(f.Comparative); err != nil || d.Sign() != 0 {
		t.Fatal(d, err)
	}
	lines[1].Period.Start = "2022-04-01"
	lines[5].Period = model.DateRange{Start: "2021-12-31", End: "2021-12-31"}
	st = read()
	if _, err := st.CashFlowDifference(f.Comparative); !errors.Is(err, f.ErrIncomparable) {
		t.Fatal(err)
	}
	if _, err := st.CashBalanceDifference(f.Comparative); !errors.Is(err, f.ErrIncomparable) {
		t.Fatal(err)
	}
}
