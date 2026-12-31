package tickflow_test

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/providertest"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	tf "github.com/SisyphusSQ/guanchao-go/v2/tickflow"
)

func TestIntradayAccount(t *testing.T) {
	const body = `{"data":{"timestamp":[1704159000000,1704159060000],"open":[10,10.3],"high":[11,10.6],"low":[9,10],"close":[10.3,10.50],"volume":[0,1],"amount":[0,1.2e3]}}`
	for _, tc := range []struct {
		name, body string
		status     int
		want       error
		n          int
	}{
		{"price", body, 200, model.ErrUnitMismatch, 2},
		{"fractional-volume", strings.Replace(body, "[0,1]", "[0,1.25]", 1), 200, model.ErrInvalidValue, 1},
		{"bad-price", strings.Replace(body, "10.50", "11.50", 1), 200, model.ErrInvalidValue, 1},
		{"future", strings.Replace(body, "1704159060000", "4102466400000", 1), 200, model.ErrInvalidTime, 1},
		{"foreign", strings.Replace(body, `"timestamp"`, `"symbol":"000008.SH","timestamp"`, 1), 200, model.ErrProtocol, 0},
		{"misaligned", strings.Replace(body, "[0,1]", "[0]", 1), 200, model.ErrProtocol, 0},
		{"empty", `{"data":{}}`, 200, model.ErrNotCovered, 0},
		{"denied", "", 403, model.ErrUnauthorized, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := reply(tc.body)
			r.Status = tc.status
			rec := providertest.NewRecorder(time.Time{}, r)
			cfg := tf.StockAccountConfig{Token: gc.NewTokenSource(gc.AccessToken{Value: "fixture-only"}, nil), ConfirmedCNY: []model.InstrumentID{sz},
				Transport: transport(func(req *http.Request) (*http.Response, error) {
					if req.Method != "GET" || req.URL.String() != "https://api.tickflow.org/v1/klines/intraday?period=1m&symbol=000008.SZ" || req.Header.Get("X-API-Key") != "fixture-only" {
						t.Fatal("传输越界")
					}
					return rec.RoundTrip(req)
				})}
			c, e := tf.NewIntradayClient(cfg, gc.WithEnvironment(gc.Server|gc.Scheduled))
			if e != nil {
				t.Fatal(e)
			}
			q := stock.IntradayRequest{ID: sz, Days: 1, Currency: model.CurrencyCNY}
			for _, change := range []func(*stock.IntradayRequest){
				func(v *stock.IntradayRequest) { v.ID = sh }, func(v *stock.IntradayRequest) { v.Days = 5 }, func(v *stock.IntradayRequest) { v.Currency = "USD" },
			} {
				bad := q
				change(&bad)
				if _, e := gc.Query(t.Context(), c, stock.IntradayEndpoint(), selected, bad); e == nil || len(rec.Calls()) != 0 {
					t.Fatal("超出已核范围", e)
				}
			}
			if _, err := gc.Query(t.Context(), c, stock.ReportedQuoteEndpoint(), selected, sz); !errors.Is(err, model.ErrUnsupported) || len(rec.Calls()) != 0 {
				t.Fatal(err)
			}
			got, err := gc.Query(t.Context(), c, stock.IntradayEndpoint(), selected, q)
			if !errors.Is(err, tc.want) || len(got.Records) != tc.n || len(rec.Calls()) != 1 {
				t.Fatal(got, err)
			}
			if tc.n == 2 {
				a, b := got.Records[0].Value, got.Records[1].Value
				if !errors.Is(err, model.ErrPartial) || a.Clock != "0930" || a.Date != "2024-01-02" || a.Meaning != stock.MinuteClose || a.Volume.Sign() != 0 || a.Echoed || a.VolumeUnit != "" || a.Average != nil || b.Amount.String() != "1200" || b.Price.String() != "10.50" || b.Received.String() == "" {
					t.Fatal(a, b)
				}
			}
		})
	}
}
