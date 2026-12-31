package news_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/news"
)

func laws() news.Archive {
	a := article("first", "01T14:00:00")
	a.Regulation = &news.Regulation{Authority: "示例机关", Category: "规章", Number: "令第01号", Issued: "2025-06-30", Effective: "2025-07-02"}
	b := article("later", "02T13:30:00")
	b.Origin.Published = model.Publication{Day: "2025-07-02", Zone: "Asia/Shanghai"}
	b.Action, b.Previous = news.Update, a.Origin.ID
	b.Regulation = &news.Regulation{Authority: a.Regulation.Authority, Category: "规章", Number: "令第02号",
		Revised: "2025-06-30", Effective: "2025-08-01", RepealsPrevious: "2025-08-02", FirstCollected: *instant("03T18:00:00")}
	x := archive(a, b)
	x.Feed.Kind, x.Feed.Channel = news.Policy, "政策"
	return x
}

func TestPolicyDatesAndChanges(t *testing.T) {
	ctx := t.Context()
	a := laws()
	idx := read(t, nil, a)
	c := gc.NewClient()
	if err := idx.RegisterPolicy(c); err != nil {
		t.Fatal(err)
	}
	q := request(a)
	q.AsOf = instant("01T14:00:00").Time()
	first, err := idx.Changes(ctx, q, news.Checkpoint{})
	if err != nil || first.More || len(first.Result.Records) != 1 {
		t.Fatal(err, first)
	}
	p := first.Result.Records[0].Value.Regulation
	if d, err := p.On("2025-07-01"); err != nil || d.Effective != news.Upcoming || d.RepealsPrevious != news.Unspecified {
		t.Fatal(d, err)
	}
	q.AsOf = instant("02T15:00:00").Time()
	pending, err := idx.Changes(ctx, q, first.Checkpoint)
	if !errors.Is(err, model.ErrTimeUncertain) || len(pending.Result.Records) != 0 {
		t.Fatal(pending, err)
	}
	q.AsOf = instant("03T00:00:00").Time()
	next, err := idx.Changes(ctx, q, pending.Checkpoint)
	if err != nil || len(next.Result.Records) != 1 {
		t.Fatal(next, err)
	}
	later := next.Result.Records[0].Value
	if later.Previous != a.Rows[0].Origin.ID || later.Regulation.FirstCollected != *instant("03T18:00:00") || later.Regulation.Revised != "2025-06-30" {
		t.Fatal(later)
	}
	if d, err := later.Regulation.On("2025-08-01"); err != nil || d.Effective != news.Reached || d.RepealsPrevious != news.Upcoming {
		t.Fatal(d, err)
	}
	if d, err := later.Regulation.On("2025-08-02"); err != nil || d.RepealsPrevious != news.Reached {
		t.Fatal(d, err)
	}
	later.Regulation.Number = "mutated"
	q.PolicyFilter = news.PolicyFilter{Authority: "示例机关", Category: "规章", Number: "令第02号"}
	if _, err = idx.Changes(ctx, q, next.Checkpoint); !errors.Is(err, gc.ErrCursor) {
		t.Fatal(err)
	}
	r, err := gc.Query(ctx, c, news.PolicyEndpoint(), selection, q)
	if err != nil || len(r.Records) != 1 || r.Records[0].Value.Regulation.Number != q.PolicyFilter.Number || r.Meta.Coverage.Market != model.MarketCN {
		t.Fatal(err, r)
	}
	q.PolicyFilter.Authority = "另一机关"
	if r, err := idx.Lookup(ctx, q); err != nil || !r.Empty() {
		t.Fatal(r, err)
	}
}

func TestPolicyScope(t *testing.T) {
	a := laws()
	a.Rows[1].Regulation.Number = ""
	q := request(a)
	q.PolicyFilter.Number = "令第01号"
	idx := read(t, nil, a)
	if r, err := idx.Lookup(t.Context(), q); !errors.Is(err, news.ErrPolicyNumber) || len(r.Records) != 1 {
		t.Fatal(r, err)
	}
	q.AsOf = instant("02T08:00:00").Time()
	if _, err := idx.Lookup(t.Context(), q); !errors.Is(err, model.ErrTimeUncertain) || errors.Is(err, news.ErrPolicyNumber) {
		t.Fatal("只报告可知性缺口", err)
	}
	q.Feed.Kind = news.Flash
	if _, err := idx.Lookup(t.Context(), q); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal(err)
	}
	for _, change := range []func(*news.Archive){
		func(a *news.Archive) { a.Feed.Kind = news.Flash },
		func(a *news.Archive) { a.Rows[0].Regulation = nil },
		func(a *news.Archive) { a.Rows[0].Regulation.RepealsPrevious = "2025-07-03" },
	} {
		a := laws()
		change(&a)
		raw, err := json.Marshal([]news.Archive{a})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = news.Read("own", bytes.NewReader(raw), nil); !errors.Is(err, model.ErrData) {
			t.Fatal(err)
		}
	}
}
