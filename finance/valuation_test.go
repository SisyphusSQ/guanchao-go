package finance_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/equity"
	"github.com/SisyphusSQ/guanchao-go/v2/finance"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

func val(n int64, u model.Unit) model.Value {
	v := model.DecimalFromInt(n)
	out := model.Value{Number: &v, Unit: u}
	if u == model.UnitCurrency || u == model.UnitCent || u == model.UnitTenThousand {
		out.Currency = model.CurrencyCNY
	}
	return out
}

func valuationQuery(day model.Date, metrics ...finance.ValuationMetric) finance.ValuationQuery {
	return finance.ValuationQuery{ValuationKey: finance.ValuationKey{ID: report().ID, Date: day, Currency: model.CurrencyCNY},
		AsOf: instant(string(day) + "T16:00:00+08:00").Time(), Metrics: metrics}
}

func TestValuationSource(t *testing.T) {
	q := valuationQuery("2024-04-18", finance.PE, finance.PB)
	row := finance.ReportedValuation{ValuationKey: q.ValuationKey, Metric: finance.PE, Definition: "原表静态倍数，上一年归母净利润",
		Value: val(11, model.UnitRatio), Version: "v1", Reference: "source-1", Published: exact("2024-04-18T15:05:00+08:00")}
	other := row
	other.Value, other.Version, other.Replaces, other.Published = val(12, model.UnitRatio), "v2", "v1", exact("2024-04-18T17:00:00+08:00")
	source, err := finance.NewValuations("own", []finance.ReportedValuation{other, row, row})
	if err != nil {
		t.Fatal(err)
	}
	*row.Value.Number = model.DecimalFromInt(999)
	c := guanchao.NewClient()
	if err := source.Register(c); err != nil {
		t.Fatal(err)
	}
	out, err := guanchao.Query(context.Background(), c, finance.ValuationEndpoint(), guanchao.Selection{Source: "own", Method: model.MethodCustom}, q)
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, model.ErrNotCovered) || len(out.Records) != 1 || out.Meta.Origin != model.OriginRaw || out.Failures[0].Object != "pb" {
		t.Fatal(out, err)
	}
	wantDecimal(t, out.Records[0].Value.Value.Number, "11")
	q.Metrics = q.Metrics[:1]
	q.AsOf = other.Published.At.Time()
	out, err = source.Lookup(context.Background(), q)
	if err != nil || out.Records[0].Value.Version != "v2" {
		t.Fatal(out, err)
	}
	q.Date = "2024-04-17"
	out, err = source.Lookup(context.Background(), q)
	if !errors.Is(err, model.ErrNotCovered) || len(out.Records) != 0 {
		t.Fatal(out, err)
	}
	row.Value = val(1, model.UnitPercent)
	if _, err = finance.NewValuations("own", []finance.ReportedValuation{row}); !errors.Is(err, model.ErrUnitMismatch) {
		t.Fatal(err)
	}
}

func valuationRows() []finance.Sheet {
	var rows []finance.Sheet
	for i, day := range []model.Date{"2023-03-31", "2023-06-30", "2023-09-30", "2023-12-31"} {
		income := fiscalSheet("2023-01-01", day, "2024-03-20T16:00:00+08:00", finance.ParentProfit, []string{"20000", "40000", "65000", "100000"}[i])
		income.Lines = append(income.Lines, amount(finance.Revenue, []string{"100000", "200000", "400000", "600000"}[i]))
		cash := fiscalSheet("2023-01-01", day, "2024-03-20T16:00:00+08:00", finance.OperatingCash, []string{"30000", "65000", "100000", "150000"}[i])
		rows = append(rows, income, cash)
	}
	balance := fiscalSheet("2023-01-01", "2023-12-31", "2024-03-20T16:00:00+08:00", finance.ParentEquity, "40")
	balance.Lines[0].Unit = model.UnitTenThousand
	return append(rows, balance)
}

func valuationShares(t *testing.T, total int64) *equity.CapitalBook {
	t.Helper()
	count := func(n int64) model.Value { return val(n, model.UnitTenThousandShares) }
	start := equity.CapitalChange{Disclosure: equity.Disclosure{ID: report().ID, PlanID: "start", Version: "v1", Reference: "register", Published: exact("2024-04-10T17:00:00+08:00")},
		Class: equity.AShare, Scope: equity.Unrestricted, Effective: "2024-04-10", Mode: equity.Snapshot, Through: "2024-04-30", Reason: "期初",
		ShareCounts: equity.ShareCounts{Total: count(total), ClassTotal: count(10), Circulating: count(6), Restricted: count(4)}}
	delta := equity.CapitalChange{Disclosure: equity.Disclosure{ID: report().ID, PlanID: "issue", Version: "v1", Reference: "placement", Published: exact("2024-04-17T17:00:00+08:00")},
		Class: equity.AShare, Scope: equity.Unrestricted, Effective: "2024-04-19", Mode: equity.Delta, Reason: "定增",
		ShareCounts: equity.ShareCounts{Total: count(2), ClassTotal: count(2), Circulating: count(0), Restricted: count(2)}}
	b, err := equity.NewCapitalBook("capital", []equity.CapitalChange{delta, start}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func valuationInputs(t *testing.T, day model.Date) finance.PricingInputs {
	t.Helper()
	rows := valuationRows()
	k := rows[8].Filing.Report
	price := val(1200, model.UnitCent)
	base := model.DecimalFromInt(10)
	var plans []equity.Plan
	for i, d := range []model.Date{"2023-04-18", "2023-07-12", "2024-04-02", "2024-04-25"} {
		plans = append(plans, equity.Plan{Disclosure: equity.Disclosure{ID: k.ID, PlanID: "cash-" + string(d), Version: "v1", Reference: "resolution", Published: exact(string(d) + "T09:00:00+08:00")},
			Stage: equity.Implemented, Actions: []equity.Action{{Kind: equity.CashDividend, Dates: equity.Dates{Ex: d}, Base: &base, Tax: equity.Gross, Amount: val([]int64{9, 2, 1, 9}[i], model.UnitCurrency)}}})
	}
	actions, err := equity.NewBook("actions", plans)
	if err != nil {
		t.Fatal(err)
	}
	return finance.PricingInputs{
		Price:   finance.ClosingPrice{ID: k.ID, Date: day, Basis: stock.Unadjusted, Status: stock.Final, Class: equity.AShare, Close: price, Version: "close-1", Reference: "close", Trading: security.NoHalt, Published: exact(string(day) + "T15:01:00+08:00")},
		Capital: valuationShares(t, 10), FloatScope: equity.Unrestricted, Report: k, Statements: newBook(t, rows...), Actions: actions,
		Cash: &finance.DividendCoverage{ID: k.ID, Class: equity.AShare, Dates: model.DateRange{Start: "2023-04-01", End: day}, Published: exact(string(day) + "T15:02:00+08:00"), Reference: "schedule"},
	}
}

func TestRepriceAtChanges(t *testing.T) {
	rows := valuationRows()
	fix := rows[6]
	fix.Filing.Version, fix.Filing.Replaces, fix.Filing.Published = "v2", "v1", exact("2024-04-19T17:00:00+08:00")
	fix.Lines = []finance.Line{amount(finance.ParentProfit, "120000"), amount(finance.Revenue, "600000")}
	book := newBook(t, append(rows, fix)...)
	for _, tc := range []struct {
		day     model.Date
		late    bool
		version string
		want    []string
	}{
		{"2024-04-19", true, "v2", []string{"1440000", "720000", "12", "3.6", "2.4", "9.6", "0.025"}},
		{"2024-04-18", false, "v1", []string{"1200000", "720000", "12", "3", "2", "8", "0.025"}},
		{"2024-04-19", false, "v1", []string{"1440000", "720000", "14.4", "3.6", "2.4", "9.6", "0.025"}},
	} {
		in := valuationInputs(t, tc.day)
		in.Statements = book
		q := valuationQuery(tc.day, finance.MarketCap, finance.FloatCap, finance.PE, finance.PB, finance.PS, finance.PCF, finance.DividendYield)
		if tc.late {
			q.AsOf = fix.Filing.Published.At.Time()
		}
		out, err := finance.Reprice(context.Background(), q, in)
		if err != nil || len(out.Result.Records) != 7 || out.Result.Meta.Origin != model.OriginDerived || len(out.Events) != 2 || out.Close.Source.Unit != model.UnitCent || out.Shares.Evidence[0].Total.Unit != model.UnitTenThousandShares {
			t.Fatal(out, err)
		}
		for i, row := range out.Result.Records {
			e := row.Value
			if e.Metric != q.Metrics[i] || e.Value == nil || e.Formula == "" || e.Issue != "" {
				t.Fatal(e)
			}
			wantDecimal(t, e.Value.Number, tc.want[i])
		}
		terms := out.Result.Records[2].Value.Amount.Inputs
		found := false
		for _, term := range terms {
			if term.Filing.Report == in.Report && term.Filing.Version == tc.version {
				found = true
			}
		}
		if !found {
			t.Fatal("缺少所用利润表版本")
		}
		if _, err := json.Marshal(out); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRepriceRejectsWrongPrice(t *testing.T) {
	q := valuationQuery("2024-04-18", finance.MarketCap, finance.PE)
	fixture := valuationInputs(t, q.Date)
	for _, tc := range []struct {
		name   string
		change func(*finance.ClosingPrice)
		cause  error
	}{
		{"wrong day", func(p *finance.ClosingPrice) { p.Date = "2024-04-17" }, finance.ErrPriceDate},
		{"early", func(p *finance.ClosingPrice) { p.Published = exact("2024-04-17T15:00:00+08:00") }, finance.ErrPriceDate},
		{"later", func(p *finance.ClosingPrice) { p.Published = exact("2024-04-18T16:30:00+08:00") }, model.ErrNotCovered},
		{"date only", func(p *finance.ClosingPrice) { p.Published = model.Publication{Day: q.Date, Zone: "Asia/Shanghai"} }, model.ErrTimeUncertain},
		{"adjusted", func(p *finance.ClosingPrice) { p.Basis = stock.Adjusted }, stock.ErrPriceBasis},
		{"halted", func(p *finance.ClosingPrice) { p.Trading = security.Halted }, finance.ErrUnusableClose},
		{"unconfirmed", func(p *finance.ClosingPrice) { p.Status = stock.Provisional }, finance.ErrUnusableClose},
		{"wrong stock", func(p *finance.ClosingPrice) { p.ID.Code = "000008" }, model.ErrInvalidInstrumentID},
		{"currency", func(p *finance.ClosingPrice) { p.Close.Currency = "USD" }, model.ErrInvalidCurrency},
		{"zero", func(p *finance.ClosingPrice) { p.Close = val(0, model.UnitCurrency) }, finance.ErrUnusableClose},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := fixture
			tc.change(&in.Price)
			out, err := finance.Reprice(context.Background(), q, in)
			if !errors.Is(err, tc.cause) || out.Result.Completeness != model.Failed || out.Close != nil || len(out.Result.Records) > 0 {
				t.Fatal(out, err)
			}
		})
	}
}

func TestRepricePartial(t *testing.T) {
	q := valuationQuery("2024-04-18", finance.MarketCap, finance.PE, finance.PB, finance.PS, finance.PCF)
	in := valuationInputs(t, q.Date)
	rows := valuationRows()
	rows[6].Lines = []finance.Line{amount(finance.ParentProfit, "-55"), amount(finance.Revenue, "0")}
	rows[7].Lines = []finance.Line{amount(finance.OperatingCash, "-1")}
	rows[8].Lines = []finance.Line{amount(finance.ParentEquity, "-1000")}
	in.Statements = newBook(t, rows...)
	out, err := finance.Reprice(context.Background(), q, in)
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, finance.ErrNegativeDenominator) || !errors.Is(err, model.ErrDivisionByZero) || len(out.Result.Records) != 5 {
		t.Fatal(out, err)
	}
	for i, issue := range []string{"loss", "negative_equity", "zero_denominator", "negative_operating_cash"} {
		e := out.Result.Records[i+1].Value
		if e.Issue != issue || e.Value != nil || e.Amount == nil || len(e.Amount.Inputs) == 0 {
			t.Fatal(e)
		}
	}
	in.Statements = newBook(t, rows[2:]...)
	out, err = finance.Reprice(context.Background(), q, in)
	var field *finance.InputError
	if !errors.As(err, &field) || field.Report.Period.End != "2023-03-31" || len(out.Result.Records) != 2 {
		t.Fatal(out, err)
	}
	in.Report.Scope = finance.Parent
	out, err = finance.Reprice(context.Background(), q, in)
	if !errors.Is(err, finance.ErrIncomparable) || len(out.Result.Records) != 1 {
		t.Fatal(out, err)
	}
}

func TestRepriceIndependentInputs(t *testing.T) {
	q := valuationQuery("2024-04-18", finance.MarketCap, finance.FloatCap, finance.DividendYield)
	in := valuationInputs(t, q.Date)
	for _, tc := range []struct {
		total   int64
		cause   error
		records int
	}{
		{11, finance.ErrMultipleClasses, 2},
		{9, equity.ErrShareBalance, 1},
	} {
		in.Capital = valuationShares(t, tc.total)
		out, err := finance.Reprice(context.Background(), q, in)
		if !errors.Is(err, tc.cause) || !errors.Is(err, model.ErrPartial) || len(out.Result.Records) != tc.records {
			t.Fatal(out, err)
		}
		if tc.records == 2 {
			wantDecimal(t, out.Result.Records[0].Value.Value.Number, "720000")
		}
		wantDecimal(t, out.Result.Records[tc.records-1].Value.Value.Number, "0.025")
	}
	in.Capital = valuationShares(t, 10)
	in.Cash.NoCash = true
	out, err := finance.Reprice(context.Background(), q, in)
	if !errors.Is(err, finance.ErrDividendHistory) || len(out.Result.Records) != 2 {
		t.Fatal(out, err)
	}
	in.Actions = nil
	out, err = finance.Reprice(context.Background(), q, in)
	if err != nil || len(out.Result.Records) != 3 {
		t.Fatal(out, err)
	}
	wantDecimal(t, out.Result.Records[2].Value.Value.Number, "0")
	in.Cash.Dates.Start = "2023-04-20"
	out, err = finance.Reprice(context.Background(), q, in)
	if !errors.Is(err, finance.ErrDividendHistory) || out.Window.Start != "2023-04-19" || len(out.Result.Records) != 2 {
		t.Fatal(out, err)
	}
	in.Cash = nil
	out, err = finance.Reprice(context.Background(), q, in)
	if !errors.Is(err, finance.ErrDividendHistory) || len(out.Result.Records) != 2 {
		t.Fatal(out, err)
	}
}

func TestRepriceLeapDayAndTax(t *testing.T) {
	q := valuationQuery("2024-02-29", finance.DividendYield)
	in := valuationInputs(t, q.Date)
	in.Cash.Dates.Start = "2023-03-01"
	out, err := finance.Reprice(context.Background(), q, in)
	if err != nil || out.Window.Start != "2023-03-01" || len(out.Events) != 2 {
		t.Fatal(out, err)
	}
	wantDecimal(t, out.Result.Records[0].Value.Value.Number, "0.09166667")
	e := out.Events[0]
	e.Action.Tax = equity.Net
	in.Actions, err = equity.NewBook("after-tax", []equity.Plan{{Disclosure: e.Disclosure, Stage: equity.Implemented, Actions: []equity.Action{e.Action}}})
	if err != nil {
		t.Fatal(err)
	}
	out, err = finance.Reprice(context.Background(), q, in)
	if !errors.Is(err, finance.ErrIncomparable) || len(out.Result.Records) > 0 || len(out.Events) != 1 {
		t.Fatal(out, err)
	}
}
