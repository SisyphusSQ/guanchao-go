package quantsonar_test

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/content"
	f "github.com/SisyphusSQ/guanchao-go/v2/finance"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	qs "github.com/SisyphusSQ/guanchao-go/v2/quantsonar"
)

func reportClient(t *testing.T, p qs.Product, path, typ, body string) *gc.Client {
	t.Helper()
	cfg := qs.Config{Products: []qs.Product{p}, Token: gc.NewTokenSource(gc.AccessToken{Value: secret}, nil)}
	cfg.Transport = transport(func(r *http.Request) (*http.Response, error) {
		q := r.URL.Query()
		if r.URL.Path != "/v1/financials/"+path || q.Get("symbol") != "600000.SH" || q.Get("period") != "20251231" || q.Get("report_type") != typ || r.Header.Get("X-API-Key") != secret {
			t.Fatal("报表查询范围错误")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	c, err := qs.NewClient(cfg, gc.WithEnvironment(gc.Server|gc.Scheduled))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func reportEdition(kind f.Kind, scope f.Scope) f.Edition {
	return f.Edition{Report: f.ReportKey{ID: requested.ID, Period: model.DateRange{Start: "2025-01-01", End: "2025-12-31"}, Scope: scope, Currency: "CNY", Standard: "CAS"}, Issuer: "issuer", Stage: f.Formal, Tables: []f.Kind{kind},
		Notice: content.Origin{ID: content.ID{Namespace: "sample", Value: "annual", Version: "first"}, Publisher: "issuer", Published: model.Publication{Day: "2026-03-27", Zone: "Asia/Shanghai"}}}
}
func TestBalanceReport(t *testing.T) {
	const row = `{"symbol":"600000.SH","end_date":"20251231","f_ann_date":"20260327","ann_date":"20260325","comp_type":"2","report_type":1,"update_flag":"1","total_assets":1.2e3,"total_liab":500,"total_hldr_eqy_inc_min_int":700.01,"total_hldr_eqy_exc_min_int":680,"money_cap":0,"minority_int":null}`
	c := reportClient(t, qs.BalanceSheets, "balance-sheet", "1", "["+row+","+strings.Replace(row, "20251231", "20241231", 1)+","+strings.Replace(row, `"report_type":1`, `"report_type":"6"`, 1)+","+strings.Replace(row, `"total_assets"`, `"total_assets":10,"total_assets"`, 1)+"]")
	q := qs.ReportQuery{ID: requested.ID, PeriodEnd: "2025-12-31", Scope: f.Consolidated}
	r, err := gc.Query(t.Context(), c, qs.BalanceSheetEndpoint(), selection, q)
	if !errors.Is(err, model.ErrPartial) || len(r.Failures) != 3 || len(r.Records) != 1 || r.Meta.Collected == nil {
		t.Fatal(r, err)
	}
	v := r.Records[0].Value
	if v.Announced != "2026-03-25" || v.Actual != "2026-03-27" || v.CompanyType != "2" || v.Updated != "1" {
		t.Fatal(v)
	}
	e := reportEdition(f.BalanceSheet, f.Consolidated)
	s, err := v.ConfirmedSheet(e, model.UnitThousand)
	if err != nil {
		t.Fatal(err)
	}
	book, err := f.NewBook("sample", []f.Sheet{s})
	if err != nil {
		t.Fatal(err)
	}
	out, err := book.Statement(t.Context(), f.FilingQuery{Report: e.Report, Kind: f.BalanceSheet, Latest: true})
	if err != nil || len(out.Records) != 1 {
		t.Fatal(out, err)
	}
	st := out.Records[0].Value
	diff, err := st.BalanceDifference(f.Current)
	if err != nil || diff.String() != "-10" {
		t.Fatal(diff, err)
	}
	zero, err := st.Find(f.Cash, f.Current)
	if err != nil || zero.Amount == nil || zero.Amount.Normalized.Number.String() != "0" {
		t.Fatal(zero, err)
	}
	missing, err := st.Find(f.MinorityEquity, f.Current)
	if err != nil || missing.Amount != nil || missing.Source.Absence != f.Blank {
		t.Fatal(missing, err)
	}
	if _, err := v.ConfirmedSheet(e, ""); !errors.Is(err, model.ErrInvalidUnit) {
		t.Fatal(err)
	}
	e.Report.Scope = f.Parent
	if _, err := v.ConfirmedSheet(e, model.UnitCurrency); !errors.Is(err, f.ErrIncomparable) {
		t.Fatal(err)
	}
	e.Report.Scope = f.Consolidated
	e.Notice.Published.Day = "2026-03-25"
	if _, err := v.ConfirmedSheet(e, model.UnitCurrency); !errors.Is(err, f.ErrIncomparable) {
		t.Fatal(err)
	}
	v.Actual = "2025-12-30"
	e.Notice.Published.Day = v.Actual
	if _, err := v.ConfirmedSheet(e, model.UnitCurrency); !errors.Is(err, f.ErrIncomparable) {
		t.Fatal("期末前不能接受正式报告", err)
	}
	v.Actual = ""
	if _, err := v.ConfirmedSheet(e, model.UnitCurrency); !errors.Is(err, model.ErrTimeUncertain) {
		t.Fatal(err)
	}
}

func TestParentBalanceVersions(t *testing.T) {
	const row = `{"symbol":"600000.SH","end_date":"20251231","report_type":"6","total_hldr_eqy_exc_min_int":18,"total_assets":19,"f_ann_date":"20260327"}`
	c := reportClient(t, qs.BalanceSheets, "balance-sheet", "6", "["+row+","+strings.Replace(row, "20260327", "20260402", 1)+"]")
	r, err := gc.Query(t.Context(), c, qs.BalanceSheetEndpoint(), selection, qs.ReportQuery{ID: requested.ID, PeriodEnd: "2025-12-31", Scope: f.Parent})
	if err != nil || len(r.Records) != 2 {
		t.Fatal(r, err)
	}
	s, err := r.Records[0].Value.ConfirmedSheet(reportEdition(f.BalanceSheet, f.Parent), model.UnitCurrency)
	if err != nil || len(s.Lines) != 1 || s.Lines[0].Account != f.Assets {
		t.Fatal(s, err)
	}
}

func TestIncomePeriodAndScope(t *testing.T) {
	const row = `{"symbol":"600000.SH","end_date":"20251231","f_ann_date":"20260327","report_type":"1","total_revenue":250,"revenue":220,"operate_profit":12,"n_income":-2,"n_income_attr_p":-2.5,"basic_eps":-0.03}`
	c := reportClient(t, qs.IncomeStatements, "income", "1", "["+row+"]")
	q := qs.ReportQuery{ID: requested.ID, PeriodEnd: "2025-12-31", Scope: f.Consolidated}
	r, err := gc.Query(t.Context(), c, qs.IncomeStatementEndpoint(), selection, q)
	if err != nil || len(r.Records) != 1 {
		t.Fatal(r, err)
	}
	v := r.Records[0].Value
	if len(v.Fields) != 6 {
		t.Fatal(v)
	}
	e := reportEdition(f.IncomeStatement, f.Consolidated)
	s, err := v.ConfirmedSheet(e, model.UnitCurrency)
	if err != nil || len(s.Lines) != 5 {
		t.Fatal(s, err)
	}
	from := s
	from.Filing.Report.Period.End = "2025-09-30"
	from.Filing.Published.Day = "2025-10-30"
	from.Filing.Version = "Q3"
	from.Lines = []f.Line{{Column: f.Current, Label: f.Revenue.Label(), Raw: "200", Currency: "CNY", Unit: model.UnitCurrency}}
	query := func(prior f.Sheet) (model.Result[f.PeriodMeasure], error) {
		b, err := f.NewBook("sample", []f.Sheet{s, prior})
		if err != nil {
			t.Fatal(err)
		}
		stmt, err := b.Statement(t.Context(), f.FilingQuery{Report: e.Report, Kind: f.IncomeStatement, Latest: true})
		if err != nil {
			t.Fatal(err)
		}
		for a, want := range map[f.Account]string{f.TotalRevenue: "250", f.Revenue: "220", f.OperatingProfit: "12", f.NetProfit: "-2", f.ParentProfit: "-2.5"} {
			it, err := stmt.Records[0].Value.Find(a, f.Current)
			if err != nil || it.Amount.Normalized.Number.String() != want {
				t.Fatal(it, err)
			}
		}
		return b.Periods(t.Context(), f.PeriodQuery{Report: e.Report, AsOf: time.Date(2026, 3, 28, 0, 0, 0, 0, time.UTC), Account: f.Revenue, Metrics: []f.PeriodMetric{f.Reported, f.Quarter}})
	}
	p, err := query(from)
	if err != nil || len(p.Records) != 2 || p.Records[0].Value.Current.Number.String() != "220" || p.Records[1].Value.Current.Number.String() != "20" {
		t.Fatal(p, err)
	}
	from.Filing.Report.Standard = "changed-basis"
	p, err = query(from)
	if !errors.Is(err, model.ErrPartial) || len(p.Records) != 1 || p.Records[0].Value.Metric != f.Reported {
		t.Fatal(p, err)
	}
}

func TestCashFlowReport(t *testing.T) {
	const row = `{"symbol":"600000.SH","end_date":"20251231","report_type":"1","f_ann_date":"20260327","n_cashflow_act":80,"n_cashflow_inv_act":-20,"n_cash_flows_fnc_act":-40,"n_incr_cash_cash_equ":19.25,"c_cash_equ_beg_period":90,"c_cash_equ_end_period":109.25,"free_cashflow":30}`
	c := reportClient(t, qs.CashFlowStatements, "cash-flow", "1", "["+row+"]")
	r, err := gc.Query(t.Context(), c, qs.CashFlowStatementEndpoint(), selection, qs.ReportQuery{ID: requested.ID, PeriodEnd: "2025-12-31", Scope: f.Consolidated})
	if err != nil || len(r.Records) != 1 {
		t.Fatal(r, err)
	}
	e := reportEdition(f.CashFlowStatement, f.Consolidated)
	s, err := r.Records[0].Value.ConfirmedSheet(e, model.UnitCurrency)
	if err != nil {
		t.Fatal(err)
	}
	read := func() f.Statement {
		b, err := f.NewBook("sample", []f.Sheet{s})
		if err != nil {
			t.Fatal(err)
		}
		p, err := b.Statement(t.Context(), f.FilingQuery{Report: e.Report, Kind: f.CashFlowStatement, Latest: true})
		if err != nil {
			t.Fatal(err)
		}
		return p.Records[0].Value
	}
	st := read()
	if d, err := st.CashBalanceDifference(f.Current); err != nil || d.Sign() != 0 {
		t.Fatal(d, err)
	}
	if _, err := st.CashFlowDifference(f.Current); !errors.Is(err, f.ErrMissingLine) {
		t.Fatal(err)
	}
	s.Lines = append(s.Lines, f.Line{Label: f.ExchangeEffect.Label(), Raw: "-0.85", Column: f.Current, Unit: model.UnitCurrency, Currency: "CNY"})
	if d, err := read().CashFlowDifference(f.Current); err != nil || d.String() != "0.10" {
		t.Fatal(d, err)
	}
}
