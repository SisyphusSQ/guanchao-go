package ashareapi_test

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	a "github.com/SisyphusSQ/guanchao-go/v2/ashareapi"
	"github.com/SisyphusSQ/guanchao-go/v2/index"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func TestIndexMinute(t *testing.T) {
	q := index.IntradayRequest{QuoteRequest: index.QuoteRequest{ID: model.InstrumentID{Market: "CN", Venue: "XSHE", Asset: "index", Code: "399001"}, Publisher: "深交所"}, Days: 5}
	const first = `{"code":"sz399001","date":"2024-01-02","time":"0931","price":"9100.11","volume":0,"amount":0}`
	const second = `{"code":"sz399001","date":"2024-01-02","time":"0933","price":"9123.00","volume":178}`
	c := fixtureAccount(t, a.IndexMinute, accountReply{"minute?code=sz399001&days=5", 200, minutesHead + first + "," + second + `]}`})
	ep := index.IntradayEndpoint()
	bad := q
	bad.Days = 2
	if _, err := gc.Query(t.Context(), c, ep, selectQuote, bad); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal(err)
	}
	if _, err := gc.Query(t.Context(), c, index.RollingDaysEndpoint(), selectQuote, q.QuoteRequest); err == nil {
		t.Fatal("分钟授权自动扩大")
	}
	result, err := gc.Query(t.Context(), c, ep, selectQuote, q)
	if !errors.Is(err, index.ErrUnverifiedTurnover) || len(result.Records) != 2 {
		t.Fatal(result, err)
	}
	v := result.Records[0].Value
	if v.Date != "2024-01-02" || !v.Echoed || v.At.String() != "2024-01-02T09:31:00+08:00" || v.Price.String() != "9100.11" || v.CumulativeVolume.Sign() != 0 || result.Records[1].Value.RawAmount != nil {
		t.Fatal(v)
	}
	x, _ := model.ParseInstant("2024-01-02T01:32:00Z")
	expected := []model.Instant{*v.At, x, *result.Records[1].Value.At}
	missed, err := index.MissingMinutes(q.QuoteRequest, result, expected)
	if err != nil || len(missed) != 1 || missed[0].String() != x.String() {
		t.Fatal(missed, err)
	}
	result.Records[0].Meta.Coverage.Dates = &model.DateRange{Start: "2024-01-01", End: "2024-01-01"}
	if _, err = index.MissingMinutes(q.QuoteRequest, result, expected); !errors.Is(err, model.ErrInvalidResult) {
		t.Fatal(err)
	}

	q.Days = 1
	undated := strings.Replace(first, `"date":"2024-01-02",`, "", 1)
	c = fixtureAccount(t, a.IndexMinute, accountReply{"minute?code=sz399001&days=1", 200, minutesHead + undated + `]}`})
	result, err = gc.Query(t.Context(), c, ep, selectQuote, q)
	if !errors.Is(err, model.ErrTimeUncertain) || len(result.Records) != 1 || result.Records[0].Value.At != nil {
		t.Fatal(result, err)
	}
	if _, err = index.MissingMinutes(q.QuoteRequest, result, expected); !errors.Is(err, model.ErrTimeUncertain) {
		t.Fatal(err)
	}
}

func TestIndexRollingDays(t *testing.T) {
	q := index.QuoteRequest{ID: model.InstrumentID{Market: "CN", Venue: "XSHG", Asset: "index", Code: "000300"}, Publisher: "沪深两所"}
	today, err := model.DateAt(time.Now(), "Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}
	const head = `{"ok":true,"source":"test","tier":"free","endpoint":"kline",`
	const row = `{"date":"2024-01-02","last":3000.11,"open":3000.01,"high":3001,"low":3000,"volume":"428","amount":"120","turnover":0}`
	current := strings.Replace(row, "2024-01-02", string(today), 1)
	query := func(body string) (model.Result[index.ReportedQuote], error) {
		t.Helper()
		calls := 0
		tr := overseasTransport(func(req *http.Request) (*http.Response, error) {
			calls++
			if calls > 1 || req.Method != "GET" || req.URL.String() != "https://api.ashareapi.com/v1/kline?code=sh000300&count=2&period=day" || req.Header.Get("Authorization") != "" || req.Header.Get("X-API-Key") != "" {
				t.Fatal("未授权请求")
			}
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(head + body))}, nil
		})
		c, e := a.NewClient(a.Config{Transport: tr, Products: []a.Product{a.IndexRollingDays}}, gc.WithEnvironment(gc.Server|gc.Scheduled))
		if e != nil {
			t.Fatal(e)
		}
		for _, id := range []model.InstrumentID{
			{Market: "CN", Venue: "XSHE", Asset: "index", Code: "000001"},
			{Market: "CN", Venue: "XSHG", Asset: "stock", Code: "000300"},
			{Market: "CN", Venue: "XSHG", Asset: "index", Code: "600001"},
		} {
			if _, e := gc.Query(t.Context(), c, index.RollingDaysEndpoint(), selectQuote, index.QuoteRequest{ID: id, Publisher: q.Publisher}); e == nil || calls != 0 {
				t.Fatal("错误指数")
			}
		}
		if _, e := gc.Query(t.Context(), c, index.ReportedQuoteEndpoint(), selectQuote, q); e == nil || calls != 0 {
			t.Fatal("匿名日线扩大授权")
		}
		return gc.Query(t.Context(), c, index.RollingDaysEndpoint(), selectQuote, q)
	}
	got, e := query(`"data":[` + current + "," + row + `]}`)
	if len(got.Records) != 2 || !errors.Is(e, model.ErrTimeUncertain) || !errors.Is(e, index.ErrUnverifiedTurnover) || got.Meta.Delay != nil {
		t.Fatal(got, e)
	}
	v, w := got.Records[0].Value, got.Records[1].Value
	if v.VolumeUnit != model.UnitShare || w.VolumeUnit != model.UnitLot || v.AmountUnit != model.UnitCurrency || v.Date != today || v.RawVolume.String() != "428" || v.Echoed || v.At != nil || v.PreviousClose != nil || v.FreshnessAt(v.Received.Time(), time.Hour) != index.FreshnessUnknown || w.FreshnessAt(w.Received.Time(), time.Hour) != index.Stale {
		t.Fatal(v, w)
	}
	if _, _, e = v.Change(4, model.RoundHalfEven); !errors.Is(e, model.ErrNotCovered) {
		t.Fatal(e)
	}
	got, e = query(`"retry_after_s":15,"stale":true,"reason":"internal-raw-text","data":[{"date":"2024-01-03","code":"other"},` + row + `]}`)
	if len(got.Records) != 1 || !errors.Is(e, model.ErrRateLimited) || !errors.Is(e, model.ErrProtocol) || got.Records[0].Value.RollingRank != 2 || got.Records[0].Value.Reason != "other" || got.Records[0].Value.VolumeUnit != "" {
		t.Fatal(got, e)
	}
	if got, e = query(`"data":[` + row + "," + row + `]}`); len(got.Records) != 0 || !errors.Is(e, model.ErrInvalidTime) {
		t.Fatal(got, e)
	}
	if got, e = query(`"data":[]}`); got.Completeness != model.NotCovered || !errors.Is(e, model.ErrNotCovered) {
		t.Fatal(got, e)
	}
}
