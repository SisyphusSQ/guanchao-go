package calendar_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

var cutoff = time.Date(2025, 1, 8, 0, 0, 0, 0, time.UTC)

func info() calendar.Info {
	return calendar.Info{Market: "CN", Venue: "XSHE", Zone: "Asia/Shanghai", Source: "handbook", Method: model.MethodCustom, Origin: model.OriginRaw, Dates: model.DateRange{Start: "2024-12-27", End: "2025-01-08"}}
}
func entry(day model.Date, status calendar.Status) calendar.Day {
	return calendar.Day{Date: day, Status: status, Version: "v1", Published: model.Publication{Day: "2024-12-01", Zone: "Asia/Shanghai"}}
}
func mustCalendar(t *testing.T, i calendar.Info, ds ...calendar.Day) *calendar.Calendar {
	t.Helper()
	c, err := calendar.New(i, ds)
	if err != nil {
		t.Fatal(err)
	}
	return c
}
func instant(t *testing.T, text string) model.Instant {
	t.Helper()
	at, err := model.ParseInstant(text)
	if err != nil {
		t.Fatal(err)
	}
	return at
}

func TestAdjacentAndClosedRange(t *testing.T) {
	// 自行构造的跨年长假，不代表实际交易所安排。
	c := mustCalendar(t, info(),
		entry("2025-01-02", calendar.Open), entry("2024-12-27", calendar.Open),
		entry("2024-12-28", calendar.Weekend), entry("2024-12-29", calendar.Weekend),
		entry("2024-12-30", calendar.Holiday), entry("2024-12-31", calendar.Holiday),
		entry("2025-01-01", calendar.Holiday), entry("2025-01-04", calendar.Weekend),
		entry("2025-01-05", calendar.Unpublished))
	for _, tc := range []struct {
		from       model.Date
		include    bool
		next, prev model.Date
	}{
		{"2024-12-30", true, "2025-01-02", "2024-12-27"},
		{"2025-01-02", true, "2025-01-02", "2025-01-02"},
	} {
		next, err := c.Next(tc.from, tc.include, cutoff)
		if err != nil || next.Date != tc.next {
			t.Fatal(next, err)
		}
		prev, err := c.Previous(tc.from, tc.include, cutoff)
		if err != nil || prev.Date != tc.prev {
			t.Fatal(prev, err)
		}
	}
	day, err := c.Previous("2025-01-02", false, cutoff)
	if err != nil || day.Date != "2024-12-27" {
		t.Fatal(day, err)
	}
	var located *calendar.DayError
	if _, err := c.Next("2025-01-02", false, cutoff); !errors.Is(err, calendar.ErrGap) || !errors.As(err, &located) || located.Date != "2025-01-03" {
		t.Fatal(err)
	}
	if _, err := c.Next("2025-01-04", false, cutoff); !errors.Is(err, calendar.ErrUnpublished) {
		t.Fatal(err)
	}
	if _, err := c.Previous("2024-12-27", false, cutoff); !errors.Is(err, calendar.ErrOutside) {
		t.Fatal(err)
	}
	closed, err := c.TradingDays(context.Background(), model.DateRange{Start: "2024-12-28", End: "2025-01-01"}, cutoff)
	if err != nil || !closed.Empty() {
		t.Fatal(closed, err)
	}
}

func TestPublicationAndAdjustment(t *testing.T) {
	start := entry("2025-01-02", calendar.Open)
	rev := start
	at := instant(t, "2025-01-02T08:00:00+08:00")
	rev.Revised = &model.Publication{At: &at}
	rev.Status, rev.Reason, rev.Version = calendar.TemporaryClosure, "synthetic weather notice", "v2"
	c := mustCalendar(t, info(), rev, start, start)
	if _, err := c.Lookup(start.Date, time.Date(2024, 11, 30, 0, 0, 0, 0, time.UTC)); !errors.Is(err, calendar.ErrUnpublished) {
		t.Fatal(err)
	}
	if _, err := c.Lookup(start.Date, time.Date(2024, 12, 1, 3, 0, 0, 0, time.UTC)); !errors.Is(err, model.ErrTimeUncertain) {
		t.Fatal(err)
	}
	before, err := c.Lookup(start.Date, at.Time().Add(-time.Nanosecond))
	if err != nil || before.Status != calendar.Open {
		t.Fatal(before, err)
	}
	if _, _, err := before.SessionAt(at.Time()); !errors.Is(err, calendar.ErrSessions) {
		t.Fatal(err)
	}
	after, err := c.Lookup(start.Date, at.Time())
	if err != nil || after.Status != calendar.TemporaryClosure || after.Reason != rev.Reason {
		t.Fatal(after, err)
	}
	if _, ok, err := after.SessionAt(at.Time()); err != nil || ok {
		t.Fatal(ok, err)
	}
	if _, err := mustCalendar(t, info(), start, entry(start.Date, calendar.Closed)).Lookup(start.Date, cutoff); !errors.Is(err, calendar.ErrConflict) {
		t.Fatalf("same-day conflict: %v", err)
	}
	later := entry(start.Date, calendar.Closed)
	later.Published.Day = "2024-12-15"
	if _, err := mustCalendar(t, info(), later, start).Lookup(start.Date, cutoff); !errors.Is(err, calendar.ErrConflict) {
		t.Fatalf("unrelated statements: %v", err)
	}
	future := entry(start.Date, calendar.Unpublished)
	future.Published = model.Publication{}
	if d, err := mustCalendar(t, info(), future, start).Lookup(start.Date, cutoff); err != nil || d.Status != calendar.Open {
		t.Fatal(d, err)
	}
}

func TestCalendarRevisionFirstInstant(t *testing.T) {
	local := instant(t, "2024-12-01T18:00:00+08:00")
	utc := instant(t, "2024-12-01T10:00:00Z")
	revised := instant(t, "2025-01-02T08:00:00+08:00")
	base := entry("2025-01-02", calendar.Open)
	base.Published = model.Publication{At: &local}
	change := entry(base.Date, calendar.Closed)
	change.Published = model.Publication{At: &utc}
	change.Revised, change.Version = &model.Publication{At: &revised}, "v2"
	got, err := mustCalendar(t, info(), base, change).Lookup(base.Date, revised.Time())
	if err != nil || got.Status != calendar.Closed || got.Published.At.String() != utc.String() {
		t.Fatal(got, err)
	}
}

func TestCrossMidnightAndBreak(t *testing.T) {
	i := info()
	i.Market, i.Venue, i.Zone = "US", "XSIM", "America/New_York"
	d := entry("2025-01-06", calendar.Open)
	at := instant(t, "2025-01-06T02:30:00.100Z") // 纽约当地周日 21:30，对应周一业务日。
	first := model.TimeRange{Start: time.Date(2025, 1, 6, 2, 0, 0, 0, time.UTC), End: time.Date(2025, 1, 6, 6, 0, 0, 0, time.UTC)}
	second := model.TimeRange{Start: first.End.Add(time.Hour), End: first.End.Add(2 * time.Hour)}
	d.Sessions = []calendar.Session{{Kind: calendar.Continuous, Period: second}, {Kind: "night", Period: first}}
	c := mustCalendar(t, i, d)
	d.Sessions[0].Period = first
	got, err := c.TradingTime(d.Date, at, cutoff)
	if err != nil {
		t.Fatal(err)
	}
	local, err := got.LocalDate()
	if err != nil || local != "2025-01-05" || got.TradingDay != d.Date || got.At.String() != at.String() {
		t.Fatal(got, local, err)
	}
	row, err := c.Lookup(d.Date, cutoff)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		at  time.Time
		yes bool
	}{{first.Start, true}, {first.End, false}, {second.Start, true}, {second.End, false}} {
		_, ok, err := row.SessionAt(tc.at)
		if err != nil || ok != tc.yes {
			t.Fatal(tc.at, ok, err)
		}
	}
	row.Sessions[0].Kind = "tampered"
	again, _ := c.Lookup(d.Date, cutoff)
	if again.Sessions[0].Kind != "night" {
		t.Fatal("snapshot changed")
	}
	if _, err := calendar.New(i, []calendar.Day{d}); !errors.Is(err, calendar.ErrConflict) {
		t.Fatal("overlap", err)
	}
}

func TestCalendarClientAndGaps(t *testing.T) {
	i := info()
	c := mustCalendar(t, i, entry("2024-12-27", calendar.Open), entry("2025-01-06", calendar.Closed))
	client := guanchao.NewClient()
	if err := c.Register(client); err != nil {
		t.Fatal(err)
	}
	s := guanchao.Selection{Source: i.Source, Method: i.Method}
	q := calendar.Request{Market: i.Market, Venue: i.Venue, Zone: i.Zone, Dates: i.Dates, AsOf: cutoff}
	got, err := guanchao.Query(context.Background(), client, calendar.Endpoint(), s, q)
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, calendar.ErrGap) || len(got.Records) != 2 || len(got.Failures) != 2 {
		t.Fatal(got, err)
	}
	if gap := *got.Failures[0].Coverage.Dates; gap.Start != "2024-12-28" || gap.End != "2025-01-05" {
		t.Fatal(gap)
	}
	if gap := *got.Failures[1].Coverage.Dates; gap.Start != "2025-01-07" || gap.End != i.Dates.End {
		t.Fatal(gap)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if r, err := c.TradingDays(ctx, i.Dates, cutoff); !errors.Is(err, context.Canceled) || r.Completeness != model.Failed {
		t.Fatal(r, err)
	}
	q.Zone = "UTC"
	if _, err := guanchao.Query(context.Background(), client, calendar.Endpoint(), s, q); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal(err)
	}
	q.Zone = i.Zone
	q.Dates.End = "2025-02-01"
	if err := guanchao.Check(client, calendar.Endpoint(), s, q); !errors.Is(err, model.ErrNotCovered) {
		t.Fatal(err)
	}
}

func TestCalendarEnvironments(t *testing.T) {
	const env = guanchao.Server | guanchao.Scheduled | guanchao.Offline
	i := info()
	cal := mustCalendar(t, i, entry("2024-12-31", calendar.Open), entry("2025-01-01", calendar.Holiday))
	s := guanchao.Selection{Source: i.Source, Method: i.Method}
	q := calendar.Request{Market: i.Market, Venue: i.Venue, Zone: i.Zone, Dates: model.DateRange{Start: "2024-12-31", End: "2025-01-01"}, AsOf: cutoff}
	for _, allow := range []guanchao.Environment{guanchao.Local, guanchao.Server | guanchao.Offline, env} {
		client := guanchao.NewClient(guanchao.WithEnvironment(env))
		var err error
		if allow == guanchao.Local {
			err = cal.Register(client)
		} else {
			err = cal.RegisterFor(client, allow)
		}
		if err != nil {
			t.Fatal(err)
		}
		r, err := guanchao.Query(t.Context(), client, calendar.Endpoint(), s, q)
		if allow != env {
			if !errors.Is(err, model.ErrUnsupported) || len(r.Records) != 0 {
				t.Fatal(allow, r, err)
			}
			continue
		}
		if err != nil || len(r.Records) != 2 || r.Records[1].Value.Status != calendar.Holiday || r.Meta.Method != i.Method {
			t.Fatal(r, err)
		}
		outside := q
		outside.Dates.End = "2025-01-09"
		if err := guanchao.Check(client, calendar.Endpoint(), s, outside); !errors.Is(err, model.ErrNotCovered) {
			t.Fatal(err)
		}
	}
	// 导入交易所文件必须走原有的专用入口，不能通过通用日历登记其保留标识。
	i.Source, i.Method = "s15", model.MethodFile
	if err := mustCalendar(t, i).RegisterFor(guanchao.NewClient(), env); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal(err)
	}
}

func TestFailureEvidenceSurvivesJSON(t *testing.T) {
	c := mustCalendar(t, info(), entry("2025-01-02", calendar.Unpublished),
		entry("2025-01-03", calendar.Holiday), entry("2025-01-03", calendar.Open))
	got, err := c.TradingDays(context.Background(), model.DateRange{Start: "2025-01-01", End: "2025-01-03"}, cutoff)
	if !errors.Is(err, calendar.ErrConflict) || !errors.Is(err, calendar.ErrUnpublished) || !errors.Is(err, calendar.ErrGap) {
		t.Fatal(err)
	}
	data, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	var decoded model.Result[calendar.Day]
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	if len(decoded.Failures) != 3 || decoded.Completeness != model.Failed {
		t.Fatal(decoded)
	}
	for n, obj := range []string{"calendar.gap", "calendar.unpublished", "calendar.conflict"} {
		if decoded.Failures[n].Object != obj {
			t.Error(n, decoded.Failures[n])
		}
	}
}
