package cnb_test

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/cnb"
	"github.com/SisyphusSQ/guanchao-go/v2/fx"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(q *http.Request) (*http.Response, error) { return f(q) }

// 日期、期号和汇率为合成数据。
const labels = "Country|Currency|Amount|Code|Rate\r\n"
const table = "22 Oct 2024 #125\r\n" + labels + "USA|dollar|1|USD|20.500\r\nJapan|yen|100|JPY|16.000\r\n"

var selection = gc.Selection{Source: cnb.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}

func read(t *testing.T, q cnb.Query, status int, body string) (model.Result[cnb.Observation], error) {
	t.Helper()
	calls := 0
	tr := transport(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.Method != "GET" || req.URL.Scheme != "https" || req.URL.Host != "www.cnb.cz" || req.URL.Path != "/en/financial-markets/foreign-exchange-market/central-bank-exchange-rate-fixing/central-bank-exchange-rate-fixing/daily.txt" ||
			req.URL.RawQuery != "date="+string(q.Date[8:])+"."+string(q.Date[5:7])+"."+string(q.Date[:4]) || req.Header.Get("Authorization") != "" {
			t.Fatal("未按单日匿名查询")
		}
		return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"text/plain;charset=UTF-8"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	c, err := cnb.NewClient(cnb.Config{Transport: tr}, gc.WithEnvironment(gc.Server|gc.Scheduled))
	if err != nil {
		t.Fatal(err)
	}
	r, err := gc.Query(t.Context(), c, cnb.ReferenceEndpoint(), selection, q)
	if calls != 1 {
		t.Fatal("发送次数", calls)
	}
	return r, err
}

func TestOneTable(t *testing.T) {
	q := cnb.Query{Date: "2024-10-22", Bases: []model.Currency{"JPY", "USD"}}
	r, err := read(t, q, 200, table)
	if err != nil || len(r.Records) != 2 || r.Meta.Collected == nil || r.Meta.Precision != model.PrecisionDate || r.Meta.Coverage.Dates.Start != q.Date {
		t.Fatal(r, err)
	}
	j := r.Records[0].Value
	usd := r.Records[1].Value.Reference
	if j.Date != q.Date || j.Issue != 125 || j.Zone != "Europe/Prague" || j.Reference.Pair != (fx.Pair{Base: "JPY", Counter: "CZK"}) ||
		j.Reference.Quantity.String() != "100" || j.Reference.Rate.String() != "16.000" || usd.Pair.Base != "USD" || usd.Quantity.String() != "1" || usd.Rate.String() != "20.500" {
		t.Fatal(j, usd)
	}
	unit, err := j.Reference.Convert(fx.Format{Pair: j.Reference.Pair, Quantity: model.DecimalFromInt(1), Scale: 5})
	if err != nil || unit.Prices.Rate.String() != "0.16000" || unit.Origin != model.OriginDerived {
		t.Fatal(unit, err)
	}
	inverse, err := j.Reference.Convert(fx.Format{Pair: fx.Pair{Base: "CZK", Counter: "JPY"}, Quantity: model.DecimalFromInt(1), Scale: 2})
	if err != nil || !inverse.Inverted || inverse.Prices.Rate.String() != "6.25" {
		t.Fatal(inverse, err)
	}
}

func TestDeclarationDate(t *testing.T) {
	q := cnb.Query{Date: "2024-10-26", Bases: []model.Currency{"JPY"}}
	r, err := read(t, q, 200, strings.Replace(table, "22 Oct", "25 Oct", 1))
	if !errors.Is(err, model.ErrNotCovered) || !errors.Is(err, fx.ErrDate) || r.Completeness != model.NotCovered || len(r.Records) != 0 {
		t.Fatal(r, err)
	}
	// 老版日表中空行后的计算汇率不属于市场汇率。
	q = cnb.Query{Date: "2000-01-03", Bases: []model.Currency{"USD", "BEF"}}
	raw := "03.Jan.2000  #1\r\n" + labels + "USA|dollar|1|USD|20.500\r\n\r\n" + labels + "Belgium|frank|100|BEF|80.000\r\n"
	r, err = read(t, q, 200, raw)
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, model.ErrNotCovered) || len(r.Records) != 1 || r.Failures[0].Object != "BEF.CZK" {
		t.Fatal(r, err)
	}
}

func TestPerCurrencyFailure(t *testing.T) {
	q := cnb.Query{Date: "2024-10-22", Bases: []model.Currency{"USD", "JPY"}}
	for _, tc := range []struct {
		body string
		want error
	}{
		{table + "Japan|yen|1|JPY|16.000", gc.ErrKeyConflict},
		{strings.Replace(table, "100|", "0|", 1), fx.ErrQuantity},
		{strings.Replace(table, "16.000", "-1", 1), fx.ErrPrice},
		{strings.Replace(table, "16.000", "private", 1), model.ErrParse},
	} {
		r, err := read(t, q, 200, tc.body)
		if !errors.Is(err, tc.want) || !errors.Is(err, model.ErrPartial) || len(r.Records) != 1 || r.Records[0].Value.Reference.Pair.Base != "USD" ||
			len(r.Failures) != 1 || r.Failures[0].Object != "JPY.CZK" || strings.Contains(err.Error(), "private") {
			t.Fatal(r, err)
		}
	}
}

func TestBoundaries(t *testing.T) {
	never := transport(func(*http.Request) (*http.Response, error) { t.Fatal("未获准发送"); return nil, nil })
	c, err := cnb.NewClient(cnb.Config{Transport: never})
	if err != nil {
		t.Fatal(err)
	}
	q := cnb.Query{Date: "2024-10-22", Bases: []model.Currency{"JPY"}}
	for _, bad := range []cnb.Query{{Date: q.Date}, {Date: q.Date, Bases: []model.Currency{"JPY", "JPY"}}, {Date: q.Date, Bases: []model.Currency{"CZK"}},
		{Date: "2023-02-29", Bases: q.Bases}, {Date: "1993-02-07", Bases: q.Bases}, {Date: "9999-12-31", Bases: q.Bases}} {
		if _, err := gc.Query(t.Context(), c, cnb.ReferenceEndpoint(), selection, bad); err == nil {
			t.Fatal(bad)
		}
	}
	blank := selection
	blank.Use = ""
	if _, err := gc.Query(t.Context(), c, cnb.ReferenceEndpoint(), blank, q); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		code int
		body string
		want error
	}{
		{403, "", model.ErrUnauthorized}, {429, "", model.ErrRateLimited}, {200, "22 Oct 2024 #125\n" + labels, gc.ErrTruncated},
		{200, strings.Replace(table, "#125", "#0", 1), model.ErrProtocol}, {200, strings.Replace(table, "22 Oct", "23 Oct", 1), model.ErrProtocol},
		{200, strings.Replace(table, "Amount|Code", "Code|Amount", 1), model.ErrProtocol},
	} {
		r, err := read(t, q, tc.code, tc.body)
		if !errors.Is(err, tc.want) || len(r.Records) != 0 || r.Empty() {
			t.Fatal(tc.want, r, err)
		}
	}
}
