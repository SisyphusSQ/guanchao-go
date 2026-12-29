// 在完全合成的市场中，先用全天逐笔核对回封，再用单个定稿收盘价计算次日表现。
package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/SisyphusSQ/guanchao-go"
	"github.com/SisyphusSQ/guanchao-go/calendar"
	"github.com/SisyphusSQ/guanchao-go/equity"
	"github.com/SisyphusSQ/guanchao-go/model"
	"github.com/SisyphusSQ/guanchao-go/security"
	"github.com/SisyphusSQ/guanchao-go/signal"
	"github.com/SisyphusSQ/guanchao-go/stock"
)

func money(n int64) *model.Value {
	d := model.DecimalFromInt(n)
	return &model.Value{Unit: model.UnitCurrency, Currency: model.CurrencyCNY, Number: &d}
}

func shares(n int64) model.Value {
	d := model.DecimalFromInt(n)
	return model.Value{Unit: model.UnitShare, Number: &d}
}

// 示例市场首日仅开放一分钟，成交价为 10、11、10、11 元，各 100 股。
// 自备数据须另行取得独立定稿日线、覆盖范围和序号证据。
func attachTrades(ctx context.Context, in *signal.LimitInput) error {
	start, err := model.ParseInstant("2026-07-06T10:00:00+08:00")
	if err != nil {
		return err
	}
	w := stock.EventWindow{ID: in.ID, Day: in.Date, Version: "ticks", Times: model.TimeRange{Start: start.Time(), End: start.Time().Add(time.Minute)}}
	grain := stock.TradeGrain{Kind: stock.Tick}
	var ticks []stock.TradeInput
	for _, print := range []struct {
		seq   uint64
		stamp string
		price int64
	}{
		{41, "10:00:01", 10}, {42, "10:00:07", 11}, {43, "10:00:07", 10}, {44, "10:00:24", 11},
	} {
		at, err := model.ParseInstant(string(in.Date) + "T" + print.stamp + "+08:00")
		if err != nil {
			return err
		}
		event := stock.Event{ID: in.ID, Day: in.Date, At: at, Version: w.Version, Basis: stock.Unadjusted, Sequence: print.seq}
		ticks = append(ticks, stock.TradeInput{Event: event, Grain: grain, Price: *money(print.price), Amount: money(100 * print.price), Volume: shares(100)})
	}
	c := guanchao.NewClient()
	sel := guanchao.Selection{Source: "local-sample", Method: model.MethodCustom}
	trades, err := stock.NewTradeSource(sel.Source, stock.EventSeries{Window: w, Precision: model.PrecisionSecond, PageSize: 2}, grain, ticks)
	if err != nil {
		return err
	}
	if err = trades.Register(c); err != nil {
		return err
	}
	stream, err := stock.QueryTrades(ctx, c, sel, stock.TradeRequest{EventWindow: w, Grain: grain, Expected: &stock.SequenceRange{First: 41, Last: 44}})
	if err != nil {
		return err
	}
	dates := model.DateRange{Start: in.Date, End: in.Date}
	bar := stock.DailyInput{ID: in.ID, Date: in.Date, Version: "day-v1", Basis: stock.Unadjusted, Status: stock.Final,
		Open: *money(10), High: *money(11), Low: *money(10), Close: *money(11), Volume: shares(400), Amount: *money(4200)}
	source, err := stock.NewDailySource(sel.Source, stock.DailySeries{ID: in.ID, Dates: dates, Rows: []stock.DailyInput{bar}})
	if err != nil {
		return err
	}
	if err = source.Register(c); err != nil {
		return err
	}
	daily, err := stock.QueryDaily(ctx, c, sel, stock.DailyRequest{ID: in.ID, Dates: dates})
	if err != nil {
		return err
	}
	in.Daily, in.Trades = &daily, &stream
	in.Terms = &stock.TradeDayTerms{FullDay: w.Times, Reference: "sample-session"}
	return nil
}

func run(ctx context.Context) error {
	id := model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetStock, Code: "DEMO"}
	dates := model.DateRange{Start: "2026-07-06", End: "2026-07-07"}
	info := calendar.Info{Market: id.Market, Venue: id.Venue, Zone: "Asia/Shanghai", Source: "demo-calendar", Method: model.MethodCustom, Origin: model.OriginRaw, Dates: dates}
	announced := model.Publication{Day: "2026-07-01", Zone: info.Zone}
	cal, err := calendar.New(info, []calendar.Day{
		{Date: dates.Start, Status: calendar.Open, Version: "v1", Published: announced},
		{Date: dates.End, Status: calendar.Open, Version: "v1", Published: announced},
	})
	if err != nil {
		return err
	}
	profile := signal.LimitProfile{Class: equity.AShare, Board: signal.LimitMain, Risk: security.NoWarning, Stage: signal.LimitRegular}
	day := func(date model.Date, base int64) signal.LimitInput {
		return signal.LimitInput{ID: id, Date: date, Trading: security.NoHalt, Profile: profile, Base: money(base),
			Evidence: signal.LimitEvidence{Version: "demo-v1", Reference: "demo-observation", Published: model.Publication{Day: date, Zone: info.Zone}}}
	}
	first, next := day(dates.Start, 10), day(dates.End, 11)
	if err := attachTrades(ctx, &first); err != nil {
		return err
	}
	next.FinalClose = money(12)
	out, err := signal.AnalyzeLimits(ctx, signal.LimitQuery{IDs: []model.InstrumentID{id}, Calendar: cal, Dates: dates, AsOf: time.Date(2026, 7, 8, 0, 0, 0, 0, time.UTC),
		Rules: signal.CNLimitRules(), Policy: signal.LimitHaltBreak, Inputs: []signal.LimitInput{first, next}})
	if err != nil {
		return err
	}
	for _, r := range out.Result.Records {
		d := r.Value
		fmt.Printf("%s 涨停价 %s 收盘 %s 收盘涨停 %t\n", d.Date, d.Upper.Price, d.Close, *d.Upper.AtClose)
		if path := d.Upper.Path; path != nil {
			fmt.Printf("首次触板 %s 末次进入 %s 开板 %d 次 回封 %d 次\n", path.First.At, path.Last.At, path.Openings, path.Reseals)
		} else {
			fmt.Println("仅知收盘，盘中路径未知")
		}
	}
	pool := out.Stats[1].Yesterday
	fmt.Printf("昨日涨停 %d 只，可比 %d 只，平均涨跌幅 %s\n", len(pool.Members), pool.Denominator, pool.Mean.RatString())
	if n, eligible, rate := pool.Advancement(); rate != nil {
		fmt.Printf("今日继续收涨停 %d 只，可判断 %d 只，晋级率 %s\n", n, eligible, rate.RatString())
	}
	return nil
}

func main() {
	if err := run(context.Background()); err != nil {
		log.Fatal(err)
	}
}
