package disclosure_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/content"
	"github.com/SisyphusSQ/guanchao-go/v2/disclosure"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
)

func marketNotices(t *testing.T, missing bool) *disclosure.Index {
	t.Helper()
	var scopes []security.Scope
	var snaps []security.Snapshot
	var archives []disclosure.Archive
	for _, v := range []model.Venue{model.VenueXSHG, model.VenueXSHE, model.VenueBJSE} {
		scope := security.Scope{Market: model.MarketCN, Venue: v, Asset: model.AssetStock}
		row := entry("one", "multi")
		row.Instrument.Venue = v
		scopes = append(scopes, scope)
		snaps = append(snaps, security.Snapshot{Scope: scope, Dates: dates, Published: model.Publication{Day: "2025-05-31", Zone: "Asia/Shanghai"}, Complete: true, Entries: []security.Entry{{ID: security.ID(v), Instrument: row.Instrument}}})
		if missing && v == model.VenueBJSE {
			continue
		}
		records := []disclosure.Record{row}
		if v == model.VenueXSHG {
			later := row
			later.Origin.ID.Value = "earlier_id"
			stamp, _ := model.ParseInstant("2025-06-02T15:00:00+08:00")
			later.Day, later.Origin.Published = "2025-06-02", model.Publication{At: &stamp}
			records = append(records, later)
		}
		a := archive("one", records...)
		a.Venue = v
		archives = append(archives, a)
	}
	d, err := security.NewDirectory("directory", snaps, scopes...)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(archives)
	if err != nil {
		t.Fatal(err)
	}
	idx, err := disclosure.Read("own", bytes.NewReader(raw), d)
	if err != nil {
		t.Fatal(err)
	}
	return idx
}

func TestMarketNoticeChanges(t *testing.T) {
	q := disclosure.Query{Dates: model.DateRange{Start: dates.Start, End: dates.Start}, AsOf: asOf, PageSize: 1}
	ctx := t.Context()
	idx := marketNotices(t, false)
	var next disclosure.Checkpoint
	var seen []security.ID
	for {
		p, err := idx.Changes(ctx, q, next)
		if err != nil || len(p.Result.Records) != 1 {
			t.Fatal(p, err)
		}
		v := p.Result.Records[0].Value
		if v.Origin.ID.Value != "multi" || v.Day != dates.Start || slices.Contains(seen, v.Security) {
			t.Fatal(v)
		}
		seen = append(seen, v.Security)
		raw, err := p.Checkpoint.MarshalBinary()
		if err != nil || bytes.Contains(raw, []byte("multi")) || bytes.Contains(raw, []byte("同标题")) || bytes.Contains(raw, []byte("https")) {
			t.Fatal(err)
		}
		next, err = disclosure.ParseCheckpoint(raw)
		if err != nil {
			t.Fatal(err)
		}
		raw[0] ^= 1
		if _, err := disclosure.ParseCheckpoint(raw); !errors.Is(err, guanchao.ErrCursor) {
			t.Fatal(err)
		}
		if !p.More {
			break
		}
		changed := q
		changed.Dates = dates
		if _, err := idx.Changes(ctx, changed, next); !errors.Is(err, guanchao.ErrSnapshotChanged) {
			t.Fatal(err)
		}
	}
	if len(seen) != 3 {
		t.Fatal(seen)
	}
	q.Dates = dates
	p, err := marketNotices(t, true).Changes(ctx, q, next)
	if !errors.Is(err, model.ErrNotCovered) || len(p.Result.Records) != 0 || len(p.Result.Failures) != 1 {
		t.Fatal(p, err)
	}
	p, err = idx.Changes(ctx, q, p.Checkpoint)
	if err != nil || p.More || len(p.Result.Records) != 1 || p.Result.Records[0].Value.Origin.ID.Value != "earlier_id" {
		t.Fatal(p, err)
	}
	p, err = idx.Changes(ctx, q, p.Checkpoint)
	if err != nil || !p.Result.Empty() {
		t.Fatal(p, err)
	}
}

func TestNoticeReconciliation(t *testing.T) {
	ctx := t.Context()
	q := query
	a, b := entry("one", "A"), entry("one", "B")
	idx := open(t, archive("one", a, b))
	p, err := idx.Changes(ctx, q, disclosure.Checkpoint{})
	if err != nil || !p.More || p.Result.Records[0].Value.Origin.ID.Value != "A" {
		t.Fatal(p, err)
	}
	c := entry("one", "0")
	extended := open(t, archive("one", a, b, c))
	p, err = extended.Changes(ctx, q, p.Checkpoint)
	if !errors.Is(err, guanchao.ErrSnapshotChanged) {
		t.Fatal(err)
	}
	p, err = idx.Changes(ctx, q, p.Checkpoint)
	if err != nil || p.More || p.Result.Records[0].Value.Origin.ID.Value != "B" {
		t.Fatal(p, err)
	}
	// 补入的同秒小编号仍可发现，不因时间游标已过而消失。
	p, err = extended.Changes(ctx, q, p.Checkpoint)
	if err != nil || p.More || p.Result.Records[0].Value.Origin.ID.Value != "0" {
		t.Fatal(p, err)
	}
	if _, err := idx.Changes(ctx, q, p.Checkpoint); !errors.Is(err, guanchao.ErrSnapshotChanged) {
		t.Fatal(err)
	}
	c.Title = "同编号但不是已读内容"
	if _, err := open(t, archive("one", a, b, c)).Changes(ctx, q, p.Checkpoint); !errors.Is(err, guanchao.ErrKeyConflict) {
		t.Fatal(err)
	}
	q.Source = "two"
	if _, err := extended.Changes(ctx, q, p.Checkpoint); !errors.Is(err, guanchao.ErrCursor) {
		t.Fatal(err)
	}
	q = query
	q.PageSize = 0
	versions := revisions()
	if p, err := open(t, versions).Changes(ctx, q, disclosure.Checkpoint{}); !errors.Is(err, model.ErrTimeUncertain) || len(p.Result.Failures) != 1 || p.Result.Failures[0].Coverage.Dates.Start != dates.End || *p.Result.Failures[0].Instrument != stock {
		t.Fatal(p, err)
	}
	withdrawn, _ := model.ParseInstant("2025-06-03T18:20:00+08:00")
	for i, r := range versions.Rows {
		if r.Event == disclosure.Withdrawal {
			versions.Rows[i].Origin.Published = model.Publication{At: &withdrawn}
		}
	}
	if p, err := open(t, versions).Changes(ctx, q, disclosure.Checkpoint{}); err != nil || len(p.Result.Records) != 5 || p.Result.Records[4].Value.Event != disclosure.Withdrawal {
		t.Fatal(p, err)
	}
}

func TestNoticeNewSource(t *testing.T) {
	a, b := entry("one", "A"), entry("two", "B")
	a.Canonical = content.ID{Namespace: "issuerA", Value: "one_doc", Version: "1"}
	b.Canonical = a.Canonical
	stamp, _ := model.ParseInstant("2025-06-03T13:00:00+08:00")
	b.Origin.Published = model.Publication{At: &stamp}
	idx := open(t, archive("one", a), archive("two", b))
	q := query
	q.AsOf = a.Origin.Published.At.Time()
	p, err := idx.Changes(t.Context(), q, disclosure.Checkpoint{})
	if err != nil || p.More || len(p.Result.Records) != 1 || p.Result.Records[0].Value.Origin.ID.Value != "A" {
		t.Fatal(p, err)
	}
	q.AsOf = asOf
	p, err = idx.Changes(t.Context(), q, p.Checkpoint)
	if err != nil || p.More || len(p.Result.Records) != 1 || p.Result.Records[0].Value.Origin.ID.Value != "B" {
		t.Fatal(p, err)
	}
	a.Origin.Published = model.Publication{Day: a.Day, Zone: "Asia/Shanghai"}
	if _, err := open(t, archive("one", a)).Changes(t.Context(), q, disclosure.Checkpoint{}); !errors.Is(err, model.ErrTimeUncertain) {
		t.Fatal(err)
	}
}

func TestNoticeShortWindow(t *testing.T) {
	ctx := t.Context()
	row := entry("one", "A")
	a := archive("one", row)
	a.Truncated = true
	p, err := open(t, a).Changes(ctx, query, disclosure.Checkpoint{})
	if !errors.Is(err, guanchao.ErrTruncated) || len(p.Result.Records) != 0 || p.Result.Empty() {
		t.Fatal(p, err)
	}
	if _, err := p.Checkpoint.MarshalBinary(); !errors.Is(err, guanchao.ErrCursor) {
		t.Fatal(err)
	}
	a.Truncated = false
	p, err = open(t, a).Changes(ctx, query, p.Checkpoint)
	if err != nil || len(p.Result.Records) != 1 {
		t.Fatal(p, err)
	}
	empty := archive("one", []disclosure.Record{}...)
	p, err = open(t, empty).Changes(ctx, query, disclosure.Checkpoint{})
	if err != nil || !p.Result.Empty() {
		t.Fatal(p, err)
	}
}

func TestNoticeRenumberedConflict(t *testing.T) {
	first, a, b := entry("one", "A"), entry("one", "B"), entry("one", "B")
	a.Canonical = content.ID{Namespace: "issuerA", Value: "before", Version: "1"}
	b.Canonical = content.ID{Namespace: "issuerA", Value: "after", Version: "1"}
	b.Instrument.Code = "0000BB"
	b.Day = dates.End
	stamp, _ := model.ParseInstant("2025-06-03T18:00:00+08:00")
	b.Origin.Published = model.Publication{At: &stamp}
	scope := security.Scope{Market: stock.Market, Venue: stock.Venue, Asset: stock.Asset}
	d, err := security.NewDirectory("demo", []security.Snapshot{{
		Scope: scope, Dates: dates, Published: model.Publication{Day: "2025-05-31", Zone: "Asia/Shanghai"}, Complete: true,
		Entries: []security.Entry{
			{ID: query.Security, Instrument: stock, Dates: model.DateRange{Start: dates.Start, End: "2025-06-02"}},
			{ID: query.Security, Instrument: b.Instrument, Dates: model.DateRange{Start: dates.End, End: dates.End}},
		},
	}}, scope)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal([]disclosure.Archive{archive("one", first, a, b)})
	if err != nil {
		t.Fatal(err)
	}
	idx, err := disclosure.Read("own", bytes.NewReader(raw), d)
	if err != nil {
		t.Fatal(err)
	}
	for _, size := range []int{0, 1} {
		q := query
		q.PageSize = size
		p, err := idx.Changes(t.Context(), q, disclosure.Checkpoint{})
		if !errors.Is(err, guanchao.ErrKeyConflict) || len(p.Result.Records) > 0 || p.More {
			t.Fatalf("size=%d items=%d more=%v err=%v", size, len(p.Result.Records), p.More, err)
		}
		if _, err := p.Checkpoint.MarshalBinary(); !errors.Is(err, guanchao.ErrCursor) {
			t.Fatal(err)
		}
	}
}
