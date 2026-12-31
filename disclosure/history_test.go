package disclosure_test

import (
	"errors"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/content"
	"github.com/SisyphusSQ/guanchao-go/v2/disclosure"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func eventAfter(parent disclosure.Record, key string, event disclosure.Event, raw string) disclosure.Record {
	next := entry("one", key)
	next.Event = event
	next.Parent = parent.Origin.ID
	next.Day = model.Date(raw[:10])
	at, err := model.ParseInstant(raw)
	if err != nil {
		panic(err)
	}
	next.Origin.Published = model.Publication{At: &at}
	return next
}

func history(ref content.ID) disclosure.HistoryQuery {
	return disclosure.HistoryQuery{Dates: dates, Venue: stock.Venue, AsOf: asOf, Security: query.Security, Reference: ref}
}

func TestNoticeHistoryAsOf(t *testing.T) {
	original := entry("one", "A")
	original.Canonical = content.ID{Namespace: "issuerA", Value: "joint", Version: "1"}
	unrelated := entry("one", "B")
	fix := eventAfter(original, "C", disclosure.Correction, "2025-06-02T11:00:00+08:00")
	fix.Reason = "合成原因"
	fix.FirstCollected, _ = model.ParseInstant("2025-06-03T18:01:00+08:00")
	replace := eventAfter(fix, "D", disclosure.Replacement, "2025-06-02T11:05:00+08:00")
	remove := eventAfter(replace, "E", disclosure.Withdrawal, "2025-06-03T18:00:00+08:00")
	idx := open(t, archive("one", original, unrelated, remove, fix, replace))
	ctx := t.Context()
	q := history(original.Canonical)
	q.AsOf = fix.Origin.Published.At.Time().Add(-time.Nanosecond)
	r, err := idx.History(ctx, q)
	if err != nil || len(r.Records) != 1 || len(r.Records[0].Value.Next) != 0 {
		t.Fatal(r, err)
	}
	q.AsOf = fix.Origin.Published.At.Time()
	r, err = idx.History(ctx, q)
	if err != nil || len(r.Records) != 2 || r.Records[0].Value.Sources[0].Reason != fix.Reason ||
		r.Records[0].Value.Sources[0].FirstCollected != fix.FirstCollected || r.Records[0].Value.Previous != original.Canonical ||
		r.Records[0].Value.Parent != original.Origin.ID || len(r.Records[1].Value.Next) != 1 || r.Records[1].Value.Next[0].Event != disclosure.Correction {
		t.Fatal(r, err)
	}
	q = history(remove.Origin.ID)
	r, err = idx.History(ctx, q)
	if err != nil || len(r.Records) != 4 || r.Records[0].Value.Previous != replace.Origin.ID {
		t.Fatal(r, err)
	}
	for _, row := range r.Records {
		v := row.Value
		if v.ID == fix.Origin.ID && (len(v.Next) != 1 || v.Next[0].Event != disclosure.Replacement) {
			t.Fatal(v)
		}
		if v.ID == replace.Origin.ID && (len(v.Next) != 1 || v.Next[0].ID != remove.Origin.ID || v.Next[0].Event != disclosure.Withdrawal) {
			t.Fatal(v)
		}
	}
	// 在同一完整窗口推进截止，旧公告的后继也必须作为独立版本交付。
	cq := query
	cq.PageSize = 0
	cq.AsOf = original.Origin.Published.At.Time()
	first, err := idx.Changes(ctx, cq, disclosure.Checkpoint{})
	if err != nil || len(first.Result.Records) != 2 {
		t.Fatal(first, err)
	}
	cq.AsOf = asOf
	next, err := idx.Changes(ctx, cq, first.Checkpoint)
	if err != nil || len(next.Result.Records) != 3 || next.Result.Records[0].Value.Reason != fix.Reason || next.Result.Records[2].Value.Event != disclosure.Withdrawal {
		t.Fatal(next, err)
	}
}

func TestNoticeHistoryEdges(t *testing.T) {
	original := entry("one", "A")
	act := eventAfter(original, "B", disclosure.Withdrawal, "2025-06-03T15:00:00+08:00")
	ctx := t.Context()
	q := history(original.Origin.ID)
	act.Origin.Published = model.Publication{Day: dates.End, Zone: "Asia/Shanghai"}
	q.AsOf = asOf.Add(-12 * time.Hour)
	idx := open(t, archive("one", original, act))
	r, err := idx.History(ctx, q)
	if !errors.Is(err, model.ErrTimeUncertain) || len(r.Records) != 1 || len(r.Records[0].Value.Next) != 0 {
		t.Fatal(r, err)
	}
	q.AsOf = asOf
	r, err = idx.History(ctx, q)
	if err != nil || len(r.Records) != 2 || r.Records[0].Value.Sources[0].Origin.Published.At != nil {
		t.Fatal(r, err)
	}
	r, err = open(t, archive("one", act)).History(ctx, q)
	if !errors.Is(err, disclosure.ErrUnlinked) || len(r.Records) != 1 || r.Records[0].Value.Previous != (content.ID{}) {
		t.Fatal(r, err)
	}
	act.Parent = content.ID{}
	r, err = open(t, archive("one", original, act)).History(ctx, q)
	if !errors.Is(err, disclosure.ErrUnlinked) || len(r.Records) != 1 || len(r.Records[0].Value.Next) != 0 {
		t.Fatal(r, err)
	}
	act = eventAfter(original, "B", disclosure.Withdrawal, "2025-06-01T17:59:59+08:00")
	r, err = open(t, archive("one", original, act)).History(ctx, q)
	if !errors.Is(err, model.ErrInvalidTime) || len(r.Records) != 2 || len(r.Records[0].Value.Next) != 0 {
		t.Fatal(r, err)
	}
	original.Event = disclosure.Update
	original.Parent = act.Origin.ID
	r, err = open(t, archive("one", original, act)).History(ctx, q)
	if !errors.Is(err, model.ErrVersionConflict) || len(r.Records) != 2 {
		t.Fatal(r, err)
	}
	for _, row := range r.Records {
		if row.Value.Previous != (content.ID{}) || len(row.Value.Next) > 0 {
			t.Fatal("循环引用不能成为确认关系")
		}
	}
}

func TestHistoryAliasConflict(t *testing.T) {
	a, b := entry("one", "A"), entry("one", "B")
	b.Canonical = a.Origin.ID
	idx := open(t, archive("one", a, b))
	if _, err := idx.History(t.Context(), history(a.Origin.ID)); !errors.Is(err, guanchao.ErrKeyConflict) {
		t.Fatal(err)
	}
	r, err := idx.History(t.Context(), history(b.Origin.ID))
	if !errors.Is(err, guanchao.ErrKeyConflict) || len(r.Records) != 1 || r.Records[0].Value.Sources[0].Origin.ID != b.Origin.ID {
		t.Fatal("渠道编号可定位，跨源版本编号仍有歧义", err)
	}
}

func TestHistoryIndependentActions(t *testing.T) {
	original := entry("one", "A")
	fix := eventAfter(original, "B", disclosure.Correction, "2025-06-02T09:10:00+08:00")
	supplement := eventAfter(original, "C", disclosure.Supplement, "2025-06-02T09:20:00+08:00")
	withdraw := eventAfter(fix, "D", disclosure.Withdrawal, "2025-06-02T09:30:00+08:00")
	withdraw.Origin.Published = model.Publication{}
	idx := open(t, archive("one", original, supplement, fix, withdraw))
	r, err := idx.History(t.Context(), history(supplement.Origin.ID))
	if !errors.Is(err, model.ErrTimeUncertain) || len(r.Records) != 3 {
		t.Fatal(err, len(r.Records))
	}
	for _, row := range r.Records {
		if row.Value.Event == disclosure.Original {
			if len(row.Value.Next) != 2 || row.Value.Next[0].Event == row.Value.Next[1].Event {
				t.Fatal(row.Value.Next)
			}
		} else if row.Value.Previous != original.Origin.ID || len(row.Value.Next) != 0 {
			t.Fatal("无法确定的撤回不应成为可见后继")
		}
	}
}

func TestHistoryChannelParents(t *testing.T) {
	a, b := entry("one", "A"), entry("two", "B")
	a.Canonical = content.ID{Namespace: "issuerA", Value: "original", Version: "1"}
	b.Canonical = a.Canonical
	c := eventAfter(a, "C", disclosure.Withdrawal, "2025-06-02T09:00:00+08:00")
	d := eventAfter(b, "D", disclosure.Withdrawal, "2025-06-02T09:01:00+08:00")
	d.Origin = content.Origin{Publisher: b.Origin.Publisher, ID: content.ID{Namespace: "two", Value: "D", Version: "1"}, Published: d.Origin.Published}
	c.Canonical = content.ID{Namespace: "issuerA", Value: "withdrawal", Version: "1"}
	d.Canonical = c.Canonical
	idx := open(t, archive("two", d, b), archive("one", c, a))
	ctx := t.Context()
	q := history(d.Origin.ID)
	r, err := idx.History(ctx, q)
	if err != nil || len(r.Records) != 2 {
		t.Fatal(r, err)
	}
	child, parent := r.Records[0].Value, r.Records[1].Value
	if child.Parent != a.Canonical || child.Previous != a.Canonical || len(child.Sources) != 2 ||
		child.Sources[0].Parent != a.Origin.ID || child.Sources[1].Parent != b.Origin.ID ||
		len(parent.Next) != 1 || parent.Next[0].ID != c.Canonical || parent.Next[0].Event != disclosure.Withdrawal {
		t.Fatal(child, parent)
	}
	cq := query
	cq.PageSize = 0
	cq.AsOf = c.Origin.Published.At.Time()
	first, err := idx.Changes(ctx, cq, disclosure.Checkpoint{})
	if err != nil || len(first.Result.Records) != 3 {
		t.Fatal(first, err)
	}
	cq.AsOf = asOf
	next, err := idx.Changes(ctx, cq, first.Checkpoint)
	if err != nil || len(next.Result.Records) != 1 || next.Result.Records[0].Value.Parent != b.Origin.ID {
		t.Fatal(next, err)
	}

	// 渠道二的原版尚不可见，不能借另一渠道或未来的同版记录补证。
	late, _ := model.ParseInstant("2025-06-02T09:02:00+08:00")
	b.Origin.Published = model.Publication{At: &late}
	idx = open(t, archive("one", c, a), archive("two", d, b))
	q.AsOf = d.Origin.Published.At.Time()
	if _, err := idx.History(ctx, q); !errors.Is(err, guanchao.ErrKeyConflict) {
		t.Fatal(err)
	}
	// 原版可见后，仍须按各自实际引用的渠道时刻核对先后。
	q.AsOf = asOf
	r, err = idx.History(ctx, q)
	if !errors.Is(err, model.ErrInvalidTime) || len(r.Records) != 2 || len(r.Records[1].Value.Next) != 0 {
		t.Fatal(r, err)
	}
	b.Canonical.Version = "2"
	if _, err := open(t, archive("one", a, c), archive("two", b, d)).History(ctx, q); !errors.Is(err, guanchao.ErrKeyConflict) {
		t.Fatal(err)
	}
}
