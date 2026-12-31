// 演示调用方自有长表的历史查询。数据和来源标识均为合成。
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/macro"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/table"
)

const samples = `series,end,published,version,replaces,value,unit,currency,reference
east,2024-03-31,2024-04-16T10:00:00+08:00,first,,15.20,hundred_million_currency,CNY,q1-1
east,2024-03-31,2024-08-10T17:00:00+08:00,final,first,15.11,hundred_million_currency,CNY,q1-2
east,2024-09-30,2024-10-18,first,,18.64,hundred_million_currency,CNY,q3-1
`

func main() {
	if err := run(context.Background()); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context) error {
	d := macro.Definition{
		Key: macro.Key{Market: "CN", Region: "east", Indicator: macro.GDP, Code: "Q-GDP", Component: "total", Edition: "demo",
			Frequency: macro.Quarterly, Basis: macro.Current, Measure: macro.Level, Seasonal: macro.Unadjusted},
		Name: "地区生产总值", Publisher: "自编调查", Zone: "Asia/Shanghai", Base: "现价", Method: "样本地区季度生产总值",
		Ends: model.DateRange{Start: "2024-03-31", End: "2024-09-30"}, Archive: macro.Vintages, Unit: model.UnitHundredMillion, Currency: model.CurrencyCNY,
	}
	catalog, err := macro.Read(ctx, "stat-example", strings.NewReader(samples), macro.Sheet{
		Options: table.Options{Format: table.CSV}, Definitions: map[string]macro.Definition{"east": d},
	})
	if err != nil {
		return err
	}
	// 自备示例已核定个人服务器定时离线回放用途。
	const env = guanchao.Server | guanchao.Scheduled | guanchao.Offline
	client := guanchao.NewClient(guanchao.WithEnvironment(env))
	if err = catalog.RegisterFor(client, env); err != nil {
		return err
	}
	sel := guanchao.Selection{Source: "stat-example", Method: model.MethodFile}
	for _, series := range catalog.Find(macro.Filter{Key: macro.Key{Indicator: macro.GDP, Region: "east"}}) {
		q := macro.Query{Key: series.Key, Ends: model.DateRange{Start: series.Ends.Start, End: series.Ends.Start}}
		for _, stamp := range []string{"2024-08-10T16:59:59+08:00", "2024-08-10T17:00:00+08:00", "2024-10-19T09:30:00+08:00"} {
			at, err := model.ParseInstant(stamp)
			if err != nil {
				return err
			}
			q.AsOf = at.Time()
			if stamp == "2024-10-19T09:30:00+08:00" {
				q.Ends = series.Ends
			}
			r, err := guanchao.Query(ctx, client, macro.SeriesEndpoint(), sel, q)
			if err != nil && !errors.Is(err, model.ErrPartial) {
				return err
			}
			fmt.Println(stamp, r.Completeness)
			for _, row := range r.Records {
				item := row.Value
				v := item.Selected
				fmt.Println(item.Period.Start, item.Period.End, v.Version, v.Value.Number, v.Value.Unit, v.Value.Currency, "旧版数", len(item.Earlier))
			}
			for _, f := range r.Failures {
				if !errors.Is(f.Err, macro.ErrPeriod) {
					return f.Err
				}
				fmt.Println("缺期", f.Coverage.Dates.Start)
			}
		}
	}
	return nil
}
