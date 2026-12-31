// Command convertibles 用同一只合成转债对比公告前、调价尚未生效及已生效的查询结果。
package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2/bond"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/security"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
)

func publication(d model.Date) model.Publication {
	return model.Publication{Day: d, Zone: "Asia/Shanghai"}
}

func main() {
	key := bond.Key{ID: model.InstrumentID{Market: "CN", Venue: model.VenueXSHE, Asset: model.AssetBond, Code: "SAMPLE-CB"}, Issue: "sample"}
	initial := bond.Edition{Effective: "2023-02-01", Published: publication("2023-01-31"), Version: "v1", Reference: "sample-terms"}
	base, err := bond.NewBook("own-example", []bond.Terms{{
		Key: key, Edition: initial, Issuer: "示例公司", Name: "示例转债", Zone: "Asia/Shanghai",
		Face: model.DecimalFromInt(100), Currency: "CNY", Months: 36, Interest: bond.Stepped,
		Listed: "2023-02-15", Maturity: "2026-01-31",
	}})
	if err != nil {
		log.Fatal(err)
	}
	scope := security.Scope{Market: "CN", Venue: model.VenueXSHE, Asset: model.AssetStock}
	dates := model.DateRange{Start: "2023-08-01", End: "2026-01-31"}
	stocks, err := security.NewDirectory("own-stocks", []security.Snapshot{{
		Scope: scope, Dates: dates, Published: publication("2023-07-30"), Complete: true,
		Entries: []security.Entry{{ID: "issuer-stock", Instrument: model.InstrumentID{Market: "CN", Venue: model.VenueXSHE, Asset: model.AssetStock, Code: "SAMPLE"}}},
	}}, scope)
	if err != nil {
		log.Fatal(err)
	}
	p0, p1 := model.DecimalFromInt(12), model.DecimalFromInt(11)
	contract := bond.Convertible{Key: key, Edition: initial, Issued: "2023-02-01", InitialPrice: &p0, Window: &dates,
		Stock: &bond.Underlying{Market: "CN", Venue: model.VenueXSHE, ID: "issuer-stock"}}
	change := bond.TermEvent{Key: key, Kind: bond.AdjustPrice, Case: "dividend", Stage: bond.Confirmed,
		Version: "v2", PriorPriceVersion: "v1", Announced: publication("2024-06-03"),
		Effective: "2024-06-06", Price: &p1, Reference: "sample-notice"}
	book, err := bond.NewConvertibles(base, stocks, []bond.Convertible{contract}, []bond.TermEvent{change})
	if err != nil {
		log.Fatal(err)
	}
	for _, day := range []int{1, 5, 6} {
		at := time.Date(2024, 6, day, 8, 0, 0, 0, time.UTC)
		d, err := model.DateAt(at, "Asia/Shanghai")
		if err != nil {
			log.Fatal(err)
		}
		r, err := book.Lookup(context.Background(), bond.ConversionQuery{Key: key, Date: d, AsOf: at})
		if err != nil {
			log.Fatal(err)
		}
		v := r.Records[0].Value
		fmt.Println(d, v.Stock.Instrument.Code, "已知公告", len(v.Announcements), "生效价格", v.Price, v.PriceVersion)
	}
	showPremium(book, key)
}

func showPremium(book *bond.Convertibles, key bond.Key) {
	// 同一组原始价格，调价生效后每张的理论价值改变。
	var quotes []bond.ConvertibleQuote
	var shares []bond.ShareQuote
	for _, day := range []model.Date{"2024-06-05", "2024-06-06"} {
		makeClose := func(value int64) bond.Closing {
			n := model.DecimalFromInt(value)
			return bond.Closing{Date: day, Zone: "Asia/Shanghai", State: bond.ReportedClose, Version: "final", Published: publication(day), Reference: "own-sample",
				Price: &model.Value{Number: &n, Unit: model.UnitCurrency, Currency: "CNY"}}
		}
		quotes = append(quotes, bond.ConvertibleQuote{Key: key, Closing: makeClose(55), Kind: bond.Dirty, Face: model.DecimalFromInt(50)})
		shares = append(shares, bond.ShareQuote{ID: model.InstrumentID{Market: "CN", Venue: model.VenueXSHE, Asset: model.AssetStock, Code: "SAMPLE"},
			Closing: makeClose(12), Basis: stock.Unadjusted})
	}
	market, err := bond.NewConvertibleMarket("own-close", book, quotes, shares)
	if err != nil {
		log.Fatal(err)
	}
	for _, quote := range quotes {
		q := bond.ConversionQuery{Key: key, Date: quote.Date, AsOf: time.Date(2024, 6, 7, 8, 0, 0, 0, time.UTC)}
		r, err := market.Premium(context.Background(), q)
		if err != nil {
			log.Fatal(err)
		}
		v := r.Records[0].Value
		fmt.Println(q.Date, "每张全价", v.BondPerFace, "转股价值", v.Value, "溢价率（小数）", v.Ratio, "合同状态", v.Terms.State)
	}
}
