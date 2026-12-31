package quantsonar_test

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/fund"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	qs "github.com/SisyphusSQ/guanchao-go/v2/quantsonar"
)

func TestETFSizeBalances(t *testing.T) {
	const rows = `[
	{"trade_date":"20241230","symbol":"510300.SH","exchange":"SSE","total_share":1.25,"total_size":2,"nav":1.6,"close":1.5},
	{"trade_date":"20241231","symbol":"510300.SH","exchange":"SSE","total_share":null,"total_size":3},
	{"trade_date":"20241231","symbol":"510300.SH","exchange":"SZSE","total_share":2,"total_size":3}
	]`
	n := 0
	c, err := qs.NewClient(qs.Config{Products: []qs.Product{qs.ETFSizes}, Token: gc.NewTokenSource(gc.AccessToken{Value: secret}, nil), Transport: transport(func(r *http.Request) (*http.Response, error) {
		n++
		if r.Method != "GET" || r.URL.Path != "/v1/etf/share-size" || r.Header.Get("X-API-Key") != secret || r.URL.Query().Encode() != "end_date=20241231&exchange=SSE&start_date=20241230&symbol=510300.SH" {
			t.Fatal("ETF 权限或期间不符")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(rows))}, nil
	})}, gc.WithEnvironment(gc.Server|gc.Scheduled))
	if err != nil {
		t.Fatal(err)
	}
	q := qs.ETFDailyQuery{ID: model.InstrumentID{Market: "CN", Venue: "XSHG", Asset: model.AssetETF, Code: "510300"}, Days: []model.Date{"2024-12-30", "2024-12-31"}, Currency: "USD"}
	if _, err = gc.Query(t.Context(), c, qs.ETFSizeEndpoint(), selection, q); !errors.Is(err, model.ErrUnsupported) || n != 0 {
		t.Fatal(err, n)
	}
	q.Currency = "CNY"
	r, err := gc.Query(t.Context(), c, qs.ETFSizeEndpoint(), selection, q)
	if !errors.Is(err, model.ErrProtocol) || !errors.Is(err, fund.ErrMissingSize) || n != 1 || len(r.Records) != 2 {
		t.Fatal(err, r)
	}
	v := r.Records[0].Value
	if v.Shares.Unit != model.UnitTenThousandFundShares || v.Assets.Unit != model.UnitTenThousand || v.Assets.Currency != "CNY" || v.NAV.Number.String() != "1.6" || v.Close.Number.String() != "1.5" || r.Records[1].Value.Shares.Number != nil {
		t.Fatal(v)
	}
}
