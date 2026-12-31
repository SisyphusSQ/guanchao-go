package bond_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/bond"
	m "github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
)

func underlyingDirectory(t *testing.T) *security.Directory {
	t.Helper()
	scope := security.Scope{Market: "CN", Venue: m.VenueXSHG, Asset: m.AssetStock}
	id := m.InstrumentID{Market: "CN", Venue: m.VenueXSHG, Asset: m.AssetStock, Code: "DEMO"}
	d, err := security.NewDirectory("my-directory", []security.Snapshot{{Scope: scope, Dates: m.DateRange{Start: "2024-01-01", End: "2025-03-31"}, Published: release("2023-12-30"), Complete: true, Entries: []security.Entry{{ID: "stable", Instrument: id}}}}, scope)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func issue() bond.Convertible {
	row := terms(m.VenueXSHG)
	return bond.Convertible{Key: row.Key, Edition: bond.Edition{Effective: "2024-02-27", Published: release("2024-02-26"), Version: "base", Reference: "prospectus"}, Issued: "2024-02-27", IssueSize: amount("2000000"),
		Stock: &bond.Underlying{Market: "CN", Venue: m.VenueXSHG, ID: "stable"}, InitialPrice: amount("10.10"), Window: &m.DateRange{Start: "2024-08-27", End: "2025-02-28"}}
}

func event(kind bond.EventKind, id string, announced, effective m.Date) bond.TermEvent {
	return bond.TermEvent{Key: issue().Key, Kind: kind, Stage: bond.Confirmed, Case: id, Version: id, Reference: "sample-" + id, Announced: release(announced), Effective: effective}
}

func conversions(t *testing.T, dir *security.Directory, contract bond.Convertible, rows ...bond.TermEvent) *bond.Convertibles {
	t.Helper()
	a := terms(m.VenueXSHG)
	a.Delisted = "2025-03-03"
	b, err := bond.NewConvertibles(newBook(t, a), dir, []bond.Convertible{contract}, rows)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func cq(day m.Date, as string) bond.ConversionQuery {
	return bond.ConversionQuery{Key: issue().Key, Date: day, AsOf: asOf(as)}
}

func TestConversionTimeline(t *testing.T) {
	ctx := context.Background()
	stock := underlyingDirectory(t)
	pause := event(bond.ConversionPause, "paused", "2024-09-25", "2024-10-08")
	pause.Through = "2024-10-09"
	adjust := event(bond.AdjustPrice, "adj", "2024-09-26", "2024-10-10")
	adjust.Price, adjust.PriorPriceVersion = amount("9.90"), "base"
	fixed := adjust
	fixed.Price, fixed.Previous, fixed.Version, fixed.Announced = amount("9.89"), "adj", "adj2", release("2024-10-12")
	reset := event(bond.ResetPrice, "reset", "2024-10-14", "")
	reset.Stage, reset.Price = bond.Proposed, amount("8.00")
	halt := event(bond.TradingPause, "halt", "2025-02-17", "2025-02-18")
	halt.Through = "2025-02-19"
	initial := issue()
	b := conversions(t, stock, initial, fixed, reset, adjust, halt, pause)
	*fixed.Price = number("0")
	initial.Window.End = "2024-11-01"
	client := gc.NewClient()
	if err := b.Register(client); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		day       m.Date
		as, price string
		state     bond.ConversionState
		ls        bond.Listing
		halt      bool
		n         int
	}{
		{"2024-03-04", "2024-03-05", "10.10", bond.NotStarted, bond.InListing, false, 0},
		{"2024-10-10", "2024-09-24", "10.10", bond.InWindow, bond.InListing, false, 0},
		{"2024-10-09", "2024-10-09", "10.10", bond.Paused, bond.InListing, false, 2},
		{"2024-10-10", "2024-10-10", "9.90", bond.InWindow, bond.InListing, false, 2},
		{"2024-10-10", "2024-10-13", "9.89", bond.InWindow, bond.InListing, false, 3},
		{"2024-10-15", "2024-10-15", "9.89", bond.InWindow, bond.InListing, false, 4},
		{"2025-02-18", "2025-02-18", "9.89", bond.InWindow, bond.InListing, true, 5},
		{"2025-02-28", "2025-02-28", "9.89", bond.InWindow, bond.Stopped, false, 5},
		{"2025-03-03", "2025-03-04", "9.89", bond.Ended, bond.Delisted, false, 5},
	} {
		r, err := gc.Query(ctx, client, bond.ConversionEndpoint(), gc.Selection{Source: "private-bonds", Method: m.MethodCustom}, cq(tc.day, tc.as))
		if err != nil || len(r.Records) != 1 {
			t.Fatal(tc.day, err, r)
		}
		v := r.Records[0].Value
		if v.Price.String() != tc.price || v.State != tc.state || v.Bond.Listing != tc.ls || v.TradingPaused != tc.halt || len(v.Announcements) != tc.n || v.Stock.Instrument.Code != "DEMO" {
			t.Fatalf("%s at %s: %+v", tc.day, tc.as, v)
		}
		if _, err := json.Marshal(r); err != nil {
			t.Fatal(err)
		}
		*v.Price = number("100")
		if len(v.Announcements) > 1 {
			*v.Announcements[1].Price = number("0")
		}
	}
	if _, err := b.Lookup(ctx, cq("2024-10-11", "2024-10-12")); !errors.Is(err, m.ErrTimeUncertain) {
		t.Fatal(err)
	}
}

func TestDecisionsAndRatings(t *testing.T) {
	trig := event(bond.Call, "call", "2024-11-01", "")
	trig.Stage = bond.Triggered
	decision := trig
	decision.Version, decision.Previous, decision.Stage = "call2", "call", bond.Confirmed
	decision.Effective, decision.Announced = "2024-12-01", release("2024-11-04")
	cancel := decision
	cancel.Version, cancel.Previous, cancel.Stage = "call3", "call2", bond.Withdrawn
	cancel.Effective, cancel.Announced = "2024-11-10", release("2024-11-09")
	put := event(bond.Put, "put", "2024-10-10", "2024-11-11")
	put.Through = "2024-11-15"
	rating := event(bond.RatingChange, "initial", "2024-03-01", "2024-03-01")
	rating.Agency, rating.Grade = "A", "AA"
	update := event(bond.RatingChange, "new", "2024-11-01", "2024-11-11")
	update.Agency, update.Grade = "A", "A"
	other := event(bond.RatingChange, "other", "2024-03-02", "2024-03-02")
	other.Agency, other.Grade = "B", "AA+"
	b := conversions(t, underlyingDirectory(t), issue(), trig, decision, cancel, put, rating, update, other)
	for _, tc := range []struct {
		day   m.Date
		as    string
		call  bool
		grade string
	}{
		{"2024-11-11", "2024-11-03", false, "A"},
		{"2024-11-06", "2024-11-06", true, "AA"},
		{"2024-11-11", "2024-11-12", false, "A"},
	} {
		r, err := b.Lookup(context.Background(), cq(tc.day, tc.as))
		if err != nil {
			t.Fatal(err)
		}
		s := r.Records[0].Value
		var hasCall, hasPut bool
		for _, e := range s.Calendar {
			hasCall = hasCall || e.Kind == bond.Call
			hasPut = hasPut || e.Kind == bond.Put
		}
		if hasCall != tc.call || !hasPut || s.State != bond.InWindow || len(s.Ratings) != 2 || s.Ratings[0].Grade != tc.grade || s.Ratings[1].Grade != "AA+" {
			t.Fatal(tc, s)
		}
	}
}

func TestIncompleteConversion(t *testing.T) {
	ctx := context.Background()
	a := issue()
	a.Window = nil
	a.InitialPrice = amount("0")
	q := cq("2024-11-11", "2024-11-12")
	b := conversions(t, nil, a)
	r, err := b.Lookup(ctx, q)
	if !errors.Is(err, bond.ErrUnderlying) || !errors.Is(err, bond.ErrConversionPrice) || !errors.Is(err, bond.ErrWindow) || len(r.Records) != 1 || r.Completeness != m.Partial {
		t.Fatal(err, r)
	}
	e := event(bond.AdjustPrice, "one", "2024-03-10", "2024-09-13")
	e.Price = amount("10")
	other := event(bond.ResetPrice, "two", "2024-08-12", "2024-09-13")
	other.Price = amount("9")
	for _, events := range [][]bond.TermEvent{{e, other}, {other, e}} {
		b = conversions(t, nil, issue(), events...)
		r, err = b.Lookup(ctx, q)
		if !errors.Is(err, m.ErrVersionConflict) || len(r.Records) != 0 {
			t.Fatal(err, r)
		}
	}
	e.Previous = "absent"
	b = conversions(t, nil, issue(), e)
	if _, err := b.Lookup(ctx, q); !errors.Is(err, bond.ErrHistory) {
		t.Fatal(err)
	}
	e.Previous = ""
	e.PriorPriceVersion = "wrong"
	b = conversions(t, nil, issue(), e)
	if _, err := b.Lookup(ctx, q); !errors.Is(err, m.ErrVersionConflict) {
		t.Fatal(err)
	}
}

func TestExerciseResultIsNotSettlement(t *testing.T) {
	ctx := context.Background()
	v := event(bond.Put, "completed", "2024-09-12", "2024-09-11")
	n := int64(12)
	v.Exercise = &bond.ExerciseResult{Count: &n, Total: amount("1212"), Payable: "2024-09-18"}
	if _, err := bond.NewConvertibles(newBook(t, terms(m.VenueXSHG)), nil, []bond.Convertible{issue()}, []bond.TermEvent{v}); !errors.Is(err, m.ErrData) {
		t.Fatal(err)
	}
	v.Stage = bond.Implemented
	b := conversions(t, underlyingDirectory(t), issue(), v)
	n = 0
	r, err := b.Lookup(ctx, cq("2024-09-13", "2024-09-13"))
	if err != nil {
		t.Fatal(err)
	}
	s := r.Records[0].Value
	*s.Calendar[0].Exercise.Count = 4
	if *s.Announcements[0].Exercise.Count != 12 || s.Bond.Redemption != "" || s.State != bond.InWindow {
		t.Fatal(s)
	}
}
