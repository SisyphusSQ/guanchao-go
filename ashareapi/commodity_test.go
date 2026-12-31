package ashareapi_test

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/ashareapi"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

const commodityHead = `{"ok":true,"tier":"free","endpoint":"kline","source":"multi",`
const firstDay = `{"date":"2020-04-20","last":"-37.630","open":"17.80","high":"18.00","low":"-41.00","volume":"15","openInterest":"0"}`
const nextDay = `{"date":"2020-04-21","last":"10.00","open":"6.00","high":"11","low":"6","volume":"3","openInterest":"13"}`

func commodity(t *testing.T, s ashareapi.CommoditySeries, status int, body string) (model.Result[ashareapi.CommodityDay], error) {
	t.Helper()
	calls := 0
	c, e := ashareapi.NewClient(ashareapi.Config{Products: []ashareapi.Product{ashareapi.CommodityBar}, Transport: overseasTransport(func(q *http.Request) (*http.Response, error) {
		calls++
		if status == 0 || calls != 1 || q.Method != "GET" || q.URL.String() != "https://api.ashareapi.com/v1/kline?code="+string(s)+"&count=30&period=day" || q.Header.Get("Authorization") != "" {
			t.Fatal("不应发送或请求越界")
		}
		return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}, gc.WithEnvironment(gc.Server|gc.Scheduled))
	if e != nil {
		t.Fatal(e)
	}
	return gc.Query(t.Context(), c, ashareapi.CommodityEndpoint(), gc.Selection{Source: ashareapi.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}, s)
}
func TestReportedOil(t *testing.T) {
	r, e := commodity(t, ashareapi.WTICrude, 200, commodityHead+`"data":[`+firstDay+","+nextDay+"]}")
	if !errors.Is(e, model.ErrPartial) || !errors.Is(e, ashareapi.ErrUnidentifiedContract) || !errors.Is(e, model.ErrUnitMismatch) || !errors.Is(e, model.ErrTimeUncertain) || len(r.Records) != 2 {
		t.Fatal(r, e)
	}
	v := r.Records[1].Value
	if v.Series != ashareapi.WTICrude || v.Date != "2020-04-20" || v.Last.String() != "-37.630" || v.OpenInterest == nil || v.OpenInterest.Sign() != 0 || v.Echoed || r.Meta.Collected == nil || r.Meta.Delay != nil || v.Reference.Venue != "NYMEX" || v.Reference.Per != "barrel" {
		t.Fatal(v)
	}
	b, err := json.Marshal(r)
	if err != nil || json.Unmarshal(b, &r) != nil {
		t.Fatal(err)
	}
}
func TestCommodityPartial(t *testing.T) {
	row := strings.Replace(nextDay, `"openInterest":"13"`, `"openInterest":null`, 1)
	row = strings.Replace(row, `"volume":"3"`, `"volume":"-1"`, 1)
	r, e := commodity(t, ashareapi.COMEXGold, 200, commodityHead+`"range_capped":{"available_from":"2020-04-21"},"data":[`+row+"]}")
	if !errors.Is(e, gc.ErrTruncated) || !errors.Is(e, model.ErrInvalidValue) || len(r.Records) != 1 || r.Records[0].Value.Volume != nil || r.Records[0].Value.OpenInterest != nil || r.Records[0].Value.Last.String() != "10.00" || r.Records[0].Value.Reference.Per != "troy_ounce" {
		t.Fatal(r, e)
	}
	found := false
	for _, f := range r.Failures {
		if f.Object == "fuGC.openInterest" && f.Coverage.Dates.Start == "2020-04-21" && errors.Is(f.Err, model.ErrNotCovered) {
			found = true
		}
	}
	if !found {
		t.Fatal("未定位缺报日期和字段")
	}
	r, e = commodity(t, ashareapi.COMEXCopper, 200, commodityHead+`"stale":true,"degraded":true,"reason":"secret","data":[`+nextDay+","+nextDay+","+strings.Replace(nextDay, "2020-04-21", "2020-04-22", 1)+"]}")
	if len(r.Records) != 1 || !errors.Is(e, gc.ErrKeyConflict) || r.Records[0].Value.Reference.Per != "pound" || !r.Records[0].Value.ServiceStale || r.Records[0].Value.Reason != "other" {
		t.Fatal(r, e)
	}
}
func TestCommodityRejection(t *testing.T) {
	for _, tc := range []struct {
		status int
		raw    string
		want   error
	}{
		{403, "denied", model.ErrUnauthorized}, {429, "slow", model.ErrRateLimited},
		{200, commodityHead + `"data":[]}`, model.ErrNotCovered},
		{200, commodityHead + `"data":[{"date":"2026-12-29","code":"fuCL","last":"1"}]}`, model.ErrProtocol},
		{200, commodityHead + `"data":[{"date":"2026-12-29","last":null}]}`, model.ErrNotCovered},
		{200, commodityHead + `"data":[` + nextDay + "," + nextDay + "]}", gc.ErrKeyConflict},
	} {
		r, e := commodity(t, ashareapi.COMEXGold, tc.status, tc.raw)
		if !errors.Is(e, tc.want) || r.Empty() || len(r.Records) > 0 {
			t.Fatal(tc, e, r)
		}
	}
	for _, s := range []ashareapi.CommoditySeries{"hf_XAU", "fuCLZ6", "fuGC,fuHG"} {
		if _, e := commodity(t, s, 0, ""); e == nil {
			t.Fatal("未经核实的来源代码不应进入请求")
		}
	}
}

func TestCachedPriceLimit(t *testing.T) {
	for _, reason := range []string{"rate_limited", "upstream_rate_limited", "timeout"} {
		want := reason != "timeout"
		state := `"degraded":true,"reason":"` + reason + `","retry_after_s":90,`
		q, quoteErr := overseas(t, ashareapi.Tencent, 200, priceHead+state+priceRows)
		if errors.Is(quoteErr, model.ErrRateLimited) != want || errors.Is(quoteErr, model.ErrPartial) != want || len(q.Records) != 2 || q.Records[0].Value.Last.Number.String() != "12.50" {
			t.Errorf("quote %s rows=%d err=%v", reason, len(q.Records), quoteErr)
		}
		r, e := commodity(t, ashareapi.WTICrude, 200, commodityHead+state+`"data":[`+nextDay+"]}")
		if errors.Is(e, model.ErrRateLimited) != want || !errors.Is(e, ashareapi.ErrUnidentifiedContract) || len(r.Records) != 1 || r.Records[0].Value.Last.String() != "10.00" {
			t.Errorf("kline %s rows=%d err=%v", reason, len(r.Records), e)
		}
	}
}
