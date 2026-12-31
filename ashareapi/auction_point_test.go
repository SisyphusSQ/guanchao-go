package ashareapi

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2/calendar/cn"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func TestAuctionPriceVisibility(t *testing.T) {
	plan, e := cn.Plan(model.VenueXSHG)
	if e != nil {
		t.Fatal(e)
	}
	q := AuctionQuery{ID: model.InstrumentID{Market: "CN", Venue: "XSHG", Asset: "stock", Code: "600000"}, Currency: "CNY", Mode: OpeningAuction, Plan: plan}
	for _, tc := range []struct {
		at              string
		stale, observed bool
		keep            int
	}{
		{"2026-12-30T09:24:59+08:00", false, false, 1},
		{"2026-12-30T09:25:00+08:00", false, true, 2},
		{"2026-12-30T10:00:00+08:00", true, false, 2},
		{"2026-12-31T09:25:00+08:00", false, false, 2},
	} {
		at, _ := model.ParseInstant(tc.at)
		raw := accountResponse{AccountDelivery: AccountDelivery{Received: at, ServiceStale: tc.stale},
			Meta: json.RawMessage(`{"date":"2026-12-30","open_px":10.20}`),
			Data: json.RawMessage(`[{"time":"09:19","price":10.10,"volume":1},{"time":"09:25","price":10.15,"volume":2}]`)}
		page, e := q.decodeAuction(raw)
		if e != nil || len(page.Result.Records) != 1 {
			t.Fatal(page.Result, e)
		}
		v := page.Result.Records[0].Value
		if v.MatchObserved != tc.observed || !v.DateEchoed || len(v.Points) != tc.keep || tc.keep == 1 && !errors.Is(page.Result.Err(), model.ErrInvalidTime) {
			t.Fatal(tc, v, page.Result.Err())
		}
	}
}

func TestVolumeDoesNotConfirmAuctionPrice(t *testing.T) {
	plan, err := cn.Plan(model.VenueXSHG)
	if err != nil {
		t.Fatal(err)
	}
	q := AuctionQuery{ID: model.InstrumentID{Market: "CN", Venue: "XSHG", Asset: "stock", Code: "600000"}, Currency: "CNY", Mode: OpeningVolume, Plan: plan}
	at, _ := model.ParseInstant("2026-12-30T09:25:00+08:00")
	raw := accountResponse{AccountDelivery: AccountDelivery{Received: at},
		Meta: json.RawMessage(`{"date":"2026-12-30","code":"sh600000","open_px":10.20,"hprice":11,"is_limit_up":true}`),
		Data: json.RawMessage(`[{"bid_volume":23,"bid_amount":-4}]`)}
	page, err := q.decodeAuction(raw)
	if err != nil || len(page.Result.Records) != 1 {
		t.Fatal(page.Result, err)
	}
	v := page.Result.Records[0].Value
	if v.MatchObserved || v.ReportedOpen != nil || v.Highest != nil || v.TouchedUpper != nil || !v.DateEchoed || v.BidLots.String() != "23" || v.NetAmount.String() != "-4" {
		t.Fatal(v)
	}
	raw.Meta = json.RawMessage(`{"date":"2026-12-30","code":"sh600001"}`)
	page, err = q.decodeAuction(raw)
	if err != nil || !errors.Is(page.Result.Err(), model.ErrProtocol) || len(page.Result.Records) != 0 {
		t.Fatal(page.Result, err)
	}
}
