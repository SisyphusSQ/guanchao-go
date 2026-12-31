package ashareapi_test

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/ashareapi"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

type overseasTransport func(*http.Request) (*http.Response, error)

func (t overseasTransport) RoundTrip(q *http.Request) (*http.Response, error) { return t(q) }
func overseas(t *testing.T, s ashareapi.OverseasSymbol, status int, body string) (model.Result[ashareapi.OverseasPrice], error) {
	t.Helper()
	n := 0
	c, e := ashareapi.NewClient(ashareapi.Config{Products: []ashareapi.Product{ashareapi.OverseasQuote}, Transport: overseasTransport(func(q *http.Request) (*http.Response, error) {
		n++
		if n > 1 || status == 0 || q.Method != "GET" || q.URL.String() != "https://api.ashareapi.com/v1/quote?code="+string(s) || q.Header.Get("Authorization") != "" {
			t.Fatal("意外发送")
		}
		return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}, gc.WithEnvironment(gc.Server|gc.Scheduled))
	if e != nil {
		t.Fatal(e)
	}
	return gc.Query(t.Context(), c, ashareapi.OverseasEndpoint(), gc.Selection{Source: ashareapi.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}, s)
}

const priceHead = `{"ok":true,"tier":"free","endpoint":"quote","source":"multi",`
const priceRows = `"data":[{"date":"2026-12-24","last":"10.00"},{"date":"2026-12-28","last":"12.50"}]}`

func TestOverseasMarket(t *testing.T) {
	for _, tc := range []struct {
		s ashareapi.OverseasSymbol
		m model.Market
		v model.Venue
		u model.Unit
		c model.Currency
	}{
		{ashareapi.Tencent, "HK", "XHKG", model.UnitCurrency, "HKD"},
		{ashareapi.Apple, "US", "XNAS", model.UnitCurrency, "USD"},
		{ashareapi.DowJones, "US", "", model.UnitIndexPoint, ""},
		{ashareapi.NasdaqComposite, "US", "", model.UnitIndexPoint, ""},
		{ashareapi.SP500, "US", "", model.UnitIndexPoint, ""},
	} {
		r, err := overseas(t, tc.s, 200, priceHead+`"stale":true,"stale_age_s":601,"degraded":true,"reason":"private",`+priceRows)
		if err != nil || len(r.Records) != 2 || r.Meta.Delay != nil || r.Meta.Precision != model.PrecisionDate || r.Meta.Collected == nil {
			t.Fatal(tc, r, err)
		}
		p := r.Records[0].Value
		if p.Date != "2026-12-28" || p.Symbol != tc.s || p.Market != tc.m || p.Venue != tc.v || p.Last.Number.String() != "12.50" || p.Last.Unit != tc.u || p.Last.Currency != tc.c || p.Echoed {
			t.Fatal(p)
		}
		if !p.ServiceStale || p.ServiceAge == nil || *p.ServiceAge != 601*time.Second || !p.Degraded || p.Reason != "other" || p.RefreshInterval != 5*time.Minute {
			t.Fatal(p)
		}
		b, err := json.Marshal(r)
		if err != nil || strings.Contains(string(b), "private") || json.Unmarshal(b, &r) != nil {
			t.Fatal(err)
		}
	}
}
func TestOverseasIssues(t *testing.T) {
	for _, tc := range []struct {
		status int
		body   string
		want   error
		valid  int
	}{
		{403, "denied", model.ErrUnauthorized, 0},
		{429, "limit", model.ErrRateLimited, 0},
		{200, priceHead + `"data":[]}`, model.ErrNotCovered, 0},
		{200, priceHead + `"data":[{"date":"2026-12-28","symbol":"usDJI","last":"10"}]}`, model.ErrProtocol, 0},
		{200, priceHead + strings.Replace(priceRows, `"12.50"`, "null", 1), model.ErrNotCovered, 1},
		{200, priceHead + strings.Replace(priceRows, `"12.50"`, `"bad"`, 1), model.ErrProtocol, 1},
		{200, priceHead + strings.Replace(priceRows, "[", `[{"date":"2026-12-28","last":"11"},`, 1), gc.ErrKeyConflict, 1},
	} {
		r, err := overseas(t, ashareapi.SP500, tc.status, tc.body)
		if !errors.Is(err, tc.want) || len(r.Records) != tc.valid || r.Empty() {
			t.Fatal(tc, err, r)
		}
		if tc.valid == 1 && (!errors.Is(err, model.ErrPartial) || r.Records[0].Value.Date != "2026-12-24" || r.Failures[0].Coverage.Dates.Start != "2026-12-28") {
			t.Fatal(r)
		}
	}
	if _, err := overseas(t, "usSPX", 0, ""); err == nil {
		t.Fatal("未核代码进入发送")
	}
}

func instant(t *testing.T, s string) model.Instant {
	t.Helper()
	v, e := model.ParseInstant(s)
	if e != nil {
		t.Fatal(e)
	}
	return v
}
func hours(t *testing.T, venue model.Venue, days []calendar.Day) *calendar.Calendar {
	t.Helper()
	info := calendar.Info{Market: "US", Venue: venue, Zone: "America/New_York", Method: model.MethodFile, Source: "fixture", Origin: model.OriginRaw, Dates: model.DateRange{Start: days[0].Date, End: days[len(days)-1].Date}}
	if venue == "XHKG" {
		info.Market = "HK"
		info.Zone = "Asia/Hong_Kong"
	}
	for i := range days {
		days[i].Version = "v1"
		days[i].Published = model.Publication{Day: "2025-01-01", Zone: info.Zone}
	}
	c, err := calendar.New(info, days)
	if err != nil {
		t.Fatal(err)
	}
	return c
}
func session(t *testing.T, k calendar.SessionKind, start, end string) calendar.Session {
	return calendar.Session{Kind: k, Period: model.TimeRange{Start: instant(t, start).Time(), End: instant(t, end).Time()}}
}
func readAt(t *testing.T, s ashareapi.OverseasSymbol, body, at string) model.Result[ashareapi.OverseasPrice] {
	t.Helper()
	r, e := overseas(t, s, 200, body)
	if e != nil {
		t.Fatal(e)
	}
	received := instant(t, at)
	*r.Meta.Collected = received
	for i := range r.Records {
		r.Records[i].Value.Received = received
	}
	return r
}

func TestMorningDateAndStaleness(t *testing.T) {
	c := hours(t, "XNAS", []calendar.Day{
		{Date: "2026-12-24", Status: calendar.Open, Sessions: []calendar.Session{session(t, calendar.Continuous, "2026-12-24T09:30:00-05:00", "2026-12-24T13:00:00-05:00")}},
		{Date: "2026-12-25", Status: calendar.Holiday}, {Date: "2026-12-26", Status: calendar.Weekend}, {Date: "2026-12-27", Status: calendar.Weekend},
		{Date: "2026-12-28", Status: calendar.Open, Sessions: []calendar.Session{
			session(t, "night", "2026-12-27T21:00:00-05:00", "2026-12-28T04:00:00-05:00"),
			session(t, calendar.Continuous, "2026-12-28T09:30:00-05:00", "2026-12-28T16:00:00-05:00"),
			session(t, calendar.AfterHours, "2026-12-28T16:00:00-05:00", "2026-12-28T20:00:00-05:00"),
		}},
	})
	for _, tc := range []struct {
		received, cut, extra string
		want, actual         model.Date
		problem              error
	}{
		{"2026-12-28T23:00:00+08:00", "2026-12-29T04:59:59+08:00", "", "2026-12-24", "2026-12-24", nil},
		{"2026-12-28T23:00:00+08:00", "2026-12-29T07:00:00+08:00", "", "2026-12-28", "2026-12-24", model.ErrNotCovered},
		{"2026-12-29T05:01:00+08:00", "2026-12-29T07:00:00+08:00", `"stale":true,"stale_age_s":600,`, "2026-12-28", "2026-12-24", model.ErrNotCovered},
		{"2026-12-29T06:00:00+08:00", "2026-12-29T07:00:00+08:00", `"degraded":true,`, "2026-12-28", "2026-12-28", model.ErrNotCovered},
		{"2026-12-29T06:00:00+08:00", "2026-12-29T07:00:00+08:00", "", "2026-12-28", "2026-12-28", nil},
		{"2026-12-29T06:00:00+08:00", "2026-12-29T05:00:00+08:00", "", "", "", model.ErrTimeUncertain},
	} {
		r := readAt(t, ashareapi.Apple, priceHead+tc.extra+priceRows, tc.received)
		got, e := ashareapi.LatestRegular(r, c, instant(t, tc.cut).Time())
		if !errors.Is(e, tc.problem) || got.Expected != tc.want || tc.actual != "" && (got.Price == nil || got.Price.Date != tc.actual) || tc.actual == "" && got.Price != nil {
			t.Fatal(tc, got, e)
		}
	}
	// 没有交易所公告的市场日不能从最近两根报价反推。
	g := hours(t, "XNAS", []calendar.Day{
		{Date: "2026-12-24", Status: calendar.Open}, {Date: "2026-12-28", Status: calendar.Closed},
	})
	r := readAt(t, ashareapi.Apple, priceHead+priceRows, "2026-12-28T12:00:00+08:00")
	if _, e := ashareapi.LatestRegular(r, g, instant(t, "2026-12-29T05:00:00+08:00").Time()); !errors.Is(e, calendar.ErrGap) {
		t.Fatal(e)
	}
}

func TestEarlyCloseAndDaylightSaving(t *testing.T) {
	c := hours(t, "XHKG", []calendar.Day{
		{Date: "2026-12-24", Status: calendar.Open, Sessions: []calendar.Session{
			session(t, calendar.Continuous, "2026-12-24T09:30:00+08:00", "2026-12-24T12:00:00+08:00"),
			session(t, calendar.ClosingAuction, "2026-12-24T12:00:00+08:00", "2026-12-24T12:10:00+08:00"),
		}},
		{Date: "2026-12-25", Status: calendar.Holiday},
	})
	r := readAt(t, ashareapi.Tencent, priceHead+`"data":[{"date":"2026-12-24","last":"365.40"}]}`, "2026-12-24T12:15:00+08:00")
	v, e := ashareapi.LatestRegular(r, c, instant(t, "2026-12-25T08:00:00+08:00").Time())
	if e != nil || v.Price == nil || v.Expected != "2026-12-24" || !v.End.Equal(instant(t, "2026-12-24T12:10:00+08:00").Time()) {
		t.Fatal(v, e)
	}
	const body = priceHead + `"data":[{"date":"2026-07-01","last":"6888.20"}]}`
	index := readAt(t, ashareapi.SP500, body, "2026-07-02T04:10:00+08:00")
	day := calendar.Day{Date: "2026-07-01", Status: calendar.Open, Sessions: []calendar.Session{
		session(t, calendar.Continuous, "2026-07-01T09:30:00-04:00", "2026-07-01T16:00:00-04:00"),
	}}
	cut := instant(t, "2026-07-02T04:15:00+08:00").Time()
	v, e = ashareapi.LatestRegular(index, hours(t, ashareapi.USIndexCalendar, []calendar.Day{day}), cut)
	if e != nil || v.Price == nil || v.Expected != day.Date || !v.End.Equal(cut.Add(-15*time.Minute)) {
		t.Fatal(v, e)
	}
	if _, e := ashareapi.LatestRegular(index, hours(t, "XNAS", []calendar.Day{day}), cut); !errors.Is(e, model.ErrInvalidRequest) {
		t.Fatal("指数不能冒用股票场所")
	}
}
