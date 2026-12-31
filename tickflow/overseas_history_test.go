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

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/overseas"
	"github.com/SisyphusSQ/guanchao-go/v2/providertest"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	"github.com/SisyphusSQ/guanchao-go/v2/tickflow"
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

func TestOverseasWatchlist(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ny := time.Date(2026, 11, 2, 5, 0, 0, 0, time.UTC)
		hk := time.Date(2026, 11, 1, 16, 0, 0, 0, time.UTC)
		time.Sleep(ny.Add(17 * time.Hour).Sub(time.Now()))
		cases := []struct {
			id           model.InstrumentID
			ccy          model.Currency
			zone, symbol string
			midnight     time.Time
		}{
			{model.InstrumentID{Market: "HK", Venue: "XHKG", Asset: model.AssetStock, Code: "09988"}, model.CurrencyHKD, "Asia/Hong_Kong", "09988.HK", hk},
			{model.InstrumentID{Market: "US", Venue: "XNAS", Asset: model.AssetStock, Code: "MSFT"}, model.CurrencyUSD, "America/New_York", "MSFT.US", ny},
			{model.InstrumentID{Market: "US", Venue: "XNYS", Asset: model.AssetStock, Code: "KO"}, model.CurrencyUSD, "America/New_York", "KO.US", ny},
		}
		list := make(map[model.InstrumentID]model.Currency)
		for _, tc := range cases {
			list[tc.id] = tc.ccy
		}
		calls := 0
		tr := transport(func(r *http.Request) (*http.Response, error) {
			tc := cases[calls]
			calls++
			if r.URL.Query().Get("symbols") != tc.symbol {
				t.Fatal("来源代码不符", tc.symbol)
			}
			body := fmt.Sprintf(`{"data":{"%s":{"timestamp":[%d],"open":[10],"high":[11],"low":[9],"close":[10],"volume":[1],"amount":[10]}}}`, tc.symbol, tc.midnight.UnixMilli())
			return providertest.NewRecorder(time.Time{}, reply(body)).RoundTrip(r)
		})
		c, err := tickflow.NewOverseasWatchlistClient(tickflow.OverseasHistoryConfig{Transport: tr}, list, gc.WithEnvironment(gc.Server|gc.Scheduled))
		if err != nil {
			t.Fatal(err)
		}
		clear(list)
		list[apple] = model.CurrencyUSD
		for _, tc := range cases {
			day := calendar.Day{Date: "2026-11-02", Status: calendar.Open, Sessions: []calendar.Session{foreignSession(calendar.Continuous, tc.midnight.Add(16*time.Hour))}}
			q := overseas.CloseRequest{ID: tc.id, Days: []model.Date{day.Date}, Calendar: foreignCalendar(t, tc.id, tc.zone, day)}
			if tc.id.Venue == apple.Venue {
				off := q
				off.ID = apple
				if _, err := gc.Query(t.Context(), c, overseas.ReportedCloseEndpoint(), selected, off); !errors.Is(err, model.ErrUnsupported) {
					t.Fatal("不得自动添加默认股票或使用后来改动的名单", err)
				}
			}
			r, err := gc.Query(t.Context(), c, overseas.ReportedCloseEndpoint(), selected, q)
			if err != nil || len(r.Records) != 1 {
				t.Fatal(tc.symbol, err)
			}
			v := r.Records[0].Value
			if v.ID != tc.id || v.Symbol != tc.symbol || v.Close.Currency != tc.ccy {
				t.Fatal(v)
			}
		}
	})
}

func TestOverseasWatchlistIdentity(t *testing.T) {
	rmb, other, class := tencent, apple, apple
	rmb.Code, other.Venue, class.Code = "80700", "XNYS", "BRK.B"
	cfg := tickflow.OverseasHistoryConfig{Transport: providertest.NewRecorder(time.Time{})}
	for _, list := range []map[model.InstrumentID]model.Currency{
		nil, {rmb: model.CurrencyHKD}, {tencent: model.CurrencyUSD}, {class: model.CurrencyUSD},
		{apple: model.CurrencyUSD, other: model.CurrencyUSD},
	} {
		if _, err := tickflow.NewOverseasWatchlistClient(cfg, list); !errors.Is(err, model.ErrInvalidRequest) {
			t.Fatal(list, err)
		}
	}
}
