// 用合成报告区分预告上下界、快报、正式披露与按报表复算的指标。
package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/finance"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func money(n int64) *model.Value {
	x := model.DecimalFromInt(n)
	return &model.Value{Number: &x, Unit: model.UnitCurrency, Currency: model.CurrencyCNY}
}

func run() error {
	ctx := context.Background()
	k := finance.ReportKey{ID: model.InstrumentID{Market: "CN", Venue: "XSHE", Asset: "stock", Code: "000007"},
		Period: model.DateRange{Start: "2024-01-01", End: "2024-03-31"}, Scope: finance.Consolidated, Currency: model.CurrencyCNY, Standard: "example"}
	release := func(stage finance.Stage, day model.Date, band finance.Band) finance.Notice {
		return finance.Notice{Report: k, Stage: stage, Version: "v1", Published: model.Publication{Day: day, Zone: "Asia/Shanghai"},
			Reference: "example-" + string(day), Figures: []finance.Figure{{Account: finance.NetProfit, Label: "净利润", Value: band}}}
	}
	guide := release(finance.Guidance, "2024-04-01", finance.Band{Upper: money(100)})
	change := release(finance.Guidance, "2024-04-05", finance.Band{Lower: money(-60), Upper: money(-40)})
	change.Version, change.Replaces = "v2", guide.Version
	flash := release(finance.Flash, "2024-04-10", finance.Band{Point: money(-49)})
	final := release(finance.Formal, "2024-04-20", finance.Band{Point: money(-50)})
	index, err := finance.NewDisclosures("my-reports", []finance.Notice{final, change, guide, flash})
	if err != nil {
		return err
	}
	asOf := time.Date(2024, 4, 21, 0, 0, 0, 0, time.UTC)
	releases, err := index.Lookup(ctx, finance.DisclosureQuery{Report: k, AsOf: asOf, History: true})
	if err != nil {
		return err
	}
	for _, row := range releases.Records {
		n := row.Value
		v := n.Figures[0].Value
		fmt.Print(n.Published.Day, " ", n.Stage, " ", n.Version, " 净利润（元） ")
		switch {
		case v.Point != nil:
			fmt.Println(v.Point.Number)
		case v.Lower == nil:
			fmt.Println("上限", v.Upper.Number)
		case v.Upper == nil:
			fmt.Println("下限", v.Lower.Number)
		default:
			fmt.Println(v.Lower.Number, "至", v.Upper.Number)
		}
	}

	// 仅使用正式利润表复算本报告期净利率。
	filing := finance.Filing{Report: k, Kind: finance.IncomeStatement, Published: final.Published, Version: final.Version, Reference: final.Reference}
	lines := []finance.Line{
		{Label: finance.Revenue.Label(), Column: finance.Current, Raw: "1000", Unit: model.UnitCurrency, Currency: k.Currency},
		{Label: finance.NetProfit.Label(), Column: finance.Current, Raw: "-50", Unit: model.UnitCurrency, Currency: k.Currency},
	}
	b, err := finance.NewBook("my-reports", []finance.Sheet{{Filing: filing, Lines: lines}})
	if err != nil {
		return err
	}
	ratios, err := b.Ratios(ctx, finance.RatioQuery{Report: k, AsOf: asOf, Indicators: []finance.Indicator{finance.NetMargin}})
	if err != nil {
		return err
	}
	for _, row := range ratios.Records {
		r := row.Value
		fmt.Println(r.Formula, r.Numerator, "/", r.Denominator, "=", r.Value.Number, r.Value.Unit)
	}
	return nil
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
