package tickflow_test

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/providertest"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	"github.com/SisyphusSQ/guanchao-go/v2/tickflow"
)

const quoteBody = `{"data":[{"symbol":"000008.SZ","region":"CN","timestamp":1704160800123,"last_price":10.25,"prev_close":10.01,"open":10.05,"high":10.80,"low":10.01,"volume":0,"amount":0,"session":"halted"}]}`

type checkRequest struct {
	*providertest.Recorder
	t *testing.T
}

func (r checkRequest) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.String() != "https://api.tickflow.org/v1/quotes?symbols=000008.SZ" || req.Method != "GET" || req.Header.Get("X-Api-Key") != "private-example" || req.Header.Get("Authorization") != "" {
		r.t.Fatal("请求目标、方法或权限头错误")
	}
	return r.Recorder.RoundTrip(req)
}

func TestQuoteREST(t *testing.T) {
	key := guanchao.NewTokenSource(guanchao.AccessToken{Value: "private-example"}, nil)
	q := stock.ReportedQuoteEndpoint()
	for _, tc := range []struct {
		session string
		known   bool
	}{{"halted", true}, {"closed", true}, {"regular", false}} {
		body := strings.Replace(quoteBody, "halted", tc.session, 1)
		r := providertest.NewRecorder(time.Time{}, reply(body))
		cfg := tickflow.QuoteConfig{Token: key, Transport: checkRequest{r, t}, ConfirmedCNY: []model.InstrumentID{sz}}
		if tc.known {
			cfg.VolumeUnit = model.UnitShare
			cfg.AmountUnit = model.UnitCurrency
		}
		c, err := tickflow.NewQuoteClient(cfg, guanchao.WithEnvironment(guanchao.Server|guanchao.Scheduled))
		if err != nil {
			t.Fatal(err)
		}
		got, err := guanchao.Query(t.Context(), c, q, selected, sz)
		if len(r.Calls()) != 1 || len(got.Records) != 1 || tc.known && err != nil || !tc.known && (!errors.Is(err, model.ErrUnitMismatch) || !errors.Is(err, model.ErrPartial)) {
			t.Fatal(tc, err, got)
		}
		v := got.Records[0].Value
		if v.Fields.PreviousClose.Number.String() != "10.01" || v.Fields.Volume.Number.Sign() != 0 || v.Session != tc.session || v.At == nil || v.At.Time().UnixMilli() != 1704160800123 || v.Date != "2024-01-02" || v.Received.String() == "" || v.Delivery != stock.DelayUnknown {
			t.Fatal(tc, "报价字段、时刻或状态混淆")
		}
		later := v.At.Time().Add(2 * time.Second)
		age, e := v.AgeAt(later)
		if e != nil || age != 2*time.Second || v.FreshnessAt(later, age) != stock.FreshnessUnknown || v.FreshnessAt(v.Received.Time(), time.Second) != stock.Stale {
			t.Fatal(age, e)
		}
		if !tc.known {
			if _, err := v.Fields.Volume.Convert(model.UnitShare, nil); !errors.Is(err, model.ErrUnitMismatch) {
				t.Fatal("擅自换算未证实单位")
			}
		}
	}
}

func TestQuoteAuthorizationAndIdentity(t *testing.T) {
	for _, tc := range []struct {
		key      string
		response providertest.Reply
		want     error
		calls    int
	}{
		{"", reply(quoteBody), model.ErrUnauthorized, 0},
		{"private-example", providertest.Reply{Status: 403, Body: "private-example"}, model.ErrUnauthorized, 1},
		{"private-example", reply(strings.Replace(quoteBody, "000008.SZ", "000007.SZ", 1)), model.ErrProtocol, 1},
		{"private-example", reply(strings.Replace(quoteBody, `"volume":0`, `"volume":0.5`, 1)), model.ErrProtocol, 1},
		{"private-example", reply(`{"data":[]}`), model.ErrNotCovered, 1},
	} {
		r := providertest.NewRecorder(time.Time{}, tc.response)
		cfg := tickflow.QuoteConfig{Token: guanchao.NewTokenSource(guanchao.AccessToken{Value: tc.key}, nil), Transport: r, ConfirmedCNY: []model.InstrumentID{sz}}
		c, err := tickflow.NewQuoteClient(cfg)
		if err != nil {
			t.Fatal(err)
		}
		out, err := guanchao.Query(t.Context(), c, stock.ReportedQuoteEndpoint(), selected, sz)
		if !errors.Is(err, tc.want) || len(r.Calls()) != tc.calls || len(out.Records) != 0 || strings.Contains(fmt.Sprintf("%#v %v", cfg, err), "private-example") {
			t.Fatal(tc.want, err)
		}
	}
}
