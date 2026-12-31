package macro_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2/macro"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func calendarFile(event string) string {
	return "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:test\r\nBEGIN:VEVENT\r\nUID:monthly-\r\n survey\r\nDTSTAMP:20240201T160000Z\r\n" + event + "\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"
}

func TestCalendarSnapshots(t *testing.T) {
	const zone = "America/New_York"
	d := definition()
	d.Market, d.Zone = "US", zone
	var notices []macro.Notice
	for i, v := range []struct{ known, event string }{
		{"2024-02-10T09:00:00Z", "DTSTART;TZID=America/New_York:20240308T160000"},
		{"2024-03-05T09:00:00Z", "DTSTART;TZID=America/New_York:20240311T160000\r\nSEQUENCE:1"},
	} {
		plans, err := macro.ReadICalendar(t.Context(), strings.NewReader(calendarFile(v.event)), zone, instant(v.known))
		plan := plans["monthly-survey"]
		if err != nil || int(plan.Sequence) != i || plan.Planned.At == nil {
			t.Fatal(plan, err)
		}
		notices = append(notices, plan.Notice)
	}
	first := release("2024-01-31", "0.0", "2024-03-11T16:00:00-04:00")
	next := release(first.End, "0.1", "2024-04-01T16:00:00-04:00")
	next.Version, next.Replaces = "revised", first.Version
	c := calendarFixture(t, []macro.Series{{Definition: d, Releases: []macro.Release{first, next}}}, macro.Event{
		ID: "monthly-survey", Key: d.Key, End: first.End, Notices: notices,
	})
	q := macro.CalendarQuery{Zone: "Asia/Shanghai", Dates: model.DateRange{Start: "2024-03-01", End: "2024-03-31"}}
	for _, tc := range []struct {
		as     string
		day    model.Date
		hour   int
		status macro.EventStatus
		value  string
	}{
		{"2024-02-10T08:59:59Z", "", 0, "", ""},
		{"2024-02-10T09:00:00Z", "2024-03-09", 5, macro.Scheduled, ""},
		{"2024-03-05T09:00:00Z", "2024-03-12", 4, macro.Scheduled, ""},
		{"2024-03-11T20:00:00Z", "2024-03-12", 4, macro.Released, "0.0"},
		{"2024-04-02T00:00:00Z", "2024-03-12", 4, macro.Revised, "0.1"},
	} {
		q.AsOf = asOf(tc.as)
		r, err := c.Lookup(t.Context(), q)
		if err != nil {
			t.Fatal(err)
		}
		if tc.day == "" && r.Empty() {
			continue
		}
		if len(r.Records) != 1 {
			t.Fatal(tc.as, r)
		}
		a := r.Records[0].Value
		if a.Status != tc.status || a.LocalDates.Start != tc.day || a.LocalTime == nil || a.LocalTime.Hour() != tc.hour {
			t.Fatal(tc.as, a)
		}
		if len(a.Releases) == 0 && tc.value == "" {
			continue
		}
		if len(a.Releases) == 0 || a.Releases[len(a.Releases)-1].Value.Number.String() != tc.value {
			t.Fatal(tc.as, a.Releases)
		}
	}
}

func TestICalendarLimits(t *testing.T) {
	read := func(text string) (macro.Plan, error) {
		plans, err := macro.ReadICalendar(t.Context(), strings.NewReader(calendarFile(text)), "America/New_York", instant("2024-02-10T09:00:00Z"))
		return plans["monthly-survey"], err
	}
	p, err := read("STATUS:CANCELLED\r\nDTSTART;VALUE=DATE:20240307")
	if err != nil || p.Status != macro.Canceled || p.Planned.At != nil || p.Planned.Day != "2024-03-07" || p.Planned.Zone != "America/New_York" {
		t.Fatal(p, err)
	}
	if p, err := read("DTSTART:20241103T063000Z"); err != nil || p.Planned.At == nil || p.Planned.At.String() != "2024-11-03T06:30:00Z" {
		t.Fatal(p, err)
	}
	for _, tc := range []struct {
		text string
		err  error
	}{
		{"DTSTART:20240307T090000", model.ErrUnsupported},
		{"DTSTART;TZID=America/New_York:20241103T013000", model.ErrTimeUncertain},
		{"DTSTART;TZID=America/New_York:20240310T023000", model.ErrInvalidTime},
		{"DTSTART:20240307T140000Z\r\nRRULE:FREQ=MONTHLY", model.ErrUnsupported},
		{"DTSTART:20240307T140000Z\r\nEND:VEVENT\r\nBEGIN:VEVENT\r\nUID:monthly-survey\r\nSTATUS:CANCELLED", model.ErrVersionConflict},
		{"STATUS:CONFIRMED", macro.ErrEvent},
	} {
		if _, err := read(tc.text); !errors.Is(err, tc.err) {
			t.Fatal(tc.text, err)
		}
	}
}

// 同一 UID 可在不同时间取得的文件中改期。获得可靠来源依据后，按可见时间将
// 两版 Notice 存入同一 Event.Notices，交给 NewCalendar 与对应序列的版本链关联。
func ExampleReadICalendar() {
	file := `BEGIN:VCALENDAR
VERSION:2.0
PRODID:example
BEGIN:VEVENT
UID:monthly-survey
SEQUENCE:2
DTSTAMP:20240201T160000Z
DTSTART;TZID=America/New_York:20240311T160000
END:VEVENT
END:VCALENDAR`
	known := model.Publication{Day: "2024-03-05", Zone: "America/New_York"}
	plans, err := macro.ReadICalendar(context.Background(), strings.NewReader(file), "America/New_York", known)
	if err != nil {
		fmt.Println(err)
		return
	}
	p := plans["monthly-survey"]
	fmt.Println(p.Sequence, p.Status, p.Known.Day, p.Planned.At)
	// Output: 2 scheduled 2024-03-05 2024-03-11T16:00:00-04:00
}
