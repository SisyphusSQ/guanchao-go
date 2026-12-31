// 两笔同价大宗交易与一条跨页重放，全部为离线合成数据。
package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/flow"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	id := model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetStock, Code: "DEMO-A"}
	day := model.Date("2000-01-31")
	dates := model.DateRange{Start: day, End: day}
	pub := model.Publication{Day: day, Zone: "Asia/Shanghai"}
	price, err := model.ParseValue("9.50", model.UnitCurrency, model.CurrencyCNY)
	if err != nil {
		return err
	}
	qty, err := model.ParseValue("20", model.UnitTenThousandShares, "")
	if err != nil {
		return err
	}
	amount, err := model.ParseValue("190", model.UnitTenThousand, model.CurrencyCNY)
	if err != nil {
		return err
	}
	closePrice, err := model.ParseValue("10", model.UnitCurrency, model.CurrencyCNY)
	if err != nil {
		return err
	}

	first := flow.BlockInput{ID: id, Date: day, TradeID: "sample-1", Buyer: "营业部甲", Seller: "营业部乙",
		Published: pub, Basis: stock.Unadjusted, Trading: security.NoHalt, Currency: model.CurrencyCNY,
		Price: &price, Quantity: &qty, Amount: &amount}
	second := first
	second.TradeID = "sample-2"
	sel := guanchao.Selection{Source: "my-blocks", Method: model.MethodCustom}
	source, err := flow.NewBlockSource(sel.Source, 2, flow.BlockSeries{Venue: id.Venue, Dates: dates,
		Complete: true, Rows: []flow.BlockInput{first, second, second}})
	if err != nil {
		return err
	}
	client := guanchao.NewClient(guanchao.WithPageLimit(2))
	if err := source.Register(client); err != nil {
		return err
	}

	// 已明确指定当日收盘，实际报价的日期、价种和发布依据须独立核对。
	key := flow.BlockDay{ID: id, Date: day}
	ref := flow.BlockBenchmark{
		Target: flow.PremiumBase{Date: day, Kind: flow.ReferenceClose},
		Quote: &flow.BlockQuote{ID: id, Date: day, Kind: flow.ReferenceClose, Price: &closePrice,
			Trading: security.NoHalt, Basis: stock.Unadjusted, Status: stock.Final, Source: "my-close", Published: pub},
	}
	q := flow.BlockQuery{BlockRequest: flow.BlockRequest{Venue: id.Venue, Dates: dates, ID: id},
		AsOf: time.Date(2000, 2, 1, 0, 0, 0, 0, time.UTC), Benchmarks: map[flow.BlockDay]flow.BlockBenchmark{key: ref}}
	out, err := flow.QueryBlocks(context.Background(), client, sel, q)
	if err != nil {
		return err
	}
	for _, row := range out.Result.Records {
		t := row.Value
		fmt.Println(t.Raw.TradeID, "成交额差值（元）", t.Difference, "折溢价比率", t.Premium.Rate, t.Premium.Status)
	}
	for _, total := range out.Totals {
		fmt.Println(total.Date, "确认笔数", total.Count, "股数", total.Quantity.Known, "实报成交额（元）", total.Amount.Known)
	}
	fmt.Println("重放行数", len(out.Duplicates))
	return nil
}
