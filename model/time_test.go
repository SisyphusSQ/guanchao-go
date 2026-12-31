package model_test

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func moment(t *testing.T, raw string) *model.Instant {
	t.Helper()
	v, err := model.ParseInstant(raw)
	if err != nil {
		t.Fatal(err)
	}
	return &v
}

func TestCalendarBoundaries(t *testing.T) {
	for _, invalid := range []string{"", "0000-01-01", "2025-02-29", "2024-3-1"} {
		if _, err := model.ParseDate(invalid); !errors.Is(err, model.ErrInvalidTime) {
			t.Errorf("invalid day accepted: %q, %v", invalid, err)
		}
	}
	first := model.Date("2024-02-28")
	last, err := first.AddDays(2)
	if err != nil || last != "2024-03-01" {
		t.Fatal(last, err)
	}
	for _, r := range []model.DateRange{{first, last}, {first, first}} {
		if err := r.Validate(); err != nil || !r.Contains(r.Start) || !r.Contains(r.End) || r.Contains("2024-03-02") {
			t.Errorf("closed calendar range: %+v: %v", r, err)
		}
	}
	for _, r := range []model.DateRange{{}, {last, first}} {
		if !errors.Is(r.Validate(), model.ErrInvalidTime) {
			t.Errorf("invalid range %+v", r)
		}
	}
	start := moment(t, "2024-07-01T12:00:00+08:00").Time()
	end := start.Add(time.Hour)
	r := model.TimeRange{Start: start, End: end}
	if r.Validate() != nil || !r.Contains(start.UTC()) || r.Contains(end) {
		t.Fatal("expected half-open range")
	}
	r.Start = end
	if r.Validate() != nil || r.Contains(end) {
		t.Fatal("expected empty range")
	}
	r.End = start
	if !errors.Is(r.Validate(), model.ErrInvalidTime) {
		t.Fatal("reversed time range")
	}
}

func TestTradingDayAndPrecision(t *testing.T) {
	at := moment(t, "2024-07-01T21:30:00.1200+08:00")
	trade := model.TradingTime{At: *at, Zone: "Asia/Shanghai", TradingDay: "2024-07-02"}
	local, err := trade.LocalDate()
	if err != nil || local != "2024-07-01" || local == trade.TradingDay {
		t.Fatal(local, err)
	}
	if at.FractionDigits() != 4 {
		t.Fatal(at.FractionDigits())
	}
	b, err := json.Marshal(trade)
	if err != nil {
		t.Fatal(err)
	}
	var decoded model.TradingTime
	if err := json.Unmarshal(b, &decoded); err != nil || decoded.At.String() != at.String() || decoded.TradingDay != trade.TradingDay {
		t.Fatalf("round trip %s: %v", b, err)
	}
	atMidnight := moment(t, "2024-07-02T00:30:00+08:00").Time()
	for zone, want := range map[string]model.Date{"Asia/Shanghai": "2024-07-02", "America/New_York": "2024-07-01"} {
		if got, err := model.DateAt(atMidnight, zone); err != nil || got != want {
			t.Error(zone, got, err)
		}
	}
	for _, z := range []string{"", "Local", "Unknown/Market"} {
		if _, err := model.DateAt(atMidnight, z); !errors.Is(err, model.ErrInvalidTime) {
			t.Error(z, err)
		}
	}
	a := moment(t, "2024-11-03T01:30:00-04:00")
	c := moment(t, "2024-11-03T01:30:00-05:00")
	if c.Time().Sub(a.Time()) != time.Hour {
		t.Fatal("DST fold lost")
	}
	for _, bad := range []string{"2024-11-03", "2024-11-03T01:30:00", "2024-11-03T01:30:00-00:00", "2024-01-01T00:00:00.0000000001Z", "2024-01-01T01:30:00+24:00"} {
		if _, err := model.ParseInstant(bad); !errors.Is(err, model.ErrInvalidTime) {
			t.Errorf("accepted %q: %v", bad, err)
		}
	}
}

func TestPublicationSameEvidence(t *testing.T) {
	exact := func(s string) model.Publication { return model.Publication{At: moment(t, s)} }
	local := exact("2025-04-18T00:00:00.000+08:00")
	utc := exact("2025-04-17T16:00:00Z")
	day := model.Publication{Day: "2025-04-18", Zone: "Asia/Shanghai"}
	for _, tc := range []struct {
		name string
		a, b model.Publication
		want bool
	}{
		{"跨日和小数尾零", local, utc, true},
		{"相差一纳秒", local, exact("2025-04-17T16:00:00.000000001Z"), false},
		{"夏令时回拨", exact("2024-11-03T01:30:00-04:00"), exact("2024-11-03T01:30:00-05:00"), false},
		{"同日同时区", day, day, true},
		{"同日不同地区", day, model.Publication{Day: day.Day, Zone: "Asia/Singapore"}, false},
		{"不同日期", day, model.Publication{Day: "2025-04-19", Zone: day.Zone}, false},
		{"日期与当地午夜", day, local, false},
		{"缺失", model.Publication{}, model.Publication{}, false},
		{"缺时区", model.Publication{Day: day.Day}, model.Publication{Day: day.Day}, false},
		{"混合形式", local, model.Publication{At: utc.At, Day: day.Day, Zone: day.Zone}, false},
	} {
		if tc.a.SameEvidence(tc.b) != tc.want || tc.b.SameEvidence(tc.a) != tc.want {
			t.Error(tc.name)
		}
	}
	versions := []model.VersionTimes{{Published: local}, {Published: utc}}
	if _, err := model.LatestKnown(versions, utc.At.Time()); !errors.Is(err, model.ErrVersionConflict) {
		t.Fatal("同一时刻的不同版本仍然冲突", err)
	}
}

func TestLatestKnown(t *testing.T) {
	first := model.Publication{At: moment(t, "2024-04-01T16:30:00+08:00")}
	correction := model.Publication{At: moment(t, "2024-04-03T17:00:00+08:00")}
	base := model.VersionTimes{Effective: "2023-12-31", Published: first, Collected: moment(t, "2024-05-02T00:00:00Z")}
	second := base
	second.Revised = &correction
	for _, tt := range []struct {
		cutoff string
		want   int
	}{
		{"2024-04-01T10:00:00+08:00", -1},
		{"2024-04-01T08:30:00Z", 1},
		{"2024-04-03T16:59:59+08:00", 1},
		{"2024-04-03T17:00:00+08:00", 0},
	} {
		got, err := model.LatestKnown([]model.VersionTimes{second, base}, moment(t, tt.cutoff).Time())
		if err != nil || got != tt.want {
			t.Errorf("%s: %d %v", tt.cutoff, got, err)
		}
	}
	after := moment(t, "2024-04-04T00:00:00+08:00").Time()
	if _, err := model.LatestKnown([]model.VersionTimes{base, base}, after); !errors.Is(err, model.ErrVersionConflict) {
		t.Fatal(err)
	}
	onlyCollected := model.VersionTimes{Collected: base.Collected}
	if _, err := onlyCollected.VisibleAt(after); !errors.Is(err, model.ErrTimeUncertain) {
		t.Fatal(err)
	}
	invalid := model.VersionTimes{Published: correction, Revised: &first}
	if _, err := invalid.VisibleAt(after); !errors.Is(err, model.ErrInvalidTime) {
		t.Fatal(err)
	}
}

func TestDateOnlyVisibility(t *testing.T) {
	day := model.Publication{Day: "2024-11-03", Zone: "America/New_York"}
	for _, tt := range []struct {
		cutoff  string
		visible bool
		err     error
	}{
		{"2024-11-03T03:59:59Z", false, nil},
		{"2024-11-03T04:00:00Z", false, model.ErrTimeUncertain},
		{"2024-11-04T04:30:00Z", false, model.ErrTimeUncertain},
		{"2024-11-04T05:00:00Z", true, nil},
	} {
		got, err := day.VisibleAt(moment(t, tt.cutoff).Time())
		if got != tt.visible || !errors.Is(err, tt.err) {
			t.Error(tt.cutoff, got, err)
		}
	}
	b, err := json.Marshal(day)
	var decoded model.Publication
	if err != nil || json.Unmarshal(b, &decoded) != nil || decoded != day {
		t.Fatal(string(b), err)
	}
	a := model.VersionTimes{Published: day}
	b1 := model.VersionTimes{Published: model.Publication{At: moment(t, "2024-11-03T08:00:00Z")}}
	c := model.VersionTimes{Published: model.Publication{At: moment(t, "2024-11-03T21:00:00Z")}}
	d := model.VersionTimes{Published: model.Publication{At: moment(t, "2024-11-04T05:00:00Z")}}
	asOf := d.Published.At.Time()
	for _, versions := range [][]model.VersionTimes{{a, b1, c}, {b1, c, a}, {c, a, b1}} {
		if _, err := model.LatestKnown(versions, asOf); !errors.Is(err, model.ErrTimeUncertain) {
			t.Errorf("ordering: %v", err)
		}
		if got, err := model.LatestKnown(append(versions, d), asOf); got != 3 || err != nil {
			t.Errorf("latest: %d %v", got, err)
		}
	}
}

func TestPublicationLocalDays(t *testing.T) {
	for _, tc := range []struct {
		day   model.Date
		zone  string
		dates model.DateRange
	}{
		{"2024-03-10", "America/New_York", model.DateRange{Start: "2024-03-10", End: "2024-03-10"}},
		{"2024-03-10", "America/Panama", model.DateRange{Start: "2024-03-10", End: "2024-03-10"}},
		{"2024-11-03", "America/Panama", model.DateRange{Start: "2024-11-02", End: "2024-11-03"}},
	} {
		p := model.Publication{Day: tc.day, Zone: "America/New_York"}
		d, err := p.DatesIn(tc.zone)
		if err != nil || d != tc.dates {
			t.Fatal(tc, d, err)
		}
	}
	first := model.Publication{At: moment(t, "2024-11-03T01:30:00-04:00")}
	second := model.Publication{At: moment(t, "2024-11-03T01:30:00-05:00")}
	a, err := first.DatesIn("America/Guatemala")
	if err != nil || a.Start != "2024-11-02" || a.End != a.Start {
		t.Fatal(a, err)
	}
	b, err := second.DatesIn("America/Guatemala")
	if err != nil || b.Start != "2024-11-03" || b.End != b.Start {
		t.Fatal(b, err)
	}
}

func TestVersionAvailability(t *testing.T) {
	published := moment(t, "2024-11-03T01:30:00-04:00")
	supplied := moment(t, "2024-11-03T01:30:00-05:00")
	revised := moment(t, "2024-11-04T06:30:00.120Z")
	v := model.VersionTimes{
		Published: model.Publication{At: published},
		Collected: moment(t, "2024-11-05T12:00:00Z"),
	}
	source := model.Publication{At: supplied}
	if ok, err := v.VisibleAt(published.Time()); !ok || err != nil {
		t.Fatal("原报已公开", err)
	}
	if ok, err := v.AvailableAt(supplied.Time().Add(-time.Nanosecond), source); ok || err != nil {
		t.Fatal("来源尚未提供", ok, err)
	}
	if ok, err := v.AvailableAt(supplied.Time(), source); !ok || err != nil {
		t.Fatal("来源在回拨后的同名时刻提供", ok, err)
	}
	if ok, err := v.AvailableAt(v.Collected.Time(), model.Publication{}); ok || !errors.Is(err, model.ErrTimeUncertain) {
		t.Fatal("采集时间不能替代来源证据", ok, err)
	}

	v.Revised = &model.Publication{At: revised}
	if ok, err := v.AvailableAt(revised.Time().Add(-time.Nanosecond), source); ok || err != nil {
		t.Fatal("即使来源提前提供，也不能在更正公开前使用", ok, err)
	}
	if ok, err := v.AvailableAt(revised.Time(), source); !ok || err != nil {
		t.Fatal("精确时刻包含左端点", ok, err)
	}
}

func TestAvailabilityAcrossLocalDays(t *testing.T) {
	v := model.VersionTimes{Published: model.Publication{Day: "2024-11-03", Zone: "Asia/Shanghai"}}
	source := model.Publication{Day: "2024-11-03", Zone: "America/New_York"}
	for _, tc := range []struct {
		asOf string
		ok   bool
		err  error
	}{
		{"2024-11-03T03:59:59Z", false, nil}, // 上海当日，纽约仍在前一日。
		{"2024-11-03T16:00:00Z", false, model.ErrTimeUncertain},
		{"2024-11-04T04:59:59Z", false, model.ErrTimeUncertain},
		{"2024-11-04T05:00:00Z", true, nil}, // 纽约这一天有 25 个小时。
	} {
		if ok, err := v.AvailableAt(moment(t, tc.asOf).Time(), source); ok != tc.ok || !errors.Is(err, tc.err) {
			t.Errorf("%s: %t, %v", tc.asOf, ok, err)
		}
	}
}
