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

func etfClient(t *testing.T, query string, rows ...string) (*gc.Client, *int) {
	t.Helper()
	n := 0
	c, err := qs.NewClient(qs.Config{
		Products: []qs.Product{qs.ETFs, qs.Dividends}, Token: gc.NewTokenSource(gc.AccessToken{Value: secret}, nil),
		Transport: transport(func(r *http.Request) (*http.Response, error) {
			n++
			if r.Method != "GET" || r.URL.Path != "/v1/etf/basic" || r.Header.Get("X-API-Key") != secret || r.URL.Query().Encode() != query {
				t.Fatal("ETF 交易所、代码或凭据不符")
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("[" + strings.Join(rows, ",") + "]"))}, nil
		}),
	}, gc.WithEnvironment(gc.Server|gc.Scheduled))
	if err != nil {
		t.Fatal(err)
	}
	return c, &n
}

func TestETFStatus(t *testing.T) {
	q := qs.ETFQuery{Venue: model.VenueXSHG, Code: "510300", Status: "P"}
	c, n := etfClient(t, "exchange=SSE&list_status=P&symbol=510300.SH", `{"symbol":"510300.SH","exchange":"SH","list_status":"P","cname":"示例","index_code":"000300.SH","setup_date":"20120504","mgt_fee":0.150,"extra":0}`)
	for _, bad := range []qs.ETFQuery{{Venue: "BJSE"}, {Venue: "XSHG", Code: "510300.SH"}, {Venue: "XSHE", Status: "p"}} {
		if _, err := gc.Query(t.Context(), c, qs.ETFEndpoint(), selection, bad); err == nil || *n != 0 {
			t.Fatal(err)
		}
	}
	r, err := gc.Query(t.Context(), c, qs.ETFEndpoint(), selection, q)
	if !errors.Is(err, qs.ErrETFStatus) || !errors.Is(err, model.ErrPartial) || len(r.Records) != 1 || *n != 1 || r.Meta.Collected == nil {
		t.Fatal(err, r)
	}
	v := r.Records[0].Value
	if v.Status != "P" || v.Name != "示例" || v.ManagementFee.String() != "0.150" || v.Setup != "2012-05-04" || v.Listed != "" || v.ID.Asset != model.AssetETF || v.IndexCode != "000300.SH" {
		t.Fatal(v)
	}
	if _, err := json.Marshal(r); err != nil {
		t.Fatal(err)
	}
}

func TestETFByVenue(t *testing.T) {
	const a = `{"symbol":"159919.SZ","exchange":"SZ","list_status":"L","extname":"示例"}`
	const b = `{"symbol":"159920.SZ","exchange":"SZ","list_status":"D","extname":"示例"}`
	c, _ := etfClient(t, "exchange=SZSE", a, b, strings.Replace(a, "L", "D", 1), strings.Replace(b, ".SZ", ".SH", 1))
	q := qs.ETFQuery{Venue: model.VenueXSHE}
	r, err := gc.Query(t.Context(), c, qs.ETFEndpoint(), selection, q)
	if !errors.Is(err, gc.ErrKeyConflict) || !errors.Is(err, model.ErrProtocol) || !errors.Is(err, qs.ErrUnverifiedETFs) || len(r.Records) != 1 || r.Records[0].Value.ID.Code != "159920" {
		t.Fatal(err, r)
	}
	q.Code = "159919"
	for _, tc := range []struct {
		row  string
		want error
	}{
		{a, nil}, {"", model.ErrNotCovered}, {b, model.ErrProtocol}, {strings.Replace(a, `"exchange":"SZ"`, `"exchange":"SZSE"`, 1), model.ErrProtocol},
		{strings.Replace(a, `"exchange"`, `"symbol":"159919.SZ","exchange"`, 1), model.ErrProtocol},
	} {
		c, _ = etfClient(t, "exchange=SZSE&symbol=159919.SZ", tc.row)
		result, err := gc.Query(t.Context(), c, qs.ETFEndpoint(), selection, q)
		if !errors.Is(err, tc.want) || tc.want == nil && len(result.Records) != 1 {
			t.Fatal(err, result)
		}
	}
}
