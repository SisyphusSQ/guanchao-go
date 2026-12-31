// 自编日线和三天短场次，仅用内存中的股票记录和日历，不加载外部行情。
package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/indicator"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

var id = model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetStock, Code: "000008"}

func quote(day model.Date, close, spread, volume int64) stock.DailyInput {
	cny := func(x int64) model.Value {
		n := model.DecimalFromInt(x)
		return model.Value{Number: &n, Unit: model.UnitCurrency, Currency: model.CurrencyCNY}
	}
	shares := model.DecimalFromInt(volume)
	return stock.DailyInput{ID: id, Date: day, Basis: stock.Unadjusted, Status: stock.Final,
		Open: cny(close), High: cny(close + spread), Low: cny(close - spread), Close: cny(close),
		Volume: model.Value{Number: &shares, Unit: model.UnitShare}, Amount: cny(close * volume)}
}

// 缺失原因与真实零分开显示。
func printLine(name string, line indicator.Line) {
	fmt.Print(name)
	for _, v := range line.Values {
		if v.Number == nil {
			fmt.Print(" ", v.Missing)
		} else {
			fmt.Printf(" %.4f", *v.Number)
		}
	}
	fmt.Println()
}

func prices() error {
	var bars []stock.Bar
	for i, c := range []int64{10, 12, 11, 15, 14} {
		day, err := model.Date("2000-01-01").AddDays(i)
		if err != nil {
			return err
		}
		b, err := stock.NormalizeDaily(quote(day, c, 1, 100))
		if err != nil {
			return err
		}
		bars = append(bars, stock.Bar{DailyBar: b, Period: stock.Day})
	}
	for _, f := range []struct {
		name string
		calc func([]stock.Bar, int) (indicator.Line, error)
	}{{"MA", indicator.MA}, {"EMA", indicator.EMA}, {"RSI", indicator.RSI}, {"ATR", indicator.ATR}} {
		line, err := f.calc(bars, 2)
		if err != nil {
			return err
		}
		printLine(f.name, line)
	}
	m, err := indicator.MACD(bars, 2, 3, 2)
	if err != nil {
		return err
	}
	printLine("DIF", m.DIF)
	printLine("DEA", m.DEA)
	printLine("柱", m.Histogram)
	k, err := indicator.KDJ(bars, 2, 2, 2)
	if err != nil {
		return err
	}
	printLine("K", k.K)
	printLine("D", k.D)
	printLine("J", k.J)
	b, err := indicator.BOLL(bars, 2, 2)
	if err != nil {
		return err
	}
	printLine("上轨", b.Upper)
	printLine("中轨", b.Middle)
	printLine("下轨", b.Lower)
	hv, err := indicator.HistoricalVolatility(bars, 2, indicator.Annualization{Period: stock.Day, PeriodsPerYear: 252})
	if err != nil {
		return err
	}
	printLine("年化波动率", hv)
	return nil
}

func volume(ctx context.Context) error {
	dates := model.DateRange{Start: "2000-01-01", End: "2000-01-03"}
	info := calendar.Info{Market: id.Market, Venue: id.Venue, Zone: "Asia/Shanghai", Dates: dates,
		Source: "demo-sessions", Method: model.MethodCustom, Origin: model.OriginRaw}
	zone := time.FixedZone("CST", 8*3600)
	var days []calendar.Day
	var rows []stock.BarInput
	for j, volumes := range [][3]int64{{10, 20, 30}, {20, 20, 40}, {0, 35, 70}} {
		am := time.Date(2000, 1, 1+j, 11, 28, 0, 0, zone)
		pm := time.Date(2000, 1, 1+j, 13, j, 0, 0, zone)
		day := model.Date(am.Format(time.DateOnly))
		days = append(days, calendar.Day{Date: day, Status: calendar.Open,
			Published: model.Publication{Day: "1999-11-01", Zone: info.Zone},
			Sessions: []calendar.Session{
				{Kind: calendar.Continuous, Period: model.TimeRange{Start: am, End: am.Add(2 * time.Minute)}},
				{Kind: calendar.Continuous, Period: model.TimeRange{Start: pm, End: pm.Add(time.Minute)}},
			}})
		for k, start := range []time.Time{am, am.Add(time.Minute), pm} {
			at, err := model.ParseInstant(start.Format(time.RFC3339))
			if err != nil {
				return err
			}
			rows = append(rows, stock.BarInput{DailyInput: quote(day, 10, 0, volumes[k]), Period: stock.Minute1, Label: stock.StartLabel, At: &at})
		}
	}
	cal, err := calendar.New(info, days)
	if err != nil {
		return err
	}
	sel := guanchao.Selection{Source: "demo-bars", Method: model.MethodCustom}
	src, err := stock.NewBarSource(sel.Source, stock.BarSeries{ID: id, Dates: dates, Period: stock.Minute1, Rows: rows})
	if err != nil {
		return err
	}
	client := guanchao.NewClient()
	if err := src.Register(client); err != nil {
		return err
	}
	asOf := time.Date(2000, 1, 3, 15, 0, 0, 0, zone)
	q := stock.BarRequest{ID: id, Dates: dates, Period: stock.Minute1, Calendar: cal, AsOf: asOf}
	result, err := stock.QueryBars(ctx, client, sel, q)
	if err != nil {
		return err
	}
	var bars []stock.Bar
	for _, row := range result.Result.Records {
		bars = append(bars, row.Value)
	}
	line, err := indicator.VolumeRatio(ctx, bars, 2, cal, asOf)
	if err != nil {
		return err
	}
	printLine("量比", line)
	return nil
}

func main() {
	if err := prices(); err != nil {
		log.Fatal(err)
	}
	if err := volume(context.Background()); err != nil {
		log.Fatal(err)
	}
}
