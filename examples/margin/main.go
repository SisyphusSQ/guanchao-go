// 合成明细与总表。总表延续已调出标的存量，明细只含当前标的。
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
	id := model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHG, Asset: model.AssetStock, Code: "DEMO"}
	day := model.Date("2024-03-07")
	pub := model.Publication{Day: "2024-03-08", Zone: "Asia/Shanghai"}
	scope := flow.MarginScope{Code: "synthetic", Currency: model.CurrencyCNY}
	balance, err := model.ParseValue("2", model.UnitTenThousand, model.CurrencyCNY)
	if err != nil {
		return err
	}
	bought, err := model.ParseValue("400", model.UnitCurrency, model.CurrencyCNY)
	if err != nil {
		return err
	}
	quantity, err := model.ParseValue("0.05", model.UnitTenThousandShares, "")
	if err != nil {
		return err
	}
	total, err := model.ParseValue("23000", model.UnitCurrency, model.CurrencyCNY)
	if err != nil {
		return err
	}

	detail := flow.MarginInput{Venue: id.Venue, Date: day, ID: &id, Published: pub, Scope: scope,
		BalanceScope: flow.CurrentBalances, Membership: flow.MarginActive,
		Fields: map[flow.MarginField]model.Value{
			flow.FinancingBalance: balance, flow.FinancingBought: bought, flow.LendingRemaining: quantity,
		}}
	official := flow.MarginInput{Venue: id.Venue, Date: day, Published: pub, Scope: scope,
		BalanceScope: flow.IncludingRemoved,
		Fields:       map[flow.MarginField]model.Value{flow.FinancingBalance: total, flow.FinancingBought: bought}}
	selection := guanchao.Selection{Source: "my-margin", Method: model.MethodCustom}
	src, err := flow.NewMarginSource(selection.Source, 1, flow.MarginSeries{Venue: id.Venue, Date: day,
		Details: []flow.MarginInput{detail}, DetailsComplete: true, Totals: []flow.MarginInput{official}, TotalsComplete: true})
	if err != nil {
		return err
	}
	c := guanchao.NewClient()
	if err := src.Register(c); err != nil {
		return err
	}
	ctx := context.Background()
	q := flow.MarginQuery{Date: day, Venue: id.Venue, AsOf: time.Date(2024, 3, 9, 0, 0, 0, 0, time.UTC)}
	report, err := flow.QueryMargin(ctx, c, selection, q)
	if err != nil {
		return err
	}
	for _, market := range report.Markets {
		for _, audit := range market.Audits {
			for _, item := range audit.Comparisons {
				if item.Difference != nil {
					fmt.Println(item.Field, "参与数", item.Participating, "总表减明细（元）", item.Difference, "完整可比", item.Comparable)
				}
			}
		}
	}
	q.ID = &id
	one, err := flow.QueryMargin(ctx, c, selection, q)
	if err != nil {
		return err
	}
	for _, market := range one.Markets {
		for _, record := range market.Details.Result.Records {
			row := record.Value
			fmt.Println("融券余量（股）", row.Values[flow.LendingRemaining].Normalized.Number, "是否有融券余额金额", row.Values[flow.LendingBalance].Normalized.Number != nil)
		}
	}
	return nil
}
