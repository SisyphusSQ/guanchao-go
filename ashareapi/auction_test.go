package ashareapi_test

import (
	"errors"
	"strings"
	"testing"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	a "github.com/SisyphusSQ/guanchao-go/v2/ashareapi"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar/cn"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

const auctionHead = `{"ok":true,"tier":"pro","endpoint":"auction","source":"multi",`
const auctionData = `"data":[{"time":"09:15","price":9.11,"volume":0,"stage":7},
	{"time":"09:20","price":9.05,"volume":100,"stage":7},
	{"time":"09:20","price":9.09,"volume":106,"stage":7},
	{"time":"09:25","price":9.10,"volume":110,"stage":0}]}`

func TestOpeningAuctionReport(t *testing.T) {
	plan, err := cn.Plan(newsSH.Venue)
	if err != nil {
		t.Fatal(err)
	}
	q := a.AuctionQuery{ID: newsSH, Currency: model.CurrencyCNY, Mode: a.OpeningAuction, Plan: plan}
	const path = "auction?code=sh600000&mode=stock"
	body := auctionHead + `"meta":{"code":"sh600000","open_px":9.08,"is_limit_up":false,"up_px":10.01},` + auctionData
	c := fixtureAccount(t, a.OpeningAuction, accountReply{path, 200, body})
	ep := a.AuctionEndpoint()
	r, e := gc.Query(t.Context(), c, ep, selectQuote, q)
	if !errors.Is(e, model.ErrTimeUncertain) || !errors.Is(e, model.ErrUnitMismatch) || len(r.Records) != 1 || r.Meta.Precision != model.PrecisionMinute {
		t.Fatal(r, e)
	}
	v := r.Records[0].Value
	if v.MatchObserved || v.Date != "" || v.DateEchoed || v.ReportedOpen.String() != "9.08" || v.TouchedUpper == nil || *v.TouchedUpper || v.TouchedLower != nil || len(v.Points) != 4 {
		t.Fatal(v)
	}
	p := v.Points
	if p[0].Phase != a.AuctionCancelable || p[0].At != nil || p[0].Volume.Sign() != 0 || p[1].Phase != a.AuctionLocked || p[1].Stage.String() != "7" || p[1].Clock != p[2].Clock || p[1].Price.String() == p[2].Price.String() || p[3].Phase != a.AuctionCutoff || p[3].Price.String() != "9.10" {
		t.Fatal(p)
	}
	for _, tc := range []struct {
		from, to string
		want     error
	}{
		{"sh600000", "sh600001", model.ErrProtocol},
		{"pro", "standard", model.ErrUnauthorized},
		{`"data":`, `"retry_after_s":45,"data":`, model.ErrRateLimited},
		{`"09:25"`, `"09:30"`, model.ErrInvalidTime},
	} {
		client := fixtureAccount(t, a.OpeningAuction, accountReply{path, 200, strings.Replace(body, tc.from, tc.to, 1)})
		if got, e := gc.Query(t.Context(), client, ep, selectQuote, q); !errors.Is(e, tc.want) {
			t.Fatal(tc, got, e)
		}
	}
}

func TestAuctionModeRightsAndHistory(t *testing.T) {
	plan, err := cn.Plan(newsSZ.Venue)
	if err != nil {
		t.Fatal(err)
	}
	q := a.AuctionQuery{ID: newsSZ, Currency: model.CurrencyCNY, Mode: a.OpeningHistory, Plan: plan, Date: "2026-12-30"}
	const body = auctionHead + `"meta":{"open_px":11.05},"data":[{"time":"09:19:59","price":11,"volume":100},
	 {"time":"09:20:00","price":11.14,"volume":105},{"time":"09:25:00","price":11.01,"volume":130}]}`
	c := fixtureAccount(t, a.OpeningHistory, accountReply{"auction?code=sz000001&date=2026-12-30&mode=stock-history", 200, body})
	ep := a.AuctionEndpoint()
	for _, bad := range []struct {
		mode a.Product
		date model.Date
		want error
	}{
		{a.OpeningVolume, q.Date, model.ErrInvalidRequest},
		{a.OpeningVolume, "", model.ErrUnsupported},
		{a.OpeningAuction, "", model.ErrUnsupported},
		{a.OpeningHistory, "", model.ErrInvalidRequest},
		{a.OpeningHistory, "2026-12-27", model.ErrNotCovered},
	} {
		x := q
		x.Mode, x.Date = bad.mode, bad.date
		if _, e := gc.Query(t.Context(), c, ep, selectQuote, x); !errors.Is(e, bad.want) {
			t.Fatal(bad, e)
		}
	}
	r, e := gc.Query(t.Context(), c, ep, selectQuote, q)
	if !errors.Is(e, model.ErrUnitMismatch) || len(r.Records) != 1 || r.Meta.Precision != model.PrecisionSecond {
		t.Fatal(r, e)
	}
	v := r.Records[0].Value
	if v.Date != q.Date || v.DateEchoed || !v.MatchObserved || v.CalendarVersion == "" || v.ReportedOpen.String() != "11.05" || len(v.Points) != 3 || v.Points[0].At.String() != "2026-12-30T09:19:59+08:00" || v.Points[0].Phase != a.AuctionCancelable || v.Points[1].Phase != a.AuctionLocked || v.Points[2].Phase != a.AuctionCutoff {
		t.Fatal(v)
	}
}

func TestAuctionVolume(t *testing.T) {
	plan, err := cn.Plan(model.VenueBJSE)
	if err != nil {
		t.Fatal(err)
	}
	q := a.AuctionQuery{ID: model.InstrumentID{Market: "CN", Venue: "BJSE", Asset: "stock", Code: "920047"}, Currency: model.CurrencyCNY, Mode: a.OpeningVolume, Plan: plan}
	body := auctionHead + `"data":[{"bid_volume":21,"bid_amount":-309.08}]}`
	c := fixtureAccount(t, a.OpeningVolume, accountReply{"auction?code=bj920047&mode=volume", 200, body})
	r, e := gc.Query(t.Context(), c, a.AuctionEndpoint(), selectQuote, q)
	if !errors.Is(e, model.ErrTimeUncertain) || len(r.Records) != 1 || errors.Is(e, model.ErrUnitMismatch) {
		t.Fatal(r, e)
	}
	v := r.Records[0].Value
	if v.NetAmount.String() != "-309.08" || v.BidLots.String() != "21" || v.ReportedOpen != nil || len(v.Points) != 0 {
		t.Fatal(v)
	}
}
