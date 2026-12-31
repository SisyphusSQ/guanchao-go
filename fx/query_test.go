package fx_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/fx"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func n(s string) *model.Decimal {
	x, err := model.ParseDecimal(s)
	if err != nil {
		panic(err)
	}
	return &x
}

func at(clock string) *model.Instant {
	i, err := model.ParseInstant("2025-06-03T" + clock + "+08:00")
	if err != nil {
		panic(err)
	}
	return &i
}

func fixing() fx.Quote {
	return fx.Quote{Key: fx.Key{Market: "CN", Kind: fx.CNYFixing, Channel: "sample", Date: "2025-06-03", Zone: "Asia/Shanghai", Pair: fx.Pair{Base: "JPY", Counter: "CNY"}}, Quantity: *n("100"), Prices: fx.Prices{Rate: n("5.0000")}, Published: model.Publication{At: at("09:20:00")}, Reference: "notice", Version: "one"}
}

func spot() fx.Quote {
	q := fixing()
	q.Key.Kind = fx.Spot
	q.Key.ValueDate = "2025-06-05"
	q.Observed = at("09:19:59")
	q.Prices = fx.Prices{Bid: n("4.0000"), Ask: n("5.0000")}
	return q
}

func read(t *testing.T, quotes ...fx.Quote) *fx.Book {
	t.Helper()
	data, err := json.Marshal(quotes)
	if err != nil {
		t.Fatal(err)
	}
	b, err := fx.Read("own", bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func reverse() *fx.Format {
	return &fx.Format{Pair: fx.Pair{Base: "CNY", Counter: "JPY"}, Quantity: *n("1"), Scale: 4}
}

func TestDirectionsAndEndpoints(t *testing.T) {
	ctx := context.Background()
	fix, tick := fixing(), spot()
	b := read(t, tick, fix)
	c := guanchao.NewClient()
	if err := b.RegisterQuotes(c); err != nil {
		t.Fatal(err)
	}
	if err := b.RegisterFixings(c); err != nil {
		t.Fatal(err)
	}
	sel := guanchao.Selection{Source: "own", Method: model.MethodFile}
	q := fx.Query{Key: fix.Key, AsOf: fix.Published.At.Time(), Display: &fx.Format{Pair: fix.Key.Pair, Quantity: *n("1"), Scale: 6}}
	r, err := guanchao.Query(ctx, c, fx.FixingEndpoint(), sel, q)
	if err != nil || len(r.Records) != 1 {
		t.Fatal(err, r)
	}
	v := r.Records[0].Value
	if !reflect.DeepEqual(v.Quote, fix) || v.Converted.Origin != model.OriginDerived || v.Converted.Rounded || v.Converted.Inverted || v.Converted.Prices.Rate.String() != "0.050000" {
		t.Fatal(v)
	}
	q.Display = reverse()
	r, err = b.Lookup(ctx, q)
	if err != nil || r.Records[0].Value.Converted.Prices.Rate.String() != "20.0000" {
		t.Fatal(err, r)
	}
	if _, err = guanchao.Query(ctx, c, fx.QuoteEndpoint(), sel, q); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal(err)
	}
	q.Key = tick.Key
	r, err = guanchao.Query(ctx, c, fx.QuoteEndpoint(), sel, q)
	if err != nil {
		t.Fatal(err)
	}
	v = r.Records[0].Value
	p := v.Converted.Prices
	if !v.Converted.Inverted || p.Bid.String() != "20.0000" || p.Ask.String() != "25.0000" || p.Rate != nil {
		t.Fatal(v)
	}
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var roundtrip fx.Observation
	if err := json.Unmarshal(data, &roundtrip); err != nil || !reflect.DeepEqual(v, roundtrip) {
		t.Fatal(roundtrip, err)
	}
	*v.Quote.Prices.Bid = *n("0")
	*v.Quote.Observed = model.Instant{}
	out, err := b.Lookup(ctx, q)
	if err != nil || !reflect.DeepEqual(out.Records[0].Value.Quote, tick) {
		t.Fatal(out, err)
	}
}

func TestSingleSideAndRounding(t *testing.T) {
	raw := spot()
	raw.Prices = fx.Prices{Ask: n("3.0000")}
	b := read(t, raw)
	q := fx.Query{Key: raw.Key, AsOf: raw.Published.At.Time().UTC(), Display: reverse()}
	out, err := b.Lookup(context.Background(), q)
	if !errors.Is(err, fx.ErrNoBid) || !errors.Is(err, model.ErrInexact) || out.Completeness != model.Partial || out.Records[0].Value.Converted != nil {
		t.Fatal(out, err)
	}
	q.Display.Rounding = model.RoundHalfEven
	out, err = b.Lookup(context.Background(), q)
	if !errors.Is(err, fx.ErrNoBid) || len(out.Failures) != 1 {
		t.Fatal(out, err)
	}
	shown := out.Records[0].Value.Converted
	if !shown.Rounded || shown.Prices.Bid.String() != "33.3333" || shown.Prices.Ask != nil {
		t.Fatal(shown)
	}
	q.Display.Pair = raw.Key.Pair
	q.Display.Scale = 0
	if out, err = b.Lookup(context.Background(), q); !errors.Is(err, model.ErrInexact) || out.Records[0].Value.Converted != nil {
		t.Fatal(out, err)
	}
}

func TestVisibilityAndSession(t *testing.T) {
	ctx := context.Background()
	a := spot()
	correct := a
	correct.Prices.Ask = n("5.0100")
	correct.Version = "revision"
	correct.Revised = &model.Publication{At: at("10:45:00")}
	next := a
	next.Version = "next"
	next.Observed = at("10:01:00")
	next.Published.At = at("10:01:01")
	b := read(t, correct, next, a)
	q := fx.Query{Key: a.Key, AsOf: a.Published.At.Time().Add(-time.Second)}
	if out, err := b.Lookup(ctx, q); !errors.Is(err, fx.ErrUnpublished) || len(out.Records) != 0 {
		t.Fatal(out, err)
	}
	for _, tc := range []struct{ clock, want string }{
		{"09:20:00", "one"}, {"10:01:00", "one"}, {"10:01:01", "next"}, {"10:45:00", "next"},
	} {
		q.AsOf = at(tc.clock).Time()
		out, err := b.Lookup(ctx, q)
		if err != nil || out.Records[0].Value.Quote.Version != tc.want {
			t.Fatal(tc, err, out)
		}
	}
	b = read(t, correct)
	if out, err := b.Lookup(ctx, q); err != nil || out.Records[0].Value.Quote.Version != "revision" {
		t.Fatal(out, err)
	}
	q.AsOf = q.AsOf.Add(-time.Second)
	if _, err := b.Lookup(ctx, q); !errors.Is(err, fx.ErrHistory) {
		t.Fatal(err)
	}
	for _, k := range []fx.Key{
		func() fx.Key { k := a.Key; k.Date = "2025-06-04"; return k }(),
		func() fx.Key { k := a.Key; k.ValueDate = ""; return k }(),
	} {
		q.Key = k
		if out, err := b.Lookup(ctx, q); !errors.Is(err, fx.ErrDate) || len(out.Records) != 0 {
			t.Fatal(out, err)
		}
	}
	dated := fixing()
	dated.Published = model.Publication{Day: dated.Key.Date, Zone: dated.Key.Zone}
	q.Key = dated.Key
	if _, err := read(t, dated).Lookup(ctx, q); !errors.Is(err, model.ErrTimeUncertain) {
		t.Fatal(err)
	}
}

func TestPublishedDayPrecedesObservation(t *testing.T) {
	q := spot()
	q.Observed = at("23:10:00")
	q.Published = model.Publication{Day: q.Key.Date, Zone: "Asia/Tokyo"}
	data, err := json.Marshal([]fx.Quote{q})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = fx.Read("mine", bytes.NewReader(data)); !errors.Is(err, model.ErrInvalidTime) {
		t.Fatal(err)
	}
}

func TestRejections(t *testing.T) {
	for _, tc := range []struct {
		fn   func(*fx.Quote)
		want error
	}{
		{func(q *fx.Quote) { q.Quantity = *n("0") }, fx.ErrQuantity},
		{func(q *fx.Quote) { q.Prices.Ask = n("0") }, fx.ErrPrice},
		{func(q *fx.Quote) { q.Prices.Bid = n("6") }, fx.ErrPrice},
		{func(q *fx.Quote) { q.Prices.Rate = n("1") }, fx.ErrPrice},
		{func(q *fx.Quote) { q.Key.Pair.Base = "ZZZ" }, model.ErrInvalidCurrency},
		{func(q *fx.Quote) { q.Key.Pair.Base = "XXX" }, model.ErrInvalidCurrency},
		{func(q *fx.Quote) { q.Key.Pair.Counter = "JPY" }, fx.ErrPair},
		{func(q *fx.Quote) { q.Key.Date = "2025-06-02" }, fx.ErrDate},
		{func(q *fx.Quote) { q.Observed = at("10:00:00") }, model.ErrInvalidTime},
	} {
		v := spot()
		tc.fn(&v)
		data, err := json.Marshal([]fx.Quote{v})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = fx.Read("mine", bytes.NewReader(data)); !errors.Is(err, tc.want) {
			t.Fatal(tc.want, err)
		}
	}
	if _, err := fx.Read("s19", strings.NewReader("[]")); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal(err)
	}
	if _, err := fx.Read("mine", strings.NewReader(`[{"Quantity":"1","quantity":"2"}]`)); !errors.Is(err, model.ErrParse) {
		t.Fatal(err)
	}
	v := fixing()
	q := fx.Query{Key: v.Key, AsOf: v.Published.At.Time(), Display: reverse()}
	q.Display.Pair.Base = "EUR"
	if _, err := read(t, v).Lookup(context.Background(), q); !errors.Is(err, fx.ErrPair) {
		t.Fatal(err)
	}
}

func TestRevisionOnlyUncertainFirstDay(t *testing.T) {
	f := fixing()
	f.Published = model.Publication{Day: f.Key.Date, Zone: f.Key.Zone}
	rev, err := model.ParseInstant("2025-06-04T10:00:00+08:00")
	if err != nil {
		t.Fatal(err)
	}
	f.Revised = &model.Publication{At: &rev}
	book := read(t, f)
	q := fx.Query{Key: f.Key, AsOf: at("15:00:00").Time()}
	if r, err := book.Lookup(t.Context(), q); !errors.Is(err, model.ErrTimeUncertain) || errors.Is(err, fx.ErrHistory) || len(r.Records) != 0 {
		t.Fatal("首发日内未能判断原版是否已经公布", err)
	}
	q.AsOf = rev.Time().Add(-time.Second)
	if r, err := book.Lookup(t.Context(), q); !errors.Is(err, fx.ErrHistory) || len(r.Records) != 0 {
		t.Fatal("确认已公布，但原版缺失", err)
	}
	q.AsOf = rev.Time()
	if r, err := book.Lookup(t.Context(), q); err != nil || len(r.Records) != 1 {
		t.Fatal("更正版本可见", err)
	}
}

func TestRevisionCannotPrecedeObservation(t *testing.T) {
	row := spot()
	row.Published = model.Publication{Day: row.Key.Date, Zone: row.Key.Zone}
	row.Revised = &model.Publication{At: at("09:19:58")}
	data, err := json.Marshal([]fx.Quote{row})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = fx.Read("own", bytes.NewReader(data)); !errors.Is(err, model.ErrInvalidTime) {
		t.Fatal("更正时间早于观测时间", err)
	}
}

func TestFXRevisionBeforeBusinessDay(t *testing.T) {
	row := fixing()
	row.Published = model.Publication{Day: row.Key.Date, Zone: "Asia/Tokyo"}
	early, err := model.ParseInstant("2025-06-02T23:59:59+08:00")
	if err != nil {
		t.Fatal(err)
	}
	row.Revised = &model.Publication{At: &early}
	data, err := json.Marshal([]fx.Quote{row})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fx.Read("own", bytes.NewReader(data)); !errors.Is(err, fx.ErrDate) {
		t.Fatal("更正早于业务日", err)
	}
	row.Revised = &model.Publication{At: at("09:30:00")}
	b := read(t, row)
	if r, err := b.Lookup(t.Context(), fx.Query{Key: row.Key, AsOf: row.Revised.At.Time()}); err != nil || len(r.Records) != 1 {
		t.Fatal("同日已确定的更正可见", err)
	}
}

func TestFXFileEnvironments(t *testing.T) {
	const env = guanchao.Server | guanchao.Scheduled
	fix, tick := fixing(), spot()
	tick.Key.Market = "JP"
	tick.Key.Zone = "Asia/Tokyo"
	tick.Prices.Bid = nil
	book := read(t, fix, tick)
	sel := guanchao.Selection{Source: "own", Method: model.MethodFile}
	qf := fx.Query{Key: fix.Key, AsOf: fix.Published.At.Time()}
	qt := fx.Query{Key: tick.Key, AsOf: tick.Published.At.Time(), Display: reverse()}
	client := guanchao.NewClient(guanchao.WithEnvironment(env))
	if err := book.RegisterFixings(client); err != nil {
		t.Fatal(err)
	}
	if err := book.RegisterQuotesFor(client, env); err != nil {
		t.Fatal(err)
	}
	if err := guanchao.Check(client, fx.FixingEndpoint(), sel, qf); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal("仅有买卖报价授权不能读取中间价", err)
	}
	r, err := guanchao.Query(t.Context(), client, fx.QuoteEndpoint(), sel, qt)
	if !errors.Is(err, fx.ErrNoBid) || r.Completeness != model.Partial || len(r.Records) != 1 {
		t.Fatal("保留已知的单边价", err)
	}
	if v := r.Records[0].Value; v.Converted.Prices.Bid.String() != "20.0000" || v.Converted.Prices.Ask != nil || v.Quote.Prices.Bid != nil {
		t.Fatal("反向时不能用中间价补缺失侧")
	}
	other := qt
	other.Key.Market = "CN"
	if err := guanchao.Check(client, fx.QuoteEndpoint(), sel, other); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal("中间价市场不扩大买卖报价覆盖", err)
	}
	client = guanchao.NewClient(guanchao.WithEnvironment(env))
	if err := book.RegisterQuotesFor(client, guanchao.Server); err != nil {
		t.Fatal(err)
	}
	if err := book.RegisterFixingsFor(client, env); err != nil {
		t.Fatal(err)
	}
	if err := guanchao.Check(client, fx.QuoteEndpoint(), sel, qt); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal("定时权限不得共用", err)
	}
	r, err = guanchao.Query(t.Context(), client, fx.FixingEndpoint(), sel, qf)
	if err != nil || len(r.Records) != 1 || !reflect.DeepEqual(r.Records[0].Value.Quote, fix) {
		t.Fatal("应读取中间价原数", err)
	}
	if err := read(t, fix).RegisterQuotesFor(guanchao.NewClient(), env); !errors.Is(err, model.ErrNotCovered) {
		t.Fatal(err)
	}
}
