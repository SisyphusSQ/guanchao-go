package ashareapi_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/ashareapi"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

const (
	last  = `{"日期":"2026-12-31","是否交易日":"是"}`
	first = `{"日期":"2027-01-01","是否交易日":"否","新字段":true}`
)

func tradeBody(rows ...string) string {
	return `{"ok":true,"tier":"free","source":"test","endpoint":"trade-calendar","data":"not-day-rows","structured":[` + strings.Join(rows, ",") + `]}`
}

type dayTransport func(*http.Request) (*http.Response, error)

func (f dayTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func dayClient(t *testing.T, q model.DateRange, limit, status int, body string) (*gc.Client, *int) {
	t.Helper()
	calls := 0
	tr := dayTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		want := url.Values{"start": {string(q.Start)}, "end": {string(q.End)}, "limit": {fmt.Sprint(limit)}}
		if r.Method != "GET" || r.URL.Path != "/v1/trade-calendar" || r.Header.Get("Authorization") != "" || r.URL.Query().Encode() != want.Encode() {
			t.Fatal("日历路由或参数错误")
		}
		return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	c, err := ashareapi.NewClient(ashareapi.Config{Transport: tr, Products: []ashareapi.Product{ashareapi.MainlandQuote, ashareapi.TradeCalendar}, ConfirmedCNY: []model.InstrumentID{sz}}, gc.WithEnvironment(gc.Server|gc.Scheduled))
	if err != nil {
		t.Fatal(err)
	}
	return c, &calls
}

func TestTradeCalendarScope(t *testing.T) {
	q := model.DateRange{Start: "2026-12-31", End: "2027-01-01"}
	c, n := dayClient(t, q, 2, 200, tradeBody(first, last))
	ep := ashareapi.TradeCalendarEndpoint()
	for _, bad := range []model.DateRange{{Start: q.End, End: q.Start}, {Start: q.Start, End: "2027-01-30"}, {}} {
		if _, err := gc.Query(t.Context(), c, ep, selectQuote, bad); !errors.Is(err, model.ErrInvalidRequest) || *n != 0 {
			t.Fatal(err, *n)
		}
	}
	r, err := gc.Query(t.Context(), c, ep, selectQuote, q)
	if err != nil || *n != 1 || r.Completeness != model.Complete || len(r.Records) != 2 || r.Meta.Collected == nil || r.Meta.Precision != model.PrecisionDate || *r.Meta.Coverage.Dates != q {
		t.Fatal(r, err)
	}
	a, b := r.Records[0].Value, r.Records[1].Value
	if !a.Open || b.Open || a.Date != q.Start || b.Date != q.End || a.Zone != "Asia/Shanghai" || b.Upstream != "test" {
		t.Fatal(a, b)
	}
	if _, err := json.Marshal(r); err != nil {
		t.Fatal(err)
	}
}
func TestTradeCalendarMissing(t *testing.T) {
	q := model.DateRange{Start: "2026-12-31", End: "2027-01-08"}
	c, _ := dayClient(t, q, 9, 200, tradeBody(last))
	r, err := gc.Query(t.Context(), c, ashareapi.TradeCalendarEndpoint(), selectQuote, q)
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, calendar.ErrGap) || errors.Is(err, gc.ErrTruncated) || len(r.Records) != 1 || len(r.Failures) != 1 {
		t.Fatal(r, err)
	}
	f := r.Failures[0]
	if f.Object != "calendar.gap" || f.Coverage.Dates.Start != "2027-01-01" || f.Coverage.Dates.End != q.End {
		t.Fatal(f)
	}
	q.End = "2027-01-03"
	c, _ = dayClient(t, q, 4, 200, tradeBody(last, first, first, `{"日期":"2027-01-02","是否交易日":1}`))
	r, err = gc.Query(t.Context(), c, ashareapi.TradeCalendarEndpoint(), selectQuote, q)
	if !errors.Is(err, calendar.ErrConflict) || !errors.Is(err, gc.ErrTruncated) || !errors.Is(err, model.ErrProtocol) || len(r.Records) != 1 || r.Records[0].Value.Date != q.Start {
		t.Fatal(r, err)
	}
}
func TestTradeCalendarBoundaries(t *testing.T) {
	q := model.DateRange{Start: "2026-12-31", End: "2026-12-31"}
	for _, tc := range []struct {
		status int
		body   string
		want   error
	}{
		{200, tradeBody(), model.ErrNotCovered},
		{200, tradeBody(first), model.ErrProtocol},
		{200, tradeBody(`{"日期":"2026-12-31","是否交易日":"未知"}`), model.ErrProtocol},
		{200, `{"ok":true,"tier":"free","source":"test","endpoint":"trade-calendar","data":[` + last + `]}`, model.ErrProtocol},
		{200, strings.Replace(tradeBody(last), "trade-calendar", "quote", 1), model.ErrProtocol},
		{200, `{"ok":false,"reason":"rate_limited","retry_after_s":95}`, model.ErrRateLimited},
		{403, "", model.ErrUnauthorized}, {429, "", model.ErrRateLimited},
	} {
		c, n := dayClient(t, q, 1, tc.status, tc.body)
		r, err := gc.Query(t.Context(), c, ashareapi.TradeCalendarEndpoint(), selectQuote, q)
		if !errors.Is(err, tc.want) || len(r.Records) != 0 || r.Empty() || *n != 1 {
			t.Fatal(tc.want, err, r)
		}
	}
	// 其他产品继续只读 data，不能回退到 structured。
	c, _ := setup(t, 200, strings.Replace(sample, `"data":`, `"structured":`, 1))
	if _, err := gc.Query(t.Context(), c, stock.ReportedQuoteEndpoint(), selectQuote, sz); !errors.Is(err, model.ErrProtocol) {
		t.Fatal(err)
	}
}
func TestTradeCalendarSharedCooldown(t *testing.T) {
	q := model.DateRange{Start: "2026-12-31", End: "2026-12-31"}
	for _, body := range []string{tradeBody(last), tradeBody()} {
		body = strings.Replace(body, `"data":`, `"stale":true,"stale_age_s":60,"degraded":true,"reason":"private","retry_after_s":90,"data":`, 1)
		c, n := dayClient(t, q, 1, 200, body)
		r, err := gc.Query(t.Context(), c, ashareapi.TradeCalendarEndpoint(), selectQuote, q)
		if len(r.Records) != 0 {
			v := r.Records[0].Value
			if !errors.Is(err, model.ErrPartial) || !v.ServiceStale || !v.Degraded || *v.ServiceAge != time.Minute || *v.RetryAfter != 90*time.Second || v.Reason != "other" {
				t.Fatal(r, err)
			}
		} else if !errors.Is(err, model.ErrNotCovered) || !errors.Is(err, model.ErrRateLimited) {
			t.Fatal(err)
		}
		if _, err := gc.Query(t.Context(), c, stock.ReportedQuoteEndpoint(), selectQuote, sz); !errors.Is(err, model.ErrRateLimited) || *n != 1 {
			t.Fatal(*n, err)
		}
	}
}
func TestTradeCalendarBudget(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// 29 天一页，68 次实际 1972 行，第 69 次需要预留 30 行。
		q := model.DateRange{Start: "2026-11-01", End: "2026-11-29"}
		var rows []string
		for i := 1; i <= 29; i++ {
			rows = append(rows, fmt.Sprintf(`{"日期":"2026-11-%02d","是否交易日":"否"}`, i))
		}
		c, n := dayClient(t, q, len(rows), 200, tradeBody(rows...))
		for range 68 {
			r, err := gc.Query(t.Context(), c, ashareapi.TradeCalendarEndpoint(), selectQuote, q)
			if err != nil || len(r.Records) != 29 || r.Records[0].Value.Date != q.Start {
				t.Fatal(r, err)
			}
		}
		if _, err := gc.Query(t.Context(), c, stock.ReportedQuoteEndpoint(), selectQuote, sz); !errors.Is(err, model.ErrQuota) || *n != 68 {
			t.Fatal(*n, err)
		}
	})
}
