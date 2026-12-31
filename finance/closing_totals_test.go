package finance_test

import (
	"errors"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2/equity"
	"github.com/SisyphusSQ/guanchao-go/v2/finance"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

func datedTotals(t *testing.T) finance.PricingInputs {
	t.Helper()
	in := valuationInputs(t, "2024-04-18")
	in.Capital, in.FloatScope = nil, ""
	in.Totals = &finance.ClosingTotals{
		ID: in.Price.ID, Date: in.Price.Date, Class: in.Price.Class,
		Total: val(10, model.UnitTenThousandShares), ClassTotal: val(100000, model.UnitShare),
		Reference: "register-18", Version: "v1", Published: exact("2024-04-18T15:55:00+08:00"),
	}
	return in
}

func TestRepriceTotalsWithoutFloat(t *testing.T) {
	in := datedTotals(t)
	q := valuationQuery(in.Price.Date, finance.FloatCap, finance.MarketCap, finance.PE, finance.PB)
	out, err := finance.Reprice(t.Context(), q, in)
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, model.ErrNotCovered) || len(out.Result.Records) != 3 || len(out.Result.Failures) != 1 || out.Shares != nil || out.Totals == nil {
		t.Fatal(out, err)
	}
	for i, want := range []string{"1200000", "12", "3"} {
		e := out.Result.Records[i].Value
		if e.Metric != q.Metrics[i+1] || e.Value == nil {
			t.Fatal(e)
		}
		wantDecimal(t, e.Value.Number, want)
	}
	// 调用方复用原输入后，证据仍保留原单位、原数和披露时点。
	*in.Totals.Total.Number = model.DecimalFromInt(500)
	*in.Totals.Published.At = instant("2025-01-01T00:00:00Z")
	if out.Totals.Total.Unit != model.UnitTenThousandShares || !out.Totals.Published.SameEvidence(exact("2024-04-18T15:55:00+08:00")) {
		t.Fatal(out.Totals)
	}
	wantDecimal(t, out.Totals.Total.Number, "10")
}

func TestRepriceTotalProof(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*finance.PricingInputs)
		cause  error
	}{
		{"two_sources", func(in *finance.PricingInputs) {
			in.Capital = valuationShares(t, 10)
			in.FloatScope = equity.Unrestricted
		}, model.ErrInvalidRequest},
		{"wrong_stock", func(in *finance.PricingInputs) { in.Totals.ID.Code = "000008" }, model.ErrInvalidInstrumentID},
		{"prior_day", func(in *finance.PricingInputs) { in.Totals.Date = "2024-04-17" }, finance.ErrIncomparable},
		{"other_class", func(in *finance.PricingInputs) { in.Totals.Class = equity.BShare }, finance.ErrIncomparable},
		{"multiple_classes", func(in *finance.PricingInputs) { in.Totals.Total = val(12, model.UnitTenThousandShares) }, finance.ErrMultipleClasses},
		{"class_gt_total", func(in *finance.PricingInputs) { in.Totals.Total = val(9, model.UnitTenThousandShares) }, equity.ErrShareBalance},
		{"unknown_class", func(in *finance.PricingInputs) {
			in.Totals.ClassTotal = model.Value{Unit: model.UnitShare, Missing: model.MissingEmpty}
		}, model.ErrNotCovered},
		{"fraction", func(in *finance.PricingInputs) {
			in.Totals.Total, _ = model.ParseValue("10.00001", model.UnitTenThousandShares, "")
		}, model.ErrInexact},
		{"unpublished", func(in *finance.PricingInputs) { in.Totals.Published = exact("2024-04-18T17:00:00+08:00") }, model.ErrNotCovered},
		{"day_precision", func(in *finance.PricingInputs) {
			in.Totals.Published = model.Publication{Day: in.Price.Date, Zone: "Asia/Shanghai"}
		}, model.ErrTimeUncertain},
		{"planned", func(in *finance.PricingInputs) { in.Totals.Published = exact("2024-04-17T17:00:00+08:00") }, finance.ErrIncomparable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := datedTotals(t)
			tc.change(&in)
			q := valuationQuery(in.Price.Date, finance.MarketCap, finance.DividendYield)
			out, err := finance.Reprice(t.Context(), q, in)
			if !errors.Is(err, tc.cause) || !errors.Is(err, model.ErrPartial) || len(out.Result.Records) != 1 || out.Result.Records[0].Value.Metric != finance.DividendYield {
				t.Fatal(out, err)
			}
		})
	}
}

func TestRepriceTotalsRequireFinalPrice(t *testing.T) {
	in := datedTotals(t)
	in.Price.Status = stock.Provisional
	out, err := finance.Reprice(t.Context(), valuationQuery(in.Price.Date, finance.MarketCap), in)
	if !errors.Is(err, finance.ErrUnusableClose) || len(out.Result.Records) > 0 {
		t.Fatal(out, err)
	}
}
