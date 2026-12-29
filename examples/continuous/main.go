// 运行 go run ./examples/continuous。合约、场次、持仓和报价均为合成输入。
package main

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/calendar"
	"github.com/SisyphusSQ/guanchao-go/derivative"
	"github.com/SisyphusSQ/guanchao-go/model"
	"github.com/SisyphusSQ/guanchao-go/table"
)

const header = "合约代码,前结算,今开盘,最高价,最低价,今收盘,今结算,成交量,成交金额,持仓量,持仓变化\n"

func run() error {
	ctx := context.Background()
	dates := model.DateRange{Start: "2024-06-17", End: "2024-06-19"}
	p := model.Publication{Day: "2024-01-03", Zone: "Asia/Shanghai"}
	s := derivative.Schedule{Market: model.MarketCN, Venue: model.VenueCFFEX, Asset: model.AssetFuture, Product: "DEMO", Zone: p.Zone, Dates: dates}
	tick, err := model.ParseDecimal("0.2")
	if err != nil {
		return err
	}
	var data derivative.Data
	for _, code := range []string{"DEMO2407", "DEMO2408"} {
		month := "2024-" + code[6:]
		last := model.Date(month + "-15")
		id := model.InstrumentID{Market: s.Market, Venue: s.Venue, Asset: s.Asset, Code: code}
		k := derivative.Key{ID: id, Product: s.Product, Month: month, Kind: derivative.Listed}
		data.Contracts = append(data.Contracts, derivative.Contract{Key: k, Listed: "2024-01-05", LastTrading: last, Expiry: last, Published: p, Reference: "demo-contract"})
		data.Rules = append(data.Rules, derivative.Rule{Key: k, Valid: dates, Published: p, Reference: "demo-rule", Version: "v1", PriceUnit: "指数点",
			Currency: model.CurrencyCNY, Multiplier: model.DecimalFromInt(100), MultiplierUnit: "元/点", Tick: tick, OpenInterest: "单边"})
	}
	var files []derivative.FutureFile
	for i, rows := range []string{
		"DEMO2407,44,46,48,44,46,46,10,5,90,1\nDEMO2408,82,82,86,82,84,84,10,8,80,-1",
		"DEMO2407,46,46,48,44,47,46,5,2,80,-10\nDEMO2408,84,84,88,84,86.2,86,30,26,92,12",
		"DEMO2407,46,48,50,46,48,48,10,5,72,-8\nDEMO2408,86,86,92,84,90,88,40,35,100,8",
	} {
		d, err := dates.Start.AddDays(i)
		if err != nil {
			return err
		}
		start, err := model.ParseInstant(string(d) + "T09:00:00+08:00")
		if err != nil {
			return err
		}
		period := model.TimeRange{Start: start.Time(), End: start.Time().Add(6 * time.Hour)}
		s.Days = append(s.Days, derivative.SessionDay{Day: calendar.Day{Date: d, Version: "demo", Published: p, Status: calendar.Open,
			Sessions: []calendar.Session{{Kind: calendar.Continuous, Period: period}}}})
		report := derivative.FutureReport{FutureDay: derivative.FutureDay{Venue: s.Venue, Product: s.Product, Date: d}, Version: "v1", Reference: "demo-day",
			Published: model.Publication{Day: d, Zone: s.Zone}, VolumeBasis: derivative.SingleSided, PositionBasis: derivative.SingleSided}
		files = append(files, derivative.FutureFile{FutureReport: report, PriceUnit: "指数点", Reader: strings.NewReader(header + rows), Options: table.Options{Format: table.CSV}})
	}
	data.Schedules = []derivative.Schedule{s}
	catalog, err := derivative.NewCatalog("own-contracts", data)
	if err != nil {
		return err
	}
	b, err := derivative.ReadFutures(ctx, "own-days", catalog, files...)
	if err != nil {
		return err
	}
	client := guanchao.NewClient()
	if err := b.RegisterContinuous(client); err != nil {
		return err
	}
	q := derivative.ContinuousQuery{Venue: s.Venue, Product: s.Product, Dates: model.DateRange{Start: "2024-06-18", End: dates.End},
		AsOf: time.Date(2024, 6, 20, 0, 0, 0, 0, time.UTC), Metric: derivative.MainByInterest}
	result, err := guanchao.Query(ctx, client, derivative.FutureContinuousEndpoint(), guanchao.Selection{Source: "own-days", Method: model.MethodCompute}, q)
	if err != nil {
		return err
	}
	for _, row := range result.Records {
		d := row.Value
		if d.Roll != nil {
			fmt.Println("换月", d.Roll.From.ID.Code, "→", d.Roll.To.ID.Code, "锚点", d.Roll.Anchor, "价差", d.Roll.Gap)
		}
		fmt.Println(d.Date, d.Spec.ID.Code, "收盘", d.Daily.Close, "结算", d.Daily.Settlement, "调整后", d.AdjustedClose)
	}
	return showSnapshot(ctx, catalog, data.Contracts[1].Key)
}

func showSnapshot(ctx context.Context, catalog *derivative.Catalog, key derivative.Key) error {
	at, err := model.ParseInstant("2024-06-19T11:00:00.000+08:00")
	if err != nil {
		return err
	}
	available, err := model.ParseInstant("2024-06-19T11:00:02+08:00")
	if err != nil {
		return err
	}
	bid, ask := model.DecimalFromInt(86), model.DecimalFromInt(88)
	b, err := derivative.NewFutureSnapshots("own-ticks", catalog, []derivative.FutureTick{
		{Key: key, At: at, Available: available, Reference: "demo-quote", PriceUnit: "指数点", Bid: &bid, Ask: &ask},
	})
	if err != nil {
		return err
	}
	r, err := b.Snapshot(ctx, derivative.SnapshotQuery{Key: key, AsOf: available.Time().Add(time.Second), MaxAge: 5 * time.Second})
	if err != nil {
		return err
	}
	v := r.Records[0].Value
	fmt.Println(v.Tick.Key.ID.Code, v.Session.Time.TradingDay, "买一", v.Tick.Bid, "卖一", v.Tick.Ask, "延迟", *r.Meta.Delay, "报价年龄", v.Age)
	return nil
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
