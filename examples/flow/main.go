// 合成分档与互联互通数据，所有日期和价格仅作计算示例。
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/flow"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func disclosure(d model.Date) flow.FlowEvidence {
	return flow.FlowEvidence{Publisher: "synthetic", Reference: "sample", Version: "v1", Published: model.Publication{Day: d, Zone: "Asia/Shanghai"}}
}

func run() error {
	start, end := model.Date("2024-08-16"), model.Date("2024-08-19")
	asOf := time.Date(2024, 8, 20, 0, 0, 0, 0, time.UTC)
	id := model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetETF, Code: "DEMO"}
	dates := model.DateRange{Start: start, End: end}
	selected := guanchao.Selection{Source: "my-samples", Method: model.MethodCustom}
	info := calendar.Info{Market: id.Market, Venue: id.Venue, Zone: "Asia/Shanghai", Source: selected.Source, Method: selected.Method, Origin: model.OriginRaw, Dates: dates}
	pub := disclosure("2024-08-01").Published
	cal, err := calendar.New(info, []calendar.Day{
		{Date: start, Status: calendar.Open, Published: pub},
		{Date: "2024-08-17", Status: calendar.Closed, Published: pub},
		{Date: "2024-08-18", Status: calendar.Closed, Published: pub},
		{Date: end, Status: calendar.Open, Published: pub},
	})
	if err != nil {
		return err
	}
	def := flow.OrderDefinition{Kind: flow.Estimate, Method: "demo", Band: "大单", Criteria: "成交额不低于 30 万元", Direction: "主动买入减主动卖出", Currency: model.CurrencyCNY}
	buy, err := model.ParseValue("100", model.UnitTenThousand, model.CurrencyCNY)
	if err != nil {
		return err
	}
	sell, err := model.ParseValue("75", model.UnitTenThousand, model.CurrencyCNY)
	if err != nil {
		return err
	}
	row := flow.OrderFlow{ID: id, Point: flow.FlowPoint{Date: start}, Frequency: flow.Daily, Definition: def, Evidence: disclosure(start), Amounts: flow.Amounts{Buy: &buy, Sell: &sell}}
	last := row
	last.Point.Date, last.Evidence, last.Amounts.Sell = end, disclosure(end), &buy
	funds, err := flow.NewSecurityFlowSource(selected.Source, 1, row, last)
	if err != nil {
		return err
	}
	zero, err := model.ParseValue("0", model.UnitCurrency, model.CurrencyCNY)
	if err != nil {
		return err
	}
	channel := flow.ConnectSeries{Channel: flow.ShenzhenNorth, Field: flow.ConnectSell, Frequency: flow.Daily, Kind: flow.Official}
	cross, err := flow.NewConnectSource(selected.Source, 1, flow.ConnectInput{ConnectSeries: channel, Point: row.Point, Evidence: row.Evidence, Value: &zero})
	if err != nil {
		return err
	}
	c := guanchao.NewClient()
	if err = funds.Register(c); err != nil {
		return err
	}
	if err = cross.Register(c); err != nil {
		return err
	}

	ctx := context.Background()
	window, err := flow.TradingWindow(cal, end, 2, asOf)
	if err != nil {
		return err
	}
	orders, err := flow.QuerySecurityFlows(ctx, c, selected, flow.SecurityFlowQuery{Calendar: cal, AsOf: asOf,
		SecurityFlowRequest: flow.SecurityFlowRequest{ID: id, Frequency: flow.Daily, Band: def.Band, Dates: window}})
	if err != nil {
		return err
	}
	if orders.Window != nil {
		fmt.Println("ETF 分档估算", orders.Expected, "个交易日，合计净额（元）", orders.Window.Net)
	}

	stats, err := flow.QueryConnect(ctx, c, selected, flow.ConnectQuery{AsOf: asOf,
		ConnectRequest: flow.ConnectRequest{ConnectSeries: channel, Dates: dates}, Expected: []flow.FlowPoint{row.Point, last.Point}})
	if err != nil && !errors.Is(err, model.ErrPartial) {
		return err
	}
	for _, item := range stats.Result.Records {
		fmt.Println(item.Value.Raw.Point.Date, "深股通卖出（元）", item.Value.Converted.Normalized.Number)
	}
	for _, gap := range stats.Gaps {
		fmt.Println(gap.Point.Date, "该字段已停止披露", errors.Is(gap.Err, flow.ErrConnectField))
	}
	return nil
}
