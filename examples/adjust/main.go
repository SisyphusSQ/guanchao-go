// 两个交易日的合成原价和同日现金、送股、转增、配股示例。
package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/equity"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
	"github.com/SisyphusSQ/guanchao-go/v2/stock/adjust"
)

var (
	id    = model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHE, Asset: model.AssetStock, Code: "000007"}
	dates = model.DateRange{Start: "2024-07-02", End: "2024-07-03"}
)

func number(s string, unit model.Unit) model.Value {
	var currency model.Currency
	if unit == model.UnitCurrency {
		currency = model.CurrencyCNY
	}
	n, err := model.ParseValue(s, unit, currency)
	if err != nil {
		log.Fatal(err)
	}
	return n
}

func quote(d model.Date, text string) stock.DailyInput {
	// 非收盘列为自建占位。实际使用时直接传入已核验的 QueryDaily 结果。
	p := number(text, model.UnitCurrency)
	return stock.DailyInput{ID: id, Date: d, Basis: stock.Unadjusted, Status: stock.Final, Open: p, High: p, Low: p, Close: p,
		Volume: number("100", model.UnitShare), Amount: number("10000", model.UnitCurrency)}
}

func main() {
	ctx := context.Background()
	src, err := stock.NewDailySource("own-quotes", stock.DailySeries{ID: id, Dates: dates,
		Rows: []stock.DailyInput{quote(dates.Start, "100"), quote(dates.End, "60")}})
	if err != nil {
		log.Fatal(err)
	}
	client := guanchao.NewClient()
	if err := src.Register(client); err != nil {
		log.Fatal(err)
	}
	result, err := stock.QueryDaily(ctx, client, guanchao.Selection{Source: "own-quotes", Method: model.MethodCustom},
		stock.DailyRequest{ID: id, Dates: dates, Expected: []model.Date{dates.Start, dates.End}})
	if err != nil {
		log.Fatal(err)
	}

	ten := model.DecimalFromInt(10)
	ex := equity.Dates{Ex: dates.End}
	pub := model.Publication{Day: "2024-06-25", Zone: "Asia/Shanghai"}
	plan := equity.Plan{Disclosure: equity.Disclosure{ID: id, PlanID: "distribution", Version: "first", Reference: "distribution-01", Published: pub},
		Stage: equity.Implemented, Actions: []equity.Action{
			{Kind: equity.CashDividend, Base: &ten, Amount: number("20", model.UnitCurrency), Tax: equity.Gross, Dates: ex},
			{Kind: equity.BonusShares, Base: &ten, Amount: number("2", model.UnitShare), Dates: ex},
			{Kind: equity.Capitalization, Base: &ten, Amount: number("3", model.UnitShare), Dates: ex},
		}}
	// 可认配 300 股，实际只发行 250 股，分开记录。
	issue, price := number("250", model.UnitShare), number("10", model.UnitCurrency)
	rights := equity.Plan{Disclosure: equity.Disclosure{ID: id, PlanID: "rights", Version: "done", Reference: "rights-01", Published: pub},
		Stage: equity.Implemented, Actions: []equity.Action{{Kind: equity.RightsIssue, Base: &ten, Amount: number("3", model.UnitShare),
			Price: &price, Issued: &issue, Dates: ex}}}
	book, err := equity.NewBook("own-actions", []equity.Plan{plan, rights})
	if err != nil {
		log.Fatal(err)
	}
	input := adjust.Input{Actions: book, ExDates: []adjust.ExDate{{Date: dates.End, Previous: dates.Start,
		Expected: []equity.Kind{equity.CashDividend, equity.BonusShares, equity.Capitalization, equity.RightsIssue},
		Rights:   &adjust.RightsBasis{Shares: number("1000", model.UnitShare), Reference: "base-01", Published: pub}}}}
	q := adjust.Query{ID: id, Dates: dates, AsOf: time.Date(2024, time.July, 4, 9, 0, 0, 0, time.UTC), Scale: 4, Rounding: model.RoundHalfEven}
	for _, d := range []adjust.Direction{adjust.Forward, adjust.Backward} {
		q.Direction = d
		s, err := adjust.Prices(ctx, result, q, input)
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println(d, s.Anchor, s.Steps[0].ReferencePrice.RatString())
		for _, row := range s.Result.Records {
			p := row.Value
			fmt.Println(p.Raw.Date, p.Raw.Close.Normalized.Number, p.Ratio.RatString(), p.Adjusted.Close)
		}
	}
}
