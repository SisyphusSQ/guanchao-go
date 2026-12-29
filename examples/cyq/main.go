// 合成三日行情和股本，自行复算不同衰减下的期末筹码估算。
package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/equity"
	"github.com/SisyphusSQ/guanchao-go/indicator"
	"github.com/SisyphusSQ/guanchao-go/model"
	"github.com/SisyphusSQ/guanchao-go/stock"
	"github.com/SisyphusSQ/guanchao-go/stock/adjust"
)

func shares(x int64) model.Value {
	n := model.DecimalFromInt(x)
	return model.Value{Number: &n, Unit: model.UnitShare}
}

func cny(x int64) model.Value {
	n := model.DecimalFromInt(x)
	return model.Value{Number: &n, Unit: model.UnitCurrency, Currency: model.CurrencyCNY}
}

func run(ctx context.Context) error {
	id := model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetStock, Code: "000008"}
	days := []model.Date{"2000-01-03", "2000-01-04", "2000-01-05"}
	dates := model.DateRange{Start: days[0], End: days[2]}
	var rows []stock.DailyInput
	for i, x := range []struct{ low, high, close, volume int64 }{{10, 10, 10, 30}, {10, 10, 10, 0}, {11, 13, 12, 60}} {
		rows = append(rows, stock.DailyInput{ID: id, Date: days[i], Basis: stock.Unadjusted, Status: stock.Final, Version: "quotes-v1",
			Open: cny(x.close), Low: cny(x.low), High: cny(x.high), Close: cny(x.close), Volume: shares(x.volume), Amount: cny(x.close * x.volume)})
	}
	src, err := stock.NewDailySource("demo-quotes", stock.DailySeries{ID: id, Dates: dates, Rows: rows})
	if err != nil {
		return err
	}
	c := guanchao.NewClient()
	if err := src.Register(c); err != nil {
		return err
	}
	daily, err := stock.QueryDaily(ctx, c, guanchao.Selection{Source: "demo-quotes", Method: model.MethodCustom}, stock.DailyRequest{ID: id, Dates: dates, Expected: days})
	if err != nil {
		return err
	}
	capital, err := equity.NewCapitalBook("demo-shares", []equity.CapitalChange{{
		Disclosure: equity.Disclosure{ID: id, PlanID: "balance", Version: "v1", Reference: "balance-01", Published: model.Publication{Day: "1999-12-31", Zone: "Asia/Shanghai"}},
		Class:      equity.AShare, Scope: equity.Unrestricted, Mode: equity.Snapshot, Effective: dates.Start, Through: dates.End, Reason: "合成期初股本",
		ShareCounts: equity.ShareCounts{Total: shares(100), ClassTotal: shares(100), Circulating: shares(100), Restricted: shares(0)},
	}}, nil)
	if err != nil {
		return err
	}
	in := indicator.CYQInput{Daily: daily, Capital: capital, AsOf: time.Date(2000, 1, 6, 8, 0, 0, 0, time.UTC),
		Adjustment: adjust.Input{ExDates: []adjust.ExDate{}}, // 合成期间明确无除权。
	}
	for _, text := range []string{"1", "0.5"} {
		decay, err := model.ParseDecimal(text)
		if err != nil {
			return err
		}
		params := indicator.CYQParams{Class: equity.AShare, Scope: equity.Unrestricted, Scale: 0, Decay: decay, MinTradingDays: 2}
		r, err := indicator.CYQ(ctx, in, params)
		if err != nil {
			return err
		}
		e := r.Estimate
		fmt.Printf("%s 筹码估算 %s 衰减 %s\n", e.Date, r.Method, r.Params.Decay)
		for _, band := range e.Distribution {
			fmt.Printf("[%s,%s] 每档 %s 区间权重 %s\n", band.Low, band.High, band.PerTick.RatString(), band.Weight.RatString())
		}
		fmt.Printf("平均成本 %s %s 获利比例 %s\n", e.AverageCost.FloatString(2), r.Currency, e.ProfitRatio.RatString())
		fmt.Printf("70%% [%s,%s] 集中度 %s，90%% [%s,%s] 集中度 %s\n",
			e.Cost70.Low, e.Cost70.High, e.Cost70.Concentration.RatString(), e.Cost90.Low, e.Cost90.High, e.Cost90.Concentration.RatString())
	}
	return nil
}

func main() {
	if err := run(context.Background()); err != nil {
		log.Fatal(err)
	}
}
