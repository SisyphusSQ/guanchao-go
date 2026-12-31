package cn_test

import (
	"errors"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar/cn"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

var (
	venues = []model.Venue{model.VenueXSHG, model.VenueXSHE, model.VenueBJSE}
	cutoff = time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC)
)

func TestPlanAcrossYears(t *testing.T) {
	for _, venue := range venues {
		cal, err := cn.Plan(venue)
		if err != nil {
			t.Fatal(err)
		}
		for _, pair := range [][2]model.Date{
			{"2024-02-08", "2024-02-19"}, {"2024-12-31", "2025-01-02"},
			{"2025-09-30", "2025-10-09"}, {"2025-12-31", "2026-01-05"},
			{"2026-12-31", "2027-01-04"}, {"2027-02-04", "2027-02-15"},
		} {
			before, after := pair[0], pair[1]
			next, err := cal.Next(before, false, cutoff)
			if err != nil || next.Date != after {
				t.Fatalf("%s %s 下一交易日 %s %v", venue, before, next.Date, err)
			}
			prev, err := cal.Previous(after, false, cutoff)
			if err != nil || prev.Date != before {
				t.Fatalf("%s %s 上一交易日 %s %v", venue, after, prev.Date, err)
			}
		}
		// 纳入法定调休上班的周末，交易所仍休市。
		got, err := cal.TradingDays(t.Context(), model.DateRange{Start: "2026-02-14", End: "2026-02-23"}, cutoff)
		if err != nil || got.Completeness != model.Complete || len(got.Records) != 0 || got.Meta.Origin != model.OriginDerived {
			t.Fatalf("%s 春节计划 %v %v", venue, got, err)
		}
		if _, err := cal.Next("2027-12-31", false, cutoff); !errors.Is(err, calendar.ErrOutside) {
			t.Fatalf("%s 越界 %v", venue, err)
		}
		if _, err := cal.Lookup("2027-01-04", cutoff.AddDate(0, 0, -8)); !errors.Is(err, calendar.ErrUnpublished) {
			t.Fatalf("%s 提前使用下年通知 %v", venue, err)
		}
	}
	if _, err := cn.Plan(model.VenueCIBM); !errors.Is(err, model.ErrUnsupported) {
		t.Fatalf("意外接受其他场所 %v", err)
	}
}

func TestSessionBoundaries(t *testing.T) {
	for _, venue := range venues {
		cal, err := cn.Plan(venue)
		if err != nil {
			t.Fatal(err)
		}
		d, err := cal.Lookup("2026-07-06", cutoff)
		if err != nil {
			t.Fatal(err)
		}
		after := calendar.AfterHours
		if venue == model.VenueBJSE {
			after = ""
		}
		for _, tc := range []struct {
			clock string
			want  calendar.SessionKind
		}{
			{"09:14", ""}, {"09:15", calendar.OpeningAuction}, {"09:25", ""},
			{"09:30", calendar.Continuous}, {"11:30", ""}, {"12:30", ""},
			{"13:00", calendar.Continuous}, {"14:57", calendar.ClosingAuction},
			{"15:00", ""}, {"15:05", after}, {"15:30", ""},
		} {
			at, err := time.Parse(time.RFC3339, string(d.Date)+"T"+tc.clock+":00+08:00")
			if err != nil {
				t.Fatal(err)
			}
			s, ok, err := d.SessionAt(at.UTC())
			if err != nil || ok != (tc.want != "") || s.Kind != tc.want {
				t.Fatalf("%s %s 时段 %v %v", venue, tc.clock, s, err)
			}
		}
	}
}

func TestRuleAndSpecialArrangements(t *testing.T) {
	cal, err := cn.Plan(model.VenueXSHE)
	if err != nil {
		t.Fatal(err)
	}
	const effective model.Date = "2026-07-06"
	for _, tc := range []struct {
		date model.Date
		asOf time.Time
		want int
	}{
		{"2026-07-03", cutoff, 4},
		{effective, time.Date(2026, 4, 23, 0, 0, 0, 0, time.UTC), 4},
		{effective, cutoff, 5},
	} {
		day, err := cal.Lookup(tc.date, tc.asOf)
		if err != nil || len(day.Sessions) != tc.want {
			t.Fatalf("%s 截至 %s 场次 %v %v", tc.date, tc.asOf, day, err)
		}
	}
	if _, err := cal.Lookup(effective, time.Date(2026, 4, 24, 0, 0, 0, 0, time.UTC)); !errors.Is(err, model.ErrTimeUncertain) {
		t.Fatalf("不能推断规则公布日的具体时刻 %v", err)
	}

	// 以下调整仅作演练，按首次公开和修订时间选择，不改变原快照。
	closed, err := cal.Lookup(effective, cutoff)
	if err != nil {
		t.Fatal(err)
	}
	closed.Status, closed.Sessions = calendar.TemporaryClosure, nil
	closed.Version, closed.Reason = "exercise.1", "模拟全天临时休市"
	closed.Revised = &model.Publication{Day: "2026-07-02", Zone: cal.Info().Zone}
	unknown := closed
	unknown.Status, unknown.Version, unknown.Reason = calendar.Open, "exercise.2", "模拟复市但尚未公布时段"
	unknown.Revised = &model.Publication{Day: "2026-07-05", Zone: cal.Info().Zone}
	changed, err := cn.Plan(model.VenueXSHE, unknown, closed)
	if err != nil {
		t.Fatal(err)
	}
	next, err := changed.Next("2026-07-03", false, time.Date(2026, 7, 4, 0, 0, 0, 0, time.UTC))
	if err != nil || next.Date != "2026-07-07" {
		t.Fatalf("临时休市未生效 %s %v", next.Date, err)
	}
	d, err := changed.Lookup(effective, cutoff)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := d.SessionAt(time.Date(2026, 7, 6, 2, 0, 0, 0, time.UTC)); !errors.Is(err, calendar.ErrSessions) {
		t.Fatalf("缺时段不能借用常规计划 %v", err)
	}
	short, err := cal.Lookup(effective, cutoff)
	if err != nil {
		t.Fatal(err)
	}
	short.Version, short.Reason = "exercise.3", "模拟仅上午交易"
	short.Revised = &model.Publication{Day: "2026-07-05", Zone: cal.Info().Zone}
	short.Sessions = short.Sessions[:2]
	changed, err = cn.Plan(model.VenueXSHE, short)
	if err != nil {
		t.Fatal(err)
	}
	d, err = changed.Lookup(effective, cutoff)
	if err != nil || len(d.Sessions) != 2 {
		t.Fatalf("未按特别安排替换整日场次 %v %v", d, err)
	}
	short.Date = "2026-07-07"
	if _, err := cn.Plan(model.VenueXSHE, short); !errors.Is(err, model.ErrInvalidTime) {
		t.Fatalf("场次串日 %v", err)
	}
}

func TestSpecialArrangementSurvivesRuleRevision(t *testing.T) {
	cal, err := cn.Plan(model.VenueXSHG)
	if err != nil {
		t.Fatal(err)
	}
	ordinary, err := cal.Lookup("2026-07-06", cutoff)
	if err != nil {
		t.Fatal(err)
	}
	april := func(day int) time.Time { return time.Date(2026, 4, day, 0, 0, 0, 0, time.UTC) }
	late := ordinary
	late.Status, late.Sessions = calendar.TemporaryClosure, nil
	late.Version, late.Reason = "later", "晚于常规规则发布的临时休市"
	late.Revised = &model.Publication{Day: "2026-04-28", Zone: cal.Info().Zone}
	withLate, err := cn.Plan(model.VenueXSHG, late)
	if err != nil {
		t.Fatal(err)
	}
	if day, err := withLate.Lookup(late.Date, april(25)); err != nil || len(day.Sessions) != 5 {
		t.Fatalf("后发专项通知不能影响公布前的常规规则 %v %v", day, err)
	}
	late.Revised = &model.Publication{Day: "2026-04-24", Zone: cal.Info().Zone}
	sameDay, err := cn.Plan(model.VenueXSHG, late)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sameDay.Lookup(late.Date, april(25)); !errors.Is(err, calendar.ErrConflict) {
		t.Fatalf("不能推断同日公开的专项与常规规则先后 %v", err)
	}
	for _, tc := range []struct {
		name     string
		status   calendar.Status
		sessions int
	}{
		{"全天休市", calendar.TemporaryClosure, 0},
		{"仅上午开市", calendar.Open, 2},
		{"场次未定", calendar.Open, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			change := ordinary
			change.Status, change.Sessions = tc.status, ordinary.Sessions[:tc.sessions]
			change.Version, change.Reason = "change", tc.name
			change.Revised = &model.Publication{Day: "2026-04-20", Zone: cal.Info().Zone}
			restore := ordinary
			restore.Version, restore.Reason = "restore", "明确恢复当日常规交易"
			restore.Revised = &model.Publication{Day: "2026-04-28", Zone: cal.Info().Zone}
			plan, err := cn.Plan(model.VenueXSHG, restore, change)
			if err != nil {
				t.Fatal(err)
			}
			before, err := plan.Lookup(change.Date, april(19))
			if err != nil || before.Status != calendar.Open || len(before.Sessions) != 4 {
				t.Fatalf("提前使用临时安排 %v %v", before, err)
			}
			for _, day := range []int{21, 24, 25} {
				got, err := plan.Lookup(change.Date, april(day))
				if err != nil || got.Version != change.Version || got.Status != tc.status || len(got.Sessions) != tc.sessions {
					t.Fatalf("4 月 %d 日应保留专项调整 %v %v", day, got, err)
				}
			}
			after, err := plan.Lookup(change.Date, april(29))
			if err != nil || after.Version != restore.Version || len(after.Sessions) != 5 {
				t.Fatalf("未按专项通知恢复交易 %v %v", after, err)
			}
		})
	}
}
