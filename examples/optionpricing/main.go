// 运行 go run ./examples/optionpricing。合约、标的、日表和供应商数值均为自制示例。
package main

import (
	"context"
	"errors"
	"fmt"
	"log"

	"github.com/SisyphusSQ/guanchao-go/derivative"
	"github.com/SisyphusSQ/guanchao-go/fund"
	"github.com/SisyphusSQ/guanchao-go/model"
)

func percent(text string) *model.Value {
	v, err := model.ParseValue(text, model.UnitPercent, "")
	if err != nil {
		log.Fatal(err)
	}
	return &v
}

func run() error {
	at, err := model.ParseInstant("2024-06-17T15:00:00+08:00")
	if err != nil {
		return err
	}
	expiry, err := model.ParseInstant("2025-06-17T15:00:00+08:00")
	if err != nil {
		return err
	}
	const date model.Date = "2024-06-17"
	target := derivative.OptionTarget{ETF: &derivative.ETFReference{
		Share:      fund.ShareKey{Market: model.MarketCN, Product: "sample", Share: "exchange"},
		Instrument: model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHG, Asset: model.AssetETF, Code: "DEMO"},
	}}
	key := derivative.Key{Product: "demo", Kind: derivative.Listed, Month: "2025-06",
		ID: model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHG, Asset: model.AssetOption, Code: "DEMO-C"}}
	published := model.Publication{Day: "2024-06-01", Zone: "Asia/Shanghai"}
	c := derivative.Contract{Key: key, Listed: "2024-06-03", LastTrading: "2025-06-17", Expiry: "2025-06-17",
		Published: published, Reference: "sample-directory"}
	tick, err := model.ParseDecimal("0.0001")
	if err != nil {
		return err
	}
	rule := derivative.Rule{Key: key, Published: published, Version: "v1", Reference: "sample-rule",
		Valid: model.DateRange{Start: c.Listed, End: c.Expiry}, PriceUnit: "元/份", Currency: model.CurrencyCNY, Tick: tick,
		Multiplier: model.DecimalFromInt(10000), MultiplierUnit: "份/张", Settlement: "实物交割",
		Option: &derivative.OptionTerms{Target: target, Right: derivative.Call, Strike: model.DecimalFromInt(100),
			Style: derivative.European, Adjustment: derivative.StandardSeries}}
	catalog, err := derivative.NewCatalog("local-terms", derivative.Data{Contracts: []derivative.Contract{c}, Rules: []derivative.Rule{rule}})
	if err != nil {
		return err
	}
	settlement, err := model.ParseDecimal("9.2270")
	if err != nil {
		return err
	}
	daily := derivative.OptionDaily{
		OptionReference: derivative.OptionReference{Key: key, Date: date, RuleVersion: rule.Version, PriceUnit: rule.PriceUnit, Reference: "sample-daily"},
		Published:       model.Publication{At: &at}, Settlement: &settlement,
		Reported: &derivative.ReportedRisk{IV: derivative.ReportedMeasure{Number: percent("21").Number, Unit: "%"}},
	}
	options, err := derivative.NewOptions("local-daily", catalog, derivative.OptionData{Dailies: []derivative.OptionDaily{daily}})
	if err != nil {
		return err
	}
	// 只有日表，保留缺少盘中快照的提示，单独核对所需的日结算。
	result, err := options.Contract(context.Background(), derivative.OptionQuery{Key: key, Date: date, AsOf: at.Time(), RequireSettlement: true})
	if err != nil {
		if len(result.Failures) != 1 || !errors.Is(err, model.ErrPartial) || !errors.Is(err, derivative.ErrOptionQuote) {
			return err
		}
		fmt.Println("本例只有日表，没有盘中报价")
	}
	leg := result.Records[0].Value
	in := derivative.PricingInputs{Model: derivative.BlackScholesMerton, ExpiryAt: expiry, KnownAt: at,
		Underlying: &derivative.UnderlyingPrice{Target: target, Price: model.DecimalFromInt(100),
			PriceUnit: "元/份", At: at, Available: at, Reference: "sample-close"},
		Rate: percent("5"), DividendYield: percent("2"), Volatility: percent("20")}
	given, err := derivative.EvaluateOption(leg, in)
	if err != nil {
		return err
	}
	m := given.Local
	fmt.Printf("按年化 %.2f%% 计算，理论价 %.8f 元/份，Delta %.8f，Gamma %.8f，日 Theta %.8f，每百分点 Vega %.8f\n",
		100*m.Volatility, m.TheoreticalPrice, m.Delta, m.Gamma, m.Theta, m.Vega)

	in.Volatility, in.Implied = nil, &derivative.IVRequest{Field: derivative.PremiumSettlement}
	solved, err := derivative.EvaluateOption(leg, in)
	if err != nil {
		return err
	}
	reported := solved.Leg.Daily.Reported.IV
	fmt.Printf("来源 IV %s%s，模型未披露。日结算 %s，本地 IV %.6f%%，回代差 %.3g 元/份\n",
		reported.Number, reported.Unit, solved.Solver.Premium, 100*solved.Local.Volatility, *solved.Solver.Residual)
	return nil
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
