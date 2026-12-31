// Command bonds 用合成条款查看同日付息与还本，演示按每百元面值核对报价。
package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/bond"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

func decimal(s string) model.Decimal {
	d, err := model.ParseDecimal(s)
	if err != nil {
		log.Fatal(err)
	}
	return d
}

func main() {
	key := bond.Key{ID: model.InstrumentID{Market: model.MarketCN, Venue: model.VenueXSHG, Asset: model.AssetBond, Code: "DEMO"}, Issue: "example-01"}
	const zone = "Asia/Shanghai"
	row := bond.Terms{
		Key:     key,
		Edition: bond.Edition{Effective: "2024-06-03", Published: model.Publication{Day: "2024-06-01", Zone: zone}, Version: "1", Reference: "example-terms"},
		Issuer:  "示例发行人", Name: "示例一年期债", Zone: zone, Currency: model.CurrencyCNY, Face: decimal("100"),
		Months: 12, Interest: bond.Fixed, Frequency: "每年", DayCount: "ACT/365F",
		AccrualStart: "2024-06-03", Listed: "2024-06-05", Maturity: "2025-06-03",
		ScheduleComplete: true,
		Schedule: []bond.Payment{
			{ID: "1", Kind: bond.Coupon, Due: "2025-06-03", State: bond.Planned},
			{ID: "2", Kind: bond.Principal, Due: "2025-06-03", State: bond.Planned},
		},
	}
	book, err := bond.NewBook("own-terms", []bond.Terms{row})
	if err != nil {
		log.Fatal(err)
	}
	asOf := time.Date(2024, 12, 3, 8, 0, 0, 0, time.UTC)
	snapshot, err := book.Resolve(context.Background(), key, "2024-12-03", asOf)
	if err != nil {
		log.Fatal(err)
	}
	events, err := snapshot.Payments(bond.PaymentFilter{By: bond.ContractDate, Dates: model.DateRange{Start: "2025-06-01", End: "2025-06-30"}})
	if err != nil {
		log.Fatal(err)
	}
	for _, p := range events {
		fmt.Println(p.Due, p.Kind, p.State)
	}

	basis := bond.Basis{Key: key, Date: snapshot.Date, Settlement: "2024-12-04", Currency: model.CurrencyCNY, Face: decimal("100"), Convention: "ACT/365F 含息"}
	quote := func(k bond.PriceKind, s string) bond.Price {
		v := decimal(s)
		return bond.Price{Kind: k, Basis: basis, Value: &v, Reference: "sample-quote"}
	}
	check, err := bond.CheckPrices(quote(bond.Clean, "98.70"), quote(bond.Dirty, "99.915"), quote(bond.Accrued, "1.215"))
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("全价", check.Expected, "实报差额", check.Difference)
}
