package research_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/content"
	"github.com/SisyphusSQ/guanchao-go/model"
	"github.com/SisyphusSQ/guanchao-go/research"
)

var (
	fy25  = model.DateRange{Start: "2025-01-01", End: "2025-12-31"}
	fy26  = model.DateRange{Start: "2026-01-01", End: "2026-12-31"}
	early = time.Date(2025, 6, 2, 12, 0, 0, 0, time.UTC)
)

func perShare(t *testing.T, raw string, currency model.Currency) model.Value {
	t.Helper()
	v, err := model.ParseValue(raw, model.UnitCurrency, currency, "--")
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func prediction(t *testing.T, r research.Report, raw string) research.Forecast {
	t.Helper()
	return research.Forecast{
		Report: research.Ref{Kind: research.Stock, Market: stock.Market, ID: r.Origin.ID}, Stock: stock,
		Rating:    research.Rating{System: "相对收益-v1", Label: "中性", Change: "首次"},
		Estimates: []research.Estimate{{FiscalYear: fy25, Basis: "合并基本", EPS: perShare(t, raw, "CNY")}},
	}
}

func meanQuery() research.MeanQuery {
	return research.MeanQuery{Catalog: market, Security: "CN", Dates: days, AsOf: cutoff, FiscalYear: fy25,
		Basis: "合并基本", Currency: "CNY", RatingSystem: "相对收益-v1", Scale: 2}
}

func TestForecastYearsAndEditions(t *testing.T) {
	ctx := context.Background()
	a := report("A")
	b := a
	b.Origin.ID.Version, b.Previous, b.Day = "2", a.Origin.ID, days.End
	at, err := model.ParseInstant("2025-06-03T18:15:00+08:00")
	if err != nil {
		t.Fatal(err)
	}
	b.Origin.Published = model.Publication{At: &at}
	one, two := prediction(t, a, "1.20"), prediction(t, b, "1.70")
	target := perShare(t, "32.20", "HKD")
	one.TargetPrice, one.TargetHorizon = &target, "12个月"
	one.Estimates = append(one.Estimates, research.Estimate{FiscalYear: fy26, Basis: "合并基本", EPS: perShare(t, "2.10", "CNY")})
	two.Rating.Label, two.Rating.Change = "增持", "上调"
	two.Estimates[0].Change = "调高"
	index := open(t, archive(a, b))
	book, err := research.NewForecasts("desk-input", index, []research.Forecast{two, one, one})
	if err != nil {
		t.Fatal(err)
	}
	*one.TargetPrice.Number = model.Decimal{}
	*one.Estimates[1].EPS.Number = model.Decimal{}
	c := guanchao.NewClient()
	if err := book.Register(c); err != nil {
		t.Fatal(err)
	}
	q := research.ForecastQuery{Reports: query, FiscalYear: &fy26}
	q.Reports.Security, q.Reports.Analyst, q.Reports.Institution = "CN", team[1], firm
	actual, err := guanchao.Query(ctx, c, research.ForecastEndpoint(), guanchao.Selection{Source: "desk-input", Method: model.MethodCustom}, q)
	if err != nil || len(actual.Records) != 1 || actual.Meta.Origin != model.OriginRaw {
		t.Fatal(actual, err)
	}
	got := actual.Records[0].Value
	if got.Report.ID != a.Origin.ID || got.Metadata.Analysts[1] != team[1] || got.Metadata.Institution != firm || len(got.Estimates) != 1 ||
		got.Estimates[0].EPS.Number.String() != "2.10" || got.TargetPrice.Number.String() != "32.20" || got.TargetPrice.Currency != "HKD" {
		t.Fatal(got)
	}
	*got.TargetPrice.Number = model.Decimal{}
	q.FiscalYear = &fy25
	q.Reports.AsOf = at.Time().Add(-time.Nanosecond)
	before, err := book.Lookup(ctx, q)
	if err != nil || len(before.Records) != 1 || before.Records[0].Value.TargetPrice.Number.String() != "32.20" || before.Records[0].Value.Rating.Label != "中性" {
		t.Fatal(before, err)
	}
	q.Reports.ID = b.Origin.ID
	if r, err := book.Lookup(ctx, q); !errors.Is(err, model.ErrNotCovered) || len(r.Records) != 0 {
		t.Fatal(r, err)
	}
	q.Reports.AsOf = at.Time()
	now, err := book.Lookup(ctx, q)
	if err != nil || len(now.Records) != 1 || now.Records[0].Value.Rating.Change != "上调" || now.Records[0].Value.Estimates[0].Change != "调高" ||
		now.Records[0].Value.TargetPrice != nil || now.Records[0].Value.Metadata.Previous != a.Origin.ID {
		t.Fatal(now, err)
	}
	q.Reports.Security = "另一只"
	if r, err := book.Lookup(ctx, q); !errors.Is(err, model.ErrNotCovered) || len(r.Records) != 0 {
		t.Fatal(r, err)
	}
}

func TestMeanEPSAtCutoff(t *testing.T) {
	ctx := context.Background()
	a, b, c, d, rev, withdraw, foreign := report("a"), report("b"), report("c"), report("d"), report("新预测"), report("撤回"), report("其他体系")
	a.Institution.ID, rev.Institution.ID = "A", "A"
	b.Institution.ID, c.Institution.ID, d.Institution.ID, withdraw.Institution.ID, foreign.Institution.ID = "B", "C", "D", "D", "E"
	rev.Day, rev.Origin.Published.Day, withdraw.Day, withdraw.Origin.Published.Day = days.End, days.End, days.End, days.End
	rev.Analysts = []research.Party{{ID: "3"}}
	changed := prediction(t, rev, "1.50")
	changed.Rating.Label, changed.Rating.Change = "买入", "上调"
	zero := prediction(t, b, "0")
	zero.Rating = research.Rating{System: "相对收益-v1"}
	zero.Estimates = append(zero.Estimates,
		research.Estimate{FiscalYear: fy25, Basis: "合并基本", EPS: perShare(t, "100", "USD")},
		research.Estimate{FiscalYear: fy25, Basis: "合并稀释", EPS: perShare(t, "200", "CNY")},
		research.Estimate{FiscalYear: fy26, Basis: "合并基本", EPS: perShare(t, "300", "CNY")})
	excluded := prediction(t, foreign, "400")
	excluded.Rating.System = "绝对收益-v2"
	rows := []research.Forecast{excluded, changed, prediction(t, withdraw, "--"), zero, prediction(t, c, "-0.30"), prediction(t, a, "1.10"), prediction(t, d, "2.40"), changed}
	book, err := research.NewForecasts("own", open(t, archive(rev, withdraw, a, b, c, d, foreign)), rows)
	if err != nil {
		t.Fatal(err)
	}
	q := meanQuery()
	q.AsOf = early
	// 旧值 (1.10 + 0 - 0.30 + 2.40) / 4。相同的机构名不影响不同的编号。
	old, err := book.MeanEPS(ctx, q)
	if err != nil || old.Count != 4 || old.EPS.Number.String() != "0.80" || old.Selected[0].Report.ID != a.Origin.ID {
		t.Fatal(old, err)
	}
	q.AsOf = early.Add(24 * time.Hour)
	if r, err := book.MeanEPS(ctx, q); !errors.Is(err, model.ErrTimeUncertain) || r.EPS != nil {
		t.Fatal(r, err)
	}
	q.AsOf = cutoff
	// 改版后 (1.50 + 0 - 0.30) / 3。D 机构的新版本缺数，不沿用旧值。
	now, err := book.MeanEPS(ctx, q)
	if err != nil || now.Count != 3 || len(now.Selected) != 4 || now.EPS.Number.String() != "0.40" || now.Meta.Origin != model.OriginDerived ||
		now.Selected[0].Rating.Change != "上调" || now.Selected[1].Rating.Label != "" || len(now.Selected[1].Estimates) != 1 || now.Selected[3].Estimates[0].EPS.Missing != model.MissingPlaceholder {
		t.Fatal(now, err)
	}
	q.Dates.Start = days.End
	narrow, err := book.MeanEPS(ctx, q)
	if err != nil || narrow.Count != 1 || narrow.EPS.Number.String() != "1.50" || narrow.Query.Dates != q.Dates {
		t.Fatal(narrow, err)
	}
	q = meanQuery()
	q.Currency = "USD"
	dollars, err := book.MeanEPS(ctx, q)
	if err != nil || dollars.Count != 1 || dollars.EPS.Number.String() != "100.00" || dollars.EPS.Currency != "USD" {
		t.Fatal(dollars, err)
	}
}

func TestMeanEPSAcrossFiscalYears(t *testing.T) {
	ctx := context.Background()
	first := report("连续修订")
	middle, last := first, first
	middle.Origin.ID.Version, middle.Previous = "2", first.Origin.ID
	last.Origin.ID.Version, last.Previous = "3", middle.Origin.ID
	newBook := func(middle research.Report) *research.Forecasts {
		t.Helper()
		second := prediction(t, middle, "2")
		second.Stock = middle.Stocks[0]
		second.Estimates[0].FiscalYear = fy26
		book, err := research.NewForecasts("own", open(t, archive(last, first, middle)),
			[]research.Forecast{prediction(t, last, "3"), prediction(t, first, "1"), second})
		if err != nil {
			t.Fatal(err)
		}
		return book
	}

	// 截至当日结束，第三版经第二版替换首版，但没有撤回第二版的次年预测。
	book := newBook(middle)
	q := meanQuery()
	q.AsOf = time.Date(2025, 6, 1, 16, 0, 0, 0, time.UTC)
	current, err := book.MeanEPS(ctx, q)
	if err != nil || current.Count != 1 || current.Selected[0].Report.ID != last.Origin.ID || current.EPS.Number.String() != "3.00" {
		t.Fatal(current, err)
	}
	next := q
	next.FiscalYear = fy26
	following, err := book.MeanEPS(ctx, next)
	if err != nil || following.Count != 1 || following.Selected[0].Report.ID != middle.Origin.ID || following.EPS.Number.String() != "2.00" {
		t.Fatal(following, err)
	}

	// 改动中间版的证据后，两份同日的当年预测不再能通过它确认先后。
	uncertain, foreign, unrelated := middle, middle, middle
	uncertain.Origin.Published.Zone = "UTC"
	foreign.Institution.ID = "另一家"
	unrelated.Stocks = []model.InstrumentID{stock}
	unrelated.Stocks[0].Code = "未覆盖"
	for _, r := range []research.Report{uncertain, foreign, unrelated} {
		if m, err := newBook(r).MeanEPS(ctx, q); !errors.Is(err, model.ErrTimeUncertain) || m.EPS != nil {
			t.Fatal(r, m, err)
		}
	}
}

func TestForecastConflictsAndMissingEvidence(t *testing.T) {
	ctx := context.Background()
	a, b := report("a"), report("b")
	x, y := prediction(t, a, "1"), prediction(t, b, "")
	newBook := func(b research.Report) *research.Forecasts {
		t.Helper()
		book, err := research.NewForecasts("own", open(t, archive(a, b)), []research.Forecast{y, x})
		if err != nil {
			t.Fatal(err)
		}
		return book
	}
	q := meanQuery()
	if m, err := newBook(b).MeanEPS(ctx, q); !errors.Is(err, model.ErrTimeUncertain) || m.EPS != nil {
		t.Fatal(m, err)
	}
	b.Previous = a.Origin.ID
	allMissing, err := newBook(b).MeanEPS(ctx, q)
	if err != nil || allMissing.EPS != nil || allMissing.Count != 0 || allMissing.Selected[0].Report.ID != b.Origin.ID {
		t.Fatal(allMissing, err)
	}
	b.Institution.ID = ""
	if _, err := newBook(b).MeanEPS(ctx, q); !errors.Is(err, model.ErrNotCovered) {
		t.Fatal(err)
	}
	idx := open(t, archive(a))
	bad := x
	bad.Rating.Label = "冲突"
	if _, err := research.NewForecasts("own", idx, []research.Forecast{x, bad}); !errors.Is(err, guanchao.ErrKeyConflict) {
		t.Fatal(err)
	}
	bad.Stock = other
	if _, err := research.NewForecasts("own", idx, []research.Forecast{bad}); !errors.Is(err, model.ErrData) {
		t.Fatal(err)
	}
	if _, err := research.NewForecasts("own", idx, []research.Forecast{y}); !errors.Is(err, model.ErrNotCovered) {
		t.Fatal(err)
	}
	x.Estimates[0].EPS.Unit = model.UnitPercent
	if _, err := research.NewForecasts("own", idx, []research.Forecast{x}); !errors.Is(err, model.ErrUnitMismatch) {
		t.Fatal(err)
	}
}

func TestForecastOnlyRequiresTheSelectedStock(t *testing.T) {
	ctx := context.Background()
	r := report("同一报告")
	unmapped := stock
	unmapped.Code = "未覆盖的其他股票"
	r.Stocks = []model.InstrumentID{unmapped, stock}
	book, err := research.NewForecasts("own", open(t, archive(r)), []research.Forecast{prediction(t, r, "1")})
	if err != nil {
		t.Fatal(err)
	}
	q := meanQuery()
	if m, err := book.MeanEPS(ctx, q); err != nil || m.Count != 1 || m.EPS.Number.String() != "1.00" {
		t.Fatal(m, err)
	}
	// 报告当天即使无法判断公开时刻，能确认不属于查询证券的记录也不能造成时间缺口。
	q.AsOf, q.Security = early.Add(-24*time.Hour), "另一只"
	if _, err := book.MeanEPS(ctx, q); !errors.Is(err, model.ErrNotCovered) || errors.Is(err, model.ErrTimeUncertain) {
		t.Fatal(err)
	}
}

func TestConsensusAsPublished(t *testing.T) {
	ctx := context.Background()
	x := research.Consensus{
		Origin: content.Origin{ID: content.ID{Namespace: "vendor", Value: "mean", Version: "1"}, Publisher: "资料方", Published: model.Publication{Day: days.Start, Zone: "Asia/Shanghai"}},
		Market: "CN", Security: "CN", Estimate: research.Estimate{FiscalYear: fy25, Basis: "合并基本", EPS: perShare(t, "1.30", "CNY")},
		Statistic: "供应商原报均值", Snapshot: "2025-05-31", Participants: []research.Party{{ID: "A"}},
	}
	y := x
	n := 8
	y.Origin.ID.Version, y.Origin.Published.Day, y.SampleSize, y.SampleUnit = "2", days.End, &n, "分析师"
	y.Estimate.EPS = perShare(t, "1.80", "CNY")
	z := x
	z.Estimate.FiscalYear = fy26
	idx, err := research.NewConsensusIndex("own", []research.Consensus{z, x, y, x})
	if err != nil {
		t.Fatal(err)
	}
	n = 99
	x.Participants[0].ID = "修改"
	c := guanchao.NewClient()
	if err := idx.Register(c); err != nil {
		t.Fatal(err)
	}
	q := research.ConsensusQuery{Market: "CN", Security: "CN", FiscalYear: fy25, AsOf: early}
	before, err := guanchao.Query(ctx, c, research.ConsensusEndpoint(), guanchao.Selection{Source: "own", Method: model.MethodCustom}, q)
	if err != nil || len(before.Records) != 1 || before.Meta.Origin != model.OriginRaw || before.Records[0].Value.SampleSize != nil || before.Records[0].Value.Participants[0].ID != "A" {
		t.Fatal(before, err)
	}
	if _, err := json.Marshal(before); err != nil {
		t.Fatal(err)
	}
	q.AsOf = early.Add(24 * time.Hour)
	if r, err := idx.Lookup(ctx, q); !errors.Is(err, model.ErrTimeUncertain) || !errors.Is(err, model.ErrPartial) || len(r.Records) != 1 {
		t.Fatal(r, err)
	}
	q.ID, q.AsOf = y.Origin.ID, cutoff
	published, err := idx.Lookup(ctx, q)
	if err != nil || len(published.Records) != 1 || *published.Records[0].Value.SampleSize != 8 || published.Records[0].Value.Estimate.EPS.Number.String() != "1.80" {
		t.Fatal(published, err)
	}
	q.AsOf = early
	if r, err := idx.Lookup(ctx, q); !errors.Is(err, model.ErrNotCovered) || len(r.Records) != 0 {
		t.Fatal(r, err)
	}
}
