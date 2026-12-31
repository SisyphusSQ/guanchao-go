package meoz_test

import (
	"errors"
	"testing"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/meoz"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func TestSuspensionReports(t *testing.T) {
	q := meoz.StockDayQuery{ID: model.InstrumentID{Market: "CN", Venue: "XSHE", Asset: "stock", Code: "000959"}, Day: "2026-03-12"}
	const raw = `{"code":200,"data":{"fields":["symbol","tradedate","suspend_type","suspend_timing"],"items":[
	["000959","20260312","S","09:30-10:15"],
	["000959","20260312","R",null],
	["000959","20260312","S","13:30-13:40"],
	["000959","20260313","S",null],
	["000958","20260312","R","10:15"]
]}}`
	p := stockReply{meoz.Shanghai, meoz.Suspensions, `{"symbols":"000959","enddate":"20260312"}`, "symbol,tradedate,suspend_type,suspend_timing", 200, raw}
	c := p.client(t)
	if gc.Check(c, meoz.STEndpoint(), historySelection, q) == nil {
		t.Fatal("未授权 st")
	}
	collision := q
	collision.ID.Venue = "BJSE"
	if _, err := gc.Query(t.Context(), c, meoz.SuspensionEndpoint(), historySelection, collision); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal(err)
	}
	r, err := gc.Query(t.Context(), c, meoz.SuspensionEndpoint(), historySelection, q)
	for _, want := range []error{meoz.ErrStockHistory, model.ErrInvalidTime, model.ErrInvalidInstrumentID} {
		if !errors.Is(err, want) {
			t.Fatal(r, err, want)
		}
	}
	if r.Completeness != model.Partial || len(r.Records) != 3 || *r.Records[0].Value.Timing != "09:30-10:15" || r.Records[1].Value.Timing != nil || *r.Records[1].Value.Type != "R" || *r.Records[2].Value.Timing != "13:30-13:40" {
		t.Fatal(r)
	}
	for _, rec := range r.Records {
		if rec.Value.ID != q.ID || rec.Meta == nil || rec.Meta.Method != model.MethodOnline || rec.Meta.Coverage.Dates.Start != q.Day {
			t.Fatal(rec)
		}
	}
	p.body = `{"code":200,"data":{"fields":["symbol","tradedate","suspend_type","suspend_timing"],"items":[]}}`
	r, err = gc.Query(t.Context(), p.client(t), meoz.SuspensionEndpoint(), historySelection, q)
	if !errors.Is(err, model.ErrNotCovered) || len(r.Records) != 0 {
		t.Fatal(r, err)
	}
}
