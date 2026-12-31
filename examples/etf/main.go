// 自编 ETF 日线、盘中行情和份额披露，分别按两种基准核对。
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"

	gc "github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/etf"
	"github.com/SisyphusSQ/guanchao-go/v2/fund"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
	"github.com/SisyphusSQ/guanchao-go/v2/stock"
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
	server := flag.Bool("server", false, "按本人服务器定时用途读取同一份合成资料，不启动后台进程")
	flag.Parse()
	env := gc.Local
	if *server {
		env = gc.Server | gc.Scheduled
	}
	client := gc.NewClient(gc.WithEnvironment(env))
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
	// 每个来源都只有一条合成原报。实际取件记录还要按标的、观察时刻和版本区分。
	received := map[string]string{
		"demo-price":     "2025-06-09T09:35:08+08:00",
		"demo-reference": "2025-06-09T09:35:07+08:00",
		"demo-daily":     "2025-06-09T15:02:03+08:00",
		"demo-report":    "2025-06-09T19:01:00+08:00",
	}
	b := must(etf.NewCaptured("example", d, etf.Data{
		Quotes: []etf.QuoteInput{
			{Stamp: stamp("demo-daily", "2025-06-09T15:02:00+08:00"), Kind: etf.Daily, Basis: stock.Unadjusted, Status: stock.Final,
				Price: *price("2.10"), Open: price("1.98"), High: price("2.10"), Low: price("1.96"), Volume: &volume, Amount: price("600")},
			{Stamp: quote, Kind: etf.Snapshot, Basis: stock.Unadjusted, Price: *price("1.98")},
		},
		Shares:     []etf.ShareInput{{Stamp: disclosure, Frequency: "daily", Quantity: count}},
		References: []etf.ReferenceInput{{Stamp: ref, Value: *price("2.00")}},
	}, func(s etf.Stamp) (model.Instant, error) {
		return model.ParseInstant(received[s.Source])
	}))
	// 本例四项均为自编资料，分别声明用途。实际使用只注册已获许可的端点。
	for _, register := range []func(*gc.Client, gc.Environment) error{
		b.RegisterQuoteFor, b.RegisterSharesFor, b.RegisterReferenceFor, b.RegisterPremiumFor,
	} {
		if err := register(client, env); err != nil {
			log.Fatal(err)
		}
	}
	raw := gc.Selection{Source: "example", Method: model.MethodCustom}
	compute := gc.Selection{Source: "example", Method: model.MethodCompute}
	closeQ := etf.PremiumQuery{Listing: l, PriceDay: day, ReferenceDay: day, Basis: etf.CloseToNAV, NAV: nav, AsOf: at("2025-06-09T20:00:00+08:00").Time()}
	units := must(gc.Query(ctx, client, etf.SharesEndpoint(), raw, etf.Query{Listing: l, Days: []model.Date{day}, AsOf: closeQ.AsOf})).Records[0].Value
	fmt.Println("份额", units.Quantity.Source.Number, "万份 =", units.Quantity.Normalized.Number, "份")
	fmt.Println("收盘对正式净值", must(gc.Query(ctx, client, etf.PremiumEndpoint(), compute, closeQ)).Records[0].Value.Ratio)
	spotQ := etf.PremiumQuery{Listing: l, PriceDay: day, ReferenceDay: day, Basis: etf.PriceToIOPV,
		AsOf: at("2025-06-09T01:35:08Z").Time(), FreshSince: at("2025-06-09T01:35:03Z").Time()}
	query := etf.Query{Listing: l, Days: []model.Date{day}, AsOf: spotQ.AsOf}
	snapshot := must(gc.Query(ctx, client, etf.QuoteEndpoint(), raw, etf.QuoteQuery{Query: query, Kind: etf.Snapshot})).Records[0]
	fmt.Println("盘中成交价", snapshot.Value.Price.Normalized.Number, "观察时刻", snapshot.Value.At, "接收时刻", snapshot.Meta.Collected)
	reference := must(gc.Query(ctx, client, etf.ReferenceEndpoint(), raw, query)).Records[0].Value
	spot := must(gc.Query(ctx, client, etf.PremiumEndpoint(), compute, spotQ)).Records[0].Value
	gap, known := spot.ObservationGap()
	if known {
		fmt.Println("盘中对 IOPV", spot.Ratio, "估值时刻", reference.At, "报价减估值", gap)
	}
	report := stamp("sample-ratio", "2025-06-09T09:35:07+08:00")
	report.At = quote.At
	reported := etf.ReportedPremium{Stamp: report, Basis: etf.PriceToIOPV, ValuedAt: ref.At, Currency: "CNY", Ratio: must(model.ParseValue("-1%", model.UnitPercent, "")), Received: *at("2025-06-09T09:35:08+08:00")}
	fmt.Println("复算减原报", must(spot.Difference(reported)))
	spotQ.FreshSince = quote.At.Time()
	result, err := gc.Query(ctx, client, etf.PremiumEndpoint(), compute, spotQ)
	if !errors.Is(err, etf.Stale) {
		log.Fatal("未识别过期 IOPV")
	}
	v := result.Records[0].Value
	fmt.Println("参考值过期", v.IOPV.At, "不提供比率", v.Ratio == nil)
}
