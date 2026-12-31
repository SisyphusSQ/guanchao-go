// 使用合成合约和场次，按周五夜盘所属的周一交易日选择适用规格。
package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/derivative"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func run() error {
	id := model.InstrumentID{Market: "CN", Venue: "SHFE", Asset: "future", Code: "demo2409"}
	key := derivative.Key{ID: id, Product: "demo", Month: "2024-09", Kind: derivative.Listed}
	published := model.Publication{Day: "2024-05-20", Zone: "Asia/Shanghai"}
	contract := derivative.Contract{Key: key, Aliases: []string{"demo409"}, Listed: "2024-05-22",
		LastTrading: "2024-09-13", Expiry: "2024-09-13", Published: published, Reference: "demo-listing"}
	initial := derivative.Rule{Key: key, Published: published, Version: "v1", Reference: "demo-rule",
		Valid:      model.DateRange{Start: "2024-05-22", End: "2024-06-16"},
		Multiplier: model.DecimalFromInt(10), MultiplierUnit: "吨/手",
		Tick: model.DecimalFromInt(2), PriceUnit: "元/吨", Currency: "CNY", OpenInterest: "单边", Settlement: "实物交割"}
	next := initial
	next.Valid = model.DateRange{Start: "2024-06-17", End: "2024-09-13"}
	next.Version, next.Tick = "v2", model.DecimalFromInt(1)

	start, err := model.ParseInstant("2024-06-14T21:00:00+08:00")
	if err != nil {
		return err
	}
	end, err := model.ParseInstant("2024-06-15T02:30:00+08:00")
	if err != nil {
		return err
	}
	night := calendar.Session{Kind: derivative.Night, Period: model.TimeRange{Start: start.Time(), End: end.Time()}}
	monday := calendar.Day{Date: "2024-06-17", Status: calendar.Open, Published: published, Version: "demo-session", Sessions: []calendar.Session{night}}
	schedule := derivative.Schedule{Market: id.Market, Venue: id.Venue, Asset: id.Asset, Product: key.Product, Zone: "Asia/Shanghai",
		Dates: model.DateRange{Start: monday.Date, End: monday.Date}, Days: []derivative.SessionDay{{Day: monday}}}
	data := derivative.Data{Contracts: []derivative.Contract{contract}, Rules: []derivative.Rule{initial, next}, Schedules: []derivative.Schedule{schedule}}
	catalog, err := derivative.NewCatalog("my-specs", data)
	if err != nil {
		return err
	}

	ctx := context.Background()
	asOf := time.Date(2024, 6, 17, 8, 0, 0, 0, time.UTC)
	const env = guanchao.Server | guanchao.Scheduled | guanchao.Offline
	client := guanchao.NewClient(guanchao.WithEnvironment(env))
	if err := catalog.RegisterContractsFor(client, id.Asset, env); err != nil {
		return err
	}
	sel := guanchao.Selection{Source: "my-specs", Method: model.MethodCustom}
	directory, err := guanchao.Query(ctx, client, derivative.ContractEndpoint(), sel, derivative.ContractQuery{Market: id.Market, Venue: id.Venue, Asset: id.Asset,
		Code: "demo409", Month: "2024-09", Date: "2024-06-14", AsOf: asOf})
	if err != nil {
		return err
	}
	spec := directory.Records[0].Value // 指定代码后，查询成功表示唯一匹配。
	fmt.Println("原始代码", spec.ID.Code, "周五适用", spec.Rule.Version, "最小价位", spec.Rule.Tick, spec.Rule.PriceUnit)

	if err := catalog.RegisterSessionsFor(client, id.Asset, env); err != nil {
		return err
	}
	at, err := model.ParseInstant("2024-06-14T16:15:00.0030Z")
	if err != nil {
		return err
	}
	r, err := guanchao.Query(ctx, client, derivative.SessionEndpoint(), sel, derivative.SessionQuery{Key: spec.Key, At: at, AsOf: asOf})
	if err != nil {
		return err
	}
	for _, row := range r.Records {
		hit := row.Value
		local, err := hit.Time.LocalDate()
		if err != nil {
			return err
		}
		fmt.Println("原始时刻", hit.Time.At, "上海自然日", local, "交易日", hit.Time.TradingDay)
		fmt.Println("夜盘适用", hit.Rule.Version, "最小价位", hit.Rule.Tick, hit.Rule.PriceUnit)
	}
	return nil
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
