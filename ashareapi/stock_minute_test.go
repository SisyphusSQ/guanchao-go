package ashareapi_test

import (
	"errors"
	"strings"
	"testing"

	gc "github.com/SisyphusSQ/guanchao-go"
	a "github.com/SisyphusSQ/guanchao-go/ashareapi"
	"github.com/SisyphusSQ/guanchao-go/model"
	"github.com/SisyphusSQ/guanchao-go/stock"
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
