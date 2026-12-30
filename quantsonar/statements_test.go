package quantsonar_test

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	gc "github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/content"
	f "github.com/SisyphusSQ/guanchao-go/finance"
	"github.com/SisyphusSQ/guanchao-go/model"
	qs "github.com/SisyphusSQ/guanchao-go/quantsonar"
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
