// 合成来源，演示如何按用户时区查看计划、延期与真正公布的数值。
package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/macro"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func at(s string) model.Publication {
	v, err := model.ParseInstant(s)
	if err != nil {
		log.Fatal(err)
	}
	return model.Publication{At: &v}
}

func main() {
	d := macro.Definition{
		Key: macro.Key{Market: "US", Region: "demo", Indicator: macro.Employment, Code: "demo-change", Edition: "sample",
			Frequency: macro.Monthly, Basis: macro.Current, Seasonal: macro.Unspecified, Measure: macro.Level},
		Name: "示例就业变化", Publisher: "合成", Base: "人数", Method: "示例本月净增", Zone: "America/New_York",
		Unit: model.UnitPerson, Archive: macro.Vintages, Ends: model.DateRange{Start: "2024-02-29", End: "2024-02-29"},
	}
	count := model.DecimalFromInt(2050)
	r := macro.Release{End: d.Ends.End, Published: at("2024-03-11T16:05:00-04:00"), Version: "first", Reference: "sample-3",
		Value: model.Value{Number: &count, Unit: model.UnitPerson}}
	series, err := macro.NewCatalog("events-demo", []macro.Series{{Definition: d, Releases: []macro.Release{r}}})
	if err != nil {
		log.Fatal(err)
	}
	cal, err := macro.NewCalendar(series, []macro.Event{{ID: "demo-feb", Key: d.Key, End: r.End, Notices: []macro.Notice{
		{Status: macro.Scheduled, Known: at("2024-02-12T12:00:00Z"), Planned: at("2024-03-08T16:00:00-05:00"), Reference: "sample-1"},
		{Status: macro.Delayed, Known: at("2024-03-08T15:30:00-05:00"), Planned: at("2024-03-11T16:00:00-04:00"), Reference: "sample-2"},
	}}})
	if err != nil {
		log.Fatal(err)
	}
	// 自备示例已核定个人服务器定时离线回放用途。
	const env = guanchao.Server | guanchao.Scheduled | guanchao.Offline
	client := guanchao.NewClient(guanchao.WithEnvironment(env))
	if err := cal.RegisterFor(client, env); err != nil {
		log.Fatal(err)
	}
	sel := guanchao.Selection{Source: "events-demo", Method: model.MethodCustom}
	q := macro.CalendarQuery{Zone: "Asia/Shanghai", Dates: model.DateRange{Start: "2024-03-01", End: "2024-03-31"}}
	for _, as := range []string{"2024-03-08T20:00:00Z", "2024-03-11T20:01:00Z", "2024-03-11T20:05:00Z"} {
		q.AsOf = at(as).At.Time()
		result, err := guanchao.Query(context.Background(), client, macro.CalendarEndpoint(), sel, q)
		if err != nil {
			log.Fatal(err)
		}
		for _, row := range result.Records {
			e := row.Value
			fmt.Printf("%s %s %s", e.ID, e.Status, e.LocalTime.Format(time.RFC3339))
			if n := len(e.Releases); n != 0 {
				fmt.Printf(" 公布 %s 人", e.Releases[n-1].Value.Number)
			}
			fmt.Println()
		}
	}
}
