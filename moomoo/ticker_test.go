package moomoo_test

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/moomoo"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

func tickerRequest(t *testing.T, id model.InstrumentID, symbol, body string) (model.Result[moomoo.Ticker], error) {
	t.Helper()
	count := 0
	cfg := moomoo.Config{Token: gc.NewTokenSource(gc.AccessToken{Value: token}, nil), Windows: []gc.HTTPWindow{{Requests: 1, Period: time.Minute}},
		Transport: transport(func(r *http.Request) (*http.Response, error) {
			count++
			if count != 1 || r.Method != "GET" || r.Header.Get("Authorization") != "Bearer "+token || r.URL.String() != "https://webapi.moomoo.com/api/v1.0/quote/"+symbol+"/rt-ticker?num=2" {
				t.Fatal("权限或次数越界")
			}
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
		})}
	c, err := moomoo.NewTickerClient(cfg, gc.WithEnvironment(gc.Server|gc.Scheduled))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := gc.Query(t.Context(), c, moomoo.BuybackEndpoint(), selected, q); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal("回购权限不应复用", err)
	}
	query := moomoo.TickerQuery{ID: id, Currency: "CNY", Limit: 2}
	for _, change := range []func(*moomoo.TickerQuery){
		func(q *moomoo.TickerQuery) { q.Limit = 751 },
		func(q *moomoo.TickerQuery) { q.Currency = "USD" },
		func(q *moomoo.TickerQuery) { q.ID.Code = "920X05"; q.ID.Venue = "BJSE" },
	} {
		bad := query
		change(&bad)
		if _, e := gc.Query(t.Context(), c, moomoo.TickerEndpoint(), selected, bad); e == nil || count != 0 {
			t.Fatal("非法查询", e)
		}
	}
	out, err := gc.Query(t.Context(), c, moomoo.TickerEndpoint(), selected, query)
	if count != 1 {
		t.Fatal(count)
	}
	return out, err
}

func TestLatestTickerOnly(t *testing.T) {
	closed, _ := client(t, token, nil)
	request := moomoo.TickerQuery{ID: q.ID, Currency: "CNY", Limit: 2}
	if _, err := gc.Query(t.Context(), closed, moomoo.TickerEndpoint(), selected, request); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal(err)
	}
	const body = `{"ret_code":0,"data":{"code":"SZ.000925","volume_precision":2,"ticker_list":[
		{"time":%d,"sequence":7711211758144239853,"price":10.42,"volume":12000,"turnover":1250.40,"ticker_direction":"SELL","tick_type":"LATE","period_type":"NORMAL","pred_side":"NONE","trade_type":" "},
		{"time":%d,"sequence":7711211753849272555,"price":10.42,"volume":10000,"turnover":1042,"ticker_direction":"BUY","period_type":"NORMAL"}]}}`
	now := time.Now().UnixMilli()
	raw := fmt.Sprintf(body, now, now)
	r, e := tickerRequest(t, q.ID, "SZ.000925", raw)
	if e != nil || len(r.Records) != 2 || r.Meta.Precision != model.PrecisionMillisecond {
		t.Fatal(r, e)
	}
	a, b := r.Records[0].Value, r.Records[1].Value
	if !a.At.Time().Equal(b.At.Time()) || *a.Sequence != 7711211758144239853 || a.Volume.Number.String() != "120" || a.RawVolume.String() != "12000" || a.Direction != stock.SellerInitiated || a.TradeType != " " || b.Direction != stock.BuyerInitiated || a.Amount.Number.String() != "1250.40" || a.Grain.Kind != stock.Tick || a.Validate() != nil {
		t.Fatal(a, b)
	}
	for _, tc := range []struct {
		from, to string
		want     error
		n        int
	}{
		{`"volume_precision":2,`, "", model.ErrUnitMismatch, 2},
		{"12000", "12001", model.ErrInexact, 2},
		{"7711211753849272555", "7711211758144239853", gc.ErrKeyConflict, 2},
		{`"period_type":"NORMAL"`, `"period_type":"AFTER"`, model.ErrProtocol, 1},
		{"SZ.000925", "SH.600000", model.ErrProtocol, 0},
	} {
		got, e := tickerRequest(t, q.ID, "SZ.000925", strings.Replace(raw, tc.from, tc.to, 1))
		if !errors.Is(e, tc.want) || len(got.Records) != tc.n || tc.want == model.ErrUnitMismatch && got.Records[0].Value.Volume != nil {
			t.Fatal(tc, got, e)
		}
	}
	previous := fmt.Sprintf(body, now, now-86400000)
	got, e := tickerRequest(t, q.ID, "SZ.000925", previous)
	if !errors.Is(e, model.ErrTimeUncertain) || len(got.Records) != 2 || got.Records[1].Value.Day == a.Day {
		t.Fatal(got, e)
	}
}

func TestLatestTickerMarkets(t *testing.T) {
	bj := model.InstrumentID{Market: "CN", Venue: "BJSE", Asset: "stock", Code: "920047"}
	sh := model.InstrumentID{Market: "CN", Venue: "XSHG", Asset: "stock", Code: "600000"}
	empty := `{"ret_code":0,"data":{"code":"BJ.920047","ticker_list":[]}}`
	r, e := tickerRequest(t, bj, "BJ.920047", empty)
	if e != nil || r.Completeness != model.Complete || len(r.Records) != 0 {
		t.Fatal(r, e)
	}
	if _, e = tickerRequest(t, bj, "BJ.920047", strings.Replace(empty, "[]", "null", 1)); !errors.Is(e, model.ErrNotCovered) {
		t.Fatal(e)
	}
	if _, e = tickerRequest(t, sh, "SH.600000", `{"ret_code":-9}`); !errors.Is(e, model.ErrUnauthorized) {
		t.Fatal(e)
	}
}
