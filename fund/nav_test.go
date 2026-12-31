package fund_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/fund"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func navNum(s string) *model.Decimal {
	d, err := model.ParseDecimal(s)
	if err != nil {
		panic(err)
	}
	return &d
}

func navAt(s string) model.Publication {
	at, err := model.ParseInstant(s)
	if err != nil {
		panic(err)
	}
	return model.Publication{At: &at}
}

func navKey(id fund.ProductID) fund.ShareKey {
	return fund.ShareKey{Market: "CN", Product: id, Share: "s"}
}

func navFixture(t *testing.T) (*fund.Directory, []fund.NAVRecord, fund.RankQuery) {
	t.Helper()
	ds := []model.Date{"2024-12-31", "2025-01-02", "2025-01-03"}
	snap := fund.Snapshot{Market: "CN", Dates: dates(ds[0], ds[2]), Published: release("2024-12-19"), Complete: true}
	q := fund.RankQuery{Categories: []fund.Category{fund.Index}, Class: "A", Currency: "CNY", Days: ds, Period: fund.YearToDate, Method: fund.Reinvested, AsOf: time.Date(2025, 1, 8, 0, 0, 0, 0, time.UTC)}
	var rows []fund.NAVRecord
	for _, id := range []fund.ProductID{"cash", "same", "close", "stopped", "new", "gap", "qdii", "money"} {
		share := fund.Share{ID: "s", Class: "A", Currency: "CNY", Life: fund.Lifecycle{Established: ds[0]}}
		p := fund.Product{ID: id, Categories: []fund.Category{fund.Index}}
		days := ds
		prices := []string{"1.00", "1.00", "1.10"}
		switch id {
		case "cash":
			prices = []string{"1.00", "0.90", "0.99"}
		case "close":
			prices[2] = "1.0999999999999"
		case "new":
			share.Life.Established = ds[1]
		case "qdii":
			p.Categories = []fund.Category{fund.Index, fund.QDII}
			share.Currency = "USD"
		case "money":
			p.Categories = []fund.Category{fund.MoneyMarket}
			days = []model.Date{"2025-01-01", ds[1], ds[2]}
		}
		snap.Entries = append(snap.Entries, fund.Entry{Product: p, Shares: []fund.Share{share}})
		key := navKey(id)
		if id != "money" {
			q.Samples = append(q.Samples, key)
		}
		for i, d := range days {
			if id == "gap" && i == 1 || id == "new" && i == 0 {
				continue
			}
			r := fund.NAVRecord{Key: key, Day: d, Published: release(d), Version: "initial", Currency: share.Currency, Subscription: fund.Open, Redemption: fund.Open}
			if id == "money" {
				r.Money = &fund.MoneyValues{IncomePerTenThousand: navNum([]string{"3", "1", "2"}[i]), Principal: navNum("1.00"), Annualized7DayRatio: navNum("0.035")}
			} else {
				r.Values = &fund.NetValues{Unit: navNum(prices[i]), Cumulative: navNum("7.55"), Dividend: &fund.Distribution{PerShares: model.DecimalFromInt(10)}}
			}
			if id == "cash" && i == 1 {
				r.Values.Dividend.Cash = model.DecimalFromInt(1)
			}
			if id == "stopped" && i == 2 {
				r.Redemption = fund.Suspended
			}
			if id == "qdii" && i == 2 {
				r.Published = navAt("2025-01-06T20:00:00-05:00")
			}
			rows = append(rows, r)
		}
	}
	return directory(t, snap), rows, q
}

func navBook(t *testing.T, d *fund.Directory, rows []fund.NAVRecord) *fund.NAV {
	t.Helper()
	n, err := fund.NewNAV("my-nav", d, rows)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestNAVRankDividendsAndTies(t *testing.T) {
	d, rows, q := navFixture(t)
	n := navBook(t, d, rows)
	ctx := context.Background()
	r, err := n.Rank(ctx, q)
	if !errors.Is(err, model.ErrPartial) || !errors.Is(err, fund.MissingNAV) || r.Failures[0].Coverage.Dates.Start != q.Days[1] {
		t.Fatal(err)
	}
	v := r.Records[0].Value
	if len(v.Ranked) != 3 || len(v.Excluded) != 4 || v.Criteria.Period != fund.YearToDate {
		t.Fatal("样本数或窗口")
	}
	for i, place := range []int{1, 1, 3} {
		p := v.Ranked[i]
		if p.Key != q.Samples[i] || p.Place != place || p.Ratio.Cmp(*navNum("0.1")) != 0 {
			t.Fatalf("精确排名 %d: %d", i, p.Place)
		}
	}
	for i, why := range []fund.Reason{fund.Restricted, fund.ShortHistory, fund.MissingNAV, fund.DifferentCurrency} {
		if v.Excluded[i].Reason != why {
			t.Fatal(v.Excluded[i])
		}
	}
	if v.Excluded[0].Ratio.Cmp(*navNum("0.1")) != 0 || v.Excluded[0].Redemption != fund.Suspended || v.Excluded[1].Established != q.Days[1] {
		t.Fatal("暂停份额应保留收益，新份额应标明起始日")
	}
	q.Samples = q.Samples[:1]
	for _, tc := range []struct {
		method fund.ReturnMethod
		ratio  string
	}{{fund.UnitChange, "-0.01"}, {fund.CashReturn, "0.09"}, {fund.Reinvested, "0.10"}} {
		q.Method = tc.method
		r, err = n.Rank(ctx, q)
		if err != nil || r.Records[0].Value.Ranked[0].Ratio.Cmp(*navNum(tc.ratio)) != 0 {
			t.Fatalf("%s: %v", tc.method, err)
		}
	}
	q.Period = fund.SinceInception
	if _, err := n.Rank(ctx, q); err != nil {
		t.Fatal(err)
	}
	q.Period, q.Days = fund.OneDay, q.Days[1:]
	if _, err := n.Rank(ctx, q); err != nil {
		t.Fatal(err)
	}
}

func TestNAVMissingAndWrongPeriod(t *testing.T) {
	d, rows, q := navFixture(t)
	ctx := context.Background()
	q.Samples = q.Samples[:1]
	q.Period = fund.Interval
	rows[1].Values.Dividend = nil
	n := navBook(t, d, rows)
	if _, err := n.Rank(ctx, q); !errors.Is(err, fund.UnknownDividend) {
		t.Fatal(err)
	}
	q.Method = fund.UnitChange
	if _, err := n.Rank(ctx, q); err != nil {
		t.Fatal(err)
	}
	q.Days = []model.Date{q.Days[0], q.Days[2]}
	if _, err := n.Rank(ctx, q); !errors.Is(err, fund.DifferentWindow) {
		t.Fatal("不能漏掉已知估值日", err)
	}
	q.Samples = append(q.Samples, q.Samples[0])
	if _, err := n.Rank(ctx, q); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal("重复样本", err)
	}
}

func TestNAVMoneyBasis(t *testing.T) {
	d, rows, q := navFixture(t)
	ctx := context.Background()
	q.Samples = []fund.ShareKey{navKey("money")}
	q.Categories = []fund.Category{fund.MoneyMarket}
	q.Method, q.Period = fund.MoneyIncome, fund.Interval
	q.Days[0] = "2025-01-01"
	n := navBook(t, d, rows)
	r, err := n.Rank(ctx, q)
	if err != nil || r.Records[0].Value.Ranked[0].Ratio.Cmp(*navNum("0.0003")) != 0 {
		t.Fatal(err)
	}
	q.Method = fund.MoneyReinvested
	if _, err := n.Rank(ctx, q); !errors.Is(err, fund.UnknownBasis) {
		t.Fatal("禁止默认每日结转", err)
	}
	for _, row := range rows {
		if row.Money != nil {
			row.Money.DailyReinvestmentRef = "example-rule"
		}
	}
	n = navBook(t, d, rows)
	r, err = n.Rank(ctx, q)
	if err != nil || r.Records[0].Value.Ranked[0].Ratio.Cmp(*navNum("0.00030002")) != 0 {
		t.Fatal(err)
	}
	rows[len(rows)-1].Money.IncomePerTenThousand = nil
	n = navBook(t, d, rows)
	raw, err := n.Lookup(ctx, fund.NAVQuery{Key: q.Samples[0], Days: q.Days, AsOf: q.AsOf})
	if !errors.Is(err, model.ErrPartial) || raw.Records[2].Value.Money.Annualized7DayRatio.String() != "0.035" {
		t.Fatal(err)
	}
	if _, err := n.Rank(ctx, q); !errors.Is(err, fund.MissingNAV) {
		t.Fatal("七日年化不能充当收益", err)
	}
	q.Days = q.Days[1:]
	q.Days[0] = "2025-01-01"
	if _, err := n.Rank(ctx, q); !errors.Is(err, model.ErrInvalidRequest) {
		t.Fatal("货币收益缺自然日", err)
	}
}

func TestNAVLateAndRevised(t *testing.T) {
	d, rows, q := navFixture(t)
	ctx := context.Background()
	foreign := rows[len(rows)-4]
	fix := foreign
	fix.Values = &fund.NetValues{Unit: navNum("1.1200"), DailyChangeRatio: navNum("0.12"), ChangeBasis: "source"}
	fix.Published = navAt("2025-01-07T12:00:00+08:00")
	fix.Version = "revision"
	n := navBook(t, d, append(rows, fix))
	req := fund.NAVQuery{Key: navKey("qdii"), Days: q.Days[2:], AsOf: foreign.Published.At.Time().Add(-time.Second)}
	r, err := n.Lookup(ctx, req)
	if !errors.Is(err, fund.NotPublished) || !errors.Is(err, model.ErrNotCovered) || len(r.Records) > 0 {
		t.Fatal(err)
	}
	req.AsOf = foreign.Published.At.Time()
	r, err = n.Lookup(ctx, req)
	if err != nil || r.Records[0].Value.Values.Unit.String() != "1.10" || r.Records[0].Value.Currency != "USD" {
		t.Fatal(err)
	}
	*fix.Values.Unit = model.DecimalFromInt(0)
	req.AsOf = fix.Published.At.Time()
	r, err = n.Lookup(ctx, req)
	if err != nil || r.Records[0].Value.Values.Unit.String() != "1.1200" || r.Records[0].Value.Values.Cumulative != nil {
		t.Fatal("修订不补旧值", err)
	}
	*r.Records[0].Value.Values.Unit = model.DecimalFromInt(0)
	q.Categories = []fund.Category{fund.QDII, fund.Index}
	q.Currency, q.Method, q.Samples = "USD", fund.UnitChange, []fund.ShareKey{req.Key}
	ranked, err := n.Rank(ctx, q)
	if err != nil || ranked.Records[0].Value.Ranked[0].Ratio.Cmp(*navNum("0.12")) != 0 {
		t.Fatal("跨境收益", err)
	}
	fix.Published = foreign.Published
	n = navBook(t, d, append(rows, fix))
	if _, err := n.Lookup(ctx, req); !errors.Is(err, model.ErrVersionConflict) {
		t.Fatal("同刻修订冲突", err)
	}
}

func TestNAVClientAndInvalidValues(t *testing.T) {
	d, rows, q := navFixture(t)
	c := guanchao.NewClient()
	ctx := context.Background()
	n := navBook(t, d, rows)
	if err := n.RegisterNAV(c); err != nil {
		t.Fatal(err)
	}
	if err := n.RegisterRank(c); err != nil {
		t.Fatal(err)
	}
	req := fund.NAVQuery{Key: q.Samples[0], Days: q.Days, AsOf: q.AsOf}
	sel := guanchao.Selection{Source: "my-nav", Method: model.MethodCustom}
	r, err := guanchao.Query(ctx, c, fund.NAVEndpoint(), sel, req)
	if err != nil || len(r.Records) != 3 || r.Records[1].Value.Values.Dividend.Cash.String() != "1" {
		t.Fatal(err)
	}
	sel.Method = model.MethodCompute
	x, err := guanchao.Query(ctx, c, fund.RankEndpoint(), sel, q)
	if !errors.Is(err, model.ErrPartial) || len(x.Records[0].Value.Ranked) != 3 || x.Meta.Origin != model.OriginDerived {
		t.Fatal(err)
	}
	rows[0].Values.Unit = navNum("0")
	r, err = navBook(t, d, rows).Lookup(ctx, req)
	if !errors.Is(err, fund.InvalidNAV) || r.Records[0].Value.Values.Unit.Sign() != 0 {
		t.Fatal("原始零值应保留", err)
	}
	rows[0].Published = release("2024-12-30")
	if _, err := fund.NewNAV("my-nav", d, rows); !errors.Is(err, model.ErrData) {
		t.Fatal("正式净值提前出现", err)
	}
}

func TestNAVInterimShareChange(t *testing.T) {
	_, rows, q := navFixture(t)
	q.Samples = q.Samples[:1]
	snap := fund.Snapshot{Market: "CN", Dates: dates(q.Days[0], q.Days[2]), Published: release("2024-12-01"), Complete: true}
	for i, day := range q.Days {
		share := fund.Share{ID: "s", Class: "A", Currency: "CNY"}
		if i == 1 {
			share.Life.Change = &fund.Change{Kind: fund.ShareChanged, Day: day}
		}
		snap.Entries = append(snap.Entries, fund.Entry{Product: fund.Product{
			ID: "cash", Dates: dates(day, day), Categories: q.Categories,
		}, Shares: []fund.Share{share}})
	}
	n := navBook(t, directory(t, snap), rows[:3])
	r, err := n.Rank(context.Background(), q)
	if err != nil || len(r.Records[0].Value.Ranked) > 0 || r.Records[0].Value.Excluded[0].Reason != fund.DifferentWindow {
		t.Fatal("不能跨份额变动拼接净值", err)
	}
}

func TestNAVAccessAndScope(t *testing.T) {
	d, rows, q := navFixture(t)
	q.Samples = q.Samples[:1]
	ctx := context.Background()
	rows[2].Subscription = ""
	n := navBook(t, d, rows)
	r, err := n.Rank(ctx, q)
	if !errors.Is(err, fund.UnknownAccess) || r.Records[0].Value.Excluded[0].Ratio == nil {
		t.Fatal(err)
	}
	q.Categories = []fund.Category{fund.Index, fund.QDII}
	r, err = n.Rank(ctx, q)
	if err != nil || r.Records[0].Value.Excluded[0].Reason != fund.DifferentCategory {
		t.Fatal(err)
	}
	q.Class = "C"
	r, err = n.Rank(ctx, q)
	if err != nil || r.Records[0].Value.Excluded[0].Reason != fund.DifferentClass {
		t.Fatal(err)
	}
}
