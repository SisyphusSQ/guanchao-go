package ecb_test

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/ecb"
	"github.com/SisyphusSQ/guanchao-go/v2/fx"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

type transport func(*http.Request) (*http.Response, error)

func (t transport) RoundTrip(q *http.Request) (*http.Response, error) { return t(q) }

const xmlBody = `<g:Envelope xmlns:g="http://www.gesmes.org/xml/2002-08-01" xmlns="http://www.ecb.int/vocabulary/2002-08-01/eurofxref">
 <g:subject>Reference rates</g:subject>
 <g:Sender><g:name>European Central Bank</g:name></g:Sender>
 <Cube>
  <Cube time="2026-12-23"><Cube currency="USD" rate="1.1520"/><Cube currency="CNY" rate="7.0100"/></Cube>
  <Cube time="2026-12-24"><Cube currency="JPY" rate="160.30"/><Cube currency="CNY" rate="6.5000"/></Cube>
 </Cube>
</g:Envelope>`

var selection = guanchao.Selection{Source: ecb.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}

func query(t *testing.T, q ecb.Query, status int, body string) (model.Result[ecb.Observation], error) {
	t.Helper()
	calls := 0
	c, err := ecb.NewClient(ecb.Config{Transport: transport(func(r *http.Request) (*http.Response, error) {
		calls++
		if calls > 1 || r.Method != "GET" || r.URL.String() != "https://www.ecb.europa.eu/stats/eurofxref/eurofxref-hist-90d.xml" {
			t.Fatal("意外访问")
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}, guanchao.WithEnvironment(guanchao.Server|guanchao.Scheduled))
	if err != nil {
		t.Fatal(err)
	}
	return guanchao.Query(t.Context(), c, ecb.ReferenceEndpoint(), selection, q)
}

func TestReferenceAndConversion(t *testing.T) {
	q := ecb.Query{Dates: []model.Date{"2026-12-24", "2026-12-25", "2026-12-23"}, Counters: []model.Currency{"CNY"}}
	r, err := query(t, q, 200, xmlBody)
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, fx.ErrDate) || len(r.Records) != 2 || len(r.Failures) != 1 || r.Failures[0].Coverage.Dates.Start != "2026-12-25" {
		t.Fatal(r, err)
	}
	row := r.Records[0]
	if r.Meta.Collected == nil || row.Meta.Precision != model.PrecisionDate || row.Meta.Coverage.Dates.Start != q.Dates[0] || row.Value.Zone != "Europe/Berlin" || r.Records[1].Value.Date != "2026-12-23" {
		t.Fatal(row)
	}
	ref := row.Value.Reference
	if ref.Rate.String() != "6.5000" || ref.Quantity.String() != "1" || ref.Pair != (fx.Pair{Base: "EUR", Counter: "CNY"}) {
		t.Fatal(ref)
	}
	f := fx.Format{Pair: ref.Pair, Quantity: model.DecimalFromInt(100), Scale: 4}
	direct, err := ref.Convert(f)
	if err != nil || direct.Prices.Rate.String() != "650.0000" || direct.Inverted || direct.Rounded || direct.Origin != model.OriginDerived || direct.Prices.Bid != nil || direct.Prices.Ask != nil {
		t.Fatal(direct, err)
	}
	f.Pair = fx.Pair{Base: "CNY", Counter: "EUR"}
	if _, err := ref.Convert(f); !errors.Is(err, model.ErrInexact) {
		t.Fatal(err)
	}
	f.Rounding = model.RoundHalfEven
	reverse, err := ref.Convert(f)
	if err != nil || reverse.Prices.Rate.String() != "15.3846" || !reverse.Inverted || !reverse.Rounded || ref.Rate.String() != "6.5000" {
		t.Fatal(reverse, err)
	}
	f.Pair.Counter = "JPY"
	if _, err := ref.Convert(f); !errors.Is(err, fx.ErrPair) {
		t.Fatal(err)
	}
}

func TestLatestDoesNotFill(t *testing.T) {
	q := ecb.Query{Latest: true, Counters: []model.Currency{"USD", "JPY"}}
	r, err := query(t, q, 200, xmlBody)
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, model.ErrNotCovered) || errors.Is(err, fx.ErrDate) || len(r.Records) != 1 || r.Records[0].Value.Reference.Pair.Counter != "JPY" || len(r.Failures) != 1 || r.Failures[0].Object != "EUR.USD" || r.Failures[0].Coverage.Dates.Start != "2026-12-24" {
		t.Fatal(r, err)
	}
	q.Counters = []model.Currency{"JPY", "CNY"}
	const jpy = `<Cube currency="JPY" rate="160.30"/>`
	for _, tc := range []struct {
		raw   string
		cause error
	}{
		{jpy + `<Cube currency="JPY" rate="160.31"/>`, guanchao.ErrKeyConflict},
		{`<Cube currency="JPY" rate="0"/>`, fx.ErrPrice},
		{`<Cube currency="JPY" rate="N/A"/>`, model.ErrParse},
	} {
		r, err := query(t, q, 200, strings.Replace(xmlBody, jpy, tc.raw, 1))
		if !errors.Is(err, tc.cause) || !errors.Is(err, model.ErrPartial) || len(r.Records) != 1 || r.Records[0].Value.Reference.Pair.Counter != "CNY" {
			t.Fatal(tc.cause, r, err)
		}
	}
}

func TestBoundaries(t *testing.T) {
	tr := transport(func(*http.Request) (*http.Response, error) { t.Fatal("未核准的访问"); return nil, nil })
	c, err := ecb.NewClient(ecb.Config{Transport: tr})
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []ecb.Query{{Latest: true, Counters: []model.Currency{"EUR"}}, {Latest: true, Counters: []model.Currency{"USD", "USD"}}, {Dates: []model.Date{"2026-02-30"}, Counters: []model.Currency{"USD"}}} {
		if _, err := guanchao.Query(t.Context(), c, ecb.ReferenceEndpoint(), selection, q); !errors.Is(err, model.ErrInvalidRequest) {
			t.Fatal(q, err)
		}
	}
	q := ecb.Query{Latest: true, Counters: []model.Currency{"JPY"}}
	wrong := selection
	wrong.Use = ""
	if _, err := guanchao.Query(t.Context(), c, ecb.ReferenceEndpoint(), wrong, q); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		code int
		body string
		want error
	}{
		{403, "forbidden", model.ErrUnauthorized}, {429, "slow", model.ErrRateLimited}, {200, "<Envelope>", model.ErrParse},
		{200, strings.Replace(xmlBody, "European Central Bank", "other", 1), model.ErrProtocol},
	} {
		r, err := query(t, q, tc.code, tc.body)
		if !errors.Is(err, tc.want) || r.Empty() || len(r.Records) != 0 {
			t.Fatal(tc.want, err)
		}
	}
}
