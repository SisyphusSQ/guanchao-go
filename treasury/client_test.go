package treasury_test

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/rate"
	"github.com/SisyphusSQ/guanchao-go/v2/treasury"
)

type transport func(*http.Request) (*http.Response, error)

func (t transport) RoundTrip(q *http.Request) (*http.Response, error) { return t(q) }

func feed(title, rows string) string {
	return `<feed xmlns="http://www.w3.org/2005/Atom" xmlns:d="http://schemas.microsoft.com/ado/2007/08/dataservices" xmlns:m="http://schemas.microsoft.com/ado/2007/08/dataservices/metadata">
 <title>` + title + `</title><updated>2026-12-22T12:00:00Z</updated>` + rows + `</feed>`
}
func row(day, values string) string {
	return `<entry><updated>2026-12-21T10:00:00Z</updated><content type="application/xml"><m:properties><d:NEW_DATE m:type="Edm.DateTime">` + day + `T00:00:00</d:NEW_DATE>` + values + `</m:properties></content></entry>`
}

const nominal = "DailyTreasuryYieldCurveRateData"
const realTitle = "DailyTreasuryRealYieldCurveRateData"

var selection = gc.Selection{Source: treasury.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}

func query(t *testing.T, real bool, q treasury.Query, code int, body string) (model.Result[treasury.Observation], error) {
	t.Helper()
	calls := 0
	ep, product := treasury.NominalEndpoint(), treasury.NominalPar
	if real {
		ep, product = treasury.RealEndpoint(), treasury.RealPar
	}
	c, err := treasury.NewClient(treasury.Config{Transport: transport(func(r *http.Request) (*http.Response, error) {
		calls++
		if calls > 1 || r.Method != "GET" || r.URL.String() != "https://home.treasury.gov/resource-center/data-chart-center/interest-rates/pages/xml?data="+string(product)+"&field_tdr_date_value_month=202502" {
			t.Fatal("意外请求")
		}
		return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}, gc.WithEnvironment(gc.Server|gc.Scheduled))
	if err != nil {
		t.Fatal(err)
	}
	return gc.Query(t.Context(), c, ep, selection, q)
}

func TestNominalAndMissing(t *testing.T) {
	const first = `<d:BC_10YEAR>0.00</d:BC_10YEAR><d:BC_30YEARDISPLAY>4.11</d:BC_30YEARDISPLAY>`
	const next = `<d:BC_1_5MONTH>4.50</d:BC_1_5MONTH><d:BC_10YEAR m:null="true"/>`
	q := treasury.Query{Dates: []model.Date{"2025-02-14", "2025-02-17", "2025-02-18"}, Tenors: []rate.Tenor{"1.5M", "10Y", "30Y"}}
	r, err := query(t, false, q, 200, feed(nominal, row("2025-02-14", first)+row("2025-02-18", next)))
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, rate.ErrGap) || !errors.Is(err, rate.ErrTenor) || len(r.Records) != 2 || len(r.Failures) != 7 {
		t.Fatal(r, err)
	}
	a, b := r.Records[0].Value, r.Records[1].Value
	if a.Yield.Number == nil || a.Yield.Number.String() != "0.00" || b.Yield.Unit != model.UnitPercent || b.Yield.Number.String() != "4.50" || b.Tenor != "1.5M" || b.Curve != treasury.NominalPar {
		t.Fatal(a, b)
	}
	if b.Date != "2025-02-18" || b.FeedUpdated == nil || b.EntryUpdated == nil || b.FeedUpdated.String() != "2026-12-22T12:00:00Z" || r.Meta.Collected == nil || r.Meta.Precision != model.PrecisionDate {
		t.Fatal(b)
	}
}

func TestRealAndIsolation(t *testing.T) {
	q := treasury.Query{Dates: []model.Date{"2025-02-18", "2025-02-19"}, Tenors: []rate.Tenor{"5Y"}}
	a := row("2025-02-18", `<d:TC_5YEAR>-1.25</d:TC_5YEAR>`)
	b := row("2025-02-19", `<d:TC_5YEAR>0.11</d:TC_5YEAR>`)
	r, err := query(t, true, q, 200, feed(realTitle, a+b))
	if err != nil || len(r.Records) != 2 || r.Records[0].Value.Curve != treasury.RealPar || r.Records[0].Value.Zone != "America/New_York" {
		t.Fatal(r, err)
	}
	v := r.Records[0].Value.Yield
	bp, err := v.Convert(model.UnitBasisPoint, nil)
	if err != nil || bp.Normalized.Number.Cmp(model.DecimalFromInt(-125)) != 0 {
		t.Fatal(bp, err)
	}
	for _, tc := range []struct {
		body string
		want error
	}{
		{feed(realTitle, b+a+b), gc.ErrKeyConflict},
		{feed(realTitle, a+strings.Replace(b, "0.11", "?", 1)), model.ErrParse},
		{feed(realTitle, a+strings.Replace(b, "0.11", "0<x/>.11", 1)), model.ErrProtocol},
		{feed(realTitle, a+strings.Replace(b, "<d:TC_5YEAR>", `<d:TC_5YEAR m:type="Edm.DateTime">`, 1)), model.ErrProtocol},
		{feed(realTitle, a+`<link rel="next" href="https://example.org/"/>`), gc.ErrTruncated},
	} {
		r, err := query(t, true, q, 200, tc.body)
		if !errors.Is(err, tc.want) || !errors.Is(err, model.ErrPartial) || len(r.Records) != 1 || r.Records[0].Value.Date != "2025-02-18" {
			t.Fatal(r, err)
		}
	}
}

func TestWrongProductAndErrors(t *testing.T) {
	q := treasury.Query{Dates: []model.Date{"2025-02-18"}, Tenors: []rate.Tenor{"10Y"}}
	for _, tc := range []struct {
		code int
		body string
		want error
	}{
		{403, "denied", model.ErrUnauthorized}, {429, "slow", model.ErrRateLimited}, {200, feed(realTitle, ""), model.ErrProtocol},
		{200, feed(nominal, row("2025-03-01", "")), model.ErrProtocol}, {200, feed(nominal, ""), rate.ErrGap}, {200, "<feed>", model.ErrParse},
		{200, feed(nominal, strings.Replace(row("2025-02-18", ""), "Edm.DateTime", "Edm.Double", 1)), model.ErrProtocol},
	} {
		r, err := query(t, false, q, tc.code, tc.body)
		if !errors.Is(err, tc.want) || r.Empty() || len(r.Records) > 0 {
			t.Fatal(tc.want, r, err)
		}
	}
	c, err := treasury.NewClient(treasury.Config{Transport: transport(func(*http.Request) (*http.Response, error) { t.Fatal("拒绝前不应发出请求"); return nil, nil })})
	if err != nil {
		t.Fatal(err)
	}
	denied := selection
	denied.Use = ""
	if _, err := gc.Query(t.Context(), c, treasury.NominalEndpoint(), denied, q); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatal(err)
	}
	q.Tenors = []rate.Tenor{"1M"}
	if _, err := gc.Query(t.Context(), c, treasury.RealEndpoint(), selection, q); !errors.Is(err, rate.ErrTenor) {
		t.Fatal(err)
	}
	q.Dates = append(q.Dates, "2025-03-03")
	if _, err := gc.Query(t.Context(), c, treasury.NominalEndpoint(), selection, q); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal(err)
	}
}
