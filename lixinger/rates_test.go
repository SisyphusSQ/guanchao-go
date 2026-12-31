package lixinger_test

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	lx "github.com/SisyphusSQ/guanchao-go/v2/lixinger"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/rate"
)

func macroClient(t *testing.T, p lx.Product, q lx.MacroQuery, code int, body string) *gc.Client {
	t.Helper()
	tr := transport(func(r *http.Request) (*http.Response, error) {
		var req struct {
			Token, AreaCode    string
			StartDate, EndDate model.Date
			MetricsList        []string
			Limit              int
		}
		if r.Method != "POST" || r.URL.String() != "https://open.lixinger.com/api/macro/"+string(p) || r.Header.Get("Authorization") != "" || json.NewDecoder(r.Body).Decode(&req) != nil || req.Token != key || req.AreaCode != "cn" || req.StartDate != q.Dates.Start || req.EndDate != q.Dates.End || !slices.Equal(req.MetricsList, q.Metrics) || req.Limit != q.Limit {
			t.Fatal("宏观产品的身份、授权或查询范围不符")
		}
		return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	c, err := lx.NewClient(lx.Config{Products: []lx.Product{p}, Transport: tr, Token: gc.NewTokenSource(gc.AccessToken{Value: key}, nil), Windows: []gc.HTTPWindow{{Requests: 1, Period: time.Minute}}}, gc.WithEnvironment(gc.Server|gc.Scheduled))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestRateTenors(t *testing.T) {
	for _, tc := range []struct {
		product         lx.Product
		ep              *gc.Endpoint[lx.MacroQuery, lx.ReportedRate]
		metrics, tenors string
	}{
		{lx.InterestRates, lx.InterestRateEndpoint(), "shibor_on shibor_w1 shibor_w2 shibor_m1 shibor_m3 shibor_m6 shibor_m9 shibor_y1 lpr_y1 lpr_y5", "ON 1W 2W 1M 3M 6M 9M 1Y 1Y 5YPlus"},
		{lx.NationalDebt, lx.TreasuryYieldEndpoint(), "tcm_m3 tcm_m6 tcm_y1 tcm_y2 tcm_y3 tcm_y5 tcm_y7 tcm_y10 tcm_y20 tcm_y30", "3M 6M 1Y 2Y 3Y 5Y 7Y 10Y 20Y 30Y"},
	} {
		q := lx.MacroQuery{Dates: ask.Dates, Metrics: strings.Fields(tc.metrics), Limit: 2}
		body := `{"code":1,"data":[{"areaCode":"cn","date":"2025-01-19T16:00:00Z"`
		for _, m := range q.Metrics {
			body += `,"` + m + `":1.234e-2`
		}
		c := macroClient(t, tc.product, q, 200, body+`}]}`)
		r, err := gc.Query(t.Context(), c, tc.ep, sel, q)
		if err != nil || r.Completeness != model.Complete || len(r.Records) != 10 || r.Meta.Collected == nil || r.Meta.Precision != model.PrecisionDate {
			t.Fatal(err, r)
		}
		for i, a := range r.Records {
			v := a.Value
			if v.Product != tc.product || v.Metric != q.Metrics[i] || v.Tenor != strings.Fields(tc.tenors)[i] || v.Zone != "Asia/Shanghai" || v.Date != "2025-01-20" || a.Meta.Coverage.Dates.Start != v.Date || a.Meta.Coverage.Dates.End != v.Date {
				t.Fatal(a)
			}
			switch {
			case tc.product == lx.NationalDebt:
				if v.Family != "treasury" || v.Schedule != nil {
					t.Fatal(v)
				}
			case strings.HasPrefix(v.Metric, "shibor"):
				if v.Family != "Shibor" || v.Schedule.Clock != "11:00" {
					t.Fatal(v)
				}
			default:
				if v.Family != "LPR" || v.Schedule.Clock != "09:00" {
					t.Fatal(v)
				}
			}
			cv, err := v.Percent(model.UnitRatio)
			if err != nil || cv.Validate() != nil || cv.Source.Number.String() != "0.01234" || cv.Normalized.Number.String() != "1.234" {
				t.Fatal(cv, err)
			}
			if _, err = v.Percent(""); !errors.Is(err, model.ErrInvalidUnit) {
				t.Fatal(err)
			}
		}
	}
}

func TestRateOriginalAndMissing(t *testing.T) {
	q := lx.MacroQuery{Dates: model.DateRange{Start: "2019-08-19", End: "2019-08-20"}, Metrics: []string{"lpr_y1", "lpr_y5", "shibor_on", "shibor_m6"}, Limit: 3}
	c := macroClient(t, lx.InterestRates, q, 200, `{"code":1,"data":[
 {"date":"2019-08-19","areaCode":"cn","lpr_y1":0,"lpr_y5":2,"shibor_on":null},
 {"date":"2019-08-20","areaCode":"cn","lpr_y1":"0.02","lpr_y5":0.03,"shibor_on":-0.001,"shibor_m6":0}
 ]}`)
	r, err := gc.Query(t.Context(), c, lx.InterestRateEndpoint(), sel, q)
	if !errors.Is(err, model.ErrNotCovered) || !errors.Is(err, model.ErrProtocol) || !errors.Is(err, rate.ErrTenor) || r.Completeness != model.Partial || len(r.Records) != 4 || len(r.Failures) != 4 {
		t.Fatal(err, r)
	}
	if r.Records[0].Value.Raw.Sign() != 0 || r.Records[1].Value.Schedule.Clock != "09:30" || r.Records[2].Value.Raw.Sign() != -1 {
		t.Fatal(r.Records)
	}
}

func TestMacroFailures(t *testing.T) {
	q := lx.MacroQuery{Dates: ask.Dates, Metrics: []string{"tcm_y5"}, Limit: 2}
	for _, tc := range []struct {
		status int
		data   string
		want   error
	}{
		{403, "null", gc.ErrPermissionDenied}, {429, "null", model.ErrRateLimited},
		{200, "[]", model.ErrNotCovered}, {200, "null", model.ErrProtocol},
		{200, `[{"areaCode":"cn","date":"2025-01-02","tcm_y5":null}]`, model.ErrNotCovered},
		{200, `[{"areaCode":"us","date":"2025-01-02","tcm_y5":1}]`, model.ErrProtocol},
		{200, `[{"date":"2025-01-02","tcm_y5":1}]`, model.ErrProtocol},
		{200, `[{"areaCode":"cn","date":"2025-02-01T16:00:00Z","tcm_y5":1}]`, model.ErrInvalidTime},
		{200, `[{"areaCode":"cn","date":"2025-01-01","tcm_y5":1},{"areaCode":"cn","date":"2024-12-31T16:00:00Z","tcm_y5":2}]`, gc.ErrKeyConflict},
	} {
		c := macroClient(t, lx.NationalDebt, q, tc.status, `{"code":1,"data":`+tc.data+`}`)
		r, err := gc.Query(t.Context(), c, lx.TreasuryYieldEndpoint(), sel, q)
		if !errors.Is(err, tc.want) || len(r.Records) > 0 {
			t.Fatal(tc.want, err, r)
		}
	}
	q.Limit = 1
	c := macroClient(t, lx.NationalDebt, q, 200, `{"code":1,"data":[{"areaCode":"cn","date":"2025-01-01","tcm_y5":1}]}`)
	r, err := gc.Query(t.Context(), c, lx.TreasuryYieldEndpoint(), sel, q)
	if !errors.Is(err, gc.ErrTruncated) || r.Completeness != model.Partial || len(r.Records) != 1 {
		t.Fatal(err, r)
	}
}

func TestMacroNoImplicitAccess(t *testing.T) {
	cfg := lx.Config{Transport: transport(func(*http.Request) (*http.Response, error) { t.Fatal("越权请求"); return nil, nil }), Products: []lx.Product{lx.InterestRates}, Windows: []gc.HTTPWindow{{Requests: 1, Period: time.Minute}}}
	c, err := lx.NewClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	q := lx.MacroQuery{Dates: ask.Dates, Limit: 10, Metrics: []string{"tcm_y5"}}
	if gc.Check(c, lx.TreasuryYieldEndpoint(), sel, q) == nil {
		t.Fatal("利率不可替代国债权限")
	}
	for _, metrics := range [][]string{nil, {"tcm_y5"}, {"shibor_on", "shibor_on"}} {
		q.Metrics = metrics
		if _, err = gc.Query(t.Context(), c, lx.InterestRateEndpoint(), sel, q); !errors.Is(err, model.ErrInvalidRequest) {
			t.Fatal(err)
		}
	}
	q.Metrics = []string{"shibor_on"}
	if _, err = gc.Query(t.Context(), c, lx.InterestRateEndpoint(), sel, q); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatal(err)
	}
}
