package rate_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/rate"
)

func exact(raw string) model.Publication {
	t, err := model.ParseInstant(raw + "+08:00")
	if err != nil {
		panic(err)
	}
	return model.Publication{At: &t}
}

func span(start, end model.Date) model.DateRange { return model.DateRange{Start: start, End: end} }

func series(p rate.Product, t rate.Tenor, quotes ...rate.Quote) rate.Series {
	return rate.Series{Definition: rate.Definition{
		Product: p, Tenor: t, Code: "demo", Edition: "v1", Valid: span("2024-01-01", "2024-12-31"), Basis: rate.AnnualOnly, Reference: "manual",
	}, Quotes: quotes}
}

func TestRegimes(t *testing.T) {
	for _, tc := range []struct {
		product   rate.Product
		date      model.Date
		frequency rate.Frequency
		clock     string
	}{
		{rate.LPR, "2019-08-19", rate.WorkingDay, ""},
		{rate.LPR, "2019-08-20", rate.Monthly, "09:30"},
		{rate.LPR, "2022-01-20", rate.Monthly, "09:15"},
		{rate.LPR, "2024-07-22", rate.Monthly, "09:00"},
		{rate.Shibor, "2014-07-31", rate.TradingDay, "11:30"},
		{rate.Shibor, "2014-08-01", rate.TradingDay, "09:30"},
		{rate.Shibor, "2017-01-03", rate.TradingDay, "11:00"},
	} {
		r, err := rate.Describe(tc.product, rate.OneYear, tc.date)
		if err != nil || r.Frequency != tc.frequency || r.Clock != tc.clock {
			t.Fatal(tc, r, err)
		}
	}
	if _, err := rate.Describe(rate.LPR, rate.FiveYearsPlus, "2019-08-19"); !errors.Is(err, rate.ErrTenor) {
		t.Fatal(err)
	}
	if _, err := rate.Describe(rate.FDR, rate.OneWeek, "2017-05-30"); !errors.Is(err, rate.ErrTenor) {
		t.Fatal(err)
	}
}

func quote(raw string, unit model.Unit) rate.Quote {
	return rate.Quote{Date: "2024-01-03", Published: exact("2024-01-03T11:31:02"), Version: "first", Reference: "report", Raw: raw, Unit: unit}
}

func TestProductAndPrecision(t *testing.T) {
	a := quote("1.3400%", model.UnitPercent)
	b := quote("134.25", model.UnitBasisPoint)
	c := quote("-0.0001", model.UnitRatio)
	book, err := rate.NewBook("mine", rate.Data{Series: []rate.Series{
		series(rate.FR, rate.OneWeek, a), series(rate.FDR, rate.OneWeek, b), series(rate.FR, rate.Overnight, c),
	}})
	if err != nil {
		t.Fatal(err)
	}
	client := guanchao.NewClient()
	if err := book.RegisterRepo(client); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(book.RegisterShibor(client), model.ErrNotCovered) {
		t.Fatal("no Shibor")
	}
	sel := guanchao.Selection{Source: "mine", Method: model.MethodCustom}
	q := rate.Query{Product: rate.FR, Tenors: []rate.Tenor{rate.OneWeek, rate.Overnight}, Dates: span(a.Date, a.Date), AsOf: a.Published.At.Time()}
	ctx := context.Background()
	out, err := guanchao.Query(ctx, client, rate.RepoEndpoint(), sel, q)
	if err != nil || len(out.Records) != 2 {
		t.Fatal(out, err)
	}
	first := out.Records[0].Value
	if first.Quote.Raw != a.Raw || first.Value.Number.Scale() != 4 || out.Records[1].Value.Value.Number.Sign() != -1 {
		t.Fatal(out)
	}
	bp, err := first.Value.Convert(model.UnitBasisPoint, nil)
	if err != nil || bp.Normalized.Number.Cmp(model.DecimalFromInt(134)) != 0 {
		t.Fatal(bp, err)
	}
	q.Product = rate.FDR
	out, err = guanchao.Query(ctx, client, rate.RepoEndpoint(), sel, q)
	if !errors.Is(err, rate.ErrTenor) || !errors.Is(err, model.ErrPartial) || len(out.Records) != 1 || out.Records[0].Value.Quote.Raw != b.Raw || out.Failures[0].Object != "FDR.ON" {
		t.Fatal(out, err)
	}
}

func TestSchedule(t *testing.T) {
	known := exact("2023-12-20T09:00:00")
	planned := exact("2024-01-04T11:00:00").At
	data := rate.Data{Series: []rate.Series{series(rate.Shibor, rate.OneMonth, quote("1.50", model.UnitPercent))},
		Days: []rate.Day{
			{Product: rate.Shibor, Date: "2024-01-01", Known: known, State: rate.Holiday, Reference: "holiday"},
			{Product: rate.Shibor, Date: "2024-01-02", Known: known, State: rate.NoPublication, Reference: "exception"},
			{Product: rate.Shibor, Date: "2024-01-04", Known: known, State: rate.Due, Planned: planned, Reference: "schedule"},
		}}
	book, err := rate.NewBook("mine", data)
	if err != nil {
		t.Fatal(err)
	}
	original := planned.Time()
	*planned = model.Instant{}
	ctx := context.Background()
	q := rate.Query{Product: rate.Shibor, Tenors: []rate.Tenor{rate.OneMonth}, Dates: span("2024-01-01", "2024-01-05"), AsOf: original.Add(-time.Second)}
	result, err := book.Lookup(ctx, q)
	if result.Completeness != model.Partial || len(result.Records) != 1 || len(result.Failures) != 4 {
		t.Fatal(result, err)
	}
	for i, cause := range []error{rate.ErrHoliday, rate.ErrNoPublication, rate.ErrNotYet, rate.ErrUnknownSchedule} {
		if !errors.Is(result.Failures[i].Err, cause) {
			t.Fatal(i, cause, err)
		}
	}
	q.Dates = span("2024-01-04", "2024-01-04")
	q.AsOf = original
	var u *rate.Unavailable
	if result, err = book.Lookup(ctx, q); result.Completeness != model.Failed || !errors.Is(err, rate.ErrGap) || !errors.As(err, &u) || u.Schedule.Reference != "schedule" {
		t.Fatal(result, err)
	}
	q.AsOf = known.At.Time().Add(-time.Second)
	if _, err = book.Lookup(ctx, q); !errors.Is(err, rate.ErrUnknownSchedule) || errors.As(err, &u) {
		t.Fatal(err)
	}
}

func TestKnownVersions(t *testing.T) {
	initial := quote("0.0210", model.UnitRatio)
	rev := initial
	corrected := exact("2024-01-04T09:00:00")
	rev.Revised = &corrected
	rev.Raw, rev.Version = "0.0200", "second"
	q := rate.Query{Product: rate.Shibor, Tenors: []rate.Tenor{rate.OneWeek}, Dates: span(initial.Date, initial.Date), AsOf: initial.Published.At.Time()}
	ctx := context.Background()
	for _, tc := range [][]rate.Quote{{rev, initial}, {rev}} {
		book, err := rate.NewBook("mine", rate.Data{Series: []rate.Series{series(rate.Shibor, rate.OneWeek, tc...)}})
		if err != nil {
			t.Fatal(err)
		}
		q.AsOf = initial.Published.At.Time().Add(-time.Second)
		if _, err := book.Lookup(ctx, q); !errors.Is(err, rate.ErrNotYet) {
			t.Fatal(err)
		}
		q.AsOf = initial.Published.At.Time()
		out, err := book.Lookup(ctx, q)
		if len(tc) == 1 {
			if !errors.Is(err, rate.ErrGap) || len(out.Records) != 0 {
				t.Fatal(out, err)
			}
		} else if err != nil || out.Records[0].Value.Quote.Version != "first" {
			t.Fatal(out, err)
		}
		q.AsOf = corrected.At.Time()
		for range 2 {
			out, err = book.Lookup(ctx, q)
			if err != nil || out.Records[0].Value.Quote.Revised.At.Time() != q.AsOf || out.Records[0].Value.Value.Number.String() != "0.0200" {
				t.Fatal(out, err)
			}
			*out.Records[0].Value.Value.Number = model.DecimalFromInt(0)
			*out.Records[0].Value.Quote.Revised.At = model.Instant{}
		}
	}
	initial.Published = model.Publication{Day: initial.Date, Zone: "Asia/Shanghai"}
	book, err := rate.NewBook("mine", rate.Data{Series: []rate.Series{series(rate.Shibor, rate.OneWeek, initial)}})
	if err != nil {
		t.Fatal(err)
	}
	q.AsOf = exact("2024-01-03T23:59:59").At.Time()
	if _, err := book.Lookup(ctx, q); !errors.Is(err, model.ErrTimeUncertain) {
		t.Fatal(err)
	}
}

func TestRejectInvalid(t *testing.T) {
	valid := series(rate.FR, rate.OneWeek, quote("120", model.UnitBasisPoint))
	if _, err := rate.NewBook("S19", rate.Data{Series: []rate.Series{valid}}); !errors.Is(err, model.ErrUnsupported) {
		t.Fatal(err)
	}
	wrongCode := valid
	wrongCode.Definition.Code = "FDR007"
	premature := quote("120", model.UnitBasisPoint)
	premature.Published = exact("2024-01-02T11:30:00")
	for i, seq := range [][]rate.Series{
		{wrongCode}, {series(rate.FR, rate.OneWeek, premature)},
		{valid, valid},
		{series(rate.FR, rate.OneMonth)},
		{series(rate.FR, rate.OneWeek, quote("", model.UnitPercent))},
		{series(rate.LPR, rate.OneYear, quote("2", model.UnitPercentagePoint))},
		{series(rate.FDR, rate.OneWeek, valid.Quotes[0], valid.Quotes[0])},
	} {
		if _, err := rate.NewBook("mine", rate.Data{Series: seq}); err == nil {
			t.Fatal(i)
		}
	}
}

func TestProductEnvironments(t *testing.T) {
	first := quote("3.100", model.UnitPercent)
	book, err := rate.NewBook("mine", rate.Data{Series: []rate.Series{
		series(rate.LPR, rate.OneYear, first),
		series(rate.Shibor, rate.OneYear, quote("0.021", model.UnitRatio)),
		series(rate.FDR, rate.OneWeek, quote("145", model.UnitBasisPoint)),
	}})
	if err != nil {
		t.Fatal(err)
	}
	const env = guanchao.Server | guanchao.Scheduled
	sel := guanchao.Selection{Source: "mine", Method: model.MethodCustom}
	tests := []struct {
		product rate.Product
		tenor   rate.Tenor
		raw     string
		local   func(*guanchao.Client) error
		allow   func(*guanchao.Client, guanchao.Environment) error
		ep      *guanchao.Endpoint[rate.Query, rate.Fixing]
	}{
		{rate.LPR, rate.OneYear, "3.100", book.RegisterLPR, book.RegisterLPRFor, rate.LPREndpoint()},
		{rate.Shibor, rate.OneYear, "0.021", book.RegisterShibor, book.RegisterShiborFor, rate.ShiborEndpoint()},
		{rate.FDR, rate.OneWeek, "145", book.RegisterRepo, book.RegisterRepoFor, rate.RepoEndpoint()},
	}
	for i, tc := range tests {
		c := guanchao.NewClient(guanchao.WithEnvironment(env))
		if err := tc.allow(c, env); err != nil {
			t.Fatal(err)
		}
		pending, local := tests[(i+1)%len(tests)], tests[(i+2)%len(tests)]
		if err := pending.allow(c, guanchao.Server); err != nil {
			t.Fatal(err)
		}
		if err := local.local(c); err != nil {
			t.Fatal(err)
		}
		for _, path := range tests {
			q := rate.Query{Product: path.product, Tenors: []rate.Tenor{path.tenor}, Dates: span(first.Date, first.Date), AsOf: first.Published.At.Time()}
			r, err := guanchao.Query(t.Context(), c, path.ep, sel, q)
			if path.product != tc.product {
				if !errors.Is(err, model.ErrUnsupported) || len(r.Records) != 0 {
					t.Fatal("不能跨产品借用定时权限", path.product, err)
				}
				continue
			}
			if err != nil || len(r.Records) != 1 || r.Records[0].Value.Quote.Raw != path.raw {
				t.Fatal("未取得该产品的原值", path.product, err)
			}
			q.AsOf = q.AsOf.Add(-time.Second)
			if _, err := guanchao.Query(t.Context(), c, path.ep, sel, q); !errors.Is(err, rate.ErrNotYet) {
				t.Fatal("发布时间未到", path.product, err)
			}
			if path.product == rate.FDR {
				q.Product = rate.FR
				q.AsOf = first.Published.At.Time()
				if other, err := guanchao.Query(t.Context(), c, path.ep, sel, q); !errors.Is(err, rate.ErrTenor) || len(other.Records) != 0 {
					t.Fatal("FR 不能借用 FDR", err)
				}
			}
		}
	}
}

func TestRateRevisionBeforeBusinessDay(t *testing.T) {
	raw := quote("1.25%", model.UnitPercent)
	raw.Published = model.Publication{Day: raw.Date, Zone: "Asia/Tokyo"}
	early := exact("2024-01-02T23:59:59")
	raw.Revised = &early
	makeBook := func() (*rate.Book, error) {
		return rate.NewBook("mine", rate.Data{Series: []rate.Series{series(rate.Shibor, rate.OneWeek, raw)}})
	}
	if _, err := makeBook(); !errors.Is(err, model.ErrInvalidTime) {
		t.Fatal("更正早于上海报价日", err)
	}
	valid := exact("2024-01-03T11:31:02")
	raw.Revised = &valid
	if _, err := makeBook(); err != nil {
		t.Fatal("首发日期范围跨午夜不等于早于业务日", err)
	}
}
