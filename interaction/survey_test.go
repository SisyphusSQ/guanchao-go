package interaction_test

import (
	"context"
	"errors"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/content"
	"github.com/SisyphusSQ/guanchao-go/v2/interaction"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func session(id string) interaction.Session {
	n := 6
	return interaction.Session{ID: id, Day: dates.Start, Instrument: stock, Company: "甲", Reports: []interaction.Report{{
		Origin: origin("ref", "1", "02T09:00"), Method: "现场", Place: "会议室", Reported: &n, DetailStatus: interaction.Partial,
		Announcement: content.ID{Namespace: "issuer", Value: "announcement", Version: "1"},
		Details:      []interaction.Institution{{ID: "A", Name: "甲机构"}, {ID: "A", Name: "甲机构"}, {ID: "B", Name: "甲机构"}, {Anonymous: true}, {Anonymous: true}, {Name: "甲机构"}},
	}}}
}

func sessions(rows ...interaction.Session) interaction.Archive {
	return interaction.Archive{Source: query.Source, Venue: query.Venue, Dates: dates, Through: query.AsOf, Kind: interaction.Survey, Status: interaction.Complete, Sessions: rows}
}

func TestSurveyVisits(t *testing.T) {
	a, b := session("morning"), session("afternoon")
	for _, s := range []*interaction.Session{&a, &b} {
		s.Instrument.Venue = "BJSE"
	}
	x := sessions(a, b, a)
	x.Venue = "BJSE"
	q := query
	q.Venue = x.Venue
	q.Institution = "A"
	idx := open(t, x)
	ctx := context.Background()
	res, err := guanchao.Query(ctx, client(t, idx), interaction.SurveyEndpoint(), selection, q)
	if !errors.Is(err, model.ErrNotCovered) || !errors.Is(err, model.ErrPartial) || len(res.Records) != 2 {
		t.Fatal(res, err)
	}
	if res.Records[0].Value.Key() == res.Records[1].Value.Key() {
		t.Fatal("不同场次被合并")
	}
	for _, row := range res.Records {
		r := row.Value.Reports[0]
		if r.Reported == nil || *r.Reported != 6 || r.Announcement != a.Reports[0].Announcement || r.Counts() != (interaction.Counts{Rows: 6, Identified: 2, Repeated: 1, Unidentified: 3}) {
			t.Fatal(r)
		}
		r.Details[0].ID = "mutated"
		*r.Reported = 0
	}
	again, err := idx.Surveys(ctx, q)
	if !errors.Is(err, model.ErrPartial) || *again.Records[0].Value.Reports[0].Reported != 6 || again.Records[0].Value.Reports[0].Details[0].ID != "A" {
		t.Fatal(again, err)
	}
	q.Institution = "absent"
	res, err = idx.Surveys(ctx, q)
	if !errors.Is(err, model.ErrNotCovered) || len(res.Records) != 0 || res.Empty() {
		t.Fatal(res, err)
	}
}

func TestSurveyReleaseAndRevisions(t *testing.T) {
	s := session("event")
	s.Reports[0].Details = nil
	s.Reports[0].DetailStatus = interaction.SummaryOnly
	second := s.Reports[0]
	second.Previous = second.Origin.ID
	second.Origin = origin("ref", "2", "03T10:00")
	second.DetailStatus = interaction.Denied
	s.Reports = append(s.Reports, second)
	idx := open(t, sessions(s))
	q := query
	q.Dates.End = q.Dates.Start
	ctx := context.Background()
	q.AsOf = pub("01T20:00").At.Time()
	if r, err := idx.Surveys(ctx, q); err != nil || !r.Empty() {
		t.Fatal(r, err)
	}
	q.AsOf = pub("02T09:00").At.Time()
	r, err := idx.Surveys(ctx, q)
	if err != nil || len(r.Records) != 1 || len(r.Records[0].Value.Reports) != 1 || r.Records[0].Value.Reports[0].Counts().Rows != 0 {
		t.Fatal(r, err)
	}
	q.AsOf = pub("03T10:00").At.Time()
	r, err = idx.Surveys(ctx, q)
	if !errors.Is(err, model.ErrUnauthorized) || len(r.Records[0].Value.Reports) != 2 || r.Records[0].Value.Reports[1].Previous != second.Previous {
		t.Fatal(r, err)
	}
}

func TestSurveyScopeAndConflicts(t *testing.T) {
	row := session("one")
	row.Reports[0].DetailStatus = interaction.Complete
	if _, err := read(t, false, sessions(row)); !errors.Is(err, model.ErrData) {
		t.Fatal("明细不足却声明完整", err)
	}
	row.Reports[0].Reported = nil
	r, err := open(t, sessions(row)).Surveys(context.Background(), query)
	if err != nil || r.Records[0].Value.Reports[0].Reported != nil {
		t.Fatal(r, err)
	}
	other := session(row.ID)
	if _, err = open(t, sessions(row, other)).Surveys(context.Background(), query); !errors.Is(err, guanchao.ErrKeyConflict) {
		t.Fatal(err)
	}
	row.Reports[0].DetailStatus = interaction.Denied
	if _, err = read(t, false, sessions(row)); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatal(err)
	}
}

func TestMinutesAsOf(t *testing.T) {
	r := session("event").Reports[0]
	if _, err := r.Minutes("minutes", content.PDF, pub("02T08:59").At.Time(), 0); !errors.Is(err, model.ErrNotCovered) {
		t.Fatal(err)
	}
	doc, err := r.Minutes("minutes", content.PDF, pub("02T09:00").At.Time(), 0)
	if err != nil || doc.Origin.ID != r.Origin.ID || doc.Origin.ID == r.Announcement || doc.Part != "minutes" {
		t.Fatal(doc, err)
	}
	r.Origin.Published = model.Publication{}
	if _, err := r.Minutes("minutes", content.Transcript, pub("03T10:00").At.Time(), 0); !errors.Is(err, model.ErrTimeUncertain) {
		t.Fatal(err)
	}
}
