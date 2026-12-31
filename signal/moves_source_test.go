package signal_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/signal"
)

func TestMoveSourceIdentityAndTotals(t *testing.T) {
	ctx := context.Background()
	day := model.Date("2026-08-11")
	q := signal.MoveQuery{Stock: moveStock(), Dates: model.DateRange{Start: day, End: day}, AsOf: time.Date(2026, 8, 12, 10, 0, 0, 0, time.UTC)}
	at, err := model.ParseInstant("2026-08-11T15:00:00+08:00")
	if err != nil {
		t.Fatal(err)
	}
	e := signal.MoveEvent{
		Stock: q.Stock, ID: signal.MoveIdentity{Rule: "偏离", Version: "2026", EventID: "01"}, Day: day, At: &at,
		Window: &model.DateRange{Start: "2026-08-07", End: day}, Label: "源侧分类", Origin: moveOrigin("event", day),
		Fields: []signal.MoveField{{Day: day, Name: "偏离值", Value: model.Value{Number: moveDecimal("20.3"), Unit: model.UnitPercentagePoint}}},
	}
	e2, e3, later, other := e, e, e, e
	e2.ID.EventID = "02"
	e3.ID.Rule = "另一规则"
	later.Origin = moveOrigin("future", "2026-08-13")
	later.ID.EventID = "03"
	other.Stock.ID = "另一证券"
	total := signal.MoveTotal{Stock: q.Stock, Dates: q.Dates, Count: 4, Origin: moveOrigin("summary", day)}
	outside := total
	outside.Dates.Start = "2026-08-01"
	s := signal.MoveSource{Namespace: "fixture", Events: []signal.MoveEvent{e2, e3, e, e, later, other}, Totals: []signal.MoveTotal{total, outside, total}}
	got, err := s.Lookup(ctx, q)
	if err != nil || got.Count.Total == nil || *got.Count.Total != 3 || len(got.Details) != 3 || got.Agrees == nil || *got.Agrees || got.Reported.Count != 4 {
		t.Fatal(err, got)
	}
	slices.Reverse(s.Events)
	if again, err := s.Lookup(ctx, q); err != nil || !reflect.DeepEqual(got, again) {
		t.Fatal(err, again)
	}
	got.Details[0].Fields[0].Value.Number = nil
	got.Details[0].Window.Start = day
	if e.Fields[0].Value.Number == nil || e.Window.Start == day {
		t.Fatal("原始事件被结果污染")
	}
	conflict := e
	conflict.Label = "相同身份的内容冲突"
	s.Events = append(s.Events, conflict)
	if _, err = s.Lookup(ctx, q); !errors.Is(err, model.ErrVersionConflict) {
		t.Fatal(err)
	}
	s.Events = []signal.MoveEvent{e}
	q.AsOf = time.Date(2026, 8, 11, 9, 0, 0, 0, time.UTC) // 当地同日，只有日期的原报还不能确认已公开。
	if unknown, err := s.Lookup(ctx, q); err != nil || unknown.Count.Total != nil || len(unknown.Details) != 0 || unknown.Reported != nil {
		t.Fatal(err, unknown)
	}
}

func TestWatchAnnouncementReleaseAndWithdrawal(t *testing.T) {
	ctx := context.Background()
	id := moveStock()
	e := signal.WatchEntry{Stock: id, Kind: signal.WatchPriority, Origin: moveOrigin("notice", "2026-08-01"), Effective: "2026-08-03", Through: "2026-08-14"}
	released, risk := e, e
	released.Release = &signal.WatchRelease{Origin: moveOrigin("release", "2026-08-06"), Effective: "2026-08-07"}
	risk.Kind = signal.WatchRisk
	list := signal.WatchList{e, released, risk, e}
	for _, tc := range []struct {
		day     model.Date
		cutoff  int
		want    signal.WatchStatus
		visible bool
	}{
		{"2026-08-02", 3, signal.WatchPending, false},
		{"2026-08-07", 5, signal.WatchActive, false},
		{"2026-08-07", 6, signal.WatchUnknown, false},
		{"2026-08-06", 8, signal.WatchActive, true},
		{"2026-08-07", 8, signal.WatchReleased, true},
	} {
		q := signal.WatchQuery{Stock: &id, Kind: signal.WatchPriority, Day: tc.day, AsOf: time.Date(2026, 8, tc.cutoff, 0, 0, 0, 0, time.UTC)}
		got, err := list.Lookup(ctx, q)
		if err != nil || len(got.Details) != 1 || got.Details[0].Status != tc.want || (got.Details[0].Entry.Release != nil) != tc.visible ||
			(len(got.Active) == 1) != (tc.want == signal.WatchActive) || got.Unknown != (tc.want == signal.WatchUnknown) {
			t.Fatal(tc, err, got)
		}
	}
	q := signal.WatchQuery{Kind: signal.WatchRisk, Day: "2026-08-15", AsOf: time.Date(2026, 8, 16, 0, 0, 0, 0, time.UTC)}
	got, err := list.Lookup(ctx, q)
	if err != nil || len(got.Active) != 0 || got.Details[0].Status != signal.WatchExpired {
		t.Fatal(err, got)
	}
	q.Kind = signal.WatchPriority
	for _, in := range []signal.WatchList{nil, {{Stock: id, Kind: signal.WatchPriority}}, {{Stock: id, Kind: signal.WatchPriority, Origin: e.Origin, Effective: e.Effective}}} {
		got, err := in.Lookup(ctx, q)
		if err != nil || !got.Unknown || len(got.Active) != 0 {
			t.Fatal(err, got)
		}
	}
	// 撤销原定生效安排，不得在原计划日重新激活。
	released.Release.Effective = "2026-08-02"
	released.Release.Origin = moveOrigin("withdrawal", "2026-08-02")
	q.Day = e.Effective
	revoked, err := list.Lookup(ctx, q)
	if err != nil || len(revoked.Active) != 0 || revoked.Details[0].Status != signal.WatchReleased {
		t.Fatal(err, revoked)
	}
}
