// 用合成目录区分同产品的两项份额、场内外渠道和独立 ETF。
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

func main() {
	ctx := context.Background()
	snapshot := fund.Snapshot{
		Market: model.MarketCN, Dates: model.DateRange{Start: "2024-03-01", End: "2024-03-31"},
		Published: model.Publication{Day: "2024-03-01", Zone: "Asia/Shanghai"}, Complete: true,
		Entries: []fund.Entry{
			{Product: fund.Product{ID: "P", Name: "云岭指数", Code: "000077", Manager: "示例甲", Categories: []fund.Category{fund.Index, fund.LOF}},
				Shares: []fund.Share{
					{ID: "one", Code: "000077", Class: "A", Routes: []fund.Route{{Channel: fund.OffExchange, Code: "000077"}, {Channel: fund.Exchange, Code: "100077", Venue: model.VenueXSHE}}},
					{ID: "two", Code: "000078", Class: "C", Routes: []fund.Route{{Channel: fund.OffExchange, Code: "000078"}}},
				}},
			{Product: fund.Product{ID: "Q", Name: "云岭跨境", Code: "500077", Manager: "示例乙", Categories: []fund.Category{fund.Index, fund.ETF, fund.QDII}},
				Shares: []fund.Share{{ID: "base", Code: "500077", Class: fund.SingleClass, Routes: []fund.Route{{Channel: fund.Exchange, Code: "500077", Venue: model.VenueXSHG}}}}},
		},
	}
	d, err := fund.NewDirectory("demo-funds", []fund.Snapshot{snapshot})
	if err != nil {
		log.Fatal(err)
	}
	client := guanchao.NewClient()
	if err := d.Register(client); err != nil {
		log.Fatal(err)
	}
	selection := guanchao.Selection{Source: "demo-funds", Method: model.MethodCustom}
	q := fund.Query{Market: model.MarketCN, Day: "2024-03-04", AsOf: time.Date(2024, 3, 4, 0, 0, 0, 0, time.UTC), Contains: "云岭"}
	result, err := guanchao.Query(ctx, client, fund.DirectoryEndpoint(), selection, q)
	if err != nil && !errors.Is(err, model.ErrPartial) {
		log.Fatal(err)
	}
	for _, gap := range result.Failures {
		fmt.Println("资料缺口", gap.Object)
	}
	for _, r := range result.Records {
		c := r.Value
		if c.Share != nil {
			fmt.Println(c.Product.Name, c.Product.Categories, c.Share.Class, c.Share.Code)
		}
	}
	// 仍须用精确条件核对，不能直接取模糊结果第一行。
	q.Contains, q.ProductCode, q.Class = "", "000077", "A"
	a, err := d.Resolve(ctx, q)
	if err != nil {
		log.Fatal(err)
	}
	id, err := a.Instrument(model.VenueXSHE)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("场内", id.Market, id.Venue, id.Asset, id.Code)
	back, err := d.Resolve(ctx, fund.Query{Market: id.Market, Venue: id.Venue, TradingCode: id.Code, Day: q.Day, AsOf: q.AsOf})
	if err != nil {
		log.Fatal(err)
	}
	key, err := back.Key()
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("份额", key.Market, key.Product, key.Share, back.Share.Code)
}
