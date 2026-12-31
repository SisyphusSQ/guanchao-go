package fund_test

import (
	"errors"
	"testing"

	"github.com/SisyphusSQ/guanchao-go/v2/fund"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func TestDisclosedNAV(t *testing.T) {
	ctx := t.Context()
	d := model.Date("2025-05-30")
	a := fund.Share{ID: "a", Class: "A", Code: "001001", Currency: "CNY"}
	b := fund.Share{ID: "c", Class: "C", Code: "001002", Currency: "CNY"}
	s := fund.Snapshot{Market: "CN", Dates: dates(d, d), Complete: true, Published: release("2025-05-01"), Entries: []fund.Entry{{Product: fund.Product{ID: "same", Categories: []fund.Category{fund.Index}}, Shares: []fund.Share{a, b}}}}
	dir, err := fund.NewDirectory("confirmed", []fund.Snapshot{s})
	if err != nil {
		t.Fatal(err)
	}
	row := fund.ReportedNAV{Code: a.Code, Day: d, Zone: "Asia/Shanghai", Currency: "CNY", Unit: navNum("1.21"), Cumulative: navNum("1.28"), Announced: "2025-06-01"}
	first := release("2025-06-01")
	asOf := navAt("2025-06-02T00:00:00+08:00").At.Time()
	if _, err = row.Disclose(ctx, dir, asOf.Add(-1), first, "1"); !errors.Is(err, model.ErrTimeUncertain) {
		t.Fatal(err)
	}
	if _, err = row.Disclose(ctx, dir, asOf, release(d), "1"); !errors.Is(err, model.ErrInvalidTime) {
		t.Fatal(err)
	}
	overlap := model.Publication{Day: "2025-05-31", Zone: "America/Los_Angeles"}
	if _, err = row.Disclose(ctx, dir, asOf, overlap, "1"); !errors.Is(err, model.ErrTimeUncertain) {
		t.Fatal("披露日期跨入公告日，不能确认同版", err)
	}
	original, err := row.Disclose(ctx, dir, asOf, first, "1")
	if err != nil || original.Key.Share != a.ID || original.Values.Dividend != nil {
		t.Fatal(err, original)
	}
	row.Unit = navNum("1.22")
	revision := navAt("2025-06-02T13:00:00+08:00")
	if _, err = row.Disclose(ctx, dir, asOf, revision, "2"); !errors.Is(err, fund.NotPublished) {
		t.Fatal(err)
	}
	later := revision.At.Time()
	update, err := row.Disclose(ctx, dir, later, revision, "2")
	if err != nil {
		t.Fatal(err)
	}
	row.Code = b.Code
	row.Unit = navNum("1.20")
	second, err := row.Disclose(ctx, dir, asOf, first, "1")
	if err != nil || second.Key.Product != original.Key.Product || second.Key.Share != b.ID {
		t.Fatal(err, second)
	}
	row.Currency = "USD"
	if _, err = row.Disclose(ctx, dir, later, first, "1"); !errors.Is(err, fund.DifferentCurrency) {
		t.Fatal(err)
	}
	book := navBook(t, dir, []fund.NAVRecord{update, second, original})
	q := fund.NAVQuery{Key: original.Key, Days: []model.Date{d}, AsOf: asOf}
	for _, want := range []string{"1.21", "1.22", "1.20"} {
		r, err := book.Lookup(ctx, q)
		if err != nil || len(r.Records) != 1 || r.Records[0].Value.Values.Unit.String() != want {
			t.Fatal(r, err)
		}
		if q.AsOf == later {
			q.Key = second.Key
		}
		q.AsOf = later
	}
}
