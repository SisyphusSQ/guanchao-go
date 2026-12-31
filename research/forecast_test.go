package research_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/content"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/research"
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

func TestForecastRawValues(t *testing.T) {
	a, b := report("初报"), report("修订")
	b.Previous = a.Origin.ID
	b.Day, b.Origin.Published.Day = days.End, days.End
	zero := prediction(t, a, "0")
	zero.Estimates = append(zero.Estimates,
		research.Estimate{FiscalYear: fy25, Basis: "合并基本", EPS: perShare(t, "100", "USD")},
		research.Estimate{FiscalYear: fy25, Basis: "合并稀释", EPS: perShare(t, "-0.30", "CNY")})
	book, err := research.NewForecasts("own", open(t, archive(a, b)), []research.Forecast{zero, prediction(t, b, "--")})
	if err != nil {
		t.Fatal(err)
	}
	q := research.ForecastQuery{Reports: research.Query{Catalog: market, Security: "CN", Dates: days, AsOf: early.Add(24 * time.Hour)}, FiscalYear: &fy25}
	visible, err := book.Lookup(context.Background(), q)
	if !errors.Is(err, model.ErrTimeUncertain) || !errors.Is(err, model.ErrPartial) || len(visible.Records) != 1 {
		t.Fatal(visible, err)
	}
	es := visible.Records[0].Value.Estimates
	if len(es) != 3 || es[0].EPS.Number.Sign() != 0 || es[1].EPS.Currency != "USD" || es[2].Basis != "合并稀释" || es[2].EPS.Number.String() != "-0.30" {
		t.Fatal(es)
	}
	q.Reports.AsOf = cutoff
	all, err := book.Lookup(context.Background(), q)
	if err != nil || len(all.Records) != 2 || all.Records[1].Value.Estimates[0].EPS.Missing != model.MissingPlaceholder {
		t.Fatal(all, err)
	}
}

func TestForecastConflictsAndMissingEvidence(t *testing.T) {
	a, b := report("a"), report("b")
	x, y := prediction(t, a, "1"), prediction(t, b, "")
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
	q := research.ForecastQuery{Reports: research.Query{Catalog: market, Security: "CN", Dates: days, AsOf: cutoff}, FiscalYear: &fy25}
	if m, err := book.Lookup(ctx, q); err != nil || len(m.Records) != 1 || m.Records[0].Value.Estimates[0].EPS.Number.String() != "1" {
		t.Fatal(m, err)
	}
	// 报告当天即使无法判断公开时刻，能确认不属于查询证券的记录也不能造成时间缺口。
	q.Reports.AsOf, q.Reports.Security = early.Add(-24*time.Hour), "另一只"
	if _, err := book.Lookup(ctx, q); !errors.Is(err, model.ErrNotCovered) || errors.Is(err, model.ErrTimeUncertain) {
		t.Fatal(err)
	}
}

func TestReportEnvironment(t *testing.T) {
	const use = guanchao.Server | guanchao.Scheduled
	r := report("A")
	f, err := research.NewForecasts("own", open(t, archive(r)), []research.Forecast{prediction(t, r, "1.30")})
	if err != nil {
		t.Fatal(err)
	}
	vendor, err := research.NewConsensusIndex("own", []research.Consensus{{
		Origin: content.Origin{ID: content.ID{Namespace: "vendor", Value: "annual", Version: "1"}, Publisher: "供应商", Published: model.Publication{Day: days.Start, Zone: "Asia/Shanghai"}},
		Market: "CN", Security: "CN", Estimate: research.Estimate{FiscalYear: fy25, Basis: "合并基本", EPS: perShare(t, "1.79", "CNY")},
	}})
	if err != nil {
		t.Fatal(err)
	}
	c := guanchao.NewClient(guanchao.WithEnvironment(use))
	if err := f.RegisterFor(c, use); err != nil {
		t.Fatal(err)
	}
	if err := vendor.RegisterFor(c, guanchao.Server); err != nil {
		t.Fatal(err)
	}
	sel := guanchao.Selection{Source: "own", Method: model.MethodCustom}
	q := research.ForecastQuery{Reports: query, FiscalYear: &fy25}
	q.Reports.Security = "CN"
	res, err := guanchao.Query(t.Context(), c, research.ForecastEndpoint(), sel, q)
	if err != nil || len(res.Records) != 1 {
		t.Fatal(res, err)
	}
	cq := research.ConsensusQuery{Market: "CN", Security: "CN", FiscalYear: fy25, AsOf: cutoff}
	if err := guanchao.Check(c, research.ConsensusEndpoint(), sel, cq); !errors.Is(err, model.ErrUnsupported) {
		t.Fatalf("一致预期未获准定时查询 %v", err)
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
