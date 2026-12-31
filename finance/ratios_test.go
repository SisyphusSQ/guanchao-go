package finance_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/finance"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func ratioQuery(indicators ...finance.Indicator) finance.RatioQuery {
	return finance.RatioQuery{Report: report(), AsOf: instant("2024-04-17T09:30:00+08:00").Time(), Indicators: indicators,
		Capital: &finance.CapitalBasis{Report: report(), Version: "v1", Published: exact("2024-04-16T18:00:00+08:00"), Reference: "sample-weights",
			OrdinaryProfit: unit("-0.0036", model.UnitTenThousand), WeightedShares: unit("300", model.UnitShare), WeightedEquity: unit("750", model.UnitCurrency)}}
}

func TestRatioInputs(t *testing.T) {
	start := amount(finance.ParentEquity, "600")
	start.Column = finance.Comparative
	start.Period = model.DateRange{Start: "2023-12-31", End: "2023-12-31"}
	b := newBook(t,
		sheet(finance.IncomeStatement, amount(finance.Revenue, "1000"), amount(finance.Cost, "700"), amount(finance.NetProfit, "-50"), amount(finance.ParentProfit, "-40")),
		sheet(finance.BalanceSheet, amount(finance.Assets, "2000"), amount(finance.Liabilities, "1200"), amount(finance.ParentEquity, "800"), start),
		sheet(finance.CashFlowStatement, amount(finance.OperatingCash, "125")))
	c := guanchao.NewClient()
	if err := b.RegisterRatios(c); err != nil {
		t.Fatal(err)
	}
	sel := guanchao.Selection{Source: "my-reports", Method: model.MethodCompute}
	q := ratioQuery(finance.GrossMargin, finance.NetMargin, finance.DebtRatio, finance.CashMargin, finance.MeanROE, finance.WeightedROE, finance.BasicEPS)
	r, err := guanchao.Query(context.Background(), c, finance.RatioEndpoint(), sel, q)
	if err != nil || r.Meta.Origin != model.OriginDerived || len(r.Records) != 7 {
		t.Fatal(err)
	}
	for i, want := range []string{"0.3", "-0.05", "0.6", "0.125", "-0.05714286", "-0.048", "-0.12"} {
		x := r.Records[i].Value
		if x.Indicator != q.Indicators[i] || x.Formula == "" || x.Value == nil || x.Issue != "" {
			t.Fatal(i, x)
		}
		wantDecimal(t, x.Value.Number, want)
		if x.Indicator == finance.BasicEPS {
			if x.Indicator.Per() != model.UnitShare || x.Value.Currency != "CNY" || x.Value.Unit != model.UnitCurrency {
				t.Fatal(x.Value)
			}
		} else if x.Value.Unit != model.UnitRatio || x.Value.Currency != "" {
			t.Fatal(x.Value)
		}
	}
	gross, net, mean, weighted, eps := r.Records[0].Value, r.Records[1].Value, r.Records[4].Value, r.Records[5].Value, r.Records[6].Value
	if len(mean.Inputs) != 3 || mean.Inputs[2].Item.Period != start.Period || eps.IncomeFiling.Version != "v1" || eps.Capital.WeightedEquity != nil || weighted.Capital.WeightedShares != nil {
		t.Fatal("证据未按用途分开")
	}
	wantDecimal(t, mean.Numerator, "-80")
	wantDecimal(t, mean.Denominator, "1400")
	*q.Capital.WeightedShares.Number = model.DecimalFromInt(3)
	*weighted.Capital.OrdinaryProfit.Number = model.DecimalFromInt(1)
	*gross.Inputs[0].Item.Amount.Normalized.Number = model.DecimalFromInt(9)
	wantDecimal(t, net.Inputs[1].Item.Amount.Normalized.Number, "1000")
	wantDecimal(t, eps.Capital.WeightedShares.Number, "300")
	wantDecimal(t, eps.Capital.OrdinaryProfit.Number, "-0.0036")
	if _, err := json.Marshal(r); err != nil {
		t.Fatal(err)
	}
}

func TestRatioFailureEvidence(t *testing.T) {
	b := newBook(t,
		sheet(finance.IncomeStatement, amount(finance.Revenue, "0"), amount(finance.Cost, "700"), amount(finance.NetProfit, "-50"), amount(finance.ParentProfit, "-40")),
		sheet(finance.BalanceSheet, amount(finance.ParentEquity, "800")),
		sheet(finance.CashFlowStatement, amount(finance.OperatingCash, "125")))
	q := ratioQuery(finance.GrossMargin, finance.CashToProfit, finance.MeanROE, finance.WeightedROE, finance.BasicEPS, finance.DilutedEPS)
	q.Capital.WeightedEquity = unit("", model.UnitCurrency)
	r, err := b.Ratios(context.Background(), q)
	if !errors.Is(err, model.ErrPartial) || len(r.Failures) != 5 || len(r.Records) != 5 {
		t.Fatal(err, r.Failures)
	}
	for _, want := range []error{model.ErrDivisionByZero, finance.ErrNegativeDenominator, finance.ErrMissingLine, finance.ErrMissingBasis, model.ErrUnsupported} {
		if !errors.Is(err, want) {
			t.Fatal(want, err)
		}
	}
	for _, rec := range r.Records[:4] {
		if rec.Value.Value != nil || rec.Value.Issue == "" {
			t.Fatal(rec.Value)
		}
	}
	wantDecimal(t, r.Records[0].Value.Denominator, "0")
	wantDecimal(t, r.Records[1].Value.Denominator, "-50")
	if len(r.Records[2].Value.Inputs) != 2 || r.Records[3].Value.Capital.WeightedEquity.Missing != model.MissingEmpty {
		t.Fatal("漏掉原始依据")
	}
	wantDecimal(t, r.Records[4].Value.Value.Number, "-0.12")
}

func TestRatioTimeAndScope(t *testing.T) {
	inc := sheet(finance.IncomeStatement, amount(finance.Revenue, "400"), amount(finance.NetProfit, "200"))
	cash := sheet(finance.CashFlowStatement, amount(finance.OperatingCash, "125"))
	cash.Filing.Version = "v2"
	b := newBook(t, inc, cash)
	q := ratioQuery(finance.BasicEPS, finance.CashMargin, finance.NetMargin)
	q.AsOf = instant("2024-04-16T17:59:59+08:00").Time()
	r, err := b.Ratios(context.Background(), q)
	if !errors.Is(err, finance.ErrMissingBasis) || !errors.Is(err, finance.ErrFilingConflict) || len(r.Records) != 3 || r.Records[0].Value.Capital != nil {
		t.Fatal(err)
	}
	wantDecimal(t, r.Records[2].Value.Value.Number, "0.5")
	ctx := context.Background()
	for _, tt := range []struct {
		edit func(*finance.CapitalBasis)
		want error
	}{
		{func(x *finance.CapitalBasis) { x.Version = "v2" }, finance.ErrFilingConflict},
		{func(x *finance.CapitalBasis) { x.Report.Scope = finance.Parent }, finance.ErrIncomparable},
		{func(x *finance.CapitalBasis) { x.OrdinaryProfit.Currency = "USD" }, model.ErrInvalidCurrency},
		{func(x *finance.CapitalBasis) {
			x.Published = model.Publication{Day: "2024-04-17", Zone: "Asia/Shanghai"}
		}, model.ErrTimeUncertain},
		{func(x *finance.CapitalBasis) { x.WeightedShares = unit("15", model.UnitLot) }, model.ErrMissingMultiplier},
	} {
		q := ratioQuery(finance.BasicEPS)
		tt.edit(q.Capital)
		r, err := b.Ratios(ctx, q)
		if !errors.Is(err, tt.want) || len(r.Records) != 1 || r.Records[0].Value.Value != nil {
			t.Fatal(err, tt.want)
		}
		if errors.Is(err, model.ErrMissingMultiplier) {
			v := r.Records[0].Value.Capital.WeightedShares
			if v == nil || v.Unit != model.UnitLot {
				t.Fatal("计量依据丢失")
			}
			wantDecimal(t, v.Number, "15")
		}
	}
	conflict := sheet(finance.IncomeStatement, amount(finance.Revenue, "70"))
	if _, err := newBook(t, inc, conflict).Ratios(ctx, ratioQuery(finance.BasicEPS)); !errors.Is(err, finance.ErrFilingConflict) {
		t.Fatal("同版财务依据冲突", err)
	}
}

func TestPositiveCashAndEarlierBalance(t *testing.T) {
	start := amount(finance.ParentEquity, "600")
	start.Column = finance.Comparative
	start.Period = model.DateRange{Start: "2023-03-31", End: "2023-03-31"}
	b := newBook(t, sheet(finance.IncomeStatement, amount(finance.NetProfit, "200"), amount(finance.ParentProfit, "180")),
		sheet(finance.CashFlowStatement, amount(finance.OperatingCash, "125")),
		sheet(finance.BalanceSheet, amount(finance.ParentEquity, "800"), start))
	r, err := b.Ratios(context.Background(), ratioQuery(finance.CashToProfit, finance.MeanROE))
	if !errors.Is(err, finance.ErrIncomparable) || len(r.Records) != 2 || r.Records[1].Value.Value != nil {
		t.Fatal(err)
	}
	wantDecimal(t, r.Records[0].Value.Value.Number, "0.625")
}
