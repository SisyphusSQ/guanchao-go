package index_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2/index"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func TestHistoryAndPublishedAliases(t *testing.T) {
	s := sample()
	s.Info.Publisher = "issuer-a"
	s.Info.BaseDate = "2001-01-02"
	s.Info.History = &model.DateRange{Start: "2001-01-02", End: "2025-04-30"}
	other := model.InstrumentID{Market: "CN", Venue: "XSHE", Asset: model.AssetIndex, Code: "399077"}
	s.Info.AliasPeriods = []index.AliasPeriod{
		{Name: "旧称", ID: &other, Effective: model.DateRange{Start: first, End: first}, Evidence: evidence("mapping-v1", "2025-06-07T01:00:00Z")},
		{Name: "后续名称", Effective: model.DateRange{Start: second, End: second}, Evidence: evidence("mapping-v2", "2025-06-11T01:00:00Z")},
	}
	d := read(t, s)
	q := index.Query{Market: "CN", Publisher: "issuer-a", Day: first, AsOf: asOf, Name: "旧称", Alias: &other}
	want, err := d.Resolve(t.Context(), q)
	if err != nil || len(want.AliasPeriods) != 1 || want.BaseDate != s.Info.BaseDate || *want.History != *s.Info.History || want.Key != s.Info.Key {
		t.Fatal(want, err)
	}
	want.AliasPeriods[0].ID.Code = "changed"
	*want.AliasPeriods[0].Evidence.Published.At = instant("2027-01-01T01:00:00Z")
	want.History.End = first
	again, err := d.Resolve(t.Context(), q)
	if err != nil || again.History.End != s.Info.History.End {
		t.Fatal(again, err)
	}
	q.Name = ""
	q.AsOf = instant("2025-06-07T00:00:00Z").Time()
	if _, err := d.Resolve(t.Context(), q); !errors.Is(err, model.ErrNotCovered) {
		t.Fatal("旧称在披露前可见", err)
	}
	q.AsOf = asOf
	q.Day = second
	if _, err := d.Resolve(t.Context(), q); !errors.Is(err, model.ErrNotCovered) {
		t.Fatal("过期代码可见", err)
	}
	q.Alias = nil
	q.Code = s.Info.Key.Code
	got, err := d.Resolve(t.Context(), q)
	if err != nil || len(got.AliasPeriods) != 0 {
		t.Fatal("按代码查询泄露未来别名", got, err)
	}
	if _, err := json.Marshal(got); err != nil {
		t.Fatal(err)
	}
}

func TestDirectoryAliasUncertaintyAndConflicts(t *testing.T) {
	missing := sample()
	missing.Info.Name = ""
	if _, err := decode(t, missing); !errors.Is(err, index.ErrMissingField) {
		t.Fatal(err)
	}
	a, b := sample(), sample()
	a.Info.Publisher = "publisher-a"
	b.Info.Publisher = "publisher-b"
	if _, err := decode(t, a, b); !errors.Is(err, model.ErrVersionConflict) {
		t.Fatal(err)
	}
	b.Info.Key.Compiler = "other"
	d := read(t, a, b)
	q := index.Query{Market: "CN", Name: a.Info.Name, Day: first, AsOf: asOf}
	if _, err := d.Resolve(t.Context(), q); !errors.Is(err, model.ErrAmbiguousCode) {
		t.Fatal(err)
	}
	q.Publisher = b.Info.Publisher
	if got, err := d.Resolve(t.Context(), q); err != nil || got.Key != b.Info.Key {
		t.Fatal(err)
	}
	meta := evidence("alias", "2025-06-07T12:00:00Z")
	meta.Published = model.Publication{Day: "2025-06-10", Zone: "Asia/Shanghai"}
	b.Info.AliasPeriods = []index.AliasPeriod{{Name: "别称", Effective: b.Info.Effective, Evidence: meta}}
	d = read(t, b)
	out, err := d.Lookup(t.Context(), q)
	if !errors.Is(err, model.ErrTimeUncertain) || out.Completeness != model.Partial || len(out.Records) != 1 || len(out.Records[0].Value.AliasPeriods) != 0 {
		t.Fatal(err, out)
	}
	q.Name = "别称"
	if _, err := d.Resolve(t.Context(), q); !errors.Is(err, model.ErrTimeUncertain) {
		t.Fatal(err)
	}
	b.Info.AliasPeriods[0].ID = &model.InstrumentID{Market: "CN", Venue: "XSHE", Asset: model.AssetStock, Code: "399077"}
	if _, err := decode(t, b); !errors.Is(err, index.ErrInvalidSeries) {
		t.Fatal(err)
	}
}
