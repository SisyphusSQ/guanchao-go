package nsdp_test

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/macro"
	"github.com/SisyphusSQ/guanchao-go/v2/macro/credit"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/nbs/nsdp"
)

// 自编数值。主表嵌入布局表中，部分单元省略结束标签。
const sample = `<html><body><table><tr><td><script>"<table><tr><td>Money(M1)</td></tr></table>"</script>
<table><tr><th colspan="6">National Summary Data Page (NSDP)</th></tr>
<tr><td colspan="6"><span>Date of Last Update</span> Dec 25,2025</td></tr>
<tr><th rowspan=3>SDDS Data Category and Component<th rowspan=2>Unit Description<th colspan="3">Observations<th>More information
<tr><td>Date of latest data<td>Latest data<td>Data for previous period
<tr><td>REAL SECTOR
<tr><td>National Accounts Aggregates
<tr><td>GDP at current prices, by production approach<td>100 Million yuan<td>Q1/25<td>90,731.06210<td>0
<tr><td>GDP at constant 2025 prices, by production approach<td>100 Million yuan<td>Q1/25<td>456.21<td>7
<tr><td>Indices of GDP, at constant prices, by production approach<td>the same quarter last year=100<td>Q1/25<td>2<td>3
<tr><td>Price Indices
<tr><td>Consumer Price Index<td>2025=100<td>Jan-25<td>4<td>5
<tr><td>Producer Price Index (PPI) for the Industrial Sector<td>2025=100<td>Jan-25<td>6<td>7
<tr><td>FINANCIAL SECTOR<td>Unit Description<td>Date of latest data<td>Latest data<td>Data for previous period
<tr><td>Depository corporations survey—formerly Analytical Accounts of the Banking Sector<td><a href="https://example.invalid/NOFOLLOW">Link</a>
<tr><td> Money &amp; Quasi&nbsp;Money(M2)<td>100 Million Yuan<td>Nov-25<td>8<td>9
<tr><td>Money(<span>M1</span>)<td>100 Million Yuan<td>Nov-25<td>99<td>0
</table></td></tr></table></body></html>`

type transport func(*http.Request) (*http.Response, error)

func (t transport) RoundTrip(r *http.Request) (*http.Response, error) { return t(r) }

var selection = guanchao.Selection{Source: nsdp.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}

func query(t *testing.T, body string, series ...nsdp.Series) (model.Result[nsdp.Observation], error) {
	t.Helper()
	calls := 0
	tr := transport(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.Method != http.MethodGet || req.URL.String() != "https://www.stats.gov.cn/english/Statisticaldata/nsdp/201508/t20150819_1232260.html" || req.Header.Get("Authorization") != "" || req.Header.Get("Cookie") != "" {
			t.Fatal("非主表或非匿名请求")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{"Content-Type": {"text/html; charset=UTF-8"}}}, nil
	})
	c, e := nsdp.NewClient(nsdp.Config{Transport: tr}, guanchao.WithEnvironment(guanchao.Server|guanchao.Scheduled))
	if e != nil {
		t.Fatal(e)
	}
	r, e := guanchao.Query(t.Context(), c, nsdp.Endpoint(), selection, nsdp.Query{Series: series})
	if calls != 1 {
		t.Fatalf("实发 %d 次", calls)
	}
	return r, e
}

func TestCurrentAndPrior(t *testing.T) {
	r, e := query(t, sample, nsdp.M1, nsdp.M2, nsdp.GDPQuarterCurrent, nsdp.GDPQuarterConstant2025, nsdp.GDPQuarterIndex, nsdp.CPIBase2025, nsdp.PPIBase2025)
	if e != nil || len(r.Records) != 14 || r.Completeness != model.Complete || r.Meta.Collected == nil || r.Meta.Source != nsdp.Source {
		t.Fatalf("完整表 %d %v %v", len(r.Records), r.Failures, e)
	}
	for i, row := range r.Records {
		v := row.Value
		if v.Previous != (i%2 == 1) || v.PageUpdated != "2025-12-25" || v.Value.Validate() != nil || row.Meta == nil || row.Meta.Coverage.Dates == nil || *row.Meta.Coverage.Dates != v.Period {
			t.Fatalf("期间或覆盖 %d", i)
		}
	}
	cash := r.Records[0].Value
	if cash.Money == nil || cash.Money.Item != credit.M1 || cash.Money.Kind != credit.Stock || cash.Frequency != macro.Monthly || cash.Basis != macro.AtEnd || cash.Period.Start != "2025-11-30" || cash.Period.Start != cash.Period.End || cash.Value.Source.Unit != model.UnitHundredMillion || cash.Value.Normalized.Currency != model.CurrencyCNY || cash.Value.Normalized.Number.Cmp(model.DecimalFromInt(9900000000)) != 0 {
		t.Fatal("M1 期末余额")
	}
	if r.Records[1].Value.Value.Normalized.Number.Sign() != 0 || r.Records[1].Value.Period.End != "2025-10-31" || r.Records[2].Value.Money.Item != credit.M2 {
		t.Fatal("真实零、前期或 M2 错误")
	}
	g := r.Records[4].Value
	if g.Basis != macro.Current || g.Frequency != macro.Quarterly || g.Period.Start != "2025-01-01" || g.Period.End != "2025-03-31" || g.Value.Normalized.Number.Cmp(model.DecimalFromInt(9073106210000)) != 0 || r.Records[5].Value.Period.Start != "2024-10-01" || r.Records[6].Value.Base == g.Base {
		t.Fatalf("季度量 %v", g)
	}
	for _, i := range []int{8, 10, 12} {
		v := r.Records[i].Value
		if v.Value.Normalized.Unit != model.UnitIndexPoint || v.Value.Source.Currency != "" || v.Money != nil || v.Base == "" || r.Records[i+1].Value.Period.End != "2024-12-31" {
			t.Fatalf("指数 %d", i)
		}
	}
}

func TestDomesticCredit(t *testing.T) {
	const rows = `<tr><td>Domestic Credits<td>100 Million Yuan<td>Nov-25<td>25<td>22
<tr><td>- Net claims on general government<td>100 Million Yuan<td>Nov-25<td>-1<td>0
<tr><td>- Claims on Non-financial Sectors<td>100 Million Yuan<td>Nov-25<td>24<td>21
<tr><td>- Claims on other Financial sectors<td>100 Million Yuan<td>Nov-25<td>2<td>1`
	body := strings.Replace(sample, "<tr><td> Money", rows+"<tr><td> Money", 1)
	series := []nsdp.Series{nsdp.DomesticCredit, nsdp.NetClaimsOnGeneralGovernment, nsdp.ClaimsOnNonFinancialSectors, nsdp.ClaimsOnOtherFinancialSectors}
	r, err := query(t, body, series...)
	if err != nil || len(r.Records) != 8 {
		t.Fatal(len(r.Records), err)
	}
	for i, amount := range []int64{25, 22, -1, 0, 24, 21, 2, 1} {
		v := r.Records[i].Value
		end := [2]model.Date{"2025-11-30", "2025-10-31"}[i%2]
		if v.Series != series[i/2] || v.Previous != (i%2 == 1) || v.Basis != macro.AtEnd || v.Money != nil ||
			v.Frequency != macro.Monthly || v.Period.Start != end || v.Period.End != end ||
			v.Value.Source.Unit != model.UnitHundredMillion || v.Value.Normalized.Currency != model.CurrencyCNY ||
			v.Value.Normalized.Number.Cmp(model.DecimalFromInt(amount*100_000_000)) != 0 {
			t.Fatalf("国内信贷行 %d 的口径、月末或金额不符", i)
		}
	}
	// 即使三个分项齐全，缺漏的当期总额也不能由 SDK 补算。
	r, err = query(t, strings.Replace(body, "<td>25<td>22", "<td><td>22", 1), series...)
	if !errors.Is(err, macro.ErrMissingValue) || !errors.Is(err, model.ErrPartial) || len(r.Records) != 7 ||
		!r.Records[0].Value.Previous || len(r.Failures) != 1 || r.Failures[0].Object != "domestic_credit.latest" {
		t.Fatal(len(r.Records), r.Failures, err)
	}
}

func TestPartial(t *testing.T) {
	for _, tc := range []struct {
		old, repl string
		want      error
		n         int
	}{
		{"<td>99<td>0", "<td>9<br>9<td>0", model.ErrParse, 3},
		{"<td>99<td>0", "<td>9<sup>9</sup><td>0", model.ErrParse, 3},
		{"<td>99<td>0", "<td>99<td>", macro.ErrMissingValue, 3},
		{"<td>99<td>0", "<td>bad-private-text<td>0", model.ErrParse, 3},
		{"Money(<span>M1</span>)", "外部资料", model.ErrNotCovered, 2},
		{"Money(<span>M1</span>)", "Money &amp; Quasi Money(M2)", guanchao.ErrKeyConflict, 0},
		{"<td>99<td>0", "<td colspan=2>99", model.ErrProtocol, 2},
		{"<td>Nov-25<td>99", "<td>Dec-25<td>99", macro.ErrPeriod, 2},
		{"<td>100 Million Yuan<td>Nov-25<td>99", "<td>%<td>Nov-25<td>99", model.ErrUnitMismatch, 2},
	} {
		body := strings.Replace(sample, tc.old, tc.repl, 1)
		r, e := query(t, body, nsdp.M1, nsdp.M2)
		if !errors.Is(e, tc.want) || len(r.Records) != tc.n || tc.n > 0 && !errors.Is(e, model.ErrPartial) {
			t.Fatalf("%s 记录 %d 错误 %v 失败 %v", tc.old, len(r.Records), e, r.Failures)
		}
		b, err := json.Marshal(r)
		if err != nil || strings.Contains(string(b), "bad-private-text") || strings.Contains(string(b), "NOFOLLOW") {
			t.Fatal("诊断泄漏")
		}
		if tc.want == macro.ErrMissingValue && (r.Failures[0].Coverage.Dates == nil || r.Failures[0].Coverage.Dates.End != "2025-10-31" || r.Failures[0].Object != "m1.previous") {
			t.Fatal("缺值应仅影响上一期")
		}
	}
}

func TestNoScopeBorrowing(t *testing.T) {
	wrong := strings.Replace(sample, "2025=100", "2020=100", 1)
	wrong = strings.Replace(wrong, "FINANCIAL SECTOR", "FISCAL SECTOR", 1)
	r, e := query(t, wrong, nsdp.CPIBase2025, nsdp.M1, nsdp.PPIBase2025)
	if !errors.Is(e, model.ErrUnitMismatch) || !errors.Is(e, model.ErrNotCovered) || len(r.Records) != 2 || r.Records[0].Value.Series != nsdp.PPIBase2025 {
		t.Fatal("混用基期、栏目", e, r.Failures)
	}
	for _, input := range []string{
		strings.ReplaceAll(sample, "Latest data", "Other"),
		strings.ReplaceAll(sample, "Date of Last Update", "Title"),
		sample + sample,
		strings.TrimSuffix(sample, "</table></body></html>"),
		strings.Replace(sample, "<td>99", "<td>"+strings.Repeat("A", 140000), 1),
	} {
		r, e := query(t, input, nsdp.M1)
		if e == nil || len(r.Records) != 0 {
			t.Fatal("不得猜测主表或错列")
		}
	}
}

func TestSeparatePageHeader(t *testing.T) {
	// 页眉在外层。第二张表是两期数据，第三张表不提供统计值。
	body := strings.NewReplacer(
		"<table><tr><th colspan=\"6\">National", "</td></tr><tr><th colspan=\"6\">National",
		"<td colspan=\"6\"><span>Date", "<td colspan=3>Real Sector<td colspan=3><span>Date",
		"<tr><th rowspan=3>SDDS", "<tr><td><table><tr><th rowspan=3>SDDS",
		"<tr><td>REAL SECTOR", "<tr><td>1<td>2<td>3<td>4<tr><td>REAL SECTOR",
		"</table></td></tr></table>", "</table><table><tr><td>Related links</table></td></tr></table>",
	).Replace(sample)
	r, err := query(t, body, nsdp.M1, nsdp.M2, nsdp.GDPQuarterCurrent, nsdp.GDPQuarterConstant2025, nsdp.GDPQuarterIndex, nsdp.CPIBase2025, nsdp.PPIBase2025)
	if err != nil || len(r.Records) != 14 || r.Records[0].Value.PageUpdated != "2025-12-25" {
		t.Fatalf("独立页眉下的两期数据共 %d 格，错误 %v", len(r.Records), err)
	}
	for _, extra := range []string{
		"Date of Last Update Dec 24,2025",
		"National Summary Data Page (NSDP)",
		"SDDS Data Category and Component<td>Unit Description<td>Observations<tr><td><td><td>Date of latest data<td>Latest data<td>Data for previous period",
	} {
		r, err := query(t, strings.Replace(body, "Related links", extra, 1), nsdp.M1)
		if err == nil || len(r.Records) != 0 {
			t.Error("页眉或主表不唯一时仍交付数据")
		}
	}
}

func TestSelectionAndStop(t *testing.T) {
	for _, status := range []int{http.StatusFound, http.StatusForbidden, http.StatusTooManyRequests} {
		calls := 0
		tr := transport(func(*http.Request) (*http.Response, error) {
			calls++
			return &http.Response{StatusCode: status, Body: http.NoBody, Header: http.Header{"Location": {"https://example.invalid/"}}}, nil
		})
		c, e := nsdp.NewClient(nsdp.Config{Transport: tr})
		if e != nil {
			t.Fatal(e)
		}
		ep := nsdp.Endpoint()
		q := nsdp.Query{Series: []nsdp.Series{nsdp.M1}}
		for _, series := range [][]nsdp.Series{nil, {nsdp.M1, nsdp.M1}, {"m1.yoy"}} {
			if _, e := guanchao.Query(t.Context(), c, ep, selection, nsdp.Query{Series: series}); !errors.Is(e, model.ErrInvalidRequest) {
				t.Fatal("选列", e)
			}
		}
		noUse := selection
		noUse.Use = ""
		if _, e := guanchao.Query(t.Context(), c, ep, noUse, q); e == nil || calls != 0 {
			t.Fatal("缺用途竟已发出")
		}
		if _, e := guanchao.Query(t.Context(), c, ep, selection, q); e == nil || calls != 1 || status == 403 && !errors.Is(e, model.ErrUnauthorized) || status == 429 && !errors.Is(e, model.ErrRateLimited) {
			t.Fatal("错误后不继续", status, e, calls)
		}
	}
}

func TestMoneyChange(t *testing.T) {
	r, e := query(t, strings.ReplaceAll(sample, "Nov-25", "Jan-25"), nsdp.M1, nsdp.M2)
	if e != nil || len(r.Records) != 4 {
		t.Fatal(e)
	}
	if r.Records[0].Value.Money.Edition == r.Records[1].Value.Money.Edition || r.Records[2].Value.Money.Edition != r.Records[3].Value.Money.Edition {
		t.Fatal("M1 口径边界不适用于 M2")
	}
	if r.Records[1].Value.Period.End != "2024-12-31" {
		t.Fatal("跨年月份")
	}
	next, e := query(t, strings.Replace(sample, "Dec 25,2025", "Dec 26,2025", 1), nsdp.M1)
	if e != nil || len(next.Records) == 0 || next.Records[0].Value.PageUpdated == r.Records[0].Value.PageUpdated || *next.Records[0].Value.Money != *r.Records[0].Value.Money {
		t.Fatal("不能把页面更新当作统计范围变更", e)
	}
}

func TestHeaderAlignment(t *testing.T) {
	const financial = "FINANCIAL SECTOR<td>Unit Description<td>Date of latest data<td>Latest data<td>Data for previous period"
	for _, d := range []struct{ old, new string }{
		{"<td>Date of latest data", "<td><td>Date of latest data"},
		{"<td>Latest data", "<td colspan=2>Latest data"},
		{"<td>Data for previous period", "<td rowspan=2>Data for previous period"},
		{"<td>Unit Description", "<td colspan=2>Unit Description"},
	} {
		body := strings.Replace(sample, financial, strings.Replace(financial, d.old, d.new, 1), 1)
		r, err := query(t, body, nsdp.M1, nsdp.M2, nsdp.GDPQuarterCurrent)
		if !errors.Is(err, model.ErrPartial) || !errors.Is(err, model.ErrProtocol) || len(r.Records) != 2 || r.Records[0].Value.Series != nsdp.GDPQuarterCurrent {
			t.Errorf("错位 %s 不应返回货币项目，行数 %d 错误 %v", d.new, len(r.Records), err)
		}
	}
	const headings = "<tr><td>Date of latest data<td>Latest data"
	flat := strings.NewReplacer(" rowspan=3", "", " rowspan=2", "", headings, "<tr><td><td><td>Date of latest data<td>Latest data").Replace(sample)
	for _, aligned := range []string{flat, strings.Replace(flat, "<tr><td><td><td>Date of latest data", "<tr><td colspan=2><td>Date of latest data", 1)} {
		if r, err := query(t, aligned, nsdp.M1, nsdp.GDPQuarterIndex); err != nil || len(r.Records) != 4 {
			t.Fatal("未跨行的前两列保留空格时仍应正确识别", err)
		}
	}
	for _, body := range []string{
		strings.Replace(sample, "Dec 25,2025", "Dec 25,2025<td>Date of last update Dec 26,2025", 1),
		strings.Replace(sample, headings, "<tr><td><td>Date of latest data<td>Latest data", 1),
		strings.Replace(sample, headings, "<tr><td>Date of latest data<td colspan=2>Latest data", 1),
	} {
		r, e := query(t, body, nsdp.CPIBase2025)
		if !errors.Is(e, model.ErrProtocol) || len(r.Records) != 0 {
			t.Errorf("日期或表头不明确，行数 %d 错误 %v", len(r.Records), e)
		}
	}
}

func TestNestedAndUnclosed(t *testing.T) {
	for _, text := range []string{"9<table><tr><td>8</td></tr></table>9", "9<template>8</template>9"} {
		body := strings.Replace(sample, "<td>99", "<td>"+text, 1)
		r, e := query(t, body, nsdp.M1)
		if !errors.Is(e, model.ErrParse) || len(r.Records) != 1 || !r.Records[0].Value.Previous {
			t.Errorf("不得将不连续数字合成一项，行数 %d 错误 %v", len(r.Records), e)
		}
	}
	for _, split := range []string{"<template>8", "<template>8</noscript>", "<script>8"} {
		body := strings.Replace(sample, "<td>99", "<td>9"+split+"9", 1)
		r, e := query(t, body, nsdp.M1)
		if !errors.Is(e, model.ErrProtocol) || len(r.Records) != 0 {
			t.Errorf("未闭合 %s，行数 %d 错误 %v", split, len(r.Records), e)
		}
	}
}

func TestCarriedColumn(t *testing.T) {
	const amounts = "<td>Nov-25<td>8<td>9"
	for _, prior := range []string{
		"<td>Nov-25<td>8<td rowspan=2>9",
		"<td>Nov-25<td colspan=2 rowspan=2>9",
		"<td>Nov-25<td>8<td rowspan=0>9",
	} {
		body := strings.Replace(sample, amounts, prior, 1)
		// 不请求占列的 M2，仍须识别 M1 上期值已在第六列。
		r, err := query(t, body, nsdp.M1)
		if !errors.Is(err, model.ErrProtocol) || len(r.Records) != 0 {
			t.Errorf("上行占用前五列仍返回 M1，记录 %d 错误 %v", len(r.Records), err)
		}
		r, err = query(t, body, nsdp.CPIBase2025, nsdp.M1)
		if !errors.Is(err, model.ErrPartial) || len(r.Records) != 2 || r.Records[0].Value.Series != nsdp.CPIBase2025 {
			t.Errorf("仅应保留 CPI，记录 %d 错误 %v", len(r.Records), err)
		}
	}
	for _, prior := range []string{
		amounts + "<td rowspan=2>related",
		"<td>Nov-25<td>8<td rowspan=2>9<tr><td>other",
		"<td>Nov-25<td>8<td rowspan=0>9</tbody><tbody>",
	} {
		body := strings.Replace(sample, amounts, prior, 1)
		r, err := query(t, body, nsdp.M1)
		if err != nil || len(r.Records) != 2 || r.Records[1].Value.Value.Source.Number.Sign() != 0 {
			t.Errorf("第六列或已结束的跨行不能影响 M1，记录 %d 错误 %v", len(r.Records), err)
		}
	}
}
