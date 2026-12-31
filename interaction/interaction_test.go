package interaction_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/content"
	"github.com/SisyphusSQ/guanchao-go/v2/interaction"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
)

var (
	stock     = model.InstrumentID{Market: "CN", Venue: "XSHE", Asset: "stock", Code: "0010A"}
	dates     = model.DateRange{Start: "2025-07-01", End: "2025-07-03"}
	query     = interaction.Query{Source: "desk", Venue: stock.Venue, Dates: dates, AsOf: time.Date(2025, 7, 4, 0, 0, 0, 0, time.UTC), Security: "A", PageSize: 1}
	selection = guanchao.Selection{Source: "own", Method: model.MethodFile}
)

func pub(day string) model.Publication {
	p, err := model.ParseInstant("2025-07-" + day + ":00+08:00")
	if err != nil {
		panic(err)
	}
	return model.Publication{At: &p}
}

func origin(key, version, day string) content.Origin {
	return content.Origin{ID: content.ID{Namespace: "desk", Value: key, Version: version}, Publisher: "示例平台", URL: "https://example.invalid/" + key, Published: pub(day)}
}

func message(key, day string) interaction.Message {
	return interaction.Message{Sent: pub(day), Versions: []interaction.Version{{Origin: origin(key, "1", day), Access: interaction.Metadata}}}
}

func question(key string) interaction.Question {
	return interaction.Question{Instrument: stock, Company: "甲", Day: dates.Start, Ask: message(key, "01T08:30"), ReplyStatus: interaction.Complete, Replies: []interaction.Message{}}
}

func questions(rows ...interaction.Question) interaction.Archive {
	return interaction.Archive{Source: query.Source, Venue: query.Venue, Dates: dates, Through: query.AsOf, Kind: interaction.QA, Status: interaction.Complete, Questions: rows}
}

func read(t *testing.T, text bool, archives ...interaction.Archive) (*interaction.Index, error) {
	t.Helper()
	snapshots := []security.Snapshot{}
	for _, venue := range []model.Venue{"XSHG", "XSHE", "BJSE"} {
		scope := security.Scope{Market: stock.Market, Venue: venue, Asset: stock.Asset}
		inst := stock
		inst.Venue = venue
		snapshots = append(snapshots, security.Snapshot{Scope: scope, Dates: dates, Complete: true, Published: model.Publication{Day: "2025-06-29", Zone: "Asia/Shanghai"}, Entries: []security.Entry{{ID: "A", Instrument: inst}}})
	}
	d, err := security.NewDirectory("demo-dir", snapshots)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(archives)
	if err != nil {
		t.Fatal(err)
	}
	if text {
		return interaction.ReadWithText("own", bytes.NewReader(raw), d)
	}
	return interaction.Read("own", bytes.NewReader(raw), d)
}

func open(t *testing.T, archives ...interaction.Archive) *interaction.Index {
	t.Helper()
	idx, err := read(t, false, archives...)
	if err != nil {
		t.Fatal(err)
	}
	return idx
}

func client(t *testing.T, idx *interaction.Index) *guanchao.Client {
	t.Helper()
	c := guanchao.NewClient()
	if err := idx.RegisterQA(c); err != nil {
		t.Fatal(err)
	}
	if err := idx.RegisterSurveys(c); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestQuestionsAsOf(t *testing.T) {
	r := question("q1")
	ask := r.Ask.Versions[0]
	revision := interaction.Version{Origin: origin("q1", "2", "01T09:20"), Previous: ask.Origin.ID, Access: interaction.Missing}
	r.Ask.Versions = append(r.Ask.Versions, revision)
	first := message("a1", "01T09:00")
	first.ReplyTo = ask.Origin.ID
	first.Versions[0].Origin.Publisher = "甲"
	first.Versions[0].Origin.Published = pub("01T09:10")
	first.Versions = append(first.Versions, interaction.Version{Origin: origin("a1", "2", "02T10:00"), Previous: first.Versions[0].Origin.ID, Access: interaction.Metadata})
	second := message("a2", "03T08:00")
	second.ReplyTo = revision.Origin.ID
	r.Replies = []interaction.Message{first, second}
	idx := open(t, questions(r))
	q := query
	q.Dates.End = q.Dates.Start
	for _, tc := range []struct {
		when                         string
		asks, replies, firstVersions int
		state                        interaction.AnswerState
	}{
		{"01T08:30", 1, 0, 0, interaction.Unanswered}, {"01T09:05", 1, 0, 0, interaction.Unanswered},
		{"01T09:10", 1, 1, 1, interaction.Answered}, {"01T09:20", 2, 1, 1, interaction.Answered},
		{"02T10:00", 2, 1, 2, interaction.Answered}, {"03T08:00", 2, 2, 2, interaction.Answered},
	} {
		q.AsOf = pub(tc.when).At.Time()
		out, err := idx.Questions(context.Background(), q)
		if err != nil || len(out.Records) != 1 {
			t.Fatal(tc, out, err)
		}
		thread := out.Records[0].Value
		if thread.State != tc.state || len(thread.Ask.Versions) != tc.asks || len(thread.Replies) != tc.replies {
			t.Fatal(tc, thread)
		}
		if tc.replies > 0 {
			a := thread.Replies[0]
			if len(a.Versions) != tc.firstVersions || a.ReplyTo != ask.Origin.ID || a.Sent.At.String() != first.Sent.At.String() {
				t.Fatal(tc, a)
			}
			*a.Sent.At = model.Instant{}
			*a.Versions[0].Origin.Published.At = model.Instant{}
		}
	}
}

func TestQuestionRights(t *testing.T) {
	r := question("q")
	r.Ask.Versions[0].Access = interaction.Provided
	r.Ask.Versions[0].Text = "自编测试短句"
	if _, err := read(t, false, questions(r)); !errors.Is(err, model.ErrUnauthorized) || strings.Contains(err.Error(), "自编") {
		t.Fatal(err)
	}
	idx, err := read(t, true, questions(r))
	if err != nil {
		t.Fatal(err)
	}
	out, err := idx.Questions(context.Background(), query)
	if err != nil || len(out.Records) != 1 || out.Records[0].Value.Ask.Versions[0].Text == "" || strings.Contains(fmt.Sprintf("%#v", out), "自编") {
		t.Fatal("显式读取或诊断隐藏失败", err)
	}
	r.Ask.Versions[0].Access = interaction.Restricted
	if _, err := read(t, true, questions(r)); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatal(err)
	}
	r.Ask.Versions[0].Text = ""
	r.ReplyStatus = interaction.Denied
	out, err = open(t, questions(r)).Questions(context.Background(), query)
	if !errors.Is(err, model.ErrUnauthorized) || len(out.Records) != 1 || out.Records[0].Value.State != interaction.Unknown {
		t.Fatal(out, err)
	}
	a := questions()
	a.Status = interaction.Denied
	out, err = open(t, a).Questions(context.Background(), query)
	if !errors.Is(err, model.ErrUnauthorized) || out.Empty() || out.Completeness != model.Failed {
		t.Fatal(out, err)
	}
}

func TestUnknownTimingAndReplies(t *testing.T) {
	r := question("q")
	a := message("a", "02T10:00")
	a.ReplyTo = r.Ask.Versions[0].Origin.ID
	a.Versions[0].Origin.Published = model.Publication{Day: "2025-07-02", Zone: "Asia/Shanghai"}
	r.Replies = []interaction.Message{a}
	q := query
	q.AsOf = pub("02T20:00").At.Time()
	out, err := open(t, questions(r)).Questions(context.Background(), q)
	if !errors.Is(err, model.ErrTimeUncertain) || out.Records[0].Value.State != interaction.Unknown || len(out.Records[0].Value.Replies) != 0 {
		t.Fatal(out, err)
	}
	r.Replies[0].ReplyTo.Value = "different"
	if _, err = read(t, false, questions(r)); !errors.Is(err, model.ErrData) {
		t.Fatal(err)
	}
	r = question("q")
	r.ReplyStatus = interaction.Truncated
	out, err = open(t, questions(r)).Questions(context.Background(), query)
	if !errors.Is(err, guanchao.ErrTruncated) || out.Records[0].Value.State != interaction.Unknown {
		t.Fatal(out, err)
	}
}

func TestQuestionPages(t *testing.T) {
	ctx := context.Background()
	first, second := question("one"), question("two")
	a := questions(first, second, first)
	a.Venue = "XSHG"
	for i := range a.Questions {
		a.Questions[i].Instrument.Venue = a.Venue
	}
	q := query
	q.Venue = a.Venue
	c := client(t, open(t, a))
	ep := interaction.QAEndpoint()
	p, err := guanchao.QueryPage(ctx, c, ep, selection, q, "")
	if err != nil || p.Next == "" || *p.Info.Total != 2 {
		t.Fatal(p, err)
	}
	changed := q
	changed.AsOf = q.AsOf.Add(-time.Second)
	if _, err = guanchao.QueryPage(ctx, c, ep, selection, changed, p.Next); !errors.Is(err, guanchao.ErrCursor) {
		t.Fatal(err)
	}
	total := 3
	a.Total = &total
	out, err := guanchao.Query(ctx, client(t, open(t, a)), ep, selection, q)
	if !errors.Is(err, guanchao.ErrTruncated) || len(out.Records) != 2 || out.Records[0].Value.State != interaction.Unknown {
		t.Fatal(out, err)
	}
}

func TestPublicationOrder(t *testing.T) {
	r := question("q")
	r.Ask.Sent = model.Publication{}
	r.Day = dates.End
	if _, err := read(t, false, questions(r)); !errors.Is(err, model.ErrData) {
		t.Fatal("应拒绝早于提问日期的公开版本", err)
	}
	r = question("q")
	m := message("a", "01T08:00")
	m.ReplyTo = r.Ask.Versions[0].Origin.ID
	m.Versions[0].Origin.Published = pub("01T09:30")
	r.Replies = []interaction.Message{m}
	if _, err := read(t, false, questions(r)); !errors.Is(err, model.ErrData) {
		t.Fatal("答复不能早于提问发生", err)
	}
	r.Ask.Sent = model.Publication{}
	r.Day = "2025-07-02"
	r.Ask.Versions[0].Origin.Published = pub("02T08:00")
	r.Replies[0].Versions[0].Origin.Published = pub("02T09:00")
	if _, err := read(t, false, questions(r)); !errors.Is(err, model.ErrData) {
		t.Fatal("时间未知也不能在提问前一天答复", err)
	}
	r = question("q")
	r.Ask.Versions = append(r.Ask.Versions, interaction.Version{Origin: origin("q", "2", "03T10:00"), Access: interaction.Metadata})
	if _, err := read(t, false, questions(r)); !errors.Is(err, model.ErrData) {
		t.Fatal("缺修订引用", err)
	}
}

func TestPassedCoverage(t *testing.T) {
	q := query
	q.AsOf = q.AsOf.Add(time.Second)
	r, err := open(t, questions(question("q"))).Questions(context.Background(), q)
	if !errors.Is(err, model.ErrNotCovered) || len(r.Records) != 1 || r.Records[0].Value.State != interaction.Unknown {
		t.Fatal(r, err)
	}
}

func TestQuestionOverlappingCoverage(t *testing.T) {
	ctx := context.Background()
	shared, extra := question("shared"), question("extra")
	extra.Day, extra.Ask = dates.End, message("extra", "03T08:30")
	full := questions(shared)
	full.Dates.End = dates.Start
	short := questions(shared, extra)
	total := 3
	short.Total = &total
	stale := questions(shared)
	stale.Dates = full.Dates
	stale.Through = query.AsOf.Add(-time.Second)
	for _, archives := range [][]interaction.Archive{{full, short, stale}, {stale, short, full}} {
		idx := open(t, archives...)
		out, err := guanchao.Query(ctx, client(t, idx), interaction.QAEndpoint(), selection, query)
		if !errors.Is(err, guanchao.ErrTruncated) || !errors.Is(err, model.ErrPartial) || len(out.Failures) != 2 || len(out.Records) != 2 {
			t.Fatal(out, err)
		}
		states := map[string]interaction.AnswerState{}
		for _, row := range out.Records {
			states[row.Value.Ask.Versions[0].Origin.ID.Value] = row.Value.State
		}
		if states["shared"] != interaction.Unanswered || states["extra"] != interaction.Unknown {
			t.Fatal(states)
		}
	}
	short.Questions[0].Company = "乙"
	if _, err := open(t, full, short).Questions(ctx, query); !errors.Is(err, guanchao.ErrKeyConflict) {
		t.Fatal("重叠窗口的同一问题存在真实差异", err)
	}
}

func TestQuestionsAndSurveyEnvironments(t *testing.T) {
	idx := open(t, questions(question("q1")), sessions(session("afternoon")))
	const env = guanchao.Server | guanchao.Scheduled | guanchao.Offline
	c := guanchao.NewClient(guanchao.WithEnvironment(env))
	if err := idx.RegisterQAFor(c, env); err != nil {
		t.Fatal(err)
	}
	if err := idx.RegisterSurveysFor(c, env&^guanchao.Scheduled); err != nil {
		t.Fatal(err)
	}
	r, err := guanchao.Query(t.Context(), c, interaction.QAEndpoint(), selection, query)
	if err != nil || len(r.Records) != 1 {
		t.Fatal(r, err)
	}
	visits, err := guanchao.Query(t.Context(), c, interaction.SurveyEndpoint(), selection, query)
	if !errors.Is(err, model.ErrUnsupported) || len(visits.Records) != 0 {
		t.Fatal(visits, err)
	}
}
