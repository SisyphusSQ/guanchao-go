// 合成报告中的两个份额共享同一份产品组合。原始代码相同，市场不同。
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/fund"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func number(raw string, u model.Unit, c model.Currency) model.Value {
	n, err := model.ParseValue(raw, u, c)
	if err != nil {
		log.Fatal(err)
	}
	return n
}

func main() {
	report := fund.HoldingReport{
		Market: "CN", Product: "sample", Covers: []fund.ShareID{"one", "two"},
		Kind: fund.Quarterly, Period: model.DateRange{Start: "2024-01-01", End: "2024-03-31"},
		Published: model.Publication{Day: "2024-04-18", Zone: "Asia/Shanghai"},
		Version:   "v1", Scope: fund.TopTen, RowsComplete: false,
		Positions: []fund.Holding{
			{Rank: 1, Raw: fund.HoldingCode{Market: "甲", Code: "000077"}, Quantity: number("1300", model.UnitShare, ""),
				MarketValue: number("12400.00", model.UnitCurrency, "CNY"), Weight: number("3.10%", model.UnitPercent, "")},
			{Rank: 4, Raw: fund.HoldingCode{Market: "乙", Code: "000077"}, Quantity: number("300", model.UnitShare, ""),
				MarketValue: number("5000.00", model.UnitCurrency, "CNY"), Weight: number("1.25%", model.UnitPercent, "")},
		},
	}
	mapped, err := report.WithMappings(map[fund.HoldingCode]model.InstrumentID{
		{Market: "甲", Code: "000077"}: {Market: "CN", Venue: "XSHE", Asset: model.AssetStock, Code: "000077"},
		{Market: "乙", Code: "000077"}: {Market: "HK", Venue: "XHKG", Asset: model.AssetStock, Code: "00077"},
	})
	if err != nil {
		log.Fatal(err)
	}
	index, err := fund.NewHoldings("demo-holdings", []fund.HoldingReport{mapped})
	if err != nil {
		log.Fatal(err)
	}
	// 合成资料允许在个人服务器的定时任务中读取。实际接入前须逐项核实授权。
	env := guanchao.Server | guanchao.Scheduled
	client := guanchao.NewClient(guanchao.WithEnvironment(env))
	if err := index.RegisterFor(client, env); err != nil {
		log.Fatal(err)
	}
	sel := guanchao.Selection{Source: "demo-holdings", Method: model.MethodCustom}
	q := fund.HoldingQuery{Market: report.Market, Product: report.Product, Shares: report.Covers,
		Level: fund.ProductLevel, Kind: report.Kind, Period: report.Period}
	for _, date := range []string{"2024-03-31", "2024-04-18", "2024-04-19"} {
		q.AsOf, err = time.Parse(time.DateOnly, date)
		if err != nil {
			log.Fatal(err)
		}
		result, err := guanchao.Query(context.Background(), client, fund.HoldingsEndpoint(), sel, q)
		fmt.Println(date, result.Completeness)
		if errors.Is(err, model.ErrTimeUncertain) {
			fmt.Println("当天披露时刻未知")
			continue
		}
		if err != nil && !errors.Is(err, model.ErrPartial) && !errors.Is(err, model.ErrNotCovered) {
			log.Fatal(err)
		}
		for _, r := range result.Records {
			fmt.Println("产品", r.Value.Product, "持仓日", r.Value.Effective, "披露范围", r.Value.Scope)
			for _, h := range r.Value.Positions {
				if h.Instrument != nil {
					fmt.Println(h.Rank, h.Instrument.Market, h.Raw.Code, h.Instrument.Code, h.MarketValue.Currency, h.MarketValue.Number)
				}
			}
		}
		for _, gap := range result.Failures {
			fmt.Println("覆盖限制", gap.Object)
		}
	}
}
