package heat_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/content"
	"github.com/SisyphusSQ/guanchao-go/v2/heat"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/sector"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
)

const first model.Date = "2025-06-09"
const second model.Date = "2025-06-10"

func at(t *testing.T, s string) *model.Instant {
	t.Helper()
	v, err := model.ParseInstant("2025-06-" + s + ":00+08:00")
	if err != nil {
		t.Fatal(err)
	}
	return &v
}

func stocks(t *testing.T) *security.Directory {
	t.Helper()
	scope := security.Scope{Market: model.MarketCN, Asset: model.AssetStock, Venue: model.VenueXSHE}
	var entries []security.Entry
	for _, id := range []security.ID{"A", "B", "C", "D", "E"} {
		row := security.Entry{ID: id, Instrument: model.InstrumentID{Market: scope.Market, Asset: scope.Asset, Venue: scope.Venue, Code: "old-" + string(id)}}
		if id == "A" {
			row.Dates = model.DateRange{Start: first, End: first}
			entries = append(entries, row)
			row.Instrument.Code = "new-A"
			row.Dates = model.DateRange{Start: second, End: second}
		}
		entries = append(entries, row)
	}
	d, err := security.NewDirectory("stock-file", []security.Snapshot{{Scope: scope, Dates: model.DateRange{Start: first, End: second},
		Complete: true, Entries: entries, Published: model.Publication{At: at(t, "08T10:00")}}}, scope)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func origin(t *testing.T, source, id, when string) content.Origin {
	return content.Origin{ID: content.ID{Namespace: source, Value: id, Version: "1"}, Publisher: "样例渠道", Published: model.Publication{At: at(t, when)}}
}

func snapshots(t *testing.T) (heat.Snapshot, heat.Snapshot) {
	t.Helper()
	def := heat.Definition{Name: "人气", Frequency: "收盘", Method: "关注度 v1 前四席同分并列", Unit: "关注度点"}
	old := heat.Snapshot{Edition: heat.Edition{
		Header:     heat.Header{Origin: origin(t, "desk", "one", "09T16:00"), Day: first, Scope: "示例股票池", Status: heat.Complete},
		Definition: def, Observed: at(t, "09T15:00")},
		Rows: []heat.Entry{{ID: "B", Rank: 2}, {ID: "A", Rank: 1}, {ID: "C", Rank: 2}, {ID: "D", Rank: 4}}}
	zero := model.Decimal{}
	curr := heat.Snapshot{Edition: heat.Edition{
		Header:     heat.Header{Origin: origin(t, "desk", "two", "10T16:00"), Day: second, Scope: old.Scope, Status: heat.Complete},
		Definition: def, Observed: at(t, "10T15:00")},
		Rows: []heat.Entry{{ID: "B", Rank: 1}, {ID: "C", Rank: 2}, {ID: "A", Rank: 3}, {ID: "E", Rank: 3, Score: &zero}}}
	return old, curr
}

func encoded(t *testing.T, v any) *bytes.Reader {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return bytes.NewReader(b)
}

func load(t *testing.T, a heat.Archive, d *sector.Directory) *heat.Index {
	t.Helper()
	idx, err := heat.Read("test-file", encoded(t, a), stocks(t), d)
	if err != nil {
		t.Fatal(err)
	}
	return idx
}

func compare(t *testing.T, old, curr heat.Snapshot) (heat.Comparison, error) {
	t.Helper()
	idx := load(t, heat.Archive{Rankings: []heat.Snapshot{old, curr}}, nil)
	return idx.Compare(context.Background(), old.Origin.ID, curr.Origin.ID, at(t, "10T16:00").Time())
}

func TestCompareRanks(t *testing.T) {
	prev, curr := snapshots(t)
	r, err := compare(t, prev, curr)
	if err != nil || len(r.Changes) != 5 {
		t.Fatalf("%v: %+v", err, r)
	}
	// 手算名次，旧榜 B/C 并列第二，新榜 A/E 并列第三。D 出榜、E 新进，均不填榜外名次。
	for i, x := range []struct {
		id    security.ID
		delta int
	}{{"B", 1}, {"C", 0}, {"A", -2}} {
		c := r.Changes[i]
		if c.ID != x.id || c.State != heat.Ranked || c.Delta == nil || *c.Delta != x.delta || *c.Previous.Tied != (x.id != "A") || *c.Current.Tied != (x.id == "A") {
			t.Errorf("%s: %+v", x.id, c)
		}
	}
	a, entered, exited := r.Changes[2], r.Changes[3], r.Changes[4]
	if a.Previous.Instrument.Code != "old-A" || a.Current.Instrument.Code != "new-A" ||
		entered.ID != "E" || entered.State != heat.Entered || entered.Previous != nil || entered.Delta != nil || !*entered.Current.Tied ||
		exited.ID != "D" || exited.State != heat.Exited || exited.Current != nil || exited.Delta != nil {
		t.Fatal(r)
	}
	if entered.Current.Score == nil || entered.Current.Score.Sign() != 0 || a.Current.Score != nil {
		t.Fatal("真实零值与缺失混淆")
	}
}

func TestTruncationAndIdentity(t *testing.T) {
	prev, curr := snapshots(t)
	total := 5
	prev.Total = &total
	curr.Rows = curr.Rows[:3]
	curr.Status = heat.Partial
	r, err := compare(t, prev, curr)
	if !errors.Is(err, guanchao.ErrTruncated) || !errors.Is(err, model.ErrPartial) || r.Previous.Status != heat.Truncated ||
		r.Changes[3].State != heat.UnknownCurrent || r.Changes[2].Current.Tied != nil || *r.Changes[0].Delta != 1 || !*r.Changes[0].Previous.Tied {
		t.Fatalf("%v %+v", err, r)
	}
	prev, curr = snapshots(t)
	prev.Rows = prev.Rows[:2]
	// 原报总数未知，但只有第一和第三名，必有缺行。
	prev.Rows[0].Rank = 3
	r, err = compare(t, prev, curr)
	if !errors.Is(err, guanchao.ErrTruncated) || r.Changes[1].State != heat.UnknownPrevious || r.Changes[1].Delta != nil {
		t.Fatal(err, r)
	}

	prev, curr = snapshots(t)
	prev.Rows[0].ID = "missing"
	curr.Rows[0].ID = "missing"
	r, err = compare(t, prev, curr)
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, model.ErrCodeNotFound) || r.Changes[0].State != heat.UnknownIdentity ||
		r.Changes[0].Delta != nil || r.Changes[0].Previous.Instrument != nil {
		t.Fatal(err, r)
	}
}

func TestNoPreviousAndDenied(t *testing.T) {
	prev, curr := snapshots(t)
	prev.Status, prev.Rows = heat.Denied, nil
	idx := load(t, heat.Archive{Rankings: []heat.Snapshot{prev, curr}}, nil)
	asOf := at(t, "10T16:00").Time()
	for _, tc := range []struct {
		id   content.ID
		want error
	}{
		{content.ID{}, model.ErrNotCovered},
		{content.ID{Namespace: "desk", Value: "none", Version: "1"}, model.ErrNotCovered},
		{prev.Origin.ID, model.ErrUnauthorized},
	} {
		r, err := idx.Compare(context.Background(), tc.id, curr.Origin.ID, asOf)
		if !errors.Is(err, tc.want) || !errors.Is(err, model.ErrPartial) || r.Previous != nil || len(r.Changes) != len(curr.Rows) {
			t.Fatal(err, r)
		}
		for _, c := range r.Changes {
			if c.State != heat.UnknownPrevious || c.Delta != nil || c.Previous != nil {
				t.Fatal(c)
			}
		}
	}
	r, err := idx.Compare(context.Background(), curr.Origin.ID, prev.Origin.ID, asOf)
	if !errors.Is(err, model.ErrUnauthorized) || len(r.Changes) != 0 {
		t.Fatal(err, r)
	}
	prev.Status, prev.Rows = heat.Complete, []heat.Entry{}
	r, err = compare(t, prev, curr)
	if err != nil || r.Changes[0].State != heat.Entered {
		t.Fatal(err, r)
	}
}

func TestDifferentListsAndTimes(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*heat.Snapshot)
	}{
		{"source", func(s *heat.Snapshot) { s.Origin.ID.Namespace = "second" }},
		{"publisher", func(s *heat.Snapshot) { s.Origin.Publisher = "另一发布方" }},
		{"scope", func(s *heat.Snapshot) { s.Scope = "新池" }},
		{"unit", func(s *heat.Snapshot) { s.Definition.Unit = "人数" }},
		{"method", func(s *heat.Snapshot) { s.Definition.Method = "新版" }},
		{"frequency", func(s *heat.Snapshot) { s.Definition.Frequency = "每小时" }},
		{"list", func(s *heat.Snapshot) { s.Definition.Name = "热搜" }},
		{"same observation", func(s *heat.Snapshot) { s.Day = first; s.Observed = at(t, "09T15:00") }},
		{"uncertain observation", func(s *heat.Snapshot) { s.Day = first; s.Observed = nil }},
		{"same publication", func(s *heat.Snapshot) {
			s.Day = first
			s.Observed = at(t, "09T15:20")
			s.Origin.Published.At = at(t, "09T16:00")
		}},
		{"earlier publication", func(s *heat.Snapshot) {
			s.Day = first
			s.Observed = at(t, "09T15:20")
			s.Origin.Published.At = at(t, "09T15:50")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			old, curr := snapshots(t)
			tc.change(&curr)
			r, err := compare(t, old, curr)
			if !errors.Is(err, heat.ErrIncomparable) || len(r.Changes) > 0 {
				t.Fatal(err, r)
			}
		})
	}
	old, curr := snapshots(t)
	curr.Day = first
	curr.Observed = at(t, "09T16:01")
	curr.Origin.Published.At = at(t, "09T16:02")
	if _, err := compare(t, old, curr); err != nil {
		t.Fatal(err)
	}
	if _, err := compare(t, curr, old); !errors.Is(err, heat.ErrIncomparable) {
		t.Fatal(err)
	}
}

func TestVisibilityAndSnapshotIsolation(t *testing.T) {
	ctx := context.Background()
	old, curr := snapshots(t)
	curr.BackfilledAt = at(t, "10T17:00")
	idx := load(t, heat.Archive{Rankings: []heat.Snapshot{old, curr}}, nil)
	for _, when := range []string{"10T15:01", "10T16:59"} {
		if r, err := idx.Ranking(ctx, curr.Origin.ID, at(t, when).Time()); !errors.Is(err, model.ErrNotCovered) || len(r.Rows) > 0 {
			t.Fatal(err, r)
		}
	}
	asOf := at(t, "10T17:00").Time()
	r, err := idx.Ranking(ctx, curr.Origin.ID, asOf)
	if err != nil {
		t.Fatal(err)
	}
	*r.Origin.Published.At = *at(t, "11T14:00")
	*r.BackfilledAt = *at(t, "11T14:00")
	*r.Observed = *at(t, "11T14:00")
	*r.Rows[3].Score = model.DecimalFromInt(900)
	r.Rows[2].Instrument.Code = "changed"
	again, err := idx.Ranking(ctx, curr.Origin.ID, asOf)
	independent, otherErr := load(t, heat.Archive{Rankings: []heat.Snapshot{curr}}, nil).Ranking(ctx, curr.Origin.ID, asOf)
	if err != nil || otherErr != nil || !reflect.DeepEqual(again, independent) {
		t.Fatal(err, otherErr, again)
	}
	ctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := idx.Compare(ctx, old.Origin.ID, curr.Origin.ID, asOf); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := idx.Ranking(context.Background(), curr.Origin.ID, time.Time{}); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal(err)
	}
}

func TestMalformedAndConflictingFiles(t *testing.T) {
	for _, raw := range []string{`{"Body":"restricted-material"}`, `{"Labels":[],"labels":[]}`, `{"Labels":[]} {}`} {
		_, err := heat.Read("test-file", strings.NewReader(raw), stocks(t), nil)
		if !errors.Is(err, model.ErrParse) || strings.Contains(err.Error(), "restricted-material") {
			t.Fatal(err)
		}
	}
	s, _ := snapshots(t)
	for _, tc := range []struct {
		edit func(*heat.Snapshot)
		want error
	}{
		{func(s *heat.Snapshot) { s.Rows = nil }, model.ErrData},
		{func(s *heat.Snapshot) { s.Rows[0].ID = "A" }, model.ErrData},
		{func(s *heat.Snapshot) { s.Rows[1].Rank = 0 }, model.ErrData},
		{func(s *heat.Snapshot) { s.Status = heat.Denied }, model.ErrUnauthorized},
		{func(s *heat.Snapshot) { s.Observed = at(t, "09T16:01") }, model.ErrData},
	} {
		a, _ := snapshots(t)
		tc.edit(&a)
		_, err := heat.Read("test-file", encoded(t, heat.Archive{Rankings: []heat.Snapshot{a}}), stocks(t), nil)
		if !errors.Is(err, tc.want) {
			t.Fatal(err)
		}
	}
	_, err := heat.Read("test-file", encoded(t, heat.Archive{Rankings: []heat.Snapshot{s, s}}), stocks(t), nil)
	if !errors.Is(err, guanchao.ErrKeyConflict) {
		t.Fatal(err)
	}
}

func TestSameCodeAcrossVenues(t *testing.T) {
	var scopes []security.Scope
	var batches []security.Snapshot
	s, _ := snapshots(t)
	s.Rows = nil
	for i, venue := range []model.Venue{model.VenueXSHG, model.VenueXSHE, model.VenueBJSE} {
		scope := security.Scope{Market: model.MarketCN, Venue: venue, Asset: model.AssetStock}
		scopes = append(scopes, scope)
		id := security.ID(venue)
		row := security.Entry{ID: id, Instrument: model.InstrumentID{Market: scope.Market, Venue: venue, Asset: scope.Asset, Code: "same"}}
		batches = append(batches, security.Snapshot{Scope: scope, Dates: model.DateRange{Start: first, End: first},
			Published: model.Publication{At: at(t, "08T10:00")}, Complete: true, Entries: []security.Entry{row}})
		s.Rows = append(s.Rows, heat.Entry{ID: id, Rank: i + 1})
	}
	d, err := security.NewDirectory("venues", batches, scopes...)
	if err != nil {
		t.Fatal(err)
	}
	idx, err := heat.Read("venues", encoded(t, heat.Archive{Rankings: []heat.Snapshot{s}}), d, nil)
	if err != nil {
		t.Fatal(err)
	}
	r, err := idx.Ranking(context.Background(), s.Origin.ID, s.Origin.Published.At.Time())
	if err != nil || len(r.Rows) != len(scopes) {
		t.Fatal(err, r)
	}
	for i, p := range r.Rows {
		if p.Instrument.Venue != scopes[i].Venue {
			t.Fatal(p)
		}
	}
}
