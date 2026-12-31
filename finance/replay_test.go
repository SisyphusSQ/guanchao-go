package finance_test

import (
	"context"
	"errors"
	"math/big"
	"reflect"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/equity"
	"github.com/SisyphusSQ/guanchao-go/v2/finance"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	"github.com/SisyphusSQ/guanchao-go/v2/stock/adjust"
)

// 外部包只走 SDK 公共接口。日期、证券和金额均为合成资料，先冻结早期样本，再加入后续披露。
const (
	recordDay  model.Date = "2024-04-18"
	exDay      model.Date = "2024-04-19"
	removedDay model.Date = "2024-04-22"
)

type replaySet struct {
	statements *finance.Book
	report     finance.ReportKey
	capital    *equity.CapitalBook
	actions    *equity.Book
	pool       *security.Universe
	prices     *guanchao.Client
	releases   map[model.Date]model.Publication
}

func replayUniverse(t *testing.T, later bool) *security.Universe {
	t.Helper()
	id := report().ID
	scope := security.Scope{Market: id.Market, Venue: id.Venue, Asset: id.Asset}
	before := exact("2024-04-15T16:00:00+08:00")
	after := exact("2024-04-19T17:30:00+08:00")
	dates := model.DateRange{Start: recordDay, End: exDay}
	removed := model.DateRange{Start: removedDay, End: removedDay}
	snapshots := []security.Snapshot{{Scope: scope, Complete: true, Dates: dates, Published: before,
		Entries: []security.Entry{{ID: "sample", Instrument: id, ShortName: "甲", FullName: "甲样本"}}}}
	line := security.Timeline{Scope: scope, ID: "sample", Listings: []security.Period[security.Listing]{
		{Key: "live", Dates: dates, Value: security.Listed, Published: before},
	}}
	if later {
		snapshots = append(snapshots, security.Snapshot{Scope: scope, Complete: true, Dates: removed, Published: after})
		line.Listings = append(line.Listings, security.Period[security.Listing]{Key: "exit", Dates: removed, Value: security.Delisted, Published: after})
	}
	dir, err := security.NewDirectory("symbols", snapshots, scope)
	if err != nil {
		t.Fatal(err)
	}
	history, err := security.NewHistory("listing", []security.Timeline{line})
	if err != nil {
		t.Fatal(err)
	}
	var days []calendar.Day
	for _, day := range []model.Date{recordDay, exDay, removedDay} {
		days = append(days, calendar.Day{Date: day, Status: calendar.Open, Published: before})
	}
	cal, err := calendar.New(calendar.Info{Market: id.Market, Venue: id.Venue, Zone: "Asia/Shanghai", Source: "sessions", Method: model.MethodCustom,
		Origin: model.OriginRaw, Dates: model.DateRange{Start: recordDay, End: removedDay}}, days)
	if err != nil {
		t.Fatal(err)
	}
	h, err := security.NewHalts("halts", cal, history, []security.HaltTimeline{{ID: "sample", Scope: scope,
		Periods: []security.Period[security.Halt]{{Key: "ok", Dates: dates, Value: security.Halt{Status: security.NoHalt}, Published: before}}}})
	if err != nil {
		t.Fatal(err)
	}
	pool, err := security.NewUniverse("pool", dir, h)
	if err != nil {
		t.Fatal(err)
	}
	return pool
}

func newReplay(t *testing.T, later bool, revision model.Publication) replaySet {
	t.Helper()
	rows := valuationRows()
	k := rows[len(rows)-1].Filing.Report
	r := replaySet{report: k, pool: replayUniverse(t, later), prices: guanchao.NewClient(), releases: make(map[model.Date]model.Publication)}
	snapshot := func(day model.Date, issued model.Publication, n, f int64) equity.CapitalChange {
		return equity.CapitalChange{
			Disclosure: equity.Disclosure{ID: k.ID, PlanID: "shares-" + string(day), Reference: "register", Version: "first", Published: issued},
			Class:      equity.AShare, Scope: equity.Unrestricted, Mode: equity.Snapshot, Effective: day, Through: day, Reason: "登记余额",
			ShareCounts: equity.ShareCounts{Total: val(n, model.UnitShare), ClassTotal: val(n, model.UnitShare),
				Circulating: val(f, model.UnitShare), Restricted: val(n-f, model.UnitShare)},
		}
	}
	bar := func(day model.Date, n int64) stock.DailyInput {
		r.releases[day] = exact(string(day) + "T15:01:00+08:00")
		p := val(n, model.UnitCurrency)
		return stock.DailyInput{ID: k.ID, Date: day, Basis: stock.Unadjusted, Status: stock.Final,
			Open: p, High: p, Low: p, Close: p, Volume: val(100, model.UnitShare), Amount: val(n*100, model.UnitCurrency), Version: "first"}
	}
	quotes := []stock.DailyInput{bar(recordDay, 12)}
	changes := []equity.CapitalChange{snapshot(recordDay, exact("2024-04-18T10:00:00+08:00"), 100000, 60000)}
	var err error
	if later {
		revisionRow := rows[len(rows)-1]
		revisionRow.Filing.Version, revisionRow.Filing.Replaces, revisionRow.Filing.Published = "v2", "v1", revision
		revisionRow.Filing.Reference = "balance-fix"
		revisionRow.Lines = []finance.Line{amount(finance.ParentEquity, "300000")}
		rows = append(rows, revisionRow)
		quotes = append(quotes, bar(exDay, 8))
		changes = append(changes, snapshot(exDay, exact("2024-04-19T09:00:00+08:00"), 150000, 90000))
		ten := model.DecimalFromInt(10)
		r.actions, err = equity.NewBook("events", []equity.Plan{{
			Disclosure: equity.Disclosure{ID: k.ID, PlanID: "distribution", Reference: "implementation", Version: "v1", Published: exact("2024-04-18T17:30:00+08:00")},
			Stage:      equity.Implemented, Actions: []equity.Action{{Kind: equity.Capitalization, Base: &ten, Amount: val(5, model.UnitShare), Dates: equity.Dates{Record: recordDay, Ex: exDay}}},
		}})
		if err != nil {
			t.Fatal(err)
		}
	}
	r.statements = newBook(t, rows...)
	r.capital, err = equity.NewCapitalBook("register", changes, nil)
	if err != nil {
		t.Fatal(err)
	}
	src, err := stock.NewDailySource("closes", stock.DailySeries{ID: k.ID, Dates: model.DateRange{Start: recordDay, End: quotes[len(quotes)-1].Date}, Rows: quotes})
	if err != nil {
		t.Fatal(err)
	}
	if err := src.Register(r.prices); err != nil {
		t.Fatal(err)
	}
	return r
}

type observation struct {
	member                     security.Member
	version                    string
	shares                     model.Decimal
	raw, first, price, cap, pb model.Decimal
}

// 先查当时的成员与财报，再从已知的报价和股本计算。绝不把复权收盘价拿去计算市值。
func (r replaySet) observe(t *testing.T, day model.Date, at time.Time) observation {
	t.Helper()
	ctx := context.Background()
	id := r.report.ID
	members, err := r.pool.Lookup(ctx, security.UniverseQuery{Market: id.Market, Venue: id.Venue, Day: day, AsOf: at})
	if err != nil || len(members.Records) != 1 {
		t.Fatalf("pool %s: %v", day, err)
	}
	o := observation{member: members.Records[0].Value}
	if o.member.Listed.Status != security.Included {
		return o
	}
	if o.member.Instrument == nil || *o.member.Instrument != id || o.member.Tradable.Status != security.Included {
		t.Fatal(o.member)
	}
	b, err := r.statements.Statement(ctx, finance.FilingQuery{Report: r.report, AsOf: at, Kind: finance.BalanceSheet})
	if err != nil || len(b.Records) != 1 {
		t.Fatal(b, err)
	}
	o.version = b.Records[0].Value.Filing.Version
	days := []model.Date{recordDay}
	steps := []adjust.ExDate{}
	if day == exDay {
		days = append(days, exDay)
		steps = append(steps, adjust.ExDate{Date: exDay, Previous: recordDay, Expected: []equity.Kind{equity.Capitalization}})
	}
	dates := model.DateRange{Start: recordDay, End: day}
	daily, err := stock.QueryDaily(ctx, r.prices, guanchao.Selection{Source: "closes", Method: model.MethodCustom}, stock.DailyRequest{ID: id, Dates: dates, Expected: days})
	if err != nil || len(daily.Result.Records) != len(days) {
		t.Fatal(daily, err)
	}
	result, err := adjust.Prices(ctx, daily, adjust.Query{ID: id, Dates: dates, Direction: adjust.Forward, Scale: 4, Rounding: model.RoundHalfEven, AsOf: at, QuoteTimes: r.releases},
		adjust.Input{Actions: r.actions, ExDates: steps})
	if err != nil || result.Anchor != day || len(result.Steps) != len(steps) {
		t.Fatal(result, err)
	}
	first := result.Result.Records[0].Value
	wantDecimal(t, first.Raw.Close.Normalized.Number, "12")
	if day == exDay {
		step := result.Steps[0]
		if step.Multiplier == nil || step.Multiplier.Cmp(big.NewRat(3, 2)) != 0 ||
			first.Ratio == nil || first.Ratio.Cmp(big.NewRat(2, 3)) != 0 {
			t.Fatalf("累计因子倍率 %v，登记日价格换算比 %v", step.Multiplier, first.Ratio)
		}
	}
	o.first = first.Adjusted.Close
	last := result.Result.Records[len(days)-1].Value
	o.raw, o.price = *last.Raw.Close.Normalized.Number, last.Adjusted.Close
	q := valuationQuery(day, finance.MarketCap, finance.PB)
	q.AsOf = at
	raw := last.Raw
	out, err := finance.Reprice(ctx, q, finance.PricingInputs{
		Price: finance.ClosingPrice{ID: raw.ID, Date: raw.Date, Class: equity.AShare, Close: raw.Close.Source, Basis: raw.Basis, Status: raw.Status,
			Version: raw.Version, Published: last.Published, Trading: o.member.Trading, Reference: last.Source.Source},
		Capital: r.capital, FloatScope: equity.Unrestricted, Report: r.report, Statements: r.statements,
	})
	if err != nil || len(out.Result.Records) != 2 {
		t.Fatal(out, err)
	}
	o.shares = *out.Shares.Total.Number
	o.cap = *out.Result.Records[0].Value.Value.Number
	multiple := out.Result.Records[1].Value
	if multiple.Amount.Inputs[0].Filing.Version != o.version {
		t.Fatal("估值分母和当时可见版本不符")
	}
	o.pb = *multiple.Value.Number
	return o
}

func TestHistoricalReplay(t *testing.T) {
	correction := exact("2024-04-18T17:00:00+08:00")
	before := correction.At.Time().Add(-time.Nanosecond)
	initial := newReplay(t, false, model.Publication{}).observe(t, recordDay, before)
	full := newReplay(t, true, correction)
	if initial.version != "v1" || initial.member.Listed.Status != security.Included {
		t.Fatal(initial)
	}
	wantDecimal(t, &initial.pb, "3")
	wantDecimal(t, &initial.cap, "1200000")
	wantDecimal(t, &initial.shares, "100000")
	// 先查询已不在名录的晚日期，再倒查旧日期。
	removed := full.observe(t, removedDay, instant("2024-04-22T16:00:00+08:00").Time())
	if removed.member.Listed.Status != security.Excluded || removed.member.Listed.Reason != "delisted" || removed.member.Instrument != nil {
		t.Fatal(removed)
	}
	for _, tc := range []struct {
		day                               model.Date
		cutoff                            string
		version, shares, price, first, pb string
	}{
		{exDay, "2024-04-19T15:01:00+08:00", "v2", "150000", "8", "8", "4"},
		{recordDay, "2024-04-19T15:01:00+08:00", "v2", "100000", "12", "12", "4"},
		{recordDay, "2024-04-18T17:00:00+08:00", "v2", "100000", "12", "12", "4"},
		{recordDay, "2024-04-18T15:01:00+08:00", "v1", "100000", "12", "12", "3"},
	} {
		o := full.observe(t, tc.day, instant(tc.cutoff).Time())
		if o.version != tc.version || o.member.Listed.Status != security.Included {
			t.Fatal(o)
		}
		wantDecimal(t, &o.shares, tc.shares)
		wantDecimal(t, &o.raw, tc.price)
		wantDecimal(t, &o.price, tc.price)
		wantDecimal(t, &o.first, tc.first)
		wantDecimal(t, &o.cap, "1200000")
		wantDecimal(t, &o.pb, tc.pb)
		t.Log(tc.day, tc.cutoff, o.member.Listed.Status, o.version, o.shares, o.raw, o.first, o.cap, o.pb)
	}
	if again := full.observe(t, recordDay, before); !reflect.DeepEqual(initial, again) {
		t.Fatalf("追加未来记录改变早期结果: %+v -> %+v", initial, again)
	}
}

func TestIntradayAndUncertainReplay(t *testing.T) {
	ctx := context.Background()
	at := instant("2024-04-18T14:00:00+08:00").Time()
	full := newReplay(t, true, exact("2024-04-18T17:00:00+08:00"))
	q := finance.FilingQuery{Report: full.report, Kind: finance.BalanceSheet, AsOf: at}
	known, err := full.statements.Statement(ctx, q)
	if err != nil || known.Records[0].Value.Filing.Version != "v1" {
		t.Fatal(known, err)
	}
	dates := model.DateRange{Start: recordDay, End: recordDay}
	raw, err := stock.QueryDaily(ctx, full.prices, guanchao.Selection{Source: "closes", Method: model.MethodCustom}, stock.DailyRequest{ID: q.Report.ID, Dates: dates})
	if err != nil {
		t.Fatal(err)
	}
	prices, err := adjust.Prices(ctx, raw, adjust.Query{ID: q.Report.ID, Dates: dates, AsOf: at, Direction: adjust.Original, QuoteTimes: full.releases}, adjust.Input{})
	if !errors.Is(err, adjust.ErrQuote) || len(prices.Result.Records) != 0 {
		t.Fatal(prices, err)
	}
	unclear := newReplay(t, true, model.Publication{Day: recordDay, Zone: "Asia/Shanghai"})
	b, err := unclear.statements.Statement(ctx, q)
	if !errors.Is(err, model.ErrTimeUncertain) || len(b.Records) != 0 {
		t.Fatal(b, err)
	}
	// 早期样本只覆盖登记日，不能把股数向后推到除权日。
	early := newReplay(t, false, model.Publication{})
	shares, err := early.capital.Shares(ctx, equity.ShareQuery{ID: q.Report.ID, Date: exDay, AsOf: at.Add(24 * time.Hour), Class: equity.AShare, Scope: equity.Unrestricted})
	if !errors.Is(err, model.ErrNotCovered) || len(shares.Records) != 0 {
		t.Fatal(shares, err)
	}
}
