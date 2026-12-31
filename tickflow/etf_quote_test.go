package tickflow_test

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/etf"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/providertest"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	tf "github.com/SisyphusSQ/guanchao-go/v2/tickflow"
)

type etfTransport struct {
	*providertest.Recorder
	t *testing.T
}

func (r etfTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Method != "GET" || req.URL.String() != "https://api.tickflow.org/v1/quotes?symbols=159915.SZ" || req.Header.Get("X-Api-Key") != "private-example" {
		r.t.Fatal("范围或请求头错误")
	}
	return r.Recorder.RoundTrip(req)
}

func TestETFReported(t *testing.T) {
	q := etf.QuoteRequest{ID: model.InstrumentID{Market: "CN", Asset: "etf", Venue: "XSHE", Code: "159915"}, Currency: "CNY"}
	base := strings.Replace(quoteBody, "000008.SZ", "159915.SZ", 1)
	for _, tc := range []struct {
		name, body string
		unit       model.Unit
		want       error
	}{
		{"halted", base, model.UnitFundShare, nil},
		{"unknown", base, "", model.ErrUnitMismatch},
		{"lots", base, model.UnitLot, model.ErrUnitMismatch},
		{"venue", strings.Replace(base, "159915.SZ", "159915.SH", 1), model.UnitFundShare, model.ErrProtocol},
		{"future", strings.Replace(base, "1704160800123", "4102466400123", 1), model.UnitFundShare, model.ErrInvalidTime},
		{"zero", strings.Replace(strings.Replace(base, "halted", "regular", 1), `"last_price":10.25`, `"last_price":null,"nav":1.22,"iopv":1.32`, 1), model.UnitFundShare, stock.ErrMissingQuote},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := providertest.NewRecorder(time.Time{}, reply(tc.body))
			cfg := tf.ETFQuoteConfig{Token: gc.NewTokenSource(gc.AccessToken{Value: "private-example"}, nil), Transport: etfTransport{rec, t}, ConfirmedCNY: []model.InstrumentID{q.ID}, VolumeUnit: tc.unit, AmountUnit: model.UnitCurrency}
			c, err := tf.NewETFQuoteClient(cfg, gc.WithEnvironment(gc.Server|gc.Scheduled))
			if err != nil {
				t.Fatal(err)
			}
			for _, change := range []func(*etf.QuoteRequest){
				func(r *etf.QuoteRequest) { r.Currency = "USD" },
				func(r *etf.QuoteRequest) { r.ID.Code = "159916" },
				func(r *etf.QuoteRequest) { r.ID.Asset = model.AssetStock },
			} {
				bad := q
				change(&bad)
				if _, e := gc.Query(t.Context(), c, etf.ReportedQuoteEndpoint(), selected, bad); e == nil || len(rec.Calls()) != 0 {
					t.Fatal(e)
				}
			}
			r, err := gc.Query(t.Context(), c, etf.ReportedQuoteEndpoint(), selected, q)
			if !errors.Is(err, tc.want) || len(rec.Calls()) != 1 {
				t.Fatal(r, err)
			}
			if tc.name == "future" || tc.name == "venue" {
				if len(r.Records) != 0 {
					t.Fatal(r)
				}
				return
			}
			if len(r.Records) != 1 {
				t.Fatal(r)
			}
			v := r.Records[0].Value
			if v.At.Time().UnixMilli() != 1704160800123 || v.ID != q.ID || v.Date != "2024-01-02" || v.Fields.Volume.Unit != tc.unit || v.Fields.Volume.Number.Sign() != 0 || v.Fields.Amount.Number.Sign() != 0 || !v.Echoed {
				t.Fatal(v)
			}
			if tc.name == "zero" {
				if v.Fields.Last.Number != nil || v.Session == "halted" {
					t.Fatal("不替换为净值或停牌", v)
				}
			} else if v.Session != "halted" {
				t.Fatal(v)
			}
		})
	}
}
