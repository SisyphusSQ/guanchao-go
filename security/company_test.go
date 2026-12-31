package security_test

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/content"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
)

func TestCompanyAt(t *testing.T) {
	a := security.CompanyStock{ID: "common", Instrument: model.InstrumentID{Market: "CN", Venue: "XSHE", Asset: "stock", Code: "000007"}, Currency: "CNY"}
	b := security.CompanyStock{ID: "special", Instrument: model.InstrumentID{Market: "CN", Venue: "XSHE", Asset: "stock", Code: "200007"}, Currency: "HKD"}
	at, _ := model.ParseInstant("2025-06-05T10:00:00+08:00")
	p := security.Company{Issuer: "example", Name: "before", Collected: &at, Securities: []security.CompanyStock{a, b},
		Effective: model.DateRange{Start: "2025-01-01", End: "2025-04-30"}, Updated: "2025-03-15",
		Notice: content.Origin{Publisher: "x", ID: content.ID{Namespace: "reports", Value: "1", Version: "v1"}, Published: model.Publication{Day: "2025-03-15", Zone: "Asia/Shanghai"}}}
	next := p
	next.Name = "after"
	next.Business = "port operations"
	next.Notice.ID.Version = "v2"
	next.Notice.Published.Day = "2025-04-10"
	next.Updated = "2025-04-10"
	next.Securities = []security.CompanyStock{a}
	q := security.CompanyQuery{Instrument: &b.Instrument, Day: "2025-04-01", AsOf: time.Date(2025, 4, 2, 1, 0, 0, 0, time.UTC)}
	query := func(extra ...security.Company) (model.Result[security.Company], error) {
		return security.CompanyAt(t.Context(), "reports", append([]security.Company{next, p}, extra...), q)
	}
	r, err := query()
	if !errors.Is(err, model.ErrPartial) || r.Validate() != nil || r.Failures[0].Object != "business" || r.Meta.Collected != nil || r.Records[0].Value.Collected != nil || len(r.Records[0].Value.Securities) != 2 || r.Records[0].Value.Name != "before" {
		t.Fatal(r, err)
	}
	r.Records[0].Value.Securities[0].ID = "discard"
	if p.Securities[0].ID != a.ID {
		t.Fatal("mutated input")
	}
	q.AsOf = time.Date(2025, 4, 10, 5, 0, 0, 0, time.UTC)
	if _, err := query(); !errors.Is(err, model.ErrTimeUncertain) {
		t.Fatal(err)
	}
	q.AsOf = at.Time()
	if _, err := query(); !errors.Is(err, model.ErrNotCovered) {
		t.Fatal("retired association", err)
	}
	q.Instrument = &a.Instrument
	another := next
	another.Issuer = "other"
	if _, err := query(another); !errors.Is(err, model.ErrAmbiguousCode) {
		t.Fatal(err)
	}
	q.Instrument = nil
	q.Issuer = p.Issuer
	r, err = query()
	if err != nil || r.Validate() != nil || r.Meta.Collected == nil || r.Records[0].Value.Name != "after" || r.Records[0].Value.Business != "port operations" {
		t.Fatal(r, err)
	}
	_, err = query(next)
	if err != nil {
		t.Error("same notice", err)
	}
	q.Day = "2025-05-01"
	if _, err := query(); !errors.Is(err, model.ErrNotCovered) {
		t.Fatal(err)
	}
}

func TestCompanyEvidence(t *testing.T) {
	a := security.CompanyStock{ID: "A", Instrument: model.InstrumentID{Market: "CN", Venue: "XSHG", Code: "600100", Asset: "stock"}}
	b := a
	b.ID = "B"
	b.Instrument.Code = "600200"
	snap := security.Company{Issuer: "issuer-A", Name: "company", Business: "service", Securities: []security.CompanyStock{a}, Effective: model.DateRange{Start: "2026-01-01", End: "2026-12-31"},
		Notice: content.Origin{Publisher: "exchange", ID: content.ID{Namespace: "notice", Value: "12", Version: "1"}, Published: model.Publication{Day: "2026-01-05", Zone: "Asia/Shanghai"}}}
	q := security.CompanyQuery{Instrument: &a.Instrument, Day: "2026-01-10", AsOf: time.Date(2026, 1, 10, 6, 0, 0, 0, time.UTC)}
	query := func(rows ...security.Company) (model.Result[security.Company], error) {
		return security.CompanyAt(t.Context(), "exchange", rows, q)
	}
	r, _ := query(snap)
	if _, err := json.Marshal(r); err != nil {
		t.Error("unknown update date", err)
	}
	next := snap
	next.Issuer = "issuer-B"
	next.Notice.ID.Value = "34"
	next.Notice.Published.Day = "2026-01-15"
	current := next
	current.Securities = []security.CompanyStock{b}
	current.Notice.ID.Value = "26"
	current.Notice.Published.Day = q.Day
	if v, err := query(snap, current, next); len(v.Records) != 1 || v.Records[0].Value.Issuer != snap.Issuer || errors.Is(err, model.ErrTimeUncertain) {
		t.Error("future link changed past query", v, err)
	}
	copy1, copy2 := snap, snap
	first, _ := model.ParseInstant("2026-01-08T19:00:00+08:00")
	later, _ := model.ParseInstant("2026-01-10T17:00:00+08:00")
	copy1.Collected = &first
	copy2.Collected = &later
	if v, _ := query(copy2, copy1); len(v.Records) != 1 || v.Meta.Collected == nil || v.Meta.Collected.String() != first.String() {
		t.Error("same release different collection", v)
	}
	copy2.Name = "conflicting"
	if v, _ := query(copy2, copy1); len(v.Records) > 0 {
		t.Error("conflict silently resolved")
	}
}
