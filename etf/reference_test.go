package etf_test

import (
	"errors"
	"testing"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/etf"
	"github.com/SisyphusSQ/guanchao-go/model"
)

func TestReferenceCollected(t *testing.T) {
	d, data, p := fixture(t, "XSHE")
	p = intraday(p)
	q := etf.Query{Listing: p.Listing, Days: []model.Date{day}, AsOf: p.AsOf}
	old := data.References[0]
	next := old
	next.Version = "correction"
	next.Published = publi("2025-06-09T09:30:07+08:00")
	next.Value = *price("2.1")
	late := *at("2025-06-09T09:30:10+08:00")
	b, err := etf.NewCaptured("sample", d, etf.Data{References: []etf.ReferenceInput{old, next}}, func(s etf.Stamp) (model.Instant, error) {
		if s.Version == "correction" {
			return late, nil
		}
		return *at("2025-06-09T09:30:08+08:00"), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	c := gc.NewClient()
	if err = b.RegisterReference(c); err != nil {
		t.Fatal(err)
	}
	sel := gc.Selection{Source: "sample", Method: model.MethodCustom}
	got, err := gc.Query(t.Context(), c, etf.ReferenceEndpoint(), sel, q)
	if err != nil || len(got.Records) != 1 {
		t.Fatal(got, err)
	}
	a := got.Records[0]
	if a.Value.Version != "ref" || a.Meta.Collected.Time() != q.AsOf || !a.Value.Published.SameEvidence(old.Published) {
		t.Fatal(a)
	}
	q.AsOf = q.AsOf.Add(-time.Second)
	if r, err := b.Reference(t.Context(), q); !errors.Is(err, etf.NotReceived) || len(r.Records) != 0 {
		t.Fatal(r, err)
	}
	q.AsOf = late.Time()
	if r, err := b.Reference(t.Context(), q); err != nil || r.Records[0].Value.Version != "correction" {
		t.Fatal(err)
	}
	if _, err := etf.NewCaptured("sample", d, etf.Data{References: []etf.ReferenceInput{old}}, func(etf.Stamp) (model.Instant, error) { return *old.At, nil }); !errors.Is(err, model.ErrInvalidTime) {
		t.Fatal(err)
	}
	b, err = etf.NewCaptured("sample", d, etf.Data{References: []etf.ReferenceInput{old}, Quotes: data.Quotes[1:]}, func(s etf.Stamp) (model.Instant, error) {
		if s.Source == old.Source {
			return late, nil
		}
		return *s.Published.At, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if r, e := b.Premium(t.Context(), p); !errors.Is(e, etf.NotReceived) || r.Records[0].Value.Ratio != nil || r.Records[0].Value.IOPV != nil {
		t.Fatal(r, e)
	}
}

func TestPremiumComparison(t *testing.T) {
	d, data, q := fixture(t, "XSHG")
	b := book(t, d, data)
	intr := intraday(q)
	r, err := b.Premium(t.Context(), intr)
	if err != nil {
		t.Fatal(err)
	}
	p := r.Records[0].Value
	if gap, ok := p.ObservationGap(); !ok || gap != time.Second {
		t.Fatal(gap)
	}
	report := etf.ReportedPremium{Stamp: etf.Stamp{Listing: q.Listing, Day: day, At: p.Quote.At, Version: "v1", Source: "vendor", Published: publi("2025-06-09T09:30:07+08:00")}, ValuedAt: p.IOPV.At, Received: *at("2025-06-09T09:30:08+08:00"), Basis: etf.PriceToIOPV, Currency: "CNY", Ratio: *value("-1.02%", model.UnitPercent, "")}
	if delta, err := p.Difference(report); err != nil || delta.Rat().RatString() != "1/5000" {
		t.Fatal(delta, err)
	}
	for _, tc := range []struct {
		edit func(*etf.ReportedPremium)
		want error
	}{
		{func(x *etf.ReportedPremium) { x.Basis = etf.CloseToNAV }, model.ErrInvalidRequest},
		{func(x *etf.ReportedPremium) { x.Currency = "USD" }, etf.DifferentCurrency},
		{func(x *etf.ReportedPremium) { x.ValuedAt = p.Quote.At }, model.ErrTimeUncertain},
		{func(x *etf.ReportedPremium) { x.Received = *at("2025-06-09T09:30:09+08:00") }, etf.NotReceived},
		{func(x *etf.ReportedPremium) { x.Ratio = *price("1") }, model.ErrUnitMismatch},
		{func(x *etf.ReportedPremium) { x.Key.Share = "other" }, etf.WrongListing},
	} {
		changed := report
		tc.edit(&changed)
		if _, err := p.Difference(changed); !errors.Is(err, tc.want) {
			t.Fatal(tc.want, err)
		}
	}
	r, err = b.Premium(t.Context(), q)
	if err != nil {
		t.Fatal(err)
	}
	p = r.Records[0].Value
	if _, ok := p.ObservationGap(); ok {
		t.Fatal("日线没有可核的秒级时差")
	}
	report.At, report.ValuedAt = nil, nil
	report.Basis = etf.CloseToNAV
	report.Published = publi("2025-06-09T19:30:00+08:00")
	report.Received = *report.Published.At
	report.Ratio = *value("500", model.UnitBasisPoint, "")
	earlier := report
	earlier.Published = publi("2025-06-09T19:29:59+08:00")
	if _, err := p.Difference(earlier); !errors.Is(err, model.ErrVersionConflict) {
		t.Fatal("原报早于所用净值版本", err)
	}
	if delta, err := p.Difference(report); err != nil || delta.Sign() != 0 {
		t.Fatal(delta, err)
	}
}
