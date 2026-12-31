// 只用自编数据验证分段、量额及出处。日期和交易安排均不代表实际市场。
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	"github.com/SisyphusSQ/guanchao-go/v2/stock/reconcile"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	ctx := context.Background()
	id := model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetStock, Code: "000008"}
	const day model.Date = "2000-02-01"
	one := model.DateRange{Start: day, End: day}
	zone := time.FixedZone("CST", 8*3600)
	at := func(h, m int) time.Time { return time.Date(2000, 2, 1, h, m, 0, 0, zone) }

	// 合成日历在一周中只开这一天，两个独立的短场次。下午临时推迟。
	week := model.DateRange{Start: "2000-01-31", End: "2000-02-06"}
	var days []calendar.Day
	for d := week.Start; d <= week.End; d, _ = d.AddDays(1) {
		v := calendar.Day{Date: d, Status: calendar.Holiday, Published: model.Publication{Day: "2000-01-02", Zone: "Asia/Shanghai"}}
		if d == day {
			v.Status = calendar.Open
			v.Sessions = []calendar.Session{
				{Kind: calendar.Continuous, Period: model.TimeRange{Start: at(11, 28), End: at(11, 30)}},
				{Kind: calendar.Continuous, Period: model.TimeRange{Start: at(13, 7), End: at(13, 9)}},
			}
		}
		days = append(days, v)
	}
	cal, err := calendar.New(calendar.Info{Market: id.Market, Venue: id.Venue, Zone: "Asia/Shanghai", Dates: week,
		Source: "demo-calendar", Method: model.MethodCustom, Origin: model.OriginRaw}, days)
	if err != nil {
		return err
	}

	// 每分钟按单一价格成交 100 股，原价和金额均按人民币分填入。
	var minutes []stock.BarInput
	for i, stamp := range []time.Time{at(11, 29), at(11, 30), at(13, 8), at(13, 9)} {
		instant, err := model.ParseInstant(stamp.Format(time.RFC3339))
		if err != nil {
			return err
		}
		price := []int64{1200, 1250, 1180, 1220}[i]
		v := base(id, day, price, price, price, price, 100, price*100)
		minutes = append(minutes, stock.BarInput{DailyInput: v, Period: stock.Minute1, Label: stock.EndLabel, At: &instant})
	}
	// 另一份手写周线，按首个交易日标记。
	weekly := stock.BarInput{DailyInput: base(id, day, 1200, 1250, 1180, 1220, 400, 485000), Period: stock.Week, Label: stock.StartLabel}
	sel := guanchao.Selection{Source: "my-bars", Method: model.MethodCustom}
	// 自编场景中两组记录在 14:30 一起取得。实际使用时需另核每批资料的实收时刻。
	collected, err := model.ParseInstant(at(14, 30).Format(time.RFC3339))
	if err != nil {
		return err
	}
	src, err := stock.NewCollectedBarSource(sel.Source, collected,
		stock.BarSeries{ID: id, Period: stock.Minute1, Dates: one, Rows: minutes},
		stock.BarSeries{ID: id, Period: stock.Week, Dates: one, Rows: []stock.BarInput{weekly}})
	if err != nil {
		return err
	}
	// 自编输入在个人服务器定时离线回放，不代表其他数据源也具备相同授权。
	const env = guanchao.Server | guanchao.Scheduled | guanchao.Offline
	c := guanchao.NewClient(guanchao.WithEnvironment(env))
	if err = src.RegisterFor(c, env); err != nil {
		return err
	}
	q := stock.BarRequest{ID: id, Dates: one, Period: stock.Minute5, Calendar: cal, AsOf: at(15, 0)}
	five, err := stock.Aggregate(ctx, c, sel, q, stock.Minute1)
	if err != nil {
		return err
	}
	for _, r := range five.Result.Records {
		b := r.Value
		fmt.Println(b.At.Time().Format("15:04"), b.Count, b.Window.Short, b.Status, b.Volume.Normalized.Number, b.Amount.Normalized.Number)
	}
	q.Period = stock.Week
	raw, err := stock.QueryBars(ctx, c, sel, q)
	if err != nil {
		return err
	}
	derived, err := stock.Aggregate(ctx, c, sel, q, stock.Minute1)
	if err != nil {
		return err
	}
	for _, result := range []stock.BarResult{raw, derived} {
		if len(result.Result.Records) != 1 {
			return errors.New("周线条数异常")
		}
		b := result.Result.Records[0].Value
		fmt.Println(result.Result.Meta.Origin, b.Count, b.Open.Normalized.Number, b.High.Normalized.Number,
			b.Low.Normalized.Number, b.Close.Normalized.Number, b.Volume.Normalized.Number, b.Amount.Normalized.Number)
	}
	report, err := reconcile.BarPairs(id, stock.Week, raw, derived, reconcile.Terms{
		Prices: reconcile.SameScope, Trading: reconcile.SameScope, Reference: "example-two-sessions",
	})
	if err != nil {
		return err
	}
	fmt.Println("同源", report.SameSource, "取得时刻", report.Left.Input.Collected, "相符字段", report.Equal)
	return nil
}

func base(id model.InstrumentID, d model.Date, o, h, l, c, v, a int64) stock.DailyInput {
	n := model.DecimalFromInt(v)
	cents := func(i int64) model.Value {
		price := model.DecimalFromInt(i)
		return model.Value{Number: &price, Unit: model.UnitCent, Currency: model.CurrencyCNY}
	}
	return stock.DailyInput{ID: id, Date: d, Basis: stock.Unadjusted, Status: stock.Final, Version: "demo-v1",
		Open: cents(o), High: cents(h), Low: cents(l), Close: cents(c), Volume: model.Value{Number: &n, Unit: model.UnitShare}, Amount: cents(a)}
}
