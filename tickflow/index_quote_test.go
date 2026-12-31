package tickflow_test

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/index"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/providertest"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	tf "github.com/SisyphusSQ/guanchao-go/v2/tickflow"
)

func TestIndexQuote(t *testing.T) {
	q := index.QuoteRequest{ID: model.InstrumentID{Market: "CN", Venue: "XSHG", Asset: "index", Code: "000001"}, Publisher: "自编资料"}
	const raw = `{"data":[{"symbol":"000001.SH","region":"CN","timestamp":1704160800123,"last_price":2970.120,"prev_close":3000,"open":3000,"high":3001,"low":2970,"volume":0,"amount":2.55e7,"session":"regular"}]}`
	for _, tc := range []struct {
		name, body string
		status     int
		want       error
	}{
		{"normal", raw, 200, index.ErrUnverifiedTurnover},
		{"other venue", strings.Replace(raw, "000001.SH", "000001.SZ", 1), 200, model.ErrProtocol},
		{"future", strings.Replace(raw, "1704160800123", "4102466400123", 1), 200, model.ErrInvalidTime},
		{"quantity", strings.Replace(raw, `"volume":0`, `"volume":1.25`, 1), 200, model.ErrProtocol},
		{"null", strings.Replace(raw, "2970.120", "null", 1), 200, model.ErrNotCovered},
		{"empty", `{"data":[]}`, 200, model.ErrNotCovered},
		{"denied", "", 403, model.ErrUnauthorized},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res := reply(tc.body)
			res.Status = tc.status
			rec := providertest.NewRecorder(time.Time{}, res)
			tr := transport(func(req *http.Request) (*http.Response, error) {
				if req.Method != "GET" || req.URL.String() != "https://api.tickflow.org/v1/quotes?symbols=000001.SH" || req.Header.Get("X-API-Key") != "example" {
					t.Fatal("请求或凭据不符")
				}
				return rec.RoundTrip(req)
			})
			cfg := tf.IndexQuoteConfig{Transport: tr, Token: gc.NewTokenSource(gc.AccessToken{Value: "example"}, nil), Confirmed: []index.QuoteRequest{q}}
			c, err := tf.NewIndexQuoteClient(cfg, gc.WithEnvironment(gc.Server|gc.Scheduled))
			if err != nil {
				t.Fatal(err)
			}
			ep := index.ReportedQuoteEndpoint()
			bad := q
			bad.ID.Venue = model.VenueXSHE
			bad.ID.Asset = model.AssetStock
			if _, e := gc.Query(t.Context(), c, stock.ReportedQuoteEndpoint(), selected, bad.ID); e == nil {
				t.Fatal("注册股票权限")
			}
			if _, e := gc.Query(t.Context(), c, ep, selected, bad); e == nil {
				t.Fatal("接受股票")
			}
			bad = q
			bad.Publisher = "其他"
			if _, e := gc.Query(t.Context(), c, ep, selected, bad); e == nil || len(rec.Calls()) > 0 {
				t.Fatal("越权分派")
			}
			out, e := gc.Query(t.Context(), c, ep, selected, q)
			if !errors.Is(e, tc.want) || len(rec.Calls()) != 1 {
				t.Fatal(e, out)
			}
			if tc.name == "null" || tc.name == "quantity" {
				if len(out.Records) != 1 || out.Records[0].Value.PreviousClose == nil {
					t.Fatal(out)
				}
				if tc.name == "null" {
					if _, _, e := out.Records[0].Value.Change(6, model.RoundExact); !errors.Is(e, model.ErrNotCovered) {
						t.Fatal(e)
					}
				}
				return
			}
			if tc.name != "normal" {
				if len(out.Records) != 0 {
					t.Fatal(out)
				}
				return
			}
			if len(out.Records) != 1 || out.Meta.Precision != model.PrecisionMillisecond || out.Meta.Delay != nil {
				t.Fatal(out)
			}
			v := out.Records[0].Value
			points, rate, e := v.Change(6, model.RoundExact)
			if e != nil || rate.String() != "-0.009960" || points.String() != "-29.880" || v.VolumeUnit != "" || v.AmountUnit != "" || v.RawVolume.Sign() != 0 || v.RawAmount.Cmp(model.DecimalFromInt(25500000)) != 0 || v.Date != "2024-01-02" || v.At.Time().UnixMilli() != 1704160800123 || v.QuoteRequest != q || v.Session != "regular" {
				t.Fatal(v, points, rate, e)
			}
			if v.FreshnessAt(v.Received.Time(), time.Minute) != index.Stale {
				t.Fatal("旧点位")
			}
			now := v.At.Time().Add(1 * time.Minute)
			v.Received, _ = model.ParseInstant(now.Format(time.RFC3339Nano))
			if v.FreshnessAt(now, time.Minute) != index.InWindow || v.FreshnessAt(now.Add(1), time.Minute) != index.Stale || v.FreshnessAt(now.Add(-1), time.Minute) != index.FreshnessUnknown {
				t.Fatal("时效边界")
			}
		})
	}
}
