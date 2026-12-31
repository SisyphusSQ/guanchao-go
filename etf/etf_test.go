package etf_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/etf"
	"github.com/SisyphusSQ/guanchao-go/v2/fund"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

const (
	day   model.Date = "2025-06-09"
	prior model.Date = "2025-06-06"
)

func at(s string) *model.Instant {
	t, err := model.ParseInstant(s)
	if err != nil {
		panic(err)
	}
	return &t
}
func value(v string, unit model.Unit, currency model.Currency) *model.Value {
	x, err := model.ParseValue(v, unit, currency)
	if err != nil {
		panic(err)
	}
	return &x
}
func price(v string) *model.Value      { return value(v, model.UnitCurrency, "CNY") }
func publi(s string) model.Publication { return model.Publication{At: at(s)} }
func directory(t *testing.T, l etf.Listing) *fund.Directory {
	t.Helper()
	d, err := fund.NewDirectory("demo-directory", []fund.Snapshot{{
		Market: "CN", Dates: model.DateRange{Start: prior, End: day}, Complete: true, Published: publi("2025-05-03T14:00:00Z"),
		Entries: []fund.Entry{{Product: fund.Product{ID: l.Key.Product, Categories: []fund.Category{fund.ETF}},
			Shares: []fund.Share{{ID: l.Key.Share, Class: fund.SingleClass, Currency: "CNY", Routes: []fund.Route{{Channel: fund.Exchange, Venue: l.Instrument.Venue, Code: l.Instrument.Code}}}}}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	return d
}
func book(t *testing.T, d *fund.Directory, data etf.Data) *etf.Book {
	t.Helper()
	b, err := etf.New("demo-book", d, data)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
func nav(t *testing.T, d *fund.Directory, k fund.ShareKey, unit string) *fund.NAV {
	t.Helper()
	n, err := fund.NewNAV("demo-nav", d, []fund.NAVRecord{
		{Key: k, Day: prior, Currency: "CNY", Published: publi("2025-06-06T15:30:00+08:00"), Version: "nav1", Values: &fund.NetValues{Unit: price("0.90").Number}},
		{Key: k, Day: day, Currency: "CNY", Published: publi("2025-06-09T19:30:00+08:00"), Version: "nav2", Values: &fund.NetValues{Unit: price(unit).Number}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func fixture(t *testing.T, venue model.Venue) (*fund.Directory, etf.Data, etf.PremiumQuery) {
	t.Helper()
	l := etf.Listing{Key: fund.ShareKey{Market: "CN", Product: "demo", Share: "local"}, Instrument: model.InstrumentID{Market: "CN", Venue: venue, Asset: model.AssetETF, Code: "000042"}}
	d := directory(t, l)
	final := etf.QuoteInput{Kind: etf.Daily, Status: stock.Final, Basis: stock.Unadjusted,
		Stamp: etf.Stamp{Listing: l, Day: day, Version: "bar", Source: "bars", Published: publi("2025-06-09T15:15:00+08:00")},
		Price: *value("105", model.UnitCent, "CNY"), Open: price("1.01"), Low: price("1.00"), High: price("1.06"),
		Volume: value("12", model.UnitLot, ""), Amount: price("1224.00"), Lot: &model.QuantitySpec{Per: model.UnitLot, Unit: model.UnitFundShare, Multiplier: model.DecimalFromInt(100)}}
	spot := etf.QuoteInput{Kind: etf.Snapshot, Basis: stock.Unadjusted, Price: *price("1.98"),
		Stamp: etf.Stamp{Listing: l, Day: day, At: at("2025-06-09T09:30:06+08:00"), Version: "spot", Source: "trades", Published: publi("2025-06-09T01:30:07Z")}}
	ref := etf.ReferenceInput{Value: *price("2"), Stamp: etf.Stamp{Listing: l, Day: day, Version: "ref", Source: "iopv", At: at("2025-06-08T21:30:05-04:00"), Published: publi("2025-06-09T01:30:06Z")}}
	units := etf.ShareInput{Quantity: *value("12.3456", model.UnitTenThousandFundShares, ""), Frequency: "daily",
		Stamp: etf.Stamp{Listing: l, Day: day, Source: "issuer", Version: "units", LatestOnly: true, Published: publi("2025-06-09T16:00:00+08:00")}}
	q := etf.PremiumQuery{Listing: l, Basis: etf.CloseToNAV, PriceDay: day, ReferenceDay: day, NAV: nav(t, d, l.Key, "1"), AsOf: at("2025-06-09T19:30:00+08:00").Time()}
	return d, etf.Data{Quotes: []etf.QuoteInput{final, spot}, Shares: []etf.ShareInput{units}, References: []etf.ReferenceInput{ref}}, q
}

func TestCloseAndShares(t *testing.T) {
	ctx := context.Background()
	for _, venue := range []model.Venue{model.VenueXSHG, model.VenueXSHE} {
		d, data, q := fixture(t, venue)
		data.Quotes = append(data.Quotes, data.Quotes[0])
		b := book(t, d, data)
		*data.Quotes[0].Price.Number = model.DecimalFromInt(0)
		*data.Shares[0].Quantity.Number = model.DecimalFromInt(0)
		r, err := b.Premium(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		v := r.Records[0].Value
		if v.Ratio.String() != "0.050000000000" || v.NAVSource != "demo-nav" || v.Quote.Price.Source.Number.String() != "105" || v.Quote.Volume.Normalized.Number.String() != "1200" ||
			v.Quote.Volume.Normalized.Unit != model.UnitFundShare || v.Quote.Amount.Normalized.Number.String() != "1224.00" {
			t.Fatal("价格与数量口径")
		}
		*v.Quote.Price.Normalized.Number = model.DecimalFromInt(0)
		query := etf.Query{Listing: q.Listing, Days: []model.Date{prior, day}, AsOf: q.AsOf}
		s, err := b.Shares(ctx, query)
		if !errors.Is(err, model.ErrPartial) || !errors.Is(err, etf.OnlyLatest) || len(s.Records) != 1 || s.Records[0].Value.Quantity.Normalized.Number.String() != "123456" || !s.Records[0].Value.LatestOnly {
			t.Fatal(err)
		}
		query.Days = query.Days[:1]
		s, err = b.Shares(ctx, query)
		if !errors.Is(err, model.ErrNotCovered) || !errors.Is(err, etf.OnlyLatest) || s.Completeness != model.NotCovered {
			t.Fatal(err)
		}
		query.Days = []model.Date{day}
		quote, err := b.Quote(ctx, etf.QuoteQuery{Query: query, Kind: etf.Daily})
		if err != nil || quote.Records[0].Value.Price.Normalized.Number.String() != "1.05" {
			t.Fatal("外部修改影响原价", err)
		}
	}
}

func TestFormalAlignment(t *testing.T) {
	ctx := context.Background()
	d, data, q := fixture(t, "XSHE")
	b := book(t, d, data)
	check := func(query etf.PremiumQuery, target error) etf.Premium {
		t.Helper()
		r, err := b.Premium(ctx, query)
		if !errors.Is(err, target) || !errors.Is(err, model.ErrPartial) || len(r.Records) != 1 || r.Records[0].Value.Ratio != nil {
			t.Fatalf("%v: %v", target, err)
		}
		return r.Records[0].Value
	}
	early := q
	early.AsOf = q.AsOf.Add(-time.Second)
	if v := check(early, fund.NotPublished); v.NAV != nil || v.Quote == nil {
		t.Fatal("提前披露正式净值")
	}
	wrong := q
	wrong.ReferenceDay = prior
	if v := check(wrong, etf.DifferentDay); v.NAV.Day != prior || v.Quote.Day != day {
		t.Fatal("错日丢失证据")
	}
	zero := q
	zero.NAV = nav(t, d, q.Key, "0")
	if v := check(zero, etf.InvalidReference); v.NAV.Values.Unit.Sign() != 0 {
		t.Fatal("零分母未保留")
	}
	wrong.NAV = nav(t, directory(t, q.Listing), q.Key, "1")
	if _, err := b.Premium(ctx, wrong); !errors.Is(err, etf.WrongListing) {
		t.Fatal("混用本地目录", err)
	}
	data.Quotes[0].Status = stock.Provisional
	b = book(t, d, data)
	check(q, etf.Unfinished)
	data.Quotes[0].Status = stock.Final
	data.Quotes[0].Open = nil
	b = book(t, d, data)
	if _, err := b.Quote(ctx, etf.QuoteQuery{Query: etf.Query{Listing: q.Listing, Days: []model.Date{day}, AsOf: q.AsOf}, Kind: etf.Daily}); !errors.Is(err, etf.PartialBar) {
		t.Fatal("缺列未提示", err)
	}
	if _, err := b.Premium(ctx, q); err != nil {
		t.Fatal("独立收盘可核对", err)
	}
}

func intraday(q etf.PremiumQuery) etf.PremiumQuery {
	q.Basis = etf.PriceToIOPV
	q.NAV = nil
	q.FreshSince = at("2025-06-09T09:30:03+08:00").Time()
	q.AsOf = at("2025-06-09T09:30:08+08:00").Time()
	return q
}

func TestIOPVAlignment(t *testing.T) {
	d, data, q := fixture(t, "XSHG")
	ctx := context.Background()
	q = intraday(q)
	old := data.Quotes[1]
	old.At = at("2025-06-09T09:30:01+08:00")
	old.Published = publi("2025-06-09T09:30:08+08:00")
	old.Price = *price("2.5")
	data.Quotes = append(data.Quotes, old)
	b := book(t, d, data)
	r, err := b.Premium(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	v := r.Records[0].Value
	if v.Ratio.String() != "-0.010000000000" || v.IOPV.At.String() != "2025-06-08T21:30:05-04:00" || v.Quote.Version != "spot" || v.NAV != nil {
		t.Fatal("观察时点或时区")
	}
	late := q
	late.FreshSince = at("2025-06-09T09:30:06+08:00").Time()
	r, err = b.Premium(ctx, late)
	if !errors.Is(err, etf.Stale) || r.Records[0].Value.IOPV == nil || r.Records[0].Value.Ratio != nil {
		t.Fatal("过期 IOPV", err)
	}
	for _, tc := range []struct {
		edit   func(*etf.ReferenceInput)
		target error
	}{
		{func(x *etf.ReferenceInput) { x.Value = *price("0") }, etf.InvalidReference},
		{func(x *etf.ReferenceInput) { x.Value = *value("2", model.UnitCurrency, "USD") }, etf.DifferentCurrency},
		{func(x *etf.ReferenceInput) {
			x.At = at("2025-06-09T01:30:07Z")
			x.Published = publi("2025-06-09T01:30:08Z")
		}, etf.Stale},
		{func(x *etf.ReferenceInput) { x.Published = publi("2025-06-09T01:30:10Z") }, etf.Unpublished},
	} {
		_, data, _ := fixture(t, "XSHG")
		tc.edit(&data.References[0])
		r, err = book(t, d, data).Premium(ctx, q)
		if !errors.Is(err, tc.target) || r.Records[0].Value.Ratio != nil {
			t.Fatal(tc.target, err)
		}
	}
}

func TestValidation(t *testing.T) {
	for _, tc := range []struct {
		edit   func(*etf.Data)
		target error
	}{
		{func(data *etf.Data) { data.Quotes[0].Basis = stock.Adjusted }, stock.ErrPriceBasis},
		{func(data *etf.Data) { data.Shares[0].Quantity.Unit = model.UnitShare }, model.ErrUnitMismatch},
		{func(data *etf.Data) { data.Quotes[0].Lot = nil }, model.ErrMissingMultiplier},
		{func(data *etf.Data) { data.Quotes[1].At = at("2025-06-08T12:00:00Z") }, model.ErrData},
		{func(data *etf.Data) { data.Quotes[0].Published = publi("2025-06-08T12:00:00Z") }, model.ErrData},
		{func(data *etf.Data) {
			other := data.Shares[0]
			other.Day = prior
			data.Shares = append(data.Shares, other)
		}, model.ErrVersionConflict},
	} {
		d, data, _ := fixture(t, "XSHG")
		tc.edit(&data)
		if _, err := etf.New("demo", d, data); !errors.Is(err, tc.target) {
			t.Fatal(tc.target, err)
		}
	}
	d, data, q := fixture(t, "XSHG")
	conflict := data.Quotes[0]
	conflict.Price = *price("1.03")
	data.Quotes = append(data.Quotes, conflict)
	if _, err := book(t, d, data).Premium(context.Background(), q); !errors.Is(err, model.ErrVersionConflict) {
		t.Fatal(err)
	}
	q.Instrument.Code = "other"
	if _, err := book(t, d, data).Premium(context.Background(), q); !errors.Is(err, etf.WrongListing) {
		t.Fatal(err)
	}
}

func TestClient(t *testing.T) {
	ctx := context.Background()
	d, data, q := fixture(t, "XSHG")
	b := book(t, d, data)
	c := guanchao.NewClient()
	for _, register := range []func(*guanchao.Client) error{b.RegisterQuote, b.RegisterShares, b.RegisterPremium} {
		if err := register(c); err != nil {
			t.Fatal(err)
		}
	}
	sel := guanchao.Selection{Source: "demo-book", Method: model.MethodCustom}
	lookup := etf.Query{Listing: q.Listing, Days: []model.Date{day}, AsOf: q.AsOf}
	r, err := guanchao.Query(ctx, c, etf.QuoteEndpoint(), sel, etf.QuoteQuery{Query: lookup, Kind: etf.Snapshot})
	if err != nil || r.Records[0].Value.Price.Source.Number.String() != "1.98" {
		t.Fatal(err)
	}
	lookup.Days = []model.Date{prior}
	if _, err := guanchao.Query(ctx, c, etf.SharesEndpoint(), sel, lookup); !errors.Is(err, etf.OnlyLatest) {
		t.Fatal(err)
	}
	sel.Method = model.MethodCompute
	for _, req := range []etf.PremiumQuery{q, intraday(q)} {
		p, err := guanchao.Query(ctx, c, etf.PremiumEndpoint(), sel, req)
		if err != nil || p.Meta.Origin != model.OriginDerived || p.Records[0].Value.Ratio == nil {
			t.Fatal(err)
		}
	}
}

func TestOvernightAndLatestOnly(t *testing.T) {
	d, data, q := fixture(t, "XSHE")
	q = intraday(q)
	q.AsOf = at("2025-06-09T16:01:00Z").Time()
	r, err := book(t, d, data).Premium(context.Background(), q)
	if !errors.Is(err, etf.Stale) || r.Completeness != model.Partial || r.Records[0].Value.Quote == nil || r.Records[0].Value.IOPV == nil || r.Records[0].Value.Ratio != nil {
		t.Fatal("隔日时点应保留原始两侧并标为过期", err)
	}
	data.Quotes[1].LatestOnly = true
	old := data.Quotes[1]
	old.At = at("2025-06-09T09:28:00+08:00")
	data.Quotes = append(data.Quotes, old)
	if _, err := etf.New("test", d, data); !errors.Is(err, model.ErrVersionConflict) {
		t.Fatal("仅最新报价不能伪造盘中序列", err)
	}
}
