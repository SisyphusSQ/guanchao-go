package macro_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	m "github.com/SisyphusSQ/guanchao-go/v2/macro"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func calendarFixture(t *testing.T, s []m.Series, events ...m.Event) *m.Calendar {
	t.Helper()
	c, err := m.NewCatalog("domestic-and-abroad", s)
	if err != nil {
		t.Fatal(err)
	}
	cal, err := m.NewCalendar(c, events)
	if err != nil {
		t.Fatal(err)
	}
	return cal
}

func asOf(s string) time.Time { return instant(s).At.Time() }

func TestDelayReleaseAndRevision(t *testing.T) {
	ctx := context.Background()
	d := definition()
	d.Market, d.Region, d.Zone = "US", "nation", "America/New_York"
	first := release("2024-01-31", "2.4", "2024-03-11T16:15:00-04:00")
	next := release(first.End, "2.1", "2024-04-08T12:00:00Z")
	next.Version, next.Replaces, next.Reference = "new", "first", "correction"
	n := m.Notice{Status: m.Scheduled, Known: instant("2024-02-01T13:00:00Z"), Planned: instant("2024-03-08T16:00:00-05:00"), Reference: "calendar"}
	wait := m.Notice{Status: m.Delayed, Known: instant("2024-03-08T15:00:00Z"), Reference: "weather"}
	delay := m.Notice{Status: m.Delayed, Known: instant("2024-03-09T13:00:00Z"), Planned: instant("2024-03-11T16:00:00-04:00"), Reference: "new date"}
	expect := m.Indication{Source: "survey", Reference: "sample", End: first.End, Published: instant("2024-03-05T00:00:00Z"), Value: release(first.End, "2.5", "2024-03-05T00:00:00Z").Value}
	prior := m.Indication{Source: "statistics", Reference: "prior", End: "2023-12-31", Published: instant("2024-02-01T10:00:00Z"), Value: first.Value}
	e := m.Event{ID: "release-1", Key: d.Key, End: first.End, Notices: []m.Notice{n, wait, delay}, Expectations: []m.Indication{expect}, Previous: []m.Indication{prior}}
	cal := calendarFixture(t, []m.Series{{Definition: d, Releases: []m.Release{next, first}}}, e, e)
	cli := gc.NewClient()
	if err := cal.Register(cli); err != nil {
		t.Fatal(err)
	}
	sel := gc.Selection{Source: "domestic-and-abroad", Method: model.MethodCustom}
	q := m.CalendarQuery{Dates: model.DateRange{Start: "2024-03-01", End: "2024-03-31"}, Zone: "Asia/Shanghai"}
	lookup := func(as string, n int) m.CalendarEntry {
		t.Helper()
		q.AsOf = asOf(as)
		r, err := gc.Query(ctx, cli, m.CalendarEndpoint(), sel, q)
		if err != nil || len(r.Records) != n {
			t.Fatal(as, r, err)
		}
		if n == 0 {
			return m.CalendarEntry{}
		}
		return r.Records[0].Value
	}
	lookup("2024-02-01T12:59:59Z", 0)
	a := lookup("2024-02-01T13:00:00Z", 1)
	if a.LocalDates.Start != "2024-03-09" || a.LocalTime.Hour() != 5 || len(a.Previous) != 1 || len(a.Expectations) != 0 || len(a.Releases) != 0 || len(a.Notices) != 1 {
		t.Fatal(a)
	}
	raw, err := json.Marshal(a)
	if err != nil || strings.Contains(string(raw), "correction") || strings.Contains(string(raw), "weather") {
		t.Fatal(string(raw), err)
	}
	a = lookup("2024-03-08T22:00:00Z", 1)
	if a.Status != m.Delayed || len(a.Releases) != 0 || a.Notices[1].Planned.At != nil || len(a.Expectations) != 1 {
		t.Fatal(a)
	}
	a = lookup("2024-03-11T20:10:00Z", 1)
	if a.LocalDates.Start != "2024-03-12" || a.LocalTime.Hour() != 4 || a.Status != m.Delayed || len(a.Releases) != 0 {
		t.Fatal(a)
	}
	a = lookup("2024-03-11T20:15:00Z", 1)
	if a.Status != m.Released || a.LocalTime.Minute() != 15 || len(a.Releases) != 1 || a.Releases[0].Value.Number.String() != "2.4" {
		t.Fatal(a)
	}
	*a.Releases[0].Value.Number = model.DecimalFromInt(0)
	*a.Expectations[0].Value.Number = model.DecimalFromInt(0)
	a = lookup("2024-04-08T12:00:00Z", 1)
	if a.Status != m.Revised || a.LocalDates.Start != "2024-03-12" || len(a.Releases) != 2 || a.Releases[0].Value.Number.String() != "2.4" || a.Expectations[0].Value.Number.String() != "2.5" {
		t.Fatal(a)
	}
	q.Zone = "America/New_York"
	b := lookup("2024-04-08T12:00:00Z", 1)
	if !a.LocalTime.Equal(*b.LocalTime) || b.LocalDates.Start != "2024-03-11" || b.LocalTime.Hour() != 16 {
		t.Fatal(b)
	}
	q.Dates = model.DateRange{Start: "2024-04-01", End: "2024-04-30"}
	lookup("2024-04-08T12:00:00Z", 0)
}

func TestDayPrecisionAndCancellation(t *testing.T) {
	d := definition()
	r := release("2024-02-29", "1", "2024-03-09T01:00:00Z")
	r.Published = model.Publication{Day: "2024-03-10", Zone: d.Zone}
	n := m.Notice{Status: m.Scheduled, Known: instant("2024-02-01T00:00:00Z"), Planned: r.Published, Reference: "date-only"}
	e := m.Event{ID: "event", Key: d.Key, End: r.End, Notices: []m.Notice{n}}
	other := d
	other.Market, other.Zone = "US", "America/New_York"
	n.Planned = instant("2024-03-09T09:00:00-05:00")
	cancel := m.Notice{Status: m.Canceled, Known: instant("2024-03-08T10:00:00-05:00"), Reference: "closure"}
	f := m.Event{ID: "cancelled", Key: other.Key, End: r.End, Notices: []m.Notice{n, cancel}}
	cal := calendarFixture(t, []m.Series{{Definition: d, Releases: []m.Release{r}}, {Definition: other}}, e, f)
	q := m.CalendarQuery{Zone: "America/New_York", AsOf: asOf("2024-03-10T04:00:00Z"), Dates: model.DateRange{Start: "2024-03-09", End: "2024-03-09"}}
	got, err := cal.Lookup(context.Background(), q)
	if !errors.Is(err, model.ErrTimeUncertain) || !errors.Is(err, model.ErrPartial) || len(got.Records) != 2 {
		t.Fatal(got, err)
	}
	a, b := got.Records[0].Value, got.Records[1].Value
	if a.Status != m.Canceled || len(a.Releases) != 0 || a.Key.Market != "US" || b.LocalTime != nil || len(b.Releases) != 0 || b.Status != m.Scheduled || !b.BoundaryUncertain {
		t.Fatal(a, b)
	}
	q.Market = "CN"
	q.Dates.End = "2024-03-10"
	q.AsOf = asOf("2024-03-10T16:00:00Z")
	got, err = cal.Lookup(context.Background(), q)
	if err != nil || len(got.Records) != 1 {
		t.Fatal(got, err)
	}
	b = got.Records[0].Value
	if b.Status != m.Released || b.LocalDates != q.Dates || b.LocalTime != nil || b.BoundaryUncertain || len(b.Releases) != 1 {
		t.Fatal(b)
	}
	q.Zone = "Local"
	if _, err = cal.Lookup(context.Background(), q); !errors.Is(err, model.ErrInvalidTime) {
		t.Fatal(err)
	}
}

func TestCalendarConflicts(t *testing.T) {
	d := definition()
	first := release("2024-01-31", "1", "2024-02-09T20:00:00Z")
	cat, err := m.NewCatalog("m-example", []m.Series{{Definition: d, Releases: []m.Release{first}}})
	if err != nil {
		t.Fatal(err)
	}
	e := m.Event{ID: "no-plan", Key: d.Key, End: first.End}
	cal, err := m.NewCalendar(cat, []m.Event{e})
	if err != nil {
		t.Fatal(err)
	}
	q := m.CalendarQuery{Zone: "UTC", AsOf: asOf("2024-02-09T19:59:59Z"), Dates: model.DateRange{Start: "2024-02-09", End: "2024-02-09"}}
	if r, err := cal.Lookup(context.Background(), q); err != nil || len(r.Records) > 0 {
		t.Fatal(r, err)
	}
	e2 := e
	e2.ID = "duplicate"
	if _, err = m.NewCalendar(cat, []m.Event{e, e2}); !errors.Is(err, model.ErrVersionConflict) {
		t.Fatal(err)
	}
	e.Notices = []m.Notice{{Known: instant("2024-02-11T00:00:00Z"), Planned: first.Published, Reference: "late", Status: m.Scheduled}}
	if _, err = m.NewCalendar(cat, []m.Event{e}); !errors.Is(err, m.ErrEvent) {
		t.Fatal(err)
	}
	e.Notices = nil
	e.Previous = []m.Indication{{Source: "self", Reference: "self", Published: first.Published, Value: first.Value, End: e.End}}
	if _, err = m.NewCalendar(cat, []m.Event{e}); !errors.Is(err, m.ErrEvent) {
		t.Fatal(err)
	}
	d.Archive = m.LatestOnly
	cat, err = m.NewCatalog("m-example", []m.Series{{Definition: d, Releases: []m.Release{first}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = m.NewCalendar(cat, []m.Event{e2}); !errors.Is(err, m.ErrArchive) {
		t.Fatal(err)
	}
}

func TestCanceledReportWithDataPublishedLater(t *testing.T) {
	d := definition()
	r := release("2024-03-31", "-1", "2024-05-16T08:00:00+08:00")
	n := m.Notice{Status: m.Scheduled, Known: instant("2024-02-01T00:00:00Z"), Planned: instant("2024-04-12T08:00:00+08:00"), Reference: "plan"}
	cancel := m.Notice{Status: m.Canceled, Known: instant("2024-04-11T08:00:00+08:00"), Reference: "cancel"}
	e := m.Event{ID: "monthly", End: r.End, Key: d.Key, Notices: []m.Notice{n, cancel}}
	cal := calendarFixture(t, []m.Series{{Definition: d, Releases: []m.Release{r}}}, e)
	q := m.CalendarQuery{Zone: d.Zone, Dates: model.DateRange{Start: "2024-04-12", End: "2024-04-12"}}
	for i, as := range []string{"2024-05-15T23:59:59Z", "2024-05-16T00:00:00Z"} {
		q.AsOf = asOf(as)
		result, err := cal.Lookup(context.Background(), q)
		if err != nil || len(result.Records) != 1 {
			t.Fatal(result, err)
		}
		v := result.Records[0].Value
		if v.Status != m.Canceled || len(v.Releases) != 0 || len(v.OtherReleases) != i || !v.LocalTime.Equal(n.Planned.At.Time()) {
			t.Fatal(v)
		}
	}
}

func TestCalendarAndSeriesPermissions(t *testing.T) {
	d := definition()
	first := release("2024-01-31", "0", "2024-03-11T16:15:00-04:00")
	cat, err := m.NewCatalog("economy", []m.Series{{Definition: d, Releases: []m.Release{first}}})
	if err != nil {
		t.Fatal(err)
	}
	cal, err := m.NewCalendar(cat, []m.Event{{ID: "release", Key: d.Key, End: first.End}})
	if err != nil {
		t.Fatal(err)
	}
	const env = gc.Server | gc.Offline | gc.Scheduled
	cli := gc.NewClient(gc.WithEnvironment(env))
	if err = cat.RegisterFor(cli, env&^gc.Scheduled); err != nil {
		t.Fatal(err)
	}
	if err = cal.RegisterFor(cli, env); err != nil {
		t.Fatal(err)
	}
	sel := gc.Selection{Source: "economy", Method: model.MethodCustom}
	q := m.CalendarQuery{Dates: model.DateRange{Start: "2024-03-01", End: "2024-03-31"}, Zone: "Asia/Shanghai", AsOf: asOf("2024-03-12T00:00:00Z")}
	r, err := gc.Query(t.Context(), cli, m.CalendarEndpoint(), sel, q)
	if err != nil || len(r.Records) != 1 || len(r.Records[0].Value.Releases) != 1 || r.Records[0].Value.Releases[0].Value.Number.String() != "0" {
		t.Fatal(r, err)
	}
	series := m.Query{Key: d.Key, Ends: model.DateRange{Start: first.End, End: first.End}, AsOf: q.AsOf}
	if _, err = gc.Query(t.Context(), cli, m.SeriesEndpoint(), sel, series); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal(err)
	}
}
