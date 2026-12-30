// 自编资料演示机构评级、不同财年的预测、供应商原报和修订时点。
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"time"

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/content"
	"github.com/SisyphusSQ/guanchao-go/model"
	"github.com/SisyphusSQ/guanchao-go/research"
	"github.com/SisyphusSQ/guanchao-go/security"
)

func must[T any](v T, err error) T {
	if err != nil {
		log.Fatal(err)
	}
	return v
}

func main() {
	ctx := context.Background()
	days := model.DateRange{Start: "2025-06-01", End: "2025-06-03"}
	fy := model.DateRange{Start: "2025-01-01", End: "2025-12-31"}
	next := model.DateRange{Start: "2026-01-01", End: "2026-12-31"}
	early := time.Date(2025, 6, 2, 0, 0, 0, 0, time.UTC)
	late := time.Date(2025, 6, 4, 0, 0, 0, 0, time.UTC)
	stock := model.InstrumentID{Market: "CN", Venue: "XSHE", Asset: model.AssetStock, Code: "000A"}
	scope := security.Scope{Market: stock.Market, Venue: stock.Venue, Asset: stock.Asset}
	dir := must(security.NewDirectory("directory", []security.Snapshot{{
		Scope: scope, Dates: days, Complete: true, Published: model.Publication{Day: "2025-05-31", Zone: "Asia/Shanghai"},
		Entries: []security.Entry{{ID: "A", Instrument: stock}},
	}}, scope))
	catalog := research.Catalog{Source: "desk", Kind: research.Stock, Market: stock.Market}
	report := func(firm, version string, day model.Date) research.Report {
		return research.Report{
			Origin: content.Origin{ID: content.ID{Namespace: "desk", Value: firm, Version: version}, Publisher: "示例渠道", Published: model.Publication{Day: day, Zone: "Asia/Shanghai"}},
			Day:    day, Stocks: []model.InstrumentID{stock}, Institution: research.Party{ID: firm}, Analysts: []research.Party{{Name: firm + "研究员"}},
		}
	}
	a, b, revision := report("甲", "1", days.Start), report("乙", "1", days.Start), report("甲", "2", days.End)
	revision.Previous = a.Origin.ID
	raw := must(json.Marshal([]research.Archive{{Catalog: catalog, Dates: days, Through: late, Status: research.Complete, Rows: []research.Report{a, b, revision}}}))
	index := must(research.Read("reports", bytes.NewReader(raw), dir))

	estimate := func(year model.DateRange, raw string) research.Estimate {
		return research.Estimate{FiscalYear: year, Basis: "合并基本", EPS: must(model.ParseValue(raw, model.UnitCurrency, "CNY"))}
	}
	row := func(r research.Report, rating, change string, estimates ...research.Estimate) research.Forecast {
		return research.Forecast{Report: research.Ref{Market: stock.Market, Kind: research.Stock, ID: r.Origin.ID}, Stock: stock,
			Rating: research.Rating{System: "示例体系-v1", Label: rating, Change: change}, Estimates: estimates}
	}
	first := row(a, "中性", "首次", estimate(fy, "1.20"), estimate(next, "1.90"))
	price := must(model.ParseValue("18.50", model.UnitCurrency, "CNY"))
	first.TargetPrice, first.TargetHorizon = &price, "12个月"
	book := must(research.NewForecasts("forecasts", index, []research.Forecast{
		first, row(b, "", "", estimate(fy, "2.00")), row(revision, "增持", "上调", estimate(fy, "1.60")),
	}))
	// 仅使用自建示例资料，明确声明两个端点分别允许的用途。
	const use = guanchao.Server | guanchao.Scheduled | guanchao.Offline
	c := guanchao.NewClient(guanchao.WithEnvironment(use))
	if err := book.RegisterFor(c, use); err != nil {
		log.Fatal(err)
	}
	forecast := guanchao.Selection{Source: "forecasts", Method: model.MethodCustom}
	q := research.Query{Catalog: catalog, Dates: days, Security: "A", AsOf: early}
	found := must(guanchao.Query(ctx, c, research.ForecastEndpoint(), forecast, research.ForecastQuery{Reports: q, FiscalYear: &next}))
	for _, r := range found.Records {
		v := r.Value
		fmt.Println(v.Metadata.Institution.ID, v.Rating.Label, "目标价", v.TargetPrice.Number, "下一财年 EPS", v.Estimates[0].EPS.Number)
	}
	for _, cut := range []time.Time{early, late} {
		q.AsOf = cut
		rows := must(guanchao.Query(ctx, c, research.ForecastEndpoint(), forecast, research.ForecastQuery{Reports: q, FiscalYear: &fy}))
		for _, r := range rows.Records {
			v := r.Value
			fmt.Println(cut.Format(time.DateOnly), v.Metadata.Institution.ID, "版本", v.Report.ID.Version, "本财年 EPS", v.Estimates[0].EPS.Number)
		}
	}

	// 供应商未提供样本量，不套用本地参与机构数。
	published := must(research.NewConsensusIndex("published", []research.Consensus{{
		Origin: content.Origin{ID: content.ID{Namespace: "vendor", Value: "annual", Version: "1"}, Publisher: "示例供应商", Published: model.Publication{Day: days.End, Zone: "Asia/Shanghai"}},
		Market: stock.Market, Security: q.Security, Estimate: estimate(fy, "1.75"), Statistic: "中位数",
	}}))
	if err := published.RegisterFor(c, use); err != nil {
		log.Fatal(err)
	}
	consensus := guanchao.Selection{Source: "published", Method: model.MethodCustom}
	result := must(guanchao.Query(ctx, c, research.ConsensusEndpoint(), consensus, research.ConsensusQuery{Market: stock.Market, Security: q.Security, FiscalYear: fy, AsOf: late}))
	for _, r := range result.Records {
		fmt.Println("供应商"+r.Value.Statistic, r.Value.Estimate.EPS.Number, "样本量未知", r.Value.SampleSize == nil)
	}
}
