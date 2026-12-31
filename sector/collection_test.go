package sector_test

import (
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/sector"
)

func TestIndustryCollectionAndVersions(t *testing.T) {
	earlier := publication("2025-06-12T08:00:00Z")
	later := publication("2025-06-16T09:00:00Z")
	first, again, other := fixture(), fixture(), fixture()
	first.Collected, again.Collected, other.Collected = later.At, earlier.At, later.At
	other.Key.System = "other"
	other.Nodes[0].Code = "another-root"
	other.Nodes[1].Parent = "another-root"
	d := read(t, first, again, other)
	q := sector.HistoryRequest{Key: first.Key, ID: "a", Days: []model.Date{before, after}, AsOf: cutoff}
	old, err := d.History(t.Context(), q)
	if err != nil || len(old.Records) != 2 || old.Records[0].Value.Collected != nil || old.Records[0].Meta.Collected != nil {
		t.Fatal("提前暴露了后续的取数时点", old, err)
	}
	q.AsOf = earlier.At.Time()
	r, err := d.History(t.Context(), q)
	if err != nil || len(r.Records) != 2 {
		t.Fatal(r, err)
	}
	for i, record := range r.Records {
		v := record.Value
		if v.Collected == nil || *v.Collected != *earlier.At || record.Meta == nil || record.Meta.Collected == nil || *record.Meta.Collected != *earlier.At {
			t.Fatal("采集错误")
		}
		if v.Members[0].Paths[0].Nodes[0].Code != []string{"R", "Y"}[i] {
			t.Fatal("分类串用")
		}
		*v.Collected = model.Instant{}
	}
	lookup := sector.Query{Key: first.Key, Day: before, Code: "R", AsOf: later.At.Time()}
	if v := view(t, d, lookup); len(v.Members) != 2 || *v.Collected != *earlier.At {
		t.Fatal(v)
	}
	lookup.Key = other.Key
	lookup.Code = "another-root"
	if v := view(t, d, lookup); len(v.Members) != 2 || *v.Collected != *later.At || v.Nodes[0].Name != first.Nodes[0].Name {
		t.Fatal(v)
	}
}
