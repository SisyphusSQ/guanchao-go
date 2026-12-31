package sector_test

import (
	"errors"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/sector"
)

func TestConceptWithdrawal(t *testing.T) {
	a := fixture()
	a.Key.Kind = sector.Concept
	// 同一分类公布前仍在列，公布后调出。只有名称相同的另一个档案不受影响。
	a.Rows = append(a.Rows, a.Rows[0])
	b := a
	b.Rows = []sector.Assignment{a.Rows[2]}
	d := read(t, a)
	q := sector.Query{Key: a.Key, Day: after, AsOf: cutoff.Add(-time.Nanosecond), ID: "a", Code: "R"}
	v := view(t, d, q)
	if len(v.Withdrawals) != 0 || len(v.Members) != 1 || v.Members[0].Paths[0].Leave != nil {
		t.Fatal("提前调出")
	}
	q.AsOf = cutoff
	v = view(t, d, q)
	if len(v.Withdrawals) != 1 || len(v.Members) != 0 || v.Withdrawals[0].Code != "X" || v.Withdrawals[0].ID != "a" || v.Withdrawals[0].Leave.Day != after {
		t.Fatal(v)
	}
	*v.Withdrawals[0].Leave.Published.At = model.Instant{}
	q.ID = ""
	v = view(t, d, q)
	if len(v.Members) != 1 || v.Members[0].ID != "b" || len(v.Withdrawals) != 1 || v.Withdrawals[0].Leave.Published.At.String() == "" {
		t.Fatal(v)
	}
	q.Day = before
	v = view(t, d, q)
	if len(v.Withdrawals) != 0 || len(v.Members) != 2 || v.Members[0].Paths[0].Leave.Day != after {
		t.Fatal("预告误作已生效")
	}
	q.Day = after
	q.ID = "a"
	if v := view(t, read(t, b), q); len(v.Members) != 0 || len(v.Withdrawals) != 0 {
		t.Fatal("缺席误作调出")
	}
	b.Complete = false
	r, err := read(t, b).Members(t.Context(), q)
	if !errors.Is(err, sector.Incomplete) || len(r.Records) != 1 || len(r.Records[0].Value.Withdrawals) != 0 {
		t.Fatal(r, err)
	}
	q.Day = next
	r, err = d.Members(t.Context(), q)
	if !errors.Is(err, model.ErrNotCovered) || len(r.Records) != 0 {
		t.Fatal(r, err)
	}
}

func TestConceptWithdrawalEvidence(t *testing.T) {
	a := fixture()
	a.Key.Kind = sector.Concept
	q := sector.Query{Key: a.Key, Day: after, AsOf: cutoff}
	a.Rows = append(a.Rows, a.Rows[0])
	a.Rows[3].Enter.Published = change
	r, err := read(t, a).Members(t.Context(), q)
	if !errors.Is(err, sector.Conflict) || len(r.Records) != 1 || len(r.Records[0].Value.Withdrawals) != 0 || len(r.Records[0].Value.Members) != 2 {
		t.Fatal(r, err)
	}
	a.Rows = a.Rows[:3]
	a.Rows[0].Leave.Published = model.Publication{Day: before, Zone: "Asia/Shanghai"}
	q.AsOf = publication("2025-06-06T09:00:00Z").At.Time()
	r, err = read(t, a).Members(t.Context(), q)
	if !errors.Is(err, model.ErrTimeUncertain) || len(r.Records) != 1 || len(r.Records[0].Value.Withdrawals) != 0 {
		t.Fatal(r, err)
	}
	for _, issue := range r.Records[0].Value.Issues {
		if issue.Problem == sector.Uncertain && (issue.ID != "" || issue.Code != "") {
			t.Fatal("披露日内暴露未知归属")
		}
	}
}
