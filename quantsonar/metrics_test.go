package quantsonar_test

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	qs "github.com/SisyphusSQ/guanchao-go/v2/quantsonar"
)

func metricClient(t *testing.T, p qs.Product, wantPath, key, day, body string) *gc.Client {
	t.Helper()
	c, err := qs.NewClient(qs.Config{Products: []qs.Product{p}, Token: gc.NewTokenSource(gc.AccessToken{Value: secret}, nil), Transport: transport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != wantPath || r.URL.Query().Get("symbol") != "600000.SH" || r.URL.Query().Get(key) != day || r.Header.Get("X-API-Key") != secret {
			t.Fatal("路由、日期或身份失配")
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}, gc.WithEnvironment(gc.Server|gc.Scheduled))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestIndicatorUnits(t *testing.T) {
	q := qs.IndicatorQuery{ID: requested.ID, PeriodEnd: "2025-03-31", ConfirmedCNY: true}
	body := `[{"symbol":"600000.SH","end_date":"20250331","ann_date":"20250425","eps":-1.2,"gross_margin":-4.53,"grossprofit_margin":-2.4,"cash_ratio":0,"roe":null},{"symbol":"600000.SH","end_date":"20250331","ann_date":"20250519","eps":-1.02,"future":22}]`
	c := metricClient(t, qs.Indicators, "/v1/financials/indicators", "period", "20250331", body)
	r, err := gc.Query(t.Context(), c, qs.IndicatorEndpoint(), selection, q)
	if err != nil || len(r.Records) != 2 || r.Records[1].Value.Announced != "2025-05-19" || r.Records[0].Value.Announced != "2025-04-25" {
		t.Fatal(err, r)
	}
	fields := r.Records[0].Value.Fields
	if fields["eps"].Number.String() != "-1.2" || fields["eps"].Currency != model.CurrencyCNY || fields["gross_margin"].Unit != model.UnitTenThousand || fields["grossprofit_margin"].Unit != model.UnitPercent || fields["roe"].Missing != model.MissingEmpty || fields["cash_ratio"].Number.Sign() != 0 {
		t.Fatal(fields)
	}
	if _, ok := fields["roic"]; ok {
		t.Fatal("缺列被补值")
	}
	if _, err = json.Marshal(r); err != nil {
		t.Fatal(err)
	}
}

const market = `{"symbol":"600000.SH","trade_date":"20250919","pe":13,"pe_ttm":12.55,"pb":null,"total_share":912345.7,"free_share":300,"total_mv":9.007199254740993e15,"dv_ttm":0.123}`

func TestMarketMetrics(t *testing.T) {
	c := metricClient(t, qs.Fundamentals, "/v1/market/fundamentals", "trade_date", "20250919", "["+market+"]")
	q := qs.FundamentalQuery{ID: requested.ID, TradeDate: "2025-09-19", ConfirmedCNY: true}
	r, err := gc.Query(t.Context(), c, qs.FundamentalEndpoint(), selection, q)
	if err != nil || len(r.Records) != 1 || r.Meta.Collected == nil || r.Meta.Coverage.Dates.Start != q.TradeDate {
		t.Fatal(err, r)
	}
	v := r.Records[0].Value
	a := v.Fields
	if v.PeriodEnd != "" || v.TradeDate != q.TradeDate || a["pe"].Number.String() != "13" || a["pe_ttm"].Number.String() != "12.55" || a["free_share"].Unit != model.UnitTenThousandShares || a["total_mv"].Unit != model.UnitTenThousand || a["total_mv"].Number.String() != "9007199254740993" || a["dv_ttm"].Unit != model.UnitPercent || a["pb"].Missing != model.MissingEmpty {
		t.Fatal(v)
	}
}

func TestMetricIsolation(t *testing.T) {
	q := qs.FundamentalQuery{ID: requested.ID, TradeDate: "2025-09-19", ConfirmedCNY: true}
	for _, tc := range []struct {
		data    string
		want    error
		records int
	}{
		{market + "," + market, gc.ErrKeyConflict, 2},
		{market + "," + strings.Replace(market, "SH", "SZ", 1), model.ErrProtocol, 1},
		{strings.Replace(market, "20250919", "20250918", 1), model.ErrProtocol, 0},
		{strings.Replace(market, `"pe":13`, `"pe":"13"`, 1), model.ErrProtocol, 0},
		{`{"symbol":"600000.SH","trade_date":"20250919","other":5}`, model.ErrProtocol, 0},
		{"", model.ErrNotCovered, 0},
	} {
		c := metricClient(t, qs.Fundamentals, "/v1/market/fundamentals", "trade_date", "20250919", "["+tc.data+"]")
		r, err := gc.Query(t.Context(), c, qs.FundamentalEndpoint(), selection, q)
		if !errors.Is(err, tc.want) || len(r.Records) != tc.records {
			t.Fatal(err, r)
		}
	}
	c := metricClient(t, qs.Fundamentals, "never", "", "", "")
	q.ConfirmedCNY = false
	if _, err := gc.Query(t.Context(), c, qs.FundamentalEndpoint(), selection, q); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal(err)
	}
	_, err := gc.Query(t.Context(), c, qs.IndicatorEndpoint(), selection, qs.IndicatorQuery{ID: q.ID, PeriodEnd: "2025-03-31", ConfirmedCNY: true})
	if err == nil {
		t.Fatal("未选产品")
	}
}
