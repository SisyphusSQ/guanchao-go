// 运行 go run ./examples/options。指数、合约、报价和结算全部自制。
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/SisyphusSQ/guanchao-go/v2"
	"github.com/SisyphusSQ/guanchao-go/v2/calendar"
	"github.com/SisyphusSQ/guanchao-go/v2/derivative"
	"github.com/SisyphusSQ/guanchao-go/v2/index"
	"github.com/SisyphusSQ/guanchao-go/v2/model"
)

const directory = `[{"Info":{
  "Key":{"Market":"CN","Compiler":"example","Code":"Q300","Version":"v1","Kind":"price","Currency":"CNY"},
  "Name":"示例300","Scope":"合成样本","Effective":{"Start":"2024-06-01","End":"2024-06-30"},
  "Evidence":{"Version":"directory-1","Published":{"day":"2024-05-30","zone":"Asia/Shanghai"},"Collected":"2024-06-01T16:00:00+08:00"}
}}]`

const day model.Date = "2024-06-17"

func book(target derivative.OptionTarget) (*derivative.Options, error) {
	trade, err := model.ParseInstant("2024-06-17T14:22:31.002+08:00")
	if err != nil {
		return nil, err
	}
	release, err := model.ParseInstant("2024-06-17T16:30:00+08:00")
	if err != nil {
		return nil, err
	}
	tick, err := model.ParseDecimal("0.2")
	if err != nil {
		return nil, err
	}
	valid := model.DateRange{Start: day, End: day}
	pub := model.Publication{Day: "2024-06-03", Zone: "Asia/Shanghai"}
	afternoon := calendar.Session{Kind: calendar.Continuous, Period: model.TimeRange{
		Start: time.Date(2024, 6, 17, 5, 0, 0, 0, time.UTC), End: time.Date(2024, 6, 17, 7, 0, 0, 0, time.UTC)}}
	schedule := derivative.Schedule{Market: model.MarketCN, Venue: model.VenueCFFEX, Asset: model.AssetOption,
		Product: "QO", Zone: pub.Zone, Dates: valid, Days: []derivative.SessionDay{{Day: calendar.Day{
			Date: day, Version: "v1", Published: pub, Status: calendar.Open, Sessions: []calendar.Session{afternoon},
		}}}}
	data := derivative.Data{Schedules: []derivative.Schedule{schedule}}
	prices := derivative.OptionData{Excerpt: true}
	for _, row := range []struct {
		code                         string
		right                        derivative.OptionRight
		strike, bid, ask, settlement int64
	}{
		{"QO-4050-C", derivative.Call, 4050, 45, 46, 47},
		{"QO-4000-C", derivative.Call, 4000, 70, 71, 72},
		{"QO-4000-P", derivative.Put, 4000, 60, 61, 62},
	} {
		id := model.InstrumentID{Market: schedule.Market, Venue: schedule.Venue, Asset: schedule.Asset, Code: row.code}
		key := derivative.Key{ID: id, Kind: derivative.Listed, Product: schedule.Product, Month: "2024-06"}
		data.Contracts = append(data.Contracts, derivative.Contract{Key: key, Published: pub, Listed: "2024-06-04",
			LastTrading: "2024-06-21", Expiry: "2024-06-21", Reference: "sample-catalog"})
		rule := derivative.Rule{Key: key, Valid: valid, Version: "v1", Published: pub, Reference: "sample-terms",
			PriceUnit: "指数点", Tick: tick, Currency: model.CurrencyCNY, Multiplier: model.DecimalFromInt(100),
			MultiplierUnit: "元/点", Settlement: "现金交割", Option: &derivative.OptionTerms{
				Target: target, Right: row.right, Strike: model.DecimalFromInt(row.strike), Style: derivative.European, Adjustment: derivative.StandardSeries}}
		data.Rules = append(data.Rules, rule)
		ref := derivative.OptionReference{Key: key, Date: day, PriceUnit: rule.PriceUnit, RuleVersion: rule.Version, Reference: "sample-quote"}
		bid, ask, settle := model.DecimalFromInt(row.bid), model.DecimalFromInt(row.ask), model.DecimalFromInt(row.settlement)
		prices.Quotes = append(prices.Quotes, derivative.OptionQuote{OptionReference: ref, At: trade, Available: trade,
			Bids: []derivative.OptionLevel{{Number: 1, Price: &bid}}, Asks: []derivative.OptionLevel{{Number: 1, Price: &ask}}})
		ref.Reference = "sample-daily"
		prices.Dailies = append(prices.Dailies, derivative.OptionDaily{OptionReference: ref, Published: model.Publication{At: &release}, Settlement: &settle})
	}
	// 只有这一张快照附有来源披露的 IV，其他报价不补值。
	iv := model.DecimalFromInt(21)
	prices.Quotes[0].Reported = &derivative.ReportedRisk{IV: derivative.ReportedMeasure{Number: &iv, Unit: "%"}}
	catalog, err := derivative.NewCatalog("my-contracts", data)
	if err != nil {
		return nil, err
	}
	return derivative.NewOptions("my-options", catalog, prices)
}

func display(v *derivative.OptionLeg) string {
	if v == nil {
		return "缺合约"
	}
	if v.Quote == nil || len(v.Gaps) > 0 || v.Daily == nil || v.Daily.Settlement == nil {
		return "缺报价或结算"
	}
	return fmt.Sprintf("%s / %s / %s", v.Quote.Bids[0].Price, v.Quote.Asks[0].Price, v.Daily.Settlement)
}

func run() error {
	ctx := context.Background()
	asOf := time.Date(2024, 6, 17, 9, 0, 0, 0, time.UTC)
	indices, err := index.Read("my-indices", strings.NewReader(directory))
	if err != nil {
		return err
	}
	info, err := indices.Resolve(ctx, index.Query{Market: model.MarketCN, Compiler: "example", Code: "Q300", Kind: index.Price, Day: day, AsOf: asOf})
	if err != nil {
		return err
	}
	target := derivative.OptionTarget{Index: &info.Key}
	b, err := book(target)
	if err != nil {
		return err
	}
	client := guanchao.NewClient()
	if err := b.RegisterChains(client); err != nil {
		return err
	}
	q := derivative.OptionChainQuery{Venue: model.VenueCFFEX, Product: "QO", Target: target,
		ExpiryMonth: "2024-06", AsOf: asOf, Date: day, RequireSettlement: true}
	sel := guanchao.Selection{Source: "my-options", Method: model.MethodCustom}
	result, err := guanchao.Query(ctx, client, derivative.OptionChainEndpoint(), sel, q)
	if err != nil && !errors.Is(err, model.ErrPartial) {
		return err
	}
	fmt.Println(result.Completeness, "看涨（买一 / 卖一 / 结算） | 行权价 | 看跌（买一 / 卖一 / 结算）")
	for _, r := range result.Records {
		v := r.Value
		fmt.Println(display(v.Call), "|", v.Strike, "|", display(v.Put))
		if v.Call != nil && v.Call.Quote != nil && v.Call.Quote.Reported != nil {
			quote := v.Call.Quote
			if iv := quote.Reported.IV; iv.Number != nil {
				fmt.Printf("看涨原报 IV %s%s，报价时刻 %s\n", iv.Number, iv.Unit, quote.At)
			}
		}
	}
	for _, f := range result.Failures {
		var detail *derivative.OptionError
		switch {
		case errors.Is(f.Err, derivative.ErrOptionSide) && errors.As(f.Err, &detail):
			fmt.Println("缺侧", detail.Series.Expiry, detail.Strike, detail.Right)
		case errors.Is(f.Err, derivative.ErrReportExcerpt):
			fmt.Println("仅含自备摘录")
		default:
			return f.Err
		}
	}
	return nil
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
