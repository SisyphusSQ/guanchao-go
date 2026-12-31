// 自编资料演示机构评级、不同财年的预测、供应商原报和修订时点。
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"maps"
	"slices"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/content"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/research"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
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
	report := func(firm, number, version string, day model.Date) research.Report {
		return research.Report{
			Origin: content.Origin{ID: content.ID{Namespace: "desk", Value: number, Version: version}, Publisher: "示例渠道", Published: model.Publication{Day: day, Zone: "Asia/Shanghai"}},
			Day:    day, Stocks: []model.InstrumentID{stock}, Institution: research.Party{ID: firm}, Analysts: []research.Party{{Name: firm + "研究员"}},
		}
	}
	a, revision := report("甲", "R10", "1", days.Start), report("甲", "R10", "2", days.End)
	b, update := report("乙", "R20", "1", days.Start), report("乙", "R20", "2", days.End)
	revision.Previous, update.Previous = a.Origin.ID, b.Origin.ID
	raw := must(json.Marshal([]research.Archive{{Catalog: catalog, Dates: days, Through: late, Status: research.Complete, Rows: []research.Report{a, b, revision, update}}}))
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
		first, row(revision, "增持", "上调", estimate(fy, "1.60")),
		row(b, "", "", estimate(fy, "2.00"), estimate(next, "0")),
		row(update, "", "", estimate(fy, "2.00"), estimate(next, "")),
	}))
	// 仅使用自建示例资料，明确声明目录和两个预测端点分别允许的用途。
	const use = guanchao.Server | guanchao.Scheduled | guanchao.Offline
	c := guanchao.NewClient(guanchao.WithEnvironment(use))
	if err := index.RegisterSearchFor(c, use); err != nil {
		log.Fatal(err)
	}
	if err := book.RegisterFor(c, use); err != nil {
		log.Fatal(err)
	}
	forecast := guanchao.Selection{Source: "forecasts", Method: model.MethodCustom}
	q := research.Query{Catalog: catalog, Dates: days, Security: "A", AsOf: early}
	// 按财年回查历史原报，保留所有可见版本。
	for _, cut := range []time.Time{early, late} {
		q.AsOf = cut
		rows := must(guanchao.Query(ctx, c, research.ForecastEndpoint(), forecast, research.ForecastQuery{Reports: q, FiscalYear: &fy}))
		for _, r := range rows.Records {
			v := r.Value
			fmt.Println(cut.Format(time.DateOnly), v.Metadata.Institution.ID, "版本", v.Report.ID.Version, "本财年 EPS", annualEPS(v.Estimates, fy))
			if v.TargetPrice != nil {
				fmt.Println("该版评级", v.Rating.Label, "目标价", v.TargetPrice.Number, v.TargetPrice.Currency)
			}
		}
	}

	// 本例也有权读取原始目录。独立检查版本，再读下一财年。
	for _, cut := range []time.Time{early, early.AddDate(0, 0, 1), late} {
		q.AsOf = cut
		showNext(ctx, c, forecast, q, next)
	}

	// 供应商未提供样本量，不套用本地参与机构数。
	published := must(research.NewConsensusIndex("published", []research.Consensus{{
		Origin: content.Origin{ID: content.ID{Namespace: "vendor", Value: "annual", Version: "1"}, Publisher: "示例供应商", Published: model.Publication{Day: days.End, Zone: "Asia/Shanghai"}},
		Market: stock.Market, Security: q.Security, Estimate: estimate(fy, "1.75"), Statistic: "中位数",
		Snapshot: "2025-06-02", Window: &model.DateRange{Start: "2025-05-04", End: "2025-06-02"},
	}}))
	if err := published.RegisterFor(c, use); err != nil {
		log.Fatal(err)
	}
	consensus := guanchao.Selection{Source: "published", Method: model.MethodCustom}
	result := must(guanchao.Query(ctx, c, research.ConsensusEndpoint(), consensus, research.ConsensusQuery{Market: stock.Market, Security: q.Security, FiscalYear: fy, AsOf: late}))
	for _, r := range result.Records {
		fmt.Println("供应商"+r.Value.Statistic, r.Value.Estimate.EPS.Number, "样本量未知", r.Value.SampleSize == nil)
		// 仅此供应商已确认按上海自然日统计。
		statsZone := "Asia/Shanghai"
		fmt.Println("统计时区", statsZone, "截面", r.Value.Snapshot, "窗口核对", statisticsTime(r.Value, statsZone))
	}
}

// 这个渠道的原始编号跨版不变，且修订替代整份报告。先查所有可见版本，
// 否则新版删掉的年份会让按财年过滤后的旧版看起来仍是当前值。
func showNext(ctx context.Context, c *guanchao.Client, forecast guanchao.Selection, q research.Query, year model.DateRange) {
	day := q.AsOf.Format(time.DateOnly)
	directory := guanchao.Selection{Source: "reports", Method: model.MethodFile}
	page, err := guanchao.Query(ctx, c, research.SearchEndpoint(), directory, q)
	if err != nil {
		fmt.Println(day, "当前版未知，已确认的历史版本数", len(page.Records), "缺口", len(page.Failures), model.ErrorKinds(err))
		return
	}
	replaced := map[content.ID]bool{}
	for _, record := range page.Records {
		replaced[record.Value.Previous] = true
	}
	current := map[string][]content.ID{}
	for _, record := range page.Records {
		id := record.Value.Origin.ID
		if !replaced[id] {
			current[id.Value] = append(current[id.Value], id)
		}
	}
	for _, number := range slices.Sorted(maps.Keys(current)) {
		if len(current[number]) != 1 {
			fmt.Println(day, number, "并列版本未决")
			continue
		}
		q.ID = current[number][0]
		rows, err := guanchao.Query(ctx, c, research.ForecastEndpoint(), forecast, research.ForecastQuery{Reports: q})
		if err != nil {
			fmt.Println(day, number, "本版预测未核实", model.ErrorKinds(err))
			continue
		}
		for _, item := range rows.Records {
			v := item.Value
			fmt.Println(day, v.Metadata.Institution.ID, "版本", q.ID.Version, "下一财年 EPS", annualEPS(v.Estimates, year))
		}
	}
}

// 本例只看人民币合并基本 EPS。
func annualEPS(estimates []research.Estimate, year model.DateRange) string {
	for _, e := range estimates {
		if e.FiscalYear == year && e.Basis == "合并基本" && e.EPS.Currency == model.CurrencyCNY {
			if e.EPS.Number == nil {
				return "缺报（" + string(e.EPS.Missing) + "）"
			}
			return e.EPS.Number.String()
		}
	}
	return "本版未列该项"
}

// 统计窗口截止日、统计截面日、公开日期依次核对。不能拿运行机器时区代替统计时区。
func statisticsTime(c research.Consensus, zone string) string {
	if zone == "" {
		return "统计依据不足"
	}
	span, err := c.Origin.Published.DatesIn(zone)
	if err != nil {
		return "时间未核实"
	}
	last := c.Snapshot
	if c.Window != nil {
		if c.Snapshot != "" && c.Window.End > c.Snapshot {
			return "时序冲突"
		}
		last = max(last, c.Window.End)
	}
	if last > span.End {
		return "时序冲突"
	}
	if last > span.Start {
		return "日内时点未决"
	}
	if c.Snapshot == "" || c.Window == nil {
		return "统计依据不足"
	}
	return "未见日期倒置"
}
