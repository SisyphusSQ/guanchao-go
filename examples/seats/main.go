// 示例中的标的、席位和金额均为合成数据，无需网络或凭据。
package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/flow"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	ctx := context.Background()
	id := model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetStock, Code: "DEMO-A"}
	day := model.DateRange{Start: "2000-01-31", End: "2000-01-31"}
	buy, err := model.ParseValue("1.25", model.UnitTenThousand, model.CurrencyCNY)
	if err != nil {
		return err
	}
	sell, err := model.ParseValue("600", model.UnitCurrency, model.CurrencyCNY)
	if err != nil {
		return err
	}

	// 合成来源确认同一席位事实同时出现在两个榜位，且两条原因共用榜单。
	a := flow.BoardInput{
		Key:       flow.BoardKey{ID: id, Period: day, Kind: flow.DailyBoard, Scope: "sample", Currency: model.CurrencyCNY},
		Published: model.Publication{Day: day.End, Zone: "Asia/Shanghai"},
		Reason:    "原因甲", Expected: flow.Depth{Buy: 1, Sell: 1},
		Seats: []flow.SeatInput{
			{Fact: "row-A", Name: "匿名机构", Kind: flow.Institution, Anonymous: true, Side: flow.BuySide, Rank: 1, Amounts: flow.Amounts{Buy: &buy}},
			{Fact: "row-A", Name: "匿名机构", Kind: flow.Institution, Anonymous: true, Side: flow.SellSide, Rank: 1, Amounts: flow.Amounts{Sell: &sell}},
		},
	}
	b := a
	b.Reason = "原因乙"
	sel := guanchao.Selection{Source: "my-seats", Method: model.MethodCustom}
	source, err := flow.NewLeaderSource(sel.Source, 1, flow.BoardSeries{
		Venue: id.Venue, Dates: day, Complete: true, Rows: []flow.BoardInput{a, b},
	})
	if err != nil {
		return err
	}
	c := guanchao.NewClient(guanchao.WithPageLimit(2))
	if err := source.Register(c); err != nil {
		return err
	}

	q := flow.LeaderRequest{Venue: id.Venue, Dates: day, AsOf: time.Date(2000, 2, 1, 0, 0, 0, 0, time.UTC)}
	market, err := flow.QueryLeaders(ctx, c, sel, q)
	if err != nil {
		return err
	}
	for _, t := range market.Totals {
		fmt.Println("合成事件", t.Events, "去重席位", t.Seats, "前列席位净额（元）", t.Net)
	}
	q.Filter = flow.SeatFilter{Reason: "原因乙", Side: flow.BuySide, Kind: flow.Institution}
	one, err := flow.QuerySeats(ctx, c, sel, id, q)
	if err != nil {
		return err
	}
	for _, r := range one.Result.Records {
		for _, s := range r.Value.Seats {
			for _, rank := range s.Ranks {
				fmt.Println(rank.Reason, "买榜原排名", rank.Number, "原报买入（万元）", rank.Original.Buy.Number, "折合（元）", s.Money.Buy.Normalized.Number)
			}
		}
	}
	return nil
}
