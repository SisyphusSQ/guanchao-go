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

func stockIndex(t *testing.T, conflict bool) *disclosure.Index {
	t.Helper()
	first := entry("one", "joint")
	last := entry("one", "last")
	last.Instrument.Code = "0000BB"
	last.Day = dates.End
	stamp, _ := model.ParseInstant("2025-06-03T17:00:00+08:00")
	last.Origin.Published = model.Publication{At: &stamp}
	last.Canonical = content.ID{Namespace: "issuerA", Value: "verified", Version: "1"}
	other := first
	other.Instrument.Code = "0000CC"
	unrelated := entry("one", "joint2")
	unrelated.Instrument = other.Instrument
	later := entry("two", "syndicated")
	later.Instrument = other.Instrument
	later.Day = last.Day
	later.Origin.Published = last.Origin.Published
	later.Canonical = last.Canonical
	if conflict {
		first.Canonical = content.ID{Namespace: "issuerA", Value: "record", Version: "1"}
		other.Canonical = content.ID{Namespace: "issuerA", Value: "other", Version: "1"}
	}
	scope := security.Scope{Market: stock.Market, Venue: stock.Venue, Asset: stock.Asset}
	d, err := security.NewDirectory("directory", []security.Snapshot{{
		Scope: scope, Dates: dates, Published: model.Publication{Day: "2025-05-31", Zone: "Asia/Shanghai"}, Complete: true,
		Entries: []security.Entry{
			{ID: "stock-A", Instrument: stock, ShortName: "旧名", Dates: model.DateRange{Start: dates.Start, End: "2025-06-02"}},
			{ID: "stock-A", Instrument: last.Instrument, ShortName: "新名", Dates: model.DateRange{Start: dates.End, End: dates.End}},
			{ID: "stock-B", Instrument: other.Instrument},
		},
	}}, scope)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal([]disclosure.Archive{archive("one", first, last, other, unrelated), archive("two", later)})
	if err != nil {
		t.Fatal(err)
	}
	idx, err := disclosure.Read("own", bytes.NewReader(data), d)
	if err != nil {
		t.Fatal(err)
	}
	return idx
}

func TestStockNotices(t *testing.T) {
	ctx := t.Context()
	idx := stockIndex(t, false)
	q := query
	r, err := idx.StockNotices(ctx, q)
	if err != nil || len(r.Records) != 2 {
		t.Fatal(r, err)
	}
	if r.Records[0].Value.Sources[0].Instrument.Code != "0000BB" || r.Records[1].Value.Sources[0].Instrument != stock {
		t.Fatal("换码边界错误")
	}
	direct, err := idx.Notices(ctx, q)
	if err != nil || len(direct.Records) != len(r.Records) {
		t.Fatal(direct, err)
	}
	q.Security = ""
	all, err := idx.Notices(ctx, q)
	if err != nil || len(all.Records) != 5 {
		t.Fatal(all, err)
	}
	for i, v := range r.Records {
		if !slices.Equal(v.Value.Related, []security.ID{"stock-B"}) || direct.Records[i].Value.Key() != v.Value.Key() ||
			!slices.ContainsFunc(all.Records, func(m model.Record[disclosure.Item]) bool { return m.Value.Key() == v.Value.Key() }) {
			t.Fatal(v)
		}
	}
	q.Security = "stock-B"
	b, err := idx.StockNotices(ctx, q)
	if err != nil || len(b.Records) != 3 {
		t.Fatal(b, err)
	}
	for _, v := range b.Records {
		if (v.Value.ID.Value == "joint2") != (len(v.Value.Related) == 0) {
			t.Fatal(v)
		}
	}
	q = query
	q.Source = "one"
	q.AsOf = r.Records[1].Value.Sources[0].Origin.Published.At.Time()
	early, err := idx.StockNotices(ctx, q)
	if err != nil || len(early.Records) != 1 || early.Records[0].Value.ID.Value != "joint" {
		t.Fatal(early, err)
	}
}

func TestStockNoticeCoverage(t *testing.T) {
	ctx := t.Context()
	idx := stockIndex(t, false)
	q := query
	q.Dates = model.DateRange{Start: "2025-06-02", End: "2025-06-02"}
	if r, err := idx.StockNotices(ctx, q); err != nil || !r.Empty() {
		t.Fatal(r, err)
	}
	q.Security = "unknown"
	if r, err := idx.StockNotices(ctx, q); !errors.Is(err, model.ErrCodeNotFound) || r.Empty() {
		t.Fatal(r, err)
	}
	q = query
	q.Dates.Start = "2025-05-31"
	if r, err := idx.StockNotices(ctx, q); !errors.Is(err, model.ErrNotCovered) || len(r.Records) != 2 || r.Failures[0].Coverage.Dates.End != "2025-05-31" {
		t.Fatal(r, err)
	}
	r, err := stockIndex(t, true).StockNotices(ctx, query)
	if !errors.Is(err, guanchao.ErrKeyConflict) || len(r.Records) != 2 || len(r.Records[1].Value.Related) > 0 {
		t.Fatal(r, err)
	}
}
