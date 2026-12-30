// 自编 ETF 日线、盘中行情和份额披露，分别按两种基准核对。
package main

import (
	"context"
	"errors"
	"fmt"
	"log"

	"github.com/SisyphusSQ/guanchao-go/etf"
	"github.com/SisyphusSQ/guanchao-go/fund"
	"github.com/SisyphusSQ/guanchao-go/model"
	"github.com/SisyphusSQ/guanchao-go/stock"
)

func must[T any](v T, err error) T {
	if err != nil {
		log.Fatal(err)
	}
	return v
}
func at(s string) *model.Instant {
	v := must(model.ParseInstant(s))
	return &v
}
func price(v string) *model.Value {
	n := must(model.ParseValue(v, model.UnitCurrency, "CNY"))
	return &n
}

func main() {
	ctx := context.Background()
	day := model.Date("2025-06-09")
	k := fund.ShareKey{Market: "CN", Product: "sample", Share: "exchange"}
	id := model.InstrumentID{Market: "CN", Venue: "XSHE", Asset: model.AssetETF, Code: "0000AB"}
	l := etf.Listing{Key: k, Instrument: id}
	d := must(fund.NewDirectory("demo-directory", []fund.Snapshot{{
		Market: k.Market, Dates: model.DateRange{Start: day, End: day}, Complete: true,
		Published: model.Publication{Day: "2025-06-03", Zone: "Asia/Shanghai"},
		Entries: []fund.Entry{{Product: fund.Product{ID: k.Product, Categories: []fund.Category{fund.ETF}},
			Shares: []fund.Share{{ID: k.Share, Class: fund.SingleClass, Currency: "CNY",
				Routes: []fund.Route{{Channel: fund.Exchange, Venue: id.Venue, Code: id.Code}}}}}},
	}}))
	nav := must(fund.NewNAV("demo-nav", d, []fund.NAVRecord{{
		Key: k, Day: day, Published: model.Publication{At: at("2025-06-09T20:00:00+08:00")},
		Version: "nav", Currency: "CNY", Values: &fund.NetValues{Unit: price("2.00").Number},
	}}))
	stamp := func(source, pub string) etf.Stamp {
		return etf.Stamp{Listing: l, Day: day, Source: source, Version: "demo", Published: model.Publication{At: at(pub)}}
	}
	quote := stamp("demo-price", "2025-06-09T09:35:07+08:00")
	quote.At = at("2025-06-09T09:35:06+08:00")
	ref := stamp("demo-reference", "2025-06-09T01:35:06Z")
	ref.At = at("2025-06-09T01:35:05Z")
	volume := must(model.ParseValue("300", model.UnitFundShare, ""))
	count := must(model.ParseValue("12.34", model.UnitTenThousandFundShares, ""))
	disclosure := stamp("demo-report", "2025-06-09T19:00:00+08:00")
	disclosure.LatestOnly = true
	b := must(etf.New("example", d, etf.Data{
		Quotes: []etf.QuoteInput{
			{Stamp: stamp("demo-daily", "2025-06-09T15:02:00+08:00"), Kind: etf.Daily, Basis: stock.Unadjusted, Status: stock.Final,
				Price: *price("2.10"), Open: price("1.98"), High: price("2.10"), Low: price("1.96"), Volume: &volume, Amount: price("600")},
			{Stamp: quote, Kind: etf.Snapshot, Basis: stock.Unadjusted, Price: *price("1.98")},
		},
		Shares:     []etf.ShareInput{{Stamp: disclosure, Frequency: "daily", Quantity: count}},
		References: []etf.ReferenceInput{{Stamp: ref, Value: *price("2.00")}},
	}))
	closeQ := etf.PremiumQuery{Listing: l, PriceDay: day, ReferenceDay: day, Basis: etf.CloseToNAV, NAV: nav, AsOf: at("2025-06-09T20:00:00+08:00").Time()}
	units := must(b.Shares(ctx, etf.Query{Listing: l, Days: []model.Date{day}, AsOf: closeQ.AsOf})).Records[0].Value
	fmt.Println("份额", units.Quantity.Source.Number, "万份 =", units.Quantity.Normalized.Number, "份")
	fmt.Println("收盘对正式净值", must(b.Premium(ctx, closeQ)).Records[0].Value.Ratio)
	spotQ := etf.PremiumQuery{Listing: l, PriceDay: day, ReferenceDay: day, Basis: etf.PriceToIOPV,
		AsOf: at("2025-06-09T01:35:08Z").Time(), FreshSince: at("2025-06-09T01:35:03Z").Time()}
	reference := must(b.Reference(ctx, etf.Query{Listing: l, Days: []model.Date{day}, AsOf: spotQ.AsOf})).Records[0].Value
	spot := must(b.Premium(ctx, spotQ)).Records[0].Value
	gap, known := spot.ObservationGap()
	if known {
		fmt.Println("盘中对 IOPV", spot.Ratio, "估值时刻", reference.At, "报价减估值", gap)
	}
	report := stamp("sample-ratio", "2025-06-09T09:35:07+08:00")
	report.At = quote.At
	raw := etf.ReportedPremium{Stamp: report, Basis: etf.PriceToIOPV, ValuedAt: ref.At, Currency: "CNY", Ratio: must(model.ParseValue("-1%", model.UnitPercent, "")), Received: *at("2025-06-09T09:35:08+08:00")}
	fmt.Println("复算减原报", must(spot.Difference(raw)))
	spotQ.FreshSince = quote.At.Time()
	result, err := b.Premium(ctx, spotQ)
	if !errors.Is(err, etf.Stale) {
		log.Fatal("未识别过期 IOPV")
	}
	v := result.Records[0].Value
	fmt.Println("参考值过期", v.IOPV.At, "不提供比率", v.Ratio == nil)
}
