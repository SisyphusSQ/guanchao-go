// 离线回放美国经济分析局在 2025 年政府停摆后的 GDP 公告和原报。
// 来源 U.S. Bureau of Economic Analysis，逐项依据见 docs/sources/bea.md。
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/macro"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

const (
	eastern            = "America/New_York"
	q3      model.Date = "2025-09-30"
	q4      model.Date = "2025-12-31"
)

func day(d model.Date) model.Publication {
	return model.Publication{Day: d, Zone: eastern}
}

func at(text string) model.Publication {
	t, err := model.ParseInstant(text)
	if err != nil {
		log.Fatal(err)
	}
	return model.Publication{At: &t}
}

func report(end model.Date, when, version, previous, rate string) macro.Release {
	v, err := model.ParseValue(rate, model.UnitPercent, "")
	if err != nil {
		log.Fatal(err)
	}
	return macro.Release{End: end, Published: at(when), Version: version, Replaces: previous, Reference: "BEA " + version, Value: v}
}

func main() {
	d := macro.Definition{
		Key: macro.Key{Market: "US", Region: "US", Indicator: macro.GDP, Code: "GDP", Edition: "real-annualized",
			Frequency: macro.Quarterly, Basis: macro.Current, Measure: macro.PreviousPeriod, Seasonal: macro.Adjusted},
		Name: "美国实际 GDP 环比折年率", Publisher: "U.S. Bureau of Economic Analysis", Zone: eastern,
		Base: "实际 GDP 数量指数", Method: "经季节调整，按上季环比折年", Unit: model.UnitPercent,
		Archive: macro.Vintages, Ends: model.DateRange{Start: q3, End: q4},
	}
	// 只收录截至 2026-02-20 的这三份原报，使用发布方标明的正式发布时间。
	cat, err := macro.NewCatalog("us-gdp-notices", []macro.Series{{Definition: d, Releases: []macro.Release{
		report(q3, "2025-12-23T08:30:00-05:00", "Q3 Initial", "", "4.3"),
		report(q3, "2026-01-22T08:30:00-05:00", "Q3 Updated", "Q3 Initial", "4.4"),
		report(q4, "2026-02-20T08:30:00-05:00", "Q4 Advance", "", "1.4"),
	}}})
	if err != nil {
		log.Fatal(err)
	}

	// 一个日历对同一观察期只追踪一个事件。先单独查看被取消的预估报告。
	advance := macro.Event{ID: "Q3-Advance", Key: d.Key, End: q3, Notices: []macro.Notice{
		{Status: macro.Scheduled, Known: at("2025-09-25T08:30:00-04:00"), Planned: at("2025-10-30T08:30:00-04:00"), Reference: "BEA Q2 Third"},
		{Status: macro.Canceled, Known: day("2025-11-24"), Reference: "BEA 11-24 cancellation"},
	}}
	replay(cat, advance, "2025-09-26T09:00:00+08:00", "2025-11-25T01:00:00+08:00", "2025-12-24T09:00:00+08:00")

	// 另按季度追踪实际数据。三季度初值代替原第二次估计，四季度预估也曾延期。
	third := macro.Event{ID: "Q3-GDP", Key: d.Key, End: q3, Notices: []macro.Notice{
		{Status: macro.Delayed, Known: day("2025-11-20"), Planned: day("2025-11-26"), Reference: "BEA 11-20"},
		{Status: macro.Scheduled, Known: day("2025-11-24"), Planned: at("2025-12-23T08:30:00-05:00"), Reference: "BEA 11-24 replacement"},
	}}
	replay(cat, third, "2025-11-22T09:00:00+08:00", "2025-12-23T21:29:00+08:00", "2025-12-23T21:31:00+08:00", "2026-01-22T21:31:00+08:00")
	fourth := macro.Event{ID: "Q4-GDP", Key: d.Key, End: q4, Notices: []macro.Notice{
		{Status: macro.Delayed, Known: day("2025-12-10"), Planned: day("2026-01-29"), Reference: "BEA 12-10"},
		{Status: macro.Scheduled, Known: day("2026-01-07"), Planned: at("2026-02-20T08:30:00-05:00"), Reference: "BEA 01-07"},
	}}
	replay(cat, fourth, "2025-12-12T09:00:00+08:00", "2026-02-20T21:29:00+08:00", "2026-02-20T21:31:00+08:00")
}

func replay(cat *macro.Catalog, event macro.Event, cutoffs ...string) {
	cal, err := macro.NewCalendar(cat, []macro.Event{event})
	if err != nil {
		log.Fatal(err)
	}
	// 自备示例已核定个人服务器定时离线回放用途。
	const env = guanchao.Server | guanchao.Scheduled | guanchao.Offline
	client := guanchao.NewClient(guanchao.WithEnvironment(env))
	if err := cal.RegisterFor(client, env); err != nil {
		log.Fatal(err)
	}
	sel := guanchao.Selection{Source: "us-gdp-notices", Method: model.MethodCustom}
	q := macro.CalendarQuery{Zone: "Asia/Shanghai", Dates: model.DateRange{Start: "2025-10-01", End: "2026-02-28"}}
	for _, cut := range cutoffs {
		q.AsOf = at(cut).At.Time()
		r, err := guanchao.Query(context.Background(), client, macro.CalendarEndpoint(), sel, q)
		if err != nil {
			if errors.Is(err, model.ErrTimeUncertain) {
				fmt.Println(cut, event.ID, "当日公告时刻不明")
				continue
			}
			log.Fatal(err)
		}
		for _, row := range r.Records {
			e := row.Value
			stamp := fmt.Sprintf("%s 至 %s", e.LocalDates.Start, e.LocalDates.End)
			if e.LocalTime != nil {
				stamp = e.LocalTime.Format(time.RFC3339)
			}
			fmt.Print(cut, " ", e.ID, " ", e.Status, " ", stamp)
			for _, release := range e.Releases {
				fmt.Printf(" %s=%s%%", release.Version, release.Value.Number)
			}
			if len(e.OtherReleases) > 0 {
				fmt.Printf(" 另报 %d 份", len(e.OtherReleases))
			}
			fmt.Println()
		}
	}
}
