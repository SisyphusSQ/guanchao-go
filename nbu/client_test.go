package nbu_test

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/nbu"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(q *http.Request) (*http.Response, error) { return f(q) }

var choose = gc.Selection{Source: nbu.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}

const gold = `{"cc":"XAU","r030":959,"units":1,"rate":90500.10,"rate_per_unit":90500.1,"exchangedate":"31.12.2024","calcdate":"30.12.2024"}`
const silver = `{"cc":"XAG","r030":961,"units":1,"rate":1345,"rate_per_unit":1345,"exchangedate":"01.01.2025","calcdate":"31.12.2024"}`

var both = nbu.Query{Dates: []model.Date{"2025-01-01", "2024-12-31"}, Metals: []nbu.Metal{nbu.Gold, nbu.Silver}}

func query(t *testing.T, status int, body string) (model.Result[nbu.Reference], error) {
	t.Helper()
	n := 0
	c, err := nbu.NewClient(nbu.Config{Transport: transport(func(q *http.Request) (*http.Response, error) {
		n++
		if n > 1 || q.Method != "GET" || q.URL.String() != "https://bank.gov.ua/NBU_Exchange/exchange_site?start=20241231&end=20250101&sort=exchangedate&order=desc&json" {
			t.Fatal("意外请求")
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}, gc.WithEnvironment(gc.Server|gc.Scheduled))
	if err != nil {
		t.Fatal(err)
	}
	return gc.Query(t.Context(), c, nbu.ReferenceEndpoint(), choose, both)
}
func TestAccountingDate(t *testing.T) {
	r, err := query(t, 200, `[{"cc":"USD","rate":41},`+gold+","+silver+"]")
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, model.ErrNotCovered) || len(r.Records) != 2 || len(r.Failures) != 2 || r.Meta.Collected == nil || r.Meta.Delay != nil || r.Meta.Precision != model.PrecisionDate {
		t.Fatal(r, err)
	}
	if r.Failures[0].Object != "XAU" || r.Failures[0].Coverage.Dates.Start != "2025-01-01" || r.Records[0].Value.Calculated != "2024-12-31" || r.Records[0].Value.Metal != nbu.Silver {
		t.Fatal(r)
	}
	v := r.Records[1].Value
	if v.Effective != "2024-12-31" || v.Calculated != "2024-12-30" || v.Metal != nbu.Gold || v.Numeric != "959" || v.Zone != "Europe/Kyiv" || v.Per != "troy_ounce" || v.Price.Currency != "UAH" || v.Price.Number.String() != "90500.10" {
		t.Fatal(v)
	}
	b, err := json.Marshal(r)
	if err != nil || json.Unmarshal(b, &r) != nil {
		t.Fatal(err)
	}
}
func TestPerMetalFailures(t *testing.T) {
	for _, tc := range []struct {
		row  string
		want error
	}{
		{silver + "," + silver, gc.ErrKeyConflict},
		{strings.Replace(silver, "961", "959", 1), model.ErrProtocol},
		{strings.Replace(silver, `"units":1`, `"units":100`, 1), model.ErrProtocol},
		{strings.Replace(silver, "31.12.2024", "02.01.2025", 1), model.ErrData},
		{strings.Replace(silver, "1345", "1344", 1), model.ErrData},
		{strings.Replace(silver, "1345", "null", 1), model.ErrNotCovered},
	} {
		r, err := query(t, 200, "["+tc.row+","+gold+"]")
		if !errors.Is(err, tc.want) || !errors.Is(err, model.ErrPartial) || len(r.Records) != 1 || r.Records[0].Value.Metal != nbu.Gold || len(r.Failures) != 3 || !errors.Is(r.Failures[1].Err, tc.want) {
			t.Fatal(tc, r, err)
		}
	}
}
func TestProtocolAndAccess(t *testing.T) {
	for _, tc := range []struct {
		status int
		raw    string
		want   error
	}{
		{403, "denied", model.ErrUnauthorized}, {429, "slow", model.ErrRateLimited}, {200, "[]", model.ErrNotCovered},
		{200, "null", model.ErrProtocol}, {200, "[", model.ErrParse},
		{200, "[" + strings.Replace(silver, "01.01.2025", "02.01.2025", 1) + "]", model.ErrProtocol},
		{200, `[{"cc":"XAG","cc":"XAU"}]`, gc.ErrKeyConflict},
	} {
		r, err := query(t, tc.status, tc.raw)
		if !errors.Is(err, tc.want) || r.Empty() || len(r.Records) > 0 {
			t.Fatal(tc, r, err)
		}
	}
}
func TestCheckBeforeRequest(t *testing.T) {
	c, err := nbu.NewClient(nbu.Config{Transport: transport(func(*http.Request) (*http.Response, error) { t.Fatal("不应请求"); return nil, nil })})
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []nbu.Query{
		{}, {Dates: both.Dates, Metals: []nbu.Metal{nbu.Gold, nbu.Gold}},
		{Dates: both.Dates, Metals: []nbu.Metal{"USD"}},
		{Dates: []model.Date{"2024-12-31", "2025-01-07"}, Metals: both.Metals},
	} {
		if _, err := gc.Query(t.Context(), c, nbu.ReferenceEndpoint(), choose, q); !errors.Is(err, model.ErrInvalidRequest) {
			t.Fatal(q, err)
		}
	}
	for _, p := range []admission.Path{
		{Source: "nbp", Market: "PL", Capability: "commodity.gold_reference", Granularity: "day", Mode: admission.Online},
		{Source: "alberta", Market: "CA", Capability: "commodity.energy", Granularity: "month", Mode: admission.Online},
	} {
		if _, err := admission.Builtin().Check(p, admission.PersonalResearch); !errors.Is(err, admission.ErrSuspended) {
			t.Fatal(err)
		}
	}
}
