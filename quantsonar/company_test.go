package quantsonar_test

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	qs "github.com/SisyphusSQ/guanchao-go/v2/quantsonar"
)

func companyClient(t *testing.T, product qs.Product, path, body string) *gc.Client {
	t.Helper()
	cfg := qs.Config{Products: []qs.Product{product}, Token: gc.NewTokenSource(gc.AccessToken{Value: secret}, nil)}
	cfg.Transport = transport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != path || r.URL.Query().Get("symbol") != "600000.SH" || r.Header.Get("X-API-Key") != secret {
			t.Fatal("请求路由错误")
		}
		if (product == qs.MainBusiness || product == qs.Forecasts || product == qs.ExpressReports) && r.URL.Query().Get("period") != "20251231" {
			t.Fatal("报告期末不符")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	c, err := qs.NewClient(cfg, gc.WithEnvironment(gc.Server|gc.Scheduled))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestCompanyRawReferences(t *testing.T) {
	const data = `{"symbol":"600000.SH","fullname":"Example A","name":"EX","industry":"industry","curr_type":"CNY","exchange":"SSE","list_date":"20070817","list_status":"L"}`
	query := func(body string) (model.Result[qs.StockReference], error) {
		c := companyClient(t, qs.Stocks, "/v1/reference/stocks", body)
		return gc.Query(t.Context(), c, qs.StockReferenceEndpoint(), selection, requested.ID)
	}
	r, err := query("[" + data + "]")
	if err != nil || len(r.Records) != 1 || r.Meta.Collected == nil {
		t.Fatal(r, err)
	}
	v := r.Records[0].Value
	if v.FullName != "Example A" || v.Industry != "industry" || v.Listed != "2007-08-17" || v.Delisted != "" {
		t.Fatal(v)
	}
	if r, err := query("[" + data + "," + data + "]"); !errors.Is(err, gc.ErrKeyConflict) || len(r.Records) != 0 {
		t.Fatal(r, err)
	}
	if r, err := query("[" + strings.Replace(data, "SSE", "SZSE", 1) + "]"); !errors.Is(err, model.ErrProtocol) || len(r.Records) != 0 {
		t.Fatal(r, err)
	}
}

func TestMainBusiness(t *testing.T) {
	const item = `{"symbol":"600000.SH","bz_item":"product A","end_date":"20251231","bz_sales":1.26e8,"bz_cost":null,"bz_profit":-72000.13,"curr_type":"CNY"}`
	c := companyClient(t, qs.MainBusiness, "/v1/financials/main-business", "["+item+","+strings.Replace(item, "20251231", "20241231", 1)+","+strings.Replace(item, "CNY", "", 1)+"]")
	r, err := gc.Query(t.Context(), c, qs.BusinessEndpoint(), selection, qs.BusinessQuery{ID: requested.ID, PeriodEnd: "2025-12-31"})
	if !errors.Is(err, model.ErrPartial) || len(r.Records) != 1 || len(r.Failures) != 2 {
		t.Fatal(r, err)
	}
	v := r.Records[0].Value
	if v.Profit.Number.String() != "-72000.13" || v.Sales.Number.String() != "126000000" || v.Cost.Number != nil || v.Cost.Missing == "" {
		t.Fatal(v)
	}
}
