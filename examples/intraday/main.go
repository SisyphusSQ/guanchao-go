// 仅使用合成输入。示例的日期、时段、订单、成交和价格均非真实市场数据。
package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	ctx := context.Background()
	sel := guanchao.Selection{Source: "synthetic", Method: model.MethodCustom}
	// 自编输入在个人服务器定时离线回放，不代表其他数据源也具备相同授权。
	const env = guanchao.Server | guanchao.Scheduled | guanchao.Offline
	c := guanchao.NewClient(guanchao.WithEnvironment(env), guanchao.WithPageLimit(3))
	at, err := model.ParseInstant("2000-02-02T10:00:12+08:00")
	if err != nil {
		return err
	}
	// 合成市场当天仅有一个一分钟场次。
	begin := at.Time().Truncate(time.Minute)
	w := stock.EventWindow{ID: model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHG, Asset: model.AssetStock, Code: "DEMO"},
		Day: "2000-02-02", Version: "example", Times: model.TimeRange{Start: begin, End: begin.Add(time.Minute)}}
	s := stock.EventSeries{Window: w, Precision: model.PrecisionSecond, PageSize: 1}
	e := stock.Event{ID: w.ID, Day: w.Day, Version: w.Version, At: at, Basis: stock.Unadjusted}
	b := stock.BookInput{Event: e, Depth: 5}
	for rank := 1; rank <= 5; rank++ {
		p := money(11 - int64(rank))
		n := shares(100)
		b.Bids = append(b.Bids, stock.LevelInput{Rank: rank, Price: &p, Quantity: &n})
		b.Asks = append(b.Asks, stock.LevelInput{Rank: rank, Empty: true})
	}
	book, err := stock.NewBookSource(sel.Source, s, []stock.BookInput{b})
	if err != nil {
		return err
	}
	if err = book.RegisterFor(c, env); err != nil {
		return err
	}
	books, err := stock.QueryBook(ctx, c, sel, stock.BookRequest{EventWindow: w, Depth: 5})
	if err != nil {
		return err
	}
	for _, r := range books.Result.Records {
		fmt.Println("买方有效档数", r.Value.Bids.Available, "卖一状态", r.Value.Asks.Levels[0].State)
	}

	// 两笔独立成交发生在同一秒。来源只为第二笔报告主动方。
	grain := stock.TradeGrain{Kind: stock.Tick}
	amount := money(1000)
	e.Sequence = 21
	a := stock.TradeInput{Event: e, Grain: grain, Price: money(10), Volume: shares(100), Amount: &amount}
	second := a
	second.Sequence, second.Direction = 22, stock.SellerInitiated
	trades, err := stock.NewTradeSource(sel.Source, s, grain, []stock.TradeInput{second, a})
	if err != nil {
		return err
	}
	if err = trades.RegisterFor(c, env); err != nil {
		return err
	}
	ticks, err := stock.QueryTrades(ctx, c, sel, stock.TradeRequest{EventWindow: w, Grain: grain, Expected: &stock.SequenceRange{First: 21, Last: 22}})
	if err != nil {
		return err
	}
	for _, r := range ticks.Result.Records {
		fmt.Println(r.Value.Sequence, r.Value.At, r.Value.Direction)
	}

	// 另一份独立的合成日线。该例已知统计范围恰好是上面的一分钟。
	dates := model.DateRange{Start: w.Day, End: w.Day}
	bar := stock.DailyInput{ID: w.ID, Date: w.Day, Basis: stock.Unadjusted, Status: stock.Final,
		Open: money(10), High: money(10), Low: money(10), Close: money(10), Volume: shares(200), Amount: money(2000)}
	source, err := stock.NewDailySource(sel.Source, stock.DailySeries{ID: w.ID, Dates: dates, Rows: []stock.DailyInput{bar}})
	if err != nil {
		return err
	}
	if err = source.RegisterFor(c, env); err != nil {
		return err
	}
	daily, err := stock.QueryDaily(ctx, c, sel, stock.DailyRequest{ID: w.ID, Dates: dates})
	if err != nil {
		return err
	}
	diff, err := stock.CompareTradeDay(ticks, daily, stock.TradeDayTerms{FullDay: w.Times, Reference: "demo-session"})
	if err != nil {
		return err
	}
	fmt.Println("与日线的股数差和金额差", diff.Volume.Difference, diff.Amount.Difference)
	return nil
}

func money(i int64) model.Value {
	n := model.DecimalFromInt(i)
	return model.Value{Number: &n, Unit: model.UnitCurrency, Currency: model.CurrencyCNY}
}

func shares(i int64) model.Value {
	n := model.DecimalFromInt(i)
	return model.Value{Number: &n, Unit: model.UnitShare}
}
