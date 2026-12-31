package security_test

import (
	"errors"
	"testing"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
)

func TestHaltPointDate(t *testing.T) {
	h := halts(t, period("clear", security.Halt{Status: security.NoHalt}, "2024-03-01", "2024-03-01"))
	q := security.HaltQuery{Scope: sz, ID: "A", AsOf: moment(t, "2024-03-08T10:00:00").Time()}
	client := gc.NewClient()
	if err := h.Register(client); err != nil {
		t.Fatal(err)
	}
	s := gc.Selection{Source: "events", Method: model.MethodCustom}
	for _, tc := range []struct {
		day    model.Date
		stamp  string
		status security.TradingStatus
	}{
		{"2024-03-02", "2024-03-01T02:00:00Z", ""}, // 休市优先判定不能掩盖错日。
		{"2024-03-01", "2024-03-01T16:00:00Z", ""}, // 北京时间已经跨日。
		{"2024-03-01", "2024-02-29T16:00:00Z", security.OutsideSession},
		{"2024-03-01", "2024-03-01T02:00:00Z", security.NoHalt},
		{"2024-03-02", "2024-03-01T16:00:00Z", security.MarketClosed},
	} {
		t.Run(string(tc.day)+"_"+tc.stamp, func(t *testing.T) {
			stamp, err := model.ParseInstant(tc.stamp)
			if err != nil {
				t.Fatal(err)
			}
			q.At, q.Dates = stamp.Time(), model.DateRange{Start: tc.day, End: tc.day}
			r, err := h.Lookup(t.Context(), q)
			if tc.status == "" {
				if !errors.Is(err, model.ErrInvalidRequest) || len(r.Records) != 0 {
					t.Errorf("错日直查产生状态 %+v, %v", r.Records, err)
				}
				if err := gc.Check(client, security.HaltEndpoint(), s, q); !errors.Is(err, model.ErrInvalidRequest) {
					t.Errorf("错日请求通过预检: %v", err)
				}
			} else if err != nil || len(r.Records) != 1 || r.Records[0].Value.Status != tc.status {
				t.Fatal(r, err)
			}
		})
	}
}

func TestUniversePointDate(t *testing.T) {
	u := pool(t, halts(t, period("clear", security.Halt{Status: security.NoHalt}, "2024-03-01", "2024-03-01")))
	client := gc.NewClient()
	if err := u.Register(client); err != nil {
		t.Fatal(err)
	}
	s := gc.Selection{Source: "pool", Method: model.MethodCompute}
	q := security.UniverseQuery{Market: sz.Market, Day: "2024-03-02", AsOf: moment(t, "2024-03-08T10:00:00").Time(), At: moment(t, "2024-03-01T10:00:00").Time()}
	for _, v := range []model.Venue{"", model.VenueXSHG, model.VenueXSHE, model.VenueBJSE} {
		q.Venue = v
		r, err := gc.Query(t.Context(), client, security.UniverseEndpoint(), s, q)
		if !errors.Is(err, model.ErrInvalidRequest) || len(r.Records) != 0 {
			t.Errorf("%q 错日查得 %d 行，%v", v, len(r.Records), err)
		}
	}
	q.Day, q.Venue, q.At = "2024-03-01", sz.Venue, q.At.UTC()
	r, err := u.Lookup(t.Context(), q)
	if err != nil || len(r.Records) != 1 || r.Records[0].Value.Trading != security.NoHalt {
		t.Fatal(r, err)
	}
}

func TestHaltOvernightTradingDay(t *testing.T) {
	scope := security.Scope{Market: model.MarketCN, Venue: model.VenueSHFE, Asset: model.AssetFuture}
	day := model.DateRange{Start: "2024-03-04", End: "2024-03-04"}
	at := moment(t, "2024-03-01T21:00:00").Time()
	cal, err := calendar.New(calendar.Info{Market: scope.Market, Venue: scope.Venue, Zone: "Asia/Shanghai", Source: "sessions", Method: model.MethodCustom, Origin: model.OriginRaw, Dates: day}, []calendar.Day{
		{Date: day.Start, Status: calendar.Open, Published: model.Publication{Day: "2024-02-20", Zone: "Asia/Shanghai"}, Sessions: []calendar.Session{{Kind: "night", Period: model.TimeRange{Start: at, End: moment(t, "2024-03-02T02:30:00").Time()}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	hist := history(t, security.Timeline{Scope: scope, ID: "B", Listings: []security.Period[security.Listing]{period("listed", security.Listed, day.Start, day.End)}})
	h, err := security.NewHalts("events", cal, hist, []security.HaltTimeline{{Scope: scope, ID: "B", Periods: []security.Period[security.Halt]{period("clear", security.Halt{Status: security.NoHalt}, day.Start, day.End)}}})
	if err != nil {
		t.Fatal(err)
	}
	q := security.HaltQuery{Scope: scope, ID: "B", Dates: day, AsOf: at, At: at}
	got, err := h.Lookup(t.Context(), q)
	if err != nil || len(got.Records) != 1 || got.Records[0].Value.Status != security.NoHalt {
		t.Fatal(got, err)
	}
}
