package ashareapi_test

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/ashareapi"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func queryBreadth(t *testing.T, payload string) (model.Result[ashareapi.ReportedBreadth], error) {
	t.Helper()
	return groupedBreadth(t, `[[{"涨停":"91"}]]`, payload)
}

func groupedBreadth(t *testing.T, tables, payload string) (model.Result[ashareapi.ReportedBreadth], error) {
	t.Helper()
	tr := dayTransport(func(r *http.Request) (*http.Response, error) {
		if r.Method != "GET" || r.URL.String() != "https://api.ashareapi.com/v1/changedist" || r.Header.Get("Authorization") != "" {
			t.Fatal("广度请求应匿名且无参数")
		}
		body := `{"ok":true,"endpoint":"changedist","source":"multi","tier":"free","data":"不能用正文补数","tables":` + tables + `,` + payload + `}`
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	c, e := ashareapi.NewClient(ashareapi.Config{Products: []ashareapi.Product{ashareapi.MarketBreadth}, Transport: tr}, gc.WithEnvironment(gc.Server|gc.Scheduled))
	if e != nil {
		t.Fatal(e)
	}
	return gc.Query(t.Context(), c, ashareapi.BreadthEndpoint(), selectQuote, ashareapi.BreadthQuery{})
}

func TestBreadthReport(t *testing.T) {
	r, e := queryBreadth(t, `"structured":[{"上涨":"2"},{"上涨占比":"50%"},{"下跌":"1"},{"停牌":"0"},{"平盘":"1"},{"涨停":"1"},{"跌停":"0"}]`)
	if !errors.Is(e, model.ErrPartial) || !errors.Is(e, model.ErrTimeUncertain) || !errors.Is(e, ashareapi.ErrBreadthCoverage) || len(r.Records) != 1 || len(r.Failures) != 2 || r.Meta.Collected == nil || r.Meta.Coverage.Dates != nil || r.Meta.Precision != model.PrecisionUnknown {
		t.Fatal(r, e)
	}
	v := r.Records[0].Value
	if v.Upstream != "multi" || v.Zone != "Asia/Shanghai" || *v.Up != 2 || *v.Down != 1 || *v.Halted != 0 || *v.Flat != 1 || *v.LimitUp != 1 || *v.LimitDown != 0 || v.UpPercent.Unit != model.UnitPercent || v.UpPercent.Number.String() != "50" {
		t.Fatal(v)
	}
}

func TestBreadthGaps(t *testing.T) {
	r, e := queryBreadth(t, `"degraded":true,"stale":true,"stale_age_s":40,"reason":"secret","retry_after_s":30,"structured":[{"上涨":"4","上涨占比":"101%","下跌":4,"平盘":"-1","停牌":null,"跌停":"0"},{"上涨":"2","other":"secret"}]`)
	if !errors.Is(e, model.ErrData) || !errors.Is(e, gc.ErrKeyConflict) || !errors.Is(e, model.ErrProtocol) || len(r.Records) != 1 {
		t.Fatal(e, r)
	}
	v := r.Records[0].Value
	if v.Up != nil || v.UpPercent != nil || v.Down != nil || v.Flat != nil || v.Halted != nil || v.LimitUp != nil || *v.LimitDown != 0 || !v.ServiceStale || !v.Degraded || *v.ServiceAge != 40*time.Second || *v.RetryAfter != 30*time.Second || v.Reason != "other" {
		t.Fatal(v)
	}
	if b, err := json.Marshal(r); err != nil || strings.Contains(string(b), "secret") {
		t.Fatal("未能安全编码")
	}
	if r, e = queryBreadth(t, `"structured":[]`); r.Completeness != model.NotCovered || !errors.Is(e, model.ErrNotCovered) {
		t.Fatal(e, r)
	}
	if _, e = queryBreadth(t, `"structured":[],"retry_after_s":20`); !errors.Is(e, model.ErrRateLimited) {
		t.Fatal(e)
	}
	if r, e = queryBreadth(t, `"structured":[{"上涨":"--"}]`); r.Completeness != model.Failed || !errors.Is(e, model.ErrData) {
		t.Fatal(e, r)
	}
}

func TestBreadthGroupBudget(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		calls := 0
		row := `{"区间":"0%","家数":"2"}`
		body := `{"ok":true,"endpoint":"changedist","source":"report","tier":"free","structured":[{"上涨":"2"}],"tables":[[{"上涨":"2"}],[` + strings.Repeat(row+",", 27) + row + `]]}`
		tr := dayTransport(func(*http.Request) (*http.Response, error) {
			calls++
			return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
		})
		c, err := ashareapi.NewClient(ashareapi.Config{Products: []ashareapi.Product{ashareapi.MarketBreadth}, Transport: tr})
		if err != nil {
			t.Fatal(err)
		}
		read := func() error {
			_, err := gc.Query(t.Context(), c, ashareapi.BreadthEndpoint(), selectQuote, ashareapi.BreadthQuery{})
			return err
		}
		// 一个摘要和两张表合计 30 行，66 次后余量只够 20 行。
		for i := range 66 {
			if err := read(); !errors.Is(err, ashareapi.ErrBreadthCoverage) {
				t.Fatal(i, err)
			}
			time.Sleep(36 * time.Second)
		}
		if err := read(); !errors.Is(err, model.ErrQuota) || calls != 66 {
			t.Fatalf("第 67 次应在发送前拒绝，实发 %d，错误 %v", calls, err)
		}
	})
}

func TestBreadthBuckets(t *testing.T) {
	const summary = `"structured":[{"上涨":"5"}]`
	tables := `[[{"上涨":"91","涨停":"4"}],[{"区间":"平盘","家数":"0"},{"区间":"缺列"},{"区间":"负数","家数":"-1"},{"区间":"上涨","家数":"5"}]]`
	r, err := groupedBreadth(t, tables, summary)
	if !errors.Is(err, model.ErrData) || !errors.Is(err, ashareapi.ErrBreadthCoverage) || len(r.Records) != 1 {
		t.Fatal(r, err)
	}
	v := r.Records[0].Value
	if *v.Up != 5 || v.LimitUp != nil || len(v.Buckets) != 2 || v.Buckets[0].Range != "平盘" || v.Buckets[0].Count != 0 || v.Buckets[1] != (ashareapi.BreadthBucket{Table: 2, Row: 4, Range: "上涨", Count: 5}) {
		t.Fatal(v)
	}
	r, err = groupedBreadth(t, `{"unexpected":true}`, summary)
	if !errors.Is(err, model.ErrProtocol) || len(r.Records) != 1 || *r.Records[0].Value.Up != 5 || len(r.Records[0].Value.Buckets) != 0 {
		t.Fatal(r, err)
	}
}

func TestBreadthSeparateTables(t *testing.T) {
	row := `{"区间":"平盘","家数":"3"}`
	r, err := groupedBreadth(t, "[["+row+"]]", `"structured":[]`)
	if !errors.Is(err, model.ErrPartial) || len(r.Records) != 1 || len(r.Records[0].Value.Buckets) != 1 || r.Records[0].Value.Flat != nil {
		t.Fatal(r, err)
	}
	r, err = groupedBreadth(t, `[{},[`+row+`]]`, `"structured":[]`)
	if !errors.Is(err, model.ErrProtocol) || len(r.Records) != 1 || len(r.Records[0].Value.Buckets) != 1 || r.Records[0].Value.Buckets[0].Table != 2 {
		t.Fatal(r, err)
	}
	large := "[[" + strings.Repeat(row+",", 29) + row + "]]"
	r, err = groupedBreadth(t, large, `"structured":[{"上涨":"1"}]`)
	if !errors.Is(err, model.ErrProtocol) || len(r.Records) != 0 {
		t.Fatal(r, err)
	}
}
