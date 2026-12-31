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

func TestETFPortfolioDatesAndDenominators(t *testing.T) {
	const rows = `[
        {"symbol":"159915.SZ","ann_date":"20250121","end_date":"20241231","con_symbol":"000001.SZ","amount":1230,"mkv":3456.78,"stk_mkv_ratio":1.23,"stk_float_ratio":0.0123},
        {"symbol":"159915.SZ","ann_date":"20250121","end_date":"20240930","con_symbol":"000001.SZ","amount":null,"mkv":0},
        {"symbol":"159915.SZ","ann_date":"20250122","end_date":"20241231","con_symbol":"000002.SZ"},
        {"symbol":"159915.SZ","ann_date":"20250121","end_date":"20250331","con_symbol":"000003.SZ"},
        {"symbol":"159915.SH","ann_date":"20250121","end_date":"20241231","con_symbol":"000004.SZ"}
    ]`
	n := 0
	c, err := qs.NewClient(qs.Config{Products: []qs.Product{qs.ETFPortfolios}, Token: gc.NewTokenSource(gc.AccessToken{Value: secret}, nil), Transport: transport(func(r *http.Request) (*http.Response, error) {
		n++
		if r.Method != "GET" || r.URL.Path != "/v1/etf/portfolio" || r.Header.Get("X-API-Key") != secret || r.URL.Query().Encode() != "ann_date=20250121&symbol=159915.SZ" {
			t.Fatal("ETF 权限或日期错误")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(rows))}, nil
	})}, gc.WithEnvironment(gc.Server|gc.Scheduled))
	if err != nil {
		t.Fatal(err)
	}
	q := qs.ETFPortfolioQuery{ID: model.InstrumentID{Market: "CN", Venue: "XSHE", Asset: model.AssetETF, Code: "159915"}, Currency: "USD", Announced: "2025-01-21"}
	if _, err = gc.Query(t.Context(), c, qs.ETFPortfolioEndpoint(), selection, q); !errors.Is(err, model.ErrUnsupported) || n != 0 {
		t.Fatal(err, n)
	}
	q.Currency = "CNY"
	r, err := gc.Query(t.Context(), c, qs.ETFPortfolioEndpoint(), selection, q)
	if n != 1 || len(r.Records) != 2 || !errors.Is(err, model.ErrPartial) || !errors.Is(err, model.ErrInvalidTime) || !errors.Is(err, model.ErrProtocol) || !errors.Is(err, model.ErrUnitMismatch) || errors.Is(err, model.ErrVersionConflict) {
		t.Fatal(n, r, err)
	}
	a, b := r.Records[0].Value, r.Records[1].Value
	if a.ID != q.ID || a.Announced != q.Announced || a.PeriodEnd != "2024-12-31" || a.Constituent != "000001.SZ" || a.Quantity.Unit != model.UnitShare || a.Quantity.Number.String() != "1230" || a.MarketValue.Currency != "CNY" || a.MarketValue.Number.String() != "3456.78" || a.StockValueRatio.String() != "1.23" || a.FloatRatio.String() != "0.0123" || b.Quantity.Number != nil || b.MarketValue.Number.Sign() != 0 || b.FloatRatio != nil {
		t.Fatal(a, b)
	}
}
