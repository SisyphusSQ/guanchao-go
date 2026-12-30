// 只按内置的公开年度安排计算，不访问交易所、读取凭据或下载文件。
package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/calendar"
	"github.com/SisyphusSQ/guanchao-go/calendar/cn"
	"github.com/SisyphusSQ/guanchao-go/model"
)

func run(ctx context.Context) error {
	client := guanchao.NewClient(guanchao.WithEnvironment(guanchao.Offline))
	// 固定重放时点，避免按当前时间提前采用尚未公布的下年安排。
	asOf := time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC)
	for _, venue := range []model.Venue{model.VenueXSHG, model.VenueXSHE, model.VenueBJSE} {
		plan, err := cn.Plan(venue)
		if err != nil {
			return err
		}
		info := plan.Info()
		scope := guanchao.Scope{Market: info.Market, Venue: venue, Granularity: "day", Dates: &info.Dates}
		sel := guanchao.Selection{Source: info.Source, Method: info.Method}
		if err := guanchao.RegisterFor(client, calendar.Endpoint(), info.Source, info.Method,
			[]guanchao.Scope{scope}, plan, guanchao.Offline); err != nil {
			return err
		}
		req := calendar.Request{Market: info.Market, Venue: venue, Zone: info.Zone, AsOf: asOf,
			Dates: model.DateRange{Start: "2026-12-31", End: "2027-01-04"}}
		result, err := guanchao.Query(ctx, client, calendar.Endpoint(), sel, req)
		if err != nil {
			return err
		}
		next, err := plan.Next(req.Dates.Start, false, asOf)
		if err != nil {
			return err
		}
		fmt.Printf("%s %s 计划 %d 天，跨年首个开市日 %s，版本 %s\n",
			result.Meta.Source, venue, len(result.Records), next.Date, next.Version)
		for _, s := range next.Sessions {
			fmt.Printf("  %s–%s %s\n", s.Period.Start.Format("15:04"), s.Period.End.Format("15:04"), s.Kind)
		}
	}
	return nil
}

func main() {
	if err := run(context.Background()); err != nil {
		log.Fatal(err)
	}
}
