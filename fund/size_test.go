package fund_test

import (
	"errors"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/fund"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func sizeReports(t *testing.T) (fund.SizeReport, fund.SizeReport, time.Time) {
	t.Helper()
	x := func(text string, unit model.Unit, currency model.Currency) model.Value {
		v, err := model.ParseValue(text, unit, currency)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	first := fund.SizeReport{Market: "CN", Source: "issuer", Product: "demo", Covers: []fund.ShareID{"a", "c"}, Basis: "net", Day: "2025-03-31", Published: release("2025-04-30"), Reference: "q1", Version: "1", Size: fund.Size{Shares: x("2.002", model.UnitTenThousandFundShares, ""), Assets: x("33000.04", model.UnitCurrency, "CNY")}}
	last := first
	last.Covers = []fund.ShareID{"c", "a"}
	last.Reference = "q2"
	last.Day = "2025-06-30"
	last.Published = release("2025-08-30")
	last.ComparableSince = first.Day
	last.Shares = x("19999.99", model.UnitFundShare, "")
	last.Assets = x("3.300004", model.UnitTenThousand, "CNY")
	return first, last, navAt("2025-08-31T00:00:00+08:00").At.Time()
}

func TestSizeCoverageAndTiming(t *testing.T) {
	first, last, at := sizeReports(t)
	r, err := fund.CompareSize(first, last, at)
	if err != nil || len(r.Records) != 1 {
		t.Fatal(r, err)
	}
	got := r.Records[0].Value
	if got.Shares.Cmp(*navNum("-20.01")) != 0 || got.Assets.Sign() != 0 || got.Currency != "CNY" || got.Period.Start != first.Day || got.Period.End != last.Day {
		t.Fatal(got)
	}
	if _, err := fund.CompareSize(first, last, at.Add(-time.Hour)); !errors.Is(err, model.ErrTimeUncertain) {
		t.Fatal(err)
	}
	later := navAt("2025-08-31T09:10:00+08:00")
	last.Revised = &later
	if _, err := fund.CompareSize(first, last, at); !errors.Is(err, fund.NotPublished) {
		t.Fatal(err)
	}
	if _, err := fund.CompareSize(first, last, later.At.Time()); err != nil {
		t.Fatal(err)
	}
	last.Revised = nil
	for _, change := range []func(*fund.SizeReport){
		func(v *fund.SizeReport) { v.Source = "other" },
		func(v *fund.SizeReport) { v.Basis = "total" },
		func(v *fund.SizeReport) { v.ComparableSince = "" },
		func(v *fund.SizeReport) { v.ComparableSince = "2025-05-01" },
		func(v *fund.SizeReport) { v.Channel = fund.Exchange },
		func(v *fund.SizeReport) { v.Covers = []fund.ShareID{"a", "b"} },
		func(v *fund.SizeReport) { v.Covers = []fund.ShareID{"a", "a"} },
		func(v *fund.SizeReport) { v.Share = "a"; v.Covers = nil },
	} {
		bad := last
		change(&bad)
		if r, err := fund.CompareSize(first, bad, at); !errors.Is(err, fund.ErrSizeScope) || len(r.Records) != 0 {
			t.Fatal(r, err)
		}
	}
}

func TestSizeSingleShareAndGaps(t *testing.T) {
	first, last, at := sizeReports(t)
	first.Covers, last.Covers = nil, nil
	first.Share, last.Share = "a", "a"
	bad := last
	bad.Share = "c"
	if _, err := fund.CompareSize(first, bad, at); !errors.Is(err, fund.ErrSizeScope) {
		t.Fatal(err)
	}
	bad = last
	bad.Shares.Unit = model.UnitShare
	r, err := fund.CompareSize(first, bad, at)
	if !errors.Is(err, model.ErrUnitMismatch) || !errors.Is(err, model.ErrPartial) || len(r.Records) != 1 || r.Records[0].Value.Assets.Sign() != 0 || r.Records[0].Value.Shares != nil {
		t.Fatal(r, err)
	}
	bad = last
	bad.Assets.Currency = "USD"
	r, err = fund.CompareSize(first, bad, at)
	if !errors.Is(err, model.ErrInvalidCurrency) || len(r.Records) != 1 || r.Records[0].Value.Assets != nil {
		t.Fatal(r, err)
	}
	last.Assets.Number, last.Assets.Missing = nil, model.MissingEmpty
	r, err = fund.CompareSize(first, last, at)
	if !errors.Is(err, fund.ErrMissingSize) || len(r.Records) != 1 || r.Records[0].Value.Shares.Sign() >= 0 || r.Records[0].Value.Currency != "" {
		t.Fatal(r, err)
	}
	last.Shares.Number, last.Shares.Missing = nil, model.MissingEmpty
	r, err = fund.CompareSize(first, last, at)
	if !errors.Is(err, fund.ErrMissingSize) || !errors.Is(err, model.ErrNotCovered) || len(r.Records) != 0 || r.Completeness != model.NotCovered {
		t.Fatal(err, r)
	}
	last.Published = model.Publication{Day: "2025-06-29", Zone: "America/Los_Angeles"}
	if _, err = fund.CompareSize(first, last, at); !errors.Is(err, model.ErrTimeUncertain) {
		t.Fatal(err)
	}

}

func TestSizeGapCannotHideInvalidCounterpart(t *testing.T) {
	for _, tc := range []struct {
		unit  model.Unit
		value string
		want  error
	}{
		{model.UnitShare, "100", model.ErrUnitMismatch},
		{model.UnitFundShare, "-1", model.ErrInvalidValue},
	} {
		for _, earlyMissing := range []bool{true, false} {
			first, last, at := sizeReports(t)
			missing, bad := &first, &last
			if !earlyMissing {
				missing, bad = bad, missing
			}
			missing.Shares.Number, missing.Shares.Missing = nil, model.MissingEmpty
			missing.Assets.Number, missing.Assets.Missing = nil, model.MissingEmpty
			bad.Shares.Unit, bad.Shares.Number = tc.unit, navNum(tc.value)
			got, err := fund.CompareSize(first, last, at)
			if !errors.Is(err, tc.want) || !errors.Is(err, fund.ErrMissingSize) || got.Completeness != model.Failed {
				t.Errorf("earlyMissing=%t want %v, got %v %v", earlyMissing, tc.want, got.Completeness, err)
			}
		}
	}
}
