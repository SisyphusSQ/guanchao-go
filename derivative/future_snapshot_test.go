package derivative_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/derivative"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func testNumber(v int64) *model.Decimal {
	n := model.DecimalFromInt(v)
	return &n
}

func tapeFixture(t *testing.T) (*derivative.Catalog, derivative.FutureTick) {
	t.Helper()
	c := fixture(model.VenueSHFE, "T2409", "2024-09")
	night := calendar.Session{Kind: derivative.Night, Period: span(t, "2024-06-14T21:00:00", "2024-06-15T02:30:00")}
	s := schedule(c, day("2024-06-17", calendar.Open, night), day("2024-06-15", calendar.Weekend))
	data := derivative.Data{Contracts: []derivative.Contract{c}, Rules: []derivative.Rule{terms(c)}, Schedules: []derivative.Schedule{s}}
	tick := derivative.FutureTick{Key: c.Key, At: instant(t, "2024-06-14T16:10:00.025Z"), Available: instant(t, "2024-06-15T00:10:01+08:00"),
		Reference: "synthetic", PriceUnit: "元/吨", Last: testNumber(90), Bid: testNumber(88), BidLots: testNumber(0),
		OpenInterestLots: testNumber(100), PositionBasis: derivative.SingleSided}
	return catalog(t, data), tick
}

func TestFutureSnapshotTimeAndRevision(t *testing.T) {
	c, first := tapeFixture(t)
	revised, newer, late := first, first, first
	revised.Last, revised.Available = testNumber(92), instant(t, "2024-06-15T00:10:02+08:00")
	newer.Last, newer.At, newer.Available = testNumber(94), revised.Available, instant(t, "2024-06-15T00:10:03+08:00")
	late.Last, late.Available = testNumber(100), instant(t, "2024-06-15T00:10:04+08:00")
	b, err := derivative.NewFutureSnapshots("my-ticks", c, []derivative.FutureTick{late, newer, first, revised, first})
	if err != nil {
		t.Fatal(err)
	}
	*first.Last = model.DecimalFromInt(200)
	client := guanchao.NewClient()
	if err := b.RegisterSnapshots(client); err != nil {
		t.Fatal(err)
	}
	ep := derivative.FutureSnapshotEndpoint()
	sel := guanchao.Selection{Source: "my-ticks", Method: model.MethodCustom}
	ctx := context.Background()
	q := derivative.SnapshotQuery{Key: first.Key, AsOf: first.At.Time()}
	if _, err := b.Snapshot(ctx, q); !errors.Is(err, model.ErrNotCovered) {
		t.Fatal("实际可用时间前不能看到报价", err)
	}
	q.AsOf, q.MaxAge = first.Available.Time(), 975*time.Millisecond
	got, err := guanchao.Query(ctx, client, ep, sel, q)
	if err != nil || len(got.Records) != 1 || got.Meta.Precision != model.PrecisionMillisecond || *got.Meta.Delay != q.MaxAge {
		t.Fatal(got, err)
	}
	v := got.Records[0].Value
	if v.Tick.Last.String() != "90" || v.Tick.Ask != nil || v.Tick.BidLots.Sign() != 0 ||
		v.Session.Time.TradingDay != "2024-06-17" || v.Session.Key != first.Key || v.Age != q.MaxAge || v.Session.Period.Kind != derivative.Night {
		t.Fatal(v)
	}
	if _, err := json.Marshal(got); err != nil {
		t.Fatal(err)
	}
	*v.Tick.Last = model.DecimalFromInt(400)
	q.MaxAge -= time.Nanosecond
	got, err = guanchao.Query(ctx, client, ep, sel, q)
	if !errors.Is(err, derivative.ErrStaleQuote) || !errors.Is(err, model.ErrPartial) || got.Records[0].Value.Tick.Last.String() != "90" {
		t.Fatal("过时报价保留原时刻和原值", got, err)
	}
	q.MaxAge = 0
	for _, tc := range []struct {
		at   model.Instant
		want string
	}{{revised.Available, "92"}, {late.Available, "94"}} {
		q.AsOf = tc.at.Time()
		r, err := b.Snapshot(ctx, q)
		if err != nil || r.Records[0].Value.Tick.Last.String() != tc.want {
			t.Fatal("迟到的修订不应盖过更新时刻", r, err)
		}
	}
}

func TestFutureSnapshotEvidence(t *testing.T) {
	c, tick := tapeFixture(t)
	q := derivative.SnapshotQuery{Key: tick.Key, AsOf: tick.Available.Time()}
	test := func(want error, rows ...derivative.FutureTick) {
		t.Helper()
		b, err := derivative.NewFutureSnapshots("mine", c, rows)
		if err == nil {
			_, err = b.Snapshot(context.Background(), q)
		}
		if !errors.Is(err, want) {
			t.Fatalf("应返回 %v，得到 %v", want, err)
		}
	}
	bad := tick
	bad.Bid = testNumber(80)
	test(model.ErrVersionConflict, tick, bad)
	bad = tick
	bad.PositionBasis = ""
	test(derivative.ErrCountingMissing, bad)
	bad.PositionBasis = derivative.DoubleSided
	test(model.ErrUnitMismatch, bad)
	bad = tick
	bad.PriceUnit = "指数点"
	test(model.ErrUnitMismatch, bad)
	bad = tick
	bad.At = instant(t, "2024-06-15T02:30:00+08:00")
	test(model.ErrInvalidTime, bad)
	bad.Available = bad.At
	q.AsOf = bad.At.Time()
	test(calendar.ErrOutsideSession, tick, bad)
	bad = tick
	bad.Key.Kind, bad.Key.Month = derivative.Continuous, ""
	test(derivative.ErrContinuous, bad)
	bad = tick
	bad.Key.ID.Market, bad.Key.ID.Venue, bad.Key.Product = "SG", "XSIM", "CN"
	test(model.ErrUnsupported, bad)
	if _, err := derivative.NewFutureSnapshots("s29", c, []derivative.FutureTick{tick}); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal("自有输入不能占用内置来源", err)
	}
}

type deniedQuotes struct{}

func (deniedQuotes) FetchPage(context.Context, derivative.SnapshotQuery, string) (guanchao.Page[derivative.FutureSnapshot], error) {
	return guanchao.Page[derivative.FutureSnapshot]{}, model.ErrUnauthorized
}

func TestFutureSnapshotDenied(t *testing.T) {
	c, tick := tapeFixture(t)
	b, err := derivative.NewFutureSnapshots("ticks", c, []derivative.FutureTick{tick})
	if err != nil {
		t.Fatal(err)
	}
	client := guanchao.NewClient()
	if err := b.RegisterSnapshots(client); err != nil {
		t.Fatal(err)
	}
	ep := derivative.FutureSnapshotEndpoint()
	scope := guanchao.Scope{Market: model.MarketCN, Venue: tick.Key.ID.Venue, Asset: model.AssetFuture, Granularity: "snapshot"}
	if err := guanchao.Register(client, ep, "denied", model.MethodCustom, []guanchao.Scope{scope}, deniedQuotes{}); err != nil {
		t.Fatal(err)
	}
	q := derivative.SnapshotQuery{Key: tick.Key, AsOf: tick.Available.Time()}
	r, err := guanchao.Query(context.Background(), client, ep, guanchao.Selection{Source: "denied", Method: model.MethodCustom}, q)
	if !errors.Is(err, model.ErrUnauthorized) || len(r.Records) != 0 {
		t.Fatal("拒权不能改取现有快照", r, err)
	}
}
