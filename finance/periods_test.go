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

func fiscalSheet(start, end model.Date, published string, a finance.Account, raw string) finance.Sheet {
	f := edition("v1", "", published)
	f.Report.Period = model.DateRange{Start: start, End: end}
	f.Kind = a.Kind()
	f.Reference = "doc-" + string(end)
	return finance.Sheet{Filing: f, Lines: []finance.Line{amount(a, raw)}}
}

func periodsFixture() []finance.Sheet {
	rows := []finance.Sheet{
		fiscalSheet("2023-01-01", "2023-03-31", "2023-04-08T18:00:00+08:00", finance.Revenue, "100"),
		fiscalSheet("2023-01-01", "2023-06-30", "2023-08-08T18:00:00+08:00", finance.Revenue, "300"),
		fiscalSheet("2023-01-01", "2023-09-30", "2023-10-08T18:00:00+08:00", finance.Revenue, "0.0600"),
		fiscalSheet("2023-01-01", "2023-12-31", "2024-03-08T18:00:00+08:00", finance.Revenue, "1000"),
		fiscalSheet("2024-01-01", "2024-03-31", "2024-04-08T18:00:00+08:00", finance.Revenue, "160"),
		fiscalSheet("2024-01-01", "2024-06-30", "2024-08-08T18:00:00+08:00", finance.Revenue, "400"),
	}
	rows[2].Lines[0].Unit = model.UnitTenThousand
	return rows
}

func wantDecimal(t *testing.T, got *model.Decimal, want string) {
	t.Helper()
	n, err := model.ParseDecimal(want)
	if err != nil || got == nil || got.Cmp(n) != 0 {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestCrossYearPeriods(t *testing.T) {
	rows := periodsFixture()
	b := newBook(t, rows...)
	c := guanchao.NewClient()
	if err := b.RegisterPeriods(c); err != nil {
		t.Fatal(err)
	}
	sel := guanchao.Selection{Source: "my-reports", Method: model.MethodCompute}
	q := finance.PeriodQuery{Account: finance.Revenue, AsOf: instant("2024-08-09T10:00:00+08:00").Time(), Metrics: []finance.PeriodMetric{finance.Quarter, finance.YearToDate}}
	ctx := context.Background()
	for i, s := range rows {
		q.Report = s.Filing.Report
		r, err := guanchao.Query(ctx, c, finance.PeriodEndpoint(), sel, q)
		if err != nil || len(r.Records) != 2 {
			t.Fatal(i, err)
		}
		wantDecimal(t, &r.Records[0].Value.Current.Number, []string{"100", "200", "300", "400", "160", "240"}[i])
		wantDecimal(t, &r.Records[1].Value.Current.Number, []string{"100", "300", "600", "1000", "160", "400"}[i])
	}
	q.Metrics = []finance.PeriodMetric{finance.TTM, finance.QoQ, finance.YoY, finance.YTDYoY}
	r, err := guanchao.Query(ctx, c, finance.PeriodEndpoint(), sel, q)
	if err != nil || len(r.Records) != 4 {
		t.Fatal(err)
	}
	if _, err := json.Marshal(r); err != nil {
		t.Fatal(err)
	}
	sum := r.Records[0].Value.Current
	wantDecimal(t, &sum.Number, "1100")
	if sum.Period != (model.DateRange{Start: "2023-07-01", End: "2024-06-30"}) || sum.Currency != "CNY" {
		t.Fatal("滑动区间")
	}
	// 仅依赖返回的每一个原始项目和符号即可验证金额。
	total := model.DecimalFromInt(0)
	for _, term := range sum.Inputs {
		if term.Filing.Version != "v1" || term.Filing.Reference == "" || term.Item.Source.Raw == "" {
			t.Fatal("丢失出处")
		}
		n := *term.Item.Amount.Normalized.Number
		switch term.Sign {
		case 1:
			total, err = total.Add(n)
		case -1:
			total, err = total.Sub(n)
		default:
			t.Fatal("无效运算符")
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	wantDecimal(t, &total, "1100")
	for i, rate := range []string{"0.50", "0.20", "0.33333333"} {
		m := r.Records[i+1].Value
		wantDecimal(t, m.Rate, rate)
		if m.RateRounding != model.RoundHalfEven || m.RateScale != 8 || m.Base == nil || m.RateFormula == "" {
			t.Fatal("不能回溯变化率口径")
		}
	}
	q.Report = rows[4].Filing.Report
	q.Metrics = []finance.PeriodMetric{finance.QoQ}
	r, err = b.Periods(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	wantDecimal(t, r.Records[0].Value.Rate, "-0.6")
}

func TestDirectQuarterAndMissingInputs(t *testing.T) {
	rows := periodsFixture()
	last := rows[5]
	direct := amount(finance.Revenue, "240")
	direct.Column = finance.SingleQuarter
	direct.Period = model.DateRange{Start: "2024-04-01", End: "2024-06-30"}
	last.Lines = []finance.Line{direct}
	q := finance.PeriodQuery{Report: last.Filing.Report, Account: finance.Revenue, AsOf: instant("2024-09-01T00:00:00Z").Time(), Metrics: []finance.PeriodMetric{finance.Quarter, finance.YearToDate, finance.TTM}}
	ctx := context.Background()
	r, err := newBook(t, rows[4], last).Periods(ctx, q)
	var input *finance.InputError
	if !errors.Is(err, model.ErrPartial) || !errors.As(err, &input) || input.Report.Period.End != "2023-09-30" || len(r.Records) != 2 {
		t.Fatalf("断档 %v", err)
	}
	if r.Records[0].Value.Current.Inputs[0].Item.Source.Column != finance.SingleQuarter {
		t.Fatal("未取已披露单季")
	}
	wantDecimal(t, &r.Records[1].Value.Current.Number, "400")
	for _, change := range []func(*finance.ReportKey){
		func(k *finance.ReportKey) { k.Scope = finance.Parent },
		func(k *finance.ReportKey) { k.Standard = "other" },
		func(k *finance.ReportKey) { k.Currency = "HKD" },
	} {
		mismatch := rows[4]
		change(&mismatch.Filing.Report)
		data, err := newBook(t, mismatch, rows[5]).Periods(ctx, q)
		if !errors.Is(err, model.ErrNotCovered) || len(data.Records) != 1 || data.Records[0].Value.Metric != finance.YearToDate {
			t.Fatal("季度跨口径混用")
		}
	}
	last.Lines[0].Period.Start = "2024-03-01"
	q.Metrics = []finance.PeriodMetric{finance.Quarter}
	if _, err := newBook(t, last).Periods(ctx, q); !errors.Is(err, finance.ErrIncomparable) {
		t.Fatal(err)
	}
	last.Lines[0].Period.Start = "2024-04-01"
	last.Lines[0].Raw = ""
	if _, err := newBook(t, last).Periods(ctx, q); !errors.As(err, &input) || input.Absence != finance.Blank {
		t.Fatal(err)
	}
}

func TestChangeWithoutUsableBase(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		base, difference string
		cause            error
	}{{"0", "-4", model.ErrDivisionByZero}, {"-8", "4", finance.ErrNegativeBase}} {
		first := fiscalSheet("2023-07-01", "2023-09-30", "2023-10-09T18:00:00Z", finance.NetProfit, tc.base)
		second := fiscalSheet("2024-07-01", "2024-09-30", "2024-10-09T18:00:00Z", finance.NetProfit, "-4")
		q := finance.PeriodQuery{Report: second.Filing.Report, Account: finance.NetProfit, AsOf: instant("2024-10-10T00:00:00Z").Time(), Metrics: []finance.PeriodMetric{finance.YoY, finance.QoQ}}
		r, err := newBook(t, first, second).Periods(ctx, q)
		if !errors.Is(err, tc.cause) || !errors.Is(err, model.ErrNotCovered) || len(r.Failures) != 2 || len(r.Records) != 2 {
			t.Fatal(err)
		}
		m := r.Records[0].Value
		wantDecimal(t, m.Change, tc.difference)
		if m.Rate != nil || m.Issue == "" || r.Records[1].Value.Base != nil || r.Records[1].Value.Rate != nil {
			t.Fatal("增长率误报")
		}
	}
}

func TestBalanceAndFiscalBoundary(t *testing.T) {
	first := fiscalSheet("2023-07-01", "2024-03-31", "2024-05-10T16:00:00Z", finance.Assets, "100")
	last := fiscalSheet("2023-07-01", "2024-06-30", "2024-08-10T16:00:00Z", finance.Assets, "150")
	b := newBook(t, first, last)
	ctx := context.Background()
	q := finance.PeriodQuery{Report: last.Filing.Report, Account: finance.Assets, AsOf: instant("2024-09-01T00:00:00Z").Time(), Metrics: []finance.PeriodMetric{finance.Reported, finance.TTM, finance.YearToDate, finance.QoQ}}
	r, err := b.Periods(ctx, q)
	if !errors.Is(err, finance.ErrNonAdditive) || len(r.Failures) != 2 || len(r.Records) != 2 {
		t.Fatal(err)
	}
	wantDecimal(t, &r.Records[0].Value.Current.Number, "150")
	wantDecimal(t, r.Records[1].Value.Rate, "0.5")
	q.Report.Period.Start = "2023-07-02"
	if _, err := b.Periods(ctx, q); !errors.Is(err, finance.ErrIncomparable) {
		t.Fatal(err)
	}
}

func TestRestatementAtCutoff(t *testing.T) {
	rows := periodsFixture()
	correction := fiscalSheet("2024-01-01", "2024-03-31", "2024-09-03T18:00:00+08:00", finance.Revenue, "180")
	correction.Filing.Version, correction.Filing.Replaces, correction.Filing.Reference = "v2", "v1", "correction"
	ctx := context.Background()
	before := newBook(t, rows...)
	after := newBook(t, append(rows, correction)...)
	q := finance.PeriodQuery{Report: rows[5].Filing.Report, Account: finance.Revenue, Metrics: []finance.PeriodMetric{finance.Quarter, finance.TTM}}
	for _, tc := range []struct {
		book                    *finance.Book
		stamp, quarter, version string
	}{
		{before, "2024-09-03T17:59:59+08:00", "240", "v1"},
		{after, "2024-09-03T18:00:00+08:00", "220", "v2"},
		{after, "2024-09-03T17:59:59+08:00", "240", "v1"},
	} {
		q.AsOf = instant(tc.stamp).Time()
		r, err := tc.book.Periods(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		wantDecimal(t, &r.Records[0].Value.Current.Number, tc.quarter)
		if r.Records[0].Value.Current.Inputs[1].Filing.Version != tc.version {
			t.Fatal("误用未来披露")
		}
		wantDecimal(t, &r.Records[1].Value.Current.Number, "1100")
	}
}

func TestBlankColumnsWithIndependentEvidence(t *testing.T) {
	rows := periodsFixture()
	ctx := context.Background()
	q := finance.PeriodQuery{Report: rows[5].Filing.Report, Account: finance.Revenue, AsOf: instant("2024-09-01T00:00:00Z").Time(), Metrics: []finance.PeriodMetric{finance.Quarter, finance.YearToDate}}
	single := amount(finance.Revenue, "")
	single.Column = finance.SingleQuarter
	single.Period = model.DateRange{Start: "2024-04-01", End: "2024-06-30"}
	last := rows[5]
	last.Lines = append(last.Lines, single)
	r, err := newBook(t, rows[4], last).Periods(ctx, q)
	if err != nil || len(r.Records) != 2 {
		t.Fatal(err)
	}
	v := r.Records[0].Value.Current
	if len(v.Gaps) != 1 || v.Gaps[0].Item.Source.Absence != finance.Blank || v.Gaps[0].Item.Amount != nil {
		t.Fatal("没有保留空白单季列")
	}
	wantDecimal(t, &v.Number, "240")
	*v.Inputs[0].Item.Amount.Normalized.Number = model.DecimalFromInt(1)
	wantDecimal(t, r.Records[1].Value.Current.Inputs[0].Item.Amount.Normalized.Number, "400")

	last.Lines[0].Raw, last.Lines[0].Absence = "未披露", finance.Undisclosed
	last.Lines[1].Raw = "240"
	q.Metrics = append(q.Metrics, finance.Reported)
	r, err = newBook(t, rows[4], last).Periods(ctx, q)
	if !errors.Is(err, finance.ErrMissingAmount) || len(r.Records) != 2 || len(r.Failures) != 1 {
		t.Fatal(err)
	}
	v = r.Records[1].Value.Current
	if len(v.Gaps) != 1 || v.Gaps[0].Item.Source.Absence != finance.Undisclosed || len(v.Inputs) != 2 {
		t.Fatal("未披露和可推导混淆")
	}
	wantDecimal(t, &v.Number, "400")
	last.Lines[0].Raw, last.Lines[0].Absence = "—", finance.NotApplicable
	r, err = newBook(t, rows[4], last).Periods(ctx, q)
	if !errors.Is(err, finance.ErrMissingAmount) || len(r.Records) != 1 || r.Records[0].Value.Metric != finance.Quarter {
		t.Fatal("不适用的项目被填入结果")
	}
}
