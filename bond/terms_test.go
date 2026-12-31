package bond_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/bond"
	m "github.com/SisyphusSQ/guanchao-go/v2/model"
)

func number(s string) m.Decimal {
	v, err := m.ParseDecimal(s)
	if err != nil {
		panic(err)
	}
	return v
}
func amount(s string) *m.Decimal { v := number(s); return &v }
func asOf(s string) time.Time {
	v, err := time.Parse(time.RFC3339, s+"T12:00:00+08:00")
	if err != nil {
		panic(err)
	}
	return v
}
func release(d m.Date) m.Publication { return m.Publication{Day: d, Zone: "Asia/Shanghai"} }

func terms(v m.Venue) bond.Terms {
	return bond.Terms{
		Key:     bond.Key{ID: m.InstrumentID{Market: "CN", Venue: v, Code: "0001", Asset: m.AssetBond}, Issue: "a"},
		Edition: bond.Edition{Effective: "2024-02-27", Published: release("2024-02-26"), Version: "1", Reference: "sample-1"},
		Issuer:  "示例发行人", Name: "合成债", Currency: "CNY", Zone: "Asia/Shanghai", Face: number("100"), Months: 12,
		Interest: bond.Fixed, AnnualRate: &m.Value{Unit: m.UnitPercent, Number: amount("3.20")}, Frequency: "半年", AccrualStart: "2024-02-28",
		Listed: "2024-03-01", LastTrade: "2025-02-26", Maturity: "2025-02-28", ScheduleComplete: true,
		Schedule: []bond.Payment{
			{ID: "p", Kind: bond.Principal, Due: "2025-02-28", State: bond.Planned},
			{ID: "i2", Kind: bond.Coupon, Due: "2025-02-28", State: bond.Planned},
			{ID: "i1", Kind: bond.Coupon, Due: "2024-08-28", Adjusted: "2024-08-29", State: bond.Planned, PerFace: number("100"), Amount: amount("1.60")},
		},
	}
}

func newBook(t *testing.T, rows ...bond.Terms) *bond.Book {
	t.Helper()
	b, err := bond.NewBook("private-bonds", rows)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestTermsBoundaries(t *testing.T) {
	ctx := context.Background()
	a := terms(m.VenueXSHG)
	b := newBook(t, a)
	*a.Schedule[2].Amount = number("99")
	*a.AnnualRate.Number = number("0")
	for _, tc := range []struct {
		d     m.Date
		ls    bond.Listing
		phase bond.Phase
		days  int
	}{
		{"2024-02-27", bond.BeforeListing, bond.BeforeAccrual, 367},
		{"2024-02-28", bond.BeforeListing, bond.Accruing, 366},
		{"2024-03-01", bond.InListing, bond.Accruing, 364},
		{"2025-02-26", bond.InListing, bond.Accruing, 2},
		{"2025-02-27", bond.Stopped, bond.Accruing, 1},
		{"2025-02-28", bond.Stopped, bond.AtMaturity, 0},
		{"2025-03-01", bond.Stopped, bond.PastMaturity, -1},
	} {
		s, err := b.Resolve(ctx, a.Key, tc.d, asOf("2025-03-02"))
		if err != nil || s.Listing != tc.ls || s.Phase != tc.phase || s.RemainingDays == nil || *s.RemainingDays != tc.days || s.Redemption != "" {
			t.Fatalf("%s: %+v %v", tc.d, s, err)
		}
		if s.Schedule[2].Amount.String() != "1.60" || s.AnnualRate.Number.String() != "3.20" {
			t.Fatal("mutated")
		}
		s.Schedule[2].Amount = nil
		*s.AnnualRate.Number = number("1")
	}
}

func TestPaymentEvents(t *testing.T) {
	a := terms(m.VenueXSHE)
	updated := terms(m.VenueXSHE)
	updated.Edition = bond.Edition{Effective: "2024-08-30", Published: release("2024-08-31"), Version: "new", Reference: "receipt"}
	updated.Schedule[2].PaidOn = "2024-08-30"
	updated.Schedule[2].State = bond.Paid
	updated.Schedule = append(updated.Schedule, bond.Payment{ID: "partial", Kind: bond.Principal, State: bond.Paid, PaidOn: "2024-08-30", Notes: "部分提前兑付"})
	updated.Redemption = bond.PartlyRepaid
	b := newBook(t, updated, a)
	ctx := context.Background()
	s, err := b.Resolve(ctx, a.Key, "2024-08-30", asOf("2024-08-30"))
	if err != nil || s.Version != "1" {
		t.Fatal("early update", err)
	}
	if _, err = b.Resolve(ctx, a.Key, "2024-08-30", asOf("2024-08-31")); !errors.Is(err, m.ErrTimeUncertain) {
		t.Fatal(err)
	}
	s, err = b.Resolve(ctx, a.Key, "2024-09-01", asOf("2024-09-01"))
	if err != nil || s.Redemption != bond.PartlyRepaid || s.Version != "new" {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		by  bond.PaymentDate
		d   m.Date
		n   int
		gap bool
	}{
		{bond.ContractDate, "2024-08-28", 1, true},
		{bond.AdjustedDate, "2024-08-29", 1, true},
		{bond.ActualDate, "2024-08-29", 0, false},
		{bond.ActualDate, "2024-08-30", 2, false},
		{bond.ContractDate, "2025-02-28", 2, true},
	} {
		rows, err := s.Payments(bond.PaymentFilter{By: tc.by, Dates: m.DateRange{Start: tc.d, End: tc.d}})
		if len(rows) != tc.n || tc.gap != errors.Is(err, bond.ErrScheduleIncomplete) || !tc.gap && err != nil {
			t.Fatalf("%s: %v %v", tc.by, rows, err)
		}
	}
	settled := terms(m.VenueXSHE)
	settled.Edition = bond.Edition{Effective: "2025-03-03", Published: release("2025-03-04"), Version: "final", Reference: "redemption"}
	settled.Redemption, settled.RedeemedOn, settled.Delisted = bond.Repaid, "2025-03-03", "2025-03-03"
	settled.Schedule = nil
	settled.ScheduleComplete = false
	s, err = newBook(t, settled).Resolve(ctx, settled.Key, "2025-03-03", asOf("2025-03-05"))
	if err != nil || s.Listing != bond.Delisted || s.Phase != bond.Redeemed {
		t.Fatal(err, s)
	}
}

func TestRecoveryAndFilter(t *testing.T) {
	ctx := context.Background()
	x := terms(m.VenueXSHG)
	y := terms(m.VenueXSHE)
	y.Maturity = ""
	y.Schedule = nil
	y.ScheduleComplete = false
	y.Interest = bond.OtherInterest
	y.Notes = "附条件，未给计息日数"
	revised := terms(m.VenueXSHG)
	rev := release("2024-04-05")
	revised.Edition = bond.Edition{Effective: "2024-04-01", Published: release("2024-03-30"), Revised: &rev, Version: "r", Reference: "revision"}
	b := newBook(t, x, y, revised)
	c := gc.NewClient()
	if err := b.Register(c); err != nil {
		t.Fatal(err)
	}
	call := func(q bond.Query) (m.Result[bond.Snapshot], error) {
		return gc.Query(ctx, c, bond.TermsEndpoint(), gc.Selection{Source: "private-bonds", Method: m.MethodCustom}, q)
	}
	q := bond.Query{Market: "CN", Date: "2024-04-01", AsOf: asOf("2024-04-02")}
	r, err := call(q)
	if !errors.Is(err, bond.ErrHistory) || r.Completeness != m.Partial || len(r.Records) != 1 || r.Records[0].Value.Notes != y.Notes || r.Records[0].Value.RemainingDays != nil {
		t.Fatalf("%+v %v", r, err)
	}
	if _, err = json.Marshal(r); err != nil {
		t.Fatal(err)
	}
	q.AsOf = asOf("2024-04-06")
	q.Payment = &bond.PaymentFilter{Kind: bond.Coupon, By: bond.ContractDate, Dates: m.DateRange{Start: "2024-08-28", End: "2024-08-28"}}
	r, err = call(q)
	if !errors.Is(err, bond.ErrScheduleIncomplete) || len(r.Records) != 1 || r.Records[0].Value.Version != "r" {
		t.Fatal(err, r)
	}
	q.Venue, q.Code, q.Interest, q.Months, q.Frequency = m.VenueXSHG, "0001", bond.Fixed, 12, "半年"
	q.Maturities = &m.DateRange{Start: "2025-02-28", End: "2025-02-28"}
	r, err = call(q)
	if err != nil || len(r.Records) != 1 || r.Records[0].Value.Key != x.Key {
		t.Fatal(err, r)
	}
	q.Months = 24
	if r, err = call(q); err != nil || !r.Empty() {
		t.Fatal(err, r)
	}
	q.Venue = ""
	if _, err = call(q); !errors.Is(err, m.ErrInvalidRequest) {
		t.Fatal(err)
	}
	q.Venue, q.Code = m.VenueXSHE, "404"
	if r, err = call(q); !errors.Is(err, m.ErrNotCovered) || r.Completeness != m.NotCovered {
		t.Fatal(err, r)
	}
}

func TestBadEvidence(t *testing.T) {
	for _, mutate := range []func(*bond.Terms){
		func(s *bond.Terms) { s.Schedule[2].State = bond.Paid; s.Schedule[2].PaidOn = "2024-08-30" },
		func(s *bond.Terms) { s.Schedule[2].PerFace = m.Decimal{} },
		func(s *bond.Terms) { s.Schedule[2].ID = "p" },
		func(s *bond.Terms) { s.AnnualRate.Unit = m.UnitCurrency },
		func(s *bond.Terms) { s.Maturity = "2023-01-01" },
		func(s *bond.Terms) { s.ID.Market = "HK" },
	} {
		row := terms(m.VenueCIBM)
		mutate(&row)
		if _, err := bond.NewBook("sample", []bond.Terms{row}); !errors.Is(err, m.ErrData) {
			t.Fatal(err)
		}
	}
}

func TestSamePriceBasis(t *testing.T) {
	b := bond.Basis{Key: terms(m.VenueCIBM).Key, Date: "2024-08-06", Settlement: "2024-08-07", Currency: "CNY", Face: number("100"), Convention: "sample/ACT-365"}
	clean := bond.Price{Kind: bond.Clean, Basis: b, Value: amount("98.75")}
	dirty := bond.Price{Kind: bond.Dirty, Basis: b, Value: amount("100.015")}
	ai := bond.Price{Kind: bond.Accrued, Basis: b, Value: amount("1.2650")}
	ai.Basis.Face = number("100.00")
	r, err := bond.CheckPrices(clean, dirty, ai)
	if err != nil || r.Difference.Sign() != 0 || r.Expected.Cmp(*dirty.Value) != 0 {
		t.Fatal(r, err)
	}
	*dirty.Value = number("100.010")
	if r.Dirty.Value.String() != "100.015" {
		t.Fatal("reference escaped")
	}
	r, err = bond.CheckPrices(clean, dirty, ai)
	if err != nil || r.Difference.Cmp(number("-0.005")) != 0 {
		t.Fatal(r, err)
	}
	for _, change := range []func(*bond.Basis){
		func(b *bond.Basis) { b.Date = "2024-08-05" }, func(b *bond.Basis) { b.Settlement = "2024-08-08" },
		func(b *bond.Basis) { b.Currency = "USD" }, func(b *bond.Basis) { b.Convention = "" }, func(b *bond.Basis) { b.Face = number("1000") },
		func(b *bond.Basis) { b.ID.Venue = m.VenueXSHE }, func(b *bond.Basis) { b.Issue = "b" },
	} {
		bad := ai
		change(&bad.Basis)
		if _, err = bond.CheckPrices(clean, dirty, bad); !errors.Is(err, bond.ErrPriceBasis) {
			t.Fatal(err)
		}
	}
	clean.Value = nil
	if _, err = bond.CheckPrices(clean, dirty, ai); !errors.Is(err, m.ErrNotCovered) {
		t.Fatal(err)
	}
}
