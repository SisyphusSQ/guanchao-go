package tickflow_test

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/calendar"
	"github.com/SisyphusSQ/guanchao-go/model"
	"github.com/SisyphusSQ/guanchao-go/overseas"
	"github.com/SisyphusSQ/guanchao-go/providertest"
	"github.com/SisyphusSQ/guanchao-go/stock"
	"github.com/SisyphusSQ/guanchao-go/tickflow"
)

var (
	apple   = model.InstrumentID{Market: "US", Venue: "XNAS", Asset: model.AssetStock, Code: "AAPL"}
	tencent = model.InstrumentID{Market: "HK", Venue: "XHKG", Asset: model.AssetStock, Code: "00700"}
)

func foreignCalendar(t *testing.T, id model.InstrumentID, zone string, days ...calendar.Day) *calendar.Calendar {
	t.Helper()
	for i := range days {
		days[i].Published = model.Publication{Day: "2025-12-01", Zone: zone}
		days[i].Version = "synthetic"
	}
	cal, err := calendar.New(calendar.Info{Market: id.Market, Venue: id.Venue, Zone: zone, Source: "fixture", Method: model.MethodCustom, Origin: model.OriginRaw, Dates: model.DateRange{Start: days[0].Date, End: days[len(days)-1].Date}}, days)
	if err != nil {
		t.Fatal(err)
	}
	return cal
}

func foreignSession(kind calendar.SessionKind, end time.Time) calendar.Session {
	return calendar.Session{Kind: kind, Period: model.TimeRange{Start: end.Add(-10 * time.Minute), End: end}}
}

func foreignClient(t *testing.T, tr http.RoundTripper) *gc.Client {
	t.Helper()
	c, err := tickflow.NewOverseasHistoryClient(tickflow.OverseasHistoryConfig{Transport: tr}, gc.WithEnvironment(gc.Server|gc.Scheduled))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestOverseasNewYorkClose(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// 周五为夏令时，周一为标准时。标签、常规结束和采集时刻分开。
		fri := time.Date(2026, 10, 30, 4, 0, 0, 0, time.UTC)
		mon := time.Date(2026, 11, 2, 5, 0, 0, 0, time.UTC)
		end := mon.Add(16 * time.Hour)
		cal := foreignCalendar(t, apple, "America/New_York",
			calendar.Day{Date: "2026-10-30", Status: calendar.Open, Sessions: []calendar.Session{foreignSession(calendar.Continuous, fri.Add(16*time.Hour))}},
			calendar.Day{Date: "2026-10-31", Status: calendar.Weekend}, calendar.Day{Date: "2026-11-01", Status: calendar.Weekend},
			calendar.Day{Date: "2026-11-02", Status: calendar.Open, Sessions: []calendar.Session{foreignSession(calendar.Continuous, end), foreignSession(calendar.AfterHours, end.Add(4*time.Hour))}})
		body := strings.NewReplacer("000008.SZ", "AAPL.US", "1704124800000", strconv.FormatInt(fri.UnixMilli(), 10), "1704211200000", strconv.FormatInt(mon.UnixMilli(), 10)).Replace(rows)
		rec := providertest.NewRecorder(time.Time{}, reply(body), reply(strings.Replace(body, "10.3,10.6", "10.3,null", 1)))
		c := foreignClient(t, transport(func(req *http.Request) (*http.Response, error) {
			q := req.URL.Query()
			if req.Method != "GET" || req.URL.Host != "free-api.tickflow.org" || req.URL.Path != "/v1/klines/batch" ||
				q.Get("symbols") != "AAPL.US" || q.Get("period") != "1d" || q.Get("adjust") != "none" || q.Get("count") != "5" ||
				q.Get("start_time") != strconv.FormatInt(fri.UnixMilli(), 10) || q.Get("end_time") != strconv.FormatInt(mon.Add(24*time.Hour).UnixMilli()-1, 10) || req.Header.Get("x-api-key") != "" {
				t.Fatal("匿名日线范围与跨夏令时的市场日期不符")
			}
			return rec.RoundTrip(req)
		}))
		ep := overseas.ReportedCloseEndpoint()
		q := overseas.CloseRequest{ID: apple, Days: []model.Date{"2026-10-30", "2026-11-02"}, Calendar: cal}
		time.Sleep(end.Add(-time.Second).Sub(time.Now()))
		d, _, err := overseas.LatestRegular(cal, time.Now())
		if err != nil || d.Date != q.Days[0] {
			t.Fatal(d, err)
		}
		if _, err := gc.Query(t.Context(), c, ep, selected, q); !errors.Is(err, model.ErrNotCovered) || len(rec.Calls()) != 0 {
			t.Fatal(err)
		}
		time.Sleep(150*time.Minute + time.Second) // 上海 07:30，纽约仍在当日延长时段。
		d, bound, err := overseas.LatestRegular(cal, time.Now())
		if err != nil || d.Date != q.Days[1] || !bound.Equal(end) {
			t.Fatal(d, bound, err)
		}
		r, err := gc.Query(t.Context(), c, ep, selected, q)
		if err != nil || len(r.Records) != 2 || r.Meta.Precision != model.PrecisionDate {
			t.Fatal(r, err)
		}
		p := r.Records[1].Value
		if p.Day != d.Date || p.TimestampMS != mon.UnixMilli() || !p.RegularEnd.Equal(end) ||
			p.Close.Number.String() != "10.6" || p.Close.Currency != model.CurrencyUSD ||
			p.Status != stock.Provisional || p.Basis != stock.Unadjusted ||
			p.Received != *r.Meta.Collected || !p.Received.Time().Equal(time.Now()) {
			t.Fatal(p)
		}
		partial, err := gc.Query(t.Context(), c, ep, selected, q)
		if !errors.Is(err, overseas.ErrMissingClose) || !errors.Is(err, model.ErrPartial) ||
			len(partial.Records) != 1 || partial.Records[0].Value.Day != q.Days[0] ||
			len(partial.Failures) != 1 || partial.Failures[0].Coverage.Dates.Start != q.Days[1] {
			t.Fatal(partial, err)
		}
	})
}

func TestOverseasHalfDay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		end := time.Date(2026, 12, 31, 4, 10, 0, 0, time.UTC)
		day := calendar.Day{Date: "2026-12-31", Status: calendar.Open, Sessions: []calendar.Session{
			foreignSession(calendar.Continuous, end.Add(-10*time.Minute)), foreignSession(calendar.ClosingAuction, end)}}
		cal := foreignCalendar(t, tencent, "Asia/Hong_Kong", day, calendar.Day{Date: "2027-01-01", Status: calendar.Holiday})
		ms := time.Date(2026, 12, 30, 16, 0, 0, 0, time.UTC).UnixMilli()
		body := fmt.Sprintf(`{"data":{"00700.HK":{"timestamp":[%d],"open":[10],"high":[11],"low":[9],"close":[10.50],"volume":[1],"amount":[10.5]}}}`, ms)
		ep := overseas.ReportedCloseEndpoint()
		q := overseas.CloseRequest{ID: tencent, Days: []model.Date{day.Date}, Calendar: cal}
		rec := providertest.NewRecorder(time.Time{}, reply(body))
		c := foreignClient(t, rec)
		time.Sleep(end.Add(-time.Second).Sub(time.Now()))
		if _, err := gc.Query(t.Context(), c, ep, selected, q); !errors.Is(err, model.ErrNotCovered) {
			t.Fatal(err)
		}
		time.Sleep(time.Second)
		other := tencent
		other.Code = "80700"
		badZone := foreignCalendar(t, tencent, "Asia/Shanghai", day)
		for _, bad := range []overseas.CloseRequest{
			{ID: other, Days: q.Days, Calendar: cal}, {ID: apple, Days: q.Days, Calendar: cal}, {ID: tencent, Days: q.Days, Calendar: badZone},
			{ID: tencent, Days: []model.Date{"2027-01-01"}, Calendar: cal}, {ID: tencent, Days: []model.Date{day.Date, day.Date}, Calendar: cal},
		} {
			if _, err := gc.Query(t.Context(), c, ep, selected, bad); err == nil {
				t.Fatal("越界查询")
			}
		}
		noUse := selected
		noUse.Use = ""
		if _, err := gc.Query(t.Context(), c, ep, noUse, q); err == nil || len(rec.Calls()) != 0 {
			t.Fatal(err)
		}
		r, err := gc.Query(t.Context(), c, ep, selected, q)
		if err != nil || len(r.Records) != 1 || r.Records[0].Value.Close.Currency != model.CurrencyHKD || !r.Records[0].Value.RegularEnd.Equal(end) {
			t.Fatal(r, err)
		}
		for _, tc := range []struct {
			response providertest.Reply
			want     error
		}{
			{reply(strings.Replace(body, "00700", "80700", 1)), model.ErrProtocol},
			{reply(strings.Replace(body, `"open":`, `"period":"1m","open":`, 1)), model.ErrProtocol},
			{reply(strings.Replace(body, fmt.Sprint(ms), fmt.Sprint(ms+1), 1)), model.ErrProtocol},
			{reply(`{"data":{"00700.HK":{"timestamp":[],"open":[],"high":[],"low":[],"close":[],"volume":[],"amount":[]}}}`), overseas.ErrMissingClose},
			{reply(`{"data":{}}`), model.ErrNotCovered},
			{providertest.Reply{Status: http.StatusForbidden}, model.ErrUnauthorized},
			{providertest.Reply{Status: http.StatusTooManyRequests}, model.ErrRateLimited},
		} {
			rec := providertest.NewRecorder(time.Time{}, tc.response)
			r, err := gc.Query(t.Context(), foreignClient(t, rec), ep, selected, q)
			if !errors.Is(err, tc.want) || len(r.Records) != 0 || len(rec.Calls()) != 1 {
				t.Fatal(tc.want, r, err)
			}
		}
	})
}
