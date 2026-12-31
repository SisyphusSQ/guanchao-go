package heat_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2/heat"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/news"
	"github.com/SisyphusSQ/guanchao-go/v2/sector"
)

func set(t *testing.T, source string, kind heat.Kind, text string) heat.LabelSet {
	t.Helper()
	return heat.LabelSet{Header: heat.Header{Origin: origin(t, source, "item", "09T15:45"), Day: first, Scope: "单条索引", Status: heat.Complete},
		ID: "A", Kind: kind, Rows: []heat.Tag{{Text: text, Attribution: heat.Editorial, By: "样例编辑"}}}
}

func TestIndependentSourcesAndMissingReasons(t *testing.T) {
	ctx := context.Background()
	a, b := set(t, "desk", heat.Theme, "示例主题甲"), set(t, "other", heat.Theme, "示例主题乙")
	b.Rows[0].Attribution, b.Rows[0].By = heat.Algorithm, "样例算法"
	b.Origin.Published.At = at(t, "09T16:00")
	q := heat.LabelQuery{ID: a.ID, Day: a.Day, Kind: a.Kind, AsOf: at(t, "09T15:45").Time()}
	before, err := load(t, heat.Archive{Labels: []heat.LabelSet{a}}, nil).Labels(ctx, q)
	if err != nil || len(before.Records) != 1 {
		t.Fatal(err, before)
	}
	idx := load(t, heat.Archive{Labels: []heat.LabelSet{a, b}}, nil)
	after, err := idx.Labels(ctx, q)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatal(err, after)
	}
	q.AsOf = at(t, "10T17:00").Time()
	r, err := idx.Labels(ctx, q)
	if err != nil || len(r.Records) != 2 {
		t.Fatal(err, r)
	}
	for i, want := range []heat.LabelSet{a, b} {
		got := r.Records[i].Value
		if !reflect.DeepEqual(got.Origin, want.Origin) || got.Instrument.Code != "old-A" || got.Rows[0].Tag != want.Rows[0] || got.Rows[0].Membership != nil {
			t.Fatal(got)
		}
	}
	q.Source = "other"
	filtered, err := idx.Labels(ctx, q)
	if err != nil || len(filtered.Records) != 1 || filtered.Records[0].Value.Origin.ID.Namespace != "other" {
		t.Fatal(err, filtered)
	}
	q.Source = ""
	q.Kind = heat.LimitReason
	missing, err := idx.Labels(ctx, q)
	if !errors.Is(err, model.ErrNotCovered) || missing.Empty() || len(missing.Records) != 0 {
		t.Fatal(err, missing)
	}
	empty := set(t, "other", heat.LimitReason, "")
	empty.Rows = []heat.Tag{}
	noReason, err := load(t, heat.Archive{Labels: []heat.LabelSet{empty}}, nil).Labels(ctx, q)
	if err != nil || len(noReason.Records) != 1 || len(noReason.Records[0].Value.Rows) != 0 {
		t.Fatal(err, noReason)
	}
}

func TestReasonUsesExactNewsVersionAndBackfill(t *testing.T) {
	ctx := context.Background()
	// 只从已获权的索引复用出处、版本及补发时刻。归因来自另行确认的标签。
	feed := news.Feed{Kind: news.Stock, Source: "desk", Channel: "示例栏目", Language: "zh"}
	times := model.TimeRange{Start: at(t, "09T00:00").Time(), End: at(t, "10T00:00").Time()}
	asOf := at(t, "10T11:00").Time()
	link := news.Link{Instrument: model.InstrumentID{Market: "CN", Venue: "XSHE", Asset: model.AssetStock, Code: "old-A"}, Day: first}
	entry := news.Entry{Action: news.Release, Origin: origin(t, "desk", "notice", "09T15:20"), Title: "示例索引", Links: []news.Link{link}, BackfilledAt: at(t, "10T10:00")}
	archive := news.Archive{Feed: feed, Times: times, Through: asOf, Status: news.Complete, Rows: []news.Entry{entry}}
	n, err := news.Read("news-file", encoded(t, []news.Archive{archive}), stocks(t))
	if err != nil {
		t.Fatal(err)
	}
	r, err := n.Lookup(ctx, news.Query{Feed: feed, Times: times, AsOf: asOf})
	if err != nil || len(r.Records) != 1 {
		t.Fatal(err, r)
	}
	item := r.Records[0].Value
	s := set(t, "desk", heat.LimitReason, "示例原因")
	s.Origin, s.BackfilledAt, s.ID = item.Origin, item.BackfilledAt, item.Securities[0]
	idx := load(t, heat.Archive{Labels: []heat.LabelSet{s}}, nil)
	q := heat.LabelQuery{ID: s.ID, Day: s.Day, Kind: s.Kind, AsOf: at(t, "10T09:59").Time()}
	if early, err := idx.Labels(ctx, q); !errors.Is(err, model.ErrNotCovered) || len(early.Records) > 0 {
		t.Fatal(err, early)
	}
	q.AsOf = s.BackfilledAt.Time()
	onTime, err := idx.Labels(ctx, q)
	if err != nil || len(onTime.Records) != 1 {
		t.Fatal(err, onTime)
	}
	result := onTime.Records[0].Value
	if !reflect.DeepEqual(result.Origin, item.Origin) || result.Rows[0].Tag != s.Rows[0] || result.Instrument.Code != "old-A" {
		t.Fatal(result)
	}
	*result.Origin.Published.At = *at(t, "11T12:00")
	*result.BackfilledAt = *at(t, "11T12:00")
	again, err := idx.Labels(ctx, q)
	if err != nil || !reflect.DeepEqual(again.Records[0].Value.Origin, item.Origin) {
		t.Fatal(err, again)
	}
}

func TestLabelPermissionsAndDatePrecision(t *testing.T) {
	ctx := context.Background()
	known, hidden := set(t, "desk", heat.LimitReason, "示例原因"), set(t, "restricted", heat.LimitReason, "受限字段")
	hidden.Status = heat.Denied
	if _, err := heat.Read("labels", encoded(t, heat.Archive{Labels: []heat.LabelSet{hidden}}), stocks(t), nil); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatal(err)
	}
	hidden.Rows = nil
	known.Origin.Published = model.Publication{Day: first, Zone: "Asia/Shanghai"}
	idx := load(t, heat.Archive{Labels: []heat.LabelSet{known, hidden}}, nil)
	q := heat.LabelQuery{Day: first, ID: "A", Kind: heat.LimitReason, AsOf: at(t, "09T17:00").Time()}
	r, err := idx.Labels(ctx, q)
	if !errors.Is(err, model.ErrTimeUncertain) || !errors.Is(err, model.ErrUnauthorized) || len(r.Records) != 0 {
		t.Fatal(err, r)
	}
	q.AsOf = at(t, "10T00:00").Time()
	r, err = idx.Labels(ctx, q)
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, model.ErrUnauthorized) || len(r.Records) != 1 || r.Records[0].Value.Rows[0].Text != "示例原因" {
		t.Fatal(err, r)
	}
	q.Source = "restricted"
	r, err = idx.Labels(ctx, q)
	if !errors.Is(err, model.ErrUnauthorized) || r.Completeness != model.Failed || len(r.Records) != 0 {
		t.Fatal(err, r)
	}
	ctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := idx.Labels(ctx, q); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestConceptAgainstDatedMembership(t *testing.T) {
	ctx := context.Background()
	known := model.Publication{At: at(t, "08T09:00")}
	key := sector.Key{Market: "CN", System: "主题字典", Version: "v1", Kind: sector.Concept}
	archive := sector.Archive{Header: sector.Header{Key: key, Edition: "release", Scope: "样例", Published: known,
		Dates: model.DateRange{Start: first, End: second}, Complete: true}, Nodes: []sector.Node{{Code: "X", Level: 1}, {Code: "Y", Level: 1}},
		Rows: []sector.Assignment{{ID: "A", Code: "X", Enter: sector.Change{Day: first, Published: known},
			Leave: &sector.Change{Day: second, Published: model.Publication{At: at(t, "10T16:45")}}}}}
	industry := archive
	industry.Key = sector.Key{Market: "CN", System: "行业字典", Version: "v2", Kind: sector.Industry}
	industry.Nodes = []sector.Node{{Code: "Y", Level: 1, Name: "行业甲"}}
	industry.Rows = []sector.Assignment{{ID: "A", Code: "Y", Enter: sector.Change{Day: first, Published: known}}}
	boards, err := sector.Read("class-file", encoded(t, []sector.Archive{archive, industry}), stocks(t))
	if err != nil {
		t.Fatal(err)
	}
	firstSet := set(t, "desk", heat.Concept, "概念甲")
	firstSet.Rows[0].Board = &heat.BoardRef{Key: key, Code: "X"}
	firstSet.Rows = append(firstSet.Rows, heat.Tag{Text: "概念乙", Attribution: heat.Unspecified, Board: &heat.BoardRef{Key: key, Code: "Y"}})
	secondSet := firstSet
	secondSet.Day = second
	secondSet.Origin = origin(t, "desk", "next", "10T15:45")
	idx := load(t, heat.Archive{Labels: []heat.LabelSet{firstSet, secondSet}}, boards)
	q := heat.LabelQuery{ID: "A", Day: first, Kind: heat.Concept, AsOf: at(t, "10T17:00").Time()}
	r, err := idx.Labels(ctx, q)
	if err != nil || len(r.Records) != 1 {
		t.Fatal(err, r)
	}
	v := r.Records[0].Value
	if len(v.Rows) != 2 || len(v.Rows[0].Membership.Paths) != 1 || len(v.Rows[1].Membership.Paths) != 0 ||
		v.Rows[0].Membership.Key != key || v.Rows[0].Membership.Source != "class-file" || v.Instrument.Code != "old-A" {
		t.Fatal(v)
	}
	// 同代码 Y 出现在行业内，不能据此确认同名代码的概念成员。
	official, err := boards.Members(ctx, sector.Query{Day: q.Day, ID: q.ID, AsOf: q.AsOf, Key: industry.Key, Code: "Y"})
	if err != nil || len(official.Records[0].Value.Members) != 1 {
		t.Fatal(err, official)
	}
	v.Rows[0].Board.Code = "changed"
	v.Rows[0].Membership.Paths[0].Nodes[0].Code = "changed"
	replay, err := idx.Labels(ctx, q)
	if err != nil || replay.Records[0].Value.Rows[0].Board.Code != "X" || replay.Records[0].Value.Rows[0].Membership.Paths[0].Nodes[0].Code != "X" {
		t.Fatal(err, replay)
	}
	q.Day = second
	for _, tc := range []struct {
		when  string
		paths int
	}{{"10T16:44", 1}, {"10T16:45", 0}} {
		q.AsOf = at(t, tc.when).Time()
		r, err := idx.Labels(ctx, q)
		if err != nil || r.Records[0].Value.Instrument.Code != "new-A" || len(r.Records[0].Value.Rows[0].Membership.Paths) != tc.paths {
			t.Fatal(err, r)
		}
	}
	secondSet.Rows[0].Board.Key.Version = "v2"
	missing, err := load(t, heat.Archive{Labels: []heat.LabelSet{secondSet}}, boards).Labels(ctx, q)
	if !errors.Is(err, model.ErrPartial) || missing.Records[0].Value.Rows[0].Membership != nil || missing.Records[0].Value.Rows[0].Text != "概念甲" {
		t.Fatal(err, missing)
	}
}
