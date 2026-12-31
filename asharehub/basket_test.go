package asharehub_test

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/asharehub"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/providertest"
)

const shBasket = `{"symbol":"510300.SH","trade_date":"20260731","exchange":"SSE","con_symbol":"000099.SZ","con_name":"甲","qty":40,"sub_flag":"7","cpr":0.10,"rdr":null,"sca":0}`
const szBasket = `{"symbol":"159919.SZ","trade_date":"20260731","exchange":"SZSE","con_symbol":"600001.SH","con_name":"乙","qty":null,"sub_flag":"2","sub_cc":15.40,"red_cc":10.20}`

func TestBasketProducts(t *testing.T) {
	ep := asharehub.BasketEndpoint()
	q := asharehub.BasketQuery{ETF: model.InstrumentID{Market: "CN", Venue: "XSHG", Asset: "etf", Code: "510300"}, Day: "2026-07-31"}
	r := providertest.NewRecorder(time.Time{}, reply("["+shBasket+"]"), reply("["+szBasket+"]"))
	tr := inspect(func(req *http.Request) (*http.Response, error) {
		symbol, path := "510300.SH", "/v2/etf/basket/sh"
		if len(r.Calls()) > 0 {
			symbol, path = "159919.SZ", "/v2/etf/basket/sz"
		}
		args := req.URL.Query()
		if req.URL.Path != path || req.URL.Host != "asharehub.com" || args.Get("symbol") != symbol || args.Get("trade_date") != "20260731" || len(args) != 2 || req.Header.Get("X-API-Key") != "synthetic" {
			t.Fatal("未按市场或日期限制请求")
		}
		return r.RoundTrip(req)
	})
	c := client(t, tr, false, asharehub.ShanghaiBasket, asharehub.ShenzhenBasket)
	sh, err := guanchao.Query(t.Context(), c, ep, selectHub, q)
	if !errors.Is(err, asharehub.ErrBasketCount) || !errors.Is(err, asharehub.ErrBasketScope) || len(sh.Records) != 1 || sh.Completeness != model.Partial {
		t.Fatal(sh, err)
	}
	a := sh.Records[0].Value
	if a.ID != q.ETF || a.Symbol != "000099.SZ" || a.Flag != "7" || a.Cash == nil || a.Cash.Sign() != 0 || a.Premium.String() != "0.10" || a.Discount != nil || a.CreationCash != nil || a.Received.Time().IsZero() {
		t.Fatal(a)
	}
	count := 1
	q.ETF.Venue, q.ETF.Code, q.ExpectedRows = model.VenueXSHE, "159919", &count
	sz, err := guanchao.Query(t.Context(), c, ep, selectHub, q)
	if !errors.Is(err, asharehub.ErrBasketScope) || errors.Is(err, asharehub.ErrBasketCount) || len(sz.Records) != 1 {
		t.Fatal(sz, err)
	}
	b := sz.Records[0].Value
	if b.Quantity != nil || b.Cash != nil || b.CreationCash.String() != "15.40" || b.RedemptionCash.String() != "10.20" {
		t.Fatal(b)
	}
	if _, err = guanchao.Query(t.Context(), client(t, tr, false, asharehub.ShanghaiBasket), ep, selectHub, q); !errors.Is(err, model.ErrUnsupported) || len(r.Calls()) != 2 {
		t.Fatal(err)
	}
}

func TestBasketCoverage(t *testing.T) {
	count, zero := 2, 0
	bad := func(from, to string) providertest.Reply {
		return reply("[" + shBasket + "," + strings.Replace(shBasket, from, to, 1) + "]")
	}
	for _, tc := range []struct {
		response providertest.Reply
		expected *int
		want     error
		n        int
	}{
		{reply("[]"), nil, model.ErrNotCovered, 0},
		{reply("[]"), &zero, nil, 0},
		{reply("[" + shBasket + "]"), &count, guanchao.ErrTruncated, 1},
		{bad("510300.SH", "510500.SH"), &count, model.ErrProtocol, 1},
		{bad("20260731", "20260803"), &count, model.ErrProtocol, 1},
		{bad("SSE", "SZSE"), nil, model.ErrProtocol, 1},
		{bad("sca", "red_cc"), nil, model.ErrProtocol, 1},
		{bad("40", "50"), nil, guanchao.ErrKeyConflict, 2},
		{providertest.Reply{Status: 403}, nil, model.ErrUnauthorized, 0},
		{providertest.Reply{Status: 429}, nil, model.ErrRateLimited, 0},
	} {
		r := providertest.NewRecorder(time.Time{}, tc.response)
		q := asharehub.BasketQuery{ETF: model.InstrumentID{Market: "CN", Venue: "XSHG", Asset: "etf", Code: "510300"}, Day: "2026-07-31", ExpectedRows: tc.expected}
		page, err := guanchao.Query(t.Context(), client(t, r, false, asharehub.ShanghaiBasket), asharehub.BasketEndpoint(), selectHub, q)
		if !errors.Is(err, tc.want) || len(page.Records) != tc.n || len(r.Calls()) != 1 {
			t.Errorf("want %v n=%d, got %v n=%d", tc.want, tc.n, err, len(page.Records))
		}
	}
}
