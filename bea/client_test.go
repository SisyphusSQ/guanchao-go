package bea_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/admission"
	"github.com/SisyphusSQ/guanchao-go/v2/bea"
	"github.com/SisyphusSQ/guanchao-go/v2/macro"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

type transport func(*http.Request) (*http.Response, error)

func (t transport) RoundTrip(r *http.Request) (*http.Response, error) { return t(r) }

const header = "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nTZID:America/New_York\r\nX-WR-TIMEZONE:America/New_York\r\n"
const end = "END:VCALENDAR\r\n"

func event(uid, text string) string {
	return "BEGIN:VEVENT\r\nUID:" + uid + "\r\nDTSTAMP:20240101T000000Z\r\n" + text + "\r\nEND:VEVENT\r\n"
}

func query(t *testing.T, status int, body string) (model.Result[bea.Event], error) {
	t.Helper()
	calls := 0
	c, err := bea.NewClient(bea.Config{Transport: transport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != "GET" || r.URL.String() != "https://www.bea.gov/news/schedule/ics/online-calendar-subscription.ics" || r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
			t.Fatal("订阅请求越界")
		}
		return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": []string{"text/plain; charset=utf-8"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}, gc.WithEnvironment(gc.Server|gc.Scheduled))
	if err != nil {
		t.Fatal(err)
	}
	r, err := gc.Query(t.Context(), c, bea.ScheduleEndpoint(), gc.Selection{Source: bea.Source, Method: model.MethodOnline, Use: admission.PersonalResearch}, bea.ScheduleQuery{Zone: "Asia/Shanghai"})
	if calls != 1 {
		t.Fatal(calls, err)
	}
	return r, err
}

func TestSchedule(t *testing.T) {
	winter := "SUMMARY:First\\,\r\n  estimate\r\nDTSTART;VALUE=DATE-TIME:20270128T133000Z\r\nSEQUENCE:2"
	body := header + event("summer", "SUMMARY:Other\r\nDTSTART:20270728T123000Z") + event("b", winter) + event("a", winter) + event("later", "SUMMARY:Late\r\nDTSTART:20270728T173000Z") + end
	r, err := query(t, 200, body)
	if err != nil || len(r.Records) != 4 || r.Completeness != model.Complete || r.Meta.Collected == nil {
		t.Fatal(r, err)
	}
	first := r.Records[0].Value
	if first.Reference != "a" || first.Summary != "First, estimate" || first.Sequence != 2 || first.Status != macro.Scheduled || !first.Known.At.Time().Equal(r.Meta.Collected.Time()) || first.ReleaseZone != "America/New_York" {
		t.Fatal(first)
	}
	for i, clock := range []string{"2027-01-28 21:30", "2027-01-28 21:30", "2027-07-28 20:30", "2027-07-29 01:30"} {
		if r.Records[i].Value.LocalTime.Format("2006-01-02 15:04") != clock {
			t.Fatal(i, r.Records[i])
		}
	}
}

func TestAsOf(t *testing.T) {
	var snapshots []model.Result[bea.Event]
	base := time.Date(2024, 1, 5, 2, 0, 0, 0, time.UTC)
	for i, row := range []string{
		event("x", "SUMMARY:X\r\nDTSTART;VALUE=DATE:20240308"),
		event("x", "SUMMARY:X\r\nDTSTART:20240308T133000Z\r\nSEQUENCE:1"),
		event("x", "SUMMARY:X\r\nDTSTART:20240311T123000Z\r\nSEQUENCE:2"),
		event("other", "SUMMARY:Y\r\nDTSTART:20240311T123000Z"),
		event("x", "STATUS:CANCELLED\r\nSEQUENCE:3"),
	} {
		r, err := query(t, 200, header+row+end)
		if err != nil {
			t.Fatal(i, err)
		}
		stamp, _ := model.ParseInstant(base.Add(time.Duration(i) * time.Minute).Format(time.RFC3339))
		r.Meta.Collected = &stamp
		r.Records[0].Value.Known = model.Publication{At: &stamp}
		if _, err = json.Marshal(r); err != nil {
			t.Fatal(i, err)
		}
		snapshots = append(snapshots, r)
	}
	h, err := bea.History(t.Context(), "x", base.Add(4*time.Minute), snapshots...)
	if err != nil || len(h) != 5 || h[0].Event.LocalTime != nil || h[0].Event.LocalDates.End != "2024-03-09" || h[1].TimeChanged || !h[2].TimeChanged || h[3].Event != nil || h[4].Event.Status != macro.Canceled || h[4].Event.LocalDates != nil {
		t.Fatal(h, err)
	}
	earlier, err := bea.History(t.Context(), "x", base.Add(2*time.Minute-time.Nanosecond), snapshots...)
	if err != nil || len(earlier) != 2 {
		t.Fatal(earlier, err)
	}
	if _, err = bea.History(t.Context(), "x", base.Add(-time.Second), snapshots...); !errors.Is(err, model.ErrNotCovered) {
		t.Fatal(err)
	}
	if _, err = bea.History(t.Context(), "x", base, snapshots[0], snapshots[0]); !errors.Is(err, model.ErrVersionConflict) {
		t.Fatal(err)
	}
	snapshots[0].Records[0].Value.Known = snapshots[1].Records[0].Value.Known
	if _, err = bea.History(context.Background(), "x", base, snapshots...); !errors.Is(err, model.ErrInvalidResult) {
		t.Fatal(err)
	}
}

func TestSubscriptionErrors(t *testing.T) {
	x := event("x", "SUMMARY:X\r\nDTSTART:20240311T123000Z")
	r, err := query(t, 200, header+x+event("y", "DTSTART:20240311T123000Z")+end)
	if !errors.Is(err, model.ErrPartial) || len(r.Records) != 1 || len(r.Failures) != 1 {
		t.Fatal(r, err)
	}
	for _, tc := range []struct {
		status int
		body   string
		want   error
	}{
		{403, "", gc.ErrPermissionDenied}, {429, "", model.ErrRateLimited},
		{200, header + end, model.ErrNotCovered},
		{200, header + x + x + end, model.ErrVersionConflict},
		{200, strings.Replace(header, "New_York", "Chicago", 1) + x + end, model.ErrProtocol},
	} {
		r, err := query(t, tc.status, tc.body)
		if !errors.Is(err, tc.want) || len(r.Records) != 0 {
			t.Fatal(tc.status, tc.want, err, r)
		}
	}
}

func TestSchedulePrecisionChanges(t *testing.T) {
	q := func(fields string) model.Result[bea.Event] {
		t.Helper()
		r, err := query(t, 200, header+event("x", fields)+end)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	snapshots := []model.Result[bea.Event]{
		q("SUMMARY:X\r\nDTSTART:20240308T133000Z"),
		q("SUMMARY:X\r\nDTSTART;VALUE=DATE:20240308"),
		q("SUMMARY:X\r\nDTSTART:20240308T143000Z"),
	}
	for i := range snapshots {
		stamp, _ := model.ParseInstant(time.Date(2024, 1, 4, 0, i, 0, 0, time.UTC).Format(time.RFC3339))
		snapshots[i].Meta.Collected = &stamp
		snapshots[i].Records[0].Value.Known = model.Publication{At: &stamp}
	}
	h, err := bea.History(t.Context(), "x", snapshots[2].Meta.Collected.Time(), snapshots...)
	if err != nil || len(h) != 3 || h[1].TimeChanged || !h[2].TimeChanged {
		t.Fatal("日期细化后应和上次明确时刻对照", err)
	}
	canceled := q("STATUS:CANCELLED")
	if canceled.Meta.Precision != model.PrecisionUnknown {
		t.Fatal("没有计划时间，不能标为秒级")
	}
}
