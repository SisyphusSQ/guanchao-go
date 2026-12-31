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

func TestMainlandIntraday(t *testing.T) {
	q := stock.IntradayRequest{ID: newsSH, Currency: "CNY", Days: 1}
	ep := stock.IntradayEndpoint()
	const latest = `{"code":"sh600000","time":"0930","price":"9.10","volume":"0","amount":"0"}`
	const single = "minute?code=sh600000&days=1"
	c := fixtureAccount(t, a.StockMinute, accountReply{single, 200, minutesHead + latest + `]}`})
	if _, e := gc.Query(t.Context(), c, stock.ReportedQuoteEndpoint(), selectQuote, newsSH); !errors.Is(e, model.ErrUnsupported) {
		t.Fatal(e)
	}
	bad := q
	bad.Days = 2
	if _, e := gc.Query(t.Context(), c, ep, selectQuote, bad); !errors.Is(e, model.ErrInvalidRequest) {
		t.Fatal(e)
	}
	bad = q
	bad.ID.Code = "510300"
	if _, e := gc.Query(t.Context(), c, ep, selectQuote, bad); !errors.Is(e, model.ErrUnsupported) {
		t.Fatal(e)
	}
	out, e := gc.Query(t.Context(), c, ep, selectQuote, q)
	if !errors.Is(e, model.ErrTimeUncertain) || len(out.Records) != 1 {
		t.Fatal(out, e)
	}
	v := out.Records[0].Value
	if v.At != nil || v.Date != "" || v.Clock != "0930" || v.Price.String() != "9.10" || v.Meaning != stock.PointPrice || !v.Echoed || v.Volume.Sign() != 0 || v.VolumeBasis != stock.CumulativeFlow || v.AmountBasis != "" || v.Amount.Sign() != 0 || v.Average != nil {
		t.Fatal(v)
	}

	const multi = `{"code":"sh600000","date":"2026-11-20","time":"1500","price":"8.90","volume":"100","amount":"907"},
		{"code":"sh600000","date":"2026-11-20","time":"1530","price":"8.90","volume":"101","amount":"915.90"}`
	c = fixtureAccount(t, a.StockMinute, accountReply{"minute?code=sh600000&days=5", 200, minutesHead + multi + `]}`})
	q.Days = 5
	out, e = gc.Query(t.Context(), c, ep, selectQuote, q)
	if !errors.Is(e, model.ErrUnitMismatch) || len(out.Records) != 2 || out.Records[0].Value.AmountBasis != "" || out.Records[1].Value.AmountBasis != stock.CumulativeFlow || out.Records[1].Value.At.String() != "2026-11-20T15:30:00+08:00" {
		t.Fatal(out, e)
	}
	bj := model.InstrumentID{Market: "CN", Asset: "stock", Venue: "BJSE", Code: "920047"}
	c = fixtureAccount(t, a.StockMinute, accountReply{"minute?code=bj920047&days=1", 200, minutesHead + strings.Replace(latest, "sh600000", "bj920047", 1) + `]}`})
	q.ID, q.Days = bj, 1
	out, e = gc.Query(t.Context(), c, ep, selectQuote, q)
	if !errors.Is(e, model.ErrPartial) || len(out.Records) != 1 || out.Records[0].Value.Amount != nil {
		t.Fatal(out, e)
	}
}

func TestMinuteBatchRejectedSignal(t *testing.T) {
	req := []stock.IntradayRequest{{ID: newsSH, Currency: "CNY", Days: 1}, {ID: newsSZ, Currency: "CNY", Days: 1}}
	plan := gc.Pagination[stock.IntradayRequest, stock.IntradayPoint]{Key: func(p stock.IntradayPoint) string { return p.Clock }}
	const extraDay = `[{"code":"sh600000","date":"2024-06-11","time":"0930"},{"code":"sh600000","date":"2024-06-12","time":"0930"}]`
	for _, tc := range []struct {
		name, signal, data string
		limited            bool
	}{
		{"not-array", `"reason":"upstream_rate_limited"`, `{}`, true},
		{"extra-day", `"retry_after_s":30`, extraDay, true},
		{"ordinary", `"reason":"timeout"`, `{}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := `{"ok":true,"endpoint":"minute","source":"test","tier":"standard",` + tc.signal + `,"data":` + tc.data + `}`
			replies := []accountReply{{"minute?code=sh600000&days=1", 200, body}}
			if !tc.limited {
				replies = append(replies, accountReply{"minute?code=sz000001&days=1", 200, minutesHead + `]}`})
			}
			c := fixtureAccount(t, a.StockMinute, replies...)
			items, err := gc.QueryBatch(t.Context(), c, stock.IntradayEndpoint(), selectQuote, req, plan)
			if !errors.Is(items[0].Err, model.ErrProtocol) || errors.Is(items[0].Err, model.ErrRateLimited) != tc.limited ||
				errors.Is(items[1].Err, gc.ErrBatchStopped) != tc.limited || errors.Is(err, model.ErrRateLimited) != tc.limited {
				t.Fatal(items, err)
			}
		})
	}
}
