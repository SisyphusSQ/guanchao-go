// 本地合成日历与历史。先核对开市情况，再以同一信息截止点查询稳定身份。
package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
)

func main() {
	ctx := context.Background()
	scope := security.Scope{Market: "CN", Venue: "XSHE", Asset: "stock"}
	days := model.DateRange{Start: "2024-06-03", End: "2024-06-04"}
	first := model.DateRange{Start: days.Start, End: days.Start}
	second := model.DateRange{Start: days.End, End: days.End}
	pub := model.Publication{Day: "2024-06-05", Zone: "Asia/Shanghai"}
	asOf := time.Date(2024, 6, 6, 0, 0, 0, 0, time.UTC)
	cal, err := calendar.New(calendar.Info{
		Market: scope.Market, Venue: scope.Venue, Zone: pub.Zone, Dates: days,
		Source: "demo-calendar", Method: model.MethodCustom, Origin: model.OriginRaw,
	}, []calendar.Day{
		{Date: days.Start, Status: calendar.Open, Published: pub},
		{Date: days.End, Status: calendar.Open, Published: pub},
	})
	if err != nil {
		log.Fatal(err)
	}

	// 真实使用中，ID 来自有历史依据的名录，不能用今天仍在市的证券列表筛选。
	const id security.ID = "sample"
	const source = "demo-history"
	h, err := security.NewHistory(source, []security.Timeline{{
		Scope: scope, ID: id,
		Listings: []security.Period[security.Listing]{
			{Key: "listing", Value: security.Listed, Dates: days, Published: pub},
		},
		FullNames: []security.Period[string]{
			{Key: "entity", Value: "合成雨辰公司", Dates: days, Published: pub},
		},
		ShortNames: []security.Period[string]{
			{Key: "name", Value: "雨辰", Dates: first, Published: pub},
			{Key: "renamed", Value: "ST雨辰", Dates: second, Published: pub},
		},
		Risks: []security.Period[security.Risk]{
			{Key: "normal", Value: security.NoWarning, Dates: first, Published: pub},
			{Key: "warning", Value: security.OtherWarning, Dates: second, Published: pub},
		},
	}})
	if err != nil {
		log.Fatal(err)
	}
	// 两组自造资料均允许在本人服务器定时查询。环境声明本身不启动定时任务。
	const env = guanchao.Server | guanchao.Scheduled
	client := guanchao.NewClient(guanchao.WithEnvironment(env))
	if err := h.RegisterListingFor(client, env); err != nil {
		log.Fatal(err)
	}
	if err := h.RegisterRiskFor(client, env); err != nil {
		log.Fatal(err)
	}
	sel := guanchao.Selection{Source: source, Method: model.MethodCustom}
	open, err := cal.TradingDays(ctx, days, asOf)
	if err != nil {
		log.Fatal(err)
	}
	for _, day := range open.Records {
		q := security.HistoryQuery{Scope: scope, ID: id, Day: day.Value.Date, AsOf: asOf}
		listing, err := guanchao.Query(ctx, client, security.ListingEndpoint(), sel, q)
		if err != nil {
			log.Fatal(err)
		}
		risk, err := guanchao.Query(ctx, client, security.RiskEndpoint(), sel, q)
		if err != nil {
			log.Fatal(err)
		}
		v := listing.Records[0].Value
		fmt.Println(v.Day, v.ShortName.Value, v.Listing.Value, risk.Records[0].Value.Risk.Value)
	}
}
