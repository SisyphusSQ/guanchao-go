package ashareapi_test

import (
	"encoding/json"
	"errors"
	gc "github.com/SisyphusSQ/guanchao-go/v2"
	a "github.com/SisyphusSQ/guanchao-go/v2/ashareapi"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

const (
	boardCode = "pt01801085"
	boardRow  = `{"date":"2024-07-22","open":"100","low":"99.11","high":"101","last":"100.20","volume":"12.25","amount":"12495","turnover":"0.15"}`
)

func sectorClient(t *testing.T, product a.Product, body string) (*gc.Client, *int) {
	t.Helper()
	sent := 0
	tr := dayTransport(func(r *http.Request) (*http.Response, error) {
		sent++
		q := r.URL.Query()
		if r.Method != "GET" || r.Header.Get("Authorization") != "" || q.Get("code") != boardCode {
			t.Fatal("请求、凭据或板块代码错误")
		}
		if product == a.SectorQuote {
			if r.URL.Path != "/v1/quote" || len(q) != 1 {
				t.Fatal("快照路径错误")
			}
		} else if r.URL.Path != "/v1/kline" || q.Get("period") != "day" || q.Get("start") != "2024-07-22" || q.Get("end") != "2024-07-24" || q.Get("count") != "3" {
			t.Fatal("日线范围错误")
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	c, err := a.NewClient(a.Config{Products: []a.Product{product}, Transport: tr}, gc.WithEnvironment(gc.Server|gc.Scheduled))
	if err != nil {
		t.Fatal(err)
	}
	return c, &sent
}

func TestSectorDaily(t *testing.T) {
	newer := strings.Replace(boardRow, "07-22", "07-24", 1)
	c, sent := sectorClient(t, a.SectorDaily, `{"ok":true,"tier":"free","source":"test","endpoint":"kline","range_capped":{"available_from":"2024-07-22"},"data":[`+newer+`,`+boardRow+`]}`)
	q := a.SectorDays{Code: boardCode, Days: []model.Date{"2024-07-22", "2024-07-23", "2024-07-24"}}
	for _, bad := range []a.SectorDays{{Code: "BK001.DC", Days: q.Days}, {Code: boardCode}, {Code: boardCode, Days: []model.Date{"2024-07-22", "2024-08-21"}}, {Code: boardCode, Days: []model.Date{"2024-07-22", "2024-07-22"}}} {
		if _, err := gc.Query(t.Context(), c, a.SectorDailyEndpoint(), selectQuote, bad); !errors.Is(err, model.ErrInvalidRequest) || *sent != 0 {
			t.Fatal(err, *sent)
		}
	}
	r, err := gc.Query(t.Context(), c, a.SectorDailyEndpoint(), selectQuote, q)
	for _, want := range []error{gc.ErrTruncated, model.ErrPartial, a.ErrSectorBasis} {
		if !errors.Is(err, want) {
			t.Fatal(err, r)
		}
	}
	if len(r.Records) != 2 || r.Records[0].Value.Date != q.Days[0] || r.Records[1].Value.Date != q.Days[2] || *sent != 1 || r.Meta.Collected == nil {
		t.Fatal(r, err)
	}
	b := r.Records[0].Value
	if b.Code != boardCode || b.Echoed || b.Product != a.SectorDaily || b.VolumeLots.String() != "12.25" || b.AmountYuan.String() != "12495" || b.TurnoverPercent.String() != "0.15" || b.Last.String() != "100.20" {
		t.Fatal(b)
	}
	for _, f := range r.Failures {
		if f.Object == "day" && f.Coverage.Dates.Start == q.Days[1] {
			return
		}
	}
	t.Fatal("缺日未按预期交易日定位")
}

func TestSectorDailyIsolation(t *testing.T) {
	const lastOnly = `{"date":"2024-07-24","last":"1.50","volume":"-1","code":"pt01801085"}`
	c, _ := sectorClient(t, a.SectorDaily, `{"ok":true,"tier":"free","source":"test","endpoint":"kline","data":[`+boardRow+`,`+boardRow+`,{"date":"2024-07-23","code":"pt01801081"},`+lastOnly+`]}`)
	r, err := gc.Query(t.Context(), c, a.SectorDailyEndpoint(), selectQuote, a.SectorDays{Code: boardCode, Days: []model.Date{"2024-07-22", "2024-07-23", "2024-07-24"}})
	if !errors.Is(err, gc.ErrKeyConflict) || !errors.Is(err, model.ErrProtocol) || len(r.Records) != 1 {
		t.Fatal(r, err)
	}
	v := r.Records[0].Value
	if !v.Echoed || v.Last.String() != "1.50" || v.VolumeLots != nil || v.Open != nil {
		t.Fatal(v)
	}
}

func TestSectorQuote(t *testing.T) {
	c, _ := sectorClient(t, a.SectorQuote, strings.Replace(sample, `"data":`, `"stale":true,"stale_age_s":45,"reason":"rate_limited","retry_after_s":90,"data":`, 1))
	r, err := gc.Query(t.Context(), c, a.SectorQuoteEndpoint(), selectQuote, boardCode)
	if !errors.Is(err, model.ErrRateLimited) || !errors.Is(err, model.ErrTimeUncertain) || len(r.Records) != 1 {
		t.Fatal(r, err)
	}
	v := r.Records[0].Value
	if v.Product != a.SectorQuote || v.Date != "2024-07-22" || v.RefreshInterval != 5*time.Minute || !v.ServiceStale || *v.ServiceAge != 45*time.Second || r.Meta.Delay != nil {
		t.Fatal(v)
	}
	for _, bad := range []string{strings.Replace(sample, "2024-07-22", "2024-07-18", 1), strings.Replace(sample, "2024-07-22", "bad", 1), strings.Replace(sample, "2024-07-22", "2024-07-19", 1)} {
		c, _ := sectorClient(t, a.SectorQuote, bad)
		if r, e := gc.Query(t.Context(), c, a.SectorQuoteEndpoint(), selectQuote, boardCode); e == nil || len(r.Records) != 0 {
			t.Fatal("不得替换首条", r, e)
		}
	}
}

const point = `{"code":"pt01801085","time":"0930","price":"102.3","volume":"1234"}`
const minutesHead = `{"ok":true,"endpoint":"minute","source":"test","tier":"standard","data":[`

func TestSectorMinuteDate(t *testing.T) {
	q := a.SectorMinuteQuery{Code: boardCode, Days: 1}
	c := fixtureAccount(t, a.SectorMinute, accountReply{"minute?code=" + boardCode + "&days=1", 200, minutesHead + point + `]}`})
	bad := q
	bad.Days = 3
	if _, e := gc.Query(t.Context(), c, a.SectorMinuteEndpoint(), selectQuote, bad); !errors.Is(e, model.ErrInvalidRequest) {
		t.Fatal(e)
	}
	r, err := gc.Query(t.Context(), c, a.SectorMinuteEndpoint(), selectQuote, q)
	if !errors.Is(err, model.ErrTimeUncertain) || len(r.Records) != 1 || r.Records[0].Value.Date != "" {
		t.Fatal(r, err)
	}
	v := r.Records[0].Value
	if _, e := v.MinuteLabel(); !errors.Is(e, model.ErrTimeUncertain) || v.RawCumulativeVolume.String() != "1234" {
		t.Fatal(v, e)
	}
	if _, e := json.Marshal(r); e != nil {
		t.Fatal(e)
	}
}

func TestSectorMinuteWindows(t *testing.T) {
	p := strings.Replace(point, `{`, `{"date":"2024-12-28",`, 1)
	second := strings.Replace(p, "0930", "0932", 1)
	next := strings.Replace(p, "12-28", "12-29", 1)
	dup := strings.Replace(p, "0930", "0935", 1)
	body := minutesHead + strings.Join([]string{p, second, next, dup, dup, point, strings.Replace(p, "2024-12-28", "2999-01-01", 1), strings.Replace(p, "0930", "2500", 1), strings.Replace(p, "1085", "1081", 1)}, ",") + `]}`
	c := fixtureAccount(t, a.SectorMinute, accountReply{"minute?code=" + boardCode + "&days=5", 200, body})
	r, e := gc.Query(t.Context(), c, a.SectorMinuteEndpoint(), selectQuote, a.SectorMinuteQuery{Code: boardCode, Days: 5})
	for _, err := range []error{model.ErrPartial, model.ErrTimeUncertain, model.ErrProtocol, gc.ErrKeyConflict, model.ErrInvalidTime} {
		if !errors.Is(e, err) {
			t.Fatal(err, r, e)
		}
	}
	if len(r.Records) != 3 || r.Meta.Precision != model.PrecisionMinute {
		t.Fatal(r, e)
	}
	for i, want := range []string{"2024-12-28 01:30", "2024-12-28 01:32", "2024-12-29 01:30"} {
		at, err := r.Records[i].Value.MinuteLabel()
		if err != nil || at.UTC().Format("2006-01-02 15:04") != want {
			t.Fatal(at, err)
		}
	}
}

func TestSectorMinuteAuthorization(t *testing.T) {
	for _, tc := range []struct {
		status int
		body   string
		want   error
	}{{403, "", model.ErrUnauthorized}, {200, strings.Replace(minutesHead, "standard", "trial", 1) + point + `]}`, model.ErrUnauthorized}, {200, minutesHead + `]}`, model.ErrNotCovered}, {429, "", model.ErrRateLimited}} {
		c := fixtureAccount(t, a.SectorMinute, accountReply{"minute?code=" + boardCode + "&days=1", tc.status, tc.body})
		r, err := gc.Query(t.Context(), c, a.SectorMinuteEndpoint(), selectQuote, a.SectorMinuteQuery{Code: boardCode, Days: 1})
		if !errors.Is(err, tc.want) || len(r.Records) != 0 {
			t.Fatal(r, err)
		}
	}
}
