package ashareapi_test

import (
	"errors"
	"strings"
	"testing"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	a "github.com/SisyphusSQ/guanchao-go/v2/ashareapi"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

const bookFixture = `{"ok":true,"endpoint":"orderbook","source":"multi","tier":"trial","data":{
 "code":"sh600000","time":"20261020142521","price":9.88,
 "b1_p":0,"b1_v":0,"b2_p":0,"b2_v":0,"b3_p":0,"b3_v":0,"b4_p":0,"b4_v":0,"b5_p":0,"b5_v":0,
 "a1_p":9.89,"a1_v":12,"a2_p":9.90,"a2_v":3,"a3_p":9.91,"a3_v":8,"a4_p":9.92,"a4_v":1,"a5_p":9.93,"a5_v":20}}`

func readBook(t *testing.T, body string) (model.Result[stock.ReportedBook], error) {
	t.Helper()
	c := fixtureAccount(t, a.StockOrderBook, accountReply{"orderbook?code=sh600000", 200, body})
	return gc.Query(t.Context(), c, stock.ReportedBookEndpoint(), selectQuote, stock.ReportedBookRequest{ID: newsSH, Currency: model.CurrencyCNY})
}

func TestStockOrderBook(t *testing.T) {
	r, err := readBook(t, bookFixture)
	if err != nil || r.Meta.Precision != model.PrecisionSecond || len(r.Records) != 1 {
		t.Fatal(r, err)
	}
	b := r.Records[0].Value
	if b.Bids[0].Shares.Sign() != 0 || b.Asks[0].Shares.String() != "1200" || b.Asks[0].Quantity.Unit != model.UnitLot || b.Sequence != nil || b.Snapshot.Date != "2026-10-20" {
		t.Fatal(b)
	}
	bid, ask, err := b.CompareLast(b.Snapshot)
	if err != nil || bid != nil || ask.String() != "0.01" {
		t.Fatal(bid, ask, err)
	}
	q := b.Snapshot
	later, _ := model.ParseInstant("2026-10-20T14:25:21.001+08:00")
	q.At = &later
	if _, _, err := b.CompareLast(q); !errors.Is(err, model.ErrTimeUncertain) {
		t.Fatal(err)
	}
	q = b.Snapshot
	q.ID = newsSZ
	if _, _, err := b.CompareLast(q); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal(err)
	}
	// 同秒另一帧有不同的首档数量、缺失列和明示空值，不移动档位，不回填第一帧。
	next := strings.NewReplacer(`"a1_v":12`, `"a1_v":2`, `"a2_p":9.90,`, "", `"a3_v":8`, `"a3_v":null`).Replace(bookFixture)
	r, err = readBook(t, next)
	if !errors.Is(err, stock.ErrBookDepth) || !errors.Is(err, model.ErrPartial) || len(r.Records) != 1 {
		t.Fatal(r, err)
	}
	n := r.Records[0].Value
	if *n.Snapshot.At != *b.Snapshot.At || n.Asks[0].Shares.String() != "200" || b.Asks[0].Shares.String() != "1200" || n.Asks[1].Price != nil || n.Asks[1].Shares.String() != "300" || n.Asks[2].Quantity.Missing != model.MissingEmpty || n.Asks[2].Shares != nil || n.Asks[4].Shares.String() != "2000" {
		t.Fatal(n)
	}
}

func TestStockOrderBookBoundaries(t *testing.T) {
	for _, tc := range []struct {
		from, to string
		want     error
		count    int
	}{
		{"sh600000", "sh600001", model.ErrProtocol, 0},
		{"trial", "free", model.ErrProtocol, 0},
		{"20261020142521", "20261020142561", model.ErrInvalidTime, 0},
		{"9.90", "9.88", model.ErrData, 0},
		{`"b1_v":0`, `"b1_v":2`, model.ErrInvalidValue, 1},
		{`"data":`, `"stale":true,"data":`, model.ErrNotCovered, 1},
		{`"data":`, `"retry_after_s":90,"data":`, model.ErrRateLimited, 1},
	} {
		r, err := readBook(t, strings.Replace(bookFixture, tc.from, tc.to, 1))
		if !errors.Is(err, tc.want) || len(r.Records) != tc.count {
			t.Fatal(tc, r, err)
		}
	}
}

func TestOrderBookRejectedSignal(t *testing.T) {
	const limited = `"reason":"upstream_rate_limited","data":`
	for _, tc := range []struct {
		from, to string
		want     error
	}{
		{"20261020142521", "20261020142561", model.ErrInvalidTime},
		{"20261020142521", "20991020142521", model.ErrInvalidTime},
		{`"price":9.88`, `"price":-1`, model.ErrInvalidValue},
		{`"b1_v":0`, `"b1_v":-3`, model.ErrInvalidValue},
		{"9.90", "9.88", model.ErrData},
	} {
		bad := strings.Replace(bookFixture, tc.from, tc.to, 1)
		r, e := readBook(t, strings.Replace(bad, `"data":`, limited, 1))
		if len(r.Records) != 0 || !errors.Is(e, tc.want) || !errors.Is(e, model.ErrRateLimited) {
			t.Errorf("%s: %v", tc.from, e)
		}
	}
	ordinary := strings.Replace(bookFixture, "sh600000", "sh600001", 1)
	if _, e := readBook(t, strings.Replace(ordinary, `"data":`, `"reason":"timeout","data":`, 1)); !errors.Is(e, model.ErrProtocol) || errors.Is(e, model.ErrRateLimited) {
		t.Fatal(e)
	}
}

func TestOrderBookBatchRestriction(t *testing.T) {
	bad := strings.NewReplacer("sh600000", "sh600001", `"data":`, `"reason":"rate_limited","data":`).Replace(bookFixture)
	c := fixtureAccount(t, a.StockOrderBook, accountReply{"orderbook?code=sh600000", 200, bad})
	req := []stock.ReportedBookRequest{{ID: newsSH, Currency: "CNY"}, {ID: newsSZ, Currency: "CNY"}}
	plan := gc.Pagination[stock.ReportedBookRequest, stock.ReportedBook]{Key: func(b stock.ReportedBook) string { return b.Snapshot.Symbol }}
	items, err := gc.QueryBatch(t.Context(), c, stock.ReportedBookEndpoint(), selectQuote, req, plan)
	if !errors.Is(items[0].Err, model.ErrProtocol) || !errors.Is(items[0].Err, model.ErrRateLimited) || !errors.Is(items[1].Err, gc.ErrBatchStopped) || !errors.Is(err, model.ErrRateLimited) {
		t.Fatal(items, err)
	}
}
