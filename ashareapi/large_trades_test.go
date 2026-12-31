package ashareapi_test

import (
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	a "github.com/SisyphusSQ/guanchao-go/v2/ashareapi"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

func TestLargeTradePages(t *testing.T) {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}
	label := time.Now().In(loc).Format(time.DateTime)
	row := `{"time":"` + label + `","direction":"2","direction_cn":"主动买","avg_price":"10.21","volume":"300","amount":306300}`
	other := strings.NewReplacer(`"2"`, `"3"`, "主动买", "被动买").Replace(row)
	head := `{"ok":true,"endpoint":"bigorder-flow","source":"multi","tier":"unlimited","data":[`
	first := head + row + "," + other + `]}`
	second := head + row + `]}`
	query := a.LargeTradeQuery{ID: newsSH, Currency: model.CurrencyCNY, MinimumCNY: 300000, Limit: 2, MaxPages: 2}
	request := func(offset int) string {
		return "bigorder-flow?code=sh600000&limit=2&money=0&offset=" + strconv.Itoa(offset)
	}
	read := func(first, second string, status int, q a.LargeTradeQuery) (model.Result[a.LargeTrade], error) {
		replies := []accountReply{{request(0), 200, first}}
		if status != 0 {
			replies = append(replies, accountReply{request(2), status, second})
		}
		c := fixtureAccount(t, a.LargeTrades, replies...)
		return gc.Query(t.Context(), c, a.LargeTradeEndpoint(), selectQuote, q)
	}
	r, e := read(first, second, 200, query)
	if !errors.Is(e, model.ErrNotCovered) || !errors.Is(e, model.ErrPartial) || len(r.Records) != 3 || r.Records[2].Meta == nil {
		t.Fatal(r, e)
	}
	v, w, p := r.Records[0].Value, r.Records[1].Value, r.Records[2].Value
	if v.Direction != stock.BuyerInitiated || w.Direction != stock.DirectionUnknown || w.DirectionLabel != "被动买" || w.RawDirection != "3" || p.Sequence != nil || p.Grain.Kind != "" || p.At != v.At || p.Offset != 2 || p.Volume.Unit != model.UnitLot || p.Volume.Number.String() != "300" || p.Price.Number.String() != "10.21" || p.Amount.Number.String() != "306300" || v.Validate() != nil {
		t.Fatal(v, w, p)
	}
	r, e = read(first, "", 403, query)
	if !errors.Is(e, model.ErrUnauthorized) || len(r.Records) != 2 {
		t.Fatal(r, e)
	}
	meta := `"meta":{"money_threshold":"30万","total":3,"returned":2,"deduped":0,"truncated":true,"summary_scope":"returned_rows"},"data":`
	first = strings.Replace(first, `"data":`, meta, 1)
	r, e = read(first, second, 200, query)
	if !errors.Is(e, model.ErrPartial) || len(r.Records) != 3 || *r.Records[0].Value.Counts.Total != 3 || r.Records[2].Value.Counts.Total != nil {
		t.Fatal(r, e)
	}
	all := strings.NewReplacer(`"total":3`, `"total":2`, `"truncated":true`, `"truncated":false`).Replace(first)
	r, e = read(all, "", 0, query)
	if !errors.Is(e, model.ErrNotCovered) || errors.Is(e, gc.ErrTruncated) || len(r.Records) != 2 {
		t.Fatal(r, e)
	}
	for _, tc := range []struct {
		from, to string
		want     error
		n        int
	}{
		{`"data":`, `"retry_after_s":90,"data":`, model.ErrRateLimited, 2},
		{`"data":`, `"stale":true,"data":`, model.ErrNotCovered, 2},
		{"306300", "299999", model.ErrInvalidValue, 2},
		{"主动买", "主动卖", model.ErrInvalidValue, 2},
		{`"300"`, "null", model.ErrNotCovered, 2},
		{label, "2020-01-01 10:31:00", model.ErrTimeUncertain, 2},
		{"unlimited", "pro", model.ErrUnauthorized, 0},
		{`"returned":2`, `"returned":1`, model.ErrProtocol, 2},
		{`"deduped":0`, `"deduped":1`, gc.ErrTruncated, 2},
		{"30万", "100万", model.ErrProtocol, 2},
	} {
		got, e := read(strings.Replace(first, tc.from, tc.to, 1), "", 0, query)
		if !errors.Is(e, tc.want) || len(got.Records) != tc.n {
			t.Fatal(tc, got, e)
		}
	}
	query.MaxPages = 1
	r, e = read(first, "", 0, query)
	if !errors.Is(e, gc.ErrTruncated) || len(r.Records) != 2 {
		t.Fatal(r, e)
	}
}

func TestLargeTradeScope(t *testing.T) {
	c := fixtureAccount(t, a.LargeTrades)
	q := a.LargeTradeQuery{ID: newsSZ, Currency: model.CurrencyCNY, MinimumCNY: 1000000, Limit: 30, MaxPages: 1}
	for _, change := range []func(*a.LargeTradeQuery){
		func(q *a.LargeTradeQuery) { q.MinimumCNY = 0 },
		func(q *a.LargeTradeQuery) { q.Limit = 201 },
		func(q *a.LargeTradeQuery) { q.MaxPages = 0 },
		func(q *a.LargeTradeQuery) { q.ID.Venue = "BJSE"; q.ID.Code = "920047" },
	} {
		bad := q
		change(&bad)
		if _, err := gc.Query(t.Context(), c, a.LargeTradeEndpoint(), selectQuote, bad); err == nil {
			t.Fatal(bad)
		}
	}
}
