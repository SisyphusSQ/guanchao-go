// 本示例只读自编的两条分笔和一份独立汇总，无需联网。
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	"github.com/SisyphusSQ/guanchao-go/v2/stock/tradecsv"
)

const input = `交易所,证券代码,源序号,时间,成交价,成交量,成交额,方向,合并笔数
XSHE,DEMO,52,2000-02-02T10:00:04+08:00,12.10,2,2415,up,3
XSHE,DEMO,41,2000-02-02T10:00:04+08:00,12.00,1,1202,,2
`

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	start := time.Date(2000, 2, 2, 10, 0, 0, 0, time.FixedZone("CST", 8*3600))
	w := stock.EventWindow{
		ID:  model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetStock, Code: "DEMO"},
		Day: "2000-02-02", Version: "demo-session",
		Times: model.TimeRange{Start: start, End: start.Add(time.Minute)},
	}
	o := tradecsv.Options{
		Source: "synthetic",
		Series: stock.EventSeries{Window: w, Precision: model.PrecisionSecond, PageSize: 1},
		Grain:  stock.TradeGrain{Kind: stock.Grouped}, Basis: stock.Unadjusted,
		Currency: model.CurrencyCNY, VolumeUnit: model.UnitLot, SharesPerLot: 100, AmountUnit: model.UnitCurrency,
	}
	src, err := tradecsv.Read(strings.NewReader(input), o)
	if err != nil {
		return err
	}
	c := guanchao.NewClient(guanchao.WithPageLimit(2))
	if err := src.Register(c); err != nil {
		return err
	}
	sel := guanchao.Selection{Source: o.Source, Method: model.MethodCustom}
	trades, err := stock.QueryTrades(context.Background(), c, sel, stock.TradeRequest{EventWindow: w, Grain: o.Grain})
	if err != nil {
		return err
	}
	for _, row := range trades.Result.Records {
		v := row.Value
		fmt.Println("源序号", v.Sequence, "合并笔数", v.Count, "方向", v.Direction)
	}
	// 汇总只覆盖这一分钟，给出 2 条分笔。不能填原始成交笔数之和 5。
	n := 2
	shares, amount := model.DecimalFromInt(300), model.DecimalFromInt(3618)
	summary := stock.TradeSummary{
		ID: w.ID, Day: w.Day, Times: w.Times, Grain: o.Grain, Basis: stock.Unadjusted,
		Status: stock.Final, Reference: "demo-independent", Total: &n,
		Volume: model.Value{Number: &shares, Unit: model.UnitShare},
		Amount: model.Value{Number: &amount, Unit: model.UnitCurrency, Currency: model.CurrencyCNY},
	}
	diff, err := stock.CompareTradeWindow(trades, summary)
	if err != nil && !errors.Is(err, stock.ErrMissingAmount) {
		return err
	}
	fmt.Println("分笔条数", diff.Records, "股数差", diff.Volume.Difference)
	if diff.Amount != nil {
		fmt.Println("金额差（元）", diff.Amount.Difference)
	} else {
		fmt.Println("缺少成交额的分笔条数", diff.MissingAmounts)
	}
	return err
}
