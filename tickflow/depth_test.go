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

func TestDepthAccount(t *testing.T) {
	const body = `{"data":{"symbol":"000008.SZ","region":"CN","timestamp":1704159000123,
	 "bid_prices":[9,8,7,6,5],"bid_volumes":[7,3,1,19,22],
	 "ask_prices":[10,11,12,13,14],"ask_volumes":[2,4,6,8,10]}}`
	for _, tc := range []struct {
		name, body string
		status     int
		unit       model.Unit
		mult       int64
		want       error
		shares     string
	}{
		{"unknown", body, 200, "", 0, model.ErrUnitMismatch, ""},
		{"unconfirmed-lot", body, 200, model.UnitLot, 0, model.ErrMissingMultiplier, ""},
		{"reported", body, 200, model.UnitShare, 0, nil, "7"},
		{"lot", body, 200, model.UnitLot, 200, nil, "1400"},
		{"short", strings.Replace(strings.Replace(body, "13,14", "13", 1), "8,10", "8", 1), 200, model.UnitShare, 0, stock.ErrBookDepth, "7"},
		{"foreign", strings.Replace(body, "000008.SZ", "600008.SH", 1), 200, "", 0, model.ErrProtocol, ""},
		{"misaligned", strings.Replace(body, "8,10", "8", 1), 200, "", 0, model.ErrProtocol, ""},
		{"reordered", strings.Replace(body, "9,8", "8,9", 1), 200, "", 0, model.ErrData, ""},
		{"denied", "", 403, "", 0, model.ErrUnauthorized, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := reply(tc.body)
			r.Status = tc.status
			rec := providertest.NewRecorder(time.Time{}, r)
			cfg := tf.StockAccountConfig{Token: gc.NewTokenSource(gc.AccessToken{Value: "fixture-only"}, nil), ConfirmedCNY: []model.InstrumentID{sz},
				Transport: transport(func(req *http.Request) (*http.Response, error) {
					if req.Method != "GET" || req.URL.String() != "https://api.tickflow.org/v1/depth?symbol=000008.SZ" || req.Header.Get("X-API-Key") != "fixture-only" {
						t.Fatal("传输越界")
					}
					return rec.RoundTrip(req)
				})}
			c, err := tf.NewDepthClient(tf.DepthConfig{StockAccountConfig: cfg, QuantityUnit: tc.unit, SharesPerLot: tc.mult}, gc.WithEnvironment(gc.Server|gc.Scheduled))
			if err != nil {
				t.Fatal(err)
			}
			ep := stock.ReportedBookEndpoint()
			for _, q := range []stock.ReportedBookRequest{{ID: sz, Currency: "USD"}, {ID: sh, Currency: "CNY"}} {
				if _, e := gc.Query(t.Context(), c, ep, selected, q); e == nil || len(rec.Calls()) != 0 {
					t.Fatal("越界请求", q, e)
				}
			}
			got, err := gc.Query(t.Context(), c, ep, selected, stock.ReportedBookRequest{ID: sz, Currency: "CNY"})
			if !errors.Is(err, tc.want) || len(rec.Calls()) != 1 {
				t.Fatal(got, err)
			}
			if tc.shares == "" && tc.unit == "" && !errors.Is(err, model.ErrUnitMismatch) {
				if len(got.Records) != 0 {
					t.Fatal(got)
				}
				return
			}
			if len(got.Records) != 1 {
				t.Fatal(got, err)
			}
			v := got.Records[0].Value
			if v.Snapshot.At.Time().UnixMilli() != 1704159000123 || v.Snapshot.Fields.Last != nil || v.Sequence != nil || v.Bids[0].Quantity.Number.String() != "7" || v.Bids[0].Quantity.Unit != tc.unit || v.Bids[0].Shares == nil && tc.shares != "" || v.Bids[0].Shares != nil && v.Bids[0].Shares.String() != tc.shares {
				t.Fatal(v)
			}
			if tc.name == "short" && (v.Asks[4].Quantity != nil || v.Asks[4].Price != nil || v.Asks[3].Shares.String() != "8") {
				t.Fatal(v)
			}
		})
	}
}
