package bond_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/bond"
	m "github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

func closes(day m.Date) (bond.ConvertibleQuote, bond.ShareQuote) {
	base := bond.Closing{Date: day, Zone: "Asia/Shanghai", State: bond.ReportedClose, Published: release(day), Version: "v1", Reference: "synthetic"}
	cb := bond.ConvertibleQuote{Key: issue().Key, Kind: bond.Dirty, Face: number("100"), Closing: base}
	cb.Price = &m.Value{Number: amount("110.00"), Currency: "CNY", Unit: m.UnitCurrency}
	share := bond.ShareQuote{ID: m.InstrumentID{Market: "CN", Venue: m.VenueXSHG, Asset: m.AssetStock, Code: "DEMO"}, Basis: stock.Unadjusted, Closing: base}
	share.Price = &m.Value{Number: amount("1010"), Currency: "CNY", Unit: m.UnitCent}
	return cb, share
}

func market(t *testing.T, c *bond.Convertibles, prices []bond.ConvertibleQuote, stocks ...bond.ShareQuote) *bond.ConvertibleMarket {
	t.Helper()
	mkt, err := bond.NewConvertibleMarket("own-close", c, prices, stocks)
	if err != nil {
		t.Fatal(err)
	}
	return mkt
}

func TestPremiumAroundAdjustment(t *testing.T) {
	ctx := context.Background()
	e := event(bond.AdjustPrice, "adj", "2024-09-26", "2024-10-10")
	e.Price = amount("9.09")
	c := conversions(t, underlyingDirectory(t), issue(), e)
	before, s1 := closes("2024-10-09")
	after, s2 := closes("2024-10-10")
	after.Face = number("50")
	after.Price.Number = amount("55.00")
	outOfWindow, s0 := closes("2024-08-26")
	mkt := market(t, c, []bond.ConvertibleQuote{after, before, outOfWindow}, s1, s2, s0)
	*after.Price.Number = number("0")
	*s1.Price.Number = number("0")
	client := gc.NewClient()
	if err := mkt.RegisterQuotes(client); err != nil {
		t.Fatal(err)
	}
	if err := mkt.RegisterPremium(client); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		date                  m.Date
		version, value, ratio string
		state                 bond.ConversionState
	}{
		{"2024-08-26", "base", "100", "0.1", bond.NotStarted},
		{"2024-10-09", "base", "100", "0.1", bond.InWindow},
		{"2024-10-10", "adj", "111.11111111", "-0.01", bond.InWindow},
	} {
		q := cq(tc.date, "2024-10-11")
		calc, err := gc.Query(ctx, client, bond.PremiumEndpoint(), gc.Selection{Source: "own-close", Method: m.MethodCompute}, q)
		if err != nil || len(calc.Records) != 1 {
			t.Fatal(err, calc)
		}
		p := calc.Records[0].Value
		if p.Terms.State != tc.state || p.Terms.PriceVersion != tc.version || p.BondPerFace.Cmp(number("110")) != 0 ||
			p.Value.Cmp(number(tc.value)) != 0 || p.Ratio.Cmp(number(tc.ratio)) != 0 || p.Share.Price.Number.String() != "1010" {
			t.Fatal(tc, p)
		}
		if _, err := json.Marshal(calc); err != nil {
			t.Fatal(err)
		}
		*p.Quote.Price.Number = number("1")
		raw, err := gc.Query(ctx, client, bond.ConvertibleQuoteEndpoint(), gc.Selection{Source: "own-close", Method: m.MethodCustom}, q)
		if err != nil || raw.Meta.Origin != m.OriginRaw || raw.Records[0].Value.Price.Number.Cmp(number("1")) == 0 {
			t.Fatal(err, raw)
		}
	}
}

func TestMissingInputs(t *testing.T) {
	ctx := context.Background()
	c := conversions(t, underlyingDirectory(t), issue())
	q := cq("2024-09-12", "2024-09-13")
	for _, tc := range []struct {
		name               string
		edit               func(*bond.ConvertibleQuote, *bond.ShareQuote)
		want               error
		hasPrice, hasValue bool
	}{
		{"bond halted", func(a *bond.ConvertibleQuote, _ *bond.ShareQuote) { a.State = bond.HaltedClose }, bond.ErrSuspended, false, true},
		{"stock halted", func(_ *bond.ConvertibleQuote, b *bond.ShareQuote) { b.State = bond.HaltedClose }, bond.ErrSuspended, true, false},
		{"stock yesterday", func(_ *bond.ConvertibleQuote, b *bond.ShareQuote) { b.Date = "2024-09-11" }, bond.ErrCloseMissing, true, false},
		{"other stock", func(_ *bond.ConvertibleQuote, b *bond.ShareQuote) { b.ID.Code = "ANOTHER" }, bond.ErrCloseMissing, true, false},
		{"missing bond", func(a *bond.ConvertibleQuote, _ *bond.ShareQuote) { a.State = bond.MissingClose; a.Price = nil }, bond.ErrCloseMissing, false, true},
		{"basis", func(a *bond.ConvertibleQuote, _ *bond.ShareQuote) { a.Kind = bond.Clean }, bond.ErrPriceBasis, false, true},
		{"adjusted", func(_ *bond.ConvertibleQuote, b *bond.ShareQuote) { b.Basis = stock.Adjusted }, stock.ErrPriceBasis, true, false},
		{"pending", func(a *bond.ConvertibleQuote, _ *bond.ShareQuote) { a.State = bond.PreliminaryClose }, bond.ErrClosePending, false, true},
		{"currency", func(_ *bond.ConvertibleQuote, b *bond.ShareQuote) { b.Price.Currency = "USD" }, m.ErrInvalidCurrency, true, false},
		{"zero", func(_ *bond.ConvertibleQuote, b *bond.ShareQuote) { b.Price.Number = amount("0") }, bond.ErrZeroValue, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cb, share := closes(q.Date)
			tc.edit(&cb, &share)
			mkt := market(t, c, []bond.ConvertibleQuote{cb}, share)
			r, err := mkt.Premium(ctx, q)
			if !errors.Is(err, tc.want) || !errors.Is(err, m.ErrPartial) || len(r.Records) != 1 {
				t.Fatal(err, r)
			}
			p := r.Records[0].Value
			if (p.Value != nil) != tc.hasValue || (p.BondPerFace != nil) != tc.hasPrice || p.Ratio != nil {
				t.Fatal(p)
			}
		})
	}
	cb, stockQuote := closes(q.Date)
	contract := issue()
	contract.InitialPrice = amount("0")
	mkt := market(t, conversions(t, underlyingDirectory(t), contract), []bond.ConvertibleQuote{cb}, stockQuote)
	r, err := mkt.Premium(ctx, q)
	if !errors.Is(err, bond.ErrConversionPrice) || r.Records[0].Value.Value != nil || r.Records[0].Value.Ratio != nil {
		t.Fatal(err, r)
	}
}

func TestClosingVersionsAndDaily(t *testing.T) {
	ctx := context.Background()
	c := conversions(t, underlyingDirectory(t), issue())
	a, s := closes("2024-09-12")
	close, err := s.Price.Convert(m.UnitCurrency, nil)
	if err != nil {
		t.Fatal(err)
	}
	bar := stock.DailyBar{ID: s.ID, Date: s.Date, Close: close, Status: stock.Final, Basis: stock.Unadjusted, Version: "series"}
	fromDaily, err := bond.ShareFromDaily(bar, bond.ReportedClose, s.Zone, s.Published, "", s.Reference)
	if err != nil || fromDaily.Price.Unit != m.UnitCent || fromDaily.Version != "series" {
		t.Fatal(err, fromDaily)
	}
	bar.Status = stock.Provisional
	if _, err := bond.ShareFromDaily(bar, bond.ReportedClose, s.Zone, s.Published, "", s.Reference); err == nil {
		t.Fatal("unconfirmed close")
	}
	b, _ := closes(a.Date)
	pub := release("2024-09-16")
	b.Revised, b.Version, b.Price.Number = &pub, "v2", amount("95")
	mkt := market(t, c, []bond.ConvertibleQuote{b, a}, fromDaily)
	for _, tc := range []struct {
		asOf    string
		want    error
		version string
	}{
		{"2024-09-12", m.ErrTimeUncertain, ""},
		{"2024-09-13", nil, "v1"},
		{"2024-09-16", m.ErrTimeUncertain, ""},
		{"2024-09-17", nil, "v2"},
	} {
		r, err := mkt.Quote(ctx, cq(a.Date, tc.asOf))
		if !errors.Is(err, tc.want) || tc.want == nil && r.Records[0].Value.Version != tc.version {
			t.Fatal(tc, r, err)
		}
	}
	if _, err := market(t, c, []bond.ConvertibleQuote{b}).Quote(ctx, cq(a.Date, "2024-09-14")); !errors.Is(err, bond.ErrHistory) {
		t.Fatal(err)
	}
	if _, err := mkt.Quote(ctx, cq("2024-09-11", "2024-09-17")); !errors.Is(err, m.ErrNotCovered) {
		t.Fatal(err)
	}
	b.Version = "v1"
	if _, err := market(t, c, []bond.ConvertibleQuote{b, a}).Premium(ctx, cq(a.Date, "2024-09-17")); !errors.Is(err, m.ErrVersionConflict) {
		t.Fatal(err)
	}
	a.Published = release("2024-09-11")
	if _, err := bond.NewConvertibleMarket("own-close", c, []bond.ConvertibleQuote{a}, nil); !errors.Is(err, m.ErrInvalidTime) {
		t.Fatal(err)
	}
}

func TestPremiumUsesUnroundedDenominator(t *testing.T) {
	a, s := closes("2024-11-05")
	a.Price.Number = amount("0.000000000002")
	s.Price.Number = amount("0.0000000001")
	initial := issue()
	initial.InitialPrice = amount("100")
	c := conversions(t, underlyingDirectory(t), initial)
	book := market(t, c, []bond.ConvertibleQuote{a}, s)
	out, err := book.Premium(context.Background(), cq(a.Date, "2024-11-06"))
	if err != nil {
		t.Fatal(err)
	}
	p := out.Records[0].Value
	if p.Value.Sign() != 0 || p.BondPerFace.Sign() != 0 || p.Ratio.Cmp(number("1")) != 0 {
		t.Fatal(p)
	}
}
