package lixinger_test

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/fund"
	lx "github.com/SisyphusSQ/guanchao-go/v2/lixinger"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func dailyClient(t *testing.T, q lx.FundDailyQuery, product lx.Product, body string) (*gc.Client, *int) {
	t.Helper()
	n := 0
	c, err := lx.NewClient(lx.Config{Transport: transport(func(r *http.Request) (*http.Response, error) {
		n++
		var x struct {
			Token, StockCode, StartDate, EndDate string
			Limit                                int
		}
		if r.Method != "POST" || r.URL.String() != "https://open.lixinger.com/api/cn/"+string(product) || json.NewDecoder(r.Body).Decode(&x) != nil || x.Token != key || x.StockCode != q.Code || x.StartDate != string(q.Days[0]) || x.EndDate != string(q.Days[len(q.Days)-1]) || x.Limit != q.Limit {
			t.Fatal("净值产品、凭证或期间不符合请求")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"code":1,"data":` + body + `}`))}, nil
	}), Products: []lx.Product{product}, Windows: []gc.HTTPWindow{{Requests: 1, Period: time.Hour}}, Token: gc.NewTokenSource(gc.AccessToken{Value: key}, nil)}, gc.WithEnvironment(gc.Server|gc.Scheduled))
	if err != nil {
		t.Fatal(err)
	}
	return c, &n
}
func TestFundNetValue(t *testing.T) {
	q := lx.FundDailyQuery{Code: "000001", Days: []model.Date{"2025-01-01", "2025-01-03", "2025-01-04"}, Currency: "CNY", Limit: 4}
	c, n := dailyClient(t, q, lx.FundNetValues, `[{"date":"2025-01-04","stockCode":"000002","netValue":5},{"date":"2025-01-03","netValue":0},{"date":"2025-01-02","netValue":1.3},{"date":"2024-12-31T16:00:00Z","netValue":1.20,"backwardComplexFactor":1.1,"totalNetValue":3}]`)
	bad := q
	bad.Days = []model.Date{"2015-01-01", "2025-01-02"}
	if _, err := gc.Query(t.Context(), c, lx.FundNetValueEndpoint(), sel, bad); !errors.Is(err, model.ErrInvalidRequest) || *n != 0 {
		t.Fatal(err, *n)
	}
	if _, err := gc.Query(t.Context(), c, lx.FundTotalNetValueEndpoint(), sel, q); err == nil || *n != 0 {
		t.Fatal(err, *n)
	}
	r, err := gc.Query(t.Context(), c, lx.FundNetValueEndpoint(), sel, q)
	if *n != 1 || len(r.Records) != 2 || !errors.Is(err, gc.ErrTruncated) || !errors.Is(err, fund.MissingNAV) || !errors.Is(err, fund.InvalidNAV) || !errors.Is(err, model.ErrProtocol) {
		t.Fatal(*n, r, err)
	}
	v := r.Records[0].Value
	if v.Unit.String() != "1.20" || v.Code != q.Code || v.Echoed || v.Day != q.Days[0] || v.Cumulative != nil || v.BackwardComplexFactor.String() != "1.1" || r.Meta.Collected == nil || r.Records[1].Value.Unit.Sign() != 0 {
		t.Fatal(v, r)
	}
}
func TestCumulativeNetValue(t *testing.T) {
	q := lx.FundDailyQuery{Code: "001002", Days: []model.Date{"2025-01-03"}, Currency: "USD", Limit: 5}
	for _, test := range []struct {
		body string
		want error
		n    int
	}{
		{`[]`, model.ErrNotCovered, 0},
		{`[{"date":"2025-01-03","totalNetValue":null}]`, fund.MissingNAV, 1},
		{`[{"date":"2025-01-03","totalNetValue":3},{"date":"2025-01-03","totalNetValue":4}]`, model.ErrVersionConflict, 2},
		{`[{"date":"2025-01-03","netValue":9,"stockCode":"001002","totalNetValue":3.5}]`, nil, 1},
	} {
		c, n := dailyClient(t, q, lx.FundTotalNetValues, test.body)
		r, err := gc.Query(t.Context(), c, lx.FundTotalNetValueEndpoint(), sel, q)
		if *n != 1 || !errors.Is(err, test.want) || len(r.Records) != test.n {
			t.Fatal(err, r)
		}
		if test.want == nil {
			v := r.Records[0].Value
			if !v.Echoed || v.Currency != "USD" || v.Cumulative.String() != "3.5" || v.Unit != nil {
				t.Fatal(v)
			}
		}
	}
}
