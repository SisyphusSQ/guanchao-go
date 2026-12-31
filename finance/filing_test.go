package finance_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/finance"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func instant(s string) model.Instant {
	at, err := model.ParseInstant(s)
	if err != nil {
		panic(err)
	}
	return at
}

func exact(s string) model.Publication {
	at := instant(s)
	return model.Publication{At: &at}
}

func report() finance.ReportKey {
	return finance.ReportKey{
		ID:     model.InstrumentID{Market: "CN", Venue: "XSHE", Asset: "stock", Code: "000007"},
		Period: model.DateRange{Start: "2024-01-01", End: "2024-03-31"},
		Scope:  finance.Consolidated, Currency: model.CurrencyCNY, Standard: "sample",
	}
}

func edition(version, replaces, stamp string) finance.Filing {
	return finance.Filing{Report: report(), Kind: finance.BalanceSheet, Version: version, Replaces: replaces, Reference: "doc-" + version, Published: exact(stamp)}
}

func newIndex(t *testing.T, rows ...finance.Filing) *finance.Index {
	t.Helper()
	idx, err := finance.NewIndex("my-reports", rows)
	if err != nil {
		t.Fatal(err)
	}
	return idx
}

func TestFilingReplay(t *testing.T) {
	first := edition("a", "", "2024-04-15T17:05:00+08:00")
	first.Collected = []model.Instant{instant("2024-04-16T01:00:00Z")}
	duplicate := first
	duplicate.Collected = []model.Instant{instant("2024-05-01T04:00:00Z")}
	revision := edition("b", "a", "2024-04-19T17:30:00+08:00")
	parent := edition("separate", "", "2024-04-16T18:30:00+08:00")
	parent.Report.Scope = finance.Parent
	idx := newIndex(t, revision, parent, duplicate, first)
	baseline := newIndex(t, first)
	*first.Published.At = instant("2024-05-30T12:00:00Z")
	duplicate.Collected[0] = instant("2025-01-01T12:00:00Z")
	client := guanchao.NewClient()
	if err := idx.Register(client); err != nil {
		t.Fatal(err)
	}
	sel := guanchao.Selection{Source: "my-reports", Method: model.MethodCustom}
	for _, tc := range []struct {
		at, version string
		receipts    int
	}{
		{"2024-04-15T17:04:59+08:00", "", 0},
		{"2024-04-15T17:05:00+08:00", "a", 0},
		{"2024-04-19T15:00:00+08:00", "a", 1},
		{"2024-04-19T17:30:00+08:00", "b", 0},
	} {
		q := finance.FilingQuery{Report: report(), Kind: first.Kind, AsOf: instant(tc.at).Time()}
		r, err := guanchao.Query(context.Background(), client, finance.FilingEndpoint(), sel, q)
		if err != nil {
			t.Fatal(err)
		}
		if tc.version == "" {
			if !r.Empty() {
				t.Fatalf("预期尚未披露 %v", r.Completeness)
			}
			continue
		}
		if len(r.Records) != 1 || r.Records[0].Value.Version != tc.version || len(r.Records[0].Value.Collected) != tc.receipts {
			t.Fatalf("版本或取得时间错误 %s", tc.at)
		}
		if tc.version == "a" {
			old, err := baseline.Lookup(context.Background(), q)
			if err != nil || !reflect.DeepEqual(r, old) {
				t.Fatal("后来的资料改变了历史")
			}
		}
	}
	q := finance.FilingQuery{Report: parent.Report, Kind: parent.Kind, Latest: true}
	r, err := idx.Lookup(context.Background(), q)
	if err != nil || r.Records[0].Value.Version != "separate" {
		t.Fatal("母公司与合并范围混淆")
	}
	q.Report = report()
	r, err = idx.Lookup(context.Background(), q)
	if err != nil || r.Records[0].Value.Replaces != "a" {
		t.Fatal("更正关系丢失")
	}
	q.Version = "a"
	r, err = idx.Lookup(context.Background(), q)
	if err != nil || len(r.Records) != 1 || len(r.Records[0].Value.Collected) != 2 {
		t.Fatal("同版重复取得")
	}
	*r.Records[0].Value.Published.At = instant("2024-04-20T09:00:00Z")
	r.Records[0].Value.Collected[0] = instant("2020-04-20T09:00:00Z")
	again, err := idx.Lookup(context.Background(), q)
	if err != nil || again.Records[0].Value.Published.At.String() != "2024-04-15T17:05:00+08:00" || again.Records[0].Value.Collected[0].String() != "2024-04-16T01:00:00Z" {
		t.Fatal("返回值改写了索引")
	}
}

func TestUncertainAndUncovered(t *testing.T) {
	row := edition("first", "", "2024-04-15T17:05:00+08:00")
	row.Published = model.Publication{Day: "2024-04-15", Zone: "Asia/Shanghai"}
	ctx := context.Background()
	q := finance.FilingQuery{Report: row.Report, Kind: row.Kind, AsOf: instant("2024-04-15T11:00:00+08:00").Time()}
	check := func(idx *finance.Index, want error) {
		t.Helper()
		r, err := idx.Lookup(ctx, q)
		if !errors.Is(err, want) || len(r.Records) != 0 || r.Empty() {
			t.Fatalf("期望 %v 得到 %v / %v", want, err, r.Completeness)
		}
	}
	idx := newIndex(t, row)
	check(idx, model.ErrTimeUncertain)
	q.AsOf = instant("2024-04-16T00:00:00+08:00").Time()
	if r, err := idx.Lookup(ctx, q); err != nil || len(r.Records) != 1 {
		t.Fatal("公告日之后应可见")
	}
	unknown := row
	unknown.Published = model.Publication{}
	unknown.Collected = []model.Instant{instant("2024-04-09T00:00:00Z")}
	check(newIndex(t, unknown), model.ErrTimeUncertain)
	corrected := edition("next", "first", "2024-05-01T12:00:00Z")
	check(newIndex(t, corrected), model.ErrNotCovered)
	for _, version := range []string{"next", "not-recorded"} {
		q.Version = version
		check(newIndex(t, row, corrected), model.ErrNotCovered)
	}
	q.Version = ""
	q.Report.Currency = "USD"
	check(idx, model.ErrNotCovered)
	q.Report = report()
	q.Report.Standard = "other-basis"
	check(idx, model.ErrNotCovered)
	q.Report = report()
	q.Kind = finance.CashFlowStatement
	check(idx, model.ErrNotCovered)
	q.Kind = row.Kind
	q.Latest = true
	check(idx, model.ErrInvalidRequest)
	q.Latest = false
	q.AsOf = time.Time{}
	check(idx, model.ErrInvalidRequest)
}

func TestDisclosureConflicts(t *testing.T) {
	a := edition("one", "", "2024-04-15T17:00:00+08:00")
	b := edition("two", "one", "2024-04-19T17:00:00+08:00")
	alt := a
	alt.Reference = "unrelated-doc"
	ctx := context.Background()
	q := finance.FilingQuery{Report: a.Report, Kind: a.Kind, Latest: true}
	for _, tc := range []struct {
		rows []finance.Filing
		want error
	}{
		{[]finance.Filing{a, alt}, finance.ErrFilingConflict},
		{[]finance.Filing{a, b, edition("branch", "one", "2024-04-28T17:00:00+08:00")}, finance.ErrFilingConflict},
		{[]finance.Filing{a, edition("early", "one", "2024-04-04T17:00:00+08:00")}, finance.ErrFilingConflict},
		{[]finance.Filing{a, edition("other", "one", "2024-04-15T17:00:00+08:00")}, model.ErrVersionConflict},
	} {
		r, err := newIndex(t, tc.rows...).Lookup(ctx, q)
		if !errors.Is(err, tc.want) || r.Completeness != model.Failed || len(r.Failures) != 1 || r.Failures[0].Object != "balance" {
			t.Fatalf("冲突未定位: %v", err)
		}
	}
}
